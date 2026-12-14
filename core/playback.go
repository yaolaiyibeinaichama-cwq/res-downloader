package core

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"res-downloader/core/shared"
	"strings"
	"sync"
	"time"
)

// Only the desktop binding can create a playback URL. The HTTP handler never
// accepts a local path. Keep at most one active preview, including seek requests.
type playback struct {
	token   string
	file    *os.File
	info    os.FileInfo
	remote  string
	prefix  []byte
	headers map[string][]string
	ctx     context.Context
	cancel  context.CancelFunc
}

var currentPlayback struct {
	sync.Mutex
	item *playback
}

type PlaybackInfo struct {
	Token string
	Size  int64
}

func mediaDownloadURL(media shared.MediaInfo, parsed *url.URL) string {
	if !strings.Contains(media.Url, "qq.com") {
		return media.Url
	}
	u := *parsed
	if globalConfig.Quality == 1 && u.Query().Has("encfilekey") && u.Query().Has("token") {
		u.RawQuery = url.Values{"encfilekey": {u.Query().Get("encfilekey")}, "token": {u.Query().Get("token")}}.Encode()
	}
	if globalConfig.Quality > 1 && globalConfig.Quality <= 4 && media.OtherData["wx_file_formats"] != "" {
		formats := strings.Split(media.OtherData["wx_file_formats"], "#")
		if len(formats) > 0 {
			qualityMap := []string{formats[0], formats[len(formats)/2], formats[len(formats)-1]}
			value := qualityMap[globalConfig.Quality-2]
			if u.RawQuery != "" {
				u.RawQuery += "&"
			}
			u.RawQuery += "X-snsvideoflag=" + value
		}
	}
	return u.String()
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (b *Bind) OpenPlayback(media shared.MediaInfo, encoded string) (PlaybackInfo, error) {
	var out PlaybackInfo
	var id [24]byte
	if _, err := rand.Read(id[:]); err != nil {
		return out, err
	}
	p := &playback{token: hex.EncodeToString(id[:])}
	if media.Status == shared.DownloadStatusDone {
		root, err := filepath.EvalSymlinks(globalConfig.SaveDirectory)
		if err != nil {
			return out, err
		}
		path, err := filepath.EvalSymlinks(media.SavePath)
		if err != nil {
			return out, err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) || filepath.Base(rel) != rel || strings.Contains(rel, ":") {
			return out, errors.New("outside download directory")
		}
		switch strings.ToLower(filepath.Ext(rel)) {
		case ".mp4", ".m4v", ".webm", ".mov", ".mkv", ".mp3", ".wav", ".m4a", ".ogg", ".aac":
		default:
			return out, errors.New("unsupported file")
		}
		p.file, err = os.Open(path)
		if err != nil {
			return out, err
		}
		p.info, err = p.file.Stat()
		if err != nil || !p.info.Mode().IsRegular() || p.info.Size() == 0 {
			p.file.Close()
			return out, errors.New("invalid file")
		}
		out.Size = p.info.Size()
	} else {
		u, err := url.Parse(media.Url)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return out, errors.New("invalid media URL")
		}
		p.remote = mediaDownloadURL(media, u)
		if raw := media.OtherData["headers"]; raw != "" {
			_ = json.Unmarshal([]byte(raw), &p.headers)
		}
		p.prefix, err = base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(p.prefix) > 131072 {
			return out, errors.New("invalid preview data")
		}
	}
	p.ctx, p.cancel = context.WithCancel(context.Background())
	currentPlayback.Lock()
	defer currentPlayback.Unlock()
	if old := currentPlayback.item; old != nil {
		old.close()
	}
	currentPlayback.item = p
	out.Token = p.token
	return out, nil
}
func (p *playback) close() {
	p.cancel()
	if p.file != nil {
		p.file.Close()
	}
}
func (b *Bind) ClosePlayback(token string) {
	currentPlayback.Lock()
	defer currentPlayback.Unlock()
	if p := currentPlayback.item; p != nil && token == p.token {
		p.close()
		currentPlayback.item = nil
	}
}
func servePlayback(w http.ResponseWriter, r *http.Request) {
	currentPlayback.Lock()
	p := currentPlayback.item
	currentPlayback.Unlock()
	if p == nil || p.token != r.URL.Query().Get("id") || (r.Method != "GET" && r.Method != "HEAD") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if p.file != nil {
		http.ServeContent(w, r, p.info.Name(), p.info.ModTime(), io.NewSectionReader(p.file, 0, p.info.Size()))
		return
	}
	p.stream(w, r)
}

func (p *playback) stream(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, r.Method, p.remote, nil)
	if err != nil {
		http.Error(w, "Invalid source", 400)
		return
	}
	req.Header.Set("Accept-Encoding", "identity")
	if v := r.Header.Get("Range"); v != "" {
		req.Header.Set("Range", v)
	}
	if globalConfig.UserAgent != "" {
		req.Header.Set("User-Agent", globalConfig.UserAgent)
	}
	for key, values := range p.headers {
		if len(values) > 0 && req.Header.Get(key) == "" && key != "Host" {
			req.Header.Set(key, values[0])
		}
	}
	timer := time.AfterFunc(20*time.Second, cancel)
	defer timer.Stop()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, "Source unavailable", 502)
		return
	}
	defer resp.Body.Close()
	var offset int64
	if resp.StatusCode == 206 {
		if _, err = fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-", &offset); err != nil || offset < 0 {
			http.Error(w, "Invalid range", 502)
			return
		}
	} else if resp.StatusCode != 200 {
		http.Error(w, "Source unavailable", resp.StatusCode)
		return
	}
	for _, key := range []string{"Content-Range", "Accept-Ranges", "Content-Length"} {
		if s := resp.Header.Get(key); s != "" {
			w.Header().Set(key, s)
		}
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.WriteHeader(resp.StatusCode)
	if r.Method == "HEAD" {
		return
	}
	buf := make([]byte, 64*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			timer.Reset(20 * time.Second)
			if offset < int64(len(p.prefix)) {
				for i, v := range p.prefix[offset:][:min(n, len(p.prefix)-int(offset))] {
					buf[i] ^= v
				}
			}
			if _, err = w.Write(buf[:n]); err != nil {
				return
			}
			offset += int64(n)
		}
		if readErr != nil {
			return
		}
	}
}
