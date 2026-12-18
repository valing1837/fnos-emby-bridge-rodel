package emby

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"fnos-emby-bridge/internal/fn"
)

// 复刻 fntv-electron 云盘代理行为（playvideo.go + cloud.go）。
// 云盘直链按 cloud_type 分流：
//   - 115（type=3）：全局限速 1 req/s
//   - 夸克（type=4）：10MiB 固定分块 + 串行（1 并发）边下边播，防风控
//   - 其它（阿里/百度/123）：透明代理透传 + 302 跟随
const (
	chunkSize            = 10 * 1024 * 1024 // 10MiB 固定分块
	maxConcurrentChunks  = 1                // 串行，防网盘风控
	cloudRedirectMaxHops = 3                // 云盘直链 302 最多跟随跳数
)

// 云盘类型常量（飞牛）：1 百度 2 阿里 3 115 4 夸克 5 123
const (
	cloud115Pan = 3
	cloudQuark  = 4
)

// cloudFileCache 按直链 URL 缓存文件大小（探测一次，复用）。
var cloudFileCache struct {
	mu   sync.Mutex
	refs map[string]*int64
}

func init() {
	cloudFileCache.refs = make(map[string]*int64)
}

func cachedFileSize(url string) int64 {
	cloudFileCache.mu.Lock()
	defer cloudFileCache.mu.Unlock()
	if v, ok := cloudFileCache.refs[url]; ok {
		return *v
	}
	return -1
}

func storeFileSize(url string, size int64) {
	cloudFileCache.mu.Lock()
	defer cloudFileCache.mu.Unlock()
	cloudFileCache.refs[url] = &size
}

// probeFileSize 用 bytes=0-0 探测总大小（fntv-electron getMetaInfo 同款）。
func probeFileSize(ctx context.Context, client *http.Client, url string, headers map[string]string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Range", "bytes=0-0")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("probe: unexpected status %d", resp.StatusCode)
	}
	cr := resp.Header.Get("Content-Range") // bytes 0-0/total
	idx := strings.Index(cr, "/")
	if idx < 0 || idx+1 >= len(cr) {
		return 0, fmt.Errorf("probe: bad Content-Range %q", cr)
	}
	total, err := strconv.ParseInt(cr[idx+1:], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("probe: parse total %q", cr[idx+1:])
	}
	return total, nil
}

// serveCloudDirect 处理云盘直链请求：按 cloud_type 选择 115 限速 / 夸克分块 / 透明代理。
func (h *Handler) serveCloudDirect(w http.ResponseWriter, r *http.Request, direct *fn.DirectLinkInfo) {
	client := h.cloudClient()
	streamDebugf("cloudDirect cloud=%d host=%s range=%q", direct.CloudType, urlHostOnly(direct.URL), r.Header.Get("Range"))

	// 拼装上游请求头：cookie + UA（来自飞牛 stream 响应 header，非写死 trim_player）
	upHeaders := map[string]string{}
	if len(direct.Cookies) > 0 {
		upHeaders["Cookie"] = strings.Join(direct.Cookies, "; ")
	}
	if len(direct.UserAgent) > 0 {
		upHeaders["User-Agent"] = direct.UserAgent[0]
	}

	// 115：全局 1 req/s 限速
	if direct.CloudType == cloud115Pan {
		h.lim115.Wait(r.Context())
	}

	// 夸克：10MiB 固定分块 + 串行边下边播（fntv-electron ChunkedProxy）
	if direct.CloudType == cloudQuark {
		h.serveChunked(w, r, direct, client, upHeaders)
		return
	}

	// 其它云盘（阿里/百度/123）：透明代理 + 302 跟随
	h.serveTransparent(w, r, direct, client, upHeaders)
}

