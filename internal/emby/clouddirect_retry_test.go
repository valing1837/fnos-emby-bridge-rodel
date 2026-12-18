package emby

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"fnos-emby-bridge/internal/fn"
)

// 115 等网盘偶尔在 seek Range 上返回 403，几百毫秒到几秒后同一请求又恢复。
// serveTransparent 必须退避重试，且在重试成功前不能先写客户端响应头。
func TestServeTransparentRetries403(t *testing.T) {
	var hits int64
	body := []byte("0123456789")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt64(&hits, 1)
		if n == 1 {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("forbidden"))
			return
		}
		if r.Header.Get("Range") != "bytes=0-9" {
			t.Errorf("Range=%q", r.Header.Get("Range"))
		}
		w.Header().Set("Content-Range", "bytes 0-9/10")
		w.Header().Set("Content-Length", "10")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	h := &Handler{}
	req := httptest.NewRequest(http.MethodGet, "http://bridge/Videos/x/stream", nil)
	req.Header.Set("Range", "bytes=0-9")
	rec := httptest.NewRecorder()
	h.serveTransparent(rec, req, &fn.DirectLinkInfo{CloudType: 3, URL: srv.URL}, srv.Client(), map[string]string{})

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status=%d want=206 body=%q", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != string(body) {
		t.Fatalf("body=%q want=%q", rec.Body.String(), string(body))
	}
	if got := atomic.LoadInt64(&hits); got != 2 {
		t.Fatalf("upstream hits=%d want=2 (one 403 then one 206)", got)
	}
}

// 115 同一文件只允许约 2 条活跃连接；小幻 mpv 的新 Range 请求到来时必须
// 取消同一条目的旧上游连接，且旧请求的清理不能误删新请求的登记。
func TestTrackStreamCancelCancelsPrevious(t *testing.T) {
	h := &Handler{}
	ctx1, cancel1 := context.WithCancel(context.Background())
	id1 := h.trackStreamCancel("media-a", cancel1)
	ctx2, cancel2 := context.WithCancel(context.Background())
	id2 := h.trackStreamCancel("media-a", cancel2)

	select {
	case <-ctx1.Done():
	default:
		t.Fatal("previous upstream context was not canceled")
	}
	if id1 == id2 {
		t.Fatalf("ids should differ: %d", id1)
	}

	// 旧请求退出时不能删除新请求的登记
	h.untrackStreamCancel("media-a", id1, cancel1)
	if e := h.streamCancels["media-a"]; e == nil || e.id != id2 {
		t.Fatalf("new entry was removed by old cleanup: %+v", e)
	}
	select {
	case <-ctx2.Done():
		t.Fatal("new upstream context must stay alive")
	default:
	}

	h.untrackStreamCancel("media-a", id2, cancel2)
	if _, ok := h.streamCancels["media-a"]; ok {
		t.Fatal("entry should be removed after its own cleanup")
	}
	select {
	case <-ctx2.Done():
	default:
		t.Fatal("new upstream context should be canceled on cleanup")
	}
}
