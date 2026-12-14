# 轻盾 WAF · Docker 部署与应用访问管理

支持 Docker Compose v2 和 Linux 容器，适配 x86-64 和 ARM64。可在 Linux 主机或使用 Linux 容器的 Docker Desktop 上运行。本开发版适合先在隔离环境验证。

## 已有反向代理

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

管理页面默认是 `http://服务器IP:9090/`。最后一条命令在服务器上签发 5 分钟有效的一次性登录码。登录后可以在「系统管理」中设置密码、控制台 IP 白名单。默认允许所有能连接到管理端口的 IP 打开登录页。通过 Docker 端口转发时，先核对控制台显示的当前 IP 是否代表预期客户端。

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
