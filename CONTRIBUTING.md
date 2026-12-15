# 参与轻盾 WAF

欢迎提交可复现的问题、文档改进和代码变更。发现安全漏洞时，请按[安全报告指引](SECURITY.md)私下联系维护者。普通问题和功能建议可以提交到 [Issues](https://github.com/caizhongrui/qingdun-waf/issues)。

## 本地开发

使用 Go 1.26 和 Python 3。请在独立目录运行测试，避免复用已有站点、数据库、证书和生产反向代理。

```sh
go mod verify
go test -count=1 ./...
go vet ./...
python3 -B tests/schema/test_schema.py
```

并发或共享状态的变更请在有 C 编译器的环境再运行 `CGO_ENABLED=1 go test -race ./...`。验证 Windows 编译可使用 `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o waf.exe ./cmd/waf`。

| 改动范围 | 相关代码与验证 |
| --- | --- |
| 规则、事件、发布与恢复 | [网关](internal/gateway)、[策略](internal/policy)、[发布](internal/app/release)、[SQLite](internal/storage/sqlite) |
| 代理与容器接入 | [接入逻辑](internal/connect)、[适配文件](packaging)、[集成测试](tests/proxies) |
| 管理界面 | [离线页面](prototype/index.html)、[运行版接口](prototype/live.js)、[浏览器测试](tests/browser) |
| 制作发行包 | 安装 Docker，执行 `python3 packaging/build.py --docker`，统一包位于 `dist/qingdun-waf.zip` |

## 提交变更

1. 从 `main` 创建主题分支，尽量每次处理一个明确的问题。使用 `gofmt` 格式化修改过的 Go 文件。
2. 修复缺陷时补充能覆盖原问题的测试。代理接入变更请同时验证取消、配置冲突、备份恢复和检测进程离线的行为。
3. 提交说明中写清影响的接入模式、验证环境和未验证的部分。界面改动可附脱敏截图。
4. 不提交运行数据、真实请求、口令、令牌、私钥或构建产物。修改规则来源或第三方依赖时一并检查许可和校验信息。

首次贡献可以从复核安装文档、补充兼容性记录或完善错误提示开始。

### 发布程序升级

程序版本由 `internal/update/release.go` 的 `Version` 定义。运行 `python3 packaging/build.py --docker` 构建平台包、免安装 ZIP 和 `dist/website/` 下的两个启动器及 `updates.json`。检查清单与 ZIP 的 SHA-256、长度、版本、两库版本号匹配，先上传对应版本的 GitHub Release 文件并验证下载，再把生成的三个文件一起同步到官网。发布前请勿提前更新线上清单。升级器只访问固定的官网清单和对应版本包，升级包的可信来源依赖官网 HTTPS，尚无独立签名。数据库版本变化时需同时复核自动升级兼容范围，并给出人工升级和恢复步骤。
