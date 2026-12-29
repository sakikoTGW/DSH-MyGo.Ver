<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="design/release/showcase-night.png">
    <img src="design/release/showcase-day.png" width="100%" alt="DSH-MyGo · 把桌面上的东西，随手带进对话。左边是原生会话，右边的 Pocket 选中了路线和旅行清单。">
  </picture>
</p>

<p align="center">
  <strong>DeepSeek Harness 的社区原生 Windows 客户端</strong><br>
  <sub>0.2.3-beta.1　·　DSH 0.3.0-rc.4　·　Windows x64　·　MIT</sub>
</p>
<p align="center">
  <a href="https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/download/nightly/DSH-MyGo-0.2.3-beta.1%2Bdsh-0.3.0-rc.4-windows-amd64.zip"><img src="design/release/download.svg" width="192" alt="下载 Windows 完整包"></a>&nbsp;
  <a href="CHANGELOG.md"><img src="design/release/changes.svg" width="112" alt="更新日志"></a>
</p>
<p align="center">
  <a href="#pocket">Pocket</a> · <a href="#plugins">DSH 插件</a> · <a href="#bench">性能实测</a> · <a href="#install">安装指南</a> · <a href="https://github.com/sakikoTGW/DSH-MyGo.Ver/issues">反馈</a>
</p>

**能指给 Agent 看的东西，就不用再解释一遍。** 周末要去海边，路线在上周的对话里，旅行清单在电脑上。把两份材料拖进 Pocket，选中它们，再点预先存好的「整理旅行笔记」。草稿里有路线、有附件，也留着你刚写到一半的那句话。

> **[0.2.3-beta.1 有哪些变化？](CHANGELOG.md)**　Pocket 可以从主窗口拖出来了。运行中插话，点 ↑ 就能看到送达状态。账号、设置和插件管理默认复用会话的 DSH 连接。[查看发布页](https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/tag/nightly)

<a id="pocket"></a>

## Pocket，让材料跟着你走

点击标题栏的 **Pocket** 或按 <kbd>Ctrl</kbd> + <kbd>Shift</kbd> + <kbd>B</kbd>。拖住六点手柄，把小栏放在正在看的文档旁边。拖回标题栏，就接回主窗口。

<p align="center">
  <img src="updates/assets/2026-12-25-release/shelf.png" width="31%" alt="暂存板按选择顺序组合文字和文件"> &nbsp;
  <img src="updates/assets/2026-12-25-release/favorites.png" width="31%" alt="收藏夹保留需要再看的内容"> &nbsp;
  <img src="updates/assets/2026-12-25-release/prompts.png" width="31%" alt="提示词保存常用指令">
</p>

- **暂存板**　从消息操作栏拖出整条回答，或者只留选中的一句话。材料可以排好顺序再放入草稿。
- **收藏夹**　存下关键结论，保留出处。只要原会话还在，就能从收藏跳回当时的位置。
- **提示词**　把常用的要求保存一次。下次选好材料，点击提示词完成组合，确认后再发送。

<details>
<summary><strong>随身听与桌面歌词</strong>　·　收起 Pocket 也能控制播放</summary>

<p align="center"><img src="updates/assets/2026-12-25-release/mini.png" width="54%" alt="迷你播放器示例"></p>

可以导入本地音乐、调整临时队列，或在标准与沉浸式桌面歌词之间切换。在线来源受账号授权、平台接口和曲目可用性限制。示例图只展示界面，仓库不附示例歌曲。

<p align="center"><img src="updates/assets/2026-12-25-release/player.png" width="43%" alt="Pocket 随身听界面示例"></p>
</details>

<a id="plugins"></a>

## DSH 插件

从左侧 **插件 → 添加插件** 进入，填入 npm 包名、Git 仓库地址或本地目录。插件能以你的权限在本机运行，确认来源可信后再安装。需要额外批准的安装脚本会单独提示。

**以「自动电脑操作」为例**，在插件页开启功能，回到当前对话决定是否允许操作。授权后可以预览目标窗口。记住过选择的应用，可以回到插件页改为「再次询问」。

<details>
<summary><strong>安装后没看到入口？</strong>　查看支持范围与排查方式</summary>

| 看到了什么 | 可以检查哪里 |
| --- | --- |
| 只有「已安装」，找不到「发现」 | 「发现」需要 DSH 的插件市场服务。也可以直接用「添加插件」指定来源。 |
| 插件已经安装，缺少某个界面 | DSH 负责加载和执行插件。依赖官方客户端界面的部分，需要 MyGo 逐项适配。反馈时请附上包名、版本和缺少的入口。 |
| 找不到 MyGo 原生插件的设置 | 在插件页展开对应插件，设置跟随它的主入口显示。 |

