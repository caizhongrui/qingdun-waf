# Qingdun WAF

[Website (Chinese)](https://caizhongrui.github.io/qingdun-waf/) · [简体中文](README.md) · [Download v0.2-dev.5](https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev.5/qingdun-waf.zip) · [SHA-256](https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev.5/SHA256SUMS) · [Apache-2.0](LICENSE)

Qingdun is a self-hosted web application firewall for websites and HTTP/JSON APIs. It packages a Chinese-language console, [Coraza](https://github.com/corazawaf/coraza), [OWASP CRS](https://github.com/coreruleset/coreruleset) and SQLite into a Go program. Each site has its own rules, access controls and event history.

> [!IMPORTANT]
> This is a development preview for isolated testing. The console listens on all interfaces by default. Restrict access to port `9090` before starting it. Configure HTTPS for remote administration and keep the inspection port `9080` off the public internet.

## Docker quick start

Start a local Docker engine with Linux containers. Qingdun detects either `docker compose` or standalone `docker-compose` (Compose v2 or later). On Linux x86-64, Linux ARM64 or Apple silicon, review [the launcher](website/docker.sh) and run the following in your terminal.

```sh
curl -fsSL https://caizhongrui.github.io/qingdun-waf/docker.sh | sh
```

On first download, enter `y` to use the built-in third-party GitHub mirrors or press Enter to download directly. Rerun as the same user to resume. For unattended installs the default is direct. Use `| QD_GITHUB_PROXY=1 sh` in place of `| sh` to opt in. Every archive is verified against the pinned SHA-256 before extraction.

On Windows x64 with Docker Desktop, download and run the [Windows launcher](https://caizhongrui.github.io/qingdun-waf/qingdun-docker.cmd). The launcher verifies the release archive, builds the image locally and starts the container.

If a port is busy, press Enter to try the suggested port or type another number. The launcher saves changes after a successful start. For unattended deployment, use `| QD_ADMIN_PORT=19090 QD_CHECK_PORT=19080 sh` to choose the console and loopback inspection ports. Open the URL printed in the terminal and enter the one-time code. Keep the terminal open while connecting Nginx containers. This mode preserves ports 80 and 443 for your existing proxy. To upgrade, keep the container running and rerun the current launcher as the original user. Enter `y` at the upgrade prompt. Qingdun restarts briefly and reuses the existing ports and data volume. Press Enter to keep the installed version.

**Get a new login code.** For a one-click Docker installation, run this from any directory on the Docker host. Only the latest code works. It expires after five minutes and can be used once.

```sh
docker exec -it qingdun-docker-waf-1 waf console
```

For a custom deployment, use `docker ps` to find the Qingdun container and substitute its name or ID. When connecting remotely, replace `127.0.0.1` with the server address and keep the configured console port.

![Qingdun site policy console](docs/implementation/policy.png)

## Getting started

Extract the [portable archive](https://github.com/caizhongrui/qingdun-waf/releases/tag/v0.2-dev.5) and keep the `artifacts` directory intact. To run a local-only console, use `./waf console -admin-bind 127.0.0.1` on Linux x86-64, Linux ARM64 or Apple silicon. On Windows x64, use `.\waf.exe console -admin-bind 127.0.0.1` in PowerShell.

1. Open the console URL printed in the terminal (default `http://127.0.0.1:9090/`) and enter the one-time code. The code expires after five minutes.
2. Select **站点管理 → 接入站点** to add your test site. Choose a proxy integration or let Qingdun forward traffic. Review the proposed changes before applying them.
3. Pick individual rules or groups, test custom conditions, and review events before enabling blocking. Invalid requests, resource limits and independent rate limits can still reject traffic in observation mode.

### Proxy and Docker integration

- With Nginx, OpenResty, Traefik, HAProxy or Envoy, the original proxy keeps forwarding requests to the application. If inspection times out or fails, forwarding continues without Qingdun enforcement. Existing proxy access controls still apply.
- In direct HTTPS or inline proxy mode, requests depend on Qingdun being available.
- For Docker, run the **启动 Docker 轻盾** launcher on the Docker host and keep it open during setup. Choose the Linux Nginx container in the console. Confirm network access only for a trusted bridge. Review the proposed njs installation and configuration backup before applying changes. The launcher uses local Docker permissions.
- Native Windows Nginx needs compatible module interfaces. The preview does not include a Windows njs DLL. Linux containers on Docker Desktop use Linux modules.

The current request body limit is 1 MiB. File uploads, streaming, WebSocket upgrades and multi-node management are outside the scope of this preview.

## Development

Use Go 1.26. The embedded console does not require a Node.js build step.

```sh
git clone https://github.com/caizhongrui/qingdun-waf.git
cd qingdun-waf
go test ./...
CGO_ENABLED=0 go build -trimpath -o waf ./cmd/waf
./waf console -admin-bind 127.0.0.1
```

See the [contribution guide](CONTRIBUTING.md), [security policy](SECURITY.md), [Chinese operating guide](docs/09-development.md), [proxy integrations](docs/12-proxies.md) and [test results](docs/implementation/acceptance.md). The offline prototype also demonstrates planned features.

Qingdun code is licensed under [Apache-2.0](LICENSE). Third-party terms are listed in [NOTICE](NOTICE), the packaged notices and the embedded console.
