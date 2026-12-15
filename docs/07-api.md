# 07　管理接口契约 · v0.2

以下接口为目标契约。开发版已经接入部分操作，当前路由和载荷见[本机服务](../internal/bootstrap/admin.go)、[CLI](../internal/bootstrap/commands.go)和[开发版说明](09-development.md)。命令行经受操作系统权限保护的 IPC 调用应用层，控制台经独立的 HTTP 或 HTTPS 服务调用相同的应用层。HTTP 版本前缀为 `/api/v1`，与产品设计版本 v0.2、数据库版本 分开管理。

## 1. 调用约定

- 管理端口默认监听所有网卡，白名单对登录页及全部 API 生效。管理员在服务器上运行 `waf console` 获取一次性登录码，通过 `POST /session` 用一次性随机码或已设置的密码兑换短时会话。禁止把凭据放入 URL。写操作检查 Host、Origin、会话、CSRF 令牌和操作权限。`DELETE /session` 关闭会话。身份来自系统授权或会话，服务器忽略或拒绝外部伪造的操作者字段。
- 配置请求和响应使用 UTF-8 JSON，拒绝未知字段。所有 `*Ms` 为 UTC Unix 毫秒。引用 ID 作为不透明字符串使用，`rev`、`editNo`、`authEpoch` 为整数。列表使用 `limit` 和不透明 `cursor`，默认 50，建议上限 200。界面不接收任意 SQL、原始规则脚本或服务端文件路径。
- 站点和策略的持久化写操作必须携带 `Idempotency-Key`，映射到 commands.command_id。相同身份、动作、目标和规范参数的重试返回原资源引用与最新状态，重复键不同请求返回 409。写事务内再次校验。预检、只读查询和会话操作不占持久化命令号。
- 可编辑资源使用 `If-Match: "3"` 表示期望 editNo=3。版本变更请求必须带 `baseRev` 和 `authEpoch`，其中 `baseRev` 仅在尚未发布时可为 null。`checkHash` 绑定基准、完整候选、规则包、映射、验证结果和受影响的临时授权。服务端重算后再提交，不信任客户端传来的结论。
- 成功返回 200 或 201。已提交但未确认的版本返回 202 和命令查询地址。`confirmed` 表示已读回运行版本且确认事务成功。不能把 202 解释为已生效，也不能在超时后生成新的命令号盲目重试。

### 程序升级

- `GET /api/v1/status` 的 `version`、`managedUpdates`、`autoUpdate` 分别表示程序版本、系统服务升级支持和自动升级开关。站点配置发布号独立维护。
- `GET /api/v1/updates` 读取固定官网地址的清单，返回 `version`、`available`、`compatible`。不接受自定义下载地址。
- `PUT /api/v1/auto-update` 仅接受 `{"enabled":true}` 或 `{"enabled":false}`，要求管理员会话、CSRF、命令号、本机或 HTTPS。此设置只控制系统服务的定时任务。下载、备份和替换均由主机升级器完成。

### 删除已接入的站点

控制台只提交当前站点的 ID 和版本信息。向 `POST /api/v1/checks` 发送以下请求，收到 `checkHash` 后将其加入原请求，携带 `Idempotency-Key` 提交至 `POST /api/v1/releases`。

```json
{"baseRev":12,"authEpoch":0,"removeSite":"s1","label":"删除站点 portal.example.com","reason":"站点退役"}
```

`removeSite` 不能与配置文档、历史回滚或防护例外申请一同提交。服务端根据已发布的版本移除指定站点、专属策略及共享策略中的绑定和停用标记。新版本不再包含本站的临时观察和字段例外，提交时一并解除本站 IP 封禁。未发布的其他站点草稿不参与本次发布。删除最后一个站点后仍可登录控制台、查看历史和重新接入。外部代理、DNS、Docker 容器与应用级暂停状态由各自的管理入口维护。

### 本机代理自动接入

`POST /api/v1/proxy-connect` 仅操作已发布的代理站点。需要管理员会话、CSRF、命令号和本机或 HTTPS 访问。请求只接受 `site`、`revision` 和可选的 `confirm`、`installNjs`、`container`、`panel`。未选宝塔或容器时仅处理代理 IP 为本机回环的站点。首次调用仅读取主机预设位置，返回范围、文件数、是否自动重载与一次性确认令牌。`present` 表示已存在对应配置，不重复写入。