// serveChunked 夸克网盘"边下边播"：每个客户端 Range 请求最多向上游取 10MiB。
// 复刻 fntv-electron cloud.go serveMPVRangeSimple：一次只回一小段，mpv 拿完
// 再请求下一段，直链不会被一整部电影长时间占用（长连接在直链过期/风控时会
// 中途断流）。客户端明确要求更小的区间时按客户端区间返回。
func (h *Handler) serveChunked(w http.ResponseWriter, r *http.Request, direct *fn.DirectLinkInfo, client *http.Client, upHeaders map[string]string) {
	// 1) 探测总大小（先查缓存）；探测失败（上游不给 206，常见于风控）退化为透明透传
	size := cachedFileSize(direct.URL)
	if size < 0 {
		probed, err := probeFileSize(r.Context(), client, direct.URL, upHeaders)
		if err != nil {
			h.serveTransparent(w, r, direct, client, upHeaders)
			return
		}
		size = probed
		storeFileSize(direct.URL, size)
	}

	// 2) 解析客户端 Range，并把单次响应限制在 10MiB 内
	start, end, ok := parseClientRange(r.Header.Get("Range"), size)
	if !ok || start >= size {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	if maxEnd := start + chunkSize - 1; end > maxEnd {
		end = maxEnd
	}
	if end >= size {
		end = size - 1
	}

	// 3) 只向上游请求这一小段；拿到上游状态后再写客户端响应头，
	//    避免上游 403 时已经先写了 206 头、错误信息混进媒体流。
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, direct.URL, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	for k, v := range upHeaders {
		req.Header.Set(k, v)
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))

	resp, err := client.Do(req)
	if err != nil {
		if r.Context().Err() != nil {
			return // 客户端断开
		}
		http.Error(w, "upstream error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusPartialContent:
		ct := resp.Header.Get("Content-Type")
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.Copy(w, resp.Body)
	case http.StatusOK:
		// 上游无视 Range 返回全量：丢弃 [0, start) 后只写请求区间
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.WriteHeader(http.StatusPartialContent)
		if _, err := io.CopyN(io.Discard, resp.Body, start); err != nil {
			return
		}
		_, _ = io.CopyN(w, resp.Body, end-start+1)
	default:
		// 上游 403/404/5xx 原样透传，便于客户端重试
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if ct := resp.Header.Get("Content-Type"); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(body)
	}
}

// retryableUpstreamStatus 判断上游状态是否值得短暂退避后重试。
// 115 等网盘偶尔会在 seek Range 请求上返回 403/429，几秒后同一请求就恢复。
func retryableUpstreamStatus(code int) bool {
	switch code {
	case http.StatusForbidden, http.StatusRequestTimeout, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// doTransparentAttempt 发一次上游请求并跟随最多 cloudRedirectMaxHops 跳 302。
func doTransparentAttempt(ctx context.Context, client *http.Client, targetURL, rangeHdr string, upHeaders map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range upHeaders {
		req.Header.Set(k, v)
	}
	if rangeHdr != "" {
		req.Header.Set("Range", rangeHdr)
	}
	for i := 0; i < cloudRedirectMaxHops; i++ {
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			resp.Body.Close()
			if loc == "" {
				return nil, fmt.Errorf("302 with no Location")
			}
			if strings.HasPrefix(loc, "/") {
				loc = req.URL.Scheme + "://" + req.URL.Host + loc
			}
			req, err = http.NewRequestWithContext(ctx, http.MethodGet, loc, nil)
			if err != nil {
				return nil, err
			}
			for k, v := range upHeaders {
				req.Header.Set(k, v)
			}
			if rangeHdr != "" {
				req.Header.Set("Range", rangeHdr)
			}
			continue
		}
		return resp, nil
	}
	return nil, fmt.Errorf("too many redirects")
}

// serveTransparent 阿里/百度/123/115 云盘透明代理：带 Range 直连上游，302 最多 3 跳跟随。
// 上游 403/429/5xx 时短暂退避重试（1s/2s/4s）；重试发生在写客户端响应头之前。
func (h *Handler) serveTransparent(w http.ResponseWriter, r *http.Request, direct *fn.DirectLinkInfo, client *http.Client, upHeaders map[string]string) {
	rangeHdr := r.Header.Get("Range")
	streamDebugf("transparent start cloud=%d host=%s range=%q", direct.CloudType, urlHostOnly(direct.URL), rangeHdr)

	const maxAttempts = 4
	delays := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}
	var lastStatus int
	var lastBody []byte
	var lastContentType string

	for attempt := 0; attempt < maxAttempts; attempt++ {
		resp, err := doTransparentAttempt(r.Context(), client, direct.URL, rangeHdr, upHeaders)
		if err != nil {
			if r.Context().Err() != nil {
				streamDebugf("transparent canceled err=%v", err)
				return
			}
			if attempt < maxAttempts-1 {
				streamDebugf("transparent attempt=%d err=%v wait=%s", attempt+1, err, delays[attempt])
				select {
				case <-time.After(delays[attempt]):
				case <-r.Context().Done():
					return
				}
				continue
			}
			streamDebugf("transparent attempt=%d err=%v giving_up", attempt+1, err)
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		streamDebugf("transparent attempt=%d status=%d range=%q", attempt+1, resp.StatusCode, rangeHdr)

		if retryableUpstreamStatus(resp.StatusCode) && attempt < maxAttempts-1 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			lastStatus, lastBody, lastContentType = resp.StatusCode, body, resp.Header.Get("Content-Type")
			streamDebugf("transparent attempt=%d retryable status=%d body=%q wait=%s", attempt+1, resp.StatusCode, string(body), delays[attempt])
			select {
			case <-time.After(delays[attempt]):
			case <-r.Context().Done():
				return
			}
			continue
		}
		if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			lastStatus, lastBody, lastContentType = resp.StatusCode, body, resp.Header.Get("Content-Type")
			break
		}
		for _, k := range []string{"Content-Type", "Content-Length", "Accept-Ranges", "Content-Range"} {
			if v := resp.Header.Get(k); v != "" {
				w.Header().Set(k, v)
			}
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
		resp.Body.Close()
		streamDebugf("transparent done status=%d range=%q", resp.StatusCode, rangeHdr)
		return
	}

	if lastStatus == 0 {
		lastStatus = http.StatusBadGateway
	}
	if lastContentType != "" {
		w.Header().Set("Content-Type", lastContentType)
	}
	w.WriteHeader(lastStatus)
	_, _ = w.Write(lastBody)
	streamDebugf("transparent giving_up status=%d body=%q", lastStatus, string(lastBody))
}

// cloudClient 返回流式 http.Client（Timeout=0 适配长连接）。
func (h *Handler) cloudClient() *http.Client {
	if h.cloudHTTP == nil {
		h.cloudHTTP = &http.Client{Timeout: 0}
	}
	return h.cloudHTTP
}

// parseClientRange 解析 "bytes=start-end"，无 Range 返回 0/size-1。
// end==-1 表示到文件尾。返回 (start, end, ok)。
func parseClientRange(rangeHdr string, size int64) (int64, int64, bool) {
	if rangeHdr == "" {
		return 0, size - 1, true
	}
	if !strings.HasPrefix(rangeHdr, "bytes=") {
		return 0, -1, false
	}
	spec := strings.TrimPrefix(rangeHdr, "bytes=")
	// 取第一个 range 段（逗号分隔时只处理第一个）
	if comma := strings.Index(spec, ","); comma >= 0 {
		spec = spec[:comma]
	}
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return 0, -1, false
	}
	if parts[0] == "" {
		// suffix form: -N 表示末尾 N 字节
		n, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || n <= 0 {
			return 0, -1, false
		}
		if n >= size {
			n = size
		}
		return size - n, size - 1, true
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 {
		return 0, -1, false
	}
	if parts[1] == "" {
		return start, size - 1, true
	}
	end, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return start, size - 1, true // 越界 end 按到尾处理
	}
	if end > size-1 {
		end = size - 1
	}
	return start, end, true
}
