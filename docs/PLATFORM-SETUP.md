# 首次启动与机房部署

码云助手的发布包已经编译好，不需要安装 Go。启动时先检查依赖，有可用的依赖就直接使用，不重复安装。

## Windows 10/11 x64

双击 `GiteeClassroom.exe`。内置依赖的版本优先使用现有运行环境；只缺 Git 时自动准备内置的便携 Git，缺 WebView2 时确认一次后调用内置的微软离线安装器。不必另行下载依赖或自己解压。只有通过 SHA-256 或 Microsoft 数字签名校验的安装文件才会被使用。详见 [Windows 机房启动自检](WINDOWS-SETUP.md)。

## macOS 13 或更新版本，Apple 芯片

打开 `码云助手.app`。缺少可用的 Git 时，点「安装 Git」，进入 Apple 官方 Command Line Tools 安装窗口。请按系统提示完成安装，再重新打开码云助手。已经安装 Git 或 Xcode 的电脑一般不需要另外安装。没有网络或机房不允许安装时，请管理员先在系统镜像中安装命令行工具。

如需只检查、不弹安装提示，可在应用所在目录打开终端，运行：

```sh
./码云助手.app/Contents/MacOS/GiteeClassroom --check-environment
```

公开包使用 ad-hoc 签名，未通过 Apple 公证。若学校软件白名单拦截，请联系管理员核验，不要关闭系统安全策略。

## Linux x64

需要基于 glibc 的 x64 桌面系统、Git、GTK4 和 WebKitGTK 6.0。解压后，在终端进入解压目录运行以下检查。即使没有图形桌面或 GTK/WebKitGTK，也可查看缺少哪些依赖；此命令不会发起安装。

```sh
./GiteeClassroom-linux-amd64 --check-environment
```

在你的发行版提供 GTK4 与 WebKitGTK 6.0 的前提下，管理员可使用系统已配置的软件源安装：

| 发行版 | 安装命令 |
| --- | --- |
| Debian 13，或提供 WebKitGTK 6.0 的 Ubuntu | `sudo apt install git libgtk-4-1 libwebkitgtk-6.0-4` |
| Fedora | `sudo dnf install git gtk4 webkitgtk6.0` |
| Arch Linux | `sudo pacman -S git gtk4 webkitgtk-6.0` |

安装后重新检查，再在图形桌面运行 `./GiteeClassroom-linux-amd64`。不要混用不同发行版的离线包。终端检查可确认共享库能否加载；最低版本要求为 GTK 4.8、WebKitGTK 2.40（GTK4 接口），仍需在目标桌面确认窗口能打开。

## 重启后要不要再次安装

- **普通重启**：只要依赖和安装位置还在，下次启动会复用，不必重新安装。
- **机房重启后还原系统**：如果还原也清除了依赖或用户目录，启动检查还会提示配置。要让下一节课直接用，请管理员把 Git 和对应平台的图形运行库预装进**机房系统还原镜像**，然后用普通学生账号重启实测。Windows 离线包可以省去重新下载，但不能防止已安装的组件被还原删除。
