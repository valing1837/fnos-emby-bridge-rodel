package emby_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"fnos-emby-bridge/internal/emby"
	"fnos-emby-bridge/internal/fn"
	"fnos-emby-bridge/internal/mock"
)

// 客户端升级后，详情页预取可能留下旧 UA 绑定的 115 直链。302 前必须检查
// Cookie/返回 UA；不匹配就回退到代理模式（代理会按飞牛返回的 UA/Cookie 取流）。
// 这里不额外探测直链，避免探测请求占用 115 并发配额。
func TestCloud302RejectsMismatchedUAAndFallsBackToProxy(t *testing.T) {
	t.Setenv("CLOUD_302", "1")
	const (
		newUA = "RodelPlayer/2.2612.28.0 (Windows NT 10.0.26200; x64)"
		oldUA = "RodelPlayer/2.2612.22.0 (Windows NT 10.0.26200; x64)"
	)
	fnUA := fn.FnPlayerUA

	cases := []struct {
		name       string
		returnedUA string
		want302    bool
	}{
		{name: "fnOS returns old UA", returnedUA: oldUA, want302: false},
		{name: "clean link still redirects", returnedUA: newUA, want302: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var cdnHits atomic.Int64
			cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				cdnHits.Add(1)
				ua := r.Header.Get("User-Agent")
				allowed := false
				switch r.URL.Path {
				case "/poisoned":
					allowed = ua == oldUA
				case "/working":
					allowed = ua == fnUA
				case "/clean":
					allowed = ua == newUA
				}
				if !allowed {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
				buf := make([]byte, 4096)
				for i := range buf {
					buf[i] = byte(i % 256)
				}
				start, end := parseTestRange(r.Header.Get("Range"), int64(len(buf)))
				w.Header().Set("Content-Type", "video/mp4")
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(buf)))
				w.Header().Set("Content-Length", fmt.Sprint(end-start+1))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(buf[start : end+1])
			}))
			defer cdnSrv.Close()

			fnMux := mock.NewHandler(false, "")
			fnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && r.URL.Path == "/v/api/v1/stream" {
					var req struct {
						Header struct {
							UserAgent []string `json:"User-Agent"`
						} `json:"header"`
					}
					_ = json.NewDecoder(r.Body).Decode(&req)
					requestedUA := ""
					if len(req.Header.UserAgent) > 0 {
						requestedUA = req.Header.UserAgent[0]
					}
					link := cdnSrv.URL + "/working"
					headerUA := fnUA
					if requestedUA == newUA {
						link = cdnSrv.URL + "/poisoned"
						headerUA = tc.returnedUA
						if tc.want302 {
							link = cdnSrv.URL + "/clean"
						}
					}
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]any{
						"code": 0,
						"msg":  "",
						"data": map[string]any{
							"file_stream": map[string]any{
								"guid": "md_fv_001", "file_name": "a.mp4", "size": 10000000, "can_play": 1,
							},
							"cloud_storage_info": map[string]any{
								"cloud_storage_type": 3, // 115
								"valid":              true,
							},
							"header": map[string]any{"User-Agent": []string{headerUA}},
							"direct_link_qualities": []map[string]any{{
								"url":        link,
								"expired_at": 0,
								"resolution": "1080p",
							}},
						},
					})
					return
				}
				fnMux.ServeHTTP(w, r)
			}))
			defer fnSrv.Close()

			client := fn.NewClient(fnSrv.URL)
			if err := client.Login(t.Context(), "u", fn.SHA256Hex("p")); err != nil {
				t.Fatalf("login: %v", err)
			}
			h := emby.NewHandler(client, "fnos-test", "127.0.0.1:8096")
			h.AllowAnonymous = true
			bridge := httptest.NewServer(h.Routes())
			defer bridge.Close()

			noRedirect := &http.Client{
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			}
			req, _ := http.NewRequest(http.MethodGet, bridge.URL+"/Videos/fv_001/Stream?api_key=k", nil)
			req.Header.Set("User-Agent", newUA)
			if tc.want302 {
				req.Header.Set("Range", "bytes=1000000-1000000099")
			} else {
				req.Header.Set("Range", "bytes=0-99")
			}
			resp, err := noRedirect.Do(req)
			if err != nil {
				t.Fatalf("stream request: %v", err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()

			if tc.want302 {
				if resp.StatusCode != http.StatusFound {
					t.Fatalf("status=%d want 302", resp.StatusCode)
				}
				if loc := resp.Header.Get("Location"); !strings.HasSuffix(loc, "/clean") {
					t.Fatalf("Location=%q want clean link", loc)
				}
				if cdnHits.Load() != 0 {
					t.Fatalf("302 path must not probe CDN first; hits=%d", cdnHits.Load())
				}
				return
			}
			if resp.StatusCode == http.StatusFound {
				t.Fatalf("got bare 302 to %q; expected proxy fallback", resp.Header.Get("Location"))
			}
			if resp.StatusCode != http.StatusPartialContent {
				t.Fatalf("status=%d body=%q", resp.StatusCode, body)
			}
			if len(body) != 100 {
				t.Fatalf("body len=%d want 100", len(body))
			}
			if cdnHits.Load() == 0 {
				t.Fatal("CDN was never hit")
			}
		})
	}
}
