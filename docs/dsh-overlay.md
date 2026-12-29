# MyGo DSH Overlay

MyGo 在 DSH 本体之上只做“桌面壳 + 原生桥接 + 运行时补丁”。本文件是这些改动的唯一清单；构建时由 `scripts/stage-runtime.ps1` 复制为内核根目录的 `MYGO-OVERLAY.md`。

- 当前基线为 DSH `0.3.0-rc.4`，锁定 Cordis `4.2.1` 和 pi-ai `1.10.0`。按 DSH 自身的依赖范围解析，已移除旧的 pi-ai 1.7.0 强制覆盖。
- 桥接回归覆盖 `0.2.1-rc.5`、`0.2.2-rc.5`、`0.2.3-alpha.3` 和 `0.3.0-rc.4`。新版要求 Node `^24.22.3 || >=26.13.1`。预发布版本的实测结果不改变发行通道。

## 维护规则

1. 每条必须写清：**原状**、**改动**、**原因与功能**。
2. 只在运行时升级、Profile/桥接契约变化时更新；平时不为了“同步文档”改本文件。
3. 升级 DSH 时先改“基线”，再按文件树逐项核对；没有变化的项不复制旧说明。
4. 不写密钥、令牌、本机绝对路径；凭证只写环境变量名或凭据引用。
5. `runtime/MYGO-OVERLAY.md` 是构建产物，不手改；源文件是本文件。
6. 本文件没有记录的 DSH 边界改动，视为未完成。
7. API key 只允许存在本机 `admin/.credentials.yaml`；仓库、runtime、发布包都不得包含 `.credentials.yaml`，`build-bundle.ps1` 会拒绝这种载荷。

## MyGo 内存优化插件

- **原状**　桌面端按用户设置向 Node 传递老生代堆大小，工作区后台启动期间的短期对象由 Node 自动分配。
- **改动**　MyGo 仅在启动时读取随附的 `mygo.memory` 插件声明和本机启停状态。启用后，统一工作区后台通过 MyGo 的 `internal/host/dsh` 启动适配器增加 `--max-semi-space-size=8`。老生代设置保持原值。若 Node 明确拒绝这一个选项，去掉它重试一次。插件关闭后重启应用恢复原参数。
- **原因与功能**　减少加载官方运行配置期间的内存峰值。文件搜索同时改为按可见位置生成结果行。插件不改写 DSH 安装包、Profile 或插件清单，不替换官方模块，不向插件脚本传递搜索内容。升级时可运行 `TestMemoryPluginNodeArguments` 和 `TestMemoryPluginStartupAndToggle` 验证两条启动路径。

## 兼容性结论

用 MyGo 的 `internal/host/dsh/bridge.mjs` 直接启动内核（headless，未启动窗口）验证：

| 内核 | 结果 |
|---|---|
| `0.2.1-rc.5` | `{"kind":"ready"}` |
| `0.2.2-rc.5` | `{"kind":"ready"}`；使用 `native_compat.mjs` 的 Session inspector 与账号 helper |
| `0.2.2-rc.5`（`npm install -g` 全局安装） | 项目运行时、管理运行时、账号 Platform 文档、运行时数据源四项真实内核测试全部通过；依赖嵌套在 `@deepseek-ai/dsh/node_modules` 下 |
| `0.2.3-alpha.3` | `{"kind":"ready"}`；额外复用官方已挂载的 `cliAccounts`，不再注册重名 Service |
| `0.3.0-rc.4` | 共享 Host 启动，官方聊天预设、模型、ZIP 导入、轨迹启停和 Windows 电脑操作工具注册通过 |

### 0.3 的接口和插件变动

