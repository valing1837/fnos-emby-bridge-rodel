package emby

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// streamDebugf 把播放链路的诊断信息追加到 /data/bridge-debug.log。
// 容器里 /data 是挂载卷（可读）；本机跑测试时 /data 不存在，自动关闭。
// 也可用 BRIDGE_DEBUG_LOG 指定其它路径。只记录 Range/状态码/主机名，
// 不记录直链的签名 query、Cookie、token 等敏感信息。
var (
	streamDebugMu      sync.Mutex
	streamDebugPath    = detectStreamDebugPath()
	streamDebugStarted bool
)

func detectStreamDebugPath() string {
	if p := os.Getenv("BRIDGE_DEBUG_LOG"); p != "" {
		return p
	}
	if fi, err := os.Stat("/data"); err == nil && fi.IsDir() {
		return "/data/bridge-debug.log"
	}
	// fpk 安装（非 Docker）没有 /data：默认写到应用配置目录（CONFIG_PATH 的同级）。
	if cfg := os.Getenv("CONFIG_PATH"); cfg != "" {
		return filepath.Join(filepath.Dir(cfg), "bridge-debug.log")
	}
	return ""
}

func streamDebugf(format string, args ...any) {
	path := streamDebugPath
	if path == "" {
		return
	}
	streamDebugMu.Lock()
	defer streamDebugMu.Unlock()
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if !streamDebugStarted {
		flags |= os.O_TRUNC
		streamDebugStarted = true
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s ", time.Now().Format("2006-01-02 15:04:05.000"))
	fmt.Fprintf(f, format, args...)
	fmt.Fprintln(f)
}

// urlHostOnly 只取 host，不输出带签名的路径和 query。
func urlHostOnly(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "?"
	}
	return u.Host
}