预览阶段不下载或安装模块。Nginx 会返回版本 `nginx`、检测说明 `njs`，仅需安装时返回 `installNjs: true`。第二次请求附上令牌。若预览需要安装，必须显式提交 `installNjs: true`，授权内容不匹配时返回 409。模块来源、版本、文件摘要和可用状态由服务端判定并随预览一并核对。令牌限同一会话、同一版本、同一配置，5 分钟内有效。使用时消耗，冲突返回 409。代理文件操作单独写入 `audit_log`。宝塔接入时，如需更新站点可信代理 IP，会额外生成配置版本。`prepared` 表示已写入等待加载，`reload_requested` 表示已发送重载命令，`audit_incomplete` 提示结果审计未成功。应通过正常请求核实代理实际加载状态。失败后请重新检查。网页不能指定配置文件、可执行文件、模块下载地址或检测地址。

### 宝塔 Nginx 接入

只读探测与接入授权相互独立。探测仍检查管理员会话、白名单、请求来源、CSRF 和命令号，不接受路径、地址、站点或写入参数。远程 HTTP 可发起只读探测，返回 `localConfirm: true` 时请走终端确认流程。浏览器预览和写入 `proxy-connect` 继续要求本机或 HTTPS。

- 在 `POST /api/v1/nginx-panel` 发送 `{}`，返回 `available`。找到正在使用的宝塔 Nginx 后，返回实测的 IPv4 来源 `proxy` 和宿主机回环检测地址 `detector`。检测通过宿主机启动器和一次性 HEAD 探测完成。若尚无站点监听，探测阶段会临时绑定检测端口，只响应本次探测，结束后关闭。探测不会登记站点或修改可信列表。
- 调用 `POST /api/v1/proxy-connect` 时传入 `site`、`revision` 和 `panel: true`，不要指定容器或安装 njs。预览返回 `peer`、`detector`、`module` 和一次性令牌 `token`。确认时以 `confirm` 传回令牌，再次验证实际连接来源、进程、端口和配置。更新来源后必须通过本站就绪检查。如接入失败，尝试通过新配置版本恢复原来源。已存在的匹配配置可只同步可信 IP。
- `GET /api/v1/status` 的 `inspected` 按站点 ID 返回本次加载配置后最近一次通过入口身份检查的请求时间（Unix 毫秒）。直接接入、代理串联和插件接入都计入，后续被 IP 防护或限流拒绝的请求也计入。0 表示尚未收到。内部连通性探测不计入。
- 「验证流量」先读取本站的 `lastSeen` 作为基准，再每 2 秒查询一次，最长等待 60 秒。只有配置版本一致且时间比基准新，才能确认有新请求。此操作不会主动向网站发包，也不区分发起验证的用户与其他访客。

### 本机 Docker Nginx 接入

以下操作沿用代理接入的身份和来源检查。Docker 转换本机连接来源时，若通过 HTTP 访问，另允许 Host 为回环主机及端口、持有一次性登录码换取的 5 分钟本机操作权限的会话。

- `POST /api/v1/nginx-containers` 发送 `{}`。返回 `containers`，每项含 `id`、`name`、`image`、`proxy`、`persistent`，可能含不可用原因 `problem` 和可确认的 `network`、`offer`。不提供容器环境变量、宿主机挂载源或任意 Docker 命令。
- `POST /api/v1/nginx-network` 仅接受 `offer`。只将轻盾容器加入已确认的本机网桥。凭据限当前会话、5 分钟、一次使用。重新查找会使旧凭据失效，执行时再次核对双方容器与网络。返回 `joined`。
- `POST /api/v1/proxy-connect` 的 `container` 为列表给出的完整 ID。站点须为 Nginx 且代理 IP 匹配。预览和确认均检查检测端口，返回容器名称 `container`，配置随容器删除时标明 `temporary`。确认绑定站点、版本、实例、检测地址和待写配置，变化后须重新检查。网页不接收镜像名、网络 ID、任意主机地址或脚本。

状态字段 `detectorHint` 仅在 Docker 中能确定唯一私有 IPv4 检测地址时提供建议值。