- 旧版把 `nativeOpen` 放在会话控制器。新版在文件服务提供 `desktopFiles/open`，旧位置的值会令整个会话服务启动失败。MyGo 按安装包的 Remote 声明在本次启动层移动该设置，保留其余配置及文件服务中的显式设置，旧版可继续使用原配置。
- 模型列表和登录后默认模型初始化从 `session` 移至 `models`。适配器在调用前解析描述符，沿用旧入口的参数和返回结构。调用错误不会触发第二次写入。插件包列表现在支持可选的筛选参数。
- 原有四个固定预设改为按官方 Web 包清单的预设文件及顺序加载，保留显式禁用和自定义提供方。回退时若旧版缺少选中的聊天模式，新会话临时用可用默认值，原来的选择不变。
- 原先单独发布的聊天导入和电脑操作在 0.3 进入官方配置。MyGo 按实际安装版本补上导入、React 注册及电脑操作组，保留官方平台条件、开关和应用授权。只挂载导入需要的进程内连接，不启动 HTTP 监听。只有用户启用 LiveShare 访问端，才接入浏览器设备服务和已有监听地址。
- Windows 实时窗口预览依赖 DSH 的 `cuaEnabled`、`cuaPreviewPreference` 和 `agents`。MyGo 只在同一会话、同一轮次的 `cua/operation-submit` 与原生 `cua/operation-prepare` 匹配后，才把应用名和窗口标识交给当前对话。Windows DWM 负责合成窗口缩略图。关闭预览偏好、禁用电脑操作或断开连接都会释放缩略图。旧版缺少这些服务时跳过注册。
- 旧版导入使用 ZIP。新版也支持账号导入，常规设置按活动模块显示入口。登录且服务返回 `limits.account` 才显示账号选项，用户确认后使用官方账号导出路由，传工作区和客户端元数据。验证采用模拟响应，没有导出真实帐号资料。

单独收到 `ready` 无法判断账号、工具、历史分支和插件是否可用。下列兼容处理按实际能力和版本选择。

- `native_compat.mjs`：0.2.2 移除 `sessionController.inspect` 后，用 `createSessionInspector` 复刻读取；账号 helper 走 `./client-metadata` 导出。
- `native_connectors_cli.mjs`：0.2.3 自带 `cliAccounts`，检测到已挂载就复用，避免 `service "cliAccounts" has been registered`。
- `native_profile.mjs`：Profile 的 Host 包/子路径差异按实际安装检测，缺失项不阻断启动；包目录按内核自己的解析顺序查找，项目安装（扁平）和全局安装（嵌套）都能找到。

托管配置启动时由 DSH 先加载已安装的包并执行版本检查和官方迁移。MyGo 在同一段同步代码里迁移预设注册表，再用 DSH 解析用户层。若 Host 默认层、清单或上传配置发生写入，交给 DSH 完整重载。每次重启和插件热更新都从磁盘读取当前内容。没有跨次复用配置，也没有缓存官方解析器的依赖搜索结果。

### 桌面环境与会话预设

- 启动时，预设、注册表和上传配置的迁移过去各解析一次 `cordis.patch.yml`。现在 [native_profile.mjs](../internal/host/dsh/native_profile.mjs) 让三步共用本次启动的解析结果，每步仍重读原文。一旦内容变化就重新解析。热更新独立读取，DSH 仍按原顺序合并和校验。Windows 查找安装包时逐级检查清单状态，异常时回到原有检查，保持内嵌依赖优先级。
- 新会话首次发消息时，DSH 通常才会查询可用技能和插件包标识。现在仅在编辑器发起的 `session-create` 上附加 `warmDraft`，不附带输入内容。统一 Host 的 [native_draft.mjs](../internal/host/dsh/native_draft.mjs) 在创建后等 40 毫秒，当前仍为同一个本地会话和工作目录时，才用 DSH 的 `skills.snapshot` 读取技能目录。发送、打开会话、替换任务或退出会取消等待和可中止的扫描。DSH 负责缓存和失效，未完成或失败时发送走原流程。
- 仅为已核验的 `dsh-plugin-package-inventory-deepseek` 提前解析包标识，核对已安装模块和注册的 `prepare` 函数两项指纹。该优化依赖官方扩展注册表内部结构，接口或指纹不符即跳过。不会提前调用整个请求扩展注册表。实际请求仍由 DSH 按当时活动的插件和预设生成。核验用 `node --test internal/host/dsh/native_draft.test.mjs`，设置 `DSH_MYGO_RUNTIME_ROOT` 后会检查已验证版本上的实际插件。

