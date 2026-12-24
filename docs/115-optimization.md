# 115 Cloud Drive playback optimization notes

This document describes the root causes, measurements and implementation details behind the
changes in versions 1.2.3–1.2.10. It is based on testing with fnOS, 115 Cloud Drive and
RodelPlayer 2.2612.22.0 and 2.2612.28.0 on Windows 11.

## 1. `115 pmt 3-2` is a concurrent connection quota

Error returned by 115 CDN:

```json
{"status":403,"message":"115 pmt 3-2","request_id":"..."}
```

A direct experiment against the same 115 URL, using the same User-Agent:

| Concurrent requests | Result |
|---|---|
| 2 | 206 for both |
| 3 | the third returns `403 {"message":"115 pmt 3-2"}` |
| 4 | also 403 |

The limit applied to the account + file (not to a specific User-Agent). Changing the UA does
not avoid it; it only makes the request fail if the link was issued for another UA.

### Why RodelPlayer hit it

During playback the mpv engine issues Range requests in this order:

1. `bytes=0-` — open the file and read the Matroska header
2. `bytes=<near EOF>-` — seek to the tail to read Cues
3. `bytes=<small offset>-` — read the media body

The first two overlap. Together with a connection on the fnOS side this leaves three active
connections to 115 for the same file. A retry seconds later succeeds after the old connections
are released. This explains the observed pattern: "retry a few times and it plays; the next
episode fails again".

### Fix (1.2.5)

`internal/emby/handler.go` keeps a per-media cancel entry. When a new Range request arrives
for the same `mediaGuid` (cloud type 3 = 115), the previous upstream request context is
cancelled before the new upstream connection is opened. Only one bridge→115 connection is
active at a time. The cancelled client response is the one the player has already abandoned
because it is seeking.

The cancel entry is reference counted by an id, so the cleanup of an old request cannot
remove the registration of the new one.

## 2. First stream response latency

Measurements on a cold item (first time an item's stream is requested):

| Call | Time |
|---|---|
| `POST /v/api/v1/stream` (first) | 2.49 s – 3.30 s |
| `POST /v/api/v1/stream` (same item, immediately after) | ~0.01 s |

The first call makes fnOS generate the 115 link; later calls hit the fnOS-side cache. A new
item or a different User-Agent invalidates that benefit.

### Fix (1.2.3 + 1.2.6)

- `cachedStream` caches the `stream` response for 10 minutes (same TTL as fntv-electron's
  `GetStreamCached`). The cache key is `streamresp:<token>:<mediaGuid>[:<sha256(ua)[:16]>]`.
- `enrichMediaSources` (called by the detail page `/Items/{id}` and `PlaybackInfo`) starts an
  asynchronous prefetch for the item. `ttlCache.Do` single-flight ensures only one fnOS call
  is made even with concurrent requests.
- After a playback request, the last player User-Agent is remembered per session. In 302
  mode, detail-page prefetch uses that UA so the 115 link is bound to the player, not the
  API client.

Measured effect: detail request returns in ~0.04 s; the following playback request after the
prefetch completes is a cache hit (`hit=true`) and gets a response in ~0.34 s instead of
waiting for the initial stream call.

## 3. Direct (302) mode and UA binding

### UA binding experiment

Request a 115 link with a custom UA, then fetch it with different UAs:

| Fetch UA | Status |
|---|---|
| same as link-generating UA | 206 |
| different UA | 403 |
| official Flutter UA (link generated for custom UA) | 403 |

So the link must be generated with the exact User-Agent that will use it.

### Implementation (1.2.7)

1.2.8 adds the same controls for FPK installs: `CLOUD_302` / `BRIDGE_DEBUG_LOG` are in the
FPK environment whitelist, and `cloud-302` may also be placed in the configuration directory
(`CONFIG_PATH` sibling) when `/data` does not exist.

- Enabled by the presence of `/data/cloud-302` (or `CLOUD_302=1`).
- `handleStream` reads `r.UserAgent()` (observed on RodelPlayer: `RodelPlayer/2.2612.22.0 (Windows ...)`).
- It calls `cachedStreamWithUA(ctx, client, mediaGuid, clientUA)`; `fn.Client.Stream` sends
  that UA in `header.User-Agent` to fnOS.
- If the response is cloud type 3 (115) with a URL, the bridge responds
  `302 Found` with `Location: <115 URL>` and no body. mpv follows the redirect with the same
  UA and reads the 115 CDN directly.
- Other cloud types and local NAS files fall through to the normal proxy path.

### Trade-off

In 302 mode the bridge cannot serialise the player's upstream connections. If the mpv engine
opens more than the allowed number of concurrent connections to the same 115 file, the quota
error can return. Remove the `cloud-302` file to revert immediately to proxy mode (1.2.5).
The tested client (RodelPlayer) played three consecutive 115 videos without errors on LAN and
remote over a mesh VPN.

### Client upgrades and stale prefetch (1.2.10)

The bridge remembers the last player User-Agent per session so the detail page can prefetch a
link with the player UA rather than the API client UA. After a RodelPlayer upgrade this
remembered UA is stale: a NAS trace showed `2.2612.22.0` being used for prefetch while the
current request was `2.2612.28.0`. That prefetch generated a 115 link bound to the old UA;
the new player then followed the 302 with its new UA and received 403. The same episode had
played normally before the client upgrade, and other episodes (whose first prefetch already
used the new UA) were unaffected.

Since 1.2.10:

- Prefetch is skipped when the remembered UA differs from the current request UA
  (`prefetch skipped` in `bridge-debug.log`).
- A 115 302 is returned only when the fnOS response has no Cookie requirement, its returned
  User-Agent matches the player UA, and a `Range: bytes=0-0` probe with the player UA succeeds.
- If any check fails, the request falls through to proxy mode, which uses the Cookie and
  User-Agent returned by fnOS. The probe result is cached per URL/UA for two minutes so
  subsequent Range requests do not repeat it.

Verified on the NAS with the same episode and RodelPlayer 2.2612.28.0: the bridge log showed
`302 media=d861…` followed by several normal Range requests. Regression tests cover a returned
old UA, a matching UA with an invalid link, and the normal 302 path.

## 4. Supporting changes from 1.2.3

- Quark chunked path (`serveChunked`) now returns at most 10 MiB per client request and checks
  the upstream status before writing the 206 response headers.
- `serveTransparent` retries retryable upstream statuses (403, 408, 429, 5xx) with
  1s / 2s / 4s backoff, up to 4 attempts, as a safety net. With 1.2.5 the retries are normally
  not needed for 115.
- `bridge-debug.log` diagnostics are written on `/data` when it exists. Set

  ```text
  BRIDGE_DEBUG_LOG=/some/path
  ```

  to redirect them. No signed query, Cookie, or token is recorded.
- Regression tests added in `internal/emby`: cache across Range requests, 10 MiB chunk cap,
  retry on 403, connection cancellation.
