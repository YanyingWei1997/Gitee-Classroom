<p align="center">
  <img src="app/ui/tray.png" alt="码云助手图标" width="76" height="76">
</p>

<h1 align="center">码云助手 · Gitee Classroom</h1>

<p align="center"><strong>让第一次用 Git 的学生，也能在机房关机前确认项目已传到码云。</strong></p>
<p align="center">用图形界面下载、上传和同步 Gitee 项目，日常操作不用敲 Git 命令。</p>

<p align="center">
  <a href="https://github.com/YanyingWei1997/Gitee-Classroom/releases/download/v0.5.1/GiteeClassroom-v0.5.1-windows-x64.zip"><img src="docs/badges/windows.svg" alt="下载 Windows x64 版" width="136" height="34"></a>
  <a href="https://github.com/YanyingWei1997/Gitee-Classroom/releases/download/v0.5.1/GiteeClassroom-v0.5.1-macos-arm64.zip"><img src="docs/badges/macos.svg" alt="下载 macOS Apple 芯片版" width="136" height="34"></a>
  <a href="https://github.com/YanyingWei1997/Gitee-Classroom/releases/download/v0.5.1/GiteeClassroom-v0.5.1-linux-x64.tar.gz"><img src="docs/badges/linux.svg" alt="下载 Linux x64 版" width="136" height="34"></a>
</p>
<p align="center">
  <a href="https://github.com/YanyingWei1997/Gitee-Classroom/releases/tag/v0.5.1">📦 v0.5.1 Release</a> ·
  <a href="docs/使用说明.md">📖 使用说明</a> ·
  <a href="LICENSE">⚖️ MIT License</a>
</p>

![码云助手项目首页，显示个人项目、小组仓库和码云同步状态](docs/screenshots/projects.png)

## 🎯 为什么需要码云助手

机房电脑可能下课就还原，学生却常把「文件保存了」当成「已经上传了」。第一次用 Git 时，也不一定知道手头这份项目该先下载、直接上传，还是先合并组员的改动。码云助手把这些决定放在界面里，让学生每一步都知道该做什么、做完去哪里核对。

| 课堂里常遇到的问题 | 码云助手怎么处理 |
| --- | --- |
| **打开软件不知道下一步做什么。** | 连接码云后，按实际情况选「从码云下载」「上传本机项目」「小组协作」或「暂不下载」。 |
| **关机前不知道远端有没有收到最新版本。** | 「检查同步」分别显示本机改动和码云默认分支状态，不把本机保存当成上传成功。 |
| **组员先上传了，怕自己的改动被覆盖。** | 先把自己的改动保存到本机，再下载合并。遇到文本冲突，可按文件选择「保留我的」「用组员的」或「两个都要」，检查后再上传。 |
| **小组评分时，不容易回顾谁改过什么。** | 仓库所有者可预览提交和合并记录，并把同一份快照导出为 Excel。记录供核对，不自动算分。 |

## 📥 下载安装