- 过去原生配置只有 Office 输出目录，缺少官方 Office 技能和配套环境入口。现在由 DSH 的 `dsh-web-app` 清单提供 `skill-office`、`workspace-dependencies` 和交付文件说明。`dsh.go` 为托管 Host 查找 `DSH_PRIMARY_RUNTIME`，先看显式绝对路径，其次查运行时内和应用旁的 `runtime/primary-runtime`。显式空值关闭查找。`native_profile.mjs` 调用 SDK 校验源，失效时不提供加载工具，Office 技能改用已有 Python。
- 官方入口以 `desktop` 为条件。`native_profile_hosts.mjs` 只对已识别的条件适配 `native-desktop`，保留用户覆盖和官方源、目标目录表达式。首次调用 `load_workspace_dependencies` 才由 DSH 将环境准备到当前 DSH_HOME 下的 `dsh-runtimes/dsh-primary-runtime`。平时不启动额外的 Python、Node 或 pnpm 进程。升级时应核对条件表达式、实际工具定义以及首次调用前后的目录。
- 原生预设过去强制给提问工具增加超时参数。现在保留已安装的官方预设原文和用户覆盖，桥接仍处理阻塞和定时两种请求。推荐卡片过去只有兼容实现，缺少官方插件技能。现在由官方清单提供操作卡片、插件推荐和个性化页面推荐。`native_services.mjs` 仅在没有官方卡片项时加载旧实现，避免注册重复的技能和事件。`administration.mjs` 按当前会话的 Agent 请求推荐详情，Go 端省略空的可选卡片参数，以符合官方调用约定。

### 桌面启动与退出

