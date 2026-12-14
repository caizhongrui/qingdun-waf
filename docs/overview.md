# 轻盾 WAF · 设计与原型索引

[返回首页](../README.md) · [可运行版本的功能边界](09-development.md)

以下内容包含设计目标、交互演示和验收计划。请以可运行版本的说明核对已交付功能。

## 管理台交互原型（离线演示）

在浏览器打开[站点管理](../prototype/index.html#sites)，点击域名或「配置站点」。也可以直接打开[站点配置](../prototype/index.html#policy)。无需安装或启动服务。

- **配置本站**　在同一页调整[防护、限流与路径](../prototype/index.html#access)，选择内置和自定义规则，设置 IP 防护、CC、上传检查和[站点服务](../prototype/index.html#services)，处理[防护例外](../prototype/index.html#exceptions)或查看[规则命中统计](../prototype/index.html#rule-stats)。点「推荐配置」可预览适合该站点的观察和提醒项目。[图文说明](../prototype/README.md#hub)
- **管理范围**　「共享策略」负责跨站点复用和批量分配。[系统管理](../prototype/index.html#system)集中配置成员、通知、节点和升级。
- **[规则测试](../prototype/index.html#sandbox)**　选「文档搜索 → 开始测试」。浏览器在本地运行 Coraza 3.8.1，可比较不同 CRS 版本。勾选或取消内置规则后，点「测试差异」对比发布前后的结果。[查看差异示例](../prototype/hub-delta.png)
- **启用内置规则**　勾选整组，或点组名逐条选择，再点「发布修改 → 确认发布」。每个站点单独设置。
- **IP 防护**　选站点后，可以[封禁 IP 或网段](../prototype/index.html#ip-bans)、[添加白名单](../prototype/index.html#ip-allow)或[开启自动封禁](../prototype/index.html#ip-auto)。白名单只豁免 IP 封禁，仍执行内容检测和限流。
- **新增规则**　点「新增规则 → 登录页」，自动填入名称和 `/login`。保留「只记录」，点「预览规则 → 确认发布」。[直接试填](../prototype/index.html#add-rule) · [查看新增界面](../prototype/add-rule.png)
- **自定义检测**　选[组合检测](../prototype/index.html#match-rule)，用多个关键字检查搜索词，用正则表达式检查请求头。可选「全部满足」或「满足任一」，发布前就能[修改样本并查看逐项结果](../prototype/index.html#rule-test)。
- **修改规则**　在「自定义规则」找到对应行，点「编辑」。点「从策略库选择」可单独调整本站使用的策略。修改共享规则的内容请进入[共享策略](../prototype/index.html#maintenance)。
- **更新依赖**　点击左下角[防护引擎 → 更新](../prototype/index.html#updates)。可单独[导入 CRS 规则包](../prototype/index.html#update-crs)，或[导入带 Coraza 的网关升级包](../prototype/index.html#update-coraza)。文件摘要和演示清单签名在本地校验，安装和回退为模拟操作。[试用说明](../prototype/README.md#updates) · [升级设计与兼容性复验](03-delivery.md#updates)

这是离线演示。发布只改变当前页面的模拟配置，刷新后恢复示例数据。可从「演示模式 → 体验首次使用」接入第一个示例站点。

[图文说明](../prototype/README.md) · [站点规则截图](../prototype/policy.png) · [三个站点的内置规则对比](../prototype/index.html#builtin-assignments-944) · [SQL 注入规则](../prototype/index.html#rules-942) · [Java 检测过程](../prototype/index.html#rule-944100) · [152 条规则速查](../prototype/rule-guide.md)

## v0.2 主要变化

- **[防护策略模型](01-architecture.md#policy)** 按全局约束、站点默认和指定路径确定有效策略。附单接口支持 PATCH 的配置样例。防护模式和访问限流独立配置。
- **[规则执行流程](02-business.md#execution)** 对协议错误、限流、检查故障和正常规则建议分别处理。检测原因、最终动作和后端状态独立记录。
- **[误报处理](02-business.md#exceptions)** 先区分接口配置、限流、业务故障与内容误报。精确到单条规则的字段例外需要验证、确认、到期和撤销。
- **[配置发布与恢复](01-architecture.md#publish)** 候选策略先自检，持久化目标版本及审计后再切换。重启或回滚重新验证例外，保留撤销记录。

## 文档导航

| 文档 | 要确定的内容 |
| --- | --- |
| [09　开发版使用与验收](09-development.md) | 真实运行、构建、安装脚本、功能边界、回环基线与验证方法 |
| [01　技术架构与防护策略模型](01-architecture.md) | 流量拓扑、组件选型、信任边界、策略继承、数据对象、编译与版本恢复 |
| [02　核心业务逻辑与请求判定](02-business.md) | 站点接入、事务执行、处置优先级、复核与转拦截条件 |
| [03　双平台交付与验收计划](03-delivery.md) | Linux、Windows 安装与切流，20 组待验收场景及[评审追踪表](03-delivery.md#traceability) |
| [04　v0.1 评审记录](04-review.md) | [原设计](archive/v0.1/README.md)的 5 项 P0、3 项 P1 问题及[独立测试](review-engine/review_test.go)的适用边界 |
| [05　数据库详细设计](05-database.md) | 20 张配置表、5 张事件表、实体关系图、事务、索引与数据保留 |
| [06　工程结构和模块职责](06-project.md) | Go 目录、依赖方向、表的写入责任、内部接口与运行流程 |
| [07　管理接口](07-api.md) | CLI 与控制台共用的管理操作、版本冲突、幂等、参数及联调示例 |
| [08　开源 WAF 功能对比与首版建议](08-waf-comparison.md) | 重点对照 SamWaf，比较站点隔离、规则测试、例外、IP 封禁与版本升级，并列出首批试用前的验收项 |

## 数据库设计验证

两份迁移分别用于空的 [config.db](../internal/storage/sqlite/migrations/config/0001_init.sql) 和 [events.db](../internal/storage/sqlite/migrations/events/0001_init.sql)。配置库保留发布与授权历史，事件库独立清理。请求只读内存快照，不需要同步查询数据库。

可在项目根目录执行 `python3 -B tests/schema/test_schema.py -v`。这套[独立测试](../tests/schema/test_schema.py)使用 Python 3.9+ 标准库，需 SQLite 支持 STRICT、JSON 函数和外键。所有写入均在内存或临时目录中完成，Python 仅用于开发验证。

## 一次接入的完整过程

假设已有业务链路为 `访客 → Nginx:443 → 应用:8080`。保留证书和对外域名，将内部路径调整为 `Nginx:443 → WAF:9080 → 应用:8080`。若应用直接对外，则由 WAF 负责 443 和证书，应用迁到仅允许内部访问的地址。仅安装服务不会改变现有流量。

管理员配置访问域名、转发目标地址、接入方式和站点类型，只有特殊接口需要单独设置请求路径。系统预检后，首次发布进入规则观察，访问限流默认关闭。用请求编号确认访问经过 WAF，复核登录、查询、表单提交和 API 回调。完成误报复核后按站点开启规则拦截。需要限流时单独启用并验证。

## 关键取舍

| 设计决定 | 带来的好处 | 需要接受的边界 |
| --- | --- | --- |
| Go 单服务，内嵌管理控制台和 SQLite | 两个平台复用代码，减少外部服务和升级步骤 | 单机故障可能中断业务，严格高可用需要冗余节点 |
| 复用 [Coraza](https://github.com/corazawaf/coraza) 与 [OWASP CRS](https://github.com/coreruleset/coreruleset) | 重点开发接入、误报治理、事件定位和回滚功能 | 引擎兼容性、规则更新和业务误报仍须持续验证 |
| 只处理首批业务需要的入站请求 | 可以在回源前完成判定，明确资源上限 | 大文件、长连接、响应正文检测后置。网络层防护仍需保留 |
| 首次接入先观察，业务方确认后再拦截 | 可及时发现正常业务受规则影响的情况 | 规则观察只记录正常策略的拒绝建议。来源、格式、资源、检查失败和独立限流仍可能拒绝请求 |
| 配置编译成只读版本，事件异步落库 | 每个请求使用一致策略，降低慢查询对转发的影响 | 高负载下可能丢失部分事件，需显式报告缺口 |

## 开发起点

先验证最小链路。用一个独立测试后端和一条无害测试规则，在 Linux 与 Windows 上分别走通直接入口和已有代理入口。对比三次请求的结果。

| 请求 | WAF 预期结果 | 测试后端累计收到请求 |
| --- | --- | --- |
| 正常 JSON 请求 | 允许，正文保持一致 | 1 |
| 同一接口命中测试规则，站点处于观察 | 记录拟拒绝，允许回源 | 2 |
| 相同测试样本，站点切到拦截 | WAF 返回 403，记录规则编号和配置版本 | 2 |

随后验证字段例外、规则更新失败、端口冲突、进程重启和入口恢复。跨平台行为与资源开销通过验证后，再投入控制台和安装包开发。
