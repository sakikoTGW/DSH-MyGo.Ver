# DSH-CRYCHIC 与 DSH-MyGo

两版共用这个仓库。会话、执行、轨迹和插件生态由 DSH 提供。Go + MyGo 负责 Windows 桌面绘制和与 DSH 的连接。

| 构建 | 用途 | 本地构建命令 | 默认数据目录 |
| --- | --- | --- | --- |
| DSH-CRYCHIC | 对照官方桌面的界面与交互 | `ops\crychic.cmd` | `%APPDATA%\DSH-CRYCHIC` |
| DSH-MyGo | 增强版，提供 Pocket、全局搜索和随附的原生插件 | `ops\dev.cmd -BuildOnly` | `%APPDATA%\DSH-MyGo` |

两条命令都只构建。CRYCHIC 输出到 `.research\builds\crychic\DSH-CRYCHIC.exe`，使用 `ops\crychic.cmd -Run` 可在构建后按开发环境的 DSH 与 Node 配置启动。MyGo 的候选程序位于 `.research\builds\dev-stage\dev-build.exe`，日常开发启动使用 `ops\dev.cmd`，其 `-state` 参数指定独立的开发数据目录。

CRYCHIC 通过 Go 构建标签 `dsh_reference` 选择，当前关闭 Pocket、全局搜索及随附原生插件的自动安装。复刻进度需要逐项与官方桌面对照。两版分别读取 `DSH_CRYCHIC_DATA` 和 `DSH_MYGO_DATA`，显式 `-state` 优先。

## 搜索

两版都保留 `Ctrl+K` 搜索会话。MyGo 可点击侧栏顶部放大镜或按 `Ctrl+Shift+F` 打开全局搜索。用 Tab 切换类别、方向键选择、回车打开、Esc 关闭。

「正文」由 DSH 搜索聊天内容。「文件」按当前工作区的文件名或路径搜索，空关键词显示本次运行在这个工作区打开过的文件。「操作」包含当前可用命令和设置入口。