- **启动时的安装包读取**。原来 DSH 加载插件和首次热更新核对会反复解析同一目录、读取同一份清单。Windows 统一 Host 用 [native_boot_cache.mjs](../internal/host/dsh/native_boot_cache.mjs) 只为已核对的 `dsh-app-boot/lib/index.js` 提供临时文件读取接口。仅在入口链接期间安装解析钩子，插件仍使用原生 `node:fs`。此举减少重复读盘，保留官方解析、监听和服务激活顺序。
  - DSH 逐个检查插件兼容性时，会通过默认导入重新读取 `dsh-app-boot/package.json`。这个入口的默认导入与具名导入现在共用同一次启动的清单内容，官方版本判断仍逐项执行。只有这份版本清单允许在包目录首次解析前主动核对路径。
  - [native_profile.mjs](../internal/host/dsh/native_profile.mjs) 连续检查会话查询、终端和客户端模块三个标记时共用一份 `cordis.patch.yml` 原文。需要补写旧配置时，写入前重读，后面的检查也会重新读取。后续配置解析和热更新独立运行。
  - 对照 0.2.2-rc.5、0.3.0-rc.4 的入口文件 SHA-256。文件指纹或路径不符、Node 无对应接口时走原始导入。升级后先测原路径，验证过新的文件和读取方式后才能扩展指纹列表。
  - Windows 原先用 `existsSync` 逐层探测依赖的 `package.json`。在上述范围内，对安装目录下的清单改用 `statSync` 跟随链接并即时查询，减少重复的文件系统调用。遇到异常交回原函数，找不到文件时不缓存结果。可用 `node --test internal/host/dsh/native_boot_cache.test.mjs` 检查安装、删除、链接替换和启动后还原。
  - 仅复用安装根下规范路径一致的顶层包目录和 UTF-8 清单。安装根和 @deepseek-ai 目录首次查询仍走原生解析，此后复用目录列表中的实际拼写。检查目录和文件标识、时间和大小，链接、别名和不确定的条目交回原始解析。进入扩展阶段前释放并恢复原生函数，超时保护为 120 秒。没有跨启动的缓存文件。见[启动对照](../benchmarks/2026-12-20/dsh-profile/README.md#windows-启动期间的重复读盘)。

- **Windows 启动预读**。本机统一 Host 在准备桥接文件前启动[后台预读](../internal/host/dsh/startup_read_ahead.go)。核对 SDK 包名和版本后，分别抽查最多四个脚本和四份包清单。两类合计至少两次成功读取各耗时 5 毫秒以上才触发。若只有清单慢，则只预读清单。否则按隔离采集的首次使用顺序预读脚本、清单和启动数据，跳过已抽查的文件。并发数按 Go 可用并行度限制在 4 至 16 之间。每份文件最多读 32 KiB，就绪、取消或超时 20 秒即停止调度。只读安装目录中的普通文件，读取失败直接跳过。DSH 仍自行解析、读取并执行插件。
  - 升级后可用 [collect-boot-hints.mjs](../tools/dsh-profile/collect-boot-hints.mjs) 对隔离的统一 Host 采集启动路径，参数依次为 SDK 根目录、配套运行环境和新的 JSON 文件路径。按顺序核对生成的 files 列表后再更新 `startup_hints.json`。版本不符时跳过预读。
  - 自动发现本机 Windows 运行环境时，[依赖检查](../internal/app/runtime_bundle.go) 每批最多读取八份官方包清单。一次扫描内共享顶层依赖的检查结果，各包独有的嵌套依赖仍按原路径检查。直接指定 SDK 的 Host 计时未包含此步骤。

- **编译缓存**。原来所有 Node Host 都使用私有磁盘编译缓存，首次启动要在握手前同步写入上千个文件。Windows 的统一桌面 Host 现在不设置 `NODE_COMPILE_CACHE`，也不继承外部缓存选项。已有文件原样保留。其他模式继续使用各自的私有缓存，在握手前刷新初始模块。实测依据见[桌面复测记录](../benchmarks/2026-12-20/dsh-profile/README.md#windows-编译缓存和退出复测)。
- **启动进度**。原来异步进度可能积压在输出队列中，父进程接收时刻难以区分各阶段。桥接在进入下一阶段前等待进度写出，`ready` 附带可选的 `startupMs`。Go 在 `adapter/startup.json` 中只保存约定阶段的累计毫秒数，旧桥接没有该字段也正常连接。相减可得两个时间点之间的耗时，例如 `history - plugins` 表示启动插件至检查会话服务完成，`ready - flush` 包含缓存刷新。原有 `elapsedMs` 仍包含 Go 准备和进程启动。
- **正常退出**。原来即使清理成功，超时定时器仍阻止 Node 自然退出。MyGo 现在清除已经结束的清理任务的定时器，等官方关闭流程完成后再让六秒保护定时器放行。若终端等资源仍占用事件循环，保护定时器照常工作。官方插件清理与进程的最长等待时间均未改变。

### 跨版本验证

在 Windows 上使用 Node 24，传入已安装且可信的 DSH 根目录。每个目录都应包含 `node_modules/@deepseek-ai/dsh`。

```powershell
node tools/dsh-profile/upgrade.mjs $baseline $candidate
node scripts/check-dsh-compat.mjs $baseline $candidate
node scripts/check-single-dsh.mjs $baseline $candidate
node scripts/check-single-dsh.mjs --round-trip $baseline $candidate
$env:DSH_MYGO_RUNTIME_ROOT = $candidate
node --test internal/host/dsh/native_profile_switch.test.mjs internal/host/dsh/native_profile_hosts_sdk.test.mjs internal/host/dsh/native_fork_reader.test.mjs
```

脚本输出 Remote 和客户端清单的新增、删除、变更，按相邻版本分别走 A → B → A 与 B → A → B。每组独立生成临时配置，逐次验证管理端账号读取、工作区插件、预设、模拟模型请求里的七个基础工具、真实分支及带回复历史重开。声明变化供人工审阅，行为断言失败会返回非零退出码。模拟模型仅监听本机回环地址，不使用个人凭据，不执行工具，也不覆盖所有第三方插件。

每轮会重开前面所有分支，核对各自独有的问题和模拟回复。标准预设的工具与同一内核的全新配置比较，新增工具列出供检查，缺失工具则失败。对安装官方 Team 独立包的 `0.2.1-rc.5`，另要求模型收到六个团队工具。将 `DSH_LEGACY` 和 `DSH_PREVIOUS` 分别指向 0.2.1 和 0.2.2 的根目录可运行 Team 回退测试。

单 Host 检查默认对每个版本使用全新配置。`--round-trip` 按参数顺序升级，随后原路回退，共用一份临时配置。每次退出前关闭官方轨迹插件，在下次启动后核对插件管理器、Host 活动状态和桌面端收到的模块列表，最后重新启用。DSH 0.3 及后续版本还检查聊天预设、聊天导入和 Windows 电脑操作工具注册。

测试脚本分阶段等待启动、账号或会话、桌面插件检查以及退出，每段最长 150 秒。只有完成当前阶段才能重置计时，普通事件不续期。单 Host 日志会列出各段耗时，进程正常退出后才报告通过。这些耗时包含测试操作，不能作为桌面启动时间。

`.github/workflows/dsh-compat.yml` 进入默认分支后每天对比 `0.2.1-rc.5`、`0.2.2-rc.5`、仓库锁定的内核和 npm latest，也可手动触发。若后两者相同，日志会标明该组仅测同版重启。检查不会发布或更换用户内核。

#### Team 工具的跨版本恢复

0.2.2 把 Team 移入基础包，加载配置时会移除 0.2.1 的独立包。MyGo 在托管配置清单中记录 `mygoTeamInBase`，下次载入提供旧独立包的内核时，在没有同名或自定义提供方的情况下将官方包放回基础包之后，并清除标记。用户的禁用覆盖仍在后面生效。没有这条迁移记录时，不推断用户曾经选择过独立包。

桥接不再阻塞 0.2.2/0.2.3；Provider 与密钥仍按本地配置单独处理。

## 文件树

```text
runtime/
  MYGO-OVERLAY.md
  package.json
  mygo-runtime.json
  node/
  node_modules/
    @deepseek-ai/dsh/                 # 上游，不改
admin/
  .credentials.yaml                   # 用户凭据，不进仓库
  profiles/native-desktop/
    cordis.patch.yml
    file-uploads.mjs
    interactions.mjs
    package.json
  adapter/
    bridge.mjs
    native_*.mjs
internal/host/dsh/                    # MyGo 侧的桥接源码
```

## runtime/

### `runtime/package.json`

- 原状：只声明 `@deepseek-ai/dsh`，pi-ai 由 DSH 传递依赖带入（0.2.3 为旧范围）。
- 改动：显式加入 `@earendil-works/pi-ai@1.7.0`，并用 `overrides` 固定同一版本。
- 原因与功能：DSH 的依赖范围会把 pi-ai 拉回旧版；旧版没有 Gemini `xhigh -> XHIGH` 映射，也会让星驰的 Responses 路径缺少新版能力。

### `runtime/node/`

- 原状：DSH 不携带 Node，依赖系统 Node。
- 改动：MyGo 打包 Node 24 与 npm。
- 原因与功能：用户无需预装 Node；安装包可自包含运行。

### `runtime/mygo-runtime.json`

- 原状：DSH 本身没有此文件。
- 改动：MyGo 生成元数据：`product`、`target`、`runtimeVersion`、Node 哈希、是否带 npm、构建时间。
- 原因与功能：安装器/更新器校验包是否完整，并让 MyGo 知道自己启动的是哪一版内核。

### `runtime/MYGO-OVERLAY.md`

- 原状：无。
- 改动：本文件的构建副本，固定放在 `@deepseek-ai/dsh` 同级。
- 原因与功能：让“这一版 MyGo 改了 DSH 什么”跟着内核走，升级/排障时先看它。

## admin/profiles/native-desktop/

### `cordis.patch.yml`

- 原状：官方 DSH Desktop 使用 `web`/`dsh-web-app` Profile，挂 Web 客户端、连接传输和 shell 工具。
- 改动：MyGo 使用 `native-desktop` Profile：
  - **插入** Host 服务与原生桥：`client-modules`、`workspace`、`native-session-stats`、`file-uploads`、`bridge-interactions`、`session-controller`、`settings-controller`、`account-controller`、`plugin-inventory`、`schedule`、`api-remotes`、`agent-preset-registry`、`cordis-host-runner`、`cordis-inspect-providers`、`subagent-model-selection-settings`，以及 `ui-theme`/`locale`/`ui-chat`/`ui-conversation`/`ui-settings`/`ui-settings-account` 的 Host 入口。
  - **禁用** Web/CLI 专用工具：`tool-bash`、`tool-pwsh`、`tool-jobs`、`tool-fs`、`tool-fs-search`、`skill-filesystem`、`tool-skill`、`command-goal`、`tool-goal`、`plan-mode`、`compaction-basic`、`command-compact`、`tool-result-pruner`、`tool-subagent*`、`workflow-ptc`、`tool-workflow`、`agent-instructions`、`tool-todo`、`tool-web`、`ui-agent-team`、`ui-plugin-market`。
  - **Session 搜索**：把 `session-query-sqlite` 的索引指到 MyGo 状态目录，并设为首次搜索时打开。
  - **DeepSeek 账号**：固定 `deepseek-account.desktopPlatform`。
  - **跨版服务**。原先只在首次生成配置时选择账号控制器、通知和 Cordis 检查服务，回退到旧内核可能缺注册或引用不存在的包。现在通过低优先级 `native-host-services` 补齐目标内核支持的缺项。启动覆盖层仅在服务 ID 与官方模块名都匹配时临时屏蔽缺失的导出。用户显式禁用、别名与自定义实现优先。
  - **本地 Provider**：本机 Profile 追加 Gemini 4 Hydrogen/Neon（`low/medium/high/xhigh`）与星驰 `gpt-6.1-sol`（`low/medium/high/xhigh/max`）；凭据只引用 `GEMINI_API_KEY` / `XINGCHI_API_KEY`，值在本机 `admin/.credentials.yaml`，不随 Profile 分发。
  - **Agent 预设注册项**随当前内核的基础包双向迁移。DSH 0.2.3 的基础包已有 `agent-preset-registry`，重复插入会导致配置编辑器读到空配置，无法保存 `selectedDefault`。MyGo 将该声明改为原位覆盖。切回没有该项的 0.2.2 时，单独的覆盖会失效，导致会话缺少预设工具。若没有其他插入项，MyGo 将原声明恢复为插入，保留显式禁用状态、注释、`!!js` 表达式和后续用户覆盖。首次迁移前备份原配置。
- 原因与功能：MyGo 的界面是 Go 原生渲染，不需要 DSH Web 客户端/HTTP 连接；Host 服务、Session、设置、终端和搜索仍复用 DSH 内核。Provider 是本地用户配置，不是内核补丁。

### `file-uploads.mjs`

- 原状：官方 Web 文件上传依赖 `connection` HTTP 路由和前端桥。
- 改动：MyGo 实现 `file-uploads` 插件，直接使用 `agents`/`attachments` 服务处理文件、流式上传和图片 receipt。
- 原因与功能：native Profile 不挂 `connection`，必须用内核已有服务保持同样的上传语义。

### `interactions.mjs`

- 原状：官方 Web 通过连接层收发审批/提问。
- 改动：MyGo 把 `approval/request`、`user-questions/request` 转到 `globalThis.__DSH_NATIVE_INTERACTIONS`。
- 原因与功能：让原生 Go UI 接管审批和提问，不依赖浏览器。

### `package.json`

- 原状：DSH Web App 的 Profile 清单。
- 改动：`dsh.profile.bundles` 为 `dsh-base`，并加入 agent-team/plugin-market 的实验 bundle（仅 Host 侧）。
- 原因与功能：复用 DSH 的 base 能力，同时不启动 Web 应用。

## admin/adapter/

### `bridge.mjs`

- 原状：DSH Web 使用 HTTP/连接层承载会话与事件。
- 改动：MyGo 用 stdio JSON-RPC 桥启动 `profile-boot.js`，转发请求、事件、审批、附件和 Session 操作。
- 原因与功能：让 Go 原生 UI 与 DSH 内核解耦；DSH 仍负责模型、工具、Session 和持久化。

#### 共享工作区只启动一个 DSH 进程

- 原状为工作区和管理端分别启动 DSH，各自加载服务和插件。
- MyGo 对托管工作区设置 `DSH_RUNTIME_UNIFIED=1`。同一份 DSH 处理工作区请求和 `admin-call`，按单次请求检查允许调用的服务，统一接收事件。独立适配器保留旧的角色限制。
- 这样可以省掉常驻的管理进程。账号、凭据和插件配置仍使用 `DSH_RUNTIME_MANAGEMENT_HOME`。隔离工作区保留独立的 `DSH_HOME` 和进程，切换时恢复该工作区的连接器状态。当前内核重启时管理连接随之重连。
- `check-single-dsh.mjs` 在临时目录内检查设置、账号、排程、跨角色拒绝、官方轨迹插件启停、模型收到的工具及分支。

#### 账号 Platform 文档可缺省

- 原状：`createNativePlatform` 抛错（例如取不到 `platformClientHeaders`）会作为未捕获异常结束整个管理运行时，设置页、插件页都报 `runtime exited before ready: EOF`。
- 改动：创建失败只记一行 `Native Platform:` 日志；`platform-prepare` / `platform-release` 此时返回 `platform/unavailable`，其余管理请求照常。
- 原因与功能：用量 / 充值页面只是账号的一项功能，缺它不该让整个设置不可用。

#### 包目录按内核的解析顺序查找

- 原状：桥接把官方包路径写死成 `<runtime>/node_modules/@deepseek-ai/<包>`，只适合项目安装的扁平布局。
- 改动：`native_profile.mjs` 的 `installedPackageDir` 从 `@deepseek-ai/dsh/package.json` 出发，按 Node 的 `node_modules` 查找顺序取第一个存在的包；`runtimeHas`、`officialModule`、`exportedModule`、`runtimePackage`、MCP 依赖加载都走它。
- 原因与功能：`npm install -g @deepseek-ai/dsh` 把依赖装在 `@deepseek-ai/dsh/node_modules` 下。旧写法在这种安装里找不到 `dsh-deepseek-account`，管理运行时启动即退出。现在取到的就是内核自己加载的那一份。

### `native_*.mjs`

- 原状：部分 Host 服务只存在于官方 Web 应用包中，runtime 不提供。
- 改动：MyGo 在桥内挂载 `native_services`、`native_connectors`、`native_actions`、`native_mcp`、`terminal_stream` 等适配器。
- 原因与功能：把官方 Web 提供的 Host 能力补齐给 native Profile；不修改 DSH 包本身。

## internal/host/dsh/

- 原状：无 MyGo 代码；DSH Desktop 由 Electron/Web UI 驱动。
- 改动：MyGo 的 Go Host 通过 `dsh.New` 启动内核，写入 `bridge.mjs` 与 `native_*.mjs`，并生成 `native-desktop` Profile。
- 原因与功能：这是 MyGo 与 DSH 的唯一集成层；DSH 升级时优先检查这里的 Cordis/JSON-RPC 契约。

### 内核查找（`internal/app/install.go`、`internal/host/dsh/dsh.go`）

- 原状：只找 exe 旁的 `runtime/` 和 `DSH-Tauri-data\dependencies\dsh-*`；都没有时把空路径交给 `dsh.New`，界面显示开发者错误 `RuntimeRoot must name the installed DSH project`。
- 改动：
  - 发布版优先用整包自带的 `runtime/`，不读旧版 npm 更新器记下的 `runtimeDir`。
  - 都没有时再找全局 npm 安装：`NPM_CONFIG_PREFIX`、用户 `.npmrc` 的 `prefix=`、`%APPDATA%\npm`、PATH 上的目录（跳过网络共享）。
  - `-runtime` 可以写成 `node_modules` 目录或 `@deepseek-ai/dsh` 包目录，`InstalledRuntimeRoot` 会换算回安装根目录。
  - 一个内核都没找到时不启动 Host，界面按当前语言提示下载完整 zip（含 `runtime` 文件夹）或 `npm install -g @deepseek-ai/dsh`。
- 原因与功能：用户常把 exe 单独拿出来运行（或在压缩包里直接双击），或者只装了全局 npm 版 DSH。

### `internal/host/dsh/native_compat.mjs`

- 原状：直接调用 `sessionController.inspect` 和包入口的账号 helper，只适用于 0.2.1。
- 改动：`createSessionInspector` 在方法缺失时改用 `sessionQuery.observeSession`；`loadAccountHelpers` 从 `dsh-deepseek-account/client-metadata` 取 `platformClientHeaders`，并补 `isRunningAccountTask`。
- 原因与功能：0.2.2 移除/移动了这些 API；桥接保持同一语义。

#### v4 历史分支的投递标记

- 原状为 0.2.2 的普通分支保留继承边界并省略父会话字段。0.2.1-rc.5 的读取器还要求父会话字段，因而把来自原会话的继承标记误报为损坏。
- `prepareForkReader` 在载入 DSH 前核对 0.2.1-rc.5 版本与已验证的读取器 SHA-256。只对这个模块的首次内存加载应用继承边界规则，随后注销 Node 加载钩子。未匹配的文件或缺少 `registerHooks` 的 Node 保持原行为。
- 仅允许已标记为 seeded 的会话在继承前缀中保留原投递身份，继续校验边界、当前会话的尾部和投递序号。安装目录、原始日志、消息身份和上传水位均不改写。

### `internal/host/dsh/native_connectors_cli.mjs`

- 原状：总是构造 MyGo 自己的 `NativeCLIAccounts extends Service`，并注册 `cliAccounts`。
- 改动：先读 `root.get('cliAccounts', false)`；已挂载且提供 `register` 时直接复用，否则才构造。
- 原因与功能：0.2.3 自带官方 `cliAccounts`；再注册会抛 `service "cliAccounts" has been registered`。复用后插件注册接口不变。

## scripts/

### `scripts/stage-runtime.ps1`

- 过去只复制运行时、Node、npm 和说明文件，Windows 包无法携带官方工作区环境。现在可传入 `-PrimaryRuntimeSource`，其次读取 `DSH_PRIMARY_RUNTIME` 或源目录的 `primary-runtime`。传入空字符串可明确跳过。缺少可选源仍能生成精简包。
- `scripts/stage-primary-runtime.ps1` 校验 Windows x64 清单、依赖和入口程序，拒绝文件系统链接。先在临时目录复制并复核，再与内核一起发布，避免失败时留下半个环境。`scripts/test-stage-runtime-atomic.ps1` 覆盖错误输入、重试和显式跳过。
- `docs/dsh-overlay.md` 仍随内核复制为 `runtime/MYGO-OVERLAY.md`，缺少说明时构建失败。

### `scripts/build-bundle.ps1` / `scripts/sign-release.ps1`

- 原状：只校验 `profile-boot.js`、`mygo-runtime.json` 和 Node。
- 改动：把 `MYGO-OVERLAY.md` 加入必需文件校验；`build-bundle.ps1` 拒绝含 `.credentials.yaml` 的载荷。
- 原因与功能：防止发布包漏掉内核旁的修改清单，也防止把本机 key 打进发布包。
