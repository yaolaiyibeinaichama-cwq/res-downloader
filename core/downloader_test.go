package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"res-downloader/core/shared"
	"sync/atomic"
	"testing"
	"time"
)

func downloadServer(t *testing.T, handler http.HandlerFunc) *FileDownloader {
	t.Helper()
	old := globalConfig
	globalConfig = &Config{SaveDirectory: t.TempDir(), UseHeaders: "default"}
	t.Cleanup(func() { globalConfig = old })
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	fd := NewFileDownloader(server.URL+"/file", filepath.Join(globalConfig.SaveDirectory, "file"), 2, map[string]string{"Range": "bytes=10-", "If-Range": "old"})
	fd.retryDelay = time.Millisecond
	t.Cleanup(fd.Cancel)
	return fd
}

func TestDownloadHeadTimeoutAndRestart(t *testing.T) {
	var calls atomic.Int32
	fd := downloadServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-0" {
			w.WriteHeader(200)
			return
		}
		if r.Header.Get("Range") != "" || r.Header.Get("If-Range") != "" {
			t.Error("stale range headers")
		}
		if r.Method == "HEAD" {
			<-r.Context().Done()
			return
		}
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Length", "10")
			fmt.Fprint(w, "partial")
			return
		}
		fmt.Fprint(w, "good")
	})
	fd.probeTimeout = 100 * time.Millisecond
	fd.progressCallback = func(n, total float64, _ int, _ float64) {
		if n > total {
			t.Errorf("double-counted progress: %v/%v", n, total)
		}
	}
	if err := fd.Start(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(fd.FileName)
	if err != nil || string(got) != "good" || calls.Load() != 2 {
		t.Fatalf("got %q, %v; %d GETs", got, err, calls.Load())
	}
}

func TestDownloadIdleTimeout(t *testing.T) {
	var calls atomic.Int32
	fd := downloadServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" {
			w.WriteHeader(405)
			return
		}
		if r.Header.Get("Range") == "bytes=0-0" {
			w.WriteHeader(200)
			return
		}
		calls.Add(1)
		fmt.Fprint(w, "partial")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	fd.idleTimeout = 100 * time.Millisecond
	if err := fd.Start(); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	if calls.Load() != MaxRetries {
		t.Fatalf("attempts: %d", calls.Load())
	}
	if _, err := os.Stat(fd.FileName); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial file left behind: %v", err)
	}
}

func TestDownloadCancelDuringBody(t *testing.T) {
	started := make(chan struct{})
	fd := downloadServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" || r.Header.Get("Range") == "bytes=0-0" {
			return
		}
		fmt.Fprint(w, "partial")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	fd.progressCallback = func(_, _ float64, _ int, _ float64) { close(started) }
	done := make(chan error, 1)
	go func() { done <- fd.Start() }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("missing progress")
	}
	fd.Cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel failed to interrupt body read")
	}
	if _, err := os.Stat(fd.FileName); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial file left behind: %v", err)
	}
}

func TestEightConcurrentRangesWithoutHead(t *testing.T) {
	data := make([]byte, 8*MinPartSize)
	for i := range data {
		data[i] = byte(i / MinPartSize)
	}
	var started atomic.Int32
	all := make(chan struct{})
	fd := downloadServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" {
			w.WriteHeader(405)
			return
		}
		if r.Header.Get("Range") != "bytes=0-0" {
			if started.Add(1) == 8 {
				close(all)
			}
			select {
			case <-all:
			case <-time.After(3 * time.Second):
				t.Error("eight ranges not concurrent")
				w.WriteHeader(500)
				return
			}
		}
		http.ServeContent(w, r, "file", time.Time{}, bytes.NewReader(data))
	})
	fd.totalTasks = 8
	if err := fd.Start(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(fd.FileName)
	if err != nil || started.Load() != 8 || !bytes.Equal(data, got) {
		t.Fatal("incorrect concurrent download", err)
	}
}

func TestStalledPartAt99Percent(t *testing.T) {
	for _, trickle := range []bool{false, true} {
		t.Run(fmt.Sprintf("trickle=%v", trickle), func(t *testing.T) {
			data := make([]byte, 8*MinPartSize)
			for i := range data {
				data[i] = byte(i % 251)
			}
			cut := len(data) - 32*1024
			var resumed atomic.Bool
			fd := downloadServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					var start, end int
					if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil {
						t.Error("unexpected full restart")
						w.WriteHeader(400)
						return
					}
					if end == len(data)-1 && start == 7*MinPartSize {
						w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
						w.WriteHeader(206)
						w.Write(data[start:cut])
						w.(http.Flusher).Flush()
						if trickle {
							for i := cut; i < cut+50; i++ {
								select {
								case <-r.Context().Done():
									return
								case <-time.After(25 * time.Millisecond):
									w.Write(data[i : i+1])
									w.(http.Flusher).Flush()
								}
							}
						}
						<-r.Context().Done()
						return
					}
					if start >= cut && end == len(data)-1 {
						resumed.Store(true)
					}
				}
				http.ServeContent(w, r, "file", time.Time{}, bytes.NewReader(data))
			})
			fd.totalTasks = 8
			fd.idleTimeout = 300 * time.Millisecond
			retries := 0
			fd.onRetry = func() { retries++ }
			if err := fd.Start(); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(fd.FileName)
			if err != nil || retries != 1 || !resumed.Load() || !bytes.Equal(data, got) {
				t.Fatalf("retry=%d resumed=%v err=%v", retries, resumed.Load(), err)
			}
		})
	}
}

