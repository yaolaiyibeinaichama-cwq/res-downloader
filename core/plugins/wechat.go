package plugins

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"res-downloader/core/shared"
	"strconv"
	"strings"
	"time"
)

func wxDocument(r *http.Request) bool {
	host, path := strings.ToLower(r.URL.Hostname()), r.URL.Path
	switch host {
	case "channels.weixin.qq.com":
		return strings.HasPrefix(path, "/web/") || strings.HasPrefix(path, "/pages/lite/") || strings.Contains(strings.ToLower(path), "finder")
	case "res.wx.qq.com":
		return strings.Contains(path, "/web-finder/") && strings.HasSuffix(path, ".js")
	}
	return false
}

// Replay any bytes inspected, including when the response exceeds the limit.
type replayBody struct {
	io.Reader
	io.Closer
}

func prefix(resp *http.Response, n int64) ([]byte, error) {
	old := resp.Body
	b, err := io.ReadAll(io.LimitReader(old, n))
	resp.Body = replayBody{io.MultiReader(bytes.NewReader(b), old), old}
	return b, err
}

func (p *QqPlugin) documentResponse(resp *http.Response) *http.Response {
	path := resp.Request.URL.Path
	mime := strings.ToLower(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	js := strings.HasSuffix(path, ".js")
	page := mime == "text/html" && (strings.Contains(path, "/pages/") || strings.Contains(path, "/lite/"))
	api := mime == "application/json" || strings.HasSuffix(mime, "+json")
	if !js && !page && !api {
		return p.mediaResponse(resp)
	}
	if enc := resp.Header.Get("Content-Encoding"); enc != "" && enc != "identity" {
		return resp
	}
	const limit = 8 << 20
	if resp.ContentLength > limit || resp.Body == nil {
		return resp
	}
	b, err := prefix(resp, limit+1)
	if err != nil || len(b) > limit {
		return resp
	}
	if api {
		if bytes.Contains(b, []byte(`"objectDesc"`)) && (p.bridge.GetConfig("WxAction") == true || strings.Contains(strings.ToLower(path), "commentdetail")) {
			p.readFeed(b, 0)
		}
		return resp
	}
	text := string(b)
	if page || resp.Request.URL.Query().Get("v") == p.bridge.GetVersion() {
		for _, q := range []string{`"`, `'`} {
			text = strings.ReplaceAll(text, ".js"+q, ".js?v="+p.bridge.GetVersion()+q)
		}
	}
	if js && strings.Contains(text, "objectDesc") {
		text = patchFinderScript(text)
	}
	if text != string(b) {
		resp.Body.Close()
		resp.Body = io.NopCloser(strings.NewReader(text))
		resp.ContentLength = int64(len(text))
		resp.Header.Set("Content-Length", strconv.Itoa(len(text)))
		resp.Header.Del("ETag")
		resp.Header.Del("Content-MD5")
	}
	return resp
}

// Only descend through known feed envelopes, not arbitrary profile/comment fields.
func (p *QqPlugin) readFeed(raw json.RawMessage, depth int) {
	if depth > 6 || len(raw) == 0 {
		return
	}
	if raw[0] == '[' {
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) == nil {
			for _, item := range list {
				p.readFeed(item, depth+1)
			}
		}
		return
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return
	}
	if desc := obj["objectDesc"]; len(desc) > 0 {
		// Decode the feed's display name only; do not forward the whole contact.
		var contact struct {
			Nickname string `json:"nickname"`
		}
		_ = json.Unmarshal(obj["contact"], &contact)
		p.handleMedia(desc, strings.TrimSpace(contact.Nickname))
		return
	}
	for _, key := range []string{"resp", "data", "object", "objects", "feed", "feeds"} {
		if v := obj[key]; len(v) > 0 {
			p.readFeed(v, depth+1)
		}
	}
}

func finderHost(host string) bool {
	return host == "finder.video.qq.com" || strings.HasSuffix(host, ".finder.video.qq.com")
}
func mediaMark(u *url.URL) string {
	if key := u.Query().Get("encfilekey"); key != "" {
		return shared.Md5("finder:" + key)
	}
	return shared.Md5(u.String())
}

func (p *QqPlugin) mediaResponse(resp *http.Response) *http.Response {
	r := resp.Request
	host := strings.ToLower(r.URL.Hostname())
	finder := finderHost(host)
	if !finder && host != "mpvideo.qpic.cn" && !strings.HasSuffix(host, ".tc.qq.com") && host != "mp.weixin.qq.com" {
		return nil
	}
	mime := strings.ToLower(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	binary := mime == "application/octet-stream" || mime == "" || mime == "binary/octet-stream"
	if !binary && !strings.HasPrefix(mime, "video/") {
		return nil
	}
	if r.Method != "GET" || resp.Body == nil {
		return nil
	}
	start := resp.StatusCode == 200 || strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes 0-")
	if finder && p.bridge.MediaIsMarked(mediaMark(r.URL)) {
		return resp
	}
	if !finder && !binary {
		return nil
	}
	if !start {
		if finder {
			return resp
		}
		return nil
	}
	b, err := prefix(resp, 12)
	if err == nil && len(b) == 12 && string(b[4:8]) == "ftyp" {
		if finder && p.bridge.GetConfig("WxAction") != true && !strings.Contains(r.Header.Get("Origin"), "mp.weixin.qq.com") && !strings.Contains(r.Referer(), "mp.weixin.qq.com") {
			return resp
		}
		// Classify locally without altering playback headers or storing session cookies.
		copyResp := new(http.Response)
		*copyResp = *resp
		copyResp.Header = resp.Header.Clone()
		copyResp.Header.Set("Content-Type", "video/mp4")
		if _, total, ok := strings.Cut(resp.Header.Get("Content-Range"), "/"); ok {
			if _, err := strconv.ParseUint(total, 10, 64); err == nil {
				copyResp.Header.Set("Content-Length", total)
			}
		}
		copyResp.Request = r.Clone(r.Context())
		copyResp.Request.Header = make(http.Header)
		for _, k := range []string{"Origin", "Referer", "User-Agent"} {
			if v := r.Header.Get(k); v != "" {
				copyResp.Request.Header.Set(k, v)
			}
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if !p.bridge.MediaIsMarked(mediaMark(r.URL)) {
			(&DefaultPlugin{bridge: p.bridge}).OnResponse(copyResp, nil)
		}
		return resp
	}
	if finder {
		if strings.Contains(r.Header.Get("Origin"), "mp.weixin.qq.com") && !binary {
			return nil
		}
		if !binary || r.URL.Query().Has("encfilekey") {
			key := mediaMark(r.URL)
			p.missingOnce.Do(func() {
				time.AfterFunc(4*time.Second, func() {
					if !p.bridge.MediaIsMarked(key) {
						p.bridge.Send("wxMissingMetadata", true)
					}
				})
			})
			return resp
		}
	}
	return nil
}
