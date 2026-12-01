# Windows 机房启动自检

解压到本地目录后双击 GiteeClassroom.exe。Windows 版面向 64 位 Intel/AMD Windows 10 或 11。已有可用环境时直接打开，不下载、不安装；检测失败时，选择「是」才尝试配置。配置过程中不要反复双击。

## 界面打不开时

双击同目录的「Windows-环境检查.cmd」。这个入口不依赖 WebView2，不需要登录，也不会安装软件。它会分别报告以下结果：

- **Git**：查看版本，并用临时目录实际建库、读取一次。系统 Git 检查不过，会查找已有的便携 Git；还没有时，由主程序在你确认后使用离线包。只影响本助手，不改全局 Git 设置。
- **WebView2**：检查 Evergreen 安装登记、x64 运行文件和当前账号的应用数据目录写入权限。主程序安装后会再检查一次；如果安装器返回错误，弹窗会显示返回代码。发现文件不代表窗口一定能打开，仍要双击主程序验证。
- **码云网络**：只检查 HTTPS 是否有响应，不使用私人令牌，不代表账号有仓库权限。

如果机房不让运行命令脚本，不改变策略，直接双击主程序查看启动提示。Git 可读但不能运行、WebView2 有登记但打不开，或者每次重启后都要装 WebView2，最稳的处理是在机房恢复镜像预装 Microsoft WebView2 Evergreen x64 和 Git for Windows，并由普通学生账号试开一次。不要关闭安全策略、证书检查或把令牌交给老师。

## 机房只通码云时

把以下官方原始文件放到与 GiteeClassroom.exe 同目录里的 offline 子文件夹。只需带缺少的项目；原样复制，不要提前解压或改文件名。

| 文件 | 用途 |
| --- | --- |
| MinGit-2.56.1.2-64-bit.zip | 便携 Git。助手核对 Git for Windows 官方 SHA-256 后，解压到当前用户目录，仅本助手调用。不改 PATH 或系统 Git 配置。 |
| MicrosoftEdgeWebView2RuntimeInstallerX64.exe | Microsoft WebView2 Evergreen Standalone x64。助手检查微软数字签名后调用官方安装器。如机房策略禁止安装，请由管理员在系统镜像预装。 |

没有相应的离线文件时，MinGit 使用清华、南京大学镜像，文件须通过固定 SHA-256；最后尝试官方 GitHub 下载。WebView2 只走 Microsoft 官方渠道。若机房只通码云，下载会失败，使用上面的离线文件即可。程序不会把码云令牌发给镜像站，配置发生在登录之前。

- Git for Windows 官方版本及 SHA-256：https://github.com/git-for-windows/git/releases/tag/v2.56.1.windows.2
- 清华镜像：https://mirrors.tuna.tsinghua.edu.cn/github-release/git-for-windows/git/LatestRelease/
- Microsoft 官方页面：https://developer.microsoft.com/microsoft-edge/webview2/
- Microsoft Evergreen Standalone x64：https://go.microsoft.com/fwlink/p/?LinkId=2124701

## 课堂检查

1. 用一台普通机房 Windows 账号，双击一次。已有环境应直接打开，没有则按提示配置。
2. 确认同一个普通账号可以打开应用、登录码云、上传一个空白练习项目再下载回来。
3. 关主窗口后双击恢复，应仍然登录。点首页顶部的「换人（清除本机登录）」，应回到连接页并清空记录。
4. 如系统重置会清除当前用户目录，下一次开机仍可用同目录离线包再次配置；如果每节课都这样，建议机房管理员预装 WebView2 和 Git。
5. 如学校软件白名单阻止 exe 或脚本，不绕过策略，请联系机房管理员。
