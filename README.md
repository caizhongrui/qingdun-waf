# 轻盾 WAF

[项目官网](https://caizhongrui.github.io/qingdun-waf/) · [Docker 一键部署](https://caizhongrui.github.io/qingdun-waf/#docker-deploy) · [English](README.en.md) · [下载免安装包](https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev.5/qingdun-waf.zip) · [版本说明](https://github.com/caizhongrui/qingdun-waf/releases/tag/v0.2-dev.5) · [使用手册](docs/09-development.md) · [Apache-2.0](LICENSE)

轻盾是一款面向网站和 HTTP/JSON API 的自托管 Web 应用防火墙。你可以保留已有反向代理，在同一个控制台为每个站点选择规则、测试匹配条件、处理误报和回滚配置。

核心使用 Go、[Coraza](https://github.com/corazawaf/coraza) 和 [OWASP CRS](https://github.com/coreruleset/coreruleset)。管理界面和规则随程序提供，数据存入本机 SQLite，无需单独部署数据库。

> [!IMPORTANT]
> **v0.2-dev.5 是预发布版本。** 请先在隔离环境试用。默认管理端口 `9090` 监听所有网卡，首次启动前请限制网络访问。远程管理请配置 [HTTPS 和访问白名单](docs/09-development.md#远程管理和控制台白名单)。不要将检测端口 `9080` 暴露到公网。

## Docker 一键部署

先启动本机 Docker 并使用 Linux 容器。轻盾自动识别 `docker compose` 或独立版 `docker-compose`，需要 Compose v2 或更高版本。Linux x86-64、ARM64 或 Apple 芯片 Mac 在终端执行以下命令。可以先[查看启动脚本](website/docker.sh)。

```sh
curl -fsSL https://caizhongrui.github.io/qingdun-waf/docker.sh | sh
```

首次下载时，输入 `y` 使用内置 GitHub 加速代理，回车默认从 GitHub 直接下载。中断后用同一账号重新运行即可续传。参见[下载加速与无人值守安装](docs/10-docker.md#下载加速与无人值守安装)。

Windows x64 使用 Docker Desktop，[下载启动器](https://caizhongrui.github.io/qingdun-waf/qingdun-docker.cmd)后双击运行。启动器自动下载并校验免安装包，在本机构建镜像和启动容器。

**端口被占用时**，回车尝试建议端口或输入新端口，启动成功后自动保存。也可以把命令末尾的 `| sh` 改为 `| QD_ADMIN_PORT=19090 sh`。[查看端口设置](docs/10-docker.md#端口设置)。

**登录控制台**　打开启动窗口显示的地址，输入一次性登录码。远程访问时将 `127.0.0.1` 换成服务器 IP，保留实际管理端口。接入 Docker Nginx 时保留终端窗口。

**获取新登录码**　官网一键部署后，可在 Docker 服务器的任意目录执行以下命令。新码 5 分钟内有效，只能使用一次。

```sh
docker exec -it qingdun-docker-waf-1 waf console
```

如果容器名不同，用 `docker ps` 查看轻盾容器的名称或 ID，再替换命令中的 `qingdun-docker-waf-1`。[登录常见问题](docs/10-docker.md#获取登录码)

此方式用于已有反向代理，保留 80 和 443。重复启动沿用同一项目和数据卷。已使用其他方式部署的实例不会自动迁移。参见[端口、持久化与离线部署](docs/10-docker.md)。

![轻盾控制台展示站点流量、拦截趋势和规则分布](docs/implementation/dashboard.png)

## 选择接入方式

| 现有环境 | 请求如何到达应用 | 轻盾离线时 |
| --- | --- | --- |
| 已有 [Nginx](docs/11-nginx.md)、[OpenResty、Traefik、HAProxy 或 Envoy](docs/12-proxies.md) | 代理把请求交给轻盾检查，继续使用原有转发目标 | 检测超时或不可用时，原代理继续转发。轻盾的拦截、限流和暂停访问暂时失效 |
| 由轻盾接收 HTTPS | 访客 → 轻盾 → 应用 | 请求依赖轻盾，需另行准备可用性方案 |
| 已有代理串联轻盾 | 访客 → 代理 → 轻盾 → 应用 | 请求依赖轻盾，需另行准备可用性方案 |

## 快速开始

下载并完整解压 [qingdun-waf.zip](https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev.5/qingdun-waf.zip)，保留 `artifacts` 目录。可用 [SHA256SUMS](https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev.5/SHA256SUMS) 核对文件完整性。

| 运行环境 | 启动方式 |
| --- | --- |
| Windows x64 | 双击「启动轻盾.cmd」 |
| Linux x86-64 / ARM64 | 在解压目录执行 `./waf console` |
| macOS Apple 芯片 | 双击「打开轻盾.command」 |
| [Docker](docs/10-docker.md) | 在 Docker 宿主机打开「启动 Docker 轻盾」，Windows 选 `.cmd`，macOS 选 `.command`，Linux 选 `.sh` |

1. 保留启动窗口，打开窗口显示的控制台地址（本机默认 `http://127.0.0.1:9090/`），输入一次性登录码。可在「系统管理 → 账号与密码」设置密码。
2. 进入「站点管理 → 接入站点」，填写访客使用的域名，选择接入方式和要启用的规则。
3. 发布后，使用代理插件的站点先完成代理接入。在「站点管理」点「验证流量」，刷新一次网站或调用接口。轻盾会在 60 秒内检查本站是否收到新请求，其他访客的请求也会计入。
4. 点「查看本站概览」确认请求量。正常放行的请求通常没有单条安全事件。新站点的规则默认只记录，建议先验证登录、表单和 API，再开启拦截。请求格式检查、容量限制和独立限流仍可能拒绝请求。

站点较多时，可按域名或 Docker 应用名搜索。「近 24 小时请求」包含历史版本的访问。「本版本待验证」表示近期有访问，但本次启动或切换配置后尚未收到新请求。

### 设置访问限流

进入「站点管理 → 配置站点」，点「访问限流」选择处理方式。选择「观察」时，超额请求只记入限流记录。选择「拦截」并发布后，超额请求会收到 HTTP 429。防护模式单独控制规则拦截。

同时改了本站的防护设置和内置规则时，点「一起预览并发布」即可核对两类变更，确认后只生成一个版本。取消预览会保留本页草稿，刷新浏览器会清除未发布的修改。

每个 IP 分开计数。平均速率为每秒 1 次、最大突发量为 60 时，额度充足的 IP 可以连续请求 60 次，之后每秒恢复 1 次额度。把最大突发量设为 1 后，连续两次请求间隔不足 1 秒就可能触发限流。网页通常会并发加载图片、脚本和接口，建议先观察正常访问，再确定额度。

在「安全概览」中点击「限流拦截」可查看近期记录。超额仅记录和实际拦截分开统计，包含访问限流及高频访问防护（CC）。在事件详情中，点「查看限流设置」可直接打开本站对应的访问限流或高频访问防护设置。点「同 IP 事件」可在当前时间范围内查看该来源在本站的其他近期记录。

在「安全事件」中可搜索和复制来源 IP，点开详情可为该站点发起封禁或加入白名单，确认后生效。白名单只豁免 IP 封禁，限流仍独立执行。来源 IP 取自轻盾实际用于计数的地址。多层代理场景下，请确认最前端已正确识别访客地址。

只有保留明细的事件会加密保存来源 IP。旧版事件仅保留脱敏标识。远程查看时建议使用 HTTPS，备份时请保管好密钥目录。

### 软件升级

[Linux x64 系统服务包](https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev.5/qingdun-waf-v0.2-dev.5-linux-amd64.tar.gz) 和 [Windows x64 系统服务包](https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev.5/qingdun-waf-v0.2-dev.5-windows-amd64.zip) 支持原地升级。旧版用户保持服务运行，解压新版后重新执行 `sudo sh install.sh` 或管理员 PowerShell 中的 `.\install.ps1`。然后通过本机或 HTTPS 打开「系统管理 → 软件升级」，可选择每天凌晨 3 点自动升级，默认关闭。切换版本会短暂重启轻盾。[查看升级和备份说明](docs/09-development.md#软件升级)

官网一键部署的 Docker 用户请保持原容器运行，在宿主机用原账号重新执行上方一键部署命令，或重新下载 Windows 启动器。在「是否原地升级」时输入 `y`，升级会短暂重启轻盾，保留端口、站点和数据卷。直接按回车继续使用原版本。

### 删除站点

在「站点管理」找到域名，点「配置站点」旁的「删除」，核对域名后点「确认删除」。使用插件时，请先移除该域名的轻盾检测配置。由轻盾直接转发请求时，请先切换流量或确认网站已停用。

删除会发布新版本，停止本站防护，移除专属规则、共享策略绑定、IP 封禁和防护例外。共享策略本身、其他站点和历史记录保留。轻盾不会修改外部代理配置，也不会停止或删除 Docker 容器。

### 已有宝塔 Nginx

新版支持[检测并接入宝塔 Nginx](docs/11-nginx.md#宝塔-nginx-自动接入)。从 v0.2-dev.3 起，在宝塔同机安装或升级 Linux 系统服务版、以 root 使用 Docker 一键部署时，按提示启用宝塔助手。关闭终端后仍能自动识别可信代理 IP。在「接入站点」选择「已有反向代理 → Nginx」，通过本机或 HTTPS 确认接入。公网 HTTP 仅能识别，保存后按页面提示到宝塔终端确认。

### 已有 Docker Nginx

在向导中[选择 Nginx 容器](docs/implementation/nginx-docker.png)，核对自动填写的代理地址。若两个容器没有共同网络，仅在信任该网桥时[确认让轻盾加入](docs/implementation/docker-network.png)。点「发布并检查容器」，核对域名和配置范围，再点[一键接入](docs/implementation/docker-confirm.png)。轻盾会检查 njs、备份配置、测试并请求平滑重载。

页面接入要求本机 Docker 客户端有管理权限，支持匹配的 Linux 容器。Windows Docker Desktop 可使用 Linux 容器。**原生 Windows Nginx** 需要兼容的模块接口，当前包未提供 Windows njs DLL。详见[版本与挂载要求](docs/11-nginx.md)。

## 每个站点可以单独设置什么

- **攻击防护**　从 152 条内置规则中按组或逐条选择，查看 SQL 注入、跨站脚本、命令注入等规则的中文检测说明。
- **自定义规则**　指定请求字段，用多个关键字、正则表达式以及「全部满足 / 任意满足」组合条件。发布前先测试匹配结果。
- **访问控制**　管理 IP 白名单、地址和网段封禁、高频攻击自动封禁、请求频率与突发容量。
- **误报与恢复**　从安全事件定位命中的规则和字段，复核后为支持的字段设置限时例外。通过配置版本查看和恢复历史配置。
- **Docker 应用**　按服务名暂停、恢复访问，同一服务关联的站点一起生效。该操作不启停容器。

![在一个站点内配置内置规则、自定义规则和访问控制](docs/implementation/policy.png)

当前主要支持 JSON 和 URL 编码表单，正文上限 1 MiB。文件上传、流式传输、WebSocket 和多节点管理尚未开放。请对照[已实现范围](docs/09-development.md#4实现边界)和[实测记录](docs/implementation/acceptance.md)评估适用性。

## 从源码运行

需要 Go 1.26。以下命令用于 Linux 或 macOS，管理端口仅绑定本机。

```sh
git clone https://github.com/caizhongrui/qingdun-waf.git
cd qingdun-waf
CGO_ENABLED=0 go build -trimpath -o waf ./cmd/waf
./waf console -admin-bind 127.0.0.1
```

在 Windows PowerShell 中用 `go build -trimpath -o waf.exe ./cmd/waf` 构建，再运行 `.\waf.exe console -admin-bind 127.0.0.1`。构建全平台免安装包还需要 Python 3 和 Docker，执行 `python3 packaging/build.py --docker`。

## 文档与参与

| 目标 | 入口 |
| --- | --- |
| 配置站点、账号、证书、运维和备份 | [运行指南](docs/09-development.md) · [Docker 部署](docs/10-docker.md) · [反向代理](docs/12-proxies.md) |
| 理解防护与数据流 | [架构](docs/01-architecture.md) · [业务逻辑](docs/02-business.md) · [数据库](docs/05-database.md) · [接口](docs/07-api.md) |
| 查看设计和路线 | [设计索引](docs/overview.md) · [离线交互原型](prototype/README.md)，含未上线功能 |
| 提交反馈和代码 | [Issues](https://github.com/caizhongrui/qingdun-waf/issues) · [贡献指南](CONTRIBUTING.md) · [安全问题报告](SECURITY.md) |

轻盾自有代码采用 [Apache License 2.0](LICENSE)。第三方组件保留各自许可，详见 [NOTICE](NOTICE) 和发行包中的 `THIRD_PARTY_NOTICES.txt`。
