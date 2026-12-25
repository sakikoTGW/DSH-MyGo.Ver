# DSH-MyGo 0.2.3-beta.1 · Windows x64 预览版

把桌面上的东西，随手带进对话。

初次使用，建议下载 [带内核的完整包](https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/download/nightly/DSH-MyGo-0.2.3-beta.1%2Bdsh-0.3.0-rc.4-windows-amd64.zip)，解压后运行 `DSH-MyGo.exe`。首次使用需要登录或配置模型。此预览版未签名。

- **Pocket**　选一段文字，带上截图或文件，组合成草稿。确认后由你发送。也可以把会话位置和常用提示词收起来。
- **插话**　点排队消息右边的上箭头，立即看到待处理的消息。DSH 在当前轮次的下一步处理它。
- **读文件**　带行号的链接可以直达原文。文档链接和图片按当前文档所在目录解析。
- **继续输入**　新会话创建期间保留编辑器。点击发送后的修改留在下一份草稿中。

DSH 0.3.0-rc.4 提供会话、工具执行、轨迹、子智能体和定时任务。MyGo 用 Go 绘制桌面界面，连接 DSH 并实现 Windows 交互。本项目为社区实现，插件兼容情况取决于具体接口。

[项目与测试记录](https://github.com/sakikoTGW/DSH-MyGo.Ver#readme) · [反馈问题](https://github.com/sakikoTGW/DSH-MyGo.Ver/issues)

## 下载与数据

- [发布页](https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/tag/nightly) 提供完整 ZIP、仅桌面 ZIP、独立运行时及校验文件。下载后请将 SHA-256 与同页的 `SHA256SUMS` 对照。
- 桌面更新保留已有内核。仅桌面版找不到可用的 DSH 时，会尝试下载兼容的运行时。
- 默认数据位置为 `%APPDATA%\DSH-MyGo`。如需便携使用，在首次启动前于程序旁新建 `DSH-MyGo-data` 目录。迁移前请先备份。

[查看测试范围与已知限制](https://github.com/sakikoTGW/DSH-MyGo.Ver/blob/main/updates/2026-12-25-release.md)
