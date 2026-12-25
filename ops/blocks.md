## 编码规矩（吃过两次亏）

`.go` 文件一律 UTF-8（无 BOM）。**禁止**用 `Set-Content` / `Add-Content` / `Out-File` / `>` 重定向写源码文件：Windows PowerShell 5.1 会按 ANSI(GBK) 重新编码，把中文变成不可逆乱码。
**硬性入口**：任何写入 `E:\mygo-desktop-dsh` 下 `.go` / `.md` / `.mjs` / `.ps1` 的动作只允许走 `edit` / `write` 工具；脚本产出文件只能用 `[IO.File]::WriteAllText($path, $text, [Text.UTF8Encoding]::new($false))`。
**拦截器**：`.\ops\check-encoding.cmd` 扫描乱码特征（`鍧`/`锛`/`閾` 等）、非 UTF-8 字节、`.go` 的 BOM、UTF-16 源文件；红了就停，从 `.research/snapshots/` 恢复，不许用 PowerShell 再写一遍。
收工前必须分别通过 `.\ops\check-encoding.cmd` 和 `.\ops\check-green.cmd`；后者检查 Go 乱码特征、gofmt、架构边界与构建，不替代前者的完整编码检查。

## 铁律：插件接口只能超集，不能子集

官方插件用到的扩展面必须全部可承接；额外 MyGo 能力只许新增、不许改官方语义；表达不了的必须编译期报 `文件:行号`。详见 `.research/native-plugin/spec/00-overview.md`，超集审计在 `ops/plugin-api.md`。

## 红线规则

1. 结束本轮前必须跑 `.\ops\check-green.cmd`，输出 `GREEN build` 才允许停。
2. 确实要留中间态（改到一半、构建会红）：在 claims 里把任务标成 WIP，并立即结束本轮。
3. 只有绿了才能 `-Done`；`-Done` 之后构建红不再算你的责任。

## 同级 agent 协议

