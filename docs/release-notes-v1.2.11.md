# fnos-emby-bridge-rodel v1.2.11

## Highlights

- Fixes the repeated `403` / retry bursts in 115 client-direct (302) mode.
- Keeps the video body direct from 115 to the player, so remote playback does not use
  the NAS uplink for the full video.
- Relays only the short header and tail Range reads through the bridge, avoiding 115's
  per-file concurrent-connection limit.

## Root cause

In 302 mode the player downloads directly from 115. At startup RodelPlayer's mpv opens
three Range requests for the same file: a header read (`bytes=0-`), a tail read near EOF
for Matroska Cues, and the body read. 115 allows about two concurrent connections per
account and file, so the extra request returns `403`; the player retries until one of
the earlier connections closes. The one-byte probe added in 1.2.10 consumed one more 115
connection and made this more likely.

## Changes

- 115 302 mode now uses hybrid Range handling:
  - `bytes=0-`, bounded header reads starting at 0, suffix Ranges, and reads within the
    last 32 MiB are relayed through the bridge proxy.
  - Mid-file body Ranges still return `302 Found` and are downloaded directly from 115.
- Removes the extra `Range: bytes=0-0` probe added in 1.2.10.
- Keeps the stale-UA prefetch protection and the returned Cookie/User-Agent checks from
  1.2.10.
- Adds `TestShouldUseCloud302Range` covering full-file, header, suffix tail, near-EOF
  tail, body, seek, and malformed Range inputs.

## Verification

- NAS logs with RodelPlayer 2.2612.28.0 showed `302 skipped … range="bytes=0-"` and
  `302 skipped … range="bytes=<tail>-"` followed by `transparent attempt=1 status=206`,
  while body Ranges logged `302 media=…`.
- Several consecutive episodes played without the repeated retry bursts seen before
  this release.
- `go test ./...` and `go vet ./...` pass.

## Assets

- `fnos-emby-bridge-1.2.11.fpk` — fnOS App package
- `fnos-emby-bridge-1.2.11-linux-amd64` — Docker binary
- `fnos-emby-bridge-1.2.11-cloud-fix.patch` — source diff against upstream 1.2.2
- `SHA256SUMS` — checksums for the three assets above

## Upgrade notes

- Existing `cloud-302` / `CLOUD_302` settings are preserved.
- A container/app restart is required after replacing the binary.
- Remove `cloud-302` or set `CLOUD_302=0` to force full proxy mode.