### 代理插件内部检测接口

OpenResty、Traefik、HAProxy 和 Envoy 使用 `POST /_qingdun/v1/inspect`，Host 和来源验证与下述接口相同。使用原始正文。由适配器覆盖 `X-Qingdun-Site`、`X-Qingdun-Method`、`X-Qingdun-Uri`、`X-Qingdun-Ip`、`X-Qingdun-Scheme` 和 `X-Qingdun-Protocol`，客户端同名字段不可参与决策。轻盾在检查前移除内部元数据，按原方法、路径、查询、头和正文执行已发布策略。所有适配器只接收判定，不存在向应用转发的操作。

#### Nginx njs 接口

该接口使用可信代理监听端口，独立于控制台 API。`POST /_qingdun/v1/check` 使用固定 `Host: qingdun-detector.invalid` 与 `X-Qingdun-Site` 中的已登记域名。先验证 TCP 对端是否匹配站点可信 IPv4。仅接受插件站点和具备相同信任关系的迁移前代理站点，禁止将检测调用转发给应用。`HEAD` 只确认检测进程存活和站点可用，返回 204 与 `ready`，不执行规则。

插件提交 JSON 字段 `method`、`uri`、`ip`、`scheme`、`protocol`、请求头键值对数组 `headers` 和 Base64 编码的 `body`。检测端以插件报告的客户端地址和协议为准，重新计算正文长度。返回 `X-Qingdun-Decision` 及 `X-WAF-Request-ID`。`allow` 对应 204，`deny` 对应明确拒绝的状态和内容。无有效判定或网络错误时，Nginx 继续按已有配置处理。更多限制见 [插件说明](11-nginx.md)。

## 2. 管理操作与数据表

表内路径均相对 `/api/v1`。配置发布的持久化命令还写 commands 及 audit_log。查询不返回私钥、原始命中、请求正文和身份令牌。登录管理员可在 `GET /status` 的 `events` 和 `GET /events`、`GET /events/{id}` 中读取事件来源 `sourceIp`。该字段与限流使用同一已校验地址。旧记录或无法确认来源时省略，`client` 仍为脱敏标识。`GET /diagnostics` 省略事件来源 IP。

