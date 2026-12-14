package core

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestChannelVariants(t *testing.T) {
	value := base64.RawURLEncoding.EncodeToString([]byte("\x0a\x06xWT113\x10\x00\x0a\x06xWT111\x10\x00"))
	u, _ := url.Parse("https://finder.video.qq.com/v?x=%2B&basedata=" + value)
	got := channelVariants(u, "xWT113#bad&query#xWT112")
	if len(got) != 3 || got[2] != u.String()+"&X-snsvideoflag=xWT111" {
		t.Fatal(got)
	}
	u.Host = "notfinder.video.qq.com"
	if len(channelVariants(u, "xWT111")) != 0 {
		t.Fatal("non Channels host")
	}
}
func TestBestVariant(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-0" {
			t.Error("expected one byte")
		}
		n := map[string]int{"/": 15466867, "/hd": 34556392, "/low": 10129623}[r.URL.Path]
		if n == 0 {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-0/%d", n))
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(206)
		w.Write([]byte{1})
	}))
	defer srv.Close()
	h, _ := http.NewRequest("HEAD", srv.URL, nil)
	if bestVariant(context.Background(), srv.Client(), h, []string{srv.URL + "/low", srv.URL + "/hd", srv.URL + "/invalid"}) != srv.URL+"/hd" {
		t.Error("missed best")
	}
	if bestVariant(context.Background(), srv.Client(), h, []string{srv.URL + "/low", srv.URL + "/invalid"}) != srv.URL {
		t.Error("incorrect fallback")
	}
}
