# 码云助手 · Gitee Classroom

码云助手是一款用于课堂、机房和小组项目的 Gitee 桌面工具。用图形界面下载已有项目、上传本机文件夹、同步组员的改动，日常操作无需输入 Git 命令。

![项目首页显示个人项目、小组项目、本机改动和码云同步状态](docs/screenshots/projects.png)

## 下载安装

从本仓库的 **Releases** 下载对应平台的 v0.5.1 压缩包，解压后运行。可用 Releases 中的 `SHA256SUMS.txt` 核对下载文件。

| 平台 | 下载文件 | 运行方式 |
| --- | --- | --- |
| Windows 10/11 x64 | `GiteeClassroom-v0.5.1-windows-x64.zip` | 双击 `GiteeClassroom.exe`。缺 Git 或 WebView2 时，可按提示配置。[离线配置说明](WINDOWS-SETUP.md) |
| macOS 13 或更新版本，Apple 芯片 | `GiteeClassroom-v0.5.1-macos-arm64.zip` | 打开 `码云助手.app`。缺 Git 时可从提示打开 Apple 官方安装窗口。本包使用 ad-hoc 签名，未经过 Apple 公证。 |
| Linux x64 | `GiteeClassroom-v0.5.1-linux-x64.tar.gz` | 从桌面会话运行 `./GiteeClassroom-linux-amd64`。可加 `--check-environment` 在终端检查 Git、GTK4 和 WebKitGTK 6.0。 |

运行时无需安装 Node.js、Python 或 Go。正常重启不用重装依赖；重启会还原系统的机房，请将依赖预装进系统镜像。见[首次启动与机房部署](PLATFORM-SETUP.md)。

## 第一次使用

1. **连接码云**。公开包使用 Gitee 私人令牌登录。到码云网页的「设置 → 私人令牌」创建所需权限的令牌，再粘贴到应用。已配置浏览器授权的部署可以从码云官方页面扫码或用账号密码登录。
2. **选择项目**。从码云下载已有仓库，选本机文件夹上传，或进入「小组协作」。这次没有项目要下载时，可以直接点「暂不下载」。
3. **管理项目**。在首页上传或下载最新版本，分别核对本机改动和码云默认分支状态。新仓库默认私有，也可以明确选公有。共用电脑离开前请点「换人（清除本机登录）」。

[查看公开包登录界面](docs/screenshots/connect.png) · [阅读完整使用说明](使用说明.md)

## 小组协作

1. 组长创建或连接小组仓库，打开码云成员页，以「开发者」角色邀请组员。组员在码云网页上用自己的账号接受邀请。
2. 组员接受邀请后，组长回到码云助手复制并发送**仓库链接**。组员把它粘贴到「小组协作」，连接并下载小组仓库。
3. 开工前下载最新版本，改完再上传。如果组员已先上传，可先把自己的改动保存到本机，再下载合并。遇到文本冲突，可逐个文件选择「保留我的」「用组员的」或「两个都要」。

![组长先邀请组员，等对方接受后再分享连接和下载用的仓库链接](docs/screenshots/group-invite.png)

## 贡献记录与 Excel

仓库所有者可从小组项目卡片打开「查看贡献记录」。预览分别列出普通提交、合并和待核对记录，可按课程名单或排除起始版本调整范围。点击「导出这版 Excel」会保存预览中的同一版本和名单。

这份记录供课程评分参考。仓库中没有可归属的记录时，仍可结合分工、文档、演示或答辩了解参与情况。

![小组贡献预览与导出当前版本的 Excel 按钮](docs/screenshots/contribution-preview.png)

以上界面图使用示例账号、仓库和本机路径。

## 构建与验证

项目使用 Go 1.27.4、Wails v3.1.0 和原生 HTML、CSS、JavaScript。构建依赖、跨平台命令和可选的浏览器授权配置见[构建指南](BUILD.md)。第三方许可随源码和各平台包附带，见 [ThirdPartyNotices](ThirdPartyNotices/)。

```sh
go test -race ./...
sh build.sh macos
sh build.sh windows
sh build.sh linux
```

测试使用本地 Git 和模拟码云接口。首次部署到机房时，可按[课堂检查清单](WINDOWS-SETUP.md#课堂检查)验证目标电脑和普通学生账号。
