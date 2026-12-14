# 06　Go 工程结构、职责与内部接口 · v0.2

首版按一个 Go 模块、一个可执行程序设计。服务、CLI、管理控制台共用同一套应用逻辑。模块之间用本地 Go 调用。只有管理员工具和服务跨进程通信。下列路径为**目标目录**，目前已有 [SQLite 迁移](../internal/storage/sqlite/migrations/config/0001_init.sql)、[数据库测试](../tests/schema/test_schema.py) 和 [引擎验证模块](review-engine/review_test.go)。[现有实现](09-development.md)在 `cmd/waf`、`internal` 和 `prototype` 中，部分目标包仍由同一模块承担。

## 1. 目录与依赖方向

```text
waf/
├── cmd/waf/                       main.go，服务或 CLI 入口
├── internal/
│   ├── bootstrap/                 装配、启动、停机、故障恢复
│   ├── domain/                    配置、授权、判定、事件的值类型与约束
│   ├── app/
│   │   ├── configuration/         草稿、配置检查与差异预览
│   │   ├── release/               提交、确认、恢复与回滚
│   │   ├── review/                证据复核、例外和临时观察
│   │   └── reporting/             事件、审计、统计和上线检查
│   ├── policy/                    声明合并、路由编译、规则角色与有效时间段
│   ├── runtimecfg/                快照持有、获取、原子替换、资源回收
│   ├── gateway/
│   │   ├── ingress/               TLS、可信代理身份与请求视图
│   │   ├── limiter/               节点资源预算和独立的业务限流
│   │   ├── inspection/            正文校验与检测结果分类
│   │   ├── decision/              纯函数，合并结论和选择最终动作
│   │   └── upstream/              固定源站传输、错误归属和响应转发
│   ├── engine/coraza/             规则集实例与逐请求事务适配
│   ├── telemetry/                 脱敏、聚合、队列、批写与清理
│   ├── storage/sqlite/
│   │   ├── config/                配置库仓储与写事务
│   │   ├── events/                事件库仓储与写事务
│   │   └── migrations/            config/、events/，分库编号并嵌入程序
│   ├── assets/                    证书保管、规则制品、摘要与版本校验
│   ├── admin/
│   │   ├── cli/                   参数解析与本机管理客户端
│   │   ├── ipc/                   身份验证与命令分派
│   │   └── http/                  管理控制台、IP 白名单、会话、同源校验与 API
│   └── platform/                  *_linux.go、*_windows.go，服务与系统权限
├── web/                           中文控制台源码，发布时嵌入 admin/http
├── packaging/                     linux/、windows/，安装、升级、卸载资源
├── tests/                         schema/、integration/、e2e/、fixtures/
├── docs/                          设计文档及隔离的 review-engine/ 验证模块
└── go.mod                         产品模块，开始实现时确定正式导入路径
```

```mermaid
flowchart TD
    CLI["CLI / 管理控制台"] --> A["管理应用服务"]
    A --> DB["配置仓储与审计"]
    A --> P["策略编译器"]
    P --> E["Coraza 适配器"]
    A -->|"提交后安装"| S["快照管理"]
    G["HTTP 网关"] -->|"取得一次租用引用"| S
    G -->|"使用快照内实例"| E
    G --> D["统一判定"]
    D -->|"允许"| O["固定源站"]
    G -->|"只提交脱敏值"| T["事件队列与统计"]
    T --> ED["事件仓储"]
    A -->|"只读查询"| ED
```

图表示运行时调用。源码依赖遵循以下规则。

- `domain` 不引用具体数据库、HTTP 控制器、操作系统或 Coraza。策略与判定函数只接收值和显式时间，便于用固定样本测试。
- Go 接口定义在消费方。`app` 和 `gateway` 依赖所需的小接口，具体适配器在 `bootstrap` 中注入。生产包不能导入 `docs/review-engine`。测试用规则只在隔离实例加载。
- `gateway` 不导入 `database/sql`、任何仓储或管理包。引擎适配器不持有响应写入器，不选源站，不读写业务数据库。控制台无权绕过应用服务直接修改 SQLite。
- 跨应用流程经编排器调用。复核模块产出经过验证的授权变更，由发布模块统一提交。发布模块不依赖复核页面或事件查询实现，避免相互引用。

