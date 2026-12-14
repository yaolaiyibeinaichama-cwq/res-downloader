package core

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"res-downloader/core/shared"
	"strconv"
	"strings"
	"sync"
	"time"
)

type WxFileDecodeResult struct {
	SavePath string
	Message  string
}

type Resource struct {
	mediaMark    sync.Map
	tasks        map[string]*resourceDownload
	tasksMu      sync.Mutex
	emitProgress func(shared.MediaInfo, string, string)
	resType      map[string]bool
	resTypeMux   sync.RWMutex
}

func initResource() *Resource {
	if resourceOnce == nil {
		resourceOnce = &Resource{}
		resourceOnce.resType = resourceOnce.buildResType(globalConfig.MimeMap)
	}
	return resourceOnce
}

func (r *Resource) buildResType(mime map[string]MimeInfo) map[string]bool {
	t := map[string]bool{
		"all": true,
	}

	for _, item := range mime {
		if _, ok := t[item.Type]; !ok {
			t[item.Type] = true
		}
	}

	return t
}

func (r *Resource) mediaIsMarked(key string) bool {
	_, loaded := r.mediaMark.Load(key)
	return loaded
}

func (r *Resource) markMedia(key string) {
	r.mediaMark.Store(key, true)
}

func (r *Resource) getResType(key string) (bool, bool) {
	r.resTypeMux.RLock()
	value, ok := r.resType[key]
	r.resTypeMux.RUnlock()
	return value, ok
}

func (r *Resource) setResType(n []string) {
	r.resTypeMux.Lock()
	for key := range r.resType {
		r.resType[key] = false
	}

	for _, value := range n {
		if _, ok := r.resType[value]; ok {
			r.resType[value] = true
		}
	}
	r.resTypeMux.Unlock()
}

func (r *Resource) clear() {
	r.mediaMark.Clear()
}

func (r *Resource) delete(sign string) {
	r.mediaMark.Delete(sign)
}

type resourceDownload struct {
	*FileDownloader
	done chan struct{}
}

func (r *Resource) cancel(id string) error {
	r.tasksMu.Lock()
	d := r.tasks[id]
	if d == nil {
		r.tasksMu.Unlock()
		return errors.New("task not found")
	}
	d.Cancel()
	r.tasksMu.Unlock()
	<-d.done
	return nil
}

func (r *Resource) download(mediaInfo shared.MediaInfo, decodeStr string) error {
	if globalConfig.SaveDirectory == "" {
		return errors.New("missing save directory")
	}
	if mediaInfo.Id == "" {
		return errors.New("missing download id")
	}
	parsed, err := url.Parse(mediaInfo.Url)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return errors.New("invalid download URL")
	}
	rawUrl := mediaInfo.Url
	fileName := shared.Md5(rawUrl)

	if v := shared.GetFileNameFromURL(rawUrl); v != "" {
		fileName = v
	}

	if mediaInfo.Description != "" {
		fileName = regexp.MustCompile(`[^\w\p{Han}]`).ReplaceAllString(mediaInfo.Description, "")
		fileLen := globalConfig.FilenameLen
		if fileLen <= 0 {
			fileLen = 10
		}

		runes := []rune(fileName)
		if len(runes) > fileLen {
			fileName = string(runes[:fileLen])
		}
	}

	if globalConfig.FilenameTime {
		mediaInfo.SavePath = filepath.Join(globalConfig.SaveDirectory, fileName+"_"+shared.GetCurrentDateTimeFormatted())
	} else {
		mediaInfo.SavePath = filepath.Join(globalConfig.SaveDirectory, fileName)
	}

	if !strings.HasSuffix(mediaInfo.SavePath, mediaInfo.Suffix) {
		mediaInfo.SavePath = mediaInfo.SavePath + mediaInfo.Suffix
	}

	if strings.Contains(rawUrl, "qq.com") {
		if globalConfig.Quality == 1 &&
			strings.Contains(rawUrl, "encfilekey=") &&
			strings.Contains(rawUrl, "token=") {
			queryParams := parsed.Query()
			if queryParams.Has("encfilekey") && queryParams.Has("token") {
				parsed.RawQuery = url.Values{"encfilekey": {queryParams.Get("encfilekey")}, "token": {queryParams.Get("token")}}.Encode()
				rawUrl = parsed.String()
			}
		} else if globalConfig.Quality > 1 && globalConfig.Quality <= 4 && mediaInfo.OtherData["wx_file_formats"] != "" {
			format := strings.Split(mediaInfo.OtherData["wx_file_formats"], "#")
			qualityMap := []string{
				format[0],
				format[len(format)/2],
				format[len(format)-1],
			}
			rawUrl += "&X-snsvideoflag=" + qualityMap[globalConfig.Quality-2]
		}
	}

	headers, _ := r.parseHeaders(mediaInfo)

	downloader := NewFileDownloader(rawUrl, mediaInfo.SavePath, globalConfig.TaskNumber, headers)
	d := &resourceDownload{downloader, make(chan struct{})}
	r.tasksMu.Lock()
	defer r.tasksMu.Unlock()
	if r.tasks == nil {
		r.tasks = make(map[string]*resourceDownload)
	}
	if r.tasks[mediaInfo.Id] != nil {
		downloader.Cancel()
		return errors.New("download already running")
	}
	r.tasks[mediaInfo.Id] = d
	go r.runDownload(d, mediaInfo, decodeStr)
	return nil
}