func TestDownloadRange(t *testing.T) {
	data := append(bytes.Repeat([]byte("a"), MinPartSize), bytes.Repeat([]byte("b"), MinPartSize)...)
	for _, fallback := range []bool{false, true} {
		t.Run(fmt.Sprintf("fallback=%v", fallback), func(t *testing.T) {
			fd := downloadServer(t, func(w http.ResponseWriter, r *http.Request) {
				if fallback && r.Header.Get("Range") != "" {
					w.WriteHeader(206)
					fmt.Fprint(w, "wrong")
					return
				}
				http.ServeContent(w, r, "file", time.Time{}, bytes.NewReader(data))
			})
			if err := fd.Start(); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(fd.FileName)
			if err != nil || !bytes.Equal(got, data) || fd.RetryOnError != fallback || fd.IsMultiPart == fallback {
				t.Fatalf("bad range result: len=%d fallback=%v, %v", len(got), fd.RetryOnError, err)
			}
		})
	}
}

func TestResourceSizeUsesTransferThenDisk(t *testing.T) {
	for _, chunked := range []bool{false, true} {
		t.Run(fmt.Sprintf("chunked=%v", chunked), func(t *testing.T) {
			fd := downloadServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "HEAD" {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				if chunked {
					w.(http.Flusher).Flush()
				} else {
					w.Header().Set("Content-Length", "5")
				}
				fmt.Fprint(w, "video")
			})
			fd.totalTasks = 1
			var sizes []float64
			resource := &Resource{emitProgress: func(m shared.MediaInfo, msg, status string) {
				sizes = append(sizes, m.Size)
				if status == shared.DownloadStatusDone {
					stat, err := os.Stat(m.SavePath)
					if err != nil || int64(m.Size) != stat.Size() {
						t.Fatalf("size %v differs from file: %v", m.Size, err)
					}
				}
			}}
			resource.runDownload(&resourceDownload{fd, make(chan struct{})}, shared.MediaInfo{Id: "test", Size: 999}, "")
			wantTotal := float64(5)
			if chunked {
				wantTotal = 0
			}
			if len(sizes) != 3 || sizes[0] != 0 || sizes[1] != wantTotal || sizes[2] != 5 {
				t.Fatalf("start, transfer, done sizes = %v", sizes)
			}
		})
	}
}

func TestResourceCancelAndRetrySameID(t *testing.T) {
	started := make(chan struct{})
	var heads atomic.Int32
	fd := downloadServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" {
			if heads.Add(1) == 1 {
				close(started)
				<-r.Context().Done()
			}
			return
		}
		w.(http.Flusher).Flush()
		fmt.Fprint(w, "new")
	})
	if err := os.WriteFile(fd.FileName, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	events := make(chan string, 32)
	resource := &Resource{emitProgress: func(m shared.MediaInfo, msg, status string) { events <- status + ":" + msg }}
	info := shared.MediaInfo{Id: "same", Url: fd.Url}
	start := func(decode string) {
		t.Helper()
		if err := resource.download(info, decode); err != nil {
			t.Fatal(err)
		}
	}
	next := func() string {
		t.Helper()
		select {
		case event := <-events:
			return event
		case <-time.After(3 * time.Second):
			t.Fatal("missing event")
			return ""
		}
	}
	start("")
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("missing HEAD")
	}
	if resource.download(info, "") == nil {
		t.Fatal("duplicate accepted")
	}
	if err := resource.cancel(info.Id); err != nil {
		t.Fatal(err)
	}
	if next() != "running:0%" || next() != "ready:cancelled" {
		t.Fatal("cancel event order")
	}
	start("!")
	if next() != "running:0%" || next() != "running:3 B" || next() != "running:decrypting in progress" || !bytes.HasPrefix([]byte(next()), []byte("error:")) {
		t.Fatal("failure event order")
	}
	start("")
	if next() != "running:0%" || next() != "running:3 B" || next() != "done:complete" {
		t.Fatal("retry event order")
	}
	if resource.cancel(info.Id) == nil {
		t.Fatal("finished task still registered")
	}
	for path, want := range map[string]string{fd.FileName: "old", fd.FileName + "(1)": "new"} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("%s: %q, %v", path, got, err)
		}
	}
}
