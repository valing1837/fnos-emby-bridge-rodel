# fnos-emby-bridge-rodel

飞牛影视（fnOS）↔ 小幻影视（RodelPlayer）的 Emby 协议桥接优化版。

本仓库基于 [frilxy/fnos-emby-bridge](https://github.com/frilxy/fnos-emby-bridge) 1.2.2（其 fork 自
[ssabv/fnos-emby-bridge](https://github.com/ssabv/fnos-emby-bridge)）修改，专门针对 **115 网盘 + 小幻影视**
的播放链路做了修复和优化。

> 非官方项目，与飞牛 / 小幻影视官方无关。上游采用 GPL-3.0，本项目同样沿用 GPL-3.0。

## 解决的问题

基于飞牛影视「网盘优先直连播放」+ 115 网盘 + 小幻影视（Windows 2.2612.22.0）实测：

1. **115 网盘下一集经常 403（`115 pmt 3-2`）**
   - 115 对「账号 + 文件」同时只允许约 2 条活跃连接，第 3 条返回
     `403 {"message":"115 pmt 3-2"}`。
   - 小幻影视的 mpv 起播会同时发多个 Range 请求（开头 / 尾部 Cues seek / 正片），
     叠加上 fnOS 侧连接就超限。等旧连接释放后再重试又正常，所以表现为「重试几次能看，下一集又报错」。
2. **首次起播要等 2.5–3.5 秒**
   - 首次调用飞牛 `/v/api/v1/stream` 生成 115 直链要 2.5–3.5 秒，之后 mpv 的尾部 seek 再花 1–2 秒。
3. **远程播放占用 NAS 上行带宽**
   - 原版桥接是「115 → NAS 桥接 → 客户端」中转，远程时受家庭宽带上行限制。
   - 飞牛自己的 App/网页走 FN Connect 时是 302 给客户端直连 115，所以能秒播；
     本项目给桥接补了同款的 115 客户端直连（302）模式。

## 相对上游的改动（1.2.3 → 1.2.7）

| 版本 | 改动 |
|---|---|
| 1.2.3 | `cachedStream` 缓存飞牛 `stream` 响应 10 分钟（对齐 fntv-electron 的 `GetStreamCached`），多个 Range 请求复用同一条直链；夸克分块每次最多回 10MiB，先检查上游状态再写 206 |
| 1.2.4 | 115/408/429/5xx 退避重试（1s/2s/4s，最多 4 次）；新增 `/data/bridge-debug.log` 诊断日志（不含签名 URL/Cookie/token） |
| 1.2.5 | **115 新 Range 请求到来时取消同条目旧上游连接**，同一时刻只占一条 115 连接，规避「115 pmt 3-2」并发配额 |
| 1.2.6 | 详情页 `/Items/{id}` / `PlaybackInfo` 异步预取 `stream` 响应，点播放直接命中缓存，去掉首次取链的 3 秒 |
| 1.2.7 | **115 客户端直连（302）模式**：用客户端 mpv 的 UA 去飞牛取链，返回 `302 Location: <115直链>`，客户端直接向 115 拉流，远程不占 NAS 上行 |

完整记录见 [CHANGELOG.md](CHANGELOG.md)。

## 115 直连模式（1.2.7）开关

开关是一个文件，**改完立即生效，不用重启**：

```bash
# 开启 115 客户端直连（302）
touch /vol1/1000/docker/fnos-emby-bridge/cloud-302

# 关闭，回退到原来的 NAS 代理模式（连接取消 + 预取仍在）
rm /vol1/1000/docker/fnos-emby-bridge/cloud-302
```

也可用环境变量 `CLOUD_302=1` / `CLOUD_302=0`（优先级高于文件）。

要点：

- 115 直链**严格绑定 User-Agent**：同 UA 206，换 UA 403。302 模式用 `r.UserAgent()`
  （小幻 mpv 的 `RodelPlayer/2.2612.22.0 ...`）去调飞牛 `stream` 取链，再用同一个 UA 去 115。
- 302 模式后桥接看不到 115 的响应，`115 pmt 3-2` 的并发控制由客户端自行负责。
  实测 115 + 小幻影视 3 个视频（局域网）正常、飞鼠组网远程秒播。
  若遇到 403，删掉 `cloud-302` 就会回到代理模式（1.2.5 的连接取消逻辑仍生效）。
- 远程入口仍需要一条到 NAS `8096` 的通道：飞鼠组网 / Tailscale / WireGuard / HTTPS 反代均可。
  302 之后视频流量是「客户端 ↔ 115」，NAS 只承担 API 和 302 小流量。

## 部署（Docker，直接换二进制）

典型部署（本项目实测的飞牛环境）：

- 容器名 `fnos-emby-bridge`；镜像 `alpine:3.20`；命令 `/data/bridge`
- 宿主机目录 `/vol1/1000/docker/fnos-emby-bridge` 挂载到容器 `/data`
- 端口 `8096`；环境变量 `FNOS_BASE` / `FNOS_USER` / `FNOS_PASS` / `ADMIN_USER` / `ADMIN_PASS` / `PORT` / `HOST` / `CONFIG_PATH`
- 容器 `restart` 策略 `always`

升级步骤：

```bash
cd /vol1/1000/docker/fnos-emby-bridge
cp -p bridge bridge.bak-$(date +%Y%m%d)
# 把本仓库 release/fnos-emby-bridge-1.2.7-linux-amd64 上传成 bridge.new
chmod 755 bridge.new
mv bridge.new bridge
sudo docker restart fnos-emby-bridge
```

开启远程直连：`touch /vol1/1000/docker/fnos-emby-bridge/cloud-302`。

README 的上游原版说明见 [README.upstream.md](README.upstream.md)；fpk 构建脚本、媒体库/元数据等
上游功能保持原样。

## 从源码构建

需要 Go 1.24+：

```bash
go vet ./...
go test ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" \
  -o fnos-emby-bridge ./cmd/fnos-emby-bridge
```

本仓库附带的差异补丁与二进制：

- [patches/fnos-emby-bridge-1.2.7-cloud-fix.patch](patches/fnos-emby-bridge-1.2.7-cloud-fix.patch)
- [release/fnos-emby-bridge-1.2.7-linux-amd64](release/fnos-emby-bridge-1.2.7-linux-amd64)

## 排障

- 播放链路日志：容器内 `/data/bridge-debug.log`（宿主机 `/vol1/1000/docker/fnos-emby-bridge/bridge-debug.log`），
  记录每次 `handleStream`、Range、上游状态、重试、302、`cachedStream hit` 等，不含签名 query/Cookie/token。
- 修改后先 `go vet ./...` 和 `go test ./...`；`internal/emby` 下有缓存、夸克分块、403 重试、连接取消等回归测试。

## 已验证范围 & 已知边界

- 115 网盘（`cloud_storage_type=3`）
- 小幻影视 Windows 2.2612.22.0（`RodelPlayer/2.2612.22.0 (Windows NT 10.0.26200; x64)`）
- 局域网：连续 3 个视频正常；飞鼠组网远程：秒播
- 115 并发连接配额（账号 + 文件，约 2 条）是网盘侧限制，无法绕过；不要把 302 模式理解为无限制
- 桥接不转码；能否播放取决于客户端解码能力
- 其他云盘（夸克等）保留上游原有路径（缓存 + 分块），未经本仓库重点验证
