# 码云助手构建指南

安装 Go 1.27.4，确保 Git 可用。首次构建需从可用的 Go 模块来源获取 `go.mod` 中锁定的依赖。界面随应用内嵌，构建无需安装 npm。

| 目标 | 在源码目录执行 | 产物 |
| --- | --- | --- |
| macOS Apple 芯片 | `sh build.sh macos` | `dist/macos/码云助手.app` |
| Windows x64（轻量版） | `sh build.sh windows` | `dist/windows-portable/GiteeClassroom.exe` |
| Windows x64（内置依赖单文件） | 参见下方的 `windows-release` | `dist/windows-one-click/GiteeClassroom.exe` |
| Linux x64 | `sh build.sh linux` | `dist/linux/GiteeClassroom-linux-amd64` |

可用第二个参数指定独立输出目录，例如 `sh build.sh windows /path/to/windows-output`。分发 macOS 和 Linux 时请保留输出目录里的使用说明和第三方许可。

- **macOS** 需在 Apple 芯片 Mac 上构建，使用 Xcode 命令行工具。包使用本地临时签名，未进行 Developer ID 签名或 Apple 公证。
- **Windows** 可从 macOS 或 Linux 交叉构建。便携版可直接分发单个 `GiteeClassroom.exe`。应用及第三方许可证已内嵌，可从系统托盘菜单的「开源许可」查看。运行依赖和离线部署见 [Windows 机房启动自检](WINDOWS-SETUP.md)。
- **Linux** 使用 `production,purego` 构建，可交叉编译。运行需要基于 glibc 的 x64 桌面系统、Git、GTK4 和 WebKitGTK 6.0，例如 Debian 13。终端检查参数和安装命令见[首次启动与机房部署](PLATFORM-SETUP.md)。托盘需桌面环境支持。

## Windows 单文件构建

两个 Windows 目标都使用 Gitee 私人令牌。`windows` 生成轻量版，缺少依赖时可读取同目录的 `offline` 文件夹或下载。`windows-release` 生成含依赖的单文件版，用户双击即可开始，准备依赖无需联网。

在源码目录准备两份官方原始文件，并将变量设为它们的绝对路径。构建会核对 [固定 SHA-256](../internal/winpayload/payload.go)，Evergreen 官方下载地址更新后需要使用与记录哈希一致的版本。

- `GITEE_WINDOWS_MINGIT` 指向 `MinGit-2.56.1.2-64-bit.zip`。[Git for Windows 官方发布页](https://github.com/git-for-windows/git/releases/tag/v2.56.1.windows.2)
- `GITEE_WINDOWS_WEBVIEW2` 指向 `MicrosoftEdgeWebView2RuntimeInstallerX64.exe`。[本次构建使用的微软官方文件](https://msedge.sf.dl.delivery.mp.microsoft.com/filestreamingservice/files/58f85fae-b5f5-4443-9b8d-6d4cf627d6f6/MicrosoftEdgeWebView2RuntimeInstallerX64.exe) · [Microsoft Evergreen Standalone x64 最新版](https://go.microsoft.com/fwlink/p/?LinkId=2124701)

```sh
GITEE_WINDOWS_MINGIT=/path/to/MinGit-2.56.1.2-64-bit.zip \
GITEE_WINDOWS_WEBVIEW2=/path/to/MicrosoftEdgeWebView2RuntimeInstallerX64.exe \
sh build.sh windows-release
```

交付文件为 `dist/windows-one-click/GiteeClassroom.exe`。再分发内置版须按 MinGit 组件的许可证提供适用的通知及完整对应源码，并遵守 Microsoft WebView2 Runtime 再分发条款。应用里的「开源许可」包含组件说明。[Microsoft WebView2 分发指南](https://learn.microsoft.com/microsoft-edge/webview2/concepts/distribution)

也可在原生 Windows 上用 PowerShell 构建轻量版。

```powershell
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go build -trimpath -tags production -ldflags '-H windowsgui -s -w -X main.desktopLoginMode=token-only' -o dist/windows-portable/GiteeClassroom.exe ./app
```

## 可选浏览器授权（开发与受控部署）

Windows 轻量版和内置依赖版只使用私人令牌，不启用下列配置。

以下是遗留的本机回环回调方式，仅用于受信任的部署。不要通过这种方式向学生分发 Client Secret。

| 变量 | 用途 |
| --- | --- |
| `GITEE_OAUTH_CLIENT_ID` | 码云 OAuth App 的 Client ID |
| `GITEE_OAUTH_CLIENT_SECRET` | 码云 OAuth App 的 Client Secret |

在码云注册的回调地址为 `http://127.0.0.1:7863/callback`，授权范围为 `user_info projects`。部署时通过本机环境注入，凭据由部署方保管。运行桌面程序的本机用户和管理员可能读取进程环境，因此只在受信任的环境配置。若面向公开下载提供默认的浏览器登录，需要由独立服务保管密钥并完成换码。参见 [Gitee OAuth 文档](https://gitee.com/api/v5/oauth_doc)。

## 验证

```sh
go test -race -count=1 ./...
go vet ./...
```

自动测试覆盖本地 Git、模拟码云接口、登录回调、冲突处理和 Excel 导出。实际部署还应在目标系统用普通账号试用，确认 WebView、码云网络、会话恢复及换人流程。
