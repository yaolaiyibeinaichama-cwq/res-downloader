package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	MaxRetries  = 3               // 最大重试次数
	RetryDelay  = 3 * time.Second // 重试延迟
	MinPartSize = 1 * 1024 * 1024 // 最小分片大小（1MB）
)

type ProgressCallback func(totalDownloaded float64, totalSize float64, taskID int, taskProgress float64)

type ProgressChan struct {
	retrying bool
	taskID   int
	bytes    int64
	total    int64
}

type DownloadTask struct {
	taskID         int
	rangeStart     int64
	rangeEnd       int64
	downloadedSize int64
}

type FileDownloader struct {
	Url                                   string
	Referer                               string
	ProxyUrl                              *url.URL
	FileName                              string
	File                                  *os.File
	totalTasks                            int
	TotalSize                             int64
	IsMultiPart                           bool
	RetryOnError                          bool
	Headers                               map[string]string
	DownloadTaskList                      []*DownloadTask
	progressCallback                      ProgressCallback
	onRetry                               func()
	variants                              []string
	ctx                                   context.Context
	cancelFunc                            context.CancelFunc
	client                                *http.Client
	probeTimeout, idleTimeout, retryDelay time.Duration
}

func NewFileDownloader(url, filename string, totalTasks int, headers map[string]string) *FileDownloader {
	ctx, cancelFunc := context.WithCancel(context.Background())
	if headers == nil {
		headers = make(map[string]string)
	}
	return &FileDownloader{
		probeTimeout: 8 * time.Second, idleTimeout: 30 * time.Second, retryDelay: RetryDelay,
		Url:              url,
		FileName:         filename,
		totalTasks:       totalTasks,
		IsMultiPart:      false,
		RetryOnError:     false,
		TotalSize:        0,
		Headers:          headers,
		DownloadTaskList: make([]*DownloadTask, 0),
		ctx:              ctx,
		cancelFunc:       cancelFunc,
	}
}

func (fd *FileDownloader) buildClient() *http.Client {
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		DisableCompression:    true,
		MaxIdleConnsPerHost:   100,
		IdleConnTimeout:       90 * time.Second,
	}
	if fd.ProxyUrl != nil {
		transport.Proxy = http.ProxyURL(fd.ProxyUrl)
	}
	return &http.Client{
		Transport: transport,
	}
}

var forbiddenDownloadHeaders = map[string]struct{}{
	"accept-encoding":   {},
	"content-length":    {},
	"host":              {},
	"connection":        {},
	"keep-alive":        {},
	"proxy-connection":  {},
	"transfer-encoding": {},

	"sec-fetch-site":     {},
	"sec-fetch-mode":     {},
	"sec-fetch-dest":     {},
	"sec-fetch-user":     {},
	"sec-ch-ua":          {},
	"sec-ch-ua-mobile":   {},
	"sec-ch-ua-platform": {},

	"if-none-match":     {},
	"if-modified-since": {},

	"x-forwarded-for": {},
	"x-real-ip":       {},
}

func (fd *FileDownloader) setHeaders(request *http.Request) {
	for key, value := range fd.Headers {
		if strings.EqualFold(key, "Range") || strings.EqualFold(key, "If-Range") || strings.EqualFold(key, "Accept-Encoding") {
			continue
		}
		if globalConfig.UseHeaders == "default" {
			lk := strings.ToLower(key)
			if _, forbidden := forbiddenDownloadHeaders[lk]; forbidden {
				continue
			}
			request.Header.Set(key, value)
			continue
		}

		if strings.Contains(globalConfig.UseHeaders, key) {
			request.Header.Set(key, value)
		}
	}
}