<a id="ownership"></a>
## 2. 谁负责什么

| 包 | 主要入口和返回值 | 数据所有权与边界 |
| --- | --- | --- |
| `bootstrap`、`platform` | Run、Start、Shutdown、OpenLocalChannel | 唯一装配入口。管理系统服务身份、Unix socket 或本地命名管道、权限、路径和优雅退出 |
| `domain` | Validate、Normalize、ScopeKey、PolicyDigest | 定义 ID、声明、结果枚举和摘要规范。相同输入必须产生相同输出 |
| `admin/cli`、`admin/ipc`、`admin/http` | Execute、Dispatch、ServeHTTP | 将系统身份和输入转成同一应用命令。浏览器接口见 [管理契约](07-api.md)，不得信任请求体中的操作者 |
| `app/configuration` | SaveDraft → Draft、Check → CheckReport、Preview → EffectivePolicy | 负责 drafts、模板复制、预检和差异。不写发布指针，不打开生产监听 |
| `assets` | ImportCertificate → CertRef、VerifyBundle → Manifest、Resolve → Handle | 证书及规则制品文件的唯一所有者。通过配置仓储登记 certificates、rule_bundles、rule_catalog，私钥不经常规配置导出 |
| `policy` | Check → CheckReport、Build → Candidate、Resolve → Plan | 校验站点与路由、生成方法和类型清单、有效字段映射、无例外基线与各时段实例。只生成候选数据，不提交 |
| `app/release` | Apply、Recover → ReleaseResult | 版本化配置、route_keys、grants、revision_grants、grant_revocations、releases、node_state 的唯一发布入口。负责事务、安装和确认。所有写服务共用 commands 与 audit_log |
| `runtimecfg` | Acquire → Lease、Install → Revision、Current → RuntimeStatus | 只读快照、引擎与连接池引用计数。切换不等待管理查询，不提前释放在途请求持有的实例 |
| `app/review` | Open、Conclude、ValidateGrant、PrepareObservation | 负责 review_cases 和授权草稿。复制获准证据，核验字段与样本。正式授权通过发布服务落库 |
| `app/reporting` | ListEvents、Explain、ReadStats、Readiness → Report | 只读两库与运行状态。区分未覆盖、未执行、未完整和证据缺口，禁止按明细条数计算总流量 |
| `gateway`、`ingress` | ServeHTTP、ResolvePeer、Normalize → RequestView | 取得快照并编排一次请求。限制头部、连接、时长，生成请求编号，构造可信身份，错误时不选默认站点 |
| `gateway/limiter` | Reserve → Permit、Check → RateResult | 进程内站点配额和令牌桶。资源失败与业务限流分开，版本发布不重置未改变的规则计数 |
| `gateway/inspection`、`engine/coraza` | ReadBounded、Inspect → Inspection | 前者管理受限正文与结果归类。后者运行入站事务，读取必要元数据并释放事务。禁止直接输出引擎审计文本 |
| `gateway/decision` | Decide → Verdict | 依据检查完整性、规则建议、独立限流和模式得出唯一动作，无 I/O |
| `gateway/upstream` | Forward → OriginResult | 仅接受已选定的固定源站与获准请求，校验证书和地址、重建可信头，分开返回源站码、实际码与传输错误 |
| `telemetry` | Record、TryEnqueue、Flush、Purge | 统计所有请求，只保存所需明细。负责 decisions、findings、decision_grants、minute_stats、loss_windows 的写入与到期清理 |
| `storage/sqlite` | Open、Migrate、WithWrite、AppendBatch、Query | 连接、SQL、检查行数、错误转换、备份与迁移。仓储执行写操作，业务是否允许写由上层决定 |

<a id="ports"></a>
## 3. 内部调用契约