| HTTP 操作 | 主要输入 → 输出 | 处理模块与主要数据 |
| --- | --- | --- |
| POST /session | `code` 或 `password` 二选一 → 会话 Cookie 与 CSRF 令牌 | 管理员凭据和短时会话 |
| GET /session | 无 → `csrf`、`passwordSet`、`canReset` | 仅返回当前会话的设置状态和限时重置资格 |
| PUT /docker-access | `service`、`paused`、`revision`、`baseRev` → `paused`、`revision` | 需登录、CSRF 和命令号。读取 `GET /status` 中的 `dockerAccess`，每个服务的状态独立于站点版本。仅接受当前配置已接入的 Docker 服务名。版本冲突返回 409，恢复连接失败返回 422 并保留暂停 |
| GET /console-access | 返回 `enabled`、`entries`、`revision` 和直连的 `clientIP` | 需登录，白名单只影响控制台 |
| PUT /console-access | 提交 `enabled`、`entries` 和 `revision`，返回保存后的完整设置 | 需登录和 CSRF。独立版本冲突返回 409，无效地址或启用时排除当前 IP 返回 422 和字段 `consoleEntries`。保存后下一次请求生效 |
| POST /password | `currentPassword`、`newPassword`、`confirmPassword`、`reset` → 保存后注销会话 | 管理员账号单独校验，首次设置无需旧密码。重置仅允许新登录码换取的短时会话。写入 console_credential 和 audit_log，不保存命令载荷或其摘要 |
| GET /status | 无 → 目标、运行、稳定版本，授权序号，站点模式与健康，事件缺口 | reporting，node_state、grant_revocations、运行快照、loss_windows |
| GET /traffic | 必填 `siteId` → `runningRev`、`lastSeen` | 需登录。仅查询本站运行快照，未知站点返回 404。响应禁止缓存，不包含 IP 或事件明细。 |
| GET /diagnostics | 可选 siteId → 目录、端口、受控源站、证书、容量与版本检查 | configuration、assets，仅读取已登记对象 |
| GET /revisions/{rev} | 版本号 → 规范化声明、规则包摘要、有效值来源、历史授权引用 | configuration，revisions 和同版配置子表。历史引用不代表当前有效 |
| GET /commands/{id} | 命令号 → verb、resultRef、状态、目标与确认结果 | release，commands、releases、audit_log、运行版本 |
| GET /audit | 时间、commandId、actor、游标 → 脱敏审计页 | reporting，audit_log |
| POST /certificates | 经授权导入的证书和密钥流，或 CA → certId、指纹、期限 | assets，受限保管目录和 certificates。专用上传处理，不进入普通 JSON、草稿或日志 |
| GET /bundles | 无 → 可用引擎与规则组合、清单摘要 | assets，rule_bundles、rule_catalog。首版只选择随包验证的组合 |
| POST /drafts | baseRev、authEpoch、可选配置声明 → draftId、editNo | configuration，复制当前配置到 drafts，首次使用空基线 |
| GET /drafts/{id} | 草稿编号 → 配置、基准和 editNo | configuration，drafts |
| PUT /drafts/{id} | If-Match、完整声明 → 新 editNo | configuration，更新 drafts。监听器、源站、站点、默认策略、路由和字段登记统一编辑 |
| POST /checks | 待检查的草稿、回滚来源、例外、撤销或临时观察提案 → checkHash、差异、错误、资源预算与影响范围 | configuration、policy、review，只读预检。CLI 可直接提交文件内容，不提供服务器路径 |
| POST /releases | draftId、editNo、baseRev、authEpoch、checkHash、确认信息 → ReleaseResult | release，新建 revisions、配置子表和 releases，触发 node_state 切换意图 |
| POST /rollbacks | sourceRev、baseRev、authEpoch、checkHash、reason → ReleaseResult | release，重新验证旧内容和当前授权交集，产生一个新版本 |
| GET /events | 时间、siteId、routeId、action、ruleId、游标 → 事件页与缺口 | reporting，decisions、findings、loss_windows |
| GET /events/{requestId} | 请求编号 → 唯一决策、按 ordinal 排序的原因、已选授权 | reporting，decisions、findings、decision_grants。没有持久化明细时不能推断该请求未发生 |
| GET /stats | 可选 `siteId`，按站点和分钟汇总。`Counts` 依次为请求总数、规则拦截、规则命中未拦截、限流拦截。`WouldLimit` 单列限流观察时的超额次数 | 与 GET /status 的 `stats` 同结构。访问限流和 CC 共用限流统计。事件 `rateResult=would_limit` 只说明限流未拦截，最终处理结果看 `action` |
| GET /readiness | siteId、候选检测摘要 → 关键样本、未复核问题、覆盖与缺口、是否可转阻断 | reporting，复核单、统计及受控测试证据。不可用数据标记未知 |
| POST /cases | requestId、ordinal、owner → caseId、editNo 或同组待复核单 | review，先读事件摘要，再写 review_cases。各库独立提交 |
| GET /cases | status、owner、游标 → 复核单列表 | review，review_cases |
| POST /cases/{id}/conclusion | If-Match、结论、脱敏证据摘要 → 新状态和 editNo | review，检查状态转换后更新 review_cases。结论不改变运行策略 |
| POST /exceptions | caseId、作用域、起止时间、原因、验证引用及发布基准 → grantId、ReleaseResult | review 校验，release 在同一事务写 grants、revision_grants 和新版本 |
| POST /observations | siteId、可选 routeId、截止时间、原因及发布基准 → grantId、ReleaseResult | review、release，创建独立临时观察。保留原业务限流配置 |
| POST /grants/{id}/revoke | 原因及发布基准 → 新 authEpoch、ReleaseResult | release，追加 grant_revocations，同时提交去除该授权的新目标 |

**为何接口采用草稿整版提交**　站点路由、源站、证书和策略必须在同一版本内成立。管理页面仍可提供“新增站点”“调整限流”等操作，页面保存只改草稿，预检和发布一次切换整个版本。导出与导入使用同一种脱敏声明，导入的授权、撤销事实和规则编号必须重新校验，禁止导入文件直接恢复审批。

## 3. 联调示例

