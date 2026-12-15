# 轻盾官网维护

[项目官网](https://caizhongrui.github.io/qingdun-waf/) 的源文件位于主分支的 `website/` 目录。站点仅包含静态页面和公开演示素材，与轻盾运行时和管理控制台相互独立。

## 本地预览

在仓库根目录运行以下命令，打开 [本地预览](http://127.0.0.1:8010/)。

```sh
python3 -m http.server 8010 --bind 127.0.0.1 --directory website
```

## 更新与发布

1. 发布新版本时，核对 `website/index.html` 的预览版标识、发行链接、包大小、校验文件、启动命令、规则数量与接入限制。更新 `website/docker.sh` 和 `website/qingdun-docker.cmd` 的版本、发行地址、镜像标签及固定 SHA-256，验证新装和旧版目录保护。启动器只负责初次部署与重连。
2. 更换安装包时，在两个启动器中同步更新 ZIP 的精确字节数，用于识别已完整下载的文件和限制下载大小。运行 `bash tests/docker/launcher-download.sh`，检查代理、续传和损坏包处理。核对内置加速站的可用性、续传和完整包摘要，检查首次启动的确认提示、无人值守默认直连以及官网复制命令。
3. 只用测试环境的演示数据。替换截图或视频后，检查桌面和手机布局、图片放大、视频播放及关闭、接入方式和启动说明切换。首页分享图为 `website/assets/share.jpg`，尺寸为 1200 × 630。
4. 合并到 `main` 并同步最新提交后，维护者在仓库根目录执行以下命令。GitHub Pages 从 `gh-pages` 分支根目录发布，保留 `.nojekyll`。仅更新主分支不会触发官网发布。

```sh
git subtree push --prefix=website origin gh-pages
```

5. 在 Pages 部署成功后，从公开网址核对页面、演示视频和下载链接。需要恢复旧版时，在主分支还原对应的官网改动，再按上述流程发布。
