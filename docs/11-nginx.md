# 轻盾 WAF · 在已有 Nginx 上启用插件

**适用场景**　客户已有 Nginx，原来通过 `proxy_pass` 直达网站或 HTTP/JSON API。希望保留应用地址、TLS、负载均衡及应用响应处理，轻盾退出时网站仍能访问。

```text
访客 ───→ Nginx ─── 原 proxy_pass ───→ 应用
           │   ↑
     请求副本   检测结果
           ↓   │
       轻盾独立进程
```

Nginx 在访问阶段等待检测结果。规则明确拒绝时，Nginx 返回本地响应。检查通过或检测不可用时，插件把决定交回 Nginx，包括原有身份验证等访问控制。轻盾不连接应用，不接收应用响应，也不会重试业务请求。故障时不会执行轻盾的封禁、限流和应用暂停。任何时候都必须生效的停机开关和身份验证应另在 Nginx 或应用侧执行。

## 宝塔 Nginx 自动接入

如果普通浏览器访问后仍显示「等待检测流量」，先确认已经在终端或页面确认接入，再用同一网址分别验证 HTTP/1.1 和 HTTP/2。部分宝塔自带的 Lua 模块不支持 HTTP/2 子请求。v0.2-dev.4 的 Lua 模板改用独立连接发送 HTTP/2 请求副本，无需关闭 HTTP/2。升级轻盾和助手后对已有站点重新预览接入，只有匹配原版的旧插件才会提示备份并更新。自定义文件不会被覆盖。已修复的站点不用重复接入。

从 v0.2-dev.3 起，在宝塔同一台 Linux 服务器上安装或升级轻盾，提示「启用本机宝塔助手？」时选 `y`。系统服务版和以 root 运行的标准 Docker 一键部署支持此功能。助手用 systemd 随系统启动，重启或替换轻盾后自动重连。关闭启动窗口不影响宝塔检测。它只处理宝塔请求，不新增公网端口，不向轻盾容器挂载 Docker 管理套接字。

已有同版部署也可单独补开。Docker 一键版在宝塔终端以 root 运行 `/root/.qingdun-docker/waf panel-helper --setup --docker`，Linux 系统服务版运行 `sudo waf panel-helper --setup`。首次无人值守安装可用 `QD_PANEL_HELPER=1` 明确启用，未授权不会自动安装。助手使用内部默认检测端口 9080，允许映射至不同的回环端口。自建 Compose、非标准目录或无 systemd 时，在同机保留带权限的 Docker 启动窗口。

本机或 HTTPS 控制台可以直接预览并确认。通过远程 HTTP 登录也能检测并保存站点。请将保存后显示的命令复制到宝塔终端，核对本站预览后输入 `y`。回车取消。每次确认都会重新验证版本、来源与站点配置。若需停用助手，使用 `systemctl disable --now qingdun-docker-panel.service`，系统服务版改为 `qingdun-panel.service`。停用不会撤销已接入站点。

1. **新站点**　在「站点管理 → 接入站点」选「已有反向代理 → Nginx」。在站点信息中确认已识别「宝塔 Nginx」，输入访问域名，检查并发布站点。已有站点直接从「配置站点 → Nginx 插件配置 → 宝塔 Nginx」点「检测并接入」。
2. **核对预览**　轻盾从宿主机发起临时探测，从检测端的实际连接读取可信代理 IP。Docker 使用映射到宿主机回环地址的实际端口。界面会显示域名、可用的 Lua 或 njs 模块、可信 IP 和检测地址。无需手填 IP、转发目标或关联 Docker 应用。
3. **一键接入**　确认后只同步本站可信代理 IP，检查检测端连接，备份需修改的文件，写入检测配置。通过 Nginx 配置检查后请求平滑重载，保留原有证书和应用转发。接入文件已一致时只验证并同步。检查或重载命令失败时尝试恢复原文件和可信 IP。
4. **验证流量**　正常访问一次网站，再刷新「站点管理」。收到插件请求后会显示「最近检测」时间。单纯发布、端口探测和健康检查不会改变该时间。服务重启或发布新版本后重新等待首个检测请求。若重建容器后网络或端口变化，请重新检测。

自动接入核对 `/www/server/nginx/sbin/nginx` 的运行进程、`/www/server/nginx/conf/nginx.conf` 和 `/www/server/panel/vhost/nginx/` 下的单域名站点。支持 `location /` 和 `location ^~ /` 直接转发，保留独立的证书验证与禁止访问文件规则。优先验证现有 Lua 模块，否则检查可用的 njs。不会直接给宝塔的定制 Nginx 安装发行版模块。未找到兼容模块、存在冲突的访问处理器、复杂转发或多份匹配站点时，停止写入并提示原因。代理主机需有读取、备份配置及重载服务的权限。

