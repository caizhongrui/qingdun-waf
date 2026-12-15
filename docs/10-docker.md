# 轻盾 WAF · Docker 部署与应用访问管理

支持 Docker Compose v2 及以上版本和 Linux 容器，适配 x86-64 和 ARM64。可在 Linux 主机或使用 Linux 容器的 Docker Desktop 上运行。本开发版适合先在隔离环境验证。

轻盾优先使用 `docker compose`，也会自动识别独立版 `docker-compose`。只要其中一种可用且版本符合要求，就无需重复安装或创建软链接。独立版用户手动执行下文命令时，请把开头的 `docker compose` 换成 `docker-compose`。`docker exec` 等 Docker 命令保持原样。

## 从官网一键部署

适用于已有 Nginx 等代理的环境。启动器只部署轻盾，已有代理配置和应用流量保持原状。需要本机 Docker 管理权限。首次启动需要从 GitHub 下载约 60 MiB 的发行包。默认管理端口 9090 监听所有网卡，请先限制访问来源。检测端口仅映射到宿主机的 `127.0.0.1:9080`。远程管理请配置 HTTPS 和白名单。

**Linux x86-64、Linux ARM64、Apple 芯片 Mac** 在 Docker 宿主机上执行下方命令。可先查看[脚本源码](../website/docker.sh)。需要 curl、sha256sum 或 shasum，以及 unzip、bsdtar 或 Python 3 之一。

```sh
curl -fsSL https://caizhongrui.github.io/qingdun-waf/docker.sh | sh
```

