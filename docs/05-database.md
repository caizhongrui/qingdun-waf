# 05　SQLite 数据库详细设计 · v0.2

**产品设计 v0.2 · 存储版本 1**　本文将[策略模型](01-architecture.md#model)、[请求判定](02-business.md#decisions)和[误报复核](02-business.md#exceptions)落实到两份独立的 SQLite 文件。建表、索引、外键和触发器已提供可执行脚本。本章记录基础结构。当前开发版在此基础上增加了[配置快照和封禁](../internal/storage/sqlite/migrations/config/0002_runtime.sql)、[复核目标与封禁审计](../internal/storage/sqlite/migrations/config/0003_review.sql)、[控制台账号凭据](../internal/storage/sqlite/migrations/config/0004_account.sql)、[控制台访问设置](../internal/storage/sqlite/migrations/config/0005_console_access.sql)、[Docker 应用访问](../internal/storage/sqlite/migrations/config/0006_docker_access.sql)、[事件耗时](../internal/storage/sqlite/migrations/events/0002_performance.sql)，配置库与事件库当前版本分别为 6 和 2。`docker_access` 按规范化服务名记录暂停开关和独立版本，变更同事务写 `audit_log`。版本化站点文档的 `docker` 标志决定是否使用服务名转发，缺省为否，旧文档的摘要保持兼容。`console_access` 仅保存当前节点一行设置，`enabled` 默认关闭白名单，`entries` 为 IP 和 CIDR 字符串数组，`revision` 从 0 递增。更新时校验原版本并同事务写入 `audit_log`，不随站点发布、回滚或导出。`console_credential` 为单行表，保存随机盐、Argon2id 校验值、方案编号与更新时间。密码不进入配置快照、导出、命令或审计，成功更改时仅写操作类型和时间。

| 数据库 | 用途与写入者 | 可执行定义 |
| --- | --- | --- |
| `config.db` | 20 张表。管理服务提交配置、授权与审计。单写者，事务失败不切换流量 | [配置库迁移 0001](../internal/storage/sqlite/migrations/config/0001_init.sql) |
| `events.db` | 5 张表。后台工作线程批量保存脱敏结果、统计与缺口。允许按保留策略清理 | [事件库迁移 0001](../internal/storage/sqlite/migrations/events/0001_init.sql) |

**最重要的关系**　一次发布产生一份完整配置版本。站点、源站、策略和路由在同一版本内关联。一次请求只读一个内存快照，结束时产生一条逻辑决策，可关联多条检测原因。需要复核时，配置库单独保存必要证据。即使事件过期，审批、撤销与发布历史仍能解释当时的授权。

**插件模式增量**　[配置库 7](../internal/storage/sqlite/migrations/config/0007_nginx.sql) 允许可信代理监听上的插件站点不绑定源站。站点文档 `entry` 可选 `nginx`、`openresty`、`traefik`、`haproxy`、`envoy`，与 `proxy` 共用监听器。兼容已有事件库，所有插件检测通过复用内部原因码 `nginx_allow`。插件站点不写入 `origins`，其 `sites.origin_id` 为空，可选 Docker 服务关联保留在版本文档。[事件库 3](../internal/storage/sqlite/migrations/events/0003_nginx.sql) 允许 `nginx_allow` 记录本地检测通过的 204 和空应用状态码。`forward` 在该模式表示建议继续，最终结果需查 Nginx。两次迁移都保留原有记录，重建索引或触发器，并在提交前检查外键。

## 1. 存储约定

- Linux 使用 `/var/lib/waf/`，Windows 使用 `%ProgramData%\WAF\`。两个库和各自的 WAL、SHM 文件置于本机受限数据目录。证书和密钥由独立保管模块管理。数据库只记录受控引用、用途、指纹与期限，不存私钥、口令、管理会话或原始请求。
- 技术基线采用 SQLite STRICT 表、JSON 函数、局部索引和触发器。构建时验证实际嵌入版本与功能，生产选择含 [WAL 重置问题修复](https://www.sqlite.org/wal.html#walreset) 的版本，建议 3.51.3 或更新的维护版本。参考 [STRICT 表](https://www.sqlite.org/stricttables.html) 与 [JSON 函数](https://www.sqlite.org/json1.html)。
- 每个连接在事务外启用并读回 `foreign_keys=ON` 和 `recursive_triggers=ON`，设置有界 `busy_timeout`。数据库采用本机 WAL，配置写连接用 `synchronous=FULL`，事件写连接可用 `NORMAL`，接受断电时部分最近事件丢失。只读连接启用 `query_only`。Go 连接池通过连接初始化钩子或受控的 [modernc.org/sqlite 连接参数](https://pkg.go.dev/modernc.org/sqlite)逐连接初始化。不能只在启动时执行一次。[外键约束](https://www.sqlite.org/foreignkeys.html)与[冲突替换行为](https://www.sqlite.org/lang_conflict.html)要求关注连接级设置。
- 所有 `*_ms` 时间点为 UTC Unix 毫秒，`duration_us` 为微秒。`rev` 为服务端递增正整数，允许跳号。`epoch` 为独立的授权撤销序号，初始值 0。其他业务 ID 是不含隐私的稳定字符串，区分大小写。域名预先转为小写 ASCII 规范形式，路径区分大小写。摘要使用规范化输入的 SHA-256 小写十六进制，数据库检查长度，服务验证内容。
- 外部字段用 lowerCamelCase，数据库为 snake_case。API 省略路由项代表继承，显式 null 非法。入库后用 SQL NULL 表示继承。集合使用去重、排序后的 JSON 数组。结构化 JSON 只承载列表和草稿，正式关联均有关系键。未知站点用 NULL，已知站点未命中精确路径时，事件中使用固定 `default`，配置路由不能使用这个编号。
- 除草稿、复核状态、节点指针和事件统计等明确可变记录，配置事实均追加写入。禁止用 `INSERT OR REPLACE` 实现修改。每条迁移以 SQL 文件为字段类型、空值、约束和索引的精确定义。操作系统文件权限、服务鉴权和备份完整性仍需单独保证。

<a id="release"></a>
## 2. 版本、提交与审计

```mermaid
erDiagram
    rule_bundles ||--o{ rule_catalog : contains
    rule_bundles ||--o{ revisions : pins
    revisions o|--o{ revisions : parent
    revisions o|--o{ drafts : base
    revisions ||--o| releases : sealed
    commands ||--o| releases : commits
    releases o|--o| node_state : target
    releases o|--o| node_state : stable
    commands o|--o{ audit_log : records
    revisions o|--o{ audit_log : from_or_to
```

图中的可选连线允许首次启动无版本。`node_state` 全库只有一行。`revisions` 还可通过 `source_rev` 追溯回滚或恢复的来源。

| 表 | 主键与主要字段 | 责任与约束 |
| --- | --- | --- |
| `commands` | `command_id`，actor、verb、payload_hash、result_ref、accepted_ms | 已接受管理写操作的幂等凭据。同一操作人、动作、参数摘要的重复调用查回原结果。相同键不同内容返回冲突 |
| `drafts` | `draft_id`，base_rev、base_epoch、edit_no、editor、document、updated_ms | 可编辑草稿。按基准版本和撤销序号预检。保存时比较 edit_no，防止第二个编辑器覆盖第一个 |
| `revisions` | `rev`，parent_rev、source_rev、action、bundle_id、config_hash、created_ms | 完整配置的根。publish、revoke 基于当前目标。rollback、recover 另记内容来源。历史内容不原地修改 |
| `releases` | `rev` 同时引用 revisions，command_id 唯一，auth_epoch、check_hash、committed_ms | 成功插入即封存版本并推动目标指针。check_hash 绑定预检所用输入和验证清单。只有本表存在的版本才允许恢复 |
| `node_state` | `singleton=1`，target_rev、stable_rev 分别引用 releases | 首次均空。目标和稳定指针不同时有未完成发布。运行版本只从进程读回，重启不把旧内存状态当成事实 |
| `audit_log` | `audit_id`，command_id、actor、step、from_rev、to_rev、reason_code、summary、at_ms | 记录接受、提交、确认、失败和恢复。每个目标最多确认一次。失败命令可没有成功凭据，摘要只含受控内容 |
| `rule_bundles` | `bundle_id`，引擎、CRS、基础配置版本，manifest_hash、mapping_hash、artifact_ref | 清单摘要还覆盖编译选项与规则分类。制品按不可变引用保存，启动前验证完整性 |
| `rule_catalog` | `(bundle_id, rule_id)`，role、excludable | init、content、method、score、guard、control 六类。仅明确标记为可排除的 content 能创建例外。首次被版本引用后不再扩充 |

### 一次发布的事务边界

1. **事务外**。先查命令凭据，已接受的相同命令直接读回结果。新命令才读取草稿及其基准，检查证书、规则包、路由、字段映射、样本与预算。所有外部制品先持久化并校验。得到同一份规范化候选、输入摘要和已编译快照。禁止在写锁内编译和访问源站。
2. **事务 A**。专用写连接执行 [BEGIN IMMEDIATE](https://www.sqlite.org/lang_transaction.html)。先查命令幂等凭据，再校验草稿编辑号、基准、撤销序号和当前发布状态。写 commands、必要的撤销事实、revisions 和完整子表，最后写 releases。触发器再次校验封存条件并更新目标、写 committed 审计。任一步失败必须回滚整个事务，不能捕获单条失败后继续提交。失败摘要在回滚后另记，数据库不可写时报告本机故障。
3. **提交后**。原子安装快照并读回版本。新请求只使用新快照，旧请求继续完成。不因管理端断开而丢弃已经提交的应用任务。读回失败进入恢复流程。
4. **事务 B**。只在运行版本和目标一致时，执行下方条件更新并核对影响行数。确认触发器记录审计。返回零行时重新查询，区分已确认重试和目标冲突。确认失败显示“运行中、待确认”，不接受并行发布。

```sql
UPDATE node_state SET stable_rev = :runtime_rev
 WHERE singleton = 1 AND target_rev = :runtime_rev
   AND stable_rev IS NOT :runtime_rev;
```

| 故障位置 | 重启处理 |
| --- | --- |
| A 未提交 | 仍读取原目标。清理由失败候选产生且无引用的临时制品 |
| A 已提交，尚未切换或 B 未提交 | 先加载 target_rev，校验制品及最新撤销记录。自检成功则安装并补确认 |
| 目标自检失败 | 以当前目标为 parent、最后稳定版为 source 创建 recover 新版本。它是唯一允许在旧目标待确认时提交的恢复动作。安全版本不可用则不开放业务监听 |
| 手动回滚 | 使用 rollback 新版本。核对来源与现有授权交集、时间和撤销信息。历史版本中的旧审批不能自行复活 |

<a id="routing"></a>
## 3. 站点、路由与生效策略

```mermaid
erDiagram
    revisions ||--o{ listeners : owns
    revisions ||--o{ origins : owns
    certificates o|--o{ listeners : internal_tls
    certificates o|--o{ origins : origin_ca
    certificates o|--o{ sites : public_tls
    listeners ||--o{ sites : accepts
    origins ||--o{ sites : serves
    sites ||--|| policies : defaults
    policies ||--o{ routes : overrides
    route_keys ||--o{ routes : identifies
    routes ||--o{ field_bindings : registers
```

| 表 | 主键与主要字段 | 关系与生效规则 |
| --- | --- | --- |
| `certificates` | cert_id，kind、fingerprint、cert_ref、key_ref、not_before_ms、not_after_ms | server 用于站点或内部入口 TLS，ca 用于回源验证。轮换产生新 ID，密钥内容只在保管目录 |
| `listeners` | `(rev,listener_id)`，bind_ip、port、mode、tls_cert_id、trusted_peers | 同版本地址端口唯一。direct 无可信转发来源，proxy 必须登记可信来源。跨机加密、地址通配冲突由编译器核验 |
| `origins` | `(rev,origin_id)`，scheme、host、port、host_override、tls_name、ca_cert_id、health_path | 同版本多个站点可以指向同一源站，HTTPS 必须指定验证名称 |
| `sites` | `(rev,site_id)`，listener_id、host、origin_id、cert_id | `(rev,listener_id,host)` 唯一。两个复合外键阻止跨版本选取入口或源站。直接入口由站点持证，代理模式的公网证书归原代理 |
| `policies` | `(rev,site_id)`，template_version 与下表的全量初值 | 一个已发布站点恰有一条默认策略。首次加入目标的站点以观察开始。规则 PL1 与阈值 5 纳入规则包清单，本版不开放逐路由改写 |
| `route_keys` | `(site_id,route_id)`，path | 持久身份登记表。已有路由 ID 与原路径绑定，改路径需要新 ID。站点 ID 也不得转给无关业务 |
| `routes` | `(rev,site_id,route_id)`，path 和覆盖项 | 同版本同站点路径唯一。复合键绑定默认策略、永久身份和路径。方法不参与路径选择 |
| `field_bindings` | `(rev,site_id,route_id,method,media_type,field_source,field_alias)`，binding_hash | 限已核准的精确字段。来源为 json、form、query。无正文查询参数可使用内部类型 none。摘要绑定规范映射，升级或歧义需重新验证 |

| 策略字段 | 站点值 | 路由值 |
| --- | --- | --- |
| `methods / media_types` | 两个必填非空 JSON 数组 | NULL 继承，给值整体替换。编译器校验元素类型、重复项和解析能力 |
| `max_body_bytes` | 1 至 1,048,576 | NULL 继承，只能收紧。插入触发器读取同版本站点上限 |
| `rule_mode` | observe 或 block | NULL 继承，非空只能为 observe，临时观察另行叠加 |
| `rate_mode / rate_rps / burst` | off 不带参数，observe 和 block 需正速率、正突发容量 | 三列整体继承或整体替换。off 显式关闭。令牌桶只在内存 |
| `response_format / policy_hash` | html 或 json，基线检测摘要必填 | 格式可继承，保存合并后的基线检测摘要。最终请求摘要还纳入实际生效的例外组合 |

查询站点时使用 `(rev,listener_id,host)`，匹配路径使用 `(rev,site_id,path)`。两次查询都只在**构造快照或管理预览**时执行。实际请求查内存映射。完整性校验必须重算规范化摘要，不能信任客户端提交的哈希。

<a id="grants"></a>
## 4. 从复核到撤销

```mermaid
erDiagram
    sites ||--o{ review_cases : attributed
    routes o|--o{ review_cases : scoped
    review_cases o|--o{ grants : evidence
    field_bindings o|--o{ grants : field
    rule_catalog o|--o{ grants : rule
    grants ||--o{ revision_grants : referenced
    revisions ||--o{ revision_grants : selects
    grants ||--o| grant_revocations : revoked
    commands ||--o{ grant_revocations : records
```

| 表 | 关键字段与主外键 | 业务含义 |
| --- | --- | --- |
| `review_cases` | case_id，rev、site_id、可空 route_id、method、media_type、request_id、category、rule_id、field_source、field_alias、group_hash、owner、status、evidence、hits、first_ms、last_ms、edit_no | 从事件库复制获准摘要。聚合键由站点、版本、路由、方法、类型、原因、规则及字段计算。同组最多一张 open 或 needs_sample 单。结论 false_positive、upheld、other 终结原单，修订须新建并保留审计 |
| `grants` | grant_id，kind、basis_rev、site_id、route_id、owner、approver、reason、starts_ms、expires_ms。字段例外另有 case_id、bundle_id、rule_id、方法、类型、来源、别名、validation_hash | 仅接收已批准的有效结构。exception 必须关联相同范围的已确认内容误报、字段登记和可排除规则。observation 不允许携带例外字段，站点级路由为空。审批草稿与候选验证清单先保存在受控草稿和测试制品中 |
| `revision_grants` | `(rev,grant_id)` | 版本与授权多对多。一项授权可跨连续版本沿用。绑定时验证目标路由、字段映射、包版本、范围、时间重叠和撤销记录。临时观察只覆盖原已阻断范围 |
| `grant_revocations` | epoch，grant_id 唯一、command_id、revoked_ms、reason | 例外撤销和提前结束观察共用不可变记录。epoch 按写入递增。每次发布对比最新 epoch，阻止并发的旧草稿覆盖撤销 |

**事件与复核单间没有数据库外键。** 用 `request_id + ordinal` 在事件库读取一条可复核原因，先复制脱敏的最小证据，再在配置库内查验规则角色与字段登记、创建或合并复核单。源记录已删除且证据不足时提示补样，不能自动授权。未匹配站点的故障只进入诊断。已知站点的默认路由在复核单中转为 NULL，不能创建字段例外。

**有效集合**由同一快照、UTC 请求开始时刻和撤销记录共同决定。预编译各时间段，严格按 `starts_ms ≤ t < expires_ms` 选择。时钟异常或组合缺失时回到无例外基线并告警。基线不可用则 503。过期不依赖清理任务。回滚时只沿用当前仍授权的相同 ID。恢复旧备份无法核实最新撤销序号时，全部临时授权暂停并重新审核。

**例子**　R20 产生复核单 C7，R21 的 revision_grants 关联例外 E7，R22 记录撤销并去掉关联。选择 R21 回滚产生 R23 时，只复制仍合法的配置，不得再附加 E7。查询 R21 的历史成员依然能解释当时的请求。详见[文章编辑案例](02-business.md#exceptions)。

<a id="events"></a>
## 5. 事件、统计和数据保留

```mermaid
erDiagram
    decisions ||--o{ findings : explains
    decisions ||--o{ decision_grants : used
    minute_stats {
        INTEGER minute_ms
        TEXT writer_id
        INTEGER sample_no
        INTEGER total
    }
    loss_windows {
        TEXT window_id PK
        INTEGER first_ms
        INTEGER last_ms
        INTEGER dropped
    }
```

| 表 | 关键字段与关系 | 写入与读取 |
| --- | --- | --- |
| `decisions` | request_id 唯一，started_ms、duration_us、rev、site_id、route_id、method、media_type、client_tag、edge_ref、policy_hash、exception_set_hash、模式、检查结果、动作、返回码 | 每个保留的 HTTP 请求一行。`client_tag` 是原有的短期带密钥摘要，`edge_ref` 保存带 `ip1:` 标记的加密来源 IP。旧记录可为空。按时间、站点、版本路由和拒绝建议建立索引。握手失败只记连接诊断 |
| `findings` | `(request_id,ordinal)`，category、reason_code、rule_id、phase、field_source、field_alias | 一个决策可以有多条原因，随父行删除。仅记录受控原因，评分汇总放在 decisions.interrupt_rule，不作为内容原因。按 rule_id 反查 |
| `decision_grants` | `(request_id,grant_id)`，effect | 记录 selected 或可证实的 applied。请求明细清理时级联删除。通过 grant_id 逻辑定位配置库历史授权 |
| `minute_stats` | `(minute_ms,writer_id,rev,site_id,route_id,policy_hash)`，sample_no 与计数器 | 所有 HTTP 请求在内存聚合，按分钟分桶。未归属的维度用预留空串。按站点和时间查。请求明细不参与二次累加 |
| `loss_windows` | window_id，first_ms、last_ms、stream、reason_code、dropped | 标记明细或统计缺口。无法估计数量时用 NULL。事件库不可写期间先用内存和系统诊断记账，恢复后补记 |

### 两种 403 在库中的差异

| 场景 | rule_mode / advice | action / outcome | local_status | origin_status | sent_status |
| --- | --- | --- | --- | --- | --- |
| 规则建议拒绝，观察后源站拒绝 | observe / deny | forward / upstream | NULL | 403 | 403 |
| WAF 执行规则拒绝 | block / deny | block / local | 403 | NULL | 403 |
| 业务限流执行拒绝 | 任意 / none | limit / local | 429 | NULL | 429 |
| 请求不完整，检查失败 | 任意 / none | error / local | 503 | NULL | 503 |
| 检测通过，回源等待超时 | 任意 / allow | forward / timeout | 504 | NULL | 504 |

`coverage` 分 not_run、partial、complete。只有完整判定才能形成 allow 或 deny。`hard_check` 记录必要检查，`rate_result` 单独记录 off、within、would_limit、limited 或 not_run。`stage` 记录检查终止阶段。源站转发出错由 outcome 表示。连接中途断开保留已发出的状态，未发送则为空。评分不可得时用 NULL。

**事件来源**　事件库 v3 沿用可空的 `edge_ref` 字段。后台写入时对已校验的 IPv4 或 IPv6 地址使用 AES-256-GCM 加密，随机数随密文保存，附加认证数据绑定站点 ID 与请求编号。专用密钥 `event-ip.key` 保存在实例密钥目录。旧记录、密钥不可用或认证失败时不返回 IP，仍可查看事件中的脱敏标识。普通放行请求只进入汇总时不保存地址。

**落库与幂等**　请求线程先对全部请求计数，只有需保留的脱敏明细进入有界队列。后台单写者在一个事件事务内写 decisions 和子表。按 request_id 去重，重复批次验证原结果一致后跳过整组，冲突报警。聚合线程按进程启动生成 writer_id，提交同一桶的累积值。用更大的 sample_no 覆盖原快照，禁止重试时重复加总。完整检查数为 `total - partial - not_run`。would_limit 可与其他动作重叠。业务样本误拦率与已复核误报占比使用[各自的分母](02-business.md#metrics)。

**按游标翻页**　以站点事件为例，首屏省略游标条件，后续使用上一页最后一组键。需要按规则过滤时使用 EXISTS，避免一个请求出现多次。

```sql
SELECT d.request_id, d.started_ms, d.action, d.origin_status, d.sent_status
FROM decisions AS d
WHERE d.site_id = :site AND (d.started_ms,d.request_id) < (:ms,:id)
  AND EXISTS (SELECT 1 FROM findings AS f
              WHERE f.request_id=d.request_id AND f.rule_id=:rule)
ORDER BY d.started_ms DESC, d.request_id DESC LIMIT :n;
```

**保留与清理**　事件初值 7 天或 1 GiB，先达到者先处理。按时间索引分批删除最早 decisions，级联清理子表。minute_stats 与 loss_windows 独立按窗口清理，保留清理范围和缺口提示。监测主文件、WAL、空闲页和磁盘余量，删除行不保证文件立即缩小。优先复用空闲页，受控检查点与维护期压缩另设磁盘预算。预留配置库写空间。首版不自动裁剪配置历史、撤销和审计，监控增长，后续再设计可验证的归档。

## 6. 部署、迁移、恢复与验证

1. 建库前校验目标路径、服务身份、平台支持与 JSON 函数。确认新库为空。配置库 `application_id=1463895619`（WAFC），事件库 `1463895621`（WAFE）。两者独立 `user_version=1`。已有库的身份错误、版本过高或迁移序列缺失时禁止覆盖。迁移器按数值顺序执行相应文件，每份脚本自带事务，不在外层重复 BEGIN。脚本只执行一次，成功后检查版本、`foreign_key_check` 与 `integrity_check`。
2. 升级前暂停管理写入，排空事件队列，用 [SQLite Backup API](https://www.sqlite.org/backup.html) 分库做一致性快照，单独保护外部依赖和撤销序号证明。记录软件版本、两个 schema 版本、目标和稳定版本，以及文件校验值。两库不使用跨文件事务，事件库迁移失败不影响已验证的配置快照，须显式显示诊断和缺口。配置库无法恢复时不以空配置启动。
3. 回退二进制前同时恢复兼容的数据库及制品，核查撤销完整性和密钥可用性。恢复演练中检查目标重建、证书和两个入口。保留单机故障与脱敏事件可能丢失的边界。
4. 在项目根目录执行 `python3 -B tests/schema/test_schema.py -v`。该[独立测试](../tests/schema/test_schema.py)只使用 Python 标准库和测试数据库，无需连接真实源站。覆盖事务回滚、封存、授权、指标幂等和跨库留证。它不能代替 Go 驱动、原生双平台、进程崩溃和网关的端到端验证。

**约束分工**　SQL 守住主外键、同版引用、状态组合、时间窗口冲突、封存和撤销。服务负责鉴权、证书及制品校验、声明规范化、所有 JSON 元素验证、证据真实性、时钟可信度、原子切换和对外响应。两者必须一起验收。详见[工程与接口](06-project.md)。
