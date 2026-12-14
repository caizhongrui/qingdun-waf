# 浏览器内的 Coraza 样本测试

直接打开[规则测试](../../../prototype/index.html#sandbox)即可离线试用。[试用步骤与范围](../../../prototype/README.md#sandbox)中有一组可以复验的文档搜索样本。只有修改引擎或随附规则包时才需要重建。

## 重建

1. 安装 Go 1.26 和 Python 3。本次使用 Go 1.26.7。Go 依赖和校验值使用上一级目录的 [go.mod](../go.mod) 和 [go.sum](../go.sum)。
2. 把 [OWASP CRS](https://github.com/coreruleset/coreruleset/releases) 的三个精简 ZIP 放入同一目录，保留文件名 `coreruleset-4.25.2-minimal.zip`、`coreruleset-4.30.0-minimal.zip`、`coreruleset-4.31.0-minimal.zip`。
3. 在项目根目录执行以下命令。将 `/path/to/archives` 换成 ZIP 所在目录。指定输出路径可保留当前原型，省略 `--output` 会更新原型本身。

```sh
python3 docs/review-engine/browser/build.py /path/to/archives --output /tmp/waf-review.html
```

[脚本](build.py)核对三个文件的 SHA-256，构建 WebAssembly，检查 Go 模块并将运行时、许可和压缩后的模块嵌回 HTML。构建时需要已缓存的 Go 模块或网络访问。原型运行时无需下载依赖。

## 使用边界

[测试入口](main.go)只在内存中处理单条合成的 HTTP/1.1 请求。它使用示例来源地址和主机名，读取站点允许的方法与内置规则选择。每次测试创建独立事务。请求阶段完成后，页面继续计算自定义条件和站点处置。显示的分数来自规则汇总拦截时的入站分数，低于阈值的命中不展示推测分数。

浏览器通过独立 Worker 执行。导入包和模拟网关版本不会替换此模块。这里没有实际连接、响应检查、字段例外或网关持久化。升级对比只比较内置规则对合成样本的判断，无法代表全部业务流量。