### A. 修改一个接口的方法

站点管理员使用 `GET /status` 得到当前目标 20、运行 20、稳定 20、授权序号 4。创建草稿 D8 后，修改 [PATCH 示例](01-architecture.md#policy)中的目标路由，保存得到 editNo=3。提交预检。

```json
{
  "kind": "publish",
  "draftId": "D8",
  "editNo": 3,
  "baseRev": 20,
  "authEpoch": 4
}
```

预检指出受影响站点、具体路由、方法集合前后差异、是否需复验已有例外。管理员确认后调用 `POST /releases`，携带新命令号和本次预检的摘要。以下摘要仅为格式示例。

```json
{
  "draftId": "D8",
  "editNo": 3,
  "baseRev": 20,
  "authEpoch": 4,
  "checkHash": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "reason": "文章编辑接口经业务确认支持 PATCH"
}
```

若事务 A 完成后仍在安装，返回 HTTP 202。此时已有新的目标版本，当前请求仍可能由旧版本处理。

```json
{
  "commandId": "op-21",
  "state": "pending",
  "targetRev": 21,
  "runtimeRev": 20,
  "stableRev": 20,
  "authEpoch": 4,
  "statusUrl": "/api/v1/commands/op-21"
}
```

查询命令结果时，运行版本已是 21 而稳定版仍为 20 表示 `unconfirmed`。确认后该命令为 `confirmed`。历史命令结果保留原目标，另列当前运行态，不能把此后的正常发布标成先前命令失败。

### B. 复核并撤销一次内容例外

1. `GET /events/{requestId}` 获取原因明细。若是方法不匹配，走 A。若是登记字段的内容命中，选择具体 ordinal 创建复核单。
2. 提交结论 `false_positive` 与业务证据，确定单一登记目标。向 `POST /checks` 提交 `kind=exception`、caseId、站点与路由、方法、媒体类型、字段来源及别名、目标规则、负责人、起止时间、原因、样本引用和发布基准。服务核对分类与正反样本。
3. `POST /exceptions` 提交相同提案与 checkHash。服务器从已批准验证记录取 validationHash、从当前身份取 approver。校验通过才授予新 grantId。不得借此排除整个路由、评分汇总或解析规则。
4. 撤销时以 `kind=revoke` 预检并提交 `POST /grants/{id}/revoke`。撤销必须能在不重新提交历史业务样本时完成。原组合不可用时采用已验证的无例外基线。运行状态未核实时不得向操作者宣称撤销完成。

## 4. 统一错误与重试

```json
{
  "code": "BASE_CHANGED",
  "message": "运行配置已更新，请对比差异后重新预检。",
  "requestId": "admin-42",
  "field": "baseRev",
  "currentRev": 21,
  "retryable": false
}
```

| 状态码 | 示例代码 | 调用方处理 |
| --- | --- | --- |
| 400 | INVALID_INPUT | 修正字段类型、未知字段或非法格式 |
| 401 / 403 | SESSION_EXPIRED / FORBIDDEN | 重新从本机授权或检查权限，不自动重放命令 |
| 404 | DETAIL_UNAVAILABLE | 事件可能未保存或已过期。需要另行补充受控证据 |
| 409 | BASE_CHANGED、EPOCH_CHANGED、PUBLISH_PENDING、KEY_CONFLICT | 查询命令或当前版本，重新比较差异。相同键不能用于另一份内容 |
| 412 | EDIT_CHANGED | 草稿或复核单并发变更，重新读取再合并 |
| 422 | UNKNOWN_FIELD_TARGET、SCOPE_OVERLAP、CHECK_FAILED | 修订声明或证据，指出出错字段。不能自动扩大授权 |
| 503 | STORE_BUSY、STORE_UNAVAILABLE、NO_SAFE_SNAPSHOT | 先查命令结果。仅在明确可重试时用原命令号有界重试，服务不保证每个故障都能写入数据库 |

管理接口错误不计入业务请求拦截统计。详细字段只向授权管理员返回，不回显命中内容、内部异常堆栈和密钥。CLI 的 status、doctor、check、apply、rollback 分别调用状态、诊断、预检、发布、回滚应用服务。无人值守发布也要传入等价的版本和确认条件。