开发者可从 [DSH 客户端适配](internal/plugins/dshclient)、[MyGo 原生插件](internal/plugins/nativeplugin) 和 [共享接口](internal/plugins/shared) 开始。[了解插件分层](internal/plugins/README.md)
</details>

## DSH 与 MyGo 各自做什么

**DeepSeek Harness** 提供会话、模型调用、工具执行、轨迹、文件与终端工作流、子智能体、定时任务和插件生态。**DSH-MyGo** 用 Go 和 MyGo 原生绘制主窗口，连接 DSH 运行时，实现 Windows 拖放、文件菜单、托盘和独立小窗。主界面无需启动 Chromium 或 WebView，DSH 仍在 Node.js 上运行。

- **读长对话**　按需绘制可见消息，流式回复尽量只更新正在变化的部分。点击工具步骤就能展开细节。
- **运行中插话**　点击排队消息右边的 ↑，补充要求立即出现在会话里。「等待下一步处理」表示 DSH 已收到这句话，当前命令仍会继续。[看完整会话截图](updates/assets/2026-12-25-release/conversation.png)
- **从答复跳回文件**　打开带行号的引用，直达对应行。右键可以把该文件带回对话。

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

<a id="install"></a>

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

改界面前，请先读 [MyGo Arc（弧）设计规范](docs/mygo-arc.md)。从一次文件引用开始，看主会话和 Pocket 如何表达内容之间的关系，以及怎样检查窄窗、键盘操作和输入反馈。

欢迎带着一个具体动作来提 [Issue](https://github.com/sakikoTGW/DSH-MyGo.Ver/issues)。比如「在第二句话还在输入时，第一条消息回执到了」。请附 Windows 版本、MyGo 与 DSH 版本、最短复现步骤和预期结果。截图和日志请先去掉账号、密钥、私人对话和本机路径。

Windows 下用 Go 1.27.3 或兼容版本编译主程序。仓库使用 [MyGo](https://github.com/egoist/mygo) 的本地源码。运行时还需要 DSH 和 Node.js。两种 ZIP 均附带终端库和第三方许可文件，普通 `go build` 只生成程序，不配置更新源。

```powershell
git clone https://github.com/sakikoTGW/DSH-MyGo.Ver.git
Set-Location DSH-MyGo.Ver
go build -o DSH-MyGo.exe ./cmd/dsh-mygo
go test ./tools/check-architecture ./internal/core/workspace
```

**从源码启动**　仓库不含 DSH 运行时。解压与当前版本匹配的[完整 ZIP](https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/tag/nightly)，在 PowerShell 中用 `$env:DSH_MYGO_RUNTIME = 'D:\MyGo\runtime'` 指向解压后的 `runtime` 目录，再运行 `.\DSH-MyGo.exe`。也可以用启动参数 `-runtime` 指定该目录。完整包自带 Node.js。自行指定 `-node` 或 `DSH_MYGO_NODE` 时，请遵循对应 DSH 版本的要求，`0.3.0-rc.4` 要求 `^24.22.3 || >=26.13.1`。

**测试原生插件**　需要 `dist/cli.js` 的测试依赖[原生插件编译器](tools/native-plugin-compiler/README.md)。首次在 `tools/native-plugin-compiler` 目录依次运行 `pnpm install` 和 `node build.mjs`，再回到仓库根目录运行相关测试。

| 想改哪里 | 从这里开始 |
| --- | --- |
| 消息、输入、Pocket、窗口 | [桌面装配](internal/app) · [会话与组件](internal/features) |
| DSH 连接与事件 | [Host 接入](internal/host/dsh) · [工作区状态](internal/core/workspace) |
| 插件与原生控件 | [插件架构](internal/plugins/README.md) · [MyGo 本地源码](third_party/mygo) |
| 版本与验收 | [更新日志](CHANGELOG.md) · [发布通道](ops/release-channels.md) · [本版验证记录](updates/2026-12-25-release.md) |

提交改动时，请附对应的复现用例或验证步骤。界面改动欢迎附浅色、深色和小窗口效果。

---

本项目使用 [MIT 许可证](LICENSE)。感谢 DeepSeek Harness 与 MyGo 的开发者。第三方组件及标识归各自权利方所有，平台标识仅用于识别来源。DSH-MyGo 为社区项目。
