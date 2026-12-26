# fnos-emby-bridge-rodel

[![Build](https://github.com/valing1837/fnos-emby-bridge-rodel/actions/workflows/build.yml/badge.svg?branch=main)](https://github.com/valing1837/fnos-emby-bridge-rodel/actions/workflows/build.yml)
[![Latest release](https://img.shields.io/github/v/release/valing1837/fnos-emby-bridge-rodel)](https://github.com/valing1837/fnos-emby-bridge-rodel/releases)
[![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-blue.svg)](LICENSE)

[English](README.md) | **简体中文**

飞牛影视（fnOS）的 Emby 协议桥接优化版，针对 **115 网盘 + 小幻影视（RodelPlayer）** 的播放链路做了修复与优化。

本项目基于 [frilxy/fnos-emby-bridge](https://github.com/frilxy/fnos-emby-bridge) v1.2.2（其 fork 自
[ssabv/fnos-emby-bridge](https://github.com/ssabv/fnos-emby-bridge)），沿用 GPL-3.0 许可证。
与飞牛官方、小幻影视官方无关。

## 目录

- [概述](#概述)
- [背景](#背景)
- [相对上游的改动](#相对上游的改动)
- [工作原理](#工作原理)
- [安装](#安装)
- [安装后的客户端连接](#安装后的客户端连接)
- [配置](#配置)
- [诊断](#诊断)
- [从源码构建](#从源码构建)
- [兼容性与限制](#兼容性与限制)
- [故障排查](#故障排查)
- [贡献](#贡献)
- [许可证与致谢](#许可证与致谢)

## 概述

本仓库提供一个打过补丁的 `fnos-emby-bridge` 构建，目标是在保持上游 Emby 协议兼容性的同时，
让 115 网盘在 小幻影视 中的播放稳定、快速地起播。

优化覆盖三个方面：

- **115 播放稳定性** —— 规避 115 并发连接配额导致的 `115 pmt 3-2` 403。
- **起播速度** —— 隐藏飞牛 `/v/api/v1/stream` 首次取链的等待时间。
- **远程播放不占 NAS 上行** —— 可选的 302 客户端直连模式，由播放器直接向 115 拉流。

桥接仍可供任何 Emby 兼容客户端使用；本文的验证目标是 Windows 版小幻影视。

## 背景

飞牛影视通过 `stream` 接口把 115 网盘文件作为有时效的直链返回；`fnos-emby-bridge` 再把飞牛接口
转换成 Emby 协议给第三方播放器。上游桥接采用 NAS 代理转发。在 小幻影视 + 115 网盘 的组合下
观察到以下问题：

1. **下一集经常 `403 115 pmt 3-2`**

   115 对「同一账号 + 同一文件」的并发连接数有限制（约 2 条活跃连接）。小幻影视的 mpv 一次
   播放会发出多个 Range 请求（文件头、读 MKV Cues 的尾部 seek、正文），叠加飞牛侧的连接就
   会超限。等连接释放后再试又正常，所以表现为「重试几次能看，下一集又报错」。

2. **首次起播要等 2.5–3.5 秒**

   首次调用飞牛 `/v/api/v1/stream` 生成 115 直链需要 2.5–3.5 秒，之后 mpv 的尾部 seek 还要
   1–2 秒。

3. **远程播放占用家庭上行**

   上游代理模式下流量是「115 → NAS → 播放器」。飞牛自己的 App/网页走的是 302 直连，播放器
   直接连 115。本项目给桥接补了可选的对等模式。

更多测量与实现细节见 [docs/115-optimization.md](docs/115-optimization.md)。

## 相对上游的改动

| 版本 | 改动 |
|---|---|
| 1.2.3 | `cachedStream` 缓存飞牛 `stream` 响应 10 分钟（对齐 fntv-electron 的 `GetStreamCached`），多个 Range 请求复用一条直链；夸克分块每次最多 10MiB，写 206 之前先检查上游状态 |
| 1.2.4 | 403/408/429/5xx 退避重试（1s/2s/4s，最多 4 次）；新增 `/data/bridge-debug.log` 诊断日志（不含签名 URL/Cookie/token） |
| 1.2.5 | 115 的新 Range 请求会取消同一条目的旧上游连接，同一时刻只占一条 115 连接 |
| 1.2.6 | 详情页 `/Items/{id}` / `PlaybackInfo` 异步预取 `stream` 响应，点播放直接命中缓存 |
| 1.2.7 | 可选的 **115 客户端直连（302）模式**：用播放器自己的 User-Agent 去飞牛取链，返回 `302 Location: <115直链>`，播放器直接向 115 拉流 |
| 1.2.8 | FPK 安装向导新增「配置存放位置」(`wizard_config_dir`，留空用飞牛默认 `TRIM_PKGETC`)；安装向导的连接/账号写入 `bridge.env`；FPK 环境变量白名单支持 `CLOUD_302` / `BRIDGE_DEBUG_LOG`；文档改为 FPK 优先 |
| 1.2.9 | FPK 安装向导改为 5 步引导，每步都有说明（配置存放位置、飞牛影视连接、桥接后台账号、115 客户端直连 302 模式、确认安装）；新增 `wizard_cloud_302` 选项（默认启用）及配置向导的 302 切换 |
| 1.2.10 | 修复小幻影视升级后单集 403：详情页预取只在记住的 UA 与当前请求 UA 一致时使用；返回 115 的 302 前检查 Cookie/UA，并用播放器 UA 探测直链，不可用时自动回退代理 |
| 1.2.11 | 修复 115 客户端直连（302）的并发 403 重试：`bytes=0-` 和文件尾部小范围读取走桥接代理，正文 Range 继续 302 直连 115；移除额外的 1 字节探测请求 |

完整记录见 [CHANGELOG.md](CHANGELOG.md)。

## 工作原理

默认 **代理模式**（1.2.5 起）：

```text
小幻影视 ──HTTP──> fnos-emby-bridge :8096 ──HTTPS──> 115 CDN
                        │
                        └─ 同一时刻只保留同一条目的一条上游连接
```

可选的 **115 客户端直连模式**（1.2.7+；Docker 用 `/data/cloud-302`、FPK 用 `<config dir>/cloud-302`，或 `CLOUD_302=1`）：

```text
小幻影视 ──HTTP──> fnos-emby-bridge :8096 ──302──> 115 CDN
                                                     ▲
                          播放器直接从 115 拉流 ────┘
```

302 模式下桥接只处理元数据和重定向，视频字节由播放器从 115 直接下载。115 直链严格绑定
请求时的 User-Agent：桥接因此用播放器的 `User-Agent`（例如小幻影视发送
`RodelPlayer/2.2612.28.0 (...)`）去调飞牛 `stream`，而不是使用固定的 UA。1.2.10 起，
旧客户端版本记住的 UA 不会再用于预取；飞牛返回的 Cookie/UA 必须与播放器一致。1.2.11
起，起播头部 `bytes=0-` 和文件尾部的小范围读取走桥接代理，正文 Range 继续 302 直连
115；这样既避开 115 的同一文件并发连接限制，又不让视频正文经过 NAS 上行。不再额外
发起探测请求。

## 安装

支持两种安装方式：**飞牛应用（FPK）是推荐方式**，适合飞牛用户；Docker 是通用备选。

### 飞牛应用（FPK，推荐）

1. 在 [Releases](https://github.com/valing1837/fnos-emby-bridge-rodel/releases) 页面下载
   最新的 `fnos-emby-bridge-<版本>.fpk`。
2. 打开飞牛网页版 →「应用中心 → 手动安装」，上传 `.fpk`，按安装向导填写：
   - **飞牛影视地址** —— 如 `http://192.168.1.10:8005`（用局域网 IP，不能用 127.0.0.1）
   - **飞牛影视账号 / 密码**
   - **桥接后台账号 / 密码** —— 只用于桥接自己的后台 `http://<NAS_IP>:8096/admin`，
     与飞牛影视账号无关
   - **配置存放目录**（`wizard_config_dir`，1.2.8 新增）—— NAS 上的绝对路径，用于保存
     `bridge.env`、`admin.pass` 和 `bridge-config.json`；安装时会自动创建。留空则使用
     飞牛默认应用配置目录（`TRIM_PKGETC`）。
3. 安装完成后打开 `http://<NAS_IP>:8096/admin` 确认配置。
4. 要启用 115 客户端直连（302）模式：在配置目录的 `bridge.env` 中设置 `CLOUD_302=1`，或在
   该目录创建 `cloud-302` 文件，然后重启应用；删除该文件 / 设置 `CLOUD_302=0` 回退代理模式。

### Docker（通用备选）

下面以通用 Linux 路径 `/opt/fnos-emby-bridge` 为例，任何目录都可以，只要挂载到容器内
`/data` 即可。

```bash
sudo mkdir -p /opt/fnos-emby-bridge
sudo curl -L -o /opt/fnos-emby-bridge/bridge \
  https://github.com/valing1837/fnos-emby-bridge-rodel/releases/download/v1.2.11/fnos-emby-bridge-1.2.11-linux-amd64
sudo chmod 755 /opt/fnos-emby-bridge/bridge

sudo docker run -d --name fnos-emby-bridge --restart unless-stopped \
  -p 8096:8096 \
  -e FNOS_BASE=http://<NAS_IP>:8005 \
  -e FNOS_USER=<fnOS user> \
  -e FNOS_PASS=<fnOS password> \
  -e ADMIN_USER=admin \
  -e ADMIN_PASS=<strong password> \
  -e PORT=8096 \
  -e CONFIG_PATH=/data/bridge-config.json \
  -v /opt/fnos-emby-bridge:/data \
  alpine:3.20 /data/bridge
```

或者用 Docker Compose：

```yaml
services:
  fnos-emby-bridge:
    image: alpine:3.20
    container_name: fnos-emby-bridge
    command: ["/data/bridge"]
    restart: unless-stopped
    ports:
      - "8096:8096"
    environment:
      FNOS_BASE: http://<NAS_IP>:8005
      FNOS_USER: <fnOS user>
      FNOS_PASS: <fnOS password>
      ADMIN_USER: admin
      ADMIN_PASS: <strong password>
      PORT: "8096"
      CONFIG_PATH: /data/bridge-config.json
    volumes:
      - /opt/fnos-emby-bridge:/data
```

Docker 中开启 115 客户端直连：`touch /opt/fnos-emby-bridge/cloud-302`；回退：
`rm /opt/fnos-emby-bridge/cloud-302`。开关在下一次请求时生效，无需重启容器。

### 其他部署方式

原始 fnOS/fpk 文档及环境变量见 [docs/UPSTREAM_README.md](docs/UPSTREAM_README.md)；
上游的构建脚本和 fpk 打包结构保持不变。

Release 附件：`fnos-emby-bridge-<版本>.fpk`（飞牛应用）、
`fnos-emby-bridge-<版本>-linux-amd64`（Docker 二进制）、
`fnos-emby-bridge-<版本>-cloud-fix.patch`（源码差异）、`SHA256SUMS`。

## 安装后的客户端连接

FPK 安装完成后，在 小幻影视（或其他 Emby 兼容客户端）里添加 Emby 服务器：

- **服务器地址**：`http://<NAS_IP>:8096`
- **账号 / 密码**：用**飞牛影视的账号密码**（和安装向导里填的飞牛影视账号一致）
- 向导里设置的**桥接后台账号**只用于 `http://<NAS_IP>:8096/admin` 的管理页面，不是客户端登录账号
- 远程播放时把 `<NAS_IP>` 换成 飞鼠组网 / Tailscale / WireGuard 的地址（或 HTTPS 反代域名）


## 配置

标准桥接环境变量与上游一致；本项目新增或修改的配置：

| 配置 | 默认值 | 说明 |
|---|---|---|
| `cloud-302`（文件） | 不存在 → 代理模式 | 文件存在即启用 115 客户端直连（302）模式。Docker：`/data/cloud-302`；FPK：`<配置目录>/cloud-302` |
| `CLOUD_302`（环境变量） | 未设置 | `1`/`true` 开启，`0`/`false` 关闭，优先级高于文件 |
| `BRIDGE_DEBUG_LOG`（环境变量） | `/data` 存在时默认 `/data/bridge-debug.log`；否则 `<配置目录>/bridge-debug.log`（FPK） | 诊断日志路径 |
| `wizard_config_dir`（FPK 安装向导） | 留空 → `TRIM_PKGETC` | 配置存放目录（`bridge.env` / `admin.pass` / `bridge-config.json`），记录在 `<TRIM_PKGETC>/config-dir` |

### 诊断日志格式

`bridge-debug.log` 按请求记录：`handleStream`、`cachedStream ... hit=`、
`transparent attempt/status`、`302`、`prefetch start/done` 及连接取消事件。
不含签名 URL 的 query、Cookie 或 token。

## 诊断

在 NAS 上查看：

```bash
tail -n 100 /opt/fnos-emby-bridge/bridge-debug.log   # Docker；FPK：<配置目录>/bridge-debug.log
```

典型日志：

- `cachedStream ... hit=true` —— 命中了 10 分钟的 stream 响应缓存。
- `stream cancel previous media=...` —— 已取消同一条目的旧 115 上游连接（1.2.5）。
- `transparent attempt=1 status=206` —— 115 直链返回正常的部分内容响应。
- `302 media=... host=cdnfhnfile.115cdn.net` —— 已发出客户端直连重定向（1.2.7+）。

302 模式下桥接看不到 115 的响应；客户端侧的 403 只会出现在播放器日志里。删除
`cloud-302` 即立即回到代理模式。

## 从源码构建

要求：Go 1.24 或更高、Git。

```bash
go vet ./...
go test ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -ldflags="-s -w" -o fnos-emby-bridge ./cmd/fnos-emby-bridge
```

使用 Go 1.24.6 验证通过。仓库保留上游 `build.sh` 及 fpk 打包文件；GitHub Actions 在每次
push 到 `main` 时执行 `go vet`、`go test` 和 fpk 构建，push `v*` tag 时自动发布 Release。

## 兼容性与限制

- **网盘**：115 网盘（`cloud_storage_type=3`），配合飞牛的「网盘优先直连播放」。
- **客户端**：Windows 小幻影视 2.2612.22.0；其他 Emby 客户端可能可用，但不是本补丁的目标。
- **已验证**：局域网连续 3 个 115 视频；飞鼠组网远程，302 模式秒播。
- 115 的并发连接限制是「账号 + 文件」规则，无法绕过。302 模式下桥接无法串行化播放器的
  连接；如果播放器对同一文件开了超过约 2 条连接，删除 `cloud-302` 回到代理模式。
- 不转码：能否播放取决于客户端解码能力。
- 115 直链绑定 User-Agent，不要更换取链时使用的 User-Agent。
- 1.2.3 中夸克等其他云盘的改动沿用上游设计，不是本仓库的重点验证对象。

## 故障排查

- **`403 {"message":"115 pmt 3-2"}`** —— 115 并发连接配额。若 302 模式开启，删除
  `cloud-302` 回到代理模式（1.2.5 的串行化会生效）。
- **播放要等几秒** —— 首次 `/v/api/v1/stream` 较慢。先打开条目详情页 2–3 秒再点播放
  （利用预取）；若没经过详情页，首次请求仍会等待。
- **远程播放慢** —— 代理模式下视频经过 NAS 上行。启用 `cloud-302`，并用飞鼠组网 /
  Tailscale / WireGuard（或 HTTPS 反代）连到 `:8096`。
- **`/debug/requests` 返回 404** —— 该端点仅限 loopback；Docker 里请求来自 Docker 网关。
  请改用 `bridge-debug.log`。

## 贡献

欢迎提交 Issue 和 Pull Request。请阅读 [CONTRIBUTING.md](CONTRIBUTING.md) 并使用 Issue 模板。
报告问题时请勿附带 token 或带签名的媒体 URL。

## 许可证与致谢

- 许可证：**GNU GPL-3.0**，见 [LICENSE](LICENSE)。
- 基于 [frilxy/fnos-emby-bridge](https://github.com/frilxy/fnos-emby-bridge)（GPL-3.0）和
  [ssabv/fnos-emby-bridge](https://github.com/ssabv/fnos-emby-bridge)。
- 协议行为参考社区项目 [QiaoKes/fntv-electron](https://github.com/QiaoKes/fntv-electron)。
- 感谢上游作者及 fnOS / Emby 社区。

本项目为社区项目，与 fnOS、小幻影视、115 官方无关。
