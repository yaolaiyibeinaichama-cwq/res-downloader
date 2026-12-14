package core

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var declaredFormat = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
var embeddedFormat = regexp.MustCompile(`\x0a(?:\x06(xWT[0-9]{3})|\x03(xA[0-9]))\x10`)

// Preserve signed query bytes. Older captures may only have the playback list.
func channelVariants(u *url.URL, specs string) []string {
	host := strings.ToLower(u.Hostname())
	if u.Scheme != "https" || (host != "finder.video.qq.com" && !strings.HasSuffix(host, ".finder.video.qq.com")) || u.Query().Has("X-snsvideoflag") {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(code string) {
		if len(out) >= 12 || seen[code] || !declaredFormat.MatchString(code) {
			return
		}
		seen[code] = true
		v := *u
		v.RawQuery += "&X-snsvideoflag=" + code
		out = append(out, v.String())
	}
	for _, code := range strings.Split(specs, "#") {
		add(code)
	}
	if s := u.Query().Get("basedata"); s != "" && len(s) < 16384 {
		if b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "=")); err == nil {
			for _, m := range embeddedFormat.FindAllSubmatch(b, 12) {
				add(string(m[1]) + string(m[2]))
			}
		}
	}
	return out
}

func variantSize(ctx context.Context, client *http.Client, head *http.Request, raw string) int64 {
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return 0
	}
	req.Header = head.Header.Clone()
	req.Header.Set("Range", "bytes=0-0")
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != 206 || resp.ContentLength > 1 {
		return 0
	}
	mime := strings.ToLower(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mime != "video/mp4" && mime != "application/octet-stream" {
		return 0
	}
	s, ok := strings.CutPrefix(resp.Header.Get("Content-Range"), "bytes 0-0/")
	if !ok {
		return 0
	}
	size, err := strconv.ParseInt(s, 10, 64)
	if err != nil || size <= 0 {
		return 0
	}
	return size
}

// For the same duration, largest file means highest average total bitrate.
func bestVariant(ctx context.Context, client *http.Client, head *http.Request, variants []string) string {
	urls := append([]string{head.URL.String()}, variants...)
	sizes := make([]int64, len(urls))
	jobs := make(chan int, len(urls))
	for i := range urls {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if ctx.Err() != nil {
					return
				}
				sizes[j] = variantSize(ctx, client, head, urls[j])
			}
		}()
	}
	wg.Wait()
	best := 0
	if sizes[0] > 0 {
		for i, n := range sizes {
			if n > sizes[best] {
				best = i
			}
		}
	}
	return urls[best]
}
