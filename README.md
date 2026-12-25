<h1 align="center"><img src="updates/assets/2026-12-25-release/hero.png" alt="DSH-MyGo · 把桌面上的东西，随手带进对话。" width="100%"></h1>

<p align="center">
  <strong>DeepSeek Harness 的社区原生 Windows 客户端</strong><br>
  Go + MyGo　·　Windows 10 / 11 x64　·　MIT
</p>
<p align="center">
  <a href="https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/download/nightly/DSH-MyGo-0.2.3-beta.1%2Bdsh-0.3.0-rc.4-windows-amd64.zip"><strong>下载 Windows 完整包 ↓</strong></a>　　<a href="https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/tag/nightly">版本说明</a>　　<a href="#pocket">Pocket</a>　　<a href="#bench">性能实测</a>　　<a href="https://github.com/sakikoTGW/DSH-MyGo.Ver/issues">反馈</a>
</p>

## 想法从一次拖拽开始

你在上周的对话里定了排版要求，今天又收到一张需要修改的截图。把那句话和截图都拖进 Pocket，选中两项，排好顺序，再点存好的「核对排版」提示词。两份材料一起进入当前草稿，写到一半的话也还在。

我们希望在电脑上和 Agent 合作时，**能指给它看的东西，就不用重新解释一遍**。先收下材料，想好要做什么再组合。最后一次发送，留给你。

![原生会话界面。周末路线示例中，补充要求已经进入当前轮次，输入框还能继续写下一条。](updates/assets/2026-12-25-release/conversation.png)

<sub>MyGo 的原生渲染截图，使用隔离的旅行笔记示例。气泡下方的「等待下一步处理」表示 DSH 已收到插话，当前步骤仍在运行。</sub>

<a id="pocket"></a>
## Pocket，桌面上随手可取的一小格

点击标题栏的 **Pocket** 或按 <kbd>Ctrl</kbd> + <kbd>Shift</kbd> + <kbd>B</kbd>。拖住左侧六点手柄，可以把小栏取下，放在你正处理的文档旁边。再拖回标题栏，就接回主窗口。

<p align="center">
  <img src="updates/assets/2026-12-25-release/shelf.png" width="31%" alt="暂存板按选择顺序组合文字和文件"> &nbsp;
  <img src="updates/assets/2026-12-25-release/prompts.png" width="31%" alt="提示词保存常用指令"> &nbsp;
  <img src="updates/assets/2026-12-25-release/favorites.png" width="31%" alt="收藏夹保留需要再看的内容">
</p>

| 你现在想做的事 | 在 MyGo 里 |
| --- | --- |
| 留住一段关键结论 | 从消息操作栏拖出整条消息，也可以只暂存选区。收藏保留来源，原会话仍可用时能跳回原处。 |
| 用同一套要求处理下一份材料 | 把常用指令存成提示词。下次拖入新材料，检查组合出的草稿再发。 |
| 让 Agent 在本轮改方向 | 点排队消息右边的 **↑**。插话立即显示，DSH 在当前步骤结束后处理，正在运行的命令会继续。 |
| 顺着答复查原文 | 点带行号的文件引用跳到对应行，右键能把文件带回对话。 |

<details>
<summary><strong>随身听与桌面歌词</strong>　·　收起 Pocket 也能控制播放</summary>

<p align="center"><img src="updates/assets/2026-12-25-release/mini.png" width="54%" alt="迷你播放器示例"></p>

可以导入本地音乐、调整临时队列，或在标准与沉浸式桌面歌词之间切换。在线来源受账号授权、平台接口和曲目可用性限制。示例图只展示界面，仓库不附示例歌曲。

<p align="center"><img src="updates/assets/2026-12-25-release/player.png" width="43%" alt="Pocket 随身听界面示例"></p>
</details>

## DSH 与 MyGo 各自做什么

**DeepSeek Harness** 提供会话、模型调用、工具执行、轨迹、文件与终端工作流、子智能体、定时任务和插件生态。**DSH-MyGo** 用 Go 和 MyGo 原生绘制主窗口，连接这些能力，负责桌面上的呈现、操作和反馈。主界面无需启动 Chromium 或 WebView，DSH 仍在 Node.js 上运行。

- **读长对话**　用按需绘制的列表显示可见消息，流式回复尽量只更新正在变化的部分。工具步骤可以展开，正文仍然方便阅读。
- **从一个窗口到另一个**　MyGo 接入 Windows 拖放、文件菜单、托盘与独立小窗。草稿按工作区和会话保存，晚到的发送回执只清理已提交的内容。
- **保留升级空间**　把 DSH Host、客户端适配、MyGo 自有能力与插件分层。需要客户端界面的官方插件要逐项适配，实际支持以当前版本为准。[插件边界与贡献方式](internal/plugins/README.md)

<a id="bench"></a>
## 性能实测

**同一台 Windows 11 电脑，两个真实桌面端，同一版 DSH。** 2026 年 12 月 22 日，官方 DeepSeek Harness 桌面端和当时的 MyGo 开发版各跑三次，每次四轮。使用本地模拟模型固定输出内容与节奏，采集 438 个样本。图中数据来自 **DSH 0.3.0-rc.3**，本次预览包已升级到 **rc.4**，下图仅作历史对照。

