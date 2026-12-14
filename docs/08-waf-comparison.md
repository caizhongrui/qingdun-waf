# 08　开源 WAF 功能对比与首版建议

**调研日期 2026-12-14**　面向低成本、自托管、同时需要 Linux 和 Windows 的网站及常规 HTTP/JSON API。

**先评估 SamWaf，再决定自研范围。** 它与轻盾的使用场景最接近，已有双平台发行包、图形规则、站点防护、Coraza 与 CRS 集成、在线升级和测试。若主要目标是尽快保护现有网站，值得用真实业务的脱敏样本先试它。若核心要求是断网更新、精确控制例外范围、升级前确认哪些接口的结果会改变，建议把这三项作为轻盾的重点验收条件。

## 比较范围

本次核对 GitHub 版本标签、发行包、项目文档和部分关键源码。未部署对方产品，也未做同机压测或对抗测试。表中功能按对应项目公开资料描述，未查到的能力保留为待验证。不同项目自报的拦截率和误报率不用于排名。

轻盾的[当前交付物](../README.md)分三层。**已验证**的是 Coraza 与部分 CRS 版本的离线样本、SQLite 建表和约束。**可交互**的是[管理台原型](../prototype/README.md)，包含规则、IP 和更新流程。参考 SamWaf 补充的访问防护、站点服务和规则统计已合并到[站点配置](../prototype/README.md#hub)。跨站点复用和系统管理分别保留独立入口。**待开发**的有实际流量代理、管理服务、持久化发布和双平台安装。下文讨论的产品优势仍需在真实网关上验收。

## 1. 四个可查阅源码的项目

| 项目及核对版本 | 已公开的能力 | 与轻盾的主要差异 |
| --- | --- | --- |
| [SamWaf v1.3.25](https://github.com/samwafgo/SamWaf/releases/tag/v1.3.25) | [单程序启动](https://github.com/samwafgo/SamWaf/blob/v1.3.25/README.md)、Windows 和 Linux 发行包、图形及脚本规则、[CRS 管理与沙盒](https://doc.samwaf.com/guide/Owasp.html) | 和我们的安装目标最接近。已有证书自动续期、文件上传检查、WebSocket 转发、健康检查、负载均衡、通知、账号角色与双因素认证 |
| [BunkerWeb v1.6.20](https://github.com/bunkerity/bunkerweb/releases/tag/v1.6.20) | [NGINX、Linux、Docker、Kubernetes](https://github.com/bunkerity/bunkerweb/blob/v1.6.20/README.md)，[多站点](https://docs.bunkerweb.io/1.6.20/features/#multisite-mode)、[ModSecurity 与 CRS 3/4、插件](https://docs.bunkerweb.io/1.6.20/features/#modsecurity) | 适合已有反向代理或容器平台的团队。可参考其[证书自动化](https://docs.bunkerweb.io/1.6.20/features/#lets-encrypt)、[人机验证](https://docs.bunkerweb.io/1.6.20/features/#antibot)及站点级封禁。未把文档标有 PRO 的功能计入 |
| [open-appsec 1.1.38](https://github.com/openappsec/openappsec/releases/tag/1.1.38) | [与 NGINX、Kong、APISIX、Envoy 等集成](https://github.com/openappsec/openappsec/blob/1.1.38/README.md)，按应用流量学习，支持本地策略和集中管理 | 值得参考从学习到阻断的依据、[事件发起例外](https://docs.openappsec.io/setup-instructions/setup-custom-rules-and-exceptions)。集中界面与本地能力需分开看，[独立部署的本地调优](https://docs.openappsec.io/how-to/configuration-and-learning/track-learning-and-local-tuning-in-standalone-deployments)有环境限制且标为 Beta，高级模型另有许可 |
| [Janusec v1.6.1](https://github.com/Janusec/janusec/releases/tag/v1.6.1) | [应用网关](https://github.com/Janusec/janusec/blob/v1.6.1/README.md)包含 WAF、CC、验证码、自动续证、身份认证及 Kubernetes 入口，部署说明列出 Linux、systemd 和 nftables | 适合要一起解决应用登录与入口管理的团队。我们首版聚焦网站与 API 防护，统一登录、四层转发和全局负载均衡可后置 |

Coraza、ModSecurity 是可集成的检测引擎，CRS 提供规则。比较整套 WAF 时，还要看谁负责代理接入、证书、例外、升级和故障恢复。轻盾在[架构设计](01-architecture.md)中选择了把 Coraza 编入 Go 网关，和 SamWaf 的[引擎依赖](https://github.com/samwafgo/SamWaf/blob/v1.3.25/go.mod)有重合。相同引擎不保证规则、参数或误报结果相同。

### 两款常见产品另作参考

- **[雷池 SafeLine v9.4.7](https://github.com/chaitin/SafeLine/tree/v9.4.7)**　[官方版本表](https://waf-ce.chaitin.cn/version)把语义防护、人机验证、频率限制和黑白名单列入免费个人版。地域访问控制、审计、报告导出等分布在付费版本。其[部署文件](https://github.com/chaitin/SafeLine/blob/v9.4.7/compose.yaml)依赖多个镜像，未据此确认整套检测系统能从公开仓库独立构建。
- **[南墙 UUSEC WAF v7.3.0](https://github.com/Safe3/uusec-waf/tree/v7.3.0)**　可借鉴[规则 API 与动作](https://github.com/Safe3/uusec-waf/blob/v7.3.0/docs/zh-cn/api/README.md)和后台发布体验。[仓库根许可](https://github.com/Safe3/uusec-waf/blob/v7.3.0/LICENSE)标为 BSD-2-Clause，[软件许可文档](https://github.com/Safe3/uusec-waf/blob/v7.3.0/docs/zh-cn/LICENSE.md)另列个人非商业使用限制。采购或集成前应向发布方确认具体制品的许可范围，不按免费商用整套软件估算成本。

## 2. 最接近的 SamWaf 与轻盾逐项比较

| 用户要做什么 | SamWaf 的公开能力 | 轻盾当前状态与取舍 |
| --- | --- | --- |
| 接入多个网站 | [站点配置](https://doc.samwaf.com/guide/Host.html)可管理域名、证书、回源、路径、协议和防护模块 | [双平台交付设计](03-delivery.md)支持直连和前置代理，目标为安装后 10 分钟内验证首条请求，尚未实机计时 |
| 各站点选不同规则 | [自定义规则](https://doc.samwaf.com/guide/Rule.html)支持站点、全局和优先级。[CRS 管理](https://doc.samwaf.com/guide/Owasp.html)可以逐条开关、改写和还原。[引擎入口](https://github.com/samwafgo/SamWaf/blob/v1.3.25/wafenginecore/checkowasp.go)读取共享实例，未确认是否提供同样的逐站点、逐 CRS 编号矩阵 | [分配表原型](../prototype/index.html#builtin-assignments)可逐站点选组和单条规则，定义只读。保留共享策略入口，发布前展示受影响站点，避免误改其他站点 |
| 自己写规则 | [界面和脚本](https://doc.samwaf.com/guide/Rule.html)可编排条件、优先级和动作，支持记录、拦截、放行或临时封禁 | [可视化原型](../prototype/index.html#match-rule)支持正则、关键字、单层且或组合。默认只记录，不开放原始脚本。需补齐保存时和运行时的语法一致性 |
| 测试规则 | [规则编辑器](https://doc.samwaf.com/guide/Rule.html)提供模拟请求，[CRS 沙盒](https://doc.samwaf.com/guide/Owasp.html)可由当前 Coraza 实例计算分数并显示命中原因 | [测试页](../prototype/index.html#rule-test)真实计算浏览器端字段匹配，引用内置规则时靠人工模拟。[整站规则测试](../prototype/index.html#sandbox)已在浏览器接入 Coraza 3.8.1，可用同一样本比较已发布与待发布的内置规则选择，也可以比较新旧 CRS。暂不执行字段例外和限流 |
| 减少误报 | [调参和统计](https://doc.samwaf.com/guide/Owasp.html)区分检测和拦截等级，可查逐条命中数。[字段放行](https://doc.samwaf.com/guide/Rule.html)按指定模块和字段名处理，文档列出四个适用模块 | [误报设计](02-business.md#exceptions)要求绑定站点、精确路由、方法、内容类型、字段来源和单条规则，另有复核、验证、到期和撤销。现阶段只有原型和部分离线样本 |
| 给可信 IP 设例外 | [IP 白名单](https://doc.samwaf.com/guide/IPWhite.html)支持地址、网段和 IP 组，命中后会跳过后续 WAF 检测 | [白名单原型](../prototype/index.html#ip-allow)只豁免 IP 封禁，保留内容检测和限流。建议将入口文案改为「免 IP 封禁」，表明实际效果 |
| 限制高频访问 | [CC 规则](https://doc.samwaf.com/guide/CC.html)可区分路径和来源维度，支持验证、观察、封禁等动作。[IP 封禁](https://doc.samwaf.com/guide/IPBan.html)可查看不同来源的记录 | [自动封禁原型](../prototype/index.html#ip-auto)按站点和来源统计规则实际拦截的请求。普通限流、拟拦截与源站拒绝不计数。新增[CC 防护](../prototype/index.html#cc)，可按路径、统计维度、时间窗口试算。尚未接入真实流量计数 |
| 更新、恢复 | [升级实现](https://github.com/samwafgo/SamWaf/blob/v1.3.25/wafowasp/upgrader.go#L103-L113)支持在线更新规则、保留改动及失败恢复。[重载实现](https://github.com/samwafgo/SamWaf/blob/v1.3.25/wafowasp/manager.go#L16-L19)保留旧实例直到新实例准备好 | [离线导入原型](../prototype/index.html#updates)区分网关和规则包，校验演示签名与文件摘要。尚无生产签名分发、服务替换和在线流量切换。现可选用[新旧规则对比](../prototype/hub-compare.png)做本地样本复验。真实发布仍需接入业务样本并强制校验 |
| 值守和排查 | [通知渠道](https://doc.samwaf.com/guide/NotifyChannel.html)包括邮件、钉钉和飞书。[攻击日志](https://doc.samwaf.com/guide/AttackLog.html)可对指定来源限时留存完整报文 | 轻盾[只留脱敏摘要](02-business.md)，有利于减少敏感数据留存，但不能直接用历史正文回放。已增加[规则统计](../prototype/index.html#rule-stats)和[告警试发](../prototype/index.html#notice)演示，真实渠道送达与业务样本库待接入 |

## 3. 三个能看出差别的场景

**文章正文被误拦。** 仅允许 `POST /articles` 的 JSON 正文字段 `body` 对已复核的单条规则临时例外。同名查询参数、其他字段和其他站点仍须接受检查。同一个字段触发另一条规则时仍要处理。SamWaf 文档已经有[模块与字段级放行](https://doc.samwaf.com/guide/Rule.html)，open-appsec 也有[多条件例外](https://docs.openappsec.io/getting-started/start-with-linux/local-policy-file-v1beta2-beta)。轻盾应在确认前直接列出「放过什么、还检查什么、何时自动恢复」，并演示撤销后回滚不会恢复旧授权。

**同一出口下很多人收到 403。** [BunkerWeb 的 Bad Behavior 功能](https://docs.bunkerweb.io/1.6.20/features/#bad-behavior)可按所选响应状态和时间窗口封禁，可选当前站点或全局。轻盾应在封禁记录里显示计数来源，明确区分内容规则拦截、限流与业务系统拒绝。这样运营人员能判断办公出口的正常权限错误是否参与计数。

**更新规则包导致正常接口被拦。** [轻盾的离线复验](03-delivery.md#updates)遇到过真实差异。使用旧配置切换至 CRS 4.31.0 时，原本允许的 POST、PATCH 均返回 403，调整方法和协议清单格式后才通过。[上游版本说明](https://github.com/coreruleset/coreruleset/releases/tag/v4.31.0)记录了这次变化。更新页应展示旧版结果、新版结果、受影响站点和失败样本，未解决前不切换。

## 4. 建议的开发顺序

| 顺序 | 优先交付 | 如何验收 |
| --- | --- | --- |
| 首批试用前 | Linux 和 Windows 可安装网关，真实代理、可信来源、HTTPS 和观察模式 | 两种接入方式各走一遍，从请求编号追到判定和源站结果。接入前列出不支持的上传、长连接和超大正文路径 |
| 首批试用前 | 统一规则执行与测试，加入单站点分配、更新前后样本对比、误报例外到期与撤销 | 同一份脱敏样本能在运行版和候选版分别得到规则、字段、评分和最终动作。修改 A 站点后 B 站点结果不变 |
| 首批试用前 | 封禁与配置真实落库、回退、故障通知 | 重启后封禁按原截止时间失效，已解封记录不恢复。证书到期、引擎失效、升级失败能通知管理员 |
| 第一批使用反馈后 | ACME 自动续证、按路径限流、登录页人机验证、规则命中和误报排行 | 普通网页可选择验证，JSON API 保持机器可读的响应。按站点查看命中、实际拦截、已确认误报和未复核数量 |
| 有明确业务需求后 | 文件上传检查、WebSocket 转发、多源站健康检查、多账号分权 | 按实际流量决定顺序。若首批网站依赖上传或长连接，接入前先实现相应能力，或明确保留原入口分流 |

**工程上有三处需要先对齐。** [策略基线](01-architecture.md#policy)尚限制整组停用，[原型](../prototype/index.html#builtin-assignments)已能按站点勾选，需要明确哪些基础检查不可关闭。[事件库](05-database.md)保留来源摘要，无法据此还原地址执行一键封禁，需要单独设计限时、受权的地址关联。[管理接口](07-api.md)也需补齐站点规则分配、封禁、依赖导入和真实试算接口。

**取舍建议。** 若只需要给已有网站尽快增加防护，先让 SamWaf 试跑上述三项场景，记录接入时间、需要人工调参的地方和恢复步骤。若在离线更新、按站点授权或误报追溯上有明确缺口，再优先将这些需求做成轻盾的交付标准。首版暂缓自研机器学习引擎、集群控制面和统一登录。