func (fd *FileDownloader) init() error {
	parsedURL, err := url.Parse(fd.Url)
	if err != nil {
		return fmt.Errorf("parse URL failed: %w", err)
	}
	if parsedURL.Scheme != "" && parsedURL.Host != "" {
		fd.Referer = parsedURL.Scheme + "://" + parsedURL.Host + "/"
	}

	if globalConfig.DownloadProxy && globalConfig.UpstreamProxy != "" && !strings.Contains(globalConfig.UpstreamProxy, globalConfig.Port) {
		proxyURL, err := url.Parse(globalConfig.UpstreamProxy)
		if err == nil {
			fd.ProxyUrl = proxyURL
		}
	}

	fd.client = fd.buildClient()
	ctx, cancel := context.WithTimeout(fd.ctx, fd.probeTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, "HEAD", fd.Url, nil)
	if err != nil {
		return fmt.Errorf("create HEAD request failed: %w", err)
	}

	if _, ok := fd.Headers["User-Agent"]; !ok {
		fd.Headers["User-Agent"] = globalConfig.UserAgent
	}
	if _, ok := fd.Headers["Referer"]; !ok {
		fd.Headers["Referer"] = fd.Referer
	}

	fd.setHeaders(request)
	if len(fd.variants) != 0 {
		fd.Url = bestVariant(ctx, fd.client, request, fd.variants)
		if err := fd.ctx.Err(); err != nil {
			return err
		}
		cancel()
		headCtx, stop := context.WithTimeout(fd.ctx, fd.probeTimeout)
		defer stop()
		request = request.Clone(headCtx)
		request.URL, err = url.Parse(fd.Url)
		if err != nil {
			return err
		}
	}

	// HEAD 只是分片探测，部分源只允许 GET。
	fd.TotalSize = -1
	if resp, err := fd.client.Do(request); err == nil {
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK && resp.ContentLength > 0 {
			fd.TotalSize = resp.ContentLength
			fd.IsMultiPart = fd.totalTasks != 1 && strings.EqualFold(resp.Header.Get("Accept-Ranges"), "bytes") && fd.TotalSize >= 2*MinPartSize
		}
	}
	// Some CDNs omit Accept-Ranges or reject HEAD but support byte ranges.
	if fd.totalTasks != 1 && !fd.IsMultiPart && (fd.TotalSize < 0 || fd.TotalSize >= 2*MinPartSize) && fd.ctx.Err() == nil {
		fd.probeRange(request)
	}
	if err := fd.ctx.Err(); err != nil {
		return err
	}

	dir := filepath.Dir(fd.FileName)
	if err := os.MkdirAll(dir, os.ModePerm); err != nil {
		return fmt.Errorf("create directory failed: %w", err)
	}

	// 原子占用文件名，避免并发同名任务相互覆盖或误删。
	ext := filepath.Ext(fd.FileName)
	base := strings.TrimSuffix(fd.FileName, ext)
	for i := 1; ; i++ {
		if err := fd.ctx.Err(); err != nil {
			return err
		}
		fd.File, err = os.OpenFile(fd.FileName, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0644)
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		fd.FileName = fmt.Sprintf("%s(%d)%s", base, i, ext)
	}
}

func (fd *FileDownloader) probeRange(head *http.Request) {
	ctx, cancel := context.WithTimeout(fd.ctx, fd.probeTimeout)
	defer cancel()
	req := head.Clone(ctx)
	req.Method = http.MethodGet
	req.Header.Set("Range", "bytes=0-0")
	resp, err := fd.client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return
	}
	s, ok := strings.CutPrefix(resp.Header.Get("Content-Range"), "bytes 0-0/")
	size, err := strconv.ParseInt(s, 10, 64)
	if ok && err == nil && size >= 2*MinPartSize {
		fd.TotalSize, fd.IsMultiPart = size, true
	}
}

func (fd *FileDownloader) createDownloadTasks() {
	if fd.IsMultiPart {
		if fd.totalTasks <= 0 {
			fd.totalTasks = 4
		}
		eachSize := fd.TotalSize / int64(fd.totalTasks)
		if eachSize < MinPartSize {
			fd.totalTasks = int(fd.TotalSize / MinPartSize)
			if fd.totalTasks < 1 {
				fd.totalTasks = 1
			}
			eachSize = fd.TotalSize / int64(fd.totalTasks)
		}

		for i := 0; i < fd.totalTasks; i++ {
			start := eachSize * int64(i)
			end := eachSize*int64(i+1) - 1
			if i == fd.totalTasks-1 {
				end = fd.TotalSize - 1
			}
			fd.DownloadTaskList = append(fd.DownloadTaskList, &DownloadTask{
				taskID:     i,
				rangeStart: start,
				rangeEnd:   end,
			})
		}
	} else {
		fd.totalTasks = 1
		rangeEnd := int64(-1)
		if fd.TotalSize > 0 {
			rangeEnd = fd.TotalSize - 1
		}
		fd.DownloadTaskList = append(fd.DownloadTaskList, &DownloadTask{
			taskID:     0,
			rangeStart: 0,
			rangeEnd:   rangeEnd,
		})
	}
}

func (fd *FileDownloader) startDownload() error {
	ctx, cancel := context.WithCancelCause(fd.ctx)
	defer cancel(nil)
	wg := &sync.WaitGroup{}
	progressChan := make(chan ProgressChan, len(fd.DownloadTaskList))

	for _, task := range fd.DownloadTaskList {
		wg.Add(1)
		go func(task *DownloadTask) {
			defer wg.Done()
			if err := fd.startDownloadTask(ctx, progressChan, task); err != nil {
				cancel(err)
			}
		}(task)
	}

	go func() {
		wg.Wait()
		close(progressChan)
	}()

	// 使用绝对进度，单流重试可回退；先排空进度再降级或发终态。
	positions := make([]int64, len(fd.DownloadTaskList))
	var downloaded int64
	for p := range progressChan {
		if p.retrying {
			if fd.onRetry != nil && ctx.Err() == nil {
				fd.onRetry()
			}
			continue
		}
		downloaded += p.bytes - positions[p.taskID]
		positions[p.taskID] = p.bytes
		if fd.progressCallback != nil && ctx.Err() == nil {
			size := p.total
			if fd.IsMultiPart {
				task := fd.DownloadTaskList[p.taskID]
				size = task.rangeEnd - task.rangeStart + 1
			}
			var percent float64
			if size > 0 {
				percent = float64(p.bytes) * 100 / float64(size)
			}
			fd.progressCallback(float64(downloaded), float64(p.total), p.taskID, percent)
		}
	}

	if err := context.Cause(ctx); err != nil {
		if fd.ctx.Err() == nil && fd.IsMultiPart {
			// 降级
			fd.RetryOnError = true
			fd.DownloadTaskList = []*DownloadTask{}
			fd.totalTasks = 1
			fd.IsMultiPart = false
			fd.createDownloadTasks()
			return fd.startDownload()
		}
		return err
	}
	if downloaded == 0 {
		return errors.New("empty download")
	}
	return nil
}