以下是目标 Go 接口签名。类型名称在各消费包内按需引用，省略 import 和部分包前缀。它们用于界定目标边界，实装签名以源码为准。

### 3.1 配置与发布

```go
type Compiler interface {
    Check(ctx context.Context, in CompileInput) (CheckReport, error)
    Build(ctx context.Context, in CompileInput) (Candidate, error)
}

type ConfigStore interface {
    Receipt(ctx context.Context, id CommandID) (Receipt, bool, error)
    Load(ctx context.Context, rev Revision) (ConfigData, error)
    Head(ctx context.Context) (Head, error)
    WithWrite(ctx context.Context, fn func(ConfigTx) error) error
}

type ConfigTx interface {
    Receipt(id CommandID) (Receipt, bool, error)
    CheckBase(base BaseVersion) error
    CommitCandidate(cmd Command, data SealedConfig) (Receipt, error)
    Confirm(target Revision) error
}

type Publisher interface {
    Apply(ctx context.Context, cmd Command, change Change) (ReleaseResult, error)
    Recover(ctx context.Context) (ReleaseResult, error)
}

type Snapshots interface {
    Current() RuntimeStatus
    Acquire(started time.Time) (Lease, error)
    Install(candidate Candidate) (Revision, error)
}
```

| 类型 | 必需内容与生命周期 |
| --- | --- |
| Command、BaseVersion | 服务端确认的 actor、commandID、verb、payloadHash，基准 targetRev、authEpoch 和适用时的 draftID、editNo。首次发布 targetRev 为空 |
| CompileInput、CheckReport | 规范声明、固定依赖、授权集合、样本摘要、当前资源预算。报告列出字段级错误、差异、影响范围、checkHash 和是否可提交。预检即使通过也不锁定版本 |
| Candidate、SealedConfig | Candidate 同时持有不可变的配置数据和已编译资源。SealedConfig 仅含前者与摘要。写事务内分配新 rev，安装前给快照绑定该 rev。失败时关闭候选资源，安装成功后所有权转给快照管理器 |
| Head、RuntimeStatus | 持久目标、稳定版、最新撤销序号与内存运行版本分别读取。状态查询若跨越发布切换则重新读取，禁止拼接不同时刻的“成功”状态 |
| Change、ReleaseResult | change 类型为 publish、revoke、rollback、recover。结果包含 commandID、目标、运行、稳定版本、状态、错误码。复用命令凭据时查询现有应用状态，不再次切换 |
| Lease | 自带请求开始时刻和版本，提供只读路由、例外集合、检测器和源站引用。Acquire 成功后调用方必须 defer Release，最后一个引用释放后才回收旧快照 |

**写事务约定**　`WithWrite` 固定同一物理连接，执行 BEGIN IMMEDIATE，回调出错整体回滚，成功后提交。`ConfigTx` 不得逃逸到回调外。提交和确认分别使用两个短事务。禁止在回调中做网络探测、规则编译和证书导入。幂等查重早于版本冲突判断，响应丢失后的重试才能找回原结果。

```mermaid
sequenceDiagram
    participant U as 管理端
    participant P as 发布服务
    participant C as 编译器
    participant DB as 配置库
    participant S as 运行快照
    U->>P: 提交命令和基准
    P->>DB: 查询已接受的命令凭据
    Note over P,DB: 已存在时验证身份及参数，返回历史结果
    P->>C: 重验输入并构建候选
    C-->>P: 不可变数据及已编译资源
    P->>DB: 事务 A 查重、比较、封存、审计
    alt 并发重试、基准冲突或提交失败
        DB-->>P: 整体回滚
        P-->>U: 错误或原命令结果
    else 目标已持久化
        P->>S: 安装并读回版本
        S-->>P: 实际运行版本
        P->>DB: 事务 B 条件确认
        P-->>U: 已确认或待确认状态
    end
```