Windows 10/11 x64 单文件预览版可在 [GitHub Releases](https://github.com/YanyingWei1997/Gitee-Classroom/releases) 查看。轻量版约 15 MiB，已有 Git 和 WebView2 的电脑可以直接双击启动；只用 Gitee 私人令牌连接。需要自建含离线依赖的单文件版时，参见 [Windows 单文件构建](docs/BUILD.md#windows-单文件构建)。

其余版本可下载下方 **v0.5.1** 对应的压缩包并解压。运行已经编译好的程序**不需要安装 Go、Node.js 或 Python**。

| 平台 | 下载文件 | 打开方式 |
| --- | --- | --- |
| Windows 10/11 x64 | [Windows ZIP][windows] | 双击 `GiteeClassroom.exe`。缺 Git 或 WebView2 时可按提示配置，支持[机房离线包](docs/WINDOWS-SETUP.md)。 |
| macOS 13+，Apple 芯片 | [macOS ZIP][macos] | 打开 `码云助手.app`。缺 Git 时可打开 Apple 官方安装窗口。应用使用 ad-hoc 签名，未经过 Apple 公证。 |
| Linux x64（glibc） | [Linux TAR.GZ][linux] | 在桌面会话运行 `./GiteeClassroom-linux-amd64`。加 `--check-environment` 可在终端检查 Git、GTK4 和 WebKitGTK 6.0。 |

[源码包][source] · [SHA-256 校验文件][checksums] · [首次启动与机房部署](docs/PLATFORM-SETUP.md)

> [!TIP]
> 普通重启不需要重新安装依赖。如果机房每次重启都会清除已安装的组件，建议管理员把依赖预装进机房还原镜像。

## 🚀 快速上手

1. **连接码云。** 在码云网页的「设置 → 私人令牌」生成令牌，粘贴到应用。已配置 OAuth 的部署也可在码云官方网页扫码或用账号密码登录。

   ![码云助手登录界面，显示浏览器登录和私人令牌入口](docs/screenshots/connect.png)

2. **选择项目。** 从码云下载已有仓库，或直接上传本机文件夹。新建仓库默认私有；确认上传前可核对目标、可见性和文件清单。
3. **离开前确认已上传。** 先在编辑器保存文件，再回到助手上传并点「检查同步」。共用电脑上，离开前点「换人（清除本机登录）」；只退出应用会保留可恢复的登录状态。

[阅读完整使用说明](docs/使用说明.md)

## 🤝 小组协作

### 邀请组员并连接仓库

组长在码云网页邀请组员。**等组员用自己的码云账号接受邀请后**，组长再从助手里复制仓库链接发给组员。组员把仓库链接粘贴到「小组协作」，点「连接小组」，再点「下载小组仓库」。

![小组协作界面，显示在码云邀请组员、复制仓库链接和连接小组的入口](docs/screenshots/group-invite.png)

### 查看贡献记录

仓库所有者可查看默认分支上的普通提交、合并和待核对记录，预览后导出同一版 Excel。**没有可归属的 Git 记录，不等于没有参与。** 评分时请结合分工、文档、演示或答辩判断。

![小组贡献记录预览，显示成员的提交、合并、未匹配记录和 Excel 导出入口](docs/screenshots/contribution-preview.png)

## 构建与反馈

项目使用 Go 1.27.4、Wails v3.1.0 和原生 HTML、CSS、JavaScript。源码仓库中，应用和测试在 [`app/`](app/)，使用说明与截图在 [`docs/`](docs/)，平台资源与第三方许可在 [`packaging/`](packaging/)。跨平台构建、测试和可选 OAuth 配置见[构建指南](docs/BUILD.md)。

遇到问题可到 [GitHub Issues][issues] 反馈。请附操作系统、软件版本和复现步骤，不要贴私人令牌、账号信息或私有仓库地址。

## 许可协议

本项目以 [MIT 许可证](LICENSE)发布。你可以使用、修改和再分发本项目，但须在软件副本或实质性部分中保留版权声明和许可文本。第三方组件仍遵循各自的许可证，见 [ThirdPartyNotices](packaging/ThirdPartyNotices/)。

[windows]: https://github.com/YanyingWei1997/Gitee-Classroom/releases/download/v0.5.1/GiteeClassroom-v0.5.1-windows-x64.zip
[macos]: https://github.com/YanyingWei1997/Gitee-Classroom/releases/download/v0.5.1/GiteeClassroom-v0.5.1-macos-arm64.zip
[linux]: https://github.com/YanyingWei1997/Gitee-Classroom/releases/download/v0.5.1/GiteeClassroom-v0.5.1-linux-x64.tar.gz
[source]: https://github.com/YanyingWei1997/Gitee-Classroom/releases/download/v0.5.1/GiteeClassroom-v0.5.1-Source.zip
[checksums]: https://github.com/YanyingWei1997/Gitee-Classroom/releases/download/v0.5.1/SHA256SUMS.txt
[issues]: https://github.com/YanyingWei1997/Gitee-Classroom/issues
