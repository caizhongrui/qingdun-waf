# 轻盾 WAF · 已有反向代理接入

**一个免安装包，五种内置适配。** 网站域名、TLS、访问认证、负载均衡和应用地址继续由现有代理维护。轻盾只检查请求副本。安装包无需另下载插件，原代理必须具备对应扩展能力并加载一次接入配置。

| 代理 | 使用的扩展 | 已验证的环境 | 操作 |
| --- | --- | --- | --- |
| Nginx | [njs 访问阶段](https://nginx.org/en/docs/http/ngx_http_js_module.html#js_access)，njs 0.9.9 起 | 1.30.8 + njs 1.0.2 | 简单同机站点可自动接入 |
| OpenResty | Lua 子请求（HTTP/1.x）和本机检测连接（HTTP/2） | 1.31.9.1 | 简单同机站点可自动接入 |
| Traefik | [本地中间件](https://github.com/traefik/plugindemo#local-mode) | 3.5.6 | 准备本地插件和路由，需重启 |
| HAProxy | [Lua HTTP 客户端](https://github.com/haproxy/haproxy/blob/v3.2.0/doc/lua-api/index.rst) | 3.2.28 + Lua 5.4 | 自动写入并检查，需重载 |
| Envoy | [HTTP Lua 过滤器](https://www.envoyproxy.io/docs/envoy/latest/configuration/http/http_filters/lua_filter.html#httpcall) | 1.35.13 | 自动写入并检查，需重新加载 |

## 1. 在控制台接入

1. 在「站点管理 → 接入站点」选「已有反向代理」，选择代理并填写域名。代理和轻盾在同一台主机且共用网络空间时，代理 IP 使用 `127.0.0.1`。
2. 点「发布并检查接入」。轻盾保存站点策略，首次发布默认观察。此时只读取代理配置。已有站点进入「站点配置 → 对应代理插件配置 → 检查自动接入」。
3. 核对域名、影响范围和加载方式，再点「备份并接入」或「备份并写入配置」。预览 5 分钟内有效，切换会话、预览另一站点或配置发生变化后请重新检查。
4. 按结果提示加载代理，访问站点，核对轻盾请求统计或安全事件。保存站点、写入配置或发出重载命令均不能单独证明已开始检测。

同机操作需在本机打开控制台，或使用 HTTPS 访问控制台。轻盾进程需要读取配置、写入相邻目录以及执行对应代理检查和重载的权限。只给出所需权限。网页不接收文件路径和可执行命令。轻盾不会升级系统软件包或停止代理。Docker 容器接入使用宿主机启动账户的 Docker 权限，轻盾容器不挂载 Docker 套接字。操作结果记录在「系统管理 → 操作记录」。

### 可自动处理的范围

- **Nginx 和 OpenResty**　单个明确域名，有 `location /`，支持同时存在 `/api/` 等普通前缀路径，每个路径均有独立 `proxy_pass`。保留转发地址和证书。自动检查原配置和修改后的配置，检查通过再[发送重载命令](https://nginx.org/en/docs/switches.html)。已有冲突的访问处理器、多域名、嵌套路径、复杂匹配等情况会停止。Nginx 会自动检测 njs。缺少时，支持的 Debian、Ubuntu、CentOS 和 Alpine 官方 nginx.org 包可按提示安装。Docker 直接在控制台选择 Nginx 容器并确认安装。Windows 原生接入需要提供相应接口的 Nginx 构建和匹配模块。见[版本清单和离线说明](11-nginx.md)。
- **HAProxy**　一个 global、一个 HTTP frontend、无其他 Lua 或冲突的 HTTP 客户端设置。按域名加入检测，开启该入口的请求缓冲。用 [HAProxy 配置检查](https://docs.haproxy.org/3.2/management.html) 校验，需按原运维方式重新加载进程。
- **Envoy**　使用本机静态 YAML，唯一匹配域名的 HTTP 路由，无冲突过滤器。自动写入检测集群和过滤器，执行 [Envoy 校验](https://www.envoyproxy.io/docs/envoy/latest/operations/cli)。按现有部署方式重新加载配置。
- **Traefik**　主配置和同目录下的单个 YAML 路由文件，通过 `providers.file.filename` 指定。匹配唯一、仅按域名判断的 Host 路由。指定进程实际工作目录，初次接入时需能创建 `plugins-local`。保留原中间件顺序。仅检查 YAML 结构。若[文件监听](https://doc.traefik.io/traefik/reference/install-configuration/providers/others/file/)未明确关闭，请在维护时段停止 Traefik，使用下方离线命令后再启动，避免原进程在插件可用前加载路由。Docker 标签、动态服务发现和多文件配置不自动处理。
- YAML 接入将重新排版修改过的文件，不处理模板、锚点和多文档。不要用自动接入改写由编排平台持续生成的配置。先在隔离环境核实备份、加载过程和实际请求。

### 备份与失败处理

预览不写文件。确认后锁定并复核配置，保留原文件的备份，在原目录替换文件。发生写入错误、配置检查失败、站点登记失败或重载命令失败时恢复本次修改。已发布的轻盾站点会保留，可以再次检查接入。重复执行相同接入不会重复插入配置。

备份路径显示在结果页或终端内。需要撤销时，对比备份并保留之后的其他修改，按原有运维流程恢复文件、检查并重新加载代理。多个站点共用的导入指令要等最后一个站点移除后再删除。轻盾策略回滚不改动代理文件。

## 2. 代理与轻盾分开部署，或使用非标准路径

如代理与轻盾分开部署，先发布站点，填写轻盾实际看到的代理来源 IP。在代理所在环境用同一免安装包运行一次接入命令。无需启动第二个轻盾服务。将示例地址替换为代理可以访问的轻盾内网 IP 和检测端口。以下命令仅预览，核对结果后追加 `-apply` 执行。Nginx 缺少 njs 时可依照提示同时追加 `-install-njs`。

```sh
./waf connect -adapter nginx -site shop.example.com -external -detector 192.168.1.20:9080
```

运行环境需要能访问代理自身的配置目录及程序。代理在容器中时，须确保对应配置目录可写、持久化且路径一致。单文件只读挂载、缺少可执行程序或跨容器没有管理权限时无法直接改写。不要向公网开放检测接口。

也可以在轻盾主机上运行以下命令。同机服务使用自定义数据目录时追加相同的 `-data`。本机 CLI 可以自动登记新站点，默认规则只观察，限流关闭，格式错误仍可能被拒绝。

```sh
./waf connect
./waf connect -site shop.example.com -apply
```

有多个域名时指定 `-site`。可通过 `-adapter` 选择代理，`-config` 和 `-bin` 指定非标准配置与程序。也可在启动轻盾前为该服务设置 `QD_NGINX_CONFIG`、`QD_NGINX_BIN`，其他代理相应替换大写名称。Traefik 工作目录可用 `QD_TRAEFIK_WORKDIR` 指定。环境变量和程序路径只能由可信主机管理员设置。

仅在 Traefik 已停止时，才可以用 `-offline` 确认准备离线配置。命令中的路径要与实际部署一致。

```sh
./waf connect -site shop.example.com -adapter traefik -workdir /srv/traefik -offline -apply
```

**旧站点迁移**　「代理串联 WAF」站点在「接入与转发」选择对应代理查看切换说明。恢复由原代理直连应用并验证检测后，再发布迁移。轻盾不会自动推断客户原先的上游地址。

## 3. 可选的文件导出

以下命令从主程序直接生成单站点接入文件。已登记站点且可连接本机管理通道时，可省略 `-adapter` 和 `-detector`，程序读取站点类型与检测端口。跨机器或容器时显式指定代理能访问的轻盾内网地址。以下 `127.0.0.1` 仅适合共用网络命名空间的情况。生成目录必须为新目录。

```sh
./waf connect -site shop.example.com -adapter traefik -detector 127.0.0.1:9080 -out shop-config
```

Windows 用 `.\waf.exe`。Docker 可在运行中的轻盾容器里将文件写到数据卷再复制出来，无需安装第二份程序。将示例地址换成实际的轻盾容器内网 IP。

```sh
docker compose exec waf waf connect -site shop.example.com -adapter traefik -detector 172.20.0.10:9080 -out /data/shop-config
docker compose cp waf:/data/shop-config ./shop-config
```

只合并对应的配置片段，保留原有的身份验证、请求限制和业务上游。在测试环境校验配置并按原代理的方式重载。

- **Nginx**　按 [njs 接入说明](11-nginx.md) 引入生成的文件。已生成的 `access.conf` 包含站点域名。
- **OpenResty**　在目标 `server` 内引入 `server.conf`，在原业务 `location` 内引入 `access.conf`。HTTP/1.x 使用内部子请求，检测路径 `/_qingdun_internal` 必须保持 `internal`。HTTP/2 通过 Lua 套接字向配置的检测地址发送请求副本，保留原请求方法、路径、来源、协议和正文。已有 `access_by_lua` 时需要人工合并。
- **Traefik**　将 `plugins-local` 合入 Traefik 工作目录，合并 `static.yaml`，加载静态插件配置。将 `dynamic.yaml` 中的中间件加入动态配置，把对应名称挂到本站路由。例如文件提供者的 `qingdun-shop-example-com@file`。同名配置只加载一次。首次加载静态插件需要重启 Traefik。
- **HAProxy**　将 `qingdun.lua` 放到 `/etc/haproxy/`，把 `global.cfg` 合入现有 `global`，把 `site.cfg` 加入本站 HTTP frontend 的后端选择指令前。合并前核对 [HTTP 客户端超时和重试](https://docs.haproxy.org/3.2/configuration.html#httpclient.retries) 对其他 Lua 客户端的影响。检查请求正文受 HAProxy 缓冲区限制，优先用于较小且有明确长度的 JSON。正文未完整缓冲时不能依赖其检测结果。
- **Envoy**　把 `cluster.yaml` 加入 `static_resources.clusters`，把 `filter.yaml` 放在本站 HTTP 监听器的 `envoy.filters.http.router` 前。示例以单站点为范围，其他域名不执行该过滤器。多个站点共用相同检测地址时共用检测集群。核对代理自身的缓冲上限。

## 4. 故障与验证

仅接入普通网站及常规 HTTP/JSON API。请求体限制在 1 MiB 内，并满足代理自身的缓冲要求。不要用于流式上传、WebSocket、SSE 或必须全程阻断的场景。请求副本含头部、凭证和正文，优先使用回环或隔离网络。9080 为内部 HTTP 接口，仅允许登记的可信代理访问。跨不可信网络需另行保护传输。禁止将客户端提交的转发头直接作为可信 IP。代理必须在轻盾不可用时也能独立启动。

检测成功时按原有访问控制决定是否交给应用。只有明确的拒绝决定才由插件返回相应状态。检测进程退出、无响应或没有返回有效决定时，适配器让原代理继续处理。检测超时本身有等待成本。**故障期间轻盾的封禁、限流和暂停访问都可能失效。** Nginx 的 njs 脚本会进一步检查进程存活，必要时短暂停检 2 秒。其他适配器逐请求重试检测。各代理自身的配置错误、请求上限、缓冲失败和进程故障仍可能影响应用。

接入后创建只匹配测试路径或测试 JSON 字段的规则。先观察命中记录，再启用拦截，核对应用计数不增加。仅在隔离环境中停止和恢复检测进程，验证原代理仍能访问应用、POST 正文不变、请求没有重复提交、规则自动恢复。源码验收见 `tests/proxies/auto.py`、`python3 tests/proxies/check.py --auto` 和 `tests/nginx/run.sh`。