var errRange = errors.New("invalid range response")

func (fd *FileDownloader) startDownloadTask(ctx context.Context, progressChan chan ProgressChan, task *DownloadTask) error {
	for attempt := 1; ; attempt++ {
		err := fd.doDownloadTask(ctx, progressChan, task)
		if err == nil || errors.Is(err, errRange) || attempt == MaxRetries {
			return err
		}
		if fd.IsMultiPart && ctx.Err() == nil {
			progressChan <- ProgressChan{retrying: true}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(fd.retryDelay):
		}
	}
}

func (fd *FileDownloader) doDownloadTask(parent context.Context, progressChan chan ProgressChan, task *DownloadTask) error {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	if err := ctx.Err(); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, "GET", fd.Url, nil)
	if err != nil {
		return fmt.Errorf("create request failed: %w", err)
	}
	fd.setHeaders(request)

	rangeStart := task.rangeStart + task.downloadedSize
	if fd.IsMultiPart {
		rangeHeader := fmt.Sprintf("bytes=%d-%d", rangeStart, task.rangeEnd)
		request.Header.Set("Range", rangeHeader)
	} else {
		// GET 从头重传，不得把新响应追加到旧的半截文件。
		task.downloadedSize = 0
		if err := fd.File.Truncate(0); err != nil {
			return err
		}
	}

	// 每次收到数据都延长空闲期限，不限制大文件的总下载时间。
	timer := time.AfterFunc(fd.idleTimeout, func() { cancel(context.DeadlineExceeded) })
	defer timer.Stop()
	resp, err := fd.client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("send request failed: %w", err)
	}
	defer resp.Body.Close()
	timer.Reset(fd.idleTimeout)

	total := fd.TotalSize
	expected := total
	if fd.IsMultiPart {
		expected = task.rangeEnd - task.rangeStart + 1
		want := fmt.Sprintf("bytes %d-%d/%d", rangeStart, task.rangeEnd, total)
		if resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Content-Range") != want {
			return errRange
		}
	} else {
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("unexpected status code: %d", resp.StatusCode)
		}
		if resp.ContentLength == 0 {
			return errors.New("empty download")
		}
		if resp.ContentLength > 0 {
			total = resp.ContentLength
			expected = total
		}
	}

	buf := make([]byte, 32*1024)
	// A trickle of bytes can keep the idle timer alive indefinitely. Require
	// a small amount of useful progress per window on resumable parts.
	windowStart, windowBytes := time.Now(), task.downloadedSize
	for {
		n, err := resp.Body.Read(buf)
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if n > 0 {
			timer.Reset(fd.idleTimeout)
			writeSize := int64(n)
			if expected >= 0 && task.downloadedSize+writeSize > expected {
				return errors.New("oversized response")
			}
			offset := task.rangeStart + task.downloadedSize
			_, writeErr := fd.File.WriteAt(buf[:writeSize], offset)
			if writeErr != nil {
				return fmt.Errorf("write file failed at offset %d: %w", offset, writeErr)
			}

			task.downloadedSize += writeSize
			progressChan <- ProgressChan{taskID: task.taskID, bytes: task.downloadedSize, total: total}
			if fd.IsMultiPart && task.downloadedSize == expected {
				return nil
			}
			if fd.IsMultiPart && time.Since(windowStart) >= fd.idleTimeout {
				if task.downloadedSize-windowBytes < 4096 {
					return context.DeadlineExceeded
				}
				windowStart, windowBytes = time.Now(), task.downloadedSize
			}
		}

		if err != nil {
			if err == io.EOF {
				if expected >= 0 && task.downloadedSize != expected {
					return io.ErrUnexpectedEOF
				}
				return nil
			}
			return fmt.Errorf("read response failed: %w", err)
		}
	}
}

func (fd *FileDownloader) Start() error {
	defer func() {
		if fd.client != nil {
			fd.client.CloseIdleConnections()
		}
	}()
	if err := fd.init(); err != nil {
		return err
	}
	fd.createDownloadTasks()

	err := fd.startDownload()

	if closeErr := fd.File.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = fd.ctx.Err()
	}
	if err != nil {
		_ = os.Remove(fd.FileName)
	}

	return err
}

func (fd *FileDownloader) Cancel() {
	if fd.cancelFunc != nil {
		fd.cancelFunc()
	}
}
