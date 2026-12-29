# Project guidance

## 前端改动必读 · MyGo Arc（弧）

所有修改用户可见界面或交互的智能体（含子任务）**动手前必须读完 [MyGo Arc 设计规范](docs/mygo-arc.md)**。这也适用于修 bug、调文案、补图标、改主题、拖放、键盘、动效和渲染性能。委派时传递此要求和桌面操作限制。只改逻辑但会改变用户看到的状态或反馈时同样适用。

1. **先确定场景。** 写代码前说清用户在做什么、第一眼需要知道什么、动作作用于谁、成功或失败后留下什么。找到所在界面已有组件、主题和同类测试，先复用。主会话沿用 DSH 约定，Pocket 与主会话共用内容语义，GenUI 遵守独立作用域。旧稿、宣传图和局部特例不能推翻规范。
2. **让关系可见。** 先用对齐、距离和字重分组。只在引用、附着、交接处用共用弧线连接对象。禁止给普通内容叠蓝框、玻璃卡片、重复说明或无意义的常驻动画。不能用提示文案掩盖错误的布局、状态或操作位置。
3. **保护用户正在做的事。** 保住草稿、选区、焦点和阅读位置。拖入草稿不能触发发送。排队、已送达和执行完成须有各自的事实依据。不能为视觉统一改变 DSH 的数据、权限、执行语义或插件契约。
4. **按规范验收再交付。** 先看静止画面，再走相关交互和失败路径。用真实长度文案检查常规与小窗口、明暗主题及适用的辅助功能。只用隔离的进程内或无窗口验证，禁止操控用户的鼠标、键盘、窗口或浏览器，禁止截取用户桌面。交付说明验证范围、结果和未覆盖项。误发、丢稿、状态失真或关键操作不可达时不得标记通过。纯文档修改遵循下方本地验证范围。

如与已有要求冲突，先按用户明确指示、无障碍需求和既有功能契约处理，说明取舍。不得为了让当前改动通过而自行放宽规范或删除回归断言。新增通用规则时同步维护 Arc 正文，无需为每个页面另写一套标准。

## Product attribution in promotional copy

- DSH owns the existing conversations, execution, traces, subagent and scheduled-task workflows, and DSH runtime/ecosystem capabilities.
- DSH-MyGo's work is the Go + MyGo Windows desktop UI, its DSH runtime integration, and desktop-specific integration such as window behavior and the tray (only claim details verified for the current build).
- Say both sides: identify the workflow as existing DSH capability, then describe the specific MyGo desktop implementation. Do not present those workflows or a single-window experience as newly invented by MyGo; do not invent a browser/terminal/file-manager pain point for DSH users.
- Do not solve misattribution by hiding MyGo's actual engineering. Explain what MyGo redraws, connects, or implements.

## Rules and what blocks them

