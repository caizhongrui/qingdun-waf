# 安全问题报告 · Security policy

当前公开版本为开发预览。我们优先处理可在 `main` 或最近预发布版本复现的问题。请先在授权的隔离环境中验证，避免使用真实用户数据。

## 私下报告

优先使用 GitHub 的 [Report a vulnerability](https://github.com/caizhongrui/qingdun-waf/security/advisories/new)。如果入口不可用，请在 [Issues](https://github.com/caizhongrui/qingdun-waf/issues) 中仅请求建立私密联系渠道，勿披露漏洞细节。

报告中请注明版本或提交号、平台、接入方式、影响范围，以及经过脱敏的最小复现条件和预期结果。请勿提交登录码、访问令牌、证书私钥、原始请求、客户域名、完整数据库或备份。

## 部署注意事项

- 首次启动前限制管理端口的可达范围。远程管理使用 HTTPS 并设置访问白名单。
- 代理检测端口只对可信代理开放。检测链路可能包含 Cookie、请求头和业务正文。
- 使用容器接入时只选择受信任的容器与网络。仅在需要配置时运行宿主机管理窗口。
- 代理插件模式在检测服务不可用时继续转发流量。必须持续执行的访问限制请保留在代理或应用中。

## In English

Please use [GitHub private vulnerability reporting](https://github.com/caizhongrui/qingdun-waf/security/advisories/new) when available. If unavailable, open an issue requesting a private channel without technical details. Include the tested commit, platform, integration mode, impact and a minimal sanitized reproduction. Never send credentials, private keys, raw traffic or production data.
