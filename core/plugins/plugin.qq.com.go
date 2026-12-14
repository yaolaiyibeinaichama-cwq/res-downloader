package plugins

import (
	"bytes"
	"encoding/json"
	"github.com/elazarl/goproxy"
	gonanoid "github.com/matoous/go-nanoid/v2"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"res-downloader/core/shared"
	"strconv"
	"strings"
	"sync"
)

var qqMediaRegex = regexp.MustCompile(`\bget\s+media\s*\(\s*\)\s*\{`)
var qqCommentRegex = regexp.MustCompile(`async\s*finderGetCommentDetail\((\w+)\)\s*\{return(.*?)\s*}\s*async`)

type QqPlugin struct {
	bridge      *shared.Bridge
	mu          sync.Mutex
	missingOnce sync.Once
}

func (p *QqPlugin) SetBridge(bridge *shared.Bridge) {
	p.bridge = bridge
}

func (p *QqPlugin) Domains() []string {
	return []string{"qq.com", "qpic.cn"}
}

func (p *QqPlugin) OnRequest(r *http.Request, ctx *goproxy.ProxyCtx) (*http.Request, *http.Response) {
	if r.URL.Hostname() == "wxapp.tc.qq.com" && r.URL.Path == "/res-downloader/wechat" {
		if r.Method != http.MethodPost {
			return r, p.buildEmptyResponse(r)
		}
		if p.bridge.GetConfig("WxAction").(bool) && r.URL.Query().Get("type") == "1" {
			return p.handleWechatRequest(r, ctx)
		} else if !p.bridge.GetConfig("WxAction").(bool) && r.URL.Query().Get("type") == "2" {
			return p.handleWechatRequest(r, ctx)
		} else {
			return r, p.buildEmptyResponse(r)
		}
	}

	if wxDocument(r) {
		r.Header.Set("Accept-Encoding", "identity")
	}
	return nil, nil
}

func (p *QqPlugin) OnResponse(resp *http.Response, ctx *goproxy.ProxyCtx) *http.Response {
	if resp.StatusCode != 200 && resp.StatusCode != 206 {
		return nil
	}

	if !wxDocument(resp.Request) {
		return p.mediaResponse(resp)
	}
	if resp.StatusCode != 200 {
		return nil
	}
	return p.documentResponse(resp)
}

func patchFinderScript(bodyStr string) string {
	newBody := qqMediaRegex.
		ReplaceAllString(bodyStr, `
							get media(){
								if(this.objectDesc){
									fetch("https://wxapp.tc.qq.com/res-downloader/wechat?type=1", {
									  method: "POST",
									  mode: "no-cors",
									  body: JSON.stringify(this.objectDesc),
									});
								};
			
			`)

	newBody = qqCommentRegex.
		ReplaceAllString(newBody, `
							async finderGetCommentDetail($1) {
								var res = await$2;
								if (res?.data?.object?.objectDesc) {
									fetch("https://wxapp.tc.qq.com/res-downloader/wechat?type=2", {
									  method: "POST",
									  mode: "no-cors",
									  body: JSON.stringify(res.data.object.objectDesc),
									});
								}
								return res;
							}async
			`)
	return newBody
}

func (p *QqPlugin) handleWechatRequest(r *http.Request, ctx *goproxy.ProxyCtx) (*http.Request, *http.Response) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		return r, p.buildEmptyResponse(r)
	}

	go p.handleMedia(body, "")

	return r, p.buildEmptyResponse(r)
}

