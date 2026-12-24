# fnos-emby-bridge-rodel v1.2.10

## Highlights

- Fixes a single-episode `403` after upgrading RodelPlayer from `2.2612.22.0` to
  `2.2612.28.0`.
- Makes 115 client-direct (302) mode self-checking: the bridge validates the link
  before handing it to the player and falls back to proxy mode when it is not usable.
- Keeps 302 direct playback available for remote viewing, so video traffic does not
  consume NAS uplink when the direct link is healthy.

## Root cause

The bridge remembers the last player User-Agent so the detail page can prefetch a
115 link with the player UA. After the RodelPlayer upgrade, that remembered UA was
still `2.2612.22.0` while the current request was `2.2612.28.0`. The prefetch
generated a 115 link bound to the old UA; the new player followed the 302 with its
new UA and received `403`. Episodes whose first prefetch already used the new UA
were unaffected.

## Changes

- Skip detail-page prefetch when the remembered UA differs from the current request
  UA (`prefetch skipped` in `bridge-debug.log`).
- Before returning a 115 `302 Location`, check the Cookie/User-Agent returned by
  fnOS and probe the link with the player UA (`Range: bytes=0-0`). If any check
  fails, use the proxy path with the Cookie/UA returned by fnOS.
- Add `prefetch skipped`, `302 skipped`, `cookies`, `returnedUA`, and `clientUA`
  diagnostics. Signed URLs, tokens, and Cookie values are not logged.
- Add regression tests for the old-UA case, a matching UA with an unusable link,
  and the normal 302 path.

## Verification

- NAS: fnOS bridge on v1.2.7 with RodelPlayer `2.2612.28.0`; the affected episode
  played through `302 media=d861…` with multiple successful Range requests after
  the fix.
- `go test ./...` and `go vet ./...` pass.

## Assets

- `fnos-emby-bridge-1.2.10.fpk` — fnOS App package
- `fnos-emby-bridge-1.2.10-linux-amd64` — Docker binary
- `fnos-emby-bridge-1.2.10-cloud-fix.patch` — source diff against upstream 1.2.2
- `SHA256SUMS` — checksums for the three assets above

## Upgrade notes

- Existing `cloud-302` / `CLOUD_302` settings are preserved.
- A container/app restart is required after replacing the binary.
- If 302 checks fail for a particular item, playback automatically uses proxy mode;
  remove `cloud-302` or set `CLOUD_302=0` to force proxy mode for all items.