func (r *Resource) runDownload(d *resourceDownload, mediaInfo shared.MediaInfo, decodeStr string) {
	downloader := d.FileDownloader
	var meter speedMeter
	downloader.onRetry = func() {
		meter = speedMeter{}
		r.progressEventsEmit(mediaInfo, "补分片", shared.DownloadStatusRunning)
	}
	downloader.progressCallback = func(totalDownloaded, totalSize float64, taskID int, taskProgress float64) {
		speed, emit := meter.sample(time.Now(), totalDownloaded)
		if !emit {
			return
		}
		message := fmt.Sprintf("%.0f B", totalDownloaded)
		if totalSize > 0 {
			message = strconv.Itoa(int(totalDownloaded*100/totalSize)) + "%"
		}
		r.sendProgress(mediaInfo, message, shared.DownloadStatusRunning, speed, remainingSeconds(totalDownloaded, totalSize, speed))
	}
	r.progressEventsEmit(mediaInfo, "0%", shared.DownloadStatusRunning)
	err := downloader.Start()
	mediaInfo.SavePath = downloader.FileName
	if err == nil && decodeStr != "" && downloader.ctx.Err() == nil {
		r.progressEventsEmit(mediaInfo, "decrypting in progress", shared.DownloadStatusRunning)
		if decodeErr := r.decodeWxFile(mediaInfo.SavePath, decodeStr); decodeErr != nil {
			err = fmt.Errorf("decryption error: %w", decodeErr)
			_ = os.Remove(mediaInfo.SavePath)
		}
	}
	// 终态与同 ID 的下一次注册串行，旧任务不会再发进度。
	r.tasksMu.Lock()
	defer r.tasksMu.Unlock()
	defer close(d.done)
	defer downloader.Cancel()
	delete(r.tasks, mediaInfo.Id)
	if downloader.ctx.Err() != nil {
		if err == nil {
			_ = os.Remove(mediaInfo.SavePath)
		}
		mediaInfo.SavePath = ""
		r.progressEventsEmit(mediaInfo, "cancelled", shared.DownloadStatusReady)
		return
	}
	if err != nil {
		mediaInfo.SavePath = ""
		r.progressEventsEmit(mediaInfo, err.Error())
		return
	}
	r.progressEventsEmit(mediaInfo, "complete", shared.DownloadStatusDone)
}

func (r *Resource) parseHeaders(mediaInfo shared.MediaInfo) (map[string]string, error) {
	headers := make(map[string]string)

	if hh, ok := mediaInfo.OtherData["headers"]; ok {
		var tempHeaders map[string][]string
		if err := json.Unmarshal([]byte(hh), &tempHeaders); err != nil {
			return headers, fmt.Errorf("parse headers JSON err: %v", err)
		}

		for key, values := range tempHeaders {
			if len(values) > 0 {
				headers[key] = values[0]
			}
		}
	}

	return headers, nil
}

func (r *Resource) wxFileDecode(mediaInfo shared.MediaInfo, fileName, decodeStr string) (string, error) {
	sourceFile, err := os.Open(fileName)
	if err != nil {
		return "", err
	}
	defer sourceFile.Close()
	mediaInfo.SavePath = strings.ReplaceAll(fileName, ".mp4", "_decrypt.mp4")

	destinationFile, err := os.Create(mediaInfo.SavePath)
	if err != nil {
		return "", err
	}
	defer destinationFile.Close()

	_, err = io.Copy(destinationFile, sourceFile)
	if err != nil {
		return "", err
	}
	err = r.decodeWxFile(mediaInfo.SavePath, decodeStr)
	if err != nil {
		return "", err
	}
	return mediaInfo.SavePath, nil
}

func (r *Resource) progressEventsEmit(mediaInfo shared.MediaInfo, args ...string) {
	Status := shared.DownloadStatusError
	Message := "ok"

	if len(args) > 0 {
		Message = args[0]
	}
	if len(args) > 1 {
		Status = args[1]
	}

	r.sendProgress(mediaInfo, Message, Status, 0, -1)
}

func (r *Resource) sendProgress(mediaInfo shared.MediaInfo, message, status string, speed, remaining float64) {
	if r.emitProgress != nil {
		r.emitProgress(mediaInfo, message, status)
		return
	}
	event := map[string]interface{}{
		"Id":       mediaInfo.Id,
		"Status":   status,
		"SavePath": mediaInfo.SavePath,
		"Message":  message,
	}
	if status == shared.DownloadStatusRunning {
		event["SpeedBps"] = speed
		event["RemainingSec"] = remaining
	}
	httpServerOnce.send("downloadProgress", event)
}

func (r *Resource) decodeWxFile(fileName, decodeStr string) error {
	decodedBytes, err := base64.StdEncoding.DecodeString(decodeStr)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(fileName, os.O_RDWR, 0644)
	if err != nil {
		return err
	}
	defer file.Close()

	byteCount := len(decodedBytes)
	fileBytes := make([]byte, byteCount)
	n, err := file.Read(fileBytes)
	if err != nil && err != io.EOF {
		return err
	}

	if n < byteCount {
		byteCount = n
	}

	xorResult := make([]byte, byteCount)
	for i := 0; i < byteCount; i++ {
		xorResult[i] = decodedBytes[i] ^ fileBytes[i]
	}
	_, err = file.Seek(0, 0)
	if err != nil {
		return err
	}

	_, err = file.Write(xorResult)
	if err != nil {
		return err
	}
	return nil
}