1. 先占地：`.\ops\claim.cmd -Block <块> -Owner <名字> -Task "<任务>"`
2. 只改自己块的文件；不碰 `dist\`、不碰别人块、不删 `.research/claims`、`.research/locks`
3. 自检 + 自构建到 `.research/builds/<agent>.exe`
4. 完工 `.\ops\claim.cmd -Block <块> -Owner <名字> -Done`
5. 共享资源（单实例 GUI、socket、监听端口、`dist\*.exe`）只能通过 `ops/build-lock.ps1` 使用；GUI 验收归 lead 持锁串行，经 lead 授权的 agent 可持锁自跑

查占用：`.\ops\claim.cmd -List`。进程异常退出留下的占用 30 分钟后视为过期可接管。

## 本轮结构迁移

2026-11-29：lead 负责跨块目录迁移、入口、资源与导入路径及验收；sessionstate、locale、trajectory 的抽取已交回 lead 集成。下表未带目录的 Go 文件相对 `internal/app/`；原根 `main.go` 的应用装配现为 `internal/app/app.go`，命令入口为 `cmd/dsh-mygo/main.go`。所有行为保持原有测试约束。

## 块与文件归属

| 块 | 官方中文名 | 文件（唯一 owner） |
|---|---|---|
| `shell` | 窗口与「应用菜单」 | `view.go` `official_titlestrip.go` `official_shell*.go` `official_tray.go` `official_window*.go` `app.go` `cmd/dsh-mygo/main.go` |
| `sidebar` | 「侧栏」与「工作区」 | `official_sidebar.go` `official_hover_card.go` `official_native_workspace*.go` `official_session_state*.go` |
| `conv-input` | 「对话」输入框 | `official_conversation.go` `official_composer_attachments.go` `official_hero.go` `official_input.go` `official_input_test.go` `official_trigger.go` `marquee.go` |
| `conv-stream` | 「对话」消息流与工具卡 | `transcript.go` `session_meta.go` `official_stream*.go` `official_read_block.go` `official_search_block.go` `official_web_block.go` `official_skill_row*.go` `official_tool_cards_test.go` `scripts/test-read-wrap-desktop.mjs` `official_turn_navigator.go` `official_workflow_run*.go` `presentation.go`（工作流事件挂载；共享后续操作由 lead 协调） |
| `conv-secret` | 凭据分段遮挡与消息气泡 | `official_secret_mask*.go` `richview.go` `scripts/test-skill-secret-desktop.mjs`（工具卡接入由 conv-stream 提供接口，lead 协调） |
| `conv-interactions` | 反馈/计划/交付/子会话 | `official_feedback.go` `official_plan.go` `official_deliverables.go` `official_subagent_nav.go` |
| `rightbar` | 右侧栏展示模式/宽度与集成、会话面板/后台任务 | `official_rightbar_layout*.go` `official_rightbar_presentation*.go` `official_rightbar_commands*.go`（sidebar-audit）；`official_session_panel*.go` `official_jobs_panel*.go`（lead；下列子块各自拥有文件） |
| `rightbar-dock` | 右侧栏标签拖拽/分栏/浮动 | `official_rightbar.go` `official_rightbar_state.go` `official_rightbar_dock*.go` `internal/features/rightbar/dockkit/restore*.go`（sidebar-audit；`official_rightbar.go` 与 `_state.go` 的跨块集成由 lead 执行） |
| `rightbar-persistence` | 右侧栏会话布局恢复 | `official_rightbar_persistence*.go`（sidebar-persist；需要的状态字段由 sidebar-dock 集成） |
| `rightbar-content` | 右侧栏浏览器与文档内容 | `official_browser_panel*.go` `official_document_preview*.go`（sidebar-content；文件树沿用 files-panel 块） |
| `rightbar-terminal` | 右侧栏原生终端界面 | `official_terminal_panel*.go`（terminal-audit；含 `official_terminal_recovery*.go`、`official_terminal_binding_test.go`、`official_terminal_connection.go`；传输沿用 runtime-terminal 块） |
| `mygo-terminal-input` | 终端人工输入与协议回复来源 | `third_party/mygo/plugins/terminal/**`（terminal-audit；人工手势来源区分，与 rightbar-terminal 协调） |
| `onboarding` | 「首次设置」引导 | `official_onboarding*.go` `official_welcome.go` `assets/onboarding/**` |
| `account` | 「账号与余额」 | `official_account.go` `official_account_notices.go` `official_locale.go` |
| `connector-ui` | 连接器账号界面 | `official_connector_account*.go`（插件标题及 shell 挂载点由 lead 集成） |
| `host-channels` | Host 交互通道接线 | `official_action_cards*.go` `official_file_actions*.go` `official_creation_cards*.go` `official_plugin_recommendations*.go` |
| `settings` | 「设置」 | `official_settings*.go` `official_model_picker.go` `official_locale.go`（与 account 协调）`packages/mygo-ui/sections.go` |
| `plugins` | 「插件」 | `official_plugins*.go` `official_commands*.go` |
| `schedule` | 「自动化任务」 | `official_schedule*.go` `official_team.go` |
| `theme` | 「外观」 | `official_theme.go` `host_display_application.go` `host_display_preferences.go` `host_display*_test.go` |
| `startup` | 「启动」 | `startup*.go` `app.go` `cmd/dsh-mygo/main.go` |
| `preview` | 「工作区文件」 | `presentation.go` `official_markdown.go` |
| `qa-harness` | 验收脚本 | `scripts/test-admin-desktop.mjs` `scripts/fixtures/**`（不含下列 residual 文件） |
| `qa-residual` | 四项残差验收 | `scripts/test-residual-desktop.mjs` `scripts/fixtures/residual-*.mjs`（GUI 由 lead 持锁执行） |
| `qa-sidebar` | 右栏未完成运行验收 | `scripts/test-sidebar-dock-desktop.mjs` 的普通流程/drag 与 `scripts/test-sidebar-dock-desktop.ps1` `scripts/capture-sidebar-window.ps1` `scripts/park-sidebar-acceptance-pointer.ps1` `internal/host/dsh/terminal_test.go`（lead；仅验收层，调用 qa-sidebar-focus 的前台工具；终端传输仍归 terminal-flow） |
| `qa-sidebar-focus` | 原生前台焦点验收 | `scripts/activate-sidebar-acceptance-window.ps1` 与 `scripts/test-sidebar-dock-desktop.mjs` 的 `activateWindow`/`restoreForeground` 定义及 capture 中的前台切换（并行 lead；其他流程/drag 归 qa-sidebar；GUI 持锁） |
| `runtime` | 「Host 运行时」公共注册/路由/传输 | `internal/host/dsh/**`，不含下列 runtime 服务块的文件 |
| `runtime-terminal` | 原生右栏终端 Host 适配 | `internal/host/dsh/terminal*.go` `internal/host/dsh/terminal_stream*.mjs` `official_terminal_connection.go` `scripts/test-terminal-desktop.mjs`（terminal-flow；本轮仅终端累计缓冲与必要 `administration.mjs`/`bridge.mjs` 保护；`official_terminal_connection.go` 归 terminal-audit，`terminal_stream_sdk.test.mjs` 与 GUI 脚本本轮归 conpty-runtime-review，其余终端传输仍冻结；GUI 执行归 lead，profile 由 lead 集成） |
| `runtime-status` | 官方会话已读状态服务 | `internal/host/dsh/native_status.mjs` `internal/host/dsh/native_status*.test.mjs` `internal/host/dsh/native_status*_test.go` |
| `runtime-connectors` | 官方连接器账号服务 | `internal/host/dsh/native_connectors*.mjs` `internal/host/dsh/native_connectors*_test.go` |
| `runtime-mcp` | 本体 MCP Host/管理/OAuth 服务 | `internal/host/dsh/native_mcp*.mjs` `internal/host/dsh/native_mcp*_test.go` |
| `runtime-actions` | 官方行动卡/推荐/创建服务 | `internal/host/dsh/native_actions*.mjs` `internal/host/dsh/native_actions*_test.go` |
| `runtime-platform` | 受控平台页服务 | `internal/host/dsh/native_platform*.mjs` `internal/host/dsh/native_platform*.go` |
| `platform-window` | 受控平台页 Go 宿主 | `official_platform*.go`（account/onboarding 调用点由 lead 协调） |
| `mygo-request-headers` | WebView 按源请求头扩展 | `third_party/mygo/request_headers*.go` `third_party/mygo/window.go`（仅新增 opt-in header 状态字段） `third_party/mygo/internal/platform/request_headers*.go` `third_party/mygo/internal/windows/webview.go` `third_party/mygo/internal/windows/webview_headers*.go` `third_party/mygo/internal/windows/window.go`（仅 header 字段） `third_party/mygo/internal/fake/fake.go`（仅 header 字段） `third_party/mygo/internal/fake/request_headers*.go` |
| `mygo-browser-startup` | 嵌入浏览器启动失败诊断 | `third_party/mygo/internal/windows/session.go`、`webview.go` 的控制器创建失败诊断日志（browser-audit；不改 COM 合约及请求头逻辑） |
| `workspace-core` | 「工作区」（内核） | `internal/core/workspace/**` |
| `slots` | 「插槽」 | `internal/plugins/shared/slots/**` |
| `np-compiler` | 原生插件转译器 | `tools/native-plugin-compiler/**` `tests/native-plugin/fixtures/**` |
| `np-runtime` | 原生插件运行时 | `internal/plugins/nativeplugin/**`（`ir.go`、`slotrender/` 除外）`internal/plugins/shared/slotsapi/**` `internal/ui/commandui/**` `internal/ui/contextmenus/**` |
| `np-primitives` | 原生插件组件映射 | `internal/plugins/shared/primitives/**` `assets/official/**` |
| `files-panel` | 「工作区文件」面板 | `official_files_page.go` `official_filetypes.go` `internal/features/sidebar/sidebarfiles/**` |
| `brand` | 品牌字标 | `official_brand.go` `assets/official/brand-wordmark*.svg` `assets/official/fish-logo.svg` |

未列出的文件默认归 lead。一个块同一时间只有一个 owner；跨块改动必须先改本文件再动手。

## 验证命令

- 构建/环境：`.\ops\agent-shell.cmd`，或 `powershell.exe -NoProfile -ExecutionPolicy Bypass -Command ". 'E:\mygo-desktop-dsh\ops\go-env.ps1'; go build ..."`
- 自构建：`.research\builds\<agent>.exe`（永不写 `dist\`）
- 规范构建 + 全量测试：`.\ops\build-lock.cmd -Resource build -Owner lead -Preset canonical-build`
- GUI 验收：`.\ops\build-lock.cmd -Resource gui -Owner lead -Preset gui-accept`
- 状态：`.\ops\build-lock.cmd -Status`；健康检查：`.\ops\check-green.cmd`
