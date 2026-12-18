# Contributing

Thanks for considering a contribution to `fnos-emby-bridge-rodel`.

## Reporting issues

- Search existing [issues](https://github.com/valing1837/fnos-emby-bridge-rodel/issues) first.
- Reproduce with the latest release and include:
  - bridge version (`1.2.7`, or the exact release tag/commit),
  - fnOS version, RodelPlayer version and platform,
  - cloud type (115 / Quark / other) and network path (LAN, VPN, reverse proxy),
  - the relevant last lines of `bridge-debug.log` (remove any signed URLs, tokens or cookies).
- Use the repository issue templates. Do not post credentials or full signed media URLs.

## Development

Requirements: Go 1.24+, Git.

```bash
go fmt ./...
go vet ./...
go test ./...
```

- Keep changes compatible with the upstream `fnos-emby-bridge` API and conventions where
  possible.
- Add or update a regression test under `internal/emby` for behavior changes.
- Update `CHANGELOG.md` for user-visible changes and adjust `README.md` / `README.zh-CN.md`
  when a setting or behavior changes.
- Avoid adding new dependencies. The project uses only the existing Go module dependencies.

## Pull requests

- One logical change per PR; explain the problem, the approach and the verification done.
- Include the tests or logs that show the change works.
- Follow the Go formatting (`gofmt`) and make sure CI (`Build` workflow) is green.
- Do not bump the version in a pull request unless maintainers ask for it.
- By submitting, you agree your contribution is licensed under the repository's GPL-3.0
  license.

## Security

Please report security issues privately according to [SECURITY.md](SECURITY.md), not in a
public issue.
