# Security Policy

## Reporting a vulnerability

Please do not report security vulnerabilities through public GitHub issues.

Use GitHub's private vulnerability reporting:
<https://github.com/valing1837/fnos-emby-bridge-rodel/security/advisories/new>

Please include steps to reproduce, affected version/commit, and any relevant log snippets
(redact signed URLs, tokens and cookies).

## Scope and operational notes

This project is a personal media bridge; its security depends on how it is exposed:

- Prefer **Tailscale, WireGuard, 飞鼠组网 or another VPN** for remote access. Do not expose
  port `8096` directly to the public internet.
- If an HTTPS reverse proxy is used, terminate TLS at the proxy, keep the `Host` header of the
  external domain, and expose only `/Videos`, `/Items`, and the other Emby endpoints needed by
  the player. Do not expose the admin panel to untrusted networks.
- Do not expose the fnOS media service port (typically `8005`) or the Docker socket.
- The bridge stores fnOS credentials in its environment/configuration. Treat the container
  environment and `/data` configuration files as secrets.
- `api_key` appears in media URLs. Use TLS for any content that traverses an untrusted network.
- Never commit tokens. If a token is accidentally committed, revoke it immediately.

The latest release and `main` receive fixes. Older versions are provided as-is.

## Supported versions

| Version | Supported |
|---|---|
| 1.2.11 | Yes |
| < 1.2.11 | No |
