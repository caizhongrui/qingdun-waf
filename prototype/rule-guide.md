# 内置防护规则中文速查

在浏览器中按 Ctrl+F 或 ⌘F 查找名称、业务关键词或编号。点击规则名称可在[离线原型](index.html#maintenance)中逐步查看检测字段、处理顺序和复核建议。编号链接可联网查阅对应版本的原文。

本表收录 [OWASP CRS 4.25.2](https://github.com/coreruleset/coreruleset/tree/v4.25.2/rules) 中 12 个入站防护组的 152 条 PL1 规则。中文名称和说明是为原型编写的摘要，业务场景仅供复核参考。下表给出单条规则在默认权重下的入站加分。多条规则可同时命中，入站总分与最终处置要结合事件判断。参阅[评分说明](https://coreruleset.org/docs/2-how-crs-works/2-1-anomaly_scoring/)和[Java 搜索示例](index.html#rule-944100)。

## SQL 注入（20 条）

[打开本组规则](index.html#rules-942) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [SQL 语句结构识别](index.html#rule-942100) | [942100](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L46-L66) | **SQL 指纹识别**　将文本交给 libinjection 分词，按词的类型和顺序生成 SQL 指纹。识别为注入结构时命中，单个数据库关键词不足以说明结果。 | +5 | 用户在搜索框里粘贴数据库报错，或在文章中引用 SQL 代码。 |
| [常见 SQL 注入片段](index.html#rule-942270) | [942270](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L334-L353) | **正则匹配**　按顺序查找合并查询、选取列和指定数据来源的三个关键字，中间允许存在其他文本，匹配时忽略大小写。 | +5 | 技术论坛的帖子、工单描述或数据库培训资料中可能包含类似片段。 |
| [拼接查询与文件访问](index.html#rule-942360) | [942360](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L480-L499) | **正则匹配**　查找数据库操作与查询片段、文件读写或数据库对象操作的组合。符合其中一种预设语句结构就命中。 | +5 | 迁移日志和排错工单可能同时包含查询片段与文件路径。 |
| [数据库名称异常](index.html#rule-942140) | [942140](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L77-L96) | **正则匹配**　按单词边界查找指定数据库产品、系统库与数据库名称相关的标识。 | +5 | 数据源选择器、数据库产品检索或资产登记页面会出现库名。 |
| [数据库函数名称](index.html#rule-942151) | [942151](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L110-L129) | **正则匹配**　先匹配数据库函数名，再检查后面是否出现函数调用的左括号。 | +5 | 函数文档、报表公式或技术搜索词可能含有数据库函数名。 |
| [SQL Server 系统操作](index.html#rule-942190) | [942190](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L206-L225) | **正则匹配**　识别 SQL Server 的系统对象、扩展过程和系统函数引用，检查周围的引用符号或调用结构。 | +5 | 数据库诊断报告和运维记录可能带有系统操作描述。 |
| [延时型盲注特征](index.html#rule-942160) | [942160](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L154-L173) | **正则匹配**　查找数据库等待或基准计算函数的调用结构，同时检查括号内的参数形式。 | +5 | 性能测试报告或技术问答可能提及数据库等待操作。 |
| [条件延时与重复计算](index.html#rule-942170) | [942170](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L180-L199) | **正则匹配**　检查查询或条件判断与延时、重复计算等函数标识的组合和相对位置。 | +5 | 性能评测平台可能接收测试语句与计算示例。 |
| [查询条件被改写](index.html#rule-942230) | [942230](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L261-L280) | **正则匹配**　查找条件分支、模式比较或嵌套查询中的比较结构，检查关键词、括号与运算符的先后关系。 | +5 | 高级搜索和自定义报表可能提交复杂的逻辑条件。 |
| [数据库等待与停机指令](index.html#rule-942280) | [942280](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L360-L379) | **正则匹配**　匹配查询中的等待、停止服务等语句形式，结合后面的分隔符判断。 | +5 | 运维手册、故障演练报告可能引用这些指令。 |
| [数值超出整数范围](index.html#rule-942220) | [942220](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L235-L254) | **正则匹配**　将整个值与一组预定义的极端数值写法比较。此处按文本匹配，不对所有数字做范围运算。 | +5 | 长订单号、设备序列号或边界测试数据可能包含很长的数字。 |
| [数据库字符集与资源异常](index.html#rule-942240) | [942240](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L287-L306) | **正则匹配**　查找数据库设置变更、字符集切换或控制流程相关的特定语句组合。 | +5 | 跨语言迁移记录、数据库配置说明中可能有字符集设置。 |
| [科学计数法中的可疑片段](index.html#rule-942560) | [942560](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L588-L607) | **正则匹配**　匹配特定的指数形式数字开头，以及跟随它的分隔符或标识符。规则不对数值做计算。 | +5 | 测量数据和财务报表可能使用科学计数法表示数值。 |
| [全文检索与动态语句](index.html#rule-942250) | [942250](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L313-L332) | **正则匹配**　按顺序匹配合并数据、全文检索或动态执行的关键词和紧随其后的语法标记。 | +5 | 检索工具的帮助文档、数据库合并任务说明可能含有这类内容。 |
| [创建存储过程与函数](index.html#rule-942320) | [942320](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L415-L434) | **正则匹配**　检查创建函数或存储过程的声明结构，识别对象名、括号、参数类型等组合。 | +5 | 数据库开发文档或存储过程登记表会记录函数和过程名称。 |
| [自定义函数与数据修改](index.html#rule-942350) | [942350](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L441-L460) | **正则匹配**　检测声明自定义函数并指定返回类型的格式，或符合特定结构的数据及表操作语句。 | +5 | 数据库变更单和表结构迁移文档可能包含相关描述。 |
| [MongoDB 查询条件异常](index.html#rule-942290) | [942290](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L386-L405) | **正则匹配**　在文本中查找带特定前缀的 MongoDB 操作符名称。直接匹配字符串，无需实际执行查询。 | +5 | 数据筛选工具或文档编辑器可能提交嵌套的查询条件。 |
| [MySQL 行内注释](index.html#rule-942500) | [942500](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L521-L541) | **正则匹配**　识别块注释的起止符和其中的特殊标记，判断是否符合 MySQL 内联注释的指定写法。 | +5 | 带注释的数据库导出说明、代码评审内容可能包含这些文字。 |
| [登录校验条件异常](index.html#rule-942540) | [942540](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L558-L577) | **正则匹配**　从字段开头检查引号和紧随其后的语句分隔符。规则不读取登录结果，也不验证账号密码。 | +5 | 认证问题工单可能引用带特殊符号的登录日志。 |
| [借助 JSON 构造的 SQL 注入](index.html#rule-942550) | [942550](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-942-APPLICATION-ATTACK-SQLI.conf#L618-L637) | **正则匹配**　检查带引号的 JSON 结构、数据库 JSON 运算符或相关的函数调用。匹配其中一类形式即可。 | +5 | 数据分析工具的字段映射说明可能提及 JSON 查询功能。 |

## 跨站脚本（26 条）

[打开本组规则](index.html#rules-941) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [脚本语法识别](index.html#rule-941100) | [941100](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L83-L102) | **脚本语法识别**　libinjection 解析 HTML 标记、属性和链接等上下文，识别可执行脚本的语法结构。检测过程不会运行输入里的脚本。 | +5 | 富文本文章、开发教程或报错信息中可能包含网页代码。 |
| [网页脚本标签](index.html#rule-941110) | [941110](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L110-L130) | **正则匹配**　查找脚本元素的起始标记及其结束尖括号，元素中间可以带属性。 | +5 | 网页教程会展示脚本标签的写法。 |
| [可疑 HTML 片段](index.html#rule-941160) | [941160](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L253-L273) | **正则匹配**　按 HTML 标记、可执行属性和赋值结构的多组预设格式匹配，符合任意一种即可。 | +5 | 图文混排和邮件模板中可能包含复杂的页面标记。 |
| [浏览器事件触发脚本](index.html#rule-941120) | [941120](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L153-L173) | **正则匹配**　匹配浏览器事件处理属性的命名形式，并检查它与赋值符号的组合。 | +5 | 可视化编辑器、组件示例和旧版网页模板可能保留事件属性。 |
| [网页属性中的脚本](index.html#rule-941130) | [941130](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L184-L204) | **正则匹配**　识别网页属性与脚本协议、可执行内容类型等标识的组合。 | +5 | 复制整段网页或富文本时可能一并带入复杂属性。 |
| [HTML 属性结构异常](index.html#rule-941170) | [941170](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L279-L299) | **正则匹配**　核对 HTML 属性边界、属性名、特殊协议或函数调用的组合。 | +5 | 富文本编辑器和样式模板可能产生多层属性引用。 |
| [链接中的脚本](index.html#rule-941140) | [941140](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L219-L239) | **正则匹配**　查找属性赋值后出现的脚本地址标识，或链接里指向脚本内容的结构。 | +5 | 旧网页迁移时，导航菜单和按钮可能带有脚本式链接。 |
| [网页校验器标记的危险词](index.html#rule-941180) | [941180](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L307-L327) | **短语匹配**　把处理后的文本与规则内置的多个危险短语比对，包含任一短语即可命中。 | +5 | 前端文档、组件名称和代码片段也可能使用这些词。 |
| [经过编码的脚本标识](index.html#rule-941210) | [941210](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L393-L413) | **正则匹配**　依次识别 JavaScript 协议名的字符与分隔符，允许规则列出的字符实体表示。 | +5 | 富文本编辑器保存代码示例时可能对字符进行转换。 |
| [样式表中的脚本风险](index.html#rule-941190) | [941190](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L340-L360) | **正则匹配**　先定位样式元素，再查找样式内容中的脚本调用或特殊字符引用。 | +5 | 在线排版、邮件模板和旧网页可能携带自定义样式。 |
| [VML 框架来源设置](index.html#rule-941200) | [941200](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L363-L383) | **正则匹配**　检查 VML 框架元素是否带有设置资源来源的 src 属性。 | +5 | 视频、地图或报表的嵌入代码会声明页面来源。 |
| [旧版浏览器的脚本标记](index.html#rule-941220) | [941220](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L421-L441) | **正则匹配**　依次识别 VBScript 协议名及分隔符，也检查字符实体形式。 | +5 | 整理旧网页、邮件归档或历史组件示例时可能保留旧式标记。 |
| [嵌入资源地址异常](index.html#rule-941230) | [941230](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L444-L464) | **正则匹配**　查找嵌入资源的元素，检查其资源地址或资源类型属性是否有赋值。 | +5 | 历史多媒体页面可能保留早期插件的嵌入信息。 |
| [外部内容导入异常](index.html#rule-941240) | [941240](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L467-L487) | **正则匹配**　查找导入标记和用于指明外部实现的属性赋值。 | +5 | 网页主题、样式文件和设计稿导出内容可能包含外部引用。 |
| [页面元信息指令](index.html#rule-941250) | [941250](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L495-L515) | **正则匹配**　查找网页元信息元素，核对 http-equiv 属性的取值开头是否属于规则列出的类型。 | +5 | 站点迁移公告和旧页面模板可能包含自动跳转声明。 |
| [页面字符集声明异常](index.html#rule-941260) | [941260](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L518-L538) | **正则匹配**　在网页元信息元素中查找 charset 属性赋值，识别页面编码声明。 | +5 | 整页 HTML 文档通常会携带原始编码声明。 |
| [外部链接资源引用](index.html#rule-941270) | [941270](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L541-L561) | **正则匹配**　匹配资源链接元素与 href 赋值同时出现的结构。 | +5 | 网页模板可能包含样式文件或其他外部资源的链接。 |
| [页面基础地址被改写](index.html#rule-941280) | [941280](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L564-L584) | **正则匹配**　匹配指定页面基础地址的元素及其 href 属性赋值。 | +5 | 整站迁移或页面存档中可能保留原网站的基础地址。 |
| [旧式网页小程序](index.html#rule-941290) | [941290](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L587-L607) | **正则匹配**　检查文本中是否出现旧式 Applet 元素的开始标记和分隔符。 | +5 | 历史教学页面或归档资料可能保留旧式小程序标签。 |
| [网页对象加载外部数据](index.html#rule-941300) | [941300](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L615-L635) | **正则匹配**　查找对象嵌入元素及类型、代码、类标识或数据来源等属性的赋值。 | +5 | 文档预览或多媒体模板可能使用嵌入对象显示内容。 |
| [异常 ASCII 编码脚本](index.html#rule-941310) | [941310](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L682-L704) | **2 项均满足**　先识别替代尖括号的特殊字符组合，再对已命中的内容检查标签边界和闭合形式。 | +5 | 旧系统迁移或错误转码可能损坏网页字符。 |
| [旧式 UTF-7 编码脚本](index.html#rule-941350) | [941350](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L712-L732) | **正则匹配**　查找 UTF-7 形式的标签边界，并检查它与另一端标签分隔符的组合。 | +5 | 旧邮件和早期网页存档可能使用这种字符编码。 |
| [难以辨认的脚本表达式](index.html#rule-941360) | [941360](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L756-L774) | **正则匹配**　检测由特定逻辑或算术符号与空数组组成的短表达式。 | +5 | 代码示例、格式转换结果和压缩脚本可能出现密集符号。 |
| [浏览器全局对象引用](index.html#rule-941370) | [941370](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L789-L807) | **正则匹配**　查找浏览器全局对象名和后续属性访问或注释边界的组合。 | +5 | 前端排错工单或浏览器调试记录可能含有相关对象名。 |
| [脚本方法调用](index.html#rule-941390) | [941390](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L821-L841) | **正则匹配**　匹配脚本方法名和紧随的调用符号，忽略大小写。 | +5 | 文档搜索和前端代码示例可能含有方法调用片段。 |
| [特殊形式的函数调用](index.html#rule-941400) | [941400](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-941-APPLICATION-ATTACK-XSS.conf#L858-L877) | **正则匹配**　查找通过表达式取出方法再调用、或以模板字符串调用函数的结构。 | +5 | 现代前端模板或编程教程可能展示不同的调用语法。 |

## 命令注入（19 条）

[打开本组规则](index.html#rules-932) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [短名称的系统命令](index.html#rule-932230) | [932230](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L124-L143) | **正则匹配**　检查短命令名及其前后的边界、引号和控制符是否符合预设的命令行结构。 | +5 | 命令行教学内容和系统管理记录中可能包含简短命令名。 |
| [常见 Unix 命令](index.html#rule-932235) | [932235](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L186-L205) | **正则匹配**　查找一组常用 Unix 程序名称，连同名称周围的引号、空白与命令分隔结构一起判断。 | +5 | 运维记录、使用手册或代码评论可能引用这些指令。 |
| [Unix 命令直接调用](index.html#rule-932250) | [932250](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L506-L525) | **正则匹配**　检查字段开头是否出现符合调用形式的 Unix 命令名称及后续参数边界。 | +5 | 故障工单可能粘贴运维人员执行过的操作。 |
| [Unix 工具调用组合](index.html#rule-932260) | [932260](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L567-L586) | **正则匹配**　在文本起始位置匹配另一组 Unix 工具名，并核对它们在调用语句中的边界。 | +5 | 软件文档、构建日志或终端截图转录可能包含工具名称。 |
| [无参数系统命令](index.html#rule-932340) | [932340](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L629-L648) | **正则匹配**　查找列出的系统命令名称，要求命令名在输入末尾结束。 | +5 | 命令名称检索和技术词条标题有时只包含一个工具名。 |
| [PowerShell 脚本指令](index.html#rule-932120) | [932120](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L218-L238) | **词表匹配**　将规范化的文本与 PowerShell 命令词表比对，包含其中任一短语即可命中。 | +5 | Windows 管理工单、部署记录可能引用 PowerShell 内容。 |
| [PowerShell 命令别名](index.html#rule-932125) | [932125](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L253-L272) | **正则匹配**　在语句边界处查找 PowerShell 的短命令或别名，并核对名称后的边界。 | +5 | 自动化任务说明、命令行笔记里可能使用缩写。 |
| [Windows 批处理控制语句](index.html#rule-932140) | [932140](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L344-L363) | **正则匹配**　查找批处理循环、条件判断等控制词与相应参数或比较符的组合。 | +5 | 批处理文件说明与自动化部署工单可能引用控制语句。 |
| [Windows 系统命令](index.html#rule-932370) | [932370](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L935-L954) | **正则匹配**　在语句边界后查找 Windows 命令名，核对其路径、引号或后缀边界。 | +5 | Windows 部署记录和应用故障日志可能带有系统程序名。 |
| [Windows 工具调用](index.html#rule-932380) | [932380](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L972-L991) | **正则匹配**　使用补充的 Windows 工具名集合识别调用结构，检查前导分隔符和名称边界。 | +5 | 桌面软件安装说明、技术支持工单可能记录这些工具。 |
| [命令行表达式](index.html#rule-932130) | [932130](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L297-L316) | **正则匹配**　匹配命令替换、变量展开等表达式的起始标记、括号和内部文本。 | +5 | 软件安装手册或开发环境说明会提到这些表达式。 |
| [命令行目录表达式](index.html#rule-932270) | [932270](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L384-L403) | **正则匹配**　检查 Shell 的目录简写符后是否紧随方向标记及可选数字。 | +5 | 开发者文档和工作目录记录可能含有简写路径。 |
| [大括号展开表达式](index.html#rule-932280) | [932280](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L423-L442) | **正则匹配**　查找成对花括号中的多个选项，检查选项内容和分隔符是否符合展开格式。 | +5 | 批量命名模板或教学材料可能出现类似符号组合。 |
| [命令行历史引用](index.html#rule-932330) | [932330](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L665-L684) | **正则匹配**　检查是否出现引用历史命令的相对序号形式。 | +5 | 终端操作记录、技术文章可能出现这类历史引用。 |
| [Shell 脚本片段](index.html#rule-932160) | [932160](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L706-L725) | **词表匹配**　将规范化后的文本与 Unix Shell 词表比对，检查是否含有任一脚本标识。 | +5 | 开发者论坛、构建配置或部署手册中可能出现脚本片段。 |
| [Shell 命令别名](index.html#rule-932175) | [932175](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L800-L819) | **正则匹配**　检查别名定义的关键字、别名和赋值部分是否按指定顺序出现。 | +5 | 终端配置说明可能包含用户自定义的操作别名。 |
| [请求头中的 Shellshock 特征](index.html#rule-932170) | [932170](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L737-L756) | **正则匹配**　从字段开头识别 Shell 函数定义的参数括号和函数体开头。 | +5 | 问题报告或获授权的兼容性检查可能产生相关测试记录。 |
| [参数中的 Shellshock 特征](index.html#rule-932171) | [932171](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L758-L777) | **正则匹配**　检查参数或字段开头是否出现函数声明结构，同时考虑 JSON 字段的名称前缀。 | +5 | 安全课程、历史事件复盘可能在正文中引用技术资料。 |
| [受限类型的上传文件](index.html#rule-932180) | [932180](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-932-APPLICATION-ATTACK-RCE.conf#L838-L860) | **2 项均满足**　先查受限文件名词表，再对已匹配的内容核对例外名称。只有未匹配例外格式的候选项才计分。 | +5 | 软件分发和构建产物归档可能携带这类文件名。 |

## 路径遍历与文件访问（5 条）

[打开本组规则](index.html#rules-930) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-930-APPLICATION-ATTACK-LFI.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [编码路径中的目录穿越](index.html#rule-930100) | [930100](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-930-APPLICATION-ATTACK-LFI.conf#L35-L54) | **正则匹配**　查找经过编码的路径分隔符和上级目录标记组合，识别不同表示下的目录边界。 | +5 | 旧链接或文件同步工具可能提交经过编码的相对路径。 |
| [相对路径越界](index.html#rule-930110) | [930110](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-930-APPLICATION-ATTACK-LFI.conf#L73-L93) | **正则匹配**　在开头或路径分隔处检查连续的点及其后的分隔符，识别向上跳转的相对路径片段。 | +5 | 静态资源引用、工程文件或目录迁移可能包含相对路径。 |
| [操作系统文件访问](index.html#rule-930120) | [930120](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-930-APPLICATION-ATTACK-LFI.conf#L104-L123) | **词表匹配**　将规范化后的路径片段与系统文件词表比对，包含任一条目就命中。 | +5 | 排错工单中可能记录服务器文件位置。 |
| [访问受限文件](index.html#rule-930130) | [930130](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-930-APPLICATION-ATTACK-LFI.conf#L131-L150) | **词表匹配**　将处理后的请求路径与受限文件词表比对，包含任一条目就命中。 | +5 | 网站文档下载目录中可能存在名称相似的样例文件。 |
| [开发助手配置文件访问](index.html#rule-930140) | [930140](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-930-APPLICATION-ATTACK-LFI.conf#L161-L180) | **词表匹配**　将处理后的请求路径与 AI 开发工具的敏感文件词表比对，检查是否含有列出的文件名或路径。 | +5 | 开发资料站点或代码镜像可能包含相关文件名。 |

## 远程文件包含（3 条）

[打开本组规则](index.html#rules-931) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-931-APPLICATION-ATTACK-RFI.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [指向数字地址的远程文件](index.html#rule-931100) | [931100](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-931-APPLICATION-ATTACK-RFI.conf#L47-L66) | **正则匹配**　核对文本开头是否为受检查的资源协议，随后是否出现数字形式的主机地址。 | +5 | 图片导入、内网文档引用可能使用数字地址。 |
| [文件参数引用远程地址](index.html#rule-931110) | [931110](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-931-APPLICATION-ATTACK-RFI.conf#L73-L92) | **正则匹配**　识别文件引用类的参数名与后续远程资源协议标记组合。 | +5 | 文档预览、远程图片导入和资源管理工具可能接收网址。 |
| [远程文件地址尾部异常](index.html#rule-931120) | [931120](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-931-APPLICATION-ATTACK-RFI.conf#L94-L113) | **正则匹配**　检查以指定资源协议开头的地址，末尾含一个或多个问号时命中。 | +5 | 链接生成器可能保留没有内容的查询部分。 |

## PHP 注入（13 条）

[打开本组规则](index.html#rules-933) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [PHP 脚本起始标记](index.html#rule-933100) | [933100](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L53-L72) | **正则匹配**　匹配 PHP 代码区起始标记或模板中的 PHP 标记，并检查相邻字符。 | +5 | PHP 入门教程、模板样例或编辑器内容可能出现这种标记。 |
| [PHP 配置指令](index.html#rule-933120) | [933120](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L126-L145) | **正则匹配**　查找 PHP 配置项名称，检查后面是否出现配置赋值结构。 | +5 | 技术支持记录可能包含服务器配置说明。 |
| [PHP 变量引用](index.html#rule-933130) | [933130](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L151-L170) | **词表匹配**　将输入与 PHP 变量词表比对，文本包含其中一个标识时命中。 | +5 | 开发文档和调试记录可能展示变量名。 |
| [PHP 变量访问方式](index.html#rule-933135) | [933135](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L183-L202) | **正则匹配**　检查变量标记后是否出现用花括号包围的变量名或表达式。 | +5 | 网站模板示例和代码注释中可能有相似的访问语法。 |
| [高风险 PHP 函数名称](index.html#rule-933150) | [933150](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L332-L354) | **2 项均满足**　先比对高风险函数名词表，再检查命中字段中是否还包含左括号或右括号。 | +5 | 函数文档站点和源代码检索工具可能直接接收函数名。 |
| [高风险 PHP 函数调用](index.html#rule-933160) | [933160](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L388-L407) | **正则匹配**　匹配指定函数名称、可选的引号及其后带括号的参数结构。 | +5 | 程序调试信息和教学片段可能包含完整的函数调用。 |
| [PHP 动态函数调用](index.html#rule-933180) | [933180](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L505-L524) | **正则匹配**　检查变量引用、动态名称和后面的调用括号能否组成动态函数调用。 | +5 | 编程教程、回调函数配置样例可能出现这种写法。 |
| [PHP 间接函数调用](index.html#rule-933210) | [933210](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L553-L572) | **正则匹配**　识别求值结果或字符串被当作函数名，后面继续跟随参数列表的结构。 | +5 | 调试记录或框架源码节选可能含有间接调用。 |
| [PHP 输入输出流](index.html#rule-933140) | [933140](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L225-L244) | **正则匹配**　匹配 PHP 流协议前缀和预设的输入、输出或内存流名称。 | +5 | 开发者文档、文件处理错误日志可能含有数据流名称。 |
| [PHP 资源访问协议](index.html#rule-933200) | [933200](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L263-L281) | **正则匹配**　将资源包装器名称和协议分隔符一起匹配，符合列出的包装器类型时命中。 | +5 | 软件框架的资源地址说明、示例配置可能包含这种格式。 |
| [PHP 序列化对象](index.html#rule-933170) | [933170](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L444-L463) | **正则匹配**　检查对象类型标记、长度、类名和属性块的排列是否符合序列化对象格式。 | +5 | 旧系统数据迁移、应用导出文件可能包含序列化对象。 |
| [PHP 脚本文件上传](index.html#rule-933110) | [933110](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L96-L115) | **正则匹配**　检查文件名的末尾是否符合 PHP 脚本扩展名及其变体。 | +5 | 源码托管、教学资料归档可能记录 PHP 文件名称。 |
| [PHP 会话文件上传](index.html#rule-933220) | [933220](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-933-APPLICATION-ATTACK-PHP.conf#L616-L635) | **正则匹配**　在文件名或路径结尾查找 PHP 会话文件前缀与符合指定长度的会话标识。 | +5 | 历史备份归档和排障材料可能记录会话文件名。 |

## Java 注入（6 条）

[打开本组规则](index.html#rules-944) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-944-APPLICATION-ATTACK-JAVA.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [可疑 Java 类引用](index.html#rule-944100) | [944100](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-944-APPLICATION-ATTACK-JAVA.conf#L33-L52) | **正则匹配**　字段里出现 java.lang.runtime 或 java.lang.processbuilder 任一片段就命中。即使只提到类名，没有调用方法，也会触发。 | +5 | 技术问答和报错堆栈可能包含完整的 Java 类名。 |
| [Java 进程相关标记组合](index.html#rule-944110) | [944110](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-944-APPLICATION-ATTACK-JAVA.conf#L66-L86) | **2 项均满足**　先找 Runtime 或 ProcessBuilder 名称，再核对命中字段中的 Java 包前缀或对象解析标记。两项都成立才计分。 | +5 | 任务调度说明和应用排错报告可能带有进程启动记录。 |
| [Java 类名词表匹配](index.html#rule-944130) | [944130](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-944-APPLICATION-ATTACK-JAVA.conf#L127-L146) | **词表匹配**　将每个待查值与 Java 类名词表逐项比对。只要文本包含一条词表记录就命中，例如文档里的 java.lang.String。 | +5 | 依赖清单、框架文档和异常日志可能列出相关类名。 |
| [Log4j 日志处理风险](index.html#rule-944150) | [944150](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-944-APPLICATION-ATTACK-JAVA.conf#L218-L236) | **正则匹配**　查找日志变量替换的起始符号，再检查嵌套引用、查找指令等结构。匹配的是请求里的文字，无法据此判断服务器是否使用 Log4j。 | +5 | 应急响应记录和安全事件复盘可能包含原始日志片段。 |
| [Java 反序列化风险](index.html#rule-944120) | [944120](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-944-APPLICATION-ATTACK-JAVA.conf#L95-L116) | **2 项均满足**　先匹配一组和对象还原相关的类名或组件名，再检查命中字段是否还包含 Runtime 或 ProcessBuilder 标记。 | +5 | 系统间的旧式对象交换或数据导出可能出现相似的结构。 |
| [Java 服务端脚本上传](index.html#rule-944140) | [944140](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-944-APPLICATION-ATTACK-JAVA.conf#L169-L188) | **正则匹配**　对文件名及指定的文件名请求头检查末尾的扩展名，识别 JSP 或 JSPX 文件。只检查名称，不读取文件代码。 | +5 | 源码归档或网站迁移清单可能包含服务端页面文件名。 |

## SSRF 与应用注入（7 条）

[打开本组规则](index.html#rules-934) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-934-APPLICATION-ATTACK-GENERIC.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [访问云主机元数据](index.html#rule-934110) | [934110](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-934-APPLICATION-ATTACK-GENERIC.conf#L90-L109) | **词表匹配**　在字段内容中查找云元数据等敏感资源的地址词表条目。命中后仍需核实服务器是否发起访问。 | +5 | 云平台使用手册、网络诊断报告可能提及内部服务地址。 |
| [引用本机或内部服务](index.html#rule-934190) | [934190](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-934-APPLICATION-ATTACK-GENERIC.conf#L119-L138) | **词表匹配**　将输入与不含协议前缀的目标词表比对，识别指定的本机或内部资源引用。 | +5 | 开发环境配置、服务清单和错误报告中可能有内部主机名。 |
| [Node.js 代码注入](index.html#rule-934100) | [934100](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-934-APPLICATION-ATTACK-GENERIC.conf#L52-L74) | **正则匹配**　匹配 Node.js 序列化函数标记、模块访问或相关代码调用的一组特征。 | +5 | 服务端 JavaScript 教程、程序堆栈和排障工单可能带有相似文字。 |
| [Node.js 资源耗尽风险](index.html#rule-934160) | [934160](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-934-APPLICATION-ATTACK-GENERIC.conf#L223-L244) | **正则匹配**　查找持续循环、阻塞等待等特定代码结构，检测过程不会执行代码或测量资源消耗。 | +5 | 运行时诊断信息和性能测试报告可能记录相关内容。 |
| [JavaScript 对象属性污染](index.html#rule-934130) | [934130](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-934-APPLICATION-ATTACK-GENERIC.conf#L158-L179) | **正则匹配**　查找原型属性名，或构造器与原型属性相邻访问的结构。 | +5 | 对象结构文档或应用状态导出数据可能带有特殊属性名。 |
| [Ruby 代码注入](index.html#rule-934150) | [934150](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-934-APPLICATION-ATTACK-GENERIC.conf#L191-L211) | **正则匹配**　识别 Ruby 进程管理等对象名和方法调用结构，检查名称之间的连接形式。 | +5 | Ruby 编程示例或框架错误信息可能包含这些片段。 |
| [PHP 内嵌数据引用](index.html#rule-934170) | [934170](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-934-APPLICATION-ATTACK-GENERIC.conf#L255-L274) | **正则匹配**　从字段开头检查内嵌数据的协议标记、媒体类型和可选参数结构。 | +5 | 富文本、邮件或图文导出内容可能带有内嵌资源。 |

## HTTP 协议攻击（11 条）

[打开本组规则](index.html#rules-921) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [请求边界不一致](index.html#rule-921110) | [921110](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf#L39-L58) | **正则匹配**　检查同一段内容中是否又出现请求方法、地址、协议版本等组成的请求行结构。 | +5 | 代理调试系统和技术工单可能在正文中保存报文示例。 |
| [响应头被插入](index.html#rule-921120) | [921120](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf#L77-L96) | **正则匹配**　匹配换行与特定响应头名称等标记的组合，检查是否可能形成新的头部。 | +5 | 协议说明、跳转地址示例或日志归档可能带有头部文字。 |
| [响应内容被拆分](index.html#rule-921130) | [921130](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf#L99-L118) | **正则匹配**　检查输入是否包含 HTTP 版本标记或另一段页面的起始标记等响应边界特征。 | +5 | 网页分析工具和报文样本可能同时包含头部与页面内容。 |
| [请求路径含有换行](index.html#rule-921190) | [921190](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf#L218-L237) | **正则匹配**　检查处理后的请求路径中是否存在回车符或换行符。 | +5 | 复制多行链接或自动导入文件清单可能带入换行。 |
| [请求头中的异常内容](index.html#rule-921140) | [921140](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf#L134-L153) | **正则匹配**　逐个检查头部名称和值，找到回车符或换行符就命中。 | +5 | 代理或旧客户端可能生成格式不规范的自定义请求头。 |
| [参数名含有换行](index.html#rule-921150) | [921150](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf#L163-L182) | **正则匹配**　逐个检查参数名称，名称中出现回车符或换行符时命中。 | +5 | 从表格导入的表单字段名称可能带有多余换行。 |
| [查询参数夹带头部](index.html#rule-921160) | [921160](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf#L190-L209) | **正则匹配**　查找换行后紧接指定 HTTP 头名称和冒号的组合。 | +5 | 网络诊断工具或请求回显页面可能传递结构化报文说明。 |
| [LDAP 目录查询注入](index.html#rule-921200) | [921200](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf#L258-L275) | **正则匹配**　查找目录过滤表达式中的括号、比较条件和逻辑运算符组合，识别查询边界改变。 | +5 | 企业通讯录高级筛选框可能接收较复杂的查询条件。 |
| [媒体类型声明位置异常](index.html#rule-921421) | [921421](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf#L290-L308) | **正则匹配**　检查 Content-Type 开头的类型之后，是否又出现分隔符与 JSON 或 XML 媒体类型。 | +5 | 旧客户端拼装的媒体类型参数可能不规范。 |
| [反向代理转发异常](index.html#rule-921240) | [921240](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf#L317-L335) | **正则匹配**　核对输入中代理转发专用地址前缀和目标分隔符的相对位置。 | +5 | 链接转换服务和旧系统代理可能生成特殊格式的地址。 |
| [过时的 Cookie 格式](index.html#rule-921250) | [921250](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-921-PROTOCOL-ATTACK.conf#L346-L363) | **文本相等**　定位表示版本的 Cookie 字段，检查字段值是否等于文本 1。 | +5 | 旧浏览器或历史客户端可能仍在使用早期格式。 |

## HTTP 协议规范（40 条）

[打开本组规则](index.html#rules-920) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [请求行格式错误](index.html#rule-920100) | [920100](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L52-L69) | **不符合正则格式**　把整条请求行与允许的格式比较。请求方法、目标、分隔符或协议版本不符合任一允许格式时命中。 | +3 | 旧客户端、反向代理或健康检查工具可能发出格式异常的请求。 |
| [HTTP 版本未获允许](index.html#rule-920430) | [920430](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1105-L1122) | **不在清单内**　用请求中的协议版本查找允许的版本清单，没有找到时命中。 | +5 | 前置代理与应用之间的协议版本可能不同。 |
| [地址中出现未编码的页面片段](index.html#rule-920610) | [920610](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1343-L1359) | **包含指定文本**　在原始请求地址中逐字查找页面片段分隔符 #，出现一次即可命中。 | +5 | 自行拼接链接的客户端可能把页面定位部分也发给服务器。 |
| [上传文件名或字段名异常](index.html#rule-920120) | [920120](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L108-L125) | **不符合正则格式**　对上传文件名和字段名进行解码，逐个验证字符组合。任一名称不符合允许的格式就命中。 | +5 | 旧上传组件生成的文件字段名可能不符合约定。 |
| [正文长度不是数字](index.html#rule-920160) | [920160](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L138-L155) | **不符合正则格式**　检查 Content-Length 全部内容。值为空或包含十进制数字以外的字符时命中。 | +5 | 网关或客户端拼接长度字段时可能出现格式错误。 |
| [读取请求携带正文](index.html#rule-920170) | [920170](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L173-L193) | **2 项均满足**　方法为 GET 或 HEAD，且 Content-Length 的值既非空字符串也非单个 0。 | +5 | 部分旧版查询接口会把筛选参数放在读取请求的正文里。 |
| [读取请求声明传输编码](index.html#rule-920171) | [920171](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L199-L219) | **2 项均满足**　方法为 GET 或 HEAD，且至少存在一个 Transfer-Encoding 头。 | +5 | 通用客户端或代理可能给所有方法统一添加传输编码。 |
| [提交请求缺少长度信息](index.html#rule-920180) | [920180](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L240-L263) | **4 项均满足**　排除 HTTP/2 和 HTTP/3 后，确认方法为 POST，并且 Content-Length 和 Transfer-Encoding 两个头都缺失。 | +3 | 客户端提交空表单或代理改写请求时可能遗漏相关头部。 |
| [正文长度声明冲突](index.html#rule-920181) | [920181](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L272-L291) | **2 项均满足**　分别统计 Transfer-Encoding 和 Content-Length，只要两者出现次数都大于零就命中。 | +3 | 多层代理转发过程中可能重复添加长度信息。 |
| [下载范围终点异常](index.html#rule-920190) | [920190](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L309-L329) | **2 项均满足**　从 Range 头取出范围两端的数字，将结束位置与开始位置比较。结束位置更小时命中。 | +3 | 断点续传记录过期或文件发生变化时可能出现不合理的范围。 |
| [使用旧式分段下载头](index.html#rule-920660) | [920660](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L355-L372) | **大于**　统计 Request-Range 请求头的数量，至少出现一次就命中。 | +3 | 较早的下载器或缓存代理可能保留了旧协议字段。 |
| [连接设置相互冲突](index.html#rule-920210) | [920210](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L385-L402) | **正则匹配**　在 Connection 头里查找两项相邻、以逗号分隔的连接选项，识别重复或冲突的连接状态。 | +3 | 多层代理可能分别写入连接设置。 |
| [UTF-8 编码不合法](index.html#rule-920250) | [920250](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L414-L433) | **2 项均满足**　先确认 UTF-8 校验开关已启用，再逐个验证路径和参数的字节序列。有非法编码时命中。 | +3 | 老系统可能使用与接口约定不同的字符编码。 |
| [全角与半角字符编码](index.html#rule-920260) | [920260](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L458-L476) | **正则匹配**　在请求地址或正文中查找代表 Unicode 全角与半角区段的特定百分号编码文本。 | +3 | 从中文或日文文档复制的名称、标点和编号可能混用字符宽度。 |
| [请求中含空字符](index.html#rule-920270) | [920270](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L516-L533) | **字节超出范围**　检查解码后的字节是否落在 1 到 255 的范围内。出现值为 0 的字节时命中。 | +5 | 二进制数据被误当作文本提交时，可能带入异常字符。 |
| [Unicode 字符解释异常](index.html#rule-920540) | [920540](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1318-L1336) | **正则匹配**　查找由转义标识和四位十六进制数字构成的 Unicode 字符表示。 | +5 | 多语言内容或历史字符转换可能产生不一致的文本。 |
| [缺少主机名](index.html#rule-920280) | [920280](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L549-L566) | **数值相等**　统计 Host 头的数量。数量等于零时命中，与头存在但内容为空的情况分开处理。 | +5 | 旧健康检查程序可能只向端口发请求，未声明域名。 |
| [主机名为空](index.html#rule-920290) | [920290](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L569-L585) | **正则匹配**　在已提交的 Host 值上匹配空字符串，值的长度为零时命中。 | +5 | 代理配置中的域名变量未赋值时，转发请求可能出现空主机名。 |
| [使用 IP 作为主机名](index.html#rule-920350) | [920350](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L756-L773) | **正则匹配**　将整个 Host 值与数字地址的文本格式比较，允许其中带端口。规则不执行地址解析。 | +3 | 内网联调、健康检查或运维巡检可能使用 IP 地址直连。 |
| [客户端可接受类型为空](index.html#rule-920310) | [920310](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L610-L631) | **3 项均满足**　Accept 头存在且值为空，请求方法不是 OPTIONS，同时 User-Agent 值不包含清单中的兼容标识。 | +2 | 移动端网络组件可能生成一个空的媒体类型清单。 |
| [空 Accept 请求头补充检查](index.html#rule-920311) | [920311](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L636-L657) | **3 项均满足**　Accept 头存在且值为空，请求方法不是 OPTIONS，同时没有 User-Agent 头。 | +2 | 旧客户端和网关可能保留空头部而没有移除它。 |
| [客户端标识为空](index.html#rule-920330) | [920330](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L670-L686) | **正则匹配**　检查已提交的 User-Agent 头，整个值为空字符串时命中。 | +2 | 自研客户端或隐私代理可能不填写客户端标识。 |
| [请求头未获允许](index.html#rule-920450) | [920450](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1209-L1230) | **2 项均满足**　取得每个请求头名称并转为小写，再逐一查找基础受限头清单。名称被列入时命中。 | +5 | 代理、身份服务或开发工具可能自动添加自定义头部。 |
| [压缩格式声明过长](index.html#rule-920520) | [920520](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1244-L1261) | **大于**　计算 Accept-Encoding 值的长度，超过 100 时命中。等于 100 不命中。 | +5 | 多个代理重复合并压缩声明时，清单可能被拉长。 |
| [Accept 请求头格式异常](index.html#rule-920600) | [920600](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1278-L1294) | **不符合正则格式**　针对完整的 Accept 值校验媒体范围、分隔符和参数格式。整串不符合允许的写法时命中。 | +5 | 旧 SDK 可能将字符集参数附加到错误的头部。 |
| [请求参数过多](index.html#rule-920380) | [920380](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L789-L809) | **2 项均满足**　先确认设置了参数数量上限，再比较实际参数个数。严格大于上限时命中。 | +5 | 批量筛选、动态表单或列表操作可能一次提交大量参数。 |
| [参数名称过长](index.html#rule-920360) | [920360](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L815-L835) | **2 项均满足**　先确认设置了名称长度上限，再逐个计算参数名长度。任一个超过上限就命中。 | +5 | 层级很深的表单或自动生成的字段路径可能很长。 |
| [参数内容过长](index.html#rule-920370) | [920370](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L843-L863) | **2 项均满足**　先确认设置了参数值长度上限，再逐个计算值的长度。任一个超过上限就命中。 | +5 | 富文本、文档摘要或批量编码信息可能超过预期长度。 |
| [参数总量超限](index.html#rule-920390) | [920390](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L868-L888) | **2 项均满足**　确认已设置总量上限，再比较所有已解析参数的合计大小。超过上限时命中。 | +5 | 批量导入、长表单或大段结构化内容会增加总长度。 |
| [上传请求声明的长度超限](index.html#rule-920400) | [920400](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L895-L916) | **3 项均满足**　确认设置了上传大小限制，并且正文按多部分表单解析。比较请求头声明的正文长度与限制值，超过时命中。 | +5 | 原始照片、视频或大型附件可能超过文件上限。 |
| [上传文件合计过大](index.html#rule-920410) | [920410](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L921-L941) | **2 项均满足**　确认已设置文件合计上限，比较解析到的文件总大小与该上限。超过时命中。 | +5 | 单个附件符合要求时，多附件提交仍可能超过总量限制。 |
| [已声明正文但缺少类型](index.html#rule-920340) | [920340](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L712-L731) | **2 项均满足**　Content-Length 的值不等于单个 0，并且 Content-Type 头的数量为零。 | +5 | 手工编写的接口调用或旧表单组件可能漏填内容类型。 |
| [正文类型格式不合法](index.html#rule-920470) | [920470](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L961-L978) | **不符合正则格式**　对整个 Content-Type 值校验媒体类型与可选参数的格式，无法匹配允许的写法时命中。 | +5 | 第三方客户端可能把格式或编码参数拼写错误。 |
| [正文类型未获允许](index.html#rule-920420) | [920420](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L983-L1005) | **2 项均满足**　提取 Content-Type 中的媒体类型，转为小写后在允许清单中查找。没有找到时命中。 | +5 | 新接口使用了尚未登记的数据格式。 |
| [字符集未获允许](index.html#rule-920480) | [920480](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1011-L1034) | **2 项均满足**　从 Content-Type 提取 charset 的值，转成小写再核对允许的字符集清单。未列入时命中。 | +5 | 旧系统可能仍使用历史字符集。 |
| [正文声明多个字符集](index.html#rule-920530) | [920530](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1039-L1056) | **正则匹配**　在同一个 Content-Type 值中依次找到两处 charset 字样即命中。 | +5 | 多层组件可能分别追加字符编码信息。 |
| [实际收到正文却缺少类型](index.html#rule-920640) | [920640](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1081-L1100) | **2 项均满足**　从已读取的正文获取实际长度。长度大于零，且 Content-Type 头数量为零时命中。 | +5 | 分块传输或自动转发请求可能漏掉正文类型。 |
| [重复声明正文类型](index.html#rule-920620) | [920620](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1376-L1392) | **大于**　统计 Content-Type 请求头，出现两次或更多时命中。 | +5 | 应用和前置代理可能各自写入了一份内容类型。 |
| [请求了受限扩展名](index.html#rule-920440) | [920440](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1127-L1149) | **2 项均满足**　从目标文件名末尾提取扩展名，转为小写后与受限扩展名清单比对。清单内的类型命中。 | +5 | 软件下载、技术资料站点可能提供特定格式的文件。 |
| [访问备份或工作文件](index.html#rule-920500) | [920500](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf#L1155-L1173) | **正则匹配**　检查解码后的路径是否包含带备份标记的扩展名，并核对后面的路径边界。 | +5 | 编辑器生成的临时文件名可能出现在文档链接里。 |

## 请求方法检查（1 条）

[打开本组规则](index.html#rules-911) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-911-METHOD-ENFORCEMENT.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [请求方法未获允许](index.html#rule-911100) | [911100](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-911-METHOD-ENFORCEMENT.conf#L28-L44) | **不在清单内**　读取本次请求允许的方法清单。请求方法未出现在清单中时命中，清单由生效的站点或路由配置提供。 | +5 | 接口升级后新增的编辑方法尚未同步到站点配置。 |

## 扫描器特征（1 条）

[打开本组规则](index.html#rules-913) · [查看 CRS 原文件](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-913-SCANNER-DETECTION.conf)

| 规则名称 | 编号与原文 | 命中条件 | 入站加分 | 可能涉及的正常业务 |
| --- | --- | --- | ---: | --- |
| [自动化扫描工具标识](index.html#rule-913100) | [913100](https://github.com/coreruleset/coreruleset/blob/v4.25.2/rules/REQUEST-913-SCANNER-DETECTION.conf#L38-L56) | **词表匹配**　在 User-Agent 值中查找扫描工具词表的任一标记。该标记只能说明客户端提交了对应文字。 | +5 | 经授权的安全检查、资产巡检也可能使用这些客户端。 |