**Windows x64** 启动 Docker Desktop 并切换到 Linux 容器。[下载 qingdun-docker.cmd](https://caizhongrui.github.io/qingdun-waf/qingdun-docker.cmd)，双击运行。可查看[启动器源码](../website/qingdun-docker.cmd)。

1. 启动器校验对应版本发行包的 SHA-256，解压到用户主目录下的 `.qingdun-docker`，使用包内程序在本地构建镜像。无需克隆仓库、安装 Go 或登录镜像仓库。
2. 打开终端显示的控制台地址，输入 5 分钟内有效的登录码。远程访问时把回环地址换成服务器地址，保留实际端口。
3. 在「站点管理 → 接入站点」选择已有反向代理。接入 Docker Nginx 时保持启动窗口打开，在页面核对容器和配置后再确认接入。关闭窗口后容器继续运行。需要再次管理 Nginx 时，用相同账号重新运行启动器。

### 获取登录码

首次启动时直接使用窗口显示的登录码。**官网一键部署**后，如果关了窗口、登录码已过期或忘记密码，请在部署轻盾的服务器上打开终端，在任意目录执行

```sh
docker exec -it qingdun-docker-waf-1 waf console
```

只复制返回的登录码到登录页。设置过密码时先点「使用一次性登录码」。新码会让旧码失效，5 分钟内只能使用一次。获取新码不会重启服务。

| 遇到的情况 | 处理方法 |
| --- | --- |
| 提示 `no configuration file provided: not found` | 当前目录没有 Compose 配置。直接运行上面的 `docker exec` 命令，不需要切换目录。 |
| 提示 `No such container`，或从离线包、源码部署 | 在 Docker 服务器运行 `docker ps`，按管理端口找到轻盾容器，用它的名称或 ID 替换上面命令中的 `qingdun-docker-waf-1`。 |
| 提示容器未运行 | 用 `docker ps -a` 查看状态。官网一键部署的实例可用原账号重新打开启动器。 |
| 本机可访问，远程打不开 | 先看 `docker ps` 显示的管理端口映射，再核对服务器防火墙和云安全组入方向规则，来源仅允许可信 IP。 |

例如，管理端口映射为 `0.0.0.0:19091->19091/tcp` 时，在服务器本机打开 `http://127.0.0.1:19091/`。从其他设备访问时请使用服务器地址和端口 `19091`。启用管理 HTTPS 后使用配置的域名和 `https://`。检测端口 `9080` 不用于登录。

**管理已部署实例**　项目名为 `qingdun-docker`，数据卷为 `qingdun-docker_data`，默认网络为 `qingdun-docker-apps`。在 `~/.qingdun-docker`（Windows 为 `%USERPROFILE%\.qingdun-docker`）中执行 `docker compose ps` 查看状态、`docker compose stop` 停止、`docker compose start` 恢复。也可直接在该目录运行 `./waf docker-console`（Windows 为 `.\waf.exe docker-console`）重新打开接入窗口。

**升级官网一键部署**　使用原账号，在轻盾运行时重新打开支持升级的新版官网启动器。检测到安装包变化后选择升级，或使用 `QD_UPGRADE=1` 免去确认。升级会短暂重启轻盾，保留管理端口、站点、应用网络和数据卷。升级时只切换轻盾容器和对应的宿主机程序，不改动业务容器或 Nginx。停服后的数据卷归档和原程序保存在安装目录的 `.qingdun-backup-*` 中。若发现自定义挂载、额外网络或容器与 Compose 配置不一致，停止自动切换。

从 v0.2-dev.2 开始，Linux 和 Mac 上可用原账号执行 `~/.qingdun-docker/waf upgrade --docker` 检查并安装官网兼容新版。需要在固定维护窗口升级时，可以将该命令加入宿主机的定时任务。Windows 请重新运行新版官网的 `qingdun-docker.cmd`。Docker 容器内不会安装主机定时任务。请勿把 Docker 套接字挂载进轻盾容器。

**已有部署**　请沿用原部署目录和项目名。一键部署不会把其他项目的数据迁移过来。要由轻盾直接接收 HTTPS，请使用下方源码或分平台 Docker 包的部署方式。下载受限时，可完整解压统一离线包后启动。

### 端口设置

使用官网启动器时，默认管理端口为 `9090`，本机检测端口为 `9080`。如果 Docker 提示端口被占用，回车尝试建议值，或输入新端口。输入 `q` 退出。旧版启动器已报错退出时，用同一账号再次执行官网命令，Windows 用户请重新下载启动器。无需删除容器、数据卷或重新下载已安装的同版本发行包。

要直接将管理端口改为 `19090`，在轻盾尚未启动时执行

```sh
curl -fsSL https://caizhongrui.github.io/qingdun-waf/docker.sh | QD_ADMIN_PORT=19090 sh
```

如果检测端口也冲突，在 `sh` 前加上 `QD_CHECK_PORT=19080`。Windows 可在命令提示符中执行 `set "QD_ADMIN_PORT=19090"`、按需执行 `set "QD_CHECK_PORT=19080"`，再运行 `qingdun-docker.cmd`。无交互终端时，冲突会中止启动并给出重试提示。

启动成功后，启动器将修改的端口保存到部署目录的 `.env`。两个端口须不同，管理端口还需避开容器内部使用的 `9080` 和 `8443`。检测端口只映射到宿主机回环地址，容器网络中仍使用 `9080`。若宿主机上的代理通过回环地址调用轻盾检测，请同步更新它的目标端口。

**正在运行的实例**会沿用现有端口。需要主动换端口时，先在部署目录执行 `docker compose stop waf`，再用新端口运行启动器，期间轻盾会短暂停止。也可保留其他配置，直接在 `.env` 中修改对应端口，执行 `docker compose up -d waf` 后重新打开启动器。若只允许本机访问控制台，可在 `.env` 中设置 `QD_ADMIN_IP=127.0.0.1`。

### 下载加速与无人值守安装

首次部署或继续下载时，启动器会询问是否使用第三方 GitHub 代理加速。无需填写地址，已安装的实例重新启动时不会询问。

- 输入 `y` 回车，先通过 [gh-proxy.com](https://gh-proxy.com/) 下载，遇到连接失败或超时会尝试 [ghproxy.net](https://ghproxy.net/)，随后回到 GitHub。
- 直接回车或输入 `n`，仅使用 GitHub 官方下载地址。

加速仅用于公开 ZIP。代理可以看到下载 IP 和公开文件地址。启动脚本仍由轻盾官网提供，第三方代理不会写入 Docker 或轻盾配置。解压前会校验脚本内固定的 SHA-256。校验失败时安装停止，请重新运行并选择直连。

网络中断后，用同一账号再次执行安装命令即可继续下载。如果下载源不支持续传，启动器可能需要从头下载。Windows 缺少系统自带的 `curl.exe` 时会改用 PowerShell 完整下载。

没有交互终端时默认直连。Linux 和 macOS 如需直接启用加速，可使用下方命令。将 `1` 换成 `0` 可跳过询问并直连。

```sh
curl -fsSL https://caizhongrui.github.io/qingdun-waf/docker.sh | QD_GITHUB_PROXY=1 sh
```

Windows 在启动器所在目录打开命令提示符，执行 `set "QD_GITHUB_PROXY=1"` 再运行 `qingdun-docker.cmd` 即可跳过询问并启用加速。执行 `set "QD_GITHUB_PROXY="` 恢复默认行为。

## 已有反向代理

若访问域名由宿主机的宝塔 Nginx 转发，请选择[宝塔 Nginx 自动接入](11-nginx.md#宝塔-nginx-自动接入)，即使后端应用在 Docker 中也不必填写应用地址。只有负责访客请求的 Nginx 本身在容器中时才选择「Docker 容器」。从 v0.2-dev.3 起，使用 root 账号在带 systemd 的宝塔服务器执行一键安装或升级，选 `y` 启用宝塔助手。此后无需保留窗口。远程 HTTP 支持自动识别和保存站点，按页面提示在宝塔终端确认，或使用 HTTPS 在网页确认。

[统一免安装包](12-proxies.md) 的 `compose.yaml` 已保留原有 80 和 443。在 Docker 宿主机完整解压，打开「启动 Docker 轻盾」（Windows 选 `.cmd`，Mac 选 `.command`，Linux 选 `.sh`）。启动程序会启动或连接本项目的轻盾容器，显示控制台地址及登录码。接入过程中保留窗口。使用已有的 Nginx 容器时，按[页面接入向导](11-nginx.md#已有-docker-nginx)选择容器和可信网络即可，可跳过下方的手动网络配置与启动命令。支持 Nginx、OpenResty、Traefik、HAProxy 和 Envoy。其他容器不能用本机的回环地址连接轻盾。请配置独立的可信网络。

### 从源码或分平台 Docker 包接入 Nginx

按 [Nginx 插件部署指南](11-nginx.md) 同时加载 `compose.yaml` 和 `compose.nginx.yaml`。该组合仅发布管理端口和回环检测端口，保留客户的 80 和 443。插件模式只需 Nginx 能连接轻盾，无需让轻盾访问应用。可选填 Docker 应用关联，恢复时跳过后端连接测试。检测故障时仍可访问应用，包括已在轻盾中暂停的应用。

以下为轻盾承担反向代理时的部署与网络说明。

## 已有 Docker 应用时，先选网络

例如应用的 Compose 服务名为 `orders-api`，应用在容器内监听 `8080`，业务域名为 `shop.example.com`。轻盾需要与应用连接到同一自定义 Docker 网络。应用与轻盾各有独立的 Compose 文件即可。参考 [Docker 的跨项目网络说明](https://docs.docker.com/compose/how-tos/networking/)。

**应用已在运行**　用 `docker network ls` 查找应用所在的网络。假设名为 `shop_default`，在轻盾的 `compose.yaml` 同目录创建或编辑 `.env`，填入以下两行。请使用实际网络名。

```dotenv
QD_NETWORK=shop_default
QD_EXTERNAL_NETWORK=true
```

**新应用**　可先跳过 `.env` 设置，按下节启动轻盾，默认创建 `qingdun-apps` 网络。在应用自己的 Compose 配置中保留已有网络，给需要接入的服务额外加入此网络。例如以下片段。用应用自己的镜像、服务名和配置。

```yaml
services:
  orders-api:
    image: your-orders-image
    networks: [default, edge]
networks:
  edge:
    external: true
    name: qingdun-apps
```

只需让轻盾连接要保护的 Web 服务。若应用在自己的网络中使用相同的服务名，请分配唯一网络别名并始终使用该别名。轻盾服务不会挂载 Docker 管理套接字，不会启停或删除容器。接入现有 [Nginx 容器](11-nginx.md)时，启动窗口通过本地 Docker 客户端查找运行中的代理。经页面确认，可以将轻盾加入该容器使用的网桥，在容器内备份、写入并请求重载 Nginx。

## 启动和登录

进入项目根目录，或解压离线部署包后进入含 `compose.yaml` 的目录。源码构建需要从仓库获取 Go 基础镜像和依赖，离线包已提供两种架构的程序与 CA 证书，可直接在本地构建。安装和启动命令相同。

```sh
docker compose up -d --build
docker compose ps
docker compose exec waf waf console
```

以上 Compose 命令要在含 `compose.yaml` 的目录执行。换到其他目录后，可按[获取登录码](#获取登录码)中的说明使用实际容器名。打开终端显示的控制台地址，登录后可以在「系统管理」中设置密码、控制台 IP 白名单。默认允许所有能连接到管理端口的 IP 打开登录页。通过 Docker 端口转发时，先核对控制台显示的当前 IP 是否代表预期客户端。

**管理端口使用 HTTP 时，请只在隔离的可信网络内试用。** 在不可信网络登录或传输站点私钥之前，应先配置控制台 HTTPS 或使用受保护的管理通道。参见 [OWASP 登录传输建议](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html#transmit-passwords-only-over-tls-or-other-strong-transport)。

| 用途 | 默认端口 | 如何修改 |
| --- | --- | --- |
| 控制台 | 主机 9090 → 容器 9090 | `.env` 设置 `QD_ADMIN_PORT=9091`。只允许主机连接可设置 `QD_ADMIN_IP=127.0.0.1` |
| 直接接入 HTTPS | 主机 443 → 容器 8443 | 端口被占用时可设置 `QD_HTTPS_PORT=9443`。可用 `QD_HTTPS_IP` 指定主机 IP |
| 已有代理转发到轻盾 | 同网络内的 `waf:9080` | 默认不发布到主机。需为站点指定固定的可信代理 IPv4 地址 |

若原来的本机程序仍在运行，推荐先用 `.env` 指定空闲的管理和 HTTPS 端口。不要让两个实例共用同一份数据。修改 `.env` 后运行 `docker compose up -d`。端口由 Docker 在启动时映射，业务入口在发布对应站点后才接收请求。

## 接入并保护应用

1. 打开「站点管理 → 接入站点」。选择 WAF 直接接入 HTTPS，或通过现有代理接入。选择普通网站或 JSON API。
2. 填写访客访问的域名，如 `shop.example.com`。选择「Docker 应用」，填 `orders-api:8080`。默认使用 HTTP，也支持 `https://orders-api:8443`，后端证书必须受信任且名称匹配。请使用容器内部端口，不要使用宿主机映射端口。容器内的 `127.0.0.1` 指向轻盾自己。
3. 直接接入时上传业务域名证书和私钥。使用现有代理时，代理需要保留业务 Host，清除外部提供的转发头，重新生成唯一的 `X-Forwarded-For` 和 `X-Forwarded-Proto`。确保连接轻盾的代理地址与「可信代理 IP」一致。
4. 点击「检查配置」，通过后发布。初始为观察模式。在「站点配置」按需选内置规则、添加自定义规则、配置 IP 防护和访问限流，确认正常业务后切换到拦截。
5. 用业务域名验证正常请求会经过轻盾并到达应用。切换流量后，移除或限制应用原有对外映射的端口。直接请求其他入口的流量无法由轻盾拦截。

支持最多 63 个字符的单段服务名或网络别名，可用字母、数字、连字符、下划线，须以字母或数字开头且至少包含一个字母。轻盾每次新建连接时重新解析名称，检查结果属于直连的私有网段。应用更换容器 IP 后可继续使用原服务名，已建立的连接可能短暂中断。普通的 IP 或域名目标走原有校验流程。

## 暂停与恢复

在「站点管理」或「站点配置」点击「暂停访问」。确认框列出使用同一 Docker 服务名的所有已接入域名，包括不同的后端端口。确认后新请求返回 HTTP 503，已转发的请求可以结束，其他服务继续运行。不同域名的防护规则仍然独立。使用其他别名、IP 或直接访问应用的流量不在本次暂停范围内。

点击「恢复访问」时，轻盾会检查此服务当前各目标的 TCP 连接，HTTPS 还会检查 TLS 握手。任一目标失败时保持暂停。此检查不代表具体业务页面一定正常。操作记入「系统管理 → 操作记录」。暂停期间可以编辑原站点的防护规则。暂停状态独立于配置版本，容器重建、发布和回滚都不会自动取消。同一服务名重新使用时也会沿用其暂停状态。

## 持久化与运维

- 命名卷 `data` 挂载至 `/data`。数据库、账号、白名单、应用暂停记录、规则、历史版本和站点证书密钥都在 `/data/qingdun`。升级前先停止服务并完整备份该卷，备份需安全保管。新版首次使用旧配置库时将其升级至版本 7，事件库升级至版本 3。不要用 `docker compose down -v` 卸载保留数据的实例。
- 进入同一项目目录执行 `docker compose exec waf waf status` 查看运行版本，`docker compose logs --tail=50 waf` 查看启动状态。探针检查轻盾进程和本地命令通道，应用连接需单独验证。
- 如需固定项目名，可在首次部署的 `.env` 中加入 `COMPOSE_PROJECT_NAME=qingdun`。后续更新保持项目名和卷名不变。在轻盾目录替换版本文件后，重新执行 `docker compose up -d --build`。本机版的配置不会自动复制进 Docker 卷。
- 使用非 root 用户 65532，根文件系统只读，未启用特权模式。自定义网络的访问授权及应用自身的对外端口由部署者维护。

## 可选的控制台 HTTPS

准备管理域名的证书链和私钥，确保容器用户 65532 可以读取这两个文件。把它们放在项目的 `admin-tls` 子目录，限制私钥权限。添加以下 `compose.override.yaml`，再执行 `docker compose up -d`。域名替换成实际值。

```yaml
services:
  waf:
    volumes:
      - ./admin-tls:/admin-tls:ro
```

在 `.env` 中设置管理域名及容器内的路径。

```dotenv
QD_ADMIN_HOST=console.example.com
QD_ADMIN_CERT=/admin-tls/fullchain.pem
QD_ADMIN_KEY=/admin-tls/privkey.pem
```

此时使用 `https://console.example.com:9090/` 登录。管理证书和业务站点证书分开配置。