## 快速接入

在「站点管理 → 接入站点 → 已有反向代理」选 Nginx。输入域名，点「发布并检查接入」。轻盾会查询 Nginx 版本并使用临时配置检测 njs 能力。预览时不下载软件包，不更改现有站点。

| 检查结果 | 控制台操作 |
| --- | --- |
| 已内置或已加载 | 点「备份并接入」，轻盾复用已有模块 |
| 已安装但未启用 | 点「备份并接入」，轻盾加入模块加载指令 |
| 缺少模块且有匹配版本 | 核对版本及来源，点「安装 njs 并接入」 |
| 已有模块不兼容、安装来源不明或版本不在清单 | 停止接入，保留现有文件并显示原因 |

### 支持哪些环境

已有模块优先复用。缺少时，轻盾按当前 Nginx 的实际安装来源、版本、架构和模块接口选包。Linux 自动安装支持 x86-64 与 ARM64，使用 [nginx.org 官方包](https://nginx.org/en/linux_packages.html)。清单覆盖 1.30.1 至 1.30.9 和 1.31.0 至 1.31.11 的可用组合，部分系统仅提供其中几个版本。

| 运行环境 | 缺少 njs 时的处理 |
| --- | --- |
| Debian 12、13 或 Ubuntu 22.04、24.04、26.04 | 使用 `dpkg-query` 核对版本，按发布清单校验 SHA-256，用 `dpkg-deb` 提取模块 |
| CentOS Stream 9、10 及 EL8、EL9、EL10 兼容系统 | 识别 nginx.org 的 `.elN.ngx` 包，使用 `rpm`、`rpmkeys` 和 `rpm2archive` 核验签名、包名及架构后提取模块。公钥导入临时目录，不改系统密钥库 |
| Alpine 3.22 至 3.25 | 核对已安装的软件包和版本，用内置 nginx.org 公钥和 `apk` 验签，再核对包内信息 |
| Linux 容器，包括 Windows Docker Desktop | 以容器内的系统及架构为准。在控制台选择容器并确认接入 |
| Windows 原生 Nginx | 检查现有模块和按 nginx.exe 精确匹配的内置模块。缺少匹配项时只接受管理员指定的可信来源，仍须兼容 |

CentOS 7、系统自带仓库、定制编译版和清单外版本可复用通过检测的已有模块，缺少匹配包时停止。不会自动换源或升级 Nginx。

只有明确确认安装后，轻盾才读取离线包或下载[匹配的模块](https://nginx.org/en/docs/njs/install.html)。只提取 HTTP 模块，不运行 njs 包内的安装脚本。模块保存在配置目录的 `qingdun-…` 子目录。先在临时配置试加载，再备份并修改原配置。检查通过后请求平滑重载。下载、核验或试加载失败时不修改原配置。检查、登记或重载命令失败时尝试恢复原文件并清理本次新建的模块。已发布的站点策略保留，可重新检查。

### 已有 Docker Nginx

1. 在运行 Nginx 容器的主机上完整解压轻盾。确保本机 Docker 客户端能管理该容器。轻盾可以直接运行在主机上。如果轻盾也用 Docker，打开「启动 Docker 轻盾」（Windows 选 `.cmd`，Mac 选 `.command`，Linux 选 `.sh`），使用窗口中的登录码并保留窗口。已有本项目的轻盾容器时会复用。关闭窗口只会断开管理连接。
2. 在本机打开控制台或用 HTTPS 登录。在「站点管理 → 接入站点 → 已有反向代理」选择 Nginx。填写域名，在「Nginx 运行环境」选择 Docker 或 Windows 的 Docker Desktop。轻盾会查找运行中的官方 Nginx 容器，自动填入代理来源 IP。多个容器时请核对名称。自定义镜像可用 `qingdun.nginx=true` 标签明确允许查找，仍须兼容标准路径和下方检查。
3. 如果轻盾容器与 Nginx 没有共同网络，且 Nginx 只有一个网络，可在页面确认「让轻盾加入网络」。只选择可信的本机网桥，加入后该网络内的容器也能连接轻盾。轻盾使用 [Docker 网络连接](https://docs.docker.com/reference/cli/docker/network/connect/) 的低网关优先级，保留原默认网关，不修改 Nginx 网络。旧版 Docker 不支持网关优先级、网络不唯一或重建容器时，请检查网络配置。若轻盾直接在 Linux 主机运行，业务监听地址须覆盖容器可达的网桥地址。
4. 点「检查配置 → 发布并检查容器」。已发布站点也可以从插件配置点「接入 Docker 容器」。轻盾会在目标容器内验证检测连接、检查配置与 njs。核对容器和域名后点「一键接入」或「安装 njs 并一键接入」。轻盾自动备份、检查配置并请求平滑重载。显示已发布仅表示保存了站点策略，请确认代理接入结果，并用正常请求检查轻盾是否收到检测记录。
5. 接入后保留原有 `proxy_pass`。容器重建、IP 改变后可能需要重新加入网络、核对代理来源地址并再次接入。建议为生产站点使用稳定的内网地址。

**权限与范围**　页面仅支持本机 Docker 的 Linux x86-64 和 ARM64 容器。使用启动账户的 Docker 权限，通过 [docker exec](https://docs.docker.com/reference/cli/docker/container/exec/) 临时运行免安装包中对应架构的程序，要求容器中有 `sh`、可执行临时文件并可读写配置。默认程序为 `/usr/sbin/nginx`，配置为 `/etc/nginx/nginx.conf`。不接入特权容器。不把 Docker 套接字挂进轻盾，不开放额外的管理端口。预览后容器重启、配置变化或授权过期时需要重新检查。

**可选命令行**　分开部署或无法在页面操作时可选「改用宿主机命令」。在宿主机的解压目录运行向导生成的命令。Windows PowerShell 使用 `.\waf.exe`。请替换为容器可以访问的轻盾检测地址。去掉 `-apply` 可先预览。多个容器时将 `auto` 换成指定容器名。

```sh
./waf connect -site shop.example.com -container auto -detector 172.20.0.3:9080 -apply -install-njs
```

**重建容器**　建议完整挂载可写的 `/etc/nginx` 目录。只挂载单文件、只读配置或单独挂载 `conf.d` 可能导致恢复不完整，轻盾会停止接入。没有挂载时配置与备份只保留在当前容器，重建后需重新接入。

**精简镜像**　缺少 `libxml2` 时，授权安装包括通过 Alpine 软件源补齐运行库。轻盾先模拟，只接受列出的新增依赖，保留已安装的库。若配置已持久化而镜像缺少依赖，轻盾会停止，避免下次重建无法加载。该场景请选已含运行库的完整镜像。

### Windows 原生 Nginx

轻盾优先查找同一账户、相同权限运行的 `nginx.exe`，再检查 PATH。默认以程序目录为启动目录，读取 `conf/nginx.conf`。非标准启动目录用 `-workdir` 指定绝对路径，多实例可用 `-bin` 和 `-config` 指定。已有兼容模块放在 Nginx 的 `modules` 目录或由主配置加载时可直接识别。

本次核对的 [Windows 官方发行包](https://nginx.org/en/download.html) 1.30.9 和 1.31.11 中，`nginx.exe` 的 PE 导出目录为空，标准 [njs 模块](https://github.com/nginx/njs/blob/1.0.3/nginx/ngx_http_js_module.c) 所调用的 Nginx 函数无法从这两个程序导入。当前免安装包未附带 Windows njs DLL，也不会替换客户的 `nginx.exe`。Windows Docker Desktop 中的 Linux Nginx 请直接按上方页面向导接入。

针对提供模块接口的定制版，轻盾按 `nginx.exe` 的完整 SHA-256 选择随包 DLL，再核对 DLL 摘要、处理器架构并试加载。有可信供应商提供对应构建时，管理员可以一次性给轻盾进程配置 `QD_NJS_WINDOWS_SHA256` 和 `QD_NJS_WINDOWS_URL`（固定 HTTPS DLL 地址，不跟随跳转）。也可以在 `QD_NJS_CACHE` 绝对目录下放置 `ngx_http_js_module.dll`，同样需要独立提供 SHA-256。轻盾根据 nginx.exe 本身核对 DLL 架构并试加载，失败后保留原配置。没有可信构建时，不会下载第三方替代品。Windows 也可通过 Docker Desktop 的 Linux 容器使用官方模块。

**命令行**　在同机启动轻盾后先预览，再确认执行。已有模块时可以省略 `-install-njs`。分开部署见[反向代理接入说明](12-proxies.md)。

```sh
./waf connect -site shop.example.com -adapter nginx
./waf connect -site shop.example.com -adapter nginx -apply -install-njs
```

**离线环境**　官方原始包需保留文件名。Debian 和 Ubuntu 的 `.deb` 默认放在 `/var/cache/apt/archives/`，CentOS 的 `.rpm` 和 Alpine 的 `.apk` 默认放在 `/var/cache/qingdun/`。也可在启动轻盾前用 `QD_NJS_CACHE` 指定缓存目录。Docker 请把缓存放在 Nginx 容器可读取的位置，并提前准备好运行库。示例文件名为 `nginx-module-njs_1.30.8+1.0.2-1~trixie_arm64.deb`。缓存损坏时停止安装，不跳过校验。包内不预置第三方模块二进制。在线时只需在控制台确认。

**升级 Nginx 前**　同一实例的站点共用加载指令。请保留引用的轻盾代理目录，核对新版本与模块是否匹配，升级时同步准备对应模块并执行 `nginx -t`。当前版本不会随系统升级自动更换已加载的模块。完成接入后按第四节验证检测结果。

## 一、手动接入准备

- 在测试站点先验证。需要带 [ngx_http_js_module](https://nginx.org/en/docs/http/ngx_http_js_module.html#js_access) 的 Nginx，njs 至少 0.9.9。本次验证使用 Linux Nginx 1.30.8 和 njs 1.0.2。使用与 Nginx 二进制匹配的模块，缺少模块时可先尝试上方自动接入流程。Windows 版轻盾可以单独运行，未验证原生 Windows Nginx 的 njs 模块。
- 使用普通网站或 HTTP/JSON API 的独立 `location`，请求体上限设为 1 MiB 以内。插件需要[读取请求体](https://nginx.org/en/docs/njs/reference.html#r_read_request_array_buffer)。避免挂在流式上传、文件下载专用路径、WebSocket、SSE、已使用其他 `js_access` 的位置。保留现有的鉴权，使用默认 `satisfy all`。有改写路径或多层代理时，先核对原始 URI、站点域名和 Nginx 识别的客户端 IP。
- 执行 `./waf connect -site portal.example.com -adapter nginx -out qingdun`，将域名换成实际站点。把生成的 `qingdun` 目录放到 Nginx 机器的 `/etc/nginx/qingdun/`。确认目录内有 `qingdun.js`、`http.conf` 和 `access.conf`，仅管理员能改写。源码目录为 `packaging/nginx/`。备份现有 Nginx 配置。
- 轻盾默认用 HTTP 接收检测，优先选择同机回环或隔离的私有网络。检测副本包含原始参数、Cookie、授权头和请求体。不要把 9080 发布到公网，不要让不可信容器共享检测网络。跨不可信网络应先建立受保护的隧道。不要将管理端口 9090 用作检测地址。

## 二、在控制台登记站点

1. 启动轻盾。已有安装请先停止旧服务、备份数据目录和密钥，再升级。打开「站点管理 → 接入站点 → 已有反向代理 → Nginx」。
2. 填写访问域名和轻盾实际看到的 Nginx 来源 IPv4 地址。同机原生部署一般是 `127.0.0.1`。无需输入转发目标或上传证书。Docker 版可选填服务名和端口，例如 `orders-api:8080`，只用于关联暂停和恢复访问。
3. 选择所需规则并发布。首次发布使用观察模式，规则命中只记录。输入格式检查、IP 封禁、独立限流及手动暂停仍可拒绝请求。**发布只使轻盾开始接受检测，不能证明 Nginx 已加载插件。**

已按「代理串联 WAF」接入的站点，请从「配置站点 → 接入与转发 → 改用内置插件 → Nginx」查看迁移步骤。同一可信代理可先用现有规则验证插件。将 Nginx 调整为直接转发到应用并同时启用插件，验证成功后再确认切换轻盾站点。不要让同一请求在插件和反向代理中重复检测。切换完成后，轻盾停止为该域名转发，站点标识与规则保留。

## 三、给原配置增加检测

下面仅展示指令所在位置，按现有配置增量合并。模块已加载时不要重复加载。`http.conf` 在整个 http 块只引入一次。将示例域名换成控制台登记的固定域名。

```nginx
# nginx.conf 顶层。模块路径按发行版调整
load_module modules/ngx_http_js_module.so;

http {
    include /etc/nginx/qingdun/http.conf;
    server {
        # 原有的监听、证书和域名保持不变
        server_name portal.example.com;
        location / {
            # 站点域名已写入生成的 access.conf
            include /etc/nginx/qingdun/access.conf;

            # 这一行表示客户原有配置，实际地址、路径和请求头仍按原配置
            proxy_pass http://my_existing_app;
        }
    }
}
```

`access.conf` 默认访问 `http://127.0.0.1:9080`。修改过轻盾 `-proxy-port` 或分开部署时，按实际位置调整 `$qingdun_detector`，地址不带路径，使用固定地址。每个受保护的 location 都要加载 `access.conf`。不要让客户端选择检测地址或站点。确认两端可达后先执行 `nginx -t`，成功后再按原部署方式重载，例如 `nginx -s reload`。

## 四、验证与故障处理

- 新增一条只匹配测试路径的自定义规则，以观察模式访问，核对应用收到一次请求和轻盾的命中记录。插件检测通过时，轻盾内部的 204 只表示建议放行。客户端实际状态码请看 Nginx 或应用日志。
- 核实没有误报后开启拦截，再次请求测试路径，应看到 403 和 `X-WAF-Request-ID`，应用没有收到该次请求。独立限流可返回 429，手动暂停应用可返回 503。
- 在隔离环境中停止轻盾。验证原应用仍可访问，Nginx 自身认证继续生效。恢复轻盾后再次请求，核对拦截恢复。切勿在生产站点做停机演练。
- 插件仅采纳带明确决定标记和请求编号的响应。连接失败、读取超时、无决定标记和引擎异常按原有 Nginx 流程继续。传输失败时，先以不带业务数据的 HEAD 请求检查检测服务。进程仍在响应时只跳过本次检测。若探测也失败，该站点暂停检测 2 秒，随后由下一次请求重新尝试。查看 Nginx 错误日志中的 `Qingdun` 和 `fail-open`，建议纳入告警。此时可能没有轻盾事件。
- 默认 [js_fetch_timeout](https://nginx.org/en/docs/http/ngx_http_js_module.html#js_fetch_timeout) 为 100 毫秒，约束相邻读写之间的等待。检测与探测都卡住时可能连续等待两次。上传时间、DNS、请求复制等另计。大 JSON 的正常检查也可能超时，应按真实业务的耗时和漏检容忍度调整。WAF 进程隔离不能避免 Nginx、njs 模块、主机或网络自身故障。应给 Nginx 保留足够 CPU、内存和连接数。
- 恢复原有直连方式时，移除受影响位置的 `include .../access.conf`，检查后重载。原 `proxy_pass` 保持不变。移除最后一个站点后再清理共用指令。轻盾的版本回滚不会改写 Nginx。

## 五、Docker 部署

免安装包已经合并端口设置，打开「启动 Docker 轻盾」即可。若只需重新[获取登录码](10-docker.md#获取登录码)，官网一键部署的用户可以在服务器任意目录运行 `docker exec -it qingdun-docker-waf-1 waf console`。以下双文件命令仅供源码和分平台 Docker 包使用。

使用 Docker Compose 2.24.4 或以上版本的 [端口覆盖](https://docs.docker.com/reference/compose-file/merge/#replace-value) 配置。对新建的插件专用实例，在发布包目录执行以下命令。后续管理此实例时也应同时指定这两个文件。需要兼容旧直连站点时，请保留这些站点原本需要的端口。

```sh
docker compose -f compose.yaml -f compose.nginx.yaml config
docker compose -f compose.yaml -f compose.nginx.yaml up -d --build
docker compose -f compose.yaml -f compose.nginx.yaml exec waf waf console
```

此配置保留控制台端口，检测端口仅映射到宿主机回环，不占用 80/443。控制台默认对所有网卡开放，按需设置 `QD_ADMIN_IP`、管理 HTTPS 和控制台白名单。宿主机 Nginx 使用 `127.0.0.1:9080`，经 Docker 网络转换后，轻盾看到的来源可能是网桥网关，登记 IP 前先核实。

Nginx 在另一个容器时，两个容器使用同一受控网络并分配稳定的内部地址。将 `access.conf` 里的检测地址改为轻盾的容器内网 IP 和 9080 端口，把 Nginx 容器的来源 IPv4 登记到站点。可按 `10-docker.md` 中的 `QD_NETWORK` 和 `QD_EXTERNAL_NETWORK` 设置共享网络。应用只需让 Nginx 能访问。Nginx 的启动、健康检查及重启策略不要依赖轻盾。

源码验收可在独立测试机上执行 `QD_IMAGE=qingdun-waf:0.2-dev.4 sh tests/nginx/run.sh`，需已有轻盾镜像、Docker、Go、Node、playwright-core 和 Chrome。测试仅创建临时容器，使用回环管理端口 19971 和随机业务端口。