安装失败时禁止执行 B，按[恢复流程](05-database.md#release)处理。发布互斥覆盖从事务 A 到确认或转入恢复的整段过程，管理连接取消后由服务自己的有界任务收尾。预检和资源准备可在互斥区外完成。

### 3.2 请求链路

```go
type Router interface {
    Resolve(listener ListenerID, host, canonicalPath string) (Plan, error)
}
type RateLimiter interface {
    Check(at time.Time, key BucketKey, spec RateSpec) RateResult
}
type Inspector interface {
    Inspect(ctx context.Context, req RequestView, body BoundedBody) (Inspection, error)
}
type Decider interface {
    Decide(input DecisionInput) Verdict
}
type Forwarder interface {
    Forward(ctx context.Context, w http.ResponseWriter, req ApprovedRequest) OriginResult
}
type Recorder interface {
    Record(result SafeDecision, reasons []SafeFinding)
}
```

- `Router` 来自当前 Lease。Plan 包含站点、路由、合并结果、来源属性、两种模式和固定源站。方法不参与选择路由。按开始时间、媒体类型和有效授权选择对应的 Inspector。
- `RequestView` 与 `BoundedBody` 为请求内短生命周期数据。原始正文只在请求处理期间使用，校验后按原字节转发。`Inspection` 只返回阶段、覆盖、解析结果、检测原因、最终中断和建议。技术错误与正常拒绝建议分开返回。
- `DecisionInput` 汇总已经执行的步骤。`Decider` 只输出终止动作或允许转发，未完成必要步骤不能构造 ApprovedRequest。先行限流拒绝直接走本地分支。源站只有 `Forwarder` 可访问，响应开始后失败不再写第二个错误页。
- `SafeDecision` 与 `SafeFinding` 不引用请求、明文正文、引擎事务或共享可变缓冲。Record 先记数，再尝试非阻塞入队。队列已满返回业务结果并标记缺口。限流、引擎和存储错误的处置必须符合[业务判定表](02-business.md#decisions)。

### 3.3 复核和事件

```go
type EvidenceReader interface {
    Read(ctx context.Context, id RequestID, ordinal int) (SafeEvidence, error)
}
type ReviewService interface {
    Open(ctx context.Context, cmd Command, ref FindingRef) (Case, error)
    Conclude(ctx context.Context, cmd Command, in Conclusion) (Case, error)
    ValidateGrant(ctx context.Context, proposal GrantProposal) (Validation, error)
    PrepareObservation(ctx context.Context, in ObservationRequest) (Change, error)
}
type EventStore interface {
    AppendBatch(ctx context.Context, batch EventBatch) error
    List(ctx context.Context, filter EventFilter, cursor Cursor) (EventPage, error)
    Purge(ctx context.Context, before time.Time, limit int) (int, error)
}
```

`SafeEvidence` 只包含稳定标识和受控摘要。`FindingRef` 是 requestID 与 ordinal，避免一个请求有多个原因时创建错误例外。`Conclusion` 带 caseID 和 editNo。`Validation` 绑定基准版本、字段映射、规则包、例外作用域与样本结果。任何输入变化都使旧验证无效。事件查询返回不透明的时间与请求编号游标。写批次须有上限，单批错误不能无限重试或使网关等待。

## 4. 启动、停机与测试分层

1. **启动**。取得本机服务单实例锁，核验身份、目录、库标识与迁移版本。先建立受控本机修复通道，再恢复已提交目标、重算有效授权并自检。无已发布站点时仅提供管理控制台与本机命令通道。事件库异常时单独提示缺口。
2. **运行**。管理监听与业务监听使用不同 mux，不共用认证路径。服务进程拥有唯一配置写入口，CLI 不直接打开数据库。证书导入和规则编译受独立资源预算约束。
3. **停止**。拒绝新发布与新连接，等待在途请求至截止时间，释放快照，限时刷新队列并记录缺口，最后关闭数据库和系统通道。已提交未确认目标交给下次恢复。
4. **测试**。纯函数测试覆盖继承、作用域、时钟边界与判定矩阵。仓储测试覆盖事务失败、并发基准与授权撤销。集成测试使用隔离的测试源站和无害规则验证请求计数。原生 Linux 和 Windows 服务验收按 [T01 至 T20](03-delivery.md#traceability) 执行。
