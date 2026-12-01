# 码云助手构建指南

安装 Go 1.27.4，确保 Git 可用。首次构建需从可用的 Go 模块来源获取 `go.mod` 中锁定的依赖。界面随应用内嵌，构建无需安装 npm。

| 目标 | 在源码目录执行 | 产物 |
| --- | --- | --- |
| macOS Apple 芯片 | `sh build.sh macos` | `dist/macos/码云助手.app` |
| Windows x64 | `sh build.sh windows` | `dist/windows/GiteeClassroom.exe` |
| Linux x64 | `sh build.sh linux` | `dist/linux/GiteeClassroom-linux-amd64` |

可用第二个参数指定独立输出目录，例如 `sh build.sh windows /path/to/windows-output`。交付时请保留输出目录里的使用说明和第三方许可。

- **macOS** 需在 Apple 芯片 Mac 上构建，使用 Xcode 命令行工具。包使用本地临时签名，未进行 Developer ID 签名或 Apple 公证。
- **Windows** 可从 macOS 或 Linux 交叉构建。运行依赖和机房离线方式见 [Windows 机房启动自检](WINDOWS-SETUP.md)。
- **Linux** 使用 `production,purego` 构建，可交叉编译。运行需要基于 glibc 的 x64 桌面系统、Git、GTK4 和 WebKitGTK 6.0，例如 Debian 13。终端检查参数和安装命令见[首次启动与机房部署](PLATFORM-SETUP.md)。托盘需桌面环境支持。

在原生 Windows PowerShell 上构建，可执行以下命令。Windows 分发时可将 `Windows-环境检查.cmd` 放在 exe 同目录，另附 README、使用说明、环境配置及第三方许可。

```powershell
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go build -trimpath -tags production -ldflags '-H windowsgui -s -w' -o dist/windows/GiteeClassroom.exe ./app
```

## 可选浏览器授权配置

公开包使用私人令牌登录。浏览器授权供受控部署使用，由部署方在码云注册 OAuth 应用，并把以下变量提供给启动码云助手的进程。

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