func (p *QqPlugin) handleMedia(body []byte, author string) {
	var result map[string]interface{}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	if err := d.Decode(&result); err != nil {
		return
	}

	mediaArr, ok := result["media"].([]interface{})
	if !ok || len(mediaArr) == 0 {
		return
	}

	firstMedia, ok := mediaArr[0].(map[string]interface{})
	if !ok {
		return
	}

	rawUrl, ok := firstMedia["url"].(string)
	if !ok || rawUrl == "" {
		return
	}

	u, err := url.Parse(rawUrl)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return
	}
	urlSign := shared.Md5(rawUrl)
	if finderHost(u.Hostname()) {
		urlSign = mediaMark(u)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.bridge.MediaIsMarked(urlSign) {
		return
	}

	id, err := gonanoid.New()
	if err != nil {
		id = urlSign
	}

	res := shared.MediaInfo{
		Id:          id,
		Url:         rawUrl,
		UrlSign:     urlSign,
		CoverUrl:    "",
		Size:        0,
		Domain:      shared.GetTopLevelDomain(rawUrl),
		Classify:    "video",
		Suffix:      ".mp4",
		Status:      shared.DownloadStatusReady,
		SavePath:    "",
		DecodeKey:   "",
		OtherData:   map[string]string{"wx_channels": "1"},
		Description: "",
		ContentType: "video/mp4",
	}

	if wxString(firstMedia["mediaType"]) == "9" {
		res.Classify = "image"
		res.Suffix = ".png"
		res.ContentType = "image/png"
	}

	isAll, _ := p.bridge.GetResType("all")
	isImage, _ := p.bridge.GetResType("image")
	if res.Classify == "image" && !isImage && !isAll {
		return
	}

	isVideo, _ := p.bridge.GetResType("video")
	if res.Classify == "video" && !isVideo && !isAll {
		return
	}
	if author == "" {
		contact, _ := result["contact"].(map[string]any)
		for _, v := range []any{contact["nickname"], contact["nickName"], result["nickname"], result["nickName"], result["authorName"]} {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				author = strings.TrimSpace(s)
				break
			}
		}
	}
	if author != "" {
		res.OtherData["wx_author"] = author
	}
	if res.Classify == "video" {
		if seconds := wxDuration(firstMedia, result); seconds != "" {
			res.OtherData["wx_duration"] = seconds
		}
	}

	if urlToken, ok := firstMedia["urlToken"].(string); ok && !strings.HasSuffix(rawUrl, urlToken) {
		res.Url += urlToken
	}

	if size, err := strconv.ParseUint(wxString(firstMedia["fileSize"]), 10, 64); err == nil {
		res.Size = float64(size)
	}

	if coverUrl, ok := firstMedia["coverUrl"].(string); ok {
		res.CoverUrl = coverUrl
	}

	res.DecodeKey = wxString(firstMedia["decodeKey"])

	if desc, ok := result["description"].(string); ok {
		res.Description = desc
	}

	if spec, ok := firstMedia["spec"].([]interface{}); ok {
		var fileFormats []string
		for _, item := range spec {
			if m, ok := item.(map[string]interface{}); ok {
				if format, ok := m["fileFormat"].(string); ok {
					fileFormats = append(fileFormats, format)
				}
			}
		}
		res.OtherData["wx_file_formats"] = strings.Join(fileFormats, "#")
	}

	p.bridge.MarkMedia(urlSign)

	go func(res shared.MediaInfo) {
		p.bridge.Send("newResources", res)
	}(res)
}

func (p *QqPlugin) buildEmptyResponse(r *http.Request) *http.Response {
	body := "The content does not exist"
	resp := &http.Response{
		Status:        http.StatusText(http.StatusOK),
		StatusCode:    http.StatusOK,
		Header:        make(http.Header),
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       r,
	}
	resp.Header.Set("Content-Type", "text/plain; charset=utf-8")
	return resp
}

// Preserve fractional seconds and only convert fields explicitly marked as milliseconds.
func wxDuration(sources ...map[string]any) string {
	for _, source := range sources {
		for _, key := range []string{"videoPlayLen", "duration", "videoDuration", "durationMs", "videoDurationMs"} {
			seconds, err := strconv.ParseFloat(strings.TrimSpace(wxString(source[key])), 64)
			if strings.HasSuffix(key, "Ms") {
				seconds /= 1000
			}
			if err == nil && seconds > 0 && !math.IsInf(seconds, 1) {
				return strconv.FormatFloat(seconds, 'f', -1, 64)
			}
		}
	}
	return ""
}

func wxString(v any) string {
	if n, ok := v.(json.Number); ok {
		return n.String()
	}
	s, _ := v.(string)
	return s
}
