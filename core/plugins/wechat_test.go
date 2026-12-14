package plugins

import (
	"io"
	"net/http"
	"net/http/httptest"
	"res-downloader/core/shared"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixture(full bool) (*QqPlugin, chan shared.MediaInfo) {
	var seen sync.Map
	events := make(chan shared.MediaInfo, 10)
	return &QqPlugin{bridge: &shared.Bridge{
		GetVersion: func() string { return "3.1.4" }, GetConfig: func(string) any { return full }, GetResType: func(k string) (bool, bool) { return k == "video", true },
		MediaIsMarked: func(k string) bool { _, ok := seen.Load(k); return ok }, MarkMedia: func(k string) { seen.Store(k, true) },
		TypeSuffix: func(s string) (string, string) {
			if s == "video/mp4" {
				return "video", ".mp4"
			}
			return "stream", "default"
		},
		Send: func(k string, v any) {
			if k == "newResources" {
				events <- v.(shared.MediaInfo)
			}
		},
	}}, events
}
func sample(addr, mime, data string) *http.Response {
	r := httptest.NewRequest("GET", addr, nil)
	return &http.Response{Request: r, Header: http.Header{"Content-Type": {mime}}, StatusCode: 200, Body: io.NopCloser(strings.NewReader(data)), ContentLength: int64(len(data))}
}
func receive(t *testing.T, ch chan shared.MediaInfo) shared.MediaInfo {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(time.Second):
		t.Fatal("missing video")
	}
	return shared.MediaInfo{}
}
func TestWechatFeed(t *testing.T) {
	p, events := fixture(true)
	data := `{"resp":{"data":{"object":[{"objectDesc":{"description":"demo","media":[{"url":"https://a.finder.video.qq.com/get?encfilekey=one","urlToken":"&token=two","fileSize":123,"decodeKey":18446744073709551614}]}}]}}}`
	r := sample("https://channels.weixin.qq.com:443/web/finderPcFlow", "application/json", data)
	p.OnResponse(r, nil)
	got := receive(t, events)
	if got.DecodeKey != "18446744073709551614" || got.Size != 123 || !strings.HasSuffix(got.Url, "&token=two") || got.Description != "demo" {
		t.Fatal(got)
	}
	body, _ := io.ReadAll(r.Body)
	if string(body) != data {
		t.Fatal("response changed")
	}
	if !p.bridge.MediaIsMarked(mediaMark(sample(got.Url, "", "").Request.URL)) {
		t.Fatal("token changed signature")
	}
}
func TestWechatDisplayMetadata(t *testing.T) {
	p, events := fixture(true)
	p.readFeed([]byte(`{"contact":{"nickname":" 视频作者 ","username":"private"},"objectDesc":{"media":[{"url":"https://a.finder.video.qq.com/one","videoPlayLen":61}]}}`), 0)
	meta := receive(t, events).OtherData
	if len(meta) != 3 || meta["wx_channels"] != "1" || meta["wx_author"] != "视频作者" || meta["wx_duration"] != "61" {
		t.Fatal(meta)
	}
	p.handleMedia([]byte(`{"contact":{"nickName":"作者二"},"media":[{"url":"https://a.finder.video.qq.com/two","durationMs":"12500"}]}`), "")
	meta = receive(t, events).OtherData
	if meta["wx_author"] != "作者二" || meta["wx_duration"] != "12.5" {
		t.Fatal(meta)
	}
	p.readFeed([]byte(`{"contact":{"username":"private"},"objectDesc":{"media":[{"url":"https://a.finder.video.qq.com/three","videoPlayLen":0,"duration":"Inf","videoDuration":-1}]}}`), 0)
	meta = receive(t, events).OtherData
	if len(meta) != 1 || meta["wx_channels"] != "1" {
		t.Fatal(meta)
	}
}

func TestWechatDetailsOnly(t *testing.T) {
	p, events := fixture(false)
	data := `{"data":{"object":{"objectDesc":{"media":[{"url":"https://a.finder.video.qq.com/demo"}]}}}}`
	r := sample("https://channels.weixin.qq.com/web/finderPcFlow", "application/json", data)
	p.OnResponse(r, nil)
	if p.bridge.MediaIsMarked(shared.Md5("https://a.finder.video.qq.com/demo")) {
		t.Fatal("list in detail mode")
	}
	r.Request.URL.Path = "/web/finderGetCommentDetail"
	p.OnResponse(r, nil)
	receive(t, events)
}
func TestWechatMP4(t *testing.T) {
	for _, host := range []string{"mpvideo.qpic.cn", "a.finder.video.qq.com"} {
		p, events := fixture(true)
		data := "\x00\x00\x00\x18ftypisomrest"
		r := sample("https://"+host+"/play", "application/octet-stream", data)
		r.StatusCode = 206
		r.Header.Set("Content-Range", "bytes 0-15/3000")
		r.Request.Header.Set("Cookie", "private")
		if p.OnResponse(r, nil) == nil {
			t.Fatal("no match")
		}
		got := receive(t, events)
		if got.Size != 3000 || got.Classify != "video" || strings.Contains(got.OtherData["headers"], "private") {
			t.Fatal(got)
		}
		b, _ := io.ReadAll(r.Body)
		if string(b) != data || r.Header.Get("Content-Type") != "application/octet-stream" {
			t.Fatal("playback modified")
		}
	}
}
func TestWechatOtherBodies(t *testing.T) {
	p, _ := fixture(true)
	for _, s := range []string{"abc", "not an MP4 body"} {
		r := sample("https://mpvideo.qpic.cn/x", "application/octet-stream", s)
		if p.OnResponse(r, nil) != nil {
			t.Fatal("false positive")
		}
		b, _ := io.ReadAll(r.Body)
		if string(b) != s {
			t.Fatal("truncated")
		}
	}
	r := sample("https://res.wx.qq.com/web/web-finder/res/js/renamed.123.js", "application/javascript", `class X{get media () {return this.objectDesc.media}}`)
	p.OnRequest(r.Request, nil)
	p.OnResponse(r, nil)
	b, _ := io.ReadAll(r.Body)
	if !strings.Contains(string(b), "/res-downloader/wechat") || int64(len(b)) != r.ContentLength {
		t.Fatal(string(b))
	}
}
