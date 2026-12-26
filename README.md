# fnos-emby-bridge-rodel

[![Build](https://github.com/valing1837/fnos-emby-bridge-rodel/actions/workflows/build.yml/badge.svg?branch=main)](https://github.com/valing1837/fnos-emby-bridge-rodel/actions/workflows/build.yml)
[![Latest release](https://img.shields.io/github/v/release/valing1837/fnos-emby-bridge-rodel)](https://github.com/valing1837/fnos-emby-bridge-rodel/releases)
[![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-blue.svg)](LICENSE)

**English** | [简体中文](README.zh-CN.md)

An unofficial Emby-protocol bridge for fnOS (飞牛影视), optimized for playing **115 Cloud Drive** media in **RodelPlayer (小幻影视)**.

This project is based on [frilxy/fnos-emby-bridge](https://github.com/frilxy/fnos-emby-bridge) v1.2.2
(which is a fork of [ssabv/fnos-emby-bridge](https://github.com/ssabv/fnos-emby-bridge)) and is
licensed under GPL-3.0. It is not affiliated with fnOS or RodelPlayer.

## Contents

- [Overview](#overview)
- [Background](#background)
- [Changes since upstream](#changes-since-upstream)
- [How it works](#how-it-works)
- [Installation](#installation)
- [Client connection after installation](#client-connection-after-installation)
- [Configuration](#configuration)
- [Diagnostics](#diagnostics)
- [Build from source](#build-from-source)
- [Compatibility and limitations](#compatibility-and-limitations)
- [Troubleshooting](#troubleshooting)
- [Contributing](#contributing)
- [License and credits](#license-and-credits)

## Overview

This repository provides a patched build of `fnos-emby-bridge` that makes 115 Cloud Drive
playback reliable and fast in RodelPlayer while keeping the bridge API compatible with the
upstream project.

The optimizations cover three areas:

- **Reliable 115 playback** — avoids the `115 pmt 3-2` 403 error caused by 115's concurrent
  connection limit.
- **Fast start** — hides the first-call latency of the fnOS `/v/api/v1/stream` API.
- **Remote playback without NAS uplink** — optional 302 redirect mode lets the player download
  directly from 115.

The bridge can still be used by any Emby-compatible client; the tested target is RodelPlayer
on Windows.

## Background

fnOS exposes 115 Cloud Drive files through its `stream` API as time-limited direct URLs.
`fnos-emby-bridge` turns the fnOS API into an Emby API for third-party players. The upstream
bridge proxied the 115 URL through the NAS. At least the following problems were observed with
RodelPlayer and 115 Cloud Drive:

1. **Intermittent `403 115 pmt 3-2` on the next episode**

   115 limits concurrent connections for the same account + file (about two active connections).
   RodelPlayer's mpv opens several Range requests for one playback (header, tail seek for
   Matroska Cues, then the media body). Combined with connections on the fnOS side this exceeds
   the quota. A later retry succeeds because the old connections have been released.

2. **2.5–3.5 second wait before the first byte**

   The first fnOS `/v/api/v1/stream` call takes 2.5–3.5 seconds to generate a 115 direct link,
   followed by another 1–2 seconds for mpv's tail seek.

3. **Remote playback consumes home uplink**

   In the upstream proxy design the traffic is `115 → NAS → player`. fnOS's own apps use a
   302 direct link so the player connects to 115 directly. This repo adds an equivalent optional
   mode to the bridge.

See [docs/115-optimization.md](docs/115-optimization.md) for measurements and implementation
notes.

## Changes since upstream

| Version | Change |
|---|---|
| 1.2.3 | `cachedStream` caches fnOS `stream` responses for 10 minutes (mirrors fntv-electron's `GetStreamCached`) so Range requests reuse one direct link. Quark chunked responses are capped at 10 MiB; upstream errors are checked before a 206 header is written. |
| 1.2.4 | Retry on 403/408/429/5xx with 1s/2s/4s backoff (up to 4 attempts). Adds `/data/bridge-debug.log` diagnostics (no signed URLs, cookies or tokens). |
| 1.2.5 | A new Range request for a 115 item cancels the previous upstream connection for the same item, so the bridge holds only one 115 connection at a time. |
| 1.2.6 | Asynchronous stream prefetch on the detail page (`/Items/{id}`) and `PlaybackInfo`, so playing hits the cache immediately and skips the first-call latency. |
| 1.2.7 | Optional **115 client-direct (302) mode**: fetches a link with the player's own User-Agent and returns `302 Location: <115 URL>`. The player downloads from 115 directly, so remote playback does not use NAS uplink. |
| 1.2.8 | FPK installation wizard asks for the **configuration storage directory** (`wizard_config_dir`; empty uses fnOS default `TRIM_PKGETC`). Installer writes the wizard connection values to `bridge.env`; FPK env whitelist supports `CLOUD_302` / `BRIDGE_DEBUG_LOG`; docs put the FPK install method first. |
| 1.2.9 | FPK install wizard rewritten as a five-step guide with per-step explanations (config storage, fnOS connection, bridge admin account, 115 client-direct 302 mode, confirmation); adds the `wizard_cloud_302` choice (default: enabled) and a 302 switch in the config wizard. |
| 1.2.10 | Fixes a single-episode 403 after RodelPlayer upgrades. Detail-page prefetch now skips a remembered UA that differs from the current request UA; before returning a 115 302, the bridge checks the returned Cookie/UA and probes the link with the player UA, falling back to proxy mode if the link is not usable. |
| 1.2.11 | Fixes 115 302 concurrency retries. Header (`bytes=0-`) and tail Range reads are relayed through the bridge; mid-file body Ranges still return 302 so video does not use NAS uplink. The extra one-byte probe is removed. |

For the full changelog see [CHANGELOG.md](CHANGELOG.md).

## How it works

Default **proxy mode** (1.2.5 and later):

```text
RodelPlayer ──HTTP──> fnos-emby-bridge :8096 ──HTTPS──> 115 CDN
                          │
                          └─ one upstream connection per item at a time
```

Optional **115 client-direct mode** (1.2.7+; enabled by `/data/cloud-302` in Docker, `<config dir>/cloud-302` in FPK, or `CLOUD_302=1`):

```text
RodelPlayer ──HTTP──> fnos-emby-bridge :8096 ──302──> 115 CDN
                                                         ▲
                          player downloads directly ────┘
```

In 302 mode the bridge only handles metadata and the redirect; the video bytes go from 115 to
the player. The 115 link is strictly bound to the User-Agent used to request it: the bridge
therefore calls fnOS `stream` with the player's `User-Agent` (for example
`RodelPlayer/2.2612.28.0 (...)`), not a fixed UA. Since 1.2.10, a remembered UA from an older
client version is not used for prefetch, and the returned Cookie/UA must match the player.
Since 1.2.11, header and tail Range reads are relayed through the bridge while mid-file body
Ranges return 302; this avoids 115's per-file concurrent-connection limit without sending the
video through the NAS uplink. There is no extra probe request.

## Installation

Two installation methods are supported. The **fnOS App (FPK)** is the recommended method
for fnOS users; Docker is a generic alternative.

### fnOS App (FPK, recommended)

1. Download the latest `fnos-emby-bridge-<version>.fpk` from the
   [Releases](https://github.com/valing1837/fnos-emby-bridge-rodel/releases) page.
2. In the fnOS web UI open **App Center → Manual install**, upload the `.fpk` and follow
   the installation wizard:
   - **fnOS address** — e.g. `http://192.168.1.10:8005` (use a LAN IP; `127.0.0.1` is not
     reachable from the app sandbox)
   - **fnOS username / password**
   - **bridge admin username / password** — only for the bridge admin page
     `http://<NAS_IP>:8096/admin`, unrelated to the fnOS account
   - **Configuration storage directory** (`wizard_config_dir`, 1.2.8) — an absolute path
     on the NAS where `bridge.env`, `admin.pass` and `bridge-config.json` are stored. The
     directory is created during installation. Leave it empty to use the fnOS default
     application configuration directory (`TRIM_PKGETC`).
3. After installation open `http://<NAS_IP>:8096/admin` to confirm the configuration.
4. To enable the 115 client-direct (302) mode, set `CLOUD_302=1` in `bridge.env` (in the
   chosen configuration directory) or create a `cloud-302` file in that directory, then
   restart the app. Remove the file or set `CLOUD_302=0` to return to proxy mode.

### Docker (generic alternative)

The example below uses the conventional Linux path `/opt/fnos-emby-bridge`; any directory
works as long as it is mounted at `/data` in the container.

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

Alternatively use Docker Compose:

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

To enable 115 client-direct mode in Docker: `touch /opt/fnos-emby-bridge/cloud-302`.
To return to proxy mode: `rm /opt/fnos-emby-bridge/cloud-302`. The switch takes effect on
the next request without restart.

### Other deployments

See [docs/UPSTREAM_README.md](docs/UPSTREAM_README.md) for the original fnOS/fpk
documentation and environment variables; the upstream build scripts and fpk package layout
are preserved.

Release assets: `fnos-emby-bridge-<version>.fpk` (fnOS App),
`fnos-emby-bridge-<version>-linux-amd64` (Docker binary),
`fnos-emby-bridge-<version>-cloud-fix.patch` (source diff) and `SHA256SUMS`.

## Client connection after installation

After the FPK installation completes, add the bridge as an Emby server in 小幻影视 (or another
Emby-compatible client):

- **Server address:** `http://<NAS_IP>:8096`
- **Username / password:** your **fnOS account** and password (the same account used in the
  install wizard). This is not the bridge admin account.
- The **bridge admin account** from the wizard is only for the configuration page
  `http://<NAS_IP>:8096/admin`.
- For remote playback, replace `<NAS_IP>` with the address assigned by 飞鼠组网 / Tailscale /
  WireGuard or your HTTPS reverse proxy.


## Configuration

The standard bridge environment variables are unchanged from upstream. These settings belong to
this repository's changes:

| Setting | Default | Description |
|---|---|---|
| `cloud-302` (file) | absent → proxy mode | If present, enables 115 client-direct 302 mode. Docker: `/data/cloud-302`; FPK: `<config dir>/cloud-302`. |
| `CLOUD_302` (env) | unset | `1`/`true` enables 302 mode, `0`/`false` forces it off; takes precedence over the file. |
| `BRIDGE_DEBUG_LOG` (env) | `/data/bridge-debug.log` when `/data` exists; otherwise `<config dir>/bridge-debug.log` (FPK) | Path for the diagnostic log. |
| `wizard_config_dir` (FPK install wizard) | empty → `TRIM_PKGETC` | Configuration storage directory for `bridge.env` / `admin.pass` / `bridge-config.json`. Stored in `<TRIM_PKGETC>/config-dir`. |

### Debug log format

`bridge-debug.log` records, per request: `handleStream`, `cachedStream ... hit=`,
`transparent attempt/status`, `302`, `prefetch start/done`, and connection-cancel events.
It never includes signed URL queries, Cookies or tokens.

## Diagnostics

On the NAS:

```bash
tail -n 100 /opt/fnos-emby-bridge/bridge-debug.log   # Docker; FPK: <config dir>/bridge-debug.log
```

Typical evidence:

- `cachedStream ... hit=true` — the stream response was served from the 10-minute cache.
- `stream cancel previous media=...` — a previous 115 upstream connection was cancelled (1.2.5).
- `transparent attempt=1 status=206` — upstream 115 returned a successful partial response.
- `302 media=... host=cdnfhnfile.115cdn.net` — client-direct redirect was issued (1.2.7+).

With 302 mode the bridge does not see 115 responses; a client-side 403 appears only in the
player log. Removing `cloud-302` returns to proxy mode immediately.

## Build from source

Requirements: Go 1.24 or newer, Git.

```bash
go vet ./...
go test ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -ldflags="-s -w" -o fnos-emby-bridge ./cmd/fnos-emby-bridge
```

Tested with Go 1.24.6. The repository also contains the upstream `build.sh` and fpk packaging
files; GitHub Actions runs `go vet`, `go test` and a full fpk build on every push to `main`
and publishes a Release when a `v*` tag is pushed.

## Compatibility and limitations

- **Cloud drive:** 115 Cloud Drive (`cloud_storage_type=3`), with fnOS "网盘优先直连播放".
- **Client:** RodelPlayer 2.2612.22.0 on Windows; other Emby clients may work but are not the
  primary target of these patches.
- **Verified:** three consecutive 115 videos on LAN; remote playback via 飞鼠组网 (a mesh VPN)
  with 302 mode.
- 115's concurrent connection limit is an account + file rule and cannot be bypassed. In 302
  mode the bridge cannot serialise the player's connections; if the player opens more than
  about two connections to the same file, remove `cloud-302` to fall back to proxy mode.
- No transcoding: playback depends on client-side decoding capability.
- 115 direct links are bound to User-Agent: do not replace the player User-Agent that produced
  the link.
- Changes for Quark/other clouds in 1.2.3 come from the same upstream design and are not the
  focus of validation here.

## Troubleshooting

- **`403 {"message":"115 pmt 3-2"}`** — 115 concurrent connection quota. If 302 mode is on,
  remove `cloud-302` to use proxy mode (1.2.5 serialises the bridge's upstream connections).
- **Playback takes several seconds** — first `/v/api/v1/stream` call is slow. Open the item
  detail page for ~2–3 seconds before pressing play (prefetch). If the detail page did not
  load, the first request still waits.
- **Remote playback is slow** — in proxy mode the video goes through the NAS uplink. Enable
  `cloud-302` and use 飞鼠组网 / Tailscale / WireGuard (or an HTTPS reverse proxy) to reach
  `:8096`.
- **`/debug/requests` returns 404** — the endpoint is loopback-only; when the bridge runs in
  Docker the request comes from the Docker bridge gateway. Use `bridge-debug.log` instead.

## Contributing

Issues and pull requests are welcome. Please read [CONTRIBUTING.md](CONTRIBUTING.md) and
follow the issue templates. Do not include tokens or media URLs in reports.

## License and credits

- Licensed under **GNU GPL-3.0**; see [LICENSE](LICENSE).
- Based on [frilxy/fnos-emby-bridge](https://github.com/frilxy/fnos-emby-bridge)
  (GPL-3.0) and [ssabv/fnos-emby-bridge](https://github.com/ssabv/fnos-emby-bridge).
- Protocol behaviour referenced from the community project
  [QiaoKes/fntv-electron](https://github.com/QiaoKes/fntv-electron).
- Thanks to the upstream authors and the fnOS / Emby community.

This is a community project and is not affiliated with fnOS, RodelPlayer, or 115.
