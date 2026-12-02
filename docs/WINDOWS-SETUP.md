# Windows 机房启动自检

**内置依赖的版本只有一个 `GiteeClassroom.exe`，下载后直接双击，不用解压。** 支持 64 位 Intel/AMD Windows 10 或 11。已有 Git 和 WebView2 就直接打开；只缺 Git 时自动准备当前用户专用的便携 Git，不改系统 PATH；缺 WebView2 时确认一次，程序使用内置的微软离线安装器。配置过程中不要反复双击。

准备依赖不用联网。连接 Gitee 仍需能访问码云并使用私人令牌。旧版 ZIP 或轻量版没有内置这两项依赖，才需要参考下方的手动离线包。

## 界面打不开时

在 `GiteeClassroom.exe` 所在目录打开 PowerShell，运行：

```powershell
.\GiteeClassroom.exe --check-environment
```

如果同目录已有「Windows-环境检查.cmd」，也可以双击它。自检会打开原生提示窗口，无需 WebView2 和登录，也不会安装软件。检查结果包括：

- **Git**：查看版本，并用临时目录实际建库、读取一次。系统 Git 检查不过，会查找已有的便携 Git。如果两者都不可用，内置版会自动准备 Git，轻量版会提示确认。只影响本助手，不改全局 Git 设置。
- **WebView2**：检查 Evergreen 安装登记、x64 运行文件和当前账号的应用数据目录写入权限。主程序安装后会再检查一次；如果安装器返回错误，弹窗会显示返回代码。发现文件不代表窗口一定能打开，仍要双击主程序验证。
- **码云网络**：只检查 HTTPS 是否有响应，不使用私人令牌，不代表账号有仓库权限。

如果机房不让运行命令脚本，不改变策略，直接双击主程序查看启动提示。Git 可读但不能运行、WebView2 有登记但打不开，或者每次重启后都要装 WebView2，最稳的处理是在机房恢复镜像预装 Microsoft WebView2 Evergreen x64 和 Git for Windows，并由普通学生账号试开一次。不要关闭安全策略、证书检查或把令牌交给老师。

## 轻量版的机房离线配置

使用轻量版时，把缺少的官方原始文件放进 `GiteeClassroom.exe` 同目录的 `offline` 子文件夹。保留文件名，无需提前解压。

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

1. 用普通机房账号双击。已有 Git 和 WebView2 时应直接打开；若只有 Git 缺失，内置版应自动准备，不出现安装确认。
2. 用一台缺 WebView2 的测试机离线启动内置版，确认接受配置后能够打开连接页。不要为测试卸载机房已安装的组件。
3. 接通 Gitee 后，确认私人令牌登录可用，并用一个空白练习项目试一次上传和下载。
4. 关主窗口后双击恢复，应仍然登录。点首页顶部的「换人（清除本机登录）」，应回到连接页并清空记录。
5. 如果系统还原清掉依赖，内置版可再次离线配置。若每节课都要重装，建议机房管理员预装 WebView2 和 Git。若软件白名单拦截程序或安装器，请联系管理员，不绕过策略。