| 规则 | 由什么拦住 |
| --- | --- |
| 不能把 DSH 的工作流（会话、轨迹、终端、文件、子智能体、定时任务）写成 MyGo 新增的能力，也不能编造 DSH 用户在多窗口间切换的痛点 | `node scripts/check-product-attribution.mjs`：3 条规则扫描 `promo/` 下的 `.html`、`.md`、`.mjs`、`.svg`，报文件与行号，任何命中即退出 1 |
| 检查器本身必须真的会报错 | `node scripts/test-product-attribution.mjs`：把这次犯过的原句放回去必须 exit 1，正确措辞必须 exit 0，新建文件和跨行/嵌套标签的 HTML 都要覆盖 |
| 改了文案就必须重新生成成图与落地页，不能只改源文件 | `node scripts/check-promo-exports.mjs`：`promo/exports.json` 记录每个产物的源文件哈希，源变了而产物没重做即退出 1；`node scripts/test-promo-exports.mjs` 验证它确实会失败 |
| 运行时 staging 失败不得留下可被误认作完整包的最终目录，修复输入后必须能重试 | `ops\check-green.cmd`：运行 `scripts/test-stage-runtime-atomic.ps1`，模拟晚期失败并验证清理与成功重试 |
| 卸载删除拥有文件前，必须拒绝安装目录链上的 junction / reparse point | `ops\check-green.cmd`：NSIS 可用时运行 `scripts/test-installer-directory.ps1`，包含真实 junction ancestor 用例；无 makensis 时明确跳过 |
| 开发构建完成前不得关闭旧窗口；失败或拒绝退出不得强杀，重复产物不得重启；GUI 启动后命令和日志管道必须返回 | `ops\check-green.cmd`：运行 `scripts/test-dev-loop.ps1`，用真实编译器与窗口验证 8 项行为，包括锁定 DLL、草稿/会话数据不变与过期 PID；隔离的先关窗口再构建负向对照已验证会失败 |
| 成功登录必须接上官方默认模型初始化；工作区尚未连接时保留请求，退出登录时取消 | `go test ./internal/app -run TestOfficialAccountSuccessfulLoginQueuesDefaultModelInitialization`；移除初始化调用已验证会失败 |
| 旧工作区迁到共享 home 必须补齐附件，旧迁移标记须可修复且不覆盖新会话；缺附件不得发布为成功导入 | `go test ./internal/importer` + `go test ./internal/app -run 'TestSharedHome\|TestPrepareSharedRuntimeHome'`：旧标记、已搬空 sessions、附件复制失败重试和现有历史保护 |
| 开发/Windows 构建及 dev 安装后的具体 exe 必须使用正常桌面完整性级别，不能继承工作区 Low 标签 | `Set-MyGoExecutableIntegrity` 接入构建与 dev 安装；`powershell -ExecutionPolicy Bypass -File scripts/test-executable-integrity.ps1` 用同一真实 exe 验证 Low 负向与 Medium 修复 |
| GenUI 对比必须包含官方完整 65 类型、原版 renderer 和可操作的 MyGo canvas；空白 canvas、截图替代或部分类型不得冒充通过 | `node tools/genui-compare/verify-browser.mjs` 检查 65 个唯一静态行、原版懒加载输出、真实 canvas 内部前景和动作；`node tools/genui-compare/verify-negative.mjs` 在真实浏览器注入 partial18 / screenshot / blank 三个旧回归，必须分别 exit 1 且命中对应原因 |
| MyGo 原生插件每个 runtime 只显示一个主入口；其 MyGo 自有设置只能在所属插件展开内容中出现；DSH 包（含 GenUI）不是 MyGo 内置，不得出现在 MyGo 插件区，且 GenUI 原生渲染只在连接的 Host 报告其活动 client-modules 图时启用 | `ops\check-green.cmd` 运行 `go test ./internal/app -run 'TestBundledPluginRendersSettingInsidePluginCard|TestMygoSectionListsOnlyLoadedNativePlugins|TestPluginManagementUnavailableIsNotInventedAsWritable|TestGenuiFenceWithoutActivePluginKeepsCodeBlock|TestGenuiPanelSkipsWhenPluginNotActive' -count=1`：真实加载与页面可访问树断言主入口唯一、设置归属、收起行为、无内置清单，以及插件未活动时围栏保持代码块且不发动作 |
| 没有持久化值和写入路径的设置开关必须禁用；插件名前缀不能推断 DSH profile 的启用或实验状态 | 同一项 `go test` 断言占位开关 Disabled、未选中，且 MyGo 命名空间不生成「实验性」状态 |
| 不能把 MyGo 自有 `plugins.features` 扩展称作 DSH 官方插件管理槽位 | 同一项 `go test` 经 bundled IR/runtime 实际加载并渲染，断言私有槽名不泄漏、设置只在 MyGo 插件主入口内出现 |
| 插件目录按 DSH Host、DSH Client、MyGo Core、MyGo Plugin 分层，兼容层、运行时与核心功能不得互相反向依赖 | `go test ./tools/check-architecture`；目录和共享契约见 `internal/plugins/README.md` |
| 合并、发版或影响面较大的改动做最终验收时，必须通过全仓检查 | `ops\check-green.cmd`：运行架构检查、build、runtime staging 重试测试、NSIS 可用时的 junction 守卫测试、归属检查及回归、宣传产物新鲜度及回归和更新报告检查；任一已启用检查失败即退出 1 |

## 桌面上的开发版与发行版

用户桌面有两个 MyGo 入口，开发和交付时必须区分：

- **`dev-mygo` 是开发版**，用于日常开发、更新和试用。当前快捷方式直接指向 `E:\mygo-desktop-dsh\.research\builds\dev.exe`；双击只启动已有程序，不会自动编译。日常开发改动默认以这个 dev 入口作为本地试用交付目标。
- **`DSH-MyGo` 是正式发行版**，是面向用户使用的版本。当前快捷方式指向 `E:\mygodsh\DSH-MyGo\DSH-MyGo.exe`；不要在日常开发中顺带覆盖它，只有明确要求发版或更新正式版时才走正式交付流程。
- 生成其他名字的临时 exe 只表示候选构建完成，不代表桌面 dev 版或正式版已经更新。交付时说明更新了哪个入口、是否已替换程序、是否已启动；如果只完成候选构建，要明确桌面入口仍是旧版。
- 更新 dev 版也要遵守用户当次的窗口要求；用户说不抢焦点、不重启或只构建时，不启动、不激活、不关闭现有窗口。

## 本地迭代的验证范围

这是本项目与用户约定的交付流程：

- 本地小改默认只做一次受影响目标的构建和直接相关的行为验证，通过后立即交付可试用版本。纯文档改动只审阅差异，不构建。
- 不默认运行 `go test ./...` 或 `ops\check-green.cmd`。全仓检查用于合并、发版或影响面较大的最终验收；不能挡住先交付本地可试用版本。
- 已通过的检查只有在相关代码再次改变、检查失败或出现新证据时才重跑。单项验证长时间无输出时先定位原因，不反复等待同一命令，不自动扩大到无关测试。
- 交付说明本次验证范围、结果和未覆盖项。本地小改不要求单独更新报告或配图；对外发布、阶段验收时再整理更新报告。

重新生成全部宣传产物（长页 + 海报 + GitHub 头图 + 封面 + 社交预览），并顺带记录 `promo/exports.json`：

```powershell
ops\export-promo.cmd
```

用这台机器的执行策略跑脚本时，`.ps1` 会被拦下；`ops\*.cmd` 已经带 `-ExecutionPolicy Bypass`，用它们，不要直接 `& scripts\*.ps1`。
