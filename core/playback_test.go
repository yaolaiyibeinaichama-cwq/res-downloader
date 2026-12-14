package core

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"res-downloader/core/shared"
	"testing"
	"time"
)

func TestPlayback(t *testing.T) {
	old := globalConfig
	defer func() { globalConfig = old }()
	globalConfig = &Config{SaveDirectory: t.TempDir()}
	b := NewBind()
	path := filepath.Join(globalConfig.SaveDirectory, "视频.mp4")
	data := []byte("0123456789abcdef")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	row := shared.MediaInfo{Status: "done", SavePath: path, Size: 175 << 20, Url: "https://invalid.example/expired"}
	check := func(info PlaybackInfo) {
		t.Helper()
		defer b.ClosePlayback(info.Token)
		for _, span := range []string{"bytes=0-3", "bytes=2-8", "bytes=10-", "bytes=-3"} {
			req := httptest.NewRequest("GET", "/api/playback?id="+info.Token, nil)
			req.Header.Set("Range", span)
			got, want := httptest.NewRecorder(), httptest.NewRecorder()
			HandleApi(got, req)
			http.ServeContent(want, req, "v.mp4", time.Time{}, bytes.NewReader(data))
			if got.Code != 206 || got.Header().Get("Content-Range") != want.Header().Get("Content-Range") || !bytes.Equal(got.Body.Bytes(), want.Body.Bytes()) {
				t.Fatalf("%s: %d %q", span, got.Code, got.Body.String())
			}
		}
	}
	info, err := b.OpenPlayback(row, "")
	if err != nil || info.Size != int64(len(data)) {
		t.Fatal(info, err)
	}
	check(info)
	w := httptest.NewRecorder()
	HandleApi(w, httptest.NewRequest("GET", "/api/playback?id="+info.Token, nil))
	if w.Code != 404 {
		t.Fatal("closed preview still accessible")
	}
	row.SavePath = filepath.Join(t.TempDir(), "other.mp4")
	if err := os.WriteFile(row.SavePath, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = b.OpenPlayback(row, ""); err == nil {
		t.Fatal("outside directory")
	}
	key := []byte{1, 2, 3, 4, 5}
	wire := bytes.Clone(data)
	for i, v := range key {
		wire[i] ^= v
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "x=a%2Bb%26c" {
			t.Error("query changed")
		}
		http.ServeContent(w, r, "v.mp4", time.Time{}, bytes.NewReader(wire))
	}))
	defer srv.Close()
	info, err = b.OpenPlayback(shared.MediaInfo{Url: srv.URL + "?x=a%2Bb%26c"}, base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	check(info)
}

func TestPlaybackRealMP4(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("optional ffmpeg")
	}
	old := globalConfig
	defer func() { globalConfig = old }()
	globalConfig = &Config{SaveDirectory: t.TempDir()}
	path := filepath.Join(globalConfig.SaveDirectory, "sample.mp4")
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=24", "-t", "2", "-c:v", "mpeg4", path).CombinedOutput(); err != nil {
		t.Fatalf("create MP4 %v %s", err, out)
	}
	b := NewBind()
	info, err := b.OpenPlayback(shared.MediaInfo{Status: "done", SavePath: path}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer b.ClosePlayback(info.Token)
	srv := httptest.NewServer(http.HandlerFunc(servePlayback))
	defer srv.Close()
	if out, err := exec.Command(ff, "-v", "error", "-xerror", "-ss", "1", "-i", srv.URL+"/api/playback?id="+info.Token, "-frames:v", "3", "-f", "framemd5", "-").CombinedOutput(); err != nil || !bytes.Contains(out, []byte("0,")) {
		t.Fatalf("decode MP4 %v %s", err, out)
	}
}