![独占驻留内存、发送耗时和流式 CPU 同机对比。各列从零起算，详细数字在下方。](benchmarks/2026-12-22/daily-use/desktop-results.png)

停下阅读时，进程树的独占驻留内存中位数从 **572.48 MiB 降到 277.53 MiB**。追问提交用时更短，首条提交则多用 **25.66 ms**。流式输出期间，MyGo 常驻进程的 CPU 占比高出 **1.09 个百分点**。首发和流式绘制仍值得继续优化。

<details>
<summary>核对原始数字与测量方法</summary>

| 中位数 | DeepSeek Harness | DSH-MyGo 开发版 |
| --- | ---: | ---: |
| 阅读 · 独占驻留内存 | 572.48 MiB | 277.53 MiB |
| 滚动 · 独占驻留内存 | 552.86 MiB | 281.96 MiB |
| 流式输出 · 独占驻留内存 | 704.98 MiB | 280.90 MiB |
| 首条消息提交 | 192.43 ms | 218.09 ms |
| 后续追问提交 | 137.90 ms | 100.45 ms |
| 流式输出 · 常驻进程 CPU | 3.89% | 4.98% |

内存包括 DSH Host，统计进程树独占驻留页，和任务管理器的总工作集口径不同。耗时从按下回车算到本机服务收齐请求，未计模型推理。每次取三条追问的中位数，再对三次运行取中位数。两端辅助服务有差别，结果只覆盖这套环境。

[测量方法](benchmarks/2026-12-22/daily-use/README.md) · [六次运行](benchmarks/2026-12-22/daily-use/runs.csv) · [分阶段数据](benchmarks/2026-12-22/daily-use/phases.csv) · [全部采样](benchmarks/2026-12-22/daily-use/samples.csv) · [图表生成脚本](benchmarks/2026-12-22/daily-use/render.mjs)
</details>

## 安装与更新

当前公开预览版为 **0.2.3-beta.1**，使用 **DSH 0.3.0-rc.4**。Windows x64 程序未签名。请从 [GitHub Releases](https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/tag/nightly) 下载，核对同页的 `SHA256SUMS`。

1. **第一次用**，选文件名带 `+dsh-0.3.0-rc.4` 的完整 ZIP。它包含桌面程序、运行时和 Node.js。已具备兼容环境时，也可以选[仅桌面程序](https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/download/nightly/DSH-MyGo-0.2.3-beta.1-windows-amd64.zip)。
2. **完整解压**到可写目录，双击 `DSH-MyGo.exe`。首次使用按引导登录或配置模型，再选择工作区。
3. **后续更新**用「应用 → 检查更新」。桌面更新会保留已有内核。仅桌面版找不到可用的 DSH 时，会尝试从当前发布通道下载运行时。

**数据存在哪里？** 新安装默认使用 `%APPDATA%\DSH-MyGo`。想让数据随程序走，可在首次启动前，在程序旁新建 `DSH-MyGo-data` 目录。已有该目录或 `dsh-mygo-portable` 标记文件时，会沿用便携模式。迁移前请先备份。自定义目录时，`-state` 优先于环境变量 `DSH_MYGO_DATA`。

<details>
<summary>用 PowerShell 校验下载文件</summary>

```powershell
Get-FileHash -Algorithm SHA256 .\DSH-MyGo-0.2.3-beta.1+dsh-0.3.0-rc.4-windows-amd64.zip
```

对照 `SHA256SUMS` 中同名文件的值。若不一致，请勿运行。
</details>

## 参与开发

欢迎带着一个具体动作来提 [Issue](https://github.com/sakikoTGW/DSH-MyGo.Ver/issues)。比如「在第二句话还在输入时，第一条消息回执到了」。请附 Windows 版本、MyGo 与 DSH 版本、最短复现步骤和预期结果。截图和日志请先去掉账号、密钥、私人对话和本机路径。

Windows 下用 Go 1.27.3 或兼容版本编译主程序。仓库使用 [MyGo](https://github.com/egoist/mygo) 的本地源码。运行时还需要 DSH 和 Node.js。两种 ZIP 均附带终端库和第三方许可文件，普通 `go build` 只生成程序，不配置更新源。

```powershell
git clone https://github.com/sakikoTGW/DSH-MyGo.Ver.git
Set-Location DSH-MyGo.Ver
go build -o DSH-MyGo.exe ./cmd/dsh-mygo
go test ./tools/check-architecture ./internal/core/workspace
```

| 想改哪里 | 从这里开始 |
| --- | --- |
| 消息、输入、Pocket、窗口 | [桌面装配](internal/app) · [会话与组件](internal/features) |
| DSH 连接与事件 | [Host 接入](internal/host/dsh) · [工作区状态](internal/core/workspace) |
| 插件与原生控件 | [插件架构](internal/plugins/README.md) · [MyGo 本地源码](third_party/mygo) |
| 版本与验收 | [发布通道](ops/release-channels.md) · [本版验证记录](updates/2026-12-25-release.md) |

提交改动时，请附对应的复现用例或验证步骤。界面改动欢迎附浅色、深色和小窗口效果。

---

本项目使用 [MIT 许可证](LICENSE)。感谢 DeepSeek Harness 与 MyGo 的开发者。第三方组件及标识归各自权利方所有，平台标识仅用于识别来源。DSH-MyGo 为社区项目。
