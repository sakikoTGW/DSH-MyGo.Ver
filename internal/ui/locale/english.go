package locale

// BEGIN GENERATED OFFICIAL STRINGS
// Literal zh/en dictionary pairs; regenerate with locales-extract.mjs.
var officialEnglish = map[string]string{
	"附件上传中，请稍候":            "Attachments are uploading. Please wait.",
	"附件上传失败，请重试或删除后再发送":    "An attachment could not be uploaded. Retry or remove it before sending.",
	"平台服务尚未连接，请稍后重试。":      "The Platform service is not connected. Try again shortly.",
	"平台页面无法打开，请关闭后重试。":     "The Platform page could not be opened. Close it and try again.",
	"平台认证数据清理失败，请重启应用后重试。": "Platform authentication cleanup failed. Restart the app before trying again.",
	"关闭平台页面":               "Close platform page",
	"正在加载平台页面…":            "Loading Platform page…",
	"(未填写用途)":              "(no purpose given)",

	"/{command} 不接受附件，请先移除附件": "/{command} does not accept attachments; remove them first",

	"/{command} 匹配项": "/{command} matches",

	"/{command} 选项": "/{command} options",

	"API 协议": "API protocol",

	"API 参数值": "API value",

	"API 参数值会写入请求的推理强度字段（如 OpenAI 的 reasoning_effort），默认与档位名相同；如有不同，以模型提供商的 API 文档为准。Off 表示关闭思考，不需要填写参数值；配置中已写入的值会保留并发送。": "The API value is sent in the request's reasoning-effort field, such as OpenAI's reasoning_effort. It defaults to the level name; where the model provider's API documentation specifies a different value, follow it. Off turns reasoning off and needs no value; a value already written in the configuration is kept and sent.",

	"API 地址": "Base URL",

	"API 密钥": "API key",

	"API Key 已设置 · ••••••••": "API key set · ••••••••",

	"API 密钥已配置": "API key configured",

	"API 密钥无效": "API key is invalid",

	"API 密钥缺失": "API key missing",

	"Agent 使用终端和图片读取工具，并支持上下文压缩，适合测试和对比其基础表现。": "The agent uses a terminal and image reading, with context compaction. Useful for testing and comparing its basic performance.",

	"Agent 可选择的模型": "Models agents may choose",

	"Agent 循环": "Agent loop",

	"Agent 预设": "Agent presets",

	"Auto review 已拒绝": "Rejected by Auto review",

	"Auto review 未授权此次操作": "Auto review did not authorize this action",

	"Client 待激活": "Client ready to activate",

	"Cmd/Ctrl+Enter 插话发送全部排队消息": "Cmd/Ctrl+Enter steers all queued messages",

	"Cordis 审批": "Cordis approvals",

	"Cordis 插件": "Cordis plugins",

	"Cron 表达式": "Cron expression",

	"DSH 无法将已加载的插件与磁盘上的文件进行比较。": "DSH could not compare the loaded plugins with their files.",

	"DSH 本地构建": "DSH Local Build",

	"DSH 进程在本轮完成前退出（例如被强制结束、崩溃或关闭超时），重新启动后本轮已中止。未完成的工具调用结果未知。": "The DSH process exited before this turn finished (for example, it was killed, crashed, or timed out while shutting down), so the turn was closed when DSH restarted. Unfinished tool calls have unknown outcomes.",

	"DeepSeek Harness 会以本地文件夹作为工作区，通过调用各种工具，读写本机文件，完成搜索整理资料、制作文档表格、编写代码、排查问题等各种任务。": "DeepSeek Harness works in a local folder and uses tools to read and write files on your computer. It can help you research and organize information, create documents and spreadsheets, write code, troubleshoot issues, and more.",

	"DeepSeek Harness 执行任务时，会根据模型与工具使用的 token 量扣除额度。请提前添加额度，避免任务在执行过程中被迫中断。你的余额只会在 Agent 实际执行任务时消耗。": "DeepSeek Harness charges credits based on the tokens used by models and tools. Add credits in advance to keep your tasks running without interruption. Your balance is only used while the agent is working on a task.",

	"DeepSeek Harness 目前的 0.2 版本仍处于预览阶段，还有许多地方需要持续改进和打磨，希望听取广大开发者和用户的反馈建议。现在，新的桌面端面向广泛用户，开发者相关的进阶功能可在配置中开启使用。预计 DeepSeek Harness 的产品功能以及插件 API 都会继续快速迭代、持续演化，并逐渐趋于稳定。\n\n我们期待与全球用户和开发者一起，在开源、可复用、可组合的基础设施之上，共同探索智能上限。欢迎大家用 DeepSeek Harness 将想法变成现实，与社区一起丰富插件生态。": "DeepSeek Harness 0.2 is still in preview, and many areas need continued improvement and refinement. We welcome feedback and suggestions from all developers and users. The new desktop app now targets a broad range of users, while developer-related advanced features can be enabled in the settings. DeepSeek Harness’s product features and plugin APIs are expected to continue rapid iteration and evolution, and will gradually stabilize over time.\n\nWe look forward to exploring the limits of intelligence together with users and developers around the world, building on open-source, reusable, and composable infrastructure. We welcome everyone to bring their ideas to life with DeepSeek Harness and participate in the community to enrich the plugin ecosystem.",

	"DeepSeek 服务端搜索": "DeepSeek server-side search",

	"DeepSeek 账号": "DeepSeek Account",

	"Git 仓库": "Git repository",

	"HTML 文档预览": "HTML document preview",

	"Host 报告了一个错误": "The Host reported an error.",

	"Messages API 基础地址": "Messages API base URL",

	"Off 以外的档位都需要填写 API 参数值，且参数值不能为空字符串。": "Every level besides Off needs an API value, and no value can be empty.",

	"Office 文件或转换后的 PDF 超过预览大小上限，请缩小文件或调整预览配置。": "The Office file or converted PDF exceeds the preview size limit. Reduce the file size or adjust the preview configuration.",

	"Office 文档": "Office document",

	"Office 转换失败，未生成可用的 PDF。请检查该文件后重试。": "Office conversion did not produce a usable PDF. Check the file and try again.",

	"Office 转换超时，请重试。": "Office conversion timed out. Try again.",

	"Office 预览不可用。请在运行 DeepSeek Harness 的主机上启用文档预览服务。": "Office previews are unavailable. Enable the document preview service on the computer running DeepSeek Harness.",

	"Office 预览任务较多，请稍后重试。": "Office preview is busy. Try again shortly.",

	"PDF 渲染进程无法继续，请重试": "The PDF rendering process could not continue. Please retry.",

	"PDF 第 {page} 页": "PDF page {page}",

	"PDF 预览需要完整文件内容": "PDF preview requires the complete file contents.",

	"PTC 模式": "PTC mode",

	"Schema 不可用": "Schema unavailable",

	"Search / Fetch API 基础地址": "Search / Fetch API base URL",

	"Session ID 已复制": "Session ID copied",

	"Token 用量": "Token usage",

	"URL 已变化": "URL changed",

	"https://api.deepseek.com/anthropic（默认使用环境 DEEPSEEK_BASE_URL）": "https://api.deepseek.com/anthropic (Default to use DEEPSEEK_BASE_URL)",

	"npm 官方源": "Official npm registry",

	"skill 加载失败": "Skill load failed",

	"skill 加载已中止": "Skill load stopped",

	"{action}；右键点击可选择复制方式": "{action}; right-click for copy options",

	"{active} 进行中": "{active} in progress",

	"{answered}/{total} 已回答": "{answered}/{total} answered",

	"{app}（默认）": "{app} (default)",

	"{count} 个位置": "{count} locations",

	"{count} 个动态插件": "{count} dynamic plugins",

	"{count} 个团队任务": "{count} team tasks",

	"{count} 个定时任务": "{count} reminders",

	"{count} 个智能体": "{count} agents",

	"{count} 个检查提供方": "{count} inspect providers",

	"{count} 个终端": "{count} terminals",

	"{count} 个自动化任务": "{count} scheduled tasks",

	"{count} 分钟": "{count} min",

	"{count} 天": "{count} d",

	"{count} 小时": "{count} h",

	"{count} 已停用": "{count} off",

	"{count} 异常": "{count} failed",

	"{count} 条匹配": "{count} matches",

	"{count} 种字体": "Fonts: {count}",

	"{count} 秒": "{count} s",

	"{count} 运行中": "{count} running",

	"{count} 项已自定义": "{count} customized",

	"{count} 项未变化": "{count} unchanged",

	"{days}天": "{days}d",

	"{days}天{hours}小时": "{days}d {hours}h",

	"{days}天{hours}小时{minutes}分{seconds}秒": "{days}d {hours}h {minutes}m {seconds}s",

	"{day} 日": "Day {day}",

	"{done} 已完成": "{done} completed",

	"{done}/{total} 已完成": "{done}/{total} completed",

	"{first}并{second}": "{first} and {second}",

	"{from} 至 {to}": "{from}–{to}",

	"{from}至{to}": "{from}–{to}",

	"{hours} 点内每 {step} 分钟": "every {step} minutes during hours {hours}",

	"{hours} 点的每分钟": "every minute during hours {hours}",

	"{hours} 点的第 {minutes} 分钟": "at minute {minutes} of hours {hours}",

	"{hours}小时{minutes}分": "{hours}h {minutes}m",

	"{hours}小时{minutes}分{seconds}秒": "{hours}h {minutes}m {seconds}s",

	"{id}（未加载）": "{id} (not loaded)",

	"{label}，点击查看原图": "{label}, click to view original",

	"{location} 的快捷键配置内容损坏。请先备份并修复该配置，然后{reload}。": "Shortcut configuration in {location} is damaged. Back up and repair this configuration, then {reload}.",

	"{location} 的快捷键配置由更新版本创建。请升级 Harness 后重试。": "Shortcut configuration in {location} was created by a newer version. Upgrade Harness and try again.",

	"{milliseconds}毫秒": "{milliseconds}ms",

	"{m}月{d}日": "{m}/{d}",

	"{name} 加载失败：{message}": "{name} failed to load: {message}",

	"{name} 参数 JSON": "{name} parameters JSON",

	"{name} 已保存，但被更高优先级的配置覆盖，当前未生效": "{name} was saved, but a higher-priority configuration overrides it, so it is not in effect",

	"{name} 的版本": "Versions of {name}",

	"{name}功能预览": "{name} feature preview",

	"{name}（加载失败）": "{name} (failed to load)",

	"{name}（默认）": "{name} (default)",

	"{n} 条排队消息": "{n} queued messages",

	"{n}个月": "{n}mo",

	"{n}分钟": "{n}min",

	"{n}天": "{n}d",

	"{n}小时": "{n}h",

	"{n}年": "{n}y",

	"{pending} 待处理": "{pending} pending",

	"{plugin} 与 DSH {runtime} 不兼容（要求 {requirements}），运行它可能导致崩溃或数据丢失。": "{plugin} is incompatible with DSH {runtime} (requires {requirements}); running it may cause crashes or data loss.",

	"{previous} 不可用，正在改用 {registry} 重试（第 {index} 个源，共 {total} 个）": "{previous} could not serve the package; retrying through {registry} (registry {index} of {total})",

	"{seconds} 秒后继续工作": "Continuing in {seconds}s",

	"{seconds}秒": "{seconds}s",

	"{shown} 个路径": "{shown} paths",

	"{shown} 处匹配 · {files} 个文件": "{shown} matches · {files} files",

	"{slot} 渲染失败，已恢复默认界面：": "Rendering failed in {slot}; the default UI was restored:",

	"{slot} 渲染失败：": "Rendering failed in {slot}:",

	"{title}等": "{title}, etc.",

	"{turns} 轮 {steps} 步": "{turns} turns {steps} steps",

	"{t}前": "{t} ago",

	"{value} 毫秒": "{value} ms",

	"{value} 秒": "{value} s",

	"{value}{unit}一次": "Every {value} {unit}",

	"{value}{unit}后": "in {value} {unit}",

	"{width}x{height}px（由 {originalWidth}x{originalHeight}px 缩小），{bytes} 字节": "{width}x{height}px (downscaled from {originalWidth}x{originalHeight}px), {bytes} bytes",

	"{width}x{height}px，{bytes} 字节": "{width}x{height}px, {bytes} bytes",

	"{y}年{m}月{d}日": "{y}-{m}-{d}",

	"“{title}”仍有正在进行的工作。归档会先停止这些工作；之后可在侧栏筛选“全部对话（显示已归档）”中恢复会话，被停止的工作不会自动继续。": "“{title}” still has work in progress. Archiving stops it first; you can restore the session later from the “All conversations (show archived)” filter in the sidebar, and the stopped work will not resume on its own.",

	"… 其余 {count} 行": "… {count} more lines",

	"… 其余 {n} 行": "… {n} more lines",

	"……较早的输出已丢弃……": "… earlier output dropped …",

	"…还有 {count} 条": "… {count} more",

	"一": "Mon",

	"一条消息最多添加 {count} 张图片": "A message can include up to {count} images",

	"一次性": "one-shot",

	"一次性任务不支持后续消息，可在这里查看完整执行记录。": "One-shot tasks do not accept follow-ups; review the full execution record here.",

	"一次性子智能体记录": "One-shot subagent record",

	"三": "Wed",

	"上一题": "Previous question",

	"上下文压缩在完成前被中断。": "Compaction was interrupted before completion.",

	"上下文压缩失败": "Compaction failed",

	"上下文已压缩": "Context compacted",

	"上下文已用": "of context used",

	"上下文已用 {percent}": "{percent} of context used",

	"上下文注入": "Context injection",

	"上下文窗口": "Context window",

	"上下文窗口必须是正数，例如 131072、256K 或 1M。": "Context window must be a positive count, like 131072, 256K, or 1M.",

	"上个月": "Previous month",

	"上传中…": "Uploading…",

	"上传失败，点击重试": "Upload failed; click to retry",

	"上分栏": "Add top split",

	"上次尝试错误": "Last attempt error",

	"上次打开": "Previously opened",

	"下一步": "Next",

	"下个月": "Next month",

	"下分栏": "Add bottom split",

	"下次有新消息时": "On next message",

	"下次计划时间": "Next scheduled time",

	"下次计划时间：": "Next scheduled time: ",

	"下次运行": "Next run",

	"下载日志": "Export",

	"下载更新失败，请检查网络连接后重试。": "Could not download the update. Check your connection and try again.",

	"下载更新失败，请重试。": "Could not download the update. Please try again.",

	"下载的安装包校验失败": "The downloaded package failed its integrity check",

	"不兼容": "Incompatible",

	"不写入设置文件。留空表示保持当前密钥。": "Stored outside the settings file. Leave blank to keep the current key.",

	"不能在嵌入浏览器中打开 DSH 应用自身。": "The embedded browser cannot open the DSH application itself.",

	"与上次清单相比": "Changes since the previous list",

	"两侧内容相同": "Both sides hold the same lines",

	"中国大陆镜像源": "Mainland China mirror",

	"中断前状态": "Previous status",

	"中断智能体": "Interrupt agent",

	"临时计划预览已失效，请从仍在等待审批的卡片重新打开。": "This temporary plan preview has expired. Reopen it from the pending review card.",

	"主页": "Homepage",

	"事件序号": "Event sequence",

	"事件详情": "Event details",

	"二": "Tue",

	"二进制": "binary",

	"二进制文件，无法显示改动": "Binary file; changes cannot be shown",

	"五": "Fri",

	"交付失败": "Delivery failed",

	"交付文件": "Present files",

	"产品功能与交互": "Product features and interaction",

	"产生新记录时，超出范围的旧记录会自动清理。清理记录不影响任务继续运行。": "When a new record is saved, older records outside these limits are cleared automatically. Clearing records does not stop the task.",

	"仅一次": "Once",

	"仅允许主 Agent 创建子智能体": "Only the main Agent can create Subagents",

	"仅允许此版本": "Allow this version only",

	"仅可从已完成轮次的最后一条消息分支": "Available only on the last message of a completed turn",

	"仅可查看": "Read Only",

	"仅工具调用": "Tool call only",

	"仅影响会话内容的字号": "Only affects conversation content",

	"仅支持 PNG、JPG、WebP、GIF 格式的图片": "Only PNG, JPG, WebP, and GIF images are supported",

	"仅显示前 {n} 条结果，请缩小搜索范围。": "Showing the first {n} results. Narrow your search.",

	"仅显示已归档": "Archived only",

	"仅用户": "user-only",

	"仅运行中可插话发送": "Steering is available only while the agent is running",

	"从内置目录中选择 OpenAI、Anthropic、Kimi 等提供商，填入其 API 密钥即可使用。": "Pick OpenAI, Anthropic, Kimi, or another provider from the built-in catalog and enter its API key.",

	"从哪个 npm 源下载插件": "The npm registry the plugin is downloaded from",

	"仓库": "Repository",

	"代码": "Code",

	"代码与开发": "Coding & development",

	"代码块": "Code block",

	"代码字体": "Code font",

	"代码字号": "Code font size",

	"代码来源": "Code source",

	"以下包声明了安装脚本，pnpm 默认不运行。": "These packages have install scripts that pnpm did not run.",

	"以下是模型提供商的可用模型，勾选要添加的模型。": "These are the models this provider has available. Choose the ones to add.",

	"以小写字母开头的标识，在请求中唯一标识该提供商，并用于派生凭据名。": "Lowercase identifier, starting with a letter, that uniquely names this provider in requests and as its credential name.",

	"任务": "To-dos",

	"任务内容": "Task",

	"任务列表": "Task catalog",

	"任务在保存前已发生变化。当前显示已保存的规则，请重试": "This task changed before the update was saved. The row shows the saved rule; try again.",

	"任务将停止触发，并连同其已保存的任务运行记录一并删除。原会话及其消息仍然保留；已排队的消息不会被撤回。": "This stops the task from triggering and deletes it together with its saved delivery records. The original session and its messages remain; queued messages are not withdrawn.",

	"任务已不可用": "This task is no longer available.",

	"任务已不可用，可能已被删除": "Task unavailable. It may have been deleted.",

	"任务已停止": "Task stopped",

	"任务已删除": "Task deleted.",

	"任务已因退出 DeepSeek 登录而停止。": "Stopped because you signed out of DeepSeek.",

	"任务已结束": "Already finished",

	"任务清单为空": "The to-do list is empty",

	"任务状态": "Task status",

	"任务结果": "Task result",

	"任务详情": "Task details",

	"任务详情视图": "Task detail views",

	"任务运行记录": "Records",

	"优先使用已保存的凭据。此处显示的环境后备按以下顺序排列：{env}。来源依次为启动环境、$cwd/.env、$DSH_HOME/.env。": "Saved credentials are used first. Environment fallbacks shown here, in order: {env}. Sources are launch environment, $cwd/.env, then $DSH_HOME/.env.",

	"会一直等你回答": "Waiting until you answer",

	"会话": "Sessions",

	"会话“{name}”的操作": "Session actions for {name}",

	"会话不可用": "Session unavailable",

	"会话不可用，无法上传文件": "Session unavailable; files cannot be uploaded",

	"会话名称": "Session name",

	"会话层级": "Session hierarchy",

	"会话已归档，可": "Session archived. You can ",

	"会话插件": "Session plugins",

	"会话时间戳": "Session timestamps",

	"会话时间戳（运行中）": "Session timestamps (running)",

	"会话累计": "Session cumulative",

	"会话统计": "Session statistics",

	"会话面板": "Session panel",

	"作者": "Author",

	"你可以随时前往 设置 → 通用设置 中调整工作过程、性能与用量展示方式或开启代码工作工具。": "You can change how progress, performance, and usage are displayed, or enable Coding Tools, anytime in Settings → General.",

	"你希望": "What would you like",

	"你希望看到多少工作过程？": "How much detail would you like to see?",

	"使用「模型」页配置的 API Key，需要先配置。": "Uses the API key from the Models page; set one first.",

	"使用互补的 Queue／Steer 方式": "Use the complementary Queue / Steer action",

	"使用实际时长": "Use actual duration",

	"使用提供商默认值": "Uses the provider default",

	"使用等宽操作": "Use equal-width operations",

	"例如 dsh-plugin-whale-pet": "for example dsh-plugin-whale-pet",

	"保存修改": "Save changes",

	"保存前请至少选择一个模型。": "Select at least one model before saving.",

	"保存失败。原快捷键和当前草稿已保留，请重试。": "Could not save. Your previous shortcuts and current draft are preserved. Please retry.",

	"保存失败，请重试": "Could not save. Please try again.",

	"保存并继续": "Save and continue",

	"保存排队消息": "Save queued message",

	"保存目标": "Save goal",

	"保留 {retained} 条 · 省略 {omitted} 条": "{retained} kept · {omitted} omitted",

	"保留规则": "Retention rules",

	"信号": "Signal",

	"信号 {signal}": "signal {signal}",

	"信号已发送": "Signal delivered",

	"修改{command}快捷键": "Edit shortcut for {command}",

	"修改了文件": "Edited files",

	"修改代码、调试问题、运行命令和管理项目文件等": "Edit code, debug issues, run commands, manage project files, and more",

	"修改定时任务": "Update reminder",

	"停止": "Stop",

	"停止 Cordis 插件": "Stop Cordis Plugin",

	"停止任务 {label}": "Stop task {label}",

	"停止失败": "Stop failed",

	"停止并归档": "Stop and archive",

	"停止并归档此会话？": "Stop and archive this session?",

	"停止生成": "Stop generating",

	"停用失败：{reason}": "Could not disable: {reason}",

	"允许": "Allow",

	"允许 Agent 为子智能体选择模型": "Allow agents to choose models for Subagents",

	"允许一次": "Allow once",

	"允许后，脚本会以你的权限在本机运行，授权保存在当前 profile，之后不再询问。": "Once allowed, the scripts run here with your permissions, and the permission is saved in this profile.",

	"允许此插件的后续版本": "Allow future versions of this plugin",

	"允许这些脚本并重试": "Allow these scripts and retry",

	"充值": "Top up",

	"充值余额": "Topped-up balance",

	"全局唤起查看": "Open from anywhere",

	"全局已停用，由 Agent 预设按会话提供": "Disabled globally; agent presets provide it per session",

	"全局插件": "Global plugins",

	"全局面板": "Global panels",

	"全屏": "Fullscreen",

	"全选": "Select all",

	"全部": "All",

	"全部 {count} 个文件": "All {count} files",

	"全部对话（显示已归档）": "All conversations (show archived)",

	"六": "Sat",

	"共 {count} 个": "{count} total",

	"关联会话": "Linked session",

	"关联会话 {title}：打开原会话": "Linked session {title}: open original session",

	"关联会话：打开原会话": "Linked session: open original session",

	"关键细节": "Key details",

	"关闭": "Close",

	"关闭中": "Closing",

	"关闭删除确认": "Close deletion confirmation",

	"关闭原图预览": "Close original image preview",

	"关闭后，子智能体使用配置的默认模型或继承父 Agent 的模型；已选模型会保留。": "Subagents use configured defaults or inherit the parent agent's model. Saved model choices are retained.",

	"关闭图片预览": "Close image preview",

	"关闭字体详情": "Close font details",

	"关闭当前页面／窗口": "Close current page or window",

	"关闭快捷键": "Close keyboard shortcuts",

	"关闭思考": "Turns reasoning off",

	"关闭沙箱限制": "Disable sandbox restrictions",

	"关闭确认": "Close confirmation",

	"关闭终端": "Close terminal",

	"关闭自动刷新": "Disable auto refresh",

	"关闭自动换行": "Disable line wrap",

	"关闭菜单或顶层弹窗": "Close menu or top dialog",

	"关闭详情": "Close details",

	"其他": "Other",

	"其他会话": "Other sessions",

	"其他配置仍在使用这个组合包的组件，请先停用它们": "Other configuration still uses this bundle's components; switch them off first.",

	"其他预设中还有 {count} 个匹配：": "{count} more matches in other presets: ",

	"其余字段在 cordis.patch.yml 中，请直接编辑对应段。": "Other fields live in cordis.patch.yml; edit that section directly.",

	"内容": "Content",

	"内容已截断": "Content truncated",

	"内置插件": "Built-in plugins",

	"内置插件配置": "Built-in plugin settings",

	"再次点击确认停止": "Click again to confirm",

	"写入": "Write",

	"准备中": "Provisioning",

	"准备交付": "Preparing deliverables",

	"准备写入文件": "Preparing to write files",

	"准备加载技能": "Preparing to load a skill",

	"准备协调子智能体": "Preparing to coordinate subagents",

	"准备可用额度": "Add credits",

	"准备提问": "Preparing questions",

	"准备搜索代码": "Preparing to search code",

	"准备搜索网页": "Preparing to search the web",

	"准备更新计划": "Preparing to update the plan",

	"准备编辑文件": "Preparing to edit files",

	"准备访问网页": "Preparing to visit web pages",

	"准备读取图片": "Preparing to read images",

	"准备读取文件": "Preparing to read files",

	"准备调用 Cordis 工具": "Preparing a Cordis tool call",

	"准备调用工具": "Preparing tool calls",

	"准备运行代码": "Preparing to run code",

	"准备运行命令": "Preparing to run commands",

	"减小代码字号": "Decrease code font size",

	"减小分钟": "Decrease minute",

	"减小字号": "Decrease font size",

	"减小终端字号": "Decrease terminal font size",

	"减小间隔": "Decrease interval",

	"分叉会话": "Fork session",

	"分栏": "Split",

	"分组方式": "Group by",

	"切换为单栏对比": "Switch to unified view",

	"切换为左右对比": "Switch to split view",

	"切换到「对话」视图后可显示会话面板": "Switch to the Chat view to show the session panel",

	"切换子智能体：{title}": "Switch subagent: {title}",

	"切换插件市场，当前为 {market}": "Switch plugin market, currently {market}",

	"切换权限预设（沙箱模式与审批策略）": "Switch the permission preset (sandbox mode + approval policy)",

	"刚刚": "now",

	"创建一个 DSH 会话视图插件。": "Create a DSH conversation view plugin.",

	"创建一个带右侧栏入口的 DSH 插件。": "Create a DSH plugin with a right sidebar entry.",

	"创建一个带左侧栏入口的 DSH 插件。": "Create a DSH plugin with a left sidebar entry.",

	"创建中…": "Creating…",

	"创建于 {time}": "Created {time}",

	"创建你的插件": "Create your plugin",

	"创建团队任务": "Create team task",

	"创建子智能体": "Create subagent",

	"创建定时任务": "Create reminder",

	"创建提供商": "Create provider",

	"创建目标": "Create goal",

	"创建终端": "Open terminal",

	"创建队友": "Create teammate",

	"创造模式": "Creator mode",

	"初始系统提示词": "Initial System Prompt",

	"删除": "Delete",

	"删除 {provider}": "Delete {provider}",

	"删除 {provider} 会移除其配置和存储的 API 密钥。": "Deleting {provider} removes its configuration and stored API key.",

	"删除 {provider} 会移除其配置；其使用的凭证（如有）由其他位置管理，将会保留。": "Deleting {provider} removes its configuration. Any credential it uses is managed elsewhere and will be kept.",

	"删除 {provider}？": "Delete {provider}?",

	"删除任务": "Delete task",

	"删除失败：这条消息可能已经开始发送。": "Removal failed: this message may have already started sending.",

	"删除定时任务": "Delete reminder",

	"删除工作区": "Delete workspace",

	"删除排队消息": "Remove queued message",

	"删除提醒：{title}": "Delete reminder: {title}",

	"删除档位": "Delete level",

	"删除模型": "Delete model",

	"删除此任务？": "Delete this task?",

	"刷新以加载新版本": "Reload to load the new version",

	"刷新失败，请重试": "Refresh failed. Please try again.",

	"刷新当前页面": "Refresh current page",

	"刷新页面": "reload the page",

	"前后事件": "Surrounding events",

	"前往": "Go",

	"前往充值": "Add credits",

	"前往开放平台查看": "View on Platform",

	"前置任务": "Dependencies",

	"前进": "Forward",

	"办公与创作": "Office & creative work",

	"加载中": "Loading",

	"加载中…": "Loading…",

	"加载图片…": "Loading image…",

	"加载失败": "Failed to load",

	"加载并跳转到第 {turn} 轮": "Load and jump to turn {turn}",

	"加载技能": "Skill",

	"加载提供商目录失败": "Loading the provider directory failed",

	"加载更多": "Load more",

	"加载更早": "Load earlier",

	"加载更早的历史": "Load earlier history",

	"助手消息": "Assistant Message",

	"包不可用": "Package unavailable",

	"包元信息错误：{error}": "Package metadata error: {error}",

	"包名或地址": "Package name or address",

	"包含标准模式的所有能力，更适合批量调用工具，并对结果进行筛选、整理、去重、统计或汇总的任务。": "Includes all Standard mode capabilities. Better suited to tasks that call tools in batches and then filter, organize, deduplicate, count, or summarize the results.",

	"包含的组件": "Components",

	"包含非文本内容，暂不支持编辑": "Contains non-text content; editing is not supported yet",

	"包已不存在": "This package no longer exists",

	"单列表": "In one list",

	"单张图片不能超过 {size}": "Each image must be smaller than {size}",

	"单条命令允许运行多久，超时即终止。": "How long one command may run before it is terminated.",

	"单次": "Once",

	"单次任务只保存触发时刻，不保存时区；日期和时间按所选时区换算": "A one-time task stores only its target moment, not a time zone. The date and time are interpreted in the selected time zone.",

	"单次请求最多搜索次数": "Maximum searches per request",

	"单流输出上限（字节）": "Output cap per stream (bytes)",

	"单页内容超过 {limit} 上限，无法读取": "This page exceeds the {limit} limit and cannot be read.",

	"卸载": "Uninstall",

	"卸载 {name}": "Uninstall {name}",

	"卸载「{name}」？": "Uninstall \"{name}\"?",

	"卸载中": "Unloading",

	"卸载后它提供的功能会消失。": "What it provides goes away once it is uninstalled.",

	"卸载失败：{reason}": "Could not uninstall: {reason}",

	"历史加载失败：{message}（{code}）": "Failed to load history: {message} ({code})",

	"压缩 {seq}": "Compaction {seq}",

	"压缩 · {section}": "Compaction · {section}",

	"压缩以上对话内容": "Compact older conversation history",

	"压缩包": "Tarball",

	"压缩摘要不可用": "Compaction summary unavailable",

	"原会话已归档": "The original session is archived.",

	"原会话当前不可用": "The original session is unavailable.",

	"原因": "Reason",

	"原图": "Original image",

	"原图预览": "Original image preview",

	"原始 JSON": "Original JSON",

	"原始内容": "Raw",

	"原始输出": "Raw Output",

	"反馈保存失败": "Could not save feedback",

	"反馈分类": "Feedback category",

	"反馈状态加载失败": "Could not load feedback",

	"反馈详情": "Feedback details",

	"发消息或创建任务, / 调用指令, @ 文件或对话": "Message or run a task, / commands, @ files or sessions",

	"发现": "Discover",

	"发送中…": "Sending…",

	"发送关于当前会话的反馈": "Record feedback about this session",

	"发送消息": "Send message",

	"发送终端信号": "Signal terminal",

	"取代先前的快照": "Supersedes earlier snapshots",

	"取消": "Cancel",

	"取消全选": "Deselect all",

	"取消后台任务": "Cancel background job",

	"取消安装": "Cancel install",

	"取消安装并关闭": "Cancel install and close",

	"取消安装并返回编辑": "Cancel installation and return to editing",

	"取消换行": "Turn off line wrap",

	"取消标记": "Remove rating",

	"取消置顶失败，请稍后重试": "Unpin failed. Try again later.",

	"取消自动换行": "Do not wrap lines",

	"取消请求未得到确认；安装已进入收尾阶段，请等待结果。{reason}": "Cancellation was not confirmed. Installation is being applied; wait for its result. {reason}",

	"受阻": "Blocked",

	"受阻原因": "Blocker",

	"受阻的目标": "Blocked Goal",

	"另有 {count} 个任务": "{count} more",

	"另有 {count} 项，可在「查看」中读取": "{count} more items available in Inspect",

	"只在信任这些包时允许。": "Allow only packages you trust.",

	"只支持 HTTP 和 HTTPS 地址；本地文件请使用文档预览。": "Only HTTP and HTTPS addresses are supported; use Document Preview for local files.",

	"只显示前 {count} 行": "Showing the first {count} lines",

	"只有桌面端支持添加文件夹，浏览器里请添加单个文件": "Folders can only be added in the desktop app; add individual files in the browser",

	"只看结果，保持界面简洁明了": "See just the results in a clean, simple interface",

	"可开始": "Ready",

	"可更新": "Update available",

	"可用模型": "Available models",

	"可用状态": "Availability",

	"可继续": "continuable",

	"可能由于网络问题，无法读取全部插件": "Could not read all plugins, possibly due to a network problem",

	"可设置 Command+/、Command+,、Command+反斜杠、Control+反引号、Command+Option+按键或 Command+Shift+按键。也支持三个或四个不同修饰键的组合。浏览器或系统占用的组合可能无法送达页面。": "Use Command+/, Command+,, Command+Backslash, Control+Backquote, Command+Option+key, or Command+Shift+key. Combinations with three or four distinct modifiers are also supported. Browser or system shortcuts may not reach the page.",

	"可设置 Ctrl+/、Ctrl+,、Ctrl+Alt+按键或 Ctrl+Shift+按键。也支持三个或四个不同修饰键的组合。浏览器或系统占用的组合可能无法送达页面。": "Use Ctrl+/, Ctrl+,, Ctrl+Alt+key, or Ctrl+Shift+key. Combinations with three or four distinct modifiers are also supported. Browser or system shortcuts may not reach the page.",

	"右分栏": "Add right split",

	"同一主 Agent 下，所有递归层级同时存活的子智能体总数，主 Agent 不计入。达到上限时，新的启动请求会被拒绝。": "Total live Subagents under the same main Agent, across all recursion levels. The main Agent is excluded. New start requests are rejected when the limit is reached.",

	"同一步内最多同时运行多少个可并行的调用。": "Upper bound on parallel-safe calls running at once within one step.",

	"同意执行": "Approve",

	"后代会话": "Descendant sessions",

	"后台任务": "Background jobs",

	"后台任务状态更新": "Background task updated",

	"后端当前没有此安装任务。请检查插件列表后再尝试安装。": "The Host has no active installation with this request id. Check the plugin list before trying again.",

	"后退": "Back",

	"后面还有任务；下一页位置为 {cursor}": "More tasks available; next cursor is {cursor}",

	"向右滚动附件": "Scroll attachments right",

	"向左滚动附件": "Scroll attachments left",

	"向用户提出了问题": "Asked questions",

	"吞吐量": "Throughput",

	"否": "No",

	"启动智能体数": "Agents started",

	"启用 {name}": "Enable {name}",

	"启用于": "Enabled in",

	"启用失败：{reason}": "Could not enable: {reason}",

	"启用完全权限": "Enable Full access",

	"启用完全权限后，新会话将减少确认步骤，并且可以直接执行更多操作，包括敏感操作、文件修改或外部命令。仅建议在你信任后续任务时使用。": "Full access lets new sessions reduce confirmation steps and perform more actions directly, including sensitive operations, file changes, or external commands. Only use it when you trust subsequent tasks.",

	"启用完全权限后，智能体将减少确认步骤，并且可以直接执行更多操作，包括敏感操作、文件修改或外部命令。仅建议在你信任当前任务时使用。": "Full access reduces confirmation steps and lets the agent perform more actions directly, including sensitive operations, file changes, or external commands. Only use it when you trust the current task.",

	"启用新版 Web 搜索 API": "Use the new Web Search API",

	"启用组件 {name}": "Enable component {name}",

	"启用自动审查": "Enable Auto review",

	"周{weekday}": "{weekday}",

	"周一": "Mon",

	"周一至周五": "Monday to Friday",

	"周三": "Wed",

	"周二": "Tue",

	"周五": "Fri",

	"周六": "Sat",

	"周四": "Thu",

	"周日": "Sun",

	"命令参数": "Command arguments",

	"命令第 {n} 行": "Command line {n}",

	"命令超时（毫秒）": "Command timeout (ms)",

	"四": "Thu",

	"回到底部": "Back to bottom",

	"回答": "Answer",

	"回答先前等待中的问题": "Reply to earlier pending questions",

	"回答已发送；面板未能关闭。": "Reply sent; the panel could not close.",

	"回答未送达，工作已继续，请再提交一次。": "The answer did not arrive before work continued; submit it again.",

	"回答结束后": "On completion",

	"回答被截断，已有输出保留在对话中。发送“继续”可让模型接着输出。": "The reply was cut off; earlier output is preserved in the conversation. Send \"continue\" to let the model resume.",

	"回答：": "Answer: ",

	"回退": "Roll back",

	"图片 {index}": "Image {index}",

	"图片 ×{count}": "Images ×{count}",

	"图片分辨率过大，请压缩后重试": "Image resolution is too high; compress it and try again",

	"图片加载中…": "Loading image…",

	"图片加载失败，点击重试": "Image failed to load; click to retry",

	"图片发送失败（{reason}），请重新添加图片后再试": "Sending images failed ({reason}); re-add them and try again",

	"图片宽高不能超过 {size}px，请缩小后重试": "Image sides must be at most {size}px; downscale it and try again",

	"图片总大小超过 {size}，请移除部分图片": "Images exceed {size} in total; remove some and try again",

	"图片无法预览": "Image preview unavailable",

	"图片限制：最多 {count} 张，每张 {size}": "Image limit: up to {count} images, {size} each",

	"图片预览": "Image preview",

	"图片预览需要完整文件内容": "Image preview requires the complete file contents.",

	"图片预览：{name}": "Image preview: {name}",

	"图表": "charts",

	"在“{name}”中新建会话": "New session in {name}",

	"在以下日期": "On dates",

	"在会话工作区运行命令": "Run commands in the Session workspace",

	"在使用官方模型 API 时上传 Session Log": "Upload Session Log when using the official model API",

	"在侧边栏打开": "Open in sidebar",

	"在侧边栏打开 {label}": "Open {label} in sidebar",

	"在侧边栏打开 {name}": "Open {name} in sidebar",

	"在侧边栏打开整个文件": "Open the whole file in the sidebar",

	"在侧边栏打开计划": "Open plan in sidebar",

	"在侧边栏查看本轮改动": "Review this turn’s changes in the sidebar",

	"在侧边栏预览": "Preview in sidebar",

	"在侧边栏预览 {name}": "Preview {name} in sidebar",

	"在已安装中查看 {name}": "View {name} in Installed",

	"在新对话中分支": "Branch into a new conversation",

	"在本地打开": "Open locally",

	"在第几分钟": "At minute",

	"在系统浏览器中打开": "Open in system browser",

	"在这里配置官方插件，安装和管理其他插件。内置插件列表及运行状态可在「设置 → 内置插件」中查看": "Configure official plugins and install or manage other plugins here. View the built-in plugin list and runtime status in Settings → Built-in plugins.",

	"地址不能包含用户名或密码。": "Addresses cannot contain a username or password.",

	"块 #{index} {type}": "Block #{index} {type}",

	"填入各提供商的 API 密钥即可使用其模型。": "Enter your API keys to use models from the following providers.",

	"填入插件 npm 包名": "Enter the plugin's npm package name",

	"填入示例": "Use example",

	"填入示例 {example}": "Use the example {example}",

	"填写内网或私有 npm 源地址，以 http:// 或 https:// 开头。若为需要登录的源，请把凭据放在本机的 ~/.npmrc 里。": "Enter an internal or private npm registry address starting with http:// or https://. If it requires a login, store the credentials in ~/.npmrc on this machine.",

	"填写含 API 前缀的地址，例如 https://api.deepseek.com/anthropic/v1；程序追加 /messages，留空恢复默认。": "Include the API prefix, such as https://api.deepseek.com/anthropic/v1. The provider appends /messages. Leave blank to restore the default.",

	"填写含 API 前缀的地址，例如 https://api.deepseek.com/v1/tools；程序追加 /search 或 /fetch，留空恢复默认。": "Include the API prefix, such as https://api.deepseek.com/v1/tools. The provider appends /search or /fetch. Leave blank to restore the default.",

	"填写含 API 前缀的地址；留空时使用官方地址；程序追加 {path}": "Include the API prefix. Leave blank to use the official address. The provider appends {path}.",

	"填写详情以帮助我们改进体验，提交内容会包括当前对话的日志": "Add details to help us improve. Your submission will include the current conversation log.",

	"增大代码字号": "Increase code font size",

	"增大分钟": "Increase minute",

	"增大字号": "Increase font size",

	"增大终端字号": "Increase terminal font size",

	"增大间隔": "Increase interval",

	"处理代码、文件和资料，适合大多数任务。Agent 会按需使用检索、编辑和终端等工具。": "Work with code, files, and information. Suitable for most tasks, with search, editing, terminal commands, and other tools available as needed.",

	"处理失败": "Failed",

	"复制": "Copy",

	"复制 JSON": "Copy JSON",

	"复制 Session ID": "Copy Session ID",

	"复制代码": "Copy code",

	"复制值": "Copy value",

	"复制失败": "Copy failed",

	"复制失败，请重试": "Copy failed. Try again.",

	"复制属性路径": "Copy property path",

	"复制成功": "Copied",

	"复制格式化 JSON": "Copy pretty JSON",

	"复制登录链接": "Copy sign-in link",

	"复制紧凑 JSON": "Copy compact JSON",

	"复制输出": "Copy output",

	"外观": "Appearance",

	"外部任务": "External task",

	"失败": "Failed",

	"失败 {count}": "Failed {count}",

	"失败原因：": "Failure reason: ",

	"好的回答": "Good response",

	"如何使用": "How to use",

	"如果某个工具单独设置了最大递归深度，以该工具的设置为准。": "If a tool defines its own maximum recursion depth, that setting takes precedence.",

	"子任务状态更新": "Subtask status updated",

	"子工具": "SUBTOOL",

	"子工具调用": "Subtool calls",

	"子智能体会话": "Subagent sessions",

	"子智能体并行数量上限": "Subagent parallelism limit",

	"子智能体并行数量上限说明": "About the Subagent parallelism limit",

	"子智能体状态": "Subagent activity",

	"子项": "Sub",

	"字号大小": "Font size",

	"安全隐私与权限": "Security, privacy, and permissions",

	"安装": "Install",

	"安装 {name}": "Install {name}",

	"安装 {name} {version}": "Install {name} {version}",

	"安装、启用和配置插件": "Install, enable, and configure plugins",

	"安装「{name}」？": "Install \"{name}\"?",

	"安装位置：{dir}": "Installs into {dir}",

	"安装完成，没有新增依赖。": "Install finished with no new dependency.",

	"安装已进入收尾阶段，无法取消，可查看安装进度。": "Installation is being applied and cannot be cancelled. View installation progress.",

	"安装并重启": "Install and Restart",

	"安装插件": "Install plugin",

	"安装更新失败，请检查网络连接后重试。": "Could not install the update. Check your connection and try again.",

	"安装更新失败，请稍后重试。": "Could not install the update. Please try again later.",

	"安装源": "Registry",

	"安装状态尚未确认": "Installation status unconfirmed",

	"安装状态暂未确认，请查看安装任务了解详情。": "Installation status is unconfirmed. View the installation for details.",

	"安装第三方插件": "Install a third-party plugin",

	"安装超时": "The install timed out",

	"安装过程中出错，原因见安装详情": "Something went wrong during the install; the details say what",

	"完全展开": "Verbose",

	"完全权限": "Full access",

	"完成": "Done",

	"完整名称": "Module",

	"完整过程": "Full details",

	"定义失败": "Definition failed",

	"定义已中断": "Definition interrupted",

	"实时输出流中断：{error}": "live output stream interrupted: {error}",

	"实际时间": "Actual time",

	"实验性": "Experimental",

	"实验性插件": "Experimental plugins",

	"审批区域": "Approval area",

	"审批详情": "Approval details",

	"容量需为数字，可加 K 或 M 后缀。": "A capacity must be a number, optionally suffixed K or M.",

	"对话中网页链接的打开位置": "Choose where to open web links",

	"对话消息": "Messages",

	"导出": "export",

	"将当前会话内容导出为 ZIP": "Download this Session log as a ZIP archive",

	"将恢复当前平台的默认快捷键。你修改或移除的快捷键都会恢复，其他平台不受影响。": "Restore the default shortcuts for this platform. All modified or removed shortcuts will be restored. Other platforms are unaffected.",

	"将把“{name}”从工作区列表中移除。文件夹与会话记录会保留，其会话将显示在“未分组”下。": "This removes “{name}” from the workspace list. The folder and session logs will be kept. Its sessions will appear under Ungrouped.",

	"将被停止的工作": "Work that will be stopped",

	"尚未登录": "Not signed in",

	"尚未确认安装已停止，请重试取消或等待安装结果。{reason}": "Installation has not been confirmed stopped. Retry cancellation or wait for the installation result. {reason}",

	"尚未配置 API 密钥": "No API key is configured yet.",

	"密钥保存在本机凭据存储中，也可以由环境变量提供。": "Keys are stored in this machine's credential store, or supplied by environment variables.",

	"就绪": "Ready",

	"展开": "Expand",

	"展开 {label} 的下级子智能体": "Expand {label} descendants",

	"展开 {label} 的实时输出": "Show live output of {label}",

	"展开全部 {count} 个交付文件": "Show all {count} delivered files",

	"展开全部 {count} 个改动文件": "Show all {count} changed files",

	"展开其余 {count} 行": "Expand {count} more lines",

	"展开其余 {count} 行差异": "Expand {count} more diff lines",

	"展开其余 {count} 行结果": "Expand {count} more result lines",

	"展开其余 {n} 个会话": "Show {n} more sessions",

	"展开其余 {n} 行": "Show {n} more lines",

	"展开其余 {n} 行输出": "Expand the remaining {n} output lines",

	"展开所有调用": "Expand calls",

	"展开所有轮次": "Expand turns",

	"展开被折叠的 {n} 行输出": "Expand {n} collapsed output lines",

	"展开问题卡片": "Expand the question card",

	"展开问题详情": "Open question details",

	"展开／收起右侧栏": "Toggle right sidebar",

	"展开／收起左侧栏": "Toggle left sidebar",

	"属性": "Props",

	"工作区“{name}”的操作": "Workspace actions for {name}",

	"工作区内修改": "Workspace Write",

	"工作区名称": "Workspace name",

	"工作区文件": "Workspace files",

	"工作步骤展示": "Work details",

	"工作步骤收起时机": "When to Collapse Work Details",

	"工作流脚本": "Workflow script",

	"工作目录": "Working folder",

	"工具 {toolName} 请求越权执行": "Tool {toolName} requests privileged execution",

	"工具定义": "Tool definitions",

	"工具未执行。原因：{reason}": "Tool was not executed. Reason: {reason}",

	"工具调用用时": "Tool time",

	"左分栏": "Add left split",

	"左右对比": "Split view",

	"差异": "Diff",

	"已中断 {count}": "Interrupted {count}",

	"已交付": "Delivered",

	"已保存 {provider}。": "Saved {provider}.",

	"已保存但当前不可用": "Saved but currently unavailable",

	"已保存的任务运行记录": "Saved delivery record",

	"已修改": "Modified",

	"已停止":  "Stopped",
	"显示凭据": "Show credential",
	"隐藏凭据": "Hide credential",

	"已停止并归档，可": "Session stopped and archived. You can ",

	"已停用": "Disabled",

	"已允许运行安装脚本：{names}": "Install scripts allowed for {names}",

	"已入队": "Queued",

	"已写入文件": "Wrote files",

	"已删除": "Deleted",

	"已到期，等待会话恢复": "Overdue, awaiting session resume",

	"已协调子智能体": "Coordinated subagents",

	"已压缩 {items} 条历史记录（约 {tokens} tokens）": "Compacted {items} history items (~{tokens} tokens)",

	"已取消 {count}": "Cancelled {count}",

	"已取消安装，插件未启用，下载的文件可能保留": "Installation cancelled; the plugin is not enabled, and downloaded files may remain",

	"已启动": "Started",

	"已启用": "Enabled",

	"已回答": "Answered",

	"已复制": "Copied",

	"已失败": "failed",

	"已存在名为“{name}”的工作区。": "A workspace named “{name}” already exists.",

	"已安装": "Installed",

	"已安装插件": "Installed plugins",

	"已安装的插件包解析到了另一个目录，或者更改替换了 DSH 安装自带的包。从其他位置安装前请先卸载。": "An installed package now resolves to another directory, or the change replaces a package the DSH installation provides. Uninstall a package before installing it from another location.",

	"已安装，请重启 DSH 加载它。{reason}": "Installed; restart DSH to load it. {reason}",

	"已完成 {count}": "Completed {count}",

	"已完成分析": "Analysis completed",

	"已完成，用时 ": "Completed in ",

	"已开启": "Enabled",

	"已归档": "Archived",

	"已归档对话暂时无法查看，请取消归档后查看": "Archived sessions cannot be opened. Unarchive it to view.",

	"已思考": "Thought for a while",

	"已恢复默认快捷键": "Default shortcuts restored",

	"已接收": "Accepted",

	"已搜索代码": "Searched code",

	"已搜索网页": "Searched the web",

	"已收起的{kind}概述，{summary}": "Collapsed {kind} summary, {summary}",

	"已新增": "added",

	"已暂停": "Paused",

	"已暂停 · 剩余 {seconds} 秒": "Paused · {seconds}s remaining",

	"已更新": "updated",

	"已有提供商使用了这个 ID。": "A provider already uses this ID.",

	"已有更新": "Newer run available",

	"已有更新的运行卡片，请查看下方": "A newer run card is available below",

	"已核对最新配置": "I have reviewed the latest configuration",

	"已检测到环境变量": "Env var detected.",

	"已检测到环境变量（{hint}）": "Env var detected. ({hint})",

	"已添加工具：{name}": "Tool added: {name}",

	"已添加的索引源": "Added index sources",

	"已添加过这个索引源": "This index source is already added.",

	"已登录": "Signed in",

	"已登录 DeepSeek": "Signed in to DeepSeek",

	"已登录的 DeepSeek 账号": "Signed-in DeepSeek account",

	"已移除工具：{name}": "Tool removed: {name}",

	"已结束 {count}": "Finished {count}",

	"已结束的任务为只读，无法修改时间": "Inactive tasks are read-only. Their timing cannot be edited.",

	"已编辑 {count} 个文件": "Edited {count} files",

	"已编辑 {name}": "Edited {name}",

	"已置顶": "Pinned",

	"已自定义模型目录": "Customized model catalog",

	"已被 {fields} 覆盖": "Overridden by {fields}",

	"已被「{commands}」占用": "Already used by “{commands}”",

	"已覆盖": "Overridden",

	"已访问网页": "Visited web pages",

	"已请求中断": "Interrupt requested",

	"已请求取消": "Cancellation requested",

	"已请求在文件管理器中显示": "Requested display in file manager",

	"已请求打开": "Open requested",

	"已请求打开所在文件夹": "Requested opening containing folder",

	"已读取图片": "Read images",

	"已读取文件": "Read files",

	"已调用 {name}": "Invoked {name}",

	"已调用工具": "Called tools",

	"已豁免": "Exempted",

	"已跳过": "Skipped",

	"已载入": "loaded",

	"已达两格上限": "Two panes is the limit",

	"已达到结果上限，可缩小搜索范围": "Result limit reached; narrow the search for more",

	"已达到轮次上限": "Round limit reached",

	"已达到输出 token 上限": "Output token limit reached",

	"已运行 {duration}": "Running for {duration}",

	"已退出": "Exited",

	"已逾期 {value}{unit}": "{value} {unit} overdue",

	"已配置密钥。": "A key is configured.",

	"已重试模型请求": "Retried model request",

	"帮你做什么？": "to help with?",

	"帮助": "Help",

	"帮助内容": "Guide sections",

	"帮助改进 DeepSeek 模型与产品": "Help improve DeepSeek models and products.",

	"平台": "Platform",

	"并行工具调用数": "Parallel tool calls",

	"应用内侧边栏": "In-App Sidebar",

	"应用操作": "Application",

	"开启后，Agent 可以从下方授权模型中，为每个子智能体选择提供方、模型和推理强度。仅影响新会话。": "When enabled, agents can choose a provider, model, and reasoning effort for each Subagent from the authorized models below. Applies only to new sessions.",

	"开启后，Agent 可以从下方授权模型中，为每个子智能体选择提供方、模型和推理强度。修改会立即对所有会话生效。": "When enabled, agents can choose a provider, model, and reasoning effort for each Subagent from the authorized models below. Changes apply immediately to every session.",

	"开启后，显示轨迹、本轮代码差异，可选择完整的 Agent 预设切换": "Shows trajectory, code diffs, and all Agent presets",

	"开启自动刷新": "Enable auto refresh",

	"开启自动换行": "Enable line wrap",

	"开始": "Start",

	"开始于 {time}": "Started {time}",

	"开始使用": "Get started",

	"开始时间": "Started",

	"开始设置": "Get started",

	"异常": "Problem",

	"引用会话 · {labels}": "Referenced session · {labels}",

	"引用来源": "Source events",

	"当前 DSH 对应来源": "Source for this DSH",

	"当前 DSH 对应版本": "Version for this DSH",

	"当前 profile 的 patch 无法唯一定位这一项": "The profile patch cannot address this one uniquely.",

	"当前不可用": "Currently unavailable",

	"当前会话": "This session",

	"当前会话已被占用，可能是其他正在运行的 DSH 导致的（如其他 dsh web、桌面端），请退出其他正在运行的 DSH 后重试。": "This session is already in use, possibly by another running DSH instance (such as dsh web or the desktop app). Quit other running DSH instances and try again.",

	"当前会话没有已结束的轮次": "This session has no completed turn",

	"当前使用默认键位。": "Default bindings are active.",

	"当前包": "Current package",

	"当前工作区或本地应用不可用": "Current workspace or local application unavailable",

	"当前部署没有提供模型提供商。": "This deployment offers no model providers.",

	"当前已安装": "Installed",

	"当前无可用余额": "No balance available",

	"当前无法提交，请稍候再试。": "Cannot submit right now; try again in a moment.",

	"当前无法添加文件或图片": "Files and images cannot be added right now",

	"当前有进程正在执行中，点击“退出登录”，将会打断进程，是否即刻退出登录？": "Tasks are currently running. Signing out will interrupt them. Sign out now?",

	"当前未登录 DeepSeek Harness 账号": "You are not signed in to DeepSeek Harness",

	"当前未运行": "not running",

	"当前模型不支持图片，请切换支持图片的模型": "The current model does not support images; switch to a model that does",

	"当前模型暂不可用，请登录后再试": "Model unavailable. Please sign in and try again.",

	"当前模型未提供推理等级。": "This model provides no reasoning effort levels.",

	"当前没有模型提供方公布模型。": "No model provider currently advertises a model.",

	"当前版本": "Current version",

	"当前版本：{version}": "Current version: {version}",

	"当前环境无法保存索引源": "Index sources cannot be saved here.",

	"当前目标进行中。可输入 edit 修改 / pause 暂停 / resume 继续 / clear 清除": "goal active — edit / pause / resume / clear",

	"当前继续使用上次读取成功的键位。": "The last successfully read bindings remain active.",

	"当前网站本地存储中的 dsh.keybindings.v1": "this site’s localStorage entry dsh.keybindings.v1",

	"当前请求的额度已用尽": "Request quota exhausted.",

	"当前部署的设置文档为只读。": "The settings document is read-only in this deployment.",

	"当前配置未提供创造模式": "Creator mode is not included in this configuration",

	"当前页面不支持刷新": "This page cannot be refreshed",

	"当前预览不支持此工作簿中的{features}。请使用系统应用打开，以获得完整体验。": "This preview does not support {features} in this workbook. Open it in a system application for the full experience.",

	"当前：{packageId}": "Current: {packageId}",

	"形状": "shapes",

	"待允许的安装脚本列表已变化，请重新安装以刷新": "The pending script approvals changed; install again to refresh them.",

	"待切换：{packageId}": "Next: {packageId}",

	"待发送图片": "Pending images",

	"待发送文件": "Pending files",

	"待发送附件": "Pending attachments",

	"待回答": "Answer",

	"待处理": "Pending",

	"待完成事项": "Remaining work",

	"待激活": "Ready",

	"待运行的包": "Next package",

	"快捷键": "Keyboard shortcuts",

	"快捷键尚未准备好，请稍后重试。": "Shortcuts are not ready. Please try again.",

	"快捷键速查": "Open keyboard shortcuts",

	"快捷键配置或可用命令已更新。请核对最新键位后再保存。": "Shortcut configuration or available commands changed. Review the latest bindings before saving.",

	"性能与用量": "Performance & usage",

	"总时长": "Total duration",

	"总活跃耗时：{duration}": "Total active duration: {duration}",

	"总计 {duration}": "Total {duration}",

	"恢复全部默认": "Restore all defaults",

	"恢复全部默认快捷键？": "Restore all default shortcuts?",

	"恢复沙箱限制": "Restore sandbox restrictions",

	"恢复目标": "Resume goal",

	"恢复终端失败：{message}": "Terminal recovery failed: {message}",

	"恢复页面": "Restore page",

	"恢复默认失败。原快捷键已保留，请重试。": "Could not restore defaults. Your shortcuts are unchanged. Please retry.",

	"恢复默认模型": "Restore defaults",

	"意见反馈":      "Feedback",
	"开启智能体团队协作": "Enable agent teamwork",

	"无法读取提供方列表，此菜单可能不完整": "Couldn't load the provider list, so this menu may be incomplete.",

	"未配置密钥。": "No key is configured.",

	"本机直接获取": "Direct fetch",

	"每次 Messages 请求允许的服务端搜索次数上限，须为正整数，默认 5": "Maximum server-side searches per Messages request: a positive integer, default 5.",

	"每次搜索返回的结果条数，1–50，默认 10。": "Results returned per search: 1 to 50, default 10.",

	"网页搜索与获取": "Web search and fetch",

	"网页搜索与获取指南": "Search & Fetch guide",

	"网页搜索提供方": "Web search provider",

	"网页获取提供方": "Web fetch provider",

	"自动": "Automatic",

	"自动选择": "Automatic",

	"计费方式": "Billing",

	"请在该插件自己的设置中配置": "Configure this provider in its own plugin settings.",

	"请填正整数；留空表示使用默认值": "Enter a positive integer, or leave blank to use the default.",

	"账号模型发起的请求使用已登录账号；其他请求使用此 API Key（{ref}），默认与「模型」页共用": "Uses the signed-in account on account-model requests; otherwise uses this API key ({ref}), shared with Models by default.",

	"跟随当前会话的 DeepSeek 账号或 API Key；会话用其他模型时，优先用 API Key，没有则用已登录账号。": "Follows the conversation's DeepSeek account or API key; with other models, uses the API key first, then the signed-in account.",

	"跟随当前会话的模型：DeepSeek 模型使用 DeepSeek 服务端搜索，搜索不按次收费；其他模型使用 DeepSeek Search API。": "Follows the conversation's model: DeepSeek models use DeepSeek server-side search, which has no per-search charge; other models use DeepSeek Search API.",

	"选择网页搜索与网页获取使用的提供方。": "Choose the providers web search and web fetch use.",

	"通过共享任务板协调多个智能体的分工与进度，复杂任务表现更佳，token 开销也相应更高。": "Coordinate work and progress across agents with a shared task board for better results on complex tasks, with correspondingly higher token costs.",

	"感谢你的反馈": "Thanks for your feedback",

	"慢慢回答": "Take time",

	"我们会根据你的选择调整界面和工具，以更适合你的工作方式。": "We’ll tailor the interface and tools to fit the way you work.",

	"我已了解这些风险，并愿意继续": "I understand these risks and want to continue",

	"我已了解风险，并愿意继续": "I understand the risks and want to continue",

	"我知道了": "Got it",

	"或": " or ",

	"所有安装源都无法连接（已尝试：{registries}）。请检查网络或代理设置，或更换安装源后重试。": "No registry could be reached (tried: {registries}). Check the network or proxy settings, or change the registry and retry.",

	"所有安装源都无法连接（已尝试：{registries}），请检查网络或代理设置，或更换安装源": "No registry could be reached (tried: {registries}); check the network or proxy settings, or change the registry",

	"手动排序": "Manual",

	"打开": "Open",

	"打开 {name}": "Open {name}",

	"打开任务详情：{title}": "Open task details: {title}",

	"打开侧边栏": "Open sidebar",

	"打开原会话": "Open original session",

	"打开右侧边栏": "Open right sidebar",

	"打开命令菜单": "Open command menu",

	"打开失败，点击重试": "Could not open. Click to retry.",

	"打开失败，请重试": "Could not open. Try again.",

	"打开工具调用概述": "Open tool call summary",

	"打开引用菜单": "Open reference menu",

	"打开提醒详情：{title}": "Open reminder details: {title}",

	"打开方式": "Open with",

	"打开浏览器": "Open browser",

	"打开第 {index} 个块的工具调用概述": "Open Block #{index} tool call summary",

	"打开表格超时。请缩小文件后重试。": "Opening this workbook timed out. Try a smaller file.",

	"打开计划：{title}": "Open plan: {title}",

	"打开设置": "Open settings",

	"打开配置文件": "Open configuration file",

	"执行中…": "Running…",

	"执行了命令": "Ran commands",

	"执行轮次": "Rounds",

	"找不到该插件": "No such plugin.",

	"技能": "Skills",

	"拖动调整大小；双击恢复默认值。": "Drag to resize. Double-click to reset.",

	"指令失败": "Command failed",

	"指令理解与遵循": "Instruction understanding and following",

	"指令输入": "Command input",

	"按下快捷键": "Press a shortcut",

	"按工作区": "WorkSpace",

	"按工作区树": "Workspace Tree",

	"按需安装的官方插件会在版本与 DSH 不同时提供“更新”。其他插件请先卸载再安装新版。": "On-demand Official plugins offer Update when their version differs from DSH. To update other plugins, uninstall and reinstall them.",

	"换行": "New line",

	"排序方式": "Order by",

	"排序：{sort}": "Sort: {sort}",

	"排队文件 {name}": "Queued file {name}",

	"排队消息图片": "Queued message image",

	"探索未至之境": "Into the Unknown",

	"接管输入": "Take control",

	"控制 Agent 派发工具调用的方式。": "Control how the Agent dispatches tool calls.",

	"推理": "Reasoning",

	"推理等级说明": "About reasoning levels",

	"推荐": "Recommended",

	"描述你想要构建的内容, / 调用指令, @ 文件或对话": "Describe what you want to build, / commands, @ files or sessions",

	"描述太长，请缩短后再提交": "The description is too long; shorten it and submit again",

	"提交反馈": "Submit feedback",

	"提供商": "Provider",

	"提供方": "Provider",

	"提供方 / 模型": "Provider / model",

	"提供方地址配置：{env}": "Provider endpoint configuration: {env}",

	"提示": "Warnings",

	"提醒": "Reminders",

	"提醒频率": "Frequency",

	"提问": "Ask question",

	"插件 · {plugin}": "Plugin · {plugin}",

	"插件代码": "Plugin source",

	"插件列表": "Plugin list",

	"插件包名": "Plugin package name",

	"插件包名即 npm 包名（如 dsh-xxx 或 @作者/插件名），社区插件的 README 安装命令中 dsh plugin add 或 pnpm add 之后的部分。": "The plugin package name is the npm package name (like dsh-xxx or @author/plugin): the part after dsh plugin add or pnpm add in a community plugin's README install command.",

	"插件在本机以你的权限运行。请确认你信任它的来源": "Plugins run on this machine with your permissions. Make sure you trust where this one comes from.",

	"插件安装中…": "Installing the plugin…",

	"插件安装失败": "The plugin could not be installed",

	"插件安装失败，可查看安装详情。": "Installation failed. View installation details.",

	"插件安装已完成，可查看安装结果。": "Installation finished. View installation details.",

	"插件安装引导和示例": "Install guide and examples",

	"插件市场": "Plugin market",

	"插件市场以一个索引文件的 URL 提供，「发现」从这里列出的索引浏览插件": "A plugin market is published as the URL of one index file. Discover browses the indexes listed here.",

	"插件状态更新": "Plugin status updated",

	"插件管理所需，不能停用或卸载": "Plugin management needs it; it cannot be switched off or uninstalled.",

	"插件视图": "Plugin views",

	"插件说明": "About plugins",

	"插话发送失败，请重试。": "Steering failed. Try again.",

	"搜索": "Search",

	"搜索 UTC 偏移、IANA 标识或城市": "Search by UTC offset, IANA ID, or city",

	"搜索…": "Search…",

	"搜索事件": "Search events",

	"搜索任务": "Search tasks",

	"搜索会话": "Search sessions",

	"搜索会话名称": "Search session names",

	"搜索快捷键": "Search shortcuts",

	"搜索插件": "Search plugins",

	"搜索文件内容": "Grep",

	"搜索模型": "Search models",

	"搜索模型…": "Search models…",

	"搜索结果": "Search results",

	"搜索自动化任务": "Search automation tasks",

	"搜索轨迹": "Search trajectory",

	"撤销": "undo",

	"操作未完成，可能是网络异常，请检查你的网络状况后重试": "Something went wrong. Please check your network connection and try again.",

	"操作未完成，请重试": "Could not complete the operation. Try again.",

	"操作未完成，请重试。": "Could not complete the operation. Try again.",

	"支持 npm 包、Git 仓库和本地目录": "Supports npm packages, Git repositories, and local directories",

	"收到 GitHub 事件": "GitHub event received",

	"收到任务消息": "Task message received",

	"收到团队消息": "Team message received",

	"收到外部事件": "External event received",

	"收到执行请求": "Execution requested",

	"收回到侧边栏": "Send back to the sidebar",

	"收起 {label} 的下级子智能体": "Collapse {label} descendants",

	"收起 {label} 的实时输出": "Hide live output of {label}",

	"收起交付文件列表": "Collapse delivered files",

	"收起侧边栏": "Collapse sidebar",

	"收起内容": "Collapse content",

	"收起右侧边栏": "Collapse right sidebar",

	"收起安装详情": "Hide install details",

	"收起差异": "Collapse diff",

	"收起引导": "Hide the guide",

	"收起所有调用": "Collapse calls",

	"收起所有轮次": "Collapse turns",

	"收起改动文件列表": "Collapse changed files",

	"收起结果": "Collapse results",

	"收起输出": "Collapse output",

	"收起问题卡片": "Collapse the question card",

	"收起问题详情": "Close question details",

	"收起问题面板，可从工具调用重新打开": "Close the panel — reopen it from the tool call",

	"改为升序": "Sort ascending",

	"改为降序": "Sort descending",

	"改用国内镜像": "Use mainland China mirror",

	"放大": "Zoom in",

	"放弃整组问题": "Dismiss all questions",

	"数据": "Data",

	"文件": "File",

	"文件 ×{count}": "Files ×{count}",

	"文件不存在，可能已被移动或删除": "File not found. It may have been moved or deleted.",

	"文件与文件夹": "Files & folders",

	"文件在读取时已更改，请重新打开预览。": "The file changed while being read. Reopen the preview.",

	"文件尚未上传成功，请重新添加后再试": "The file has not finished uploading; re-add it and try again",

	"文件已更新，当前显示为旧内容": "The file has changed, showing the previous content.",

	"文件或图片拖动到此处即可添加": "Drag files or images here to add them",

	"文件管理器": "Files",

	"文件范围": "Write scopes",

	"文件资源服务不可用": "The file resource service is unavailable.",

	"文件资源管理器": "File Explorer",

	"文件过大，无法显示改动": "File too large; changes cannot be shown",

	"文件还在上传，请等待上传完成后发送": "Files are still uploading; send after they finish",

	"文本": "Text",

	"文档渲染中...": "Rendering document...",

	"新任务默认": "New task default",

	"新增": "Added",

	"新增 {added} 个，移除 {removed} 个": "{added} added, {removed} removed",

	"新增 {count}": "{count} added",

	"新增 {count} 个": "{count} added",

	"新增：{names}": "Added: {names}",

	"新建": "New",

	"新建任务时选择「PTC 模式」，说明输入文件、处理规则和输出格式。代码由 Agent 编写。": "Choose PTC mode when starting a new task. Specify the input files, processing rules, and output format. The agent writes the code.",

	"新建任务时选择「创造模式」，说明希望增加什么能力、从哪里使用，以及怎样验证效果。": "Choose Creator mode for a new task. Describe the capability you want, where it should appear, and how you will verify it.",

	"新建任务时选择「极简模式」。做对照测试时，保持模型、权限、任务输入和工作区起始状态一致。": "Choose Minimal mode for a new task. For a comparison, hold the model, permissions, input, and starting workspace state constant across runs.",

	"新建任务时选择「标准模式」，说明要完成什么、相关文件在哪里，以及怎样判断任务完成。": "Choose Standard mode when starting a new task. Describe what you want to accomplish, point to the relevant files, and explain how to check the result.",

	"新建会话": "New session",

	"新建会话失败：{message}": "New session failed: {message}",

	"新建终端": "New terminal",

	"新建自动化任务": "New automation task",

	"新标签页": "New tab",

	"新版本": "Update",

	"方法": "Methods",

	"无": "None",

	"无匹配会话": "No matching sessions",

	"无匹配结果": "No matches",

	"无沙箱运行；每次原生工具调用和 PTC 内层调用前由同一模型进行实验性审查。": "Run without a sandbox after an experimental same-model review of every native tool call and PTC inner call.",

	"无法从依赖变更中确定安装了哪一个包": "Which package was installed cannot be told from the dependency change.",

	"无法保存索引源": "Could not save the index sources.",

	"无法保存设置": "Could not save preference",

	"无法分叉会话，请重试": "Could not fork the session. Try again.",

	"无法切换到「{name}」：{reason}": "Could not switch to {name}: {reason}",

	"无法创建默认工作区，请通过“选择工作区”选择文件夹": "Unable to create default workspace. Use Choose workspace to select a folder.",

	"无法删除任务": "Could not delete the task.",

	"无法加载任务": "Could not load tasks.",

	"无法加载任务运行记录": "Could not load delivery records.",

	"无法加载子智能体": "Unable to load subagents",

	"无法加载提醒。": "Could not load reminders.",

	"无法加载模型。": "Models could not be loaded.",

	"无法启用桌面录键保护，请关闭后重试。": "Could not protect desktop key recording. Exit recording and try again.",

	"无法在文件管理器中显示，请重试": "Could not show in file manager. Try again.",

	"无法安装此插件": "This plugin cannot be installed",

	"无法打开“{path}”，请重试或关闭此提示": "Couldn’t open “{path}”. Try again or close this message.",

	"无法打开所在文件夹，请重试": "Could not open containing folder. Try again.",

	"无法打开文件": "Couldn’t open file",

	"无法打开文件夹": "Couldn’t open folder",

	"无法打开此文件": "Couldn’t open this file",

	"无法打开此表格。请检查文件格式、内容或密码保护。": "This spreadsheet could not be opened. Check its format, contents, or password protection.",

	"无法打开配置文件": "Could not open configuration file",

	"无法显示 PDF：{message}": "Cannot display PDF: {message}",

	"无法显示功能配图": "Could not display feature preview",

	"无法显示文件位置，请重试": "Could not show the file location. Try again.",

	"无法显示这张图片": "This image could not be displayed.",

	"无法确认任务状态，请在工作区就绪后重试更新。": "Task status is unavailable. Try updating again when the workspace is ready.",

	"无法确认时间修改是否已保存。草稿已保留，请在重试前检查任务": "Could not confirm the timing update. Your draft is retained. Check the task before retrying.",

	"无法确认规则是否已更新。当前显示已保存的规则": "Could not confirm the rule update. The row shows the saved rule.",

	"无法获取应用列表": "Could not load applications",

	"无法获取插件信息：{reason}": "The plugin could not be looked up: {reason}",

	"无法获取文件夹路径，请重新拖入": "Could not obtain the folder path; drag it in again",

	"无法解析设置路径": "unresolvable settings path",

	"无法访问 GitHub": "Cannot access GitHub",

	"无法识别此文本文件的编码。请另存为 UTF-8 或带 BOM 的 UTF-16 后重试。": "This text encoding could not be read. Save the file as UTF-8 or UTF-16 with a BOM and retry.",

	"无法识别这个包名或地址：{reason}": "This is not a package name or address that can be installed: {reason}",

	"无法读取 {location}。请检查访问权限后{reload}。": "Could not read {location}. Check access permissions, then {reload}.",

	"无法读取主机桌面信息": "Could not read the Host desktop information",

	"无法读取会话历史": "Session history is unavailable",

	"无法读取密钥状态：": "Could not read the credential status: ",

	"无法读取模型提供商：": "Could not read the model providers: ",

	"无法读取改动": "Could not read the changes",

	"无法读取此索引": "Could not read this index.",

	"无法读取索引源": "Could not read the index sources.",

	"无法读取计划": "Could not load plan",

	"无法连接 {host}。GitHub 地址和 .tgz 直链不经过安装源，需要本机能直接访问它或配置代理；如果这个插件也发布到了 npm，请改填包名。": "{host} could not be reached. A GitHub address or a .tgz link is not fetched through the registry: this machine must reach it directly or through a proxy. If the plugin is also published to npm, enter its package name instead.",

	"无法连接插件源，请检查网络后重试": "The plugin registry could not be reached; check the network and try again",

	"无法预览此 Office 文件。文件可能已损坏、受密码保护，或与扩展名不符。": "This Office file cannot be previewed. It may be damaged, password protected, or have the wrong extension.",

	"无法预览这份 HTML 文档": "This HTML document could not be previewed.",

	"无结果": "No results",

	"无计时数据": "No timing data",

	"无输出": "No output",

	"无选项": "No options",

	"日": "Sun",

	"日期": "Date",

	"旧清单不可用": "Previous list unavailable",

	"时": "Hour",

	"时区": "Time zone",

	"时长": "Duration",

	"时长过短": "Duration too short",

	"时间": "Time",

	"时间线概览；水平拖动可聚焦事件": "Timeline overview; drag horizontally to focus events",

	"星期": "Weekday",

	"星期{weekday}": "Weekday {weekday}",

	"是": "Yes",

	"显示 Unix 时间戳": "Show Unix timestamp",

	"显示 {shown} / {total} 行": "Showing {shown} of {total} lines",

	"显示 {shown} / 共 {total} 个路径": "Showing {shown} of {total} paths",

	"显示 {shown} / 共 {total} 处匹配 · {files} 个文件": "Showing {shown} of {total} matches · {files} files",

	"显示代码工作视图": "Show coding view",

	"显示会话面板": "Show session panel",

	"显示名称": "Display name",

	"显示名称不能为空。": "Display name cannot be empty.",

	"显示密钥": "Show secret",

	"显示文件位置": "Show file location",

	"显示更多": "Show more",

	"显示本地时间": "Show local time",

	"智能体 ID": "Agent ID",

	"智能体回复": "Agent response",

	"智能体报告受阻": "Worker reported a blocker",

	"智能体报告完成": "Worker reported completion",

	"智能体运行时 Enter 键和发送按钮的行为；Cmd/Ctrl+Enter 使用另一行为": "What Enter and the Send button do while the agent is running; Cmd/Ctrl+Enter uses the other behavior",

	"暂不刷新": "Not now",

	"暂不支持这个按键。": "This key is not supported.",

	"暂停目标": "Pause goal",

	"暂无任务运行记录": "No delivery record available",

	"暂无会话": "No sessions yet",

	"暂无可用模型": "No models available.",

	"暂无已归档会话": "No archived sessions yet",

	"暂无快捷键": "No shortcut",

	"暂无描述。": "No description.",

	"暂无插件。": "No plugins are available.",

	"暂无结果": "No results",

	"暂时不可用，请重新打开菜单重试": "Temporarily unavailable. Reopen this menu to retry",

	"暂时无法保存确认状态，请重试。": "The acknowledgement could not be saved. Please try again.",

	"暂时无法填入草稿，请稍后重试": "Could not fill the draft. Please try again shortly.",

	"暂时无法确认任务状态。退出登录可能会中断使用此账号的任务，是否继续？": "Could not check running tasks. Signing out may interrupt tasks using this account. Sign out now?",

	"暂时无法读取插件。": "Plugins are temporarily unavailable.",

	"暂时跳过充值？": "Skip adding credits?",

	"更多": "More",

	"更多会话视图": "More conversation views",

	"更多字体设置": "More font settings",

	"更多工具": "More tools",

	"更多打开方式": "More ways to open",

	"更多账号信息": "More account information",

	"更换安装源": "Change registry",

	"更改涉及 DSH 自身已加载的模块。": "The change reaches modules DSH itself loaded.",

	"更改涉及一个不受插件列表管理的插件。": "The change reaches a plugin running outside the plugin list.",

	"更新": "Update",

	"更新 Cordis 插件": "Update Cordis Plugin",

	"更新 {count}": "{count} updated",

	"更新 {name}": "Update {name}",

	"更新了计划": "Updated the plan",

	"更新任务清单": "Update to-do list",

	"更新团队任务": "Update team task",

	"更新目标": "Update goal",

	"更早的运行记录已清理": "Earlier delivery records have been cleared",

	"替换的事件": "Replaced events",

	"替换目录": "Replacement catalog",

	"替换链": "Replacement chain",

	"最佳匹配": "Best match",

	"最多同时按下两个非修饰键。请松开后重试。": "Hold at most two non-modifier keys. Release the keys to try again.",

	"最大输出 token 数": "Max output tokens",

	"最大输出 token 数必须是正数，例如 8192、64K 或 1M。": "Max output tokens must be a positive count, like 8192, 64K, or 1M.",

	"最大递归深度": "Maximum recursion depth",

	"最大递归深度说明": "About maximum recursion depth",

	"最相关事件": "Best match",

	"最近更新": "Last updated",

	"最近运行": "Latest run",

	"有依赖的安装脚本被 pnpm 拦下，请在 profile 的 pnpm-workspace.yaml 的 allowBuilds 中放行后重试": "pnpm blocked install scripts; allow them under allowBuilds in pnpm-workspace.yaml and retry",

	"有依赖的安装脚本需要你允许后才能继续": "A dependency's install scripts need your permission before the install can continue",

	"有新任务开始运行，请重新确认是否停止任务并更新。": "New tasks have started. Confirm again to stop the tasks and update.",

	"有新版本": "Update available",

	"有未保存的修改": "Unsaved changes",

	"有问题的回答": "Bad response",

	"服务": "Service",

	"服务版本变化": "Service version changed",

	"服务版本已变化，本页面已暂停热更新，刷新后加载新版本。": "The service version changed. This page paused live updates; reload to load the new version.",

	"未分组": "Ungrouped",

	"未分阶段": "Unphased",

	"未命名": "Untitled",

	"未回答": "Not answered",

	"未安装": "Not installed",

	"未找到相关插件": "No such plugin was found",

	"未找到结果": "No results found",

	"未找到这份计划": "This plan was not found",

	"未报告用量": "Usage not reported",

	"未捕获参数": "No payload captured",

	"未捕获结果": "No result captured",

	"未收到安装结果，请核对安装状态。{reason}": "The installation result was not received. Check installation status. {reason}",

	"未检测到环境变量。请填写 API 密钥，或设置环境变量 {hint}。": "Env var not detected. Enter an API key, or configure {hint} in your env.",

	"未正常退出": "no exit code",

	"未知": "Unknown",

	"未知 surface 事件：{type}": "Unknown surface event: {type}",

	"未知内容块": "Unknown content block",

	"未缓存输入": "Uncached input",

	"未能保存设置，请重试。": "Could not save settings. Try again.",

	"未能安全停止任务，更新尚未安装，请稍后重试。": "Could not safely stop the tasks. The update has not been installed. Please try again later.",

	"未能获取安装结果": "Installation result unavailable",

	"未能获取安装结果，请检查插件列表。": "Installation result unavailable. Check the plugin list.",

	"未解析": "Unknown",

	"未记录": "Not recorded",

	"未记录来源": "Source not recorded",

	"未记录选项": "Options not recorded",

	"未选择": "Not selected",

	"未配置密钥；仅使用 DeepSeek 账号模型的对话可以通过默认接口地址搜索。": "No key is configured; only conversations using a DeepSeek Account model can search, through the default endpoint.",

	"本任务的 Agent 预设，在任务开始时确定": "The agent preset chosen when this task started",

	"本地目录": "Local directory",

	"本次请求": "This request",

	"本次请求没有工具": "No tools in this request",

	"本次请求没有系统提示词": "No system prompt in this request",

	"本次预览无法使用以下字体，预览中的文字和排版可能与原文档不同。": "These fonts are unavailable for this preview. Text and layout may differ from the original document.",

	"本轮删除的文件": "Deleted in this turn",

	"本轮已中断，未提交回答": "This question set was interrupted before answers were submitted.",

	"本轮已取消，未提交回答": "This question set was cancelled before answers were submitted.",

	"本轮新建的文件": "Created in this turn",

	"本轮用量": "Turn usage",

	"本轮运行失败": "This turn failed",

	"本部署没有可管理的 profile，无法安装或启停插件。": "This deployment runs without a manageable profile, so plugins cannot be installed or switched here.",

	"本部署没有开放任何插件视图。": "This deployment exposes no plugin views.",

	"本部署没有接受这些值，已保留供你修改。": "The deployment did not accept these values; they were left for you to correct.",

	"本部署的设置为只读。": "This deployment stores settings read-only.",

	"本页面的插件未能完成同步；服务端的启用状态保持不变。": "Some plugins could not sync on this page. Host enablement is unchanged.",

	"条件启用": "Conditional",

	"条件格式": "conditional formatting",

	"条目太多，只显示了一部分。": "Too many entries, showing only some of them.",

	"来源": "Source",

	"来源信息": "Source",

	"来源列表已截断": "Source list truncated",

	"来自": "From",

	"来自会话 {session}": "From session {session}",

	"松开组合键即保存。Tab 切换操作，Esc 退出录键。": "Release the keys to save. Tab moves between actions; Esc cancels.",

	"极简模式": "Minimal mode",

	"查找定义": "Find definition",

	"查找实现": "Find implementation",

	"查找引用": "Find references",

	"查找文件": "Glob",

	"查看": "Inspect",

	"查看 {name}": "View {name}",

	"查看 {name} 的改动": "View changes to {name}",

	"查看全文": "View full plan",

	"查看其他会话": "View other sessions",

	"查看内置部署的插件列表": "Inspect the plugins this deployment ships.",

	"查看原图": "View original",

	"查看可用模型": "List models",

	"查看后台任务": "List background jobs",

	"查看和编辑当前可用的快捷键和输入操作": "View and edit available shortcuts and input actions",

	"查看回答": "View answers",

	"查看团队任务": "List team tasks",

	"查看大图": "View full image",

	"查看子智能体": "List subagents",

	"查看安装任务": "View installation",

	"查看安装详情": "Show install details",

	"查看完整工作过程，方便调试和排查问题": "See the full process for easier debugging and troubleshooting",

	"查看定时任务": "List reminders",

	"查看目标": "View goal",

	"查看符号信息": "Inspect symbol",

	"查看终端": "List terminals",

	"查看调用": "Inspect call",

	"查看配置": "View configuration",

	"查询 Cordis 环境": "Query Cordis environment",

	"查询代码符号": "Query code symbols",

	"查询用量": "View usage",

	"查询运行时": "Query runtime",

	"标准": "Standard",

	"标准模式": "Standard mode",

	"标准模式不可用，请恢复该模式或选择其他可用模式。": "Standard mode is unavailable. Restore it or choose another available mode.",

	"标签": "Labels",

	"标签 · {count}": "Labels · {count}",

	"栏宽不足，拖宽侧边栏后再分栏": "Not enough width to split, widen the sidebar",

	"核对安装状态": "Check installation status",

	"根据 pnpm 供应链安全策略（minimumReleaseAge），发布时间未满规定时长的版本不会被自动安装，因此本次安装的是 {installed}，而非最新版本 {version}。新发布的版本尚未经过该观察期，可能存在未被发现的恶意代码或缺陷。如确需使用 {version}，请先卸载当前版本，再安装 {exact} 以指定该版本。": "Under pnpm's supply-chain security policy (minimumReleaseAge), versions published more recently than the required age are not installed automatically, so this installation used {installed} instead of the latest version {version}. A newly published version has not completed this waiting period and may contain undetected malicious code or defects. If you need {version}, uninstall the current version and then install {exact} to request that version.",

	"根节点": "Root",

	"档位": "Level",

	"检查动态插件": "Inspect plugins",

	"检查提供方": "Inspect providers",

	"检查更新": "Check for updates",

	"检查更新失败，请检查网络连接后重试。": "Could not check for updates. Check your connection and try again.",

	"检查更新失败，请稍后重试。": "Could not check for updates. Please try again later.",

	"检测到变化": "Change detected",

	"概述": "Summary",

	"模型 ID": "Model ID",

	"模型 ID 不能为空。": "Model ID is required.",

	"模型 ID 不能重复。": "Model ID must be unique.",

	"模型与推理等级": "Model and reasoning effort",

	"模型操作失败：{message}": "Model operation failed: {message}",

	"模型用时": "LLM time",

	"模型目录": "Models",

	"模型请求重试已取消": "Model request retry cancelled",

	"模型选择": "Model selection",

	"模型选择器中将不显示任何模型；目录外 ID 仍可直接发送。": "No models will be shown in the selector. Unlisted IDs can still be sent directly.",

	"模型选项": "Model options",

	"模式未知": "unknown mode",

	"模式说明": "Mode details",

	"欢迎使用": "Welcome to",

	"正在下载更新：{percent}%\n目标版本：{version}": "Downloading update: {percent}%\nTarget version: {version}",

	"正在交付": "Delivering",

	"正在使用适配器默认模型": "Using the adapter defaults",

	"正在停止": "stopping",

	"正在停止安装…": "Stopping installation…",

	"正在停止并归档…": "Stopping and archiving…",

	"正在写入文件": "Writing files",

	"正在准备安装…": "Preparing installation…",

	"正在准备调用": "Preparing tool call",

	"正在准备重启…": "Preparing to restart…",

	"正在分析请求": "Analyzing the request",

	"正在删除 {provider}…": "Deleting {provider}…",

	"正在删除…": "Deleting…",

	"正在删除工作区…": "Deleting workspace…",

	"正在刷新模型列表…": "Refreshing model list…",

	"正在加载 skill": "Loading skill",

	"正在加载…": "Loading…",

	"正在加载任务…": "Loading tasks…",

	"正在加载任务运行记录…": "Loading delivery records…",

	"正在加载原会话信息": "Loading original session information.",

	"正在加载子智能体…": "Loading subagents…",

	"正在加载工作区…": "Loading workspaces…",

	"正在加载提醒…": "Loading reminders…",

	"正在加载更早的历史…": "Loading earlier history…",

	"正在加载模型…": "Loading models…",

	"正在加载设置…": "Loading settings…",

	"正在加载轨迹…": "Loading trajectory…",

	"正在加载选项…": "Loading options…",

	"正在协调子智能体": "Coordinating subagents",

	"正在压缩…": "Compacting context…",

	"正在压缩上下文…": "Compacting context…",

	"正在发起登录…": "Starting sign in…",

	"正在同步本页面的插件…": "Syncing plugins on this page…",

	"正在启动…": "Starting…",

	"正在完成登录…": "Completing sign in…",

	"正在定义插件": "Defining the plugin",

	"正在应用…": "Applying…",

	"正在应用配置，请稍候…": "Applying configuration, please wait…",

	"正在打开…": "Opening…",

	"正在打开工作区": "Opening workspace",

	"正在打开所在文件夹…": "Opening containing folder…",

	"正在提交…": "Submitting…",

	"正在搜索代码": "Searching code",

	"正在搜索会话历史…": "Searching session history…",

	"正在搜索网页": "Searching the web",

	"正在文件管理器中显示…": "Showing in file manager…",

	"正在更新计划": "Updating the plan",

	"正在校验更新文件…": "Verifying update files…",

	"正在检查…": "Checking…",

	"正在检查更新…": "Checking for updates…",

	"正在确认创造模式是否可用": "Checking whether Creator mode is available",

	"正在等待后端接收安装任务，收到确认后会自动重试取消。": "Waiting for the Host to accept installation. Cancellation will retry automatically after confirmation.",

	"正在绘制页面…": "Rendering page…",

	"正在编辑文件": "Editing files",

	"正在访问网页": "Visiting web pages",

	"正在询问提供商…": "Asking the provider…",

	"正在读取 Shell…": "Loading shells…",

	"正在读取…": "Reading…",

	"正在读取图片": "Reading images",

	"正在读取密钥状态…": "Reading credential status…",

	"正在读取模型提供商…": "Reading model providers…",

	"正在读取插件…": "Reading plugins…",

	"正在读取改动…": "Reading changes…",

	"正在读取文件": "Reading files",

	"正在读取索引": "Reading the index",

	"正在读取终端环境…": "Reading terminal environment…",

	"正在读取计划…": "Loading plan…",

	"正在调用工具": "Calling tools",

	"正在运行": "running",

	"正在运行代码": "Running code",

	"正在运行命令": "Running commands",

	"正在连接…": "Connecting…",

	"正在选择或添加工作区": "Selecting or adding a workspace",

	"正在重试模型请求": "Retrying model request",

	"正文字体": "Text font",

	"此 PDF 需要密码，暂不支持预览": "This PDF requires a password; password-protected previews are not supported.",

	"此主机没有可用的桌面，无法使用外部程序打开文件或文件夹；文件仍可在侧边栏预览": "This Host has no desktop available to open files or folders in external apps. Files can still be previewed in the sidebar.",

	"此任务当前不可用": "This task is no longer available.",

	"此任务当前不可用，草稿已保留。请取消以关闭编辑器": "This task is no longer available. Your draft is retained; cancel to close the editor.",

	"此会话属于子 agent，永远不会收到投递的提醒": "This session belongs to a sub-agent, which never receives delivered reminders.",

	"此子智能体暂时只读": "This subagent is read-only for now",

	"此工作簿包含公式，显示结果可能缺失或不准确。": "This workbook contains formulas. Displayed results may be missing or inaccurate.",

	"此文件没有可用的主机路径，请在侧边栏预览": "This file has no available Host path. Preview it in the sidebar.",

	"此浏览器暂不支持该组合。": "This browser does not support this combination yet.",

	"此版本与当前 DSH 不兼容，但你已为它设置了兼容性豁免": "This version is not compatible with the running DSH, but you set a compatibility exemption for it.",

	"此版本与当前的 DSH {runtime} 不兼容，它要求 DSH {range}": "This version is not compatible with the running DSH {runtime}; it requires DSH {range}.",

	"此索引在加载过程中发生了变化": "This index changed while loading.",

	"此索引没有插件": "This index lists no plugins.",

	"此索引的格式无效": "This index is not in a valid format.",

	"此组合由系统或文本编辑操作保留。": "This combination is reserved for system or text editing actions.",

	"此终端已不存在，请新建终端。": "This terminal no longer exists. Open a new terminal.",

	"此表格超过预览大小限制。": "This workbook exceeds the preview size limit.",

	"此页面当前只读。": "This view is read-only.",

	"步骤": "Step",

	"步骤开始时间不可用": "Step start unavailable",

	"每 N 分钟": "Every N minutes",

	"每 N 小时": "Every N hours",

	"每 N 秒": "Every N seconds",

	"每 {interval}": "Every {interval}",

	"每 {value} {unit}": "Every {value} {unit}",

	"每个任务最多保留近 {days} 天内的 {records} 条运行记录。": "Each task keeps up to {records} delivery records from the last {days} days.",

	"每个查询返回的结果条数，须为 1–50 的整数，默认 10；不控制搜索调用次数。web_search 保留的来源数不超过其自身的结果上限。": "Results returned per query: an integer from 1 to 50, default 10. This controls result count, not search calls. web_search keeps no more sources than its own result limit.",

	"每个模型 ID 只能出现一次。": "Each model ID may appear once.",

	"每周": "Weekly",

	"每周 {days} {time}（{zone}）": "Weekly on {days} at {time} ({zone})",

	"每周{weekdays} {time}": "Weekly on {weekdays} at {time}",

	"每周{weekdays} {time}（{timeZone}）": "Weekly on {weekdays} at {time} ({timeZone})",

	"每天": "Every day",

	"每天 {time}": "Daily at {time}",

	"每天 {time}（{timeZone}）": "Daily at {time} ({timeZone})",

	"每天 {time}（{zone}）": "Every day at {time} ({zone})",

	"每天{months}": "Every day{months}",

	"每月": "Monthly",

	"每月 {days} 日{months}": "Day {days} of every month{months}",

	"每月 {days} 日且{weekdays}{months}": "Day {days} of every month and {weekdays}{months}",

	"每月 {days} 日或{weekdays}{months}": "Day {days} of every month or {weekdays}{months}",

	"每次搜索结果数": "Results per search",

	"沙箱限制已关闭；页面可以导航顶层应用，并使用下载、模态对话框与输入锁定。": "Sandbox restrictions are disabled; the page can navigate the top-level app and use downloads, modal dialogs, and input locks.",

	"没有与当前 DSH {runtime} 兼容的版本": "No version is compatible with DSH {runtime}",

	"没有写入权限，无法安装": "No write permission; the plugin cannot be installed",

	"没有匹配的快捷键": "No matching shortcuts",

	"没有匹配的插件。": "No matching plugins.",

	"没有匹配的时区": "No matching time zones",

	"没有匹配的模型。": "No matching models.",

	"没有匹配的版本": "No version matches the request",

	"没有匹配的组件。": "No component matches.",

	"没有匹配的自动化任务": "No matching tasks",

	"没有可用的 API 协议。": "No API protocol is available to declare.",

	"没有可用的 Shell": "No shells available",

	"没有可用额度时，DeepSeek Harness 将无法开始新的任务。你可以稍后前往 设置 → 账号与余额 进行充值。": "DeepSeek Harness can’t start new tasks without credits. You can add them later in Settings → Account.",

	"没有可用额度时，DeepSeek Harness 无法开始新的任务，是否前往充值？或者可以稍后前往 设置 → 账号与余额 进行充值。": "DeepSeek Harness cannot start a new task with this account when no balance is available. Would you like to top up? You can also top up later in Settings → Account.",

	"没有启动成员": "No members started",

	"没有定时任务": "No reminders",

	"没有已结束的自动化任务": "No inactive automation tasks",

	"没有找到 pnpm，无法安装": "pnpm was not found, so nothing can be installed",

	"没有正在运行的子智能体": "No active subagents",

	"没有目标": "No goal",

	"没有符合条件的插件": "No plugins match.",

	"没有自动打开新页面？": "Page did not open automatically? ",

	"没有默认地址": "No default endpoint",

	"注册 Cordis 插件": "Register Cordis Plugin",

	"注册表": "Registry",

	"注册项": "Registrations",

	"活动提醒": "Active reminders",

	"派生事件": "Derived events",

	"浅色": "Light",

	"浏览会话工作区的文件": "Browse files in this session's workspace",

	"浏览器": "Browser",

	"浏览器可用组合：Mod+/、Mod+Shift+,、Mod+Shift+.。Mod 在 Mac 上为 Command，其他系统为 Ctrl。": "Browser combinations: Mod+/, Mod+Shift+,, Mod+Shift+.. Mod is Command on Mac and Ctrl elsewhere.",

	"浏览更多插件": "Browse other plugins",

	"浏览网页": "Browse web pages",

	"浮动面板不支持此操作": "This action is unavailable in a floating panel",

	"消息": "Message",

	"消息 ID": "Message ID",

	"消息已送达": "Message delivered",

	"消息来源 JSON": "Message source JSON",

	"消息输入": "Message input",

	"深度求索中": "Deep diving",

	"深度求索中，用时 {duration} ···": "Deep diving for {duration} ···",

	"深色": "Dark",

	"添加": "Add",

	"添加 API Key": "Add API Key",

	"添加一个 API Key 开始使用": "Add an API key to get started",

	"添加一个插件市场索引，即可在这里浏览和安装其中的插件": "Add a plugin market index to browse and install its plugins here.",

	"添加工作区": "Add workspace",

	"添加工作区…": "Add workspace…",

	"添加所选": "Add selected",

	"添加插件": "Add plugin",

	"添加文件或调用指令": "Add files or run commands",

	"添加方式": "How to add",

	"添加档位": "Add level",

	"添加模型": "Add model",

	"添加模型提供商": "Add model provider",

	"添加索引源": "Add index source",

	"清单没有变化": "No changes to the list",

	"清空": "Clear",

	"清空搜索": "Clear search",

	"清除搜索": "Clear search",

	"清除目标": "Clear goal",

	"源代码": "Source code",

	"点击加载更早的历史": "Click to load earlier history",

	"点击查看压缩摘要": "View compaction summary",

	"父会话已离线，无法继续发送；仍可停止当前运行": "Parent session offline; sending is unavailable but you can still stop the run",

	"父会话当前不在线，重新打开父会话后即可继续发送消息。": "The parent session is offline; reopen it to continue sending messages.",

	"父级": "Parent",

	"版本 {version}": "Version {version}",

	"版本包": "Packages",

	"状态": "Status",

	"状态变化": "Status changed",

	"环境": "Environment",

	"环境凭据状态尚未确认": "Environment credential status has not been confirmed.",

	"现在到期": "Due now",

	"生成": "Generation",

	"用 {app} 打开": "Open in {app}",

	"用于代码块、行内代码与工具输出": "Used for code blocks, inline code, and tool output",

	"用于代码块、行内代码与工具输出。多个字体用逗号分隔，留空使用默认字体": "Used for code blocks, inline code, and tool output. Separate fonts with commas; leave empty for the default",

	"用于侧栏终端": "Used for the sidebar terminal",

	"用于侧栏终端。多个字体用逗号分隔，留空使用默认字体": "Used for the sidebar terminal. Separate fonts with commas; leave empty for the default",

	"用于界面与会话正文。多个字体用逗号分隔，留空使用默认字体": "Used for the interface and conversation text. Separate fonts with commas; leave empty for the default",

	"用对话定制 DSH：让 Agent 编写插件，添加新功能或界面；也能组合工具和提示词，创建自己的模式。": "Customize DSH through conversation. Let the agent write plugins that add features or UI, or combine tools and prompts to create your own mode.",

	"用途": "Purpose",

	"用量": "Usage",

	"用量 {total}": "Usage {total}",

	"用量不可用": "Usage unavailable",

	"由 Agent 预设按会话组成": "Composed per session by agent presets",

	"由提供方配置地址": "Provider-configured endpoint",

	"留空使用已保存凭据": "Leave blank to use saved credentials",

	"留空使用环境认证（{hint}）": "Leave blank to use env as auth ({hint})",

	"留空则保持已存储的密钥": "Leave blank to keep the stored key",

	"留空时使用模型 ID": "Uses the model ID when empty",

	"登录": "Sign in",

	"登录 DeepSeek Harness 账号获取专属 API Key": "Sign in to DeepSeek Harness to get your dedicated API Key",

	"登录 DeepSeek 账号以开始使用": "Use your DeepSeek account to get started.",

	"登录 DeepSeek 账号，或添加 API Key，即可开始使用。你的项目和文件保存在本地。": "Sign in to your DeepSeek account or add an API Key to get started. Your projects and files are stored locally.",

	"登录信息已失效，请重新登录": "You have signed out of your account, please log in again.",

	"登录后查看": "Sign in to view",

	"登录失败": "Could not sign in",

	"登录已超时": "Sign in timed out",

	"登录已过期，请重试。": "Sign in expired. Try again.",

	"目录": "Directory",

	"目录中的提供商都已添加。": "Every catalog provider is already configured.",

	"目录加载失败：{message}": "Catalog failed to load: {message}",

	"目录导航": "Folder navigation",

	"目录选择器不可用": "Directory picker unavailable",

	"目标 · Round {round}": "Goal · Round {round}",

	"目标事件": "Target event",

	"目标内容": "Goal objective",

	"确定": "OK",

	"确认停止": "Confirm stop",

	"确认删除": "Confirm deletion",

	"确认启用完全权限？": "Enable Full access?",

	"确认启用自动审查（实验）？": "Enable Auto review (experimental)?",

	"磁盘空间不足，安装已停止": "The disk is full; the install stopped",

	"示例任务": "Example task",

	"示例：": "Example: ",

	"祖先会话": "Ancestor sessions",

	"禁用子智能体": "Disable Subagents",

	"禁用条件": "Disabled when",

	"移到这里": "Move here",

	"移动菜单选择": "Move menu selection",

	"移除 Cordis 插件": "Remove Cordis Plugin",

	"移除 {count}": "{count} removed",

	"移除 {count} 个": "{count} removed",

	"移除 {url}": "Remove {url}",

	"移除图片 {name}": "Remove image {name}",

	"移除文件 {name}": "Remove file {name}",

	"移除：{names}": "Removed: {names}",

	"稍后配置": "Configure later",

	"稳定性和速度": "Stability and speed",

	"空成员名": "Empty member name",

	"空目录": "Empty directory",

	"空闲": "Idle",

	"空阶段名": "Empty phase name",

	"空面板": "Empty pane",

	"立即启用": "Enable now",

	"第 {begin}–{end} 行，共 {total} 行": "Lines {begin}–{end} of {total}",

	"第 {index} 次 · {registry}": "Attempt {index} · {registry}",

	"第 {line} 行，第 {column} 列": "Line {line}, column {column}",

	"第 {step} 步": "Step {step}",

	"第 {turn} 轮": "Turn {turn}",

	"第 {turn} 轮改动": "Review · turn {turn}",

	"第三方模型提供商": "Third-party model provider",

	"等待中": "Pending",

	"等待中的问题仍可在输入框中回答": "These pending questions remain answerable from the composer.",

	"等待你的操作": "Waiting for your action",

	"等待依赖": "Waiting for dependencies",

	"等待子智能体": "Wait for subagent",

	"等待审批": "Waiting for approval",

	"等待登录": "Waiting for sign in",

	"等待继续": "Awaiting continuation",

	"等待触发": "Scheduled",

	"等待超时": "Wait timed out",

	"等待重试模型请求": "Waiting to retry model request",

	"筛选会话": "Filter sessions",

	"筛选已归档会话": "filter archived sessions",

	"筛选组件": "Filter components",

	"筛选选项": "Filter options",

	"简洁": "Compact",

	"管理索引源…": "Manage index sources…",

	"类型": "Type",

	"系统": "SYSTEM",

	"系统与所有会话共用": "Shared by the system and every session",

	"系统提示词和工具已更新": "System Prompt and Tools Updated",

	"系统提示词已更新": "System Prompt Updated",

	"系统提示词更新": "System prompt update",

	"索引 URL": "Index URL",

	"索引源": "Index sources",

	"索引由第三方提供。只添加你信任的来源：其中的插件安装后以你的权限运行": "Indexes come from third parties. Add only sources you trust: their plugins run with your permissions once installed.",

	"繁忙时的发送行为": "Send behavior while busy",

	"约{months}个月": "~{months}mo",

	"约{months}个月{days}天": "~{months}mo {days}d",

	"约{years}年": "~{years}y",

	"约{years}年{months}个月": "~{years}y {months}mo",

	"纯文本": "Plain text",

	"组件停用失败：{reason}": "Could not disable the component: {reason}",

	"组件启用失败：{reason}": "Could not enable the component: {reason}",

	"终端 {sessionId}": "Terminal {sessionId}",

	"终端「{title}」未能结束：{message}": "Terminal “{title}” could not be ended: {message}",

	"终端名称": "Terminal name",

	"终端字体": "Terminal font",

	"终端字号": "Terminal font size",

	"终端已关闭。": "Terminal closed.",

	"终端数量已达上限，请关闭不用的终端后重试。已退出的终端也计入数量。": "The terminal limit has been reached. Close unused terminals and try again. Exited terminals also count toward the limit.",

	"终端画面传输异常，请重新连接。": "The terminal screen could not be received. Reconnect to recover it.",

	"终端连接已结束，请重新连接。": "The terminal connection ended. Reconnect to continue.",

	"终端错误：{message}": "Terminal error: {message}",

	"结果": "Result",

	"结果 JSON": "Result JSON",

	"结果优先，仅展示重要步骤和关键操作": "Focus on results, with only the most important steps and actions shown",

	"继续": "Continue",

	"继续执行目标": "Continuing goal",

	"继续设置": "Continue setup",

	"缓存命中": "Cache hit",

	"缓存命中 {percent}%": "Cache hit {percent}%",

	"编辑": "Edit",

	"编辑 {provider}": "Edit {provider}",

	"编辑失败：这条消息可能已经开始发送。": "Edit failed: this message may have already started sending.",

	"编辑快捷键": "Edit shortcuts",

	"编辑排队消息": "Edit queued message",

	"编辑文档、整理数据和制作演示文稿等": "Edit documents, organize data, create presentations, and more",

	"编辑期间任务已变化，草稿已保留。请在刷新后取消并重新打开编辑器，以修改最新规则": "This task changed while you were editing. Your draft is retained. Cancel and reopen after refresh to edit the latest rule.",

	"编辑目标": "Edit goal",

	"缩小": "Zoom out",

	"缩放控件": "Zoom controls",

	"缺失 {count} 种字体，点击查看": "Missing fonts: {count}. Click to view.",

	"缺失的字体": "Missing fonts",

	"网络连接失败": "The network connection failed",

	"网页搜索与抓取指南": "Search & Fetch guide",

	"网页获取": "Fetch",

	"网页链接默认打开方式": "Open chat links in",

	"置顶失败，请稍后重试": "Pin failed. Try again later.",

	"耗时 {duration}": "Took {duration}",

	"聊天": "Chat",

	"聚焦结果": "Results only",

	"脚注": "Footnotes",

	"自动刷新": "Auto refresh",

	"自动化任务内容": "Automation task instruction",

	"自动化任务名称": "Automation task name",

	"自动化任务操作": "Automation task actions",

	"自动审查": "Auto review",

	"自动审查不使用沙箱。每次原生工具调用和 PTC 内层调用前，都会由与当前 agent 相同的模型进行审查；审查拒绝的调用由你批准或拒绝。此功能仍属实验性，可能误放行或误拒绝，并会消耗额外 token。": "Auto review runs without a sandbox. Before every native tool call and PTC inner call, the same model as the current agent reviews whether to allow it; you approve or reject each call it denies. This feature is experimental, can falsely allow or deny actions, and uses additional tokens.",

	"自定义": "Custom",

	"自定义地址": "Custom address",

	"自定义模型 API": "Custom model API",

	"自定义模型 API 至少需要一个模型。": "A custom provider needs at least one model.",

	"自定义模型 API 需要填写 API 地址。": "A custom provider needs a base URL.",

	"自定义设置": "Customized settings",

	"至少 1 分钟。间隔自任务创建或上次修改规则时起计，不受时区影响": "At least 1 minute. The interval counts from task creation or the last rule change and is independent of time zones.",

	"至少 1 小时。间隔自任务创建或上次修改规则时起计，不受时区影响": "At least 1 hour. The interval counts from task creation or the last rule change and is independent of time zones.",

	"至少 60 秒。间隔自任务创建或上次修改规则时起计，不受时区影响": "At least 60 seconds. The interval counts from task creation or the last rule change and is independent of time zones.",

	"至少添加一个 Off 以外的档位；不需要思考请关闭推理等级。": "Add at least one level besides Off, or turn reasoning levels off.",

	"获取可用模型": "Fetch available models",

	"菜单与弹层": "Menus and dialogs",

	"表格": "Spreadsheet",

	"被替换为": "Replaced by",

	"要求修改": "Request changes",

	"规则": "Rules",

	"视图": "View",

	"视图选项": "View options",

	"角色": "Role",

	"触发候选建议": "Trigger suggestions",

	"计划 · Markdown": "Plan · Markdown",

	"计划地址无效": "Invalid plan address",

	"计划时间": "Scheduled for",

	"计划模式已开启 — 点击关闭（/plan off）": "Plan mode on — click to turn off (/plan off)",

	"计划模式已开启，按下关闭": "Plan mode on, press to turn off",

	"计划预览不可用": "Plan preview is unavailable",

	"计时": "Timing",

	"计时来源": "Timing source",

	"认证说明": "Authentication details",

	"让 Agent 创建插件": "Let the agent create a plugin",

	"让 Agent 帮我创建预设模式": "Let the agent help me create a preset",

	"记录已更新": "Records were updated.",

	"记录状态": "Record status",

	"设为新任务默认": "Set as new task default",

	"设置": "Settings",

	"设置 DeepSeek 的搜索提供方。": "Set up the DeepSeek search provider.",

	"设置子智能体的递归层级、数量和模型。": "Set Subagent recursion depth, count, and models.",

	"设置已保存": "Preference saved",

	"设置已在其他位置更新。请放弃修改后重试。": "Settings changed elsewhere. Discard your draft and try again.",

	"设置或查看长期任务目标": "Set or view the goal for a long-running task",

	"访达": "Finder",

	"访问模式，当前：{name}": "Access mode, current: {name}",

	"诊断": "Diagnostics",

	"试试其他方式": "Try another way",

	"该 API 密钥格式错误，请检查。": "This API key is not in a valid format. Please check it.",

	"该提供商没有列出任何模型，请手动添加。": "The provider listed no models. Add them by hand.",

	"该插件已安装。如需升级，请卸载后重新安装": "This plugin is already installed. To upgrade it, uninstall it and install it again",

	"该插件当前未加载，暂时无法配置。": "This plugin is not loaded, so it cannot be configured right now.",

	"该插件随 DSH 提供，升级 DSH 即可获得新版本": "This plugin ships with DSH; upgrading DSH updates it",

	"该格式文件暂时无法预览": "Preview is not available for this file type yet.",

	"该路径不存在或不是有效的插件包": "The path does not exist or is not a valid plugin package",

	"该路径不是普通文件，没有可显示的内容": "Not a regular file, nothing to display.",

	"该问题已结束，结果见下方对话": "This question is closed; its outcome is in the conversation below.",

	"详细": "Detailed",

	"语言": "Language",

	"说明": "Instructions",

	"请使用 http 或 https 地址，且不要包含用户名、密码或 # 片段": "Use an http or https address without a user name, password, or # fragment.",

	"请先填写 API 地址，再获取。": "Enter the base URL first, then fetch.",

	"请先完成这道问题。": "Please complete this question first.",

	"请先展开右侧栏": "Expand the right sidebar first",

	"请先打开一个会话": "Open a session first",

	"请先打开原会话完成迁移，再创建分支": "Open the original session to complete migration before creating a branch.",

	"请先打开页面": "Open a page first",

	"请先登录 DeepSeek，并确认请求地址支持账号认证。": "Sign in to DeepSeek and ensure the request destination supports account authentication.",

	"请先聚焦右侧面板": "Focus a right sidebar pane first",

	"请先选择一个会话": "Select a session first",

	"请先选择会话": "Select a session first",

	"请先选择工作区": "Choose a workspace first.",

	"请卸载后重新安装与当前 DSH 兼容的版本。": "Uninstall it and install a version compatible with this DSH.",

	"请同时按下 Command、Ctrl 或 Alt 修饰键。": "Include Command, Ctrl, or Alt in the combination.",

	"请在浏览器中继续": "Continue in your browser",

	"请填 1–50 的整数；留空表示使用默认值。": "Enter an integer from 1 to 50, or leave blank to use the default.",

	"请填写兼容 Anthropic Messages 协议的 API 地址。": "Use an API endpoint compatible with Anthropic Messages.",

	"请填数字；留空表示使用默认值。": "Enter a number, or leave blank to use the default.",

	"请安装与当前 DSH 兼容的插件版本。": "Install a plugin version compatible with this DSH.",

	"请尝试其他安装来源。": "Try another installation source.",

	"请替换为实际的 Git 仓库地址": "Replace this with the actual Git repository address.",

	"请替换为本机插件目录的实际路径": "Replace this with the actual path to your local plugin directory.",

	"请求 #{request}": "Request #{request}",

	"请求 #{request} · 压缩": "Request #{request} · Compaction",

	"请求 {request}，": "Request {request}, ",

	"请求 {request}，压缩": "Request {request}, compaction",

	"请求计时": "Request Timing",

	"请求选项 JSON": "Request options JSON",

	"请确认插件来源可信。插件在本机以你的权限运行，来源不明的插件可能损坏 DeepSeek Harness，或读取和泄露你的数据。": "Install only plugins you trust: they run with your permissions and can damage DeepSeek Harness or leak your data.",

	"请输入 5 字段的 cron 表达式，例如 0 9 * * 1-5": "Enter a five-field cron expression, for example 0 9 * * 1-5.",

	"请输入 API 密钥后继续。": "Enter an API key to continue.",

	"请输入 API 密钥；留空则保持已存储的密钥。": "Enter the API key, or leave the field empty to keep the stored one.",

	"请输入 API 密钥；若该提供商以其他方式鉴权，可以留空。": "Enter the API key, or leave the field empty if this provider authenticates another way.",

	"请输入不小于 0 的整数。": "Enter a whole number of 0 or more.",

	"请输入不小于 1 的整数。": "Enter a whole number of 1 or more.",

	"请输入不超过 120 个字符的任务名称": "Enter a task name of at most 120 characters.",

	"请输入以 http:// 或 https:// 开头的地址": "Enter an address starting with http:// or https://",

	"请输入任务内容": "Enter a task instruction.",

	"请输入地址。": "Enter an address.",

	"请输入有效的 HTTP 或 HTTPS 地址。": "Enter a valid HTTP or HTTPS URL.",

	"请输入有效的 IANA 时区，例如 Asia/Shanghai": "Enter a valid IANA time zone, for example Asia/Shanghai.",

	"请输入有效的包名或地址": "Enter a valid package name or address.",

	"请输入有效的日期和时间，或检查时间字段": "Enter a valid date and time, or check the timing fields.",

	"请输入至少 1 分钟的间隔": "Enter an interval of at least 1 minute.",

	"请输入至少 1 小时的间隔": "Enter an interval of at least 1 hour.",

	"请输入至少 60 秒的间隔": "Enter an interval of at least 60 seconds.",

	"请选择一个选项或填写自定义答案。": "Please select an option or enter a custom answer.",

	"请选择未来的日期和时间": "Choose a date and time in the future.",

	"请选择模型": "Select model",

	"请重启 DSH 使更改生效。{reason}": "Restart DSH to apply the change. {reason}",

	"请重新登录后继续操作。": "Sign in again to continue.",

	"读取": "Read",

	"读取中…": "Reading…",

	"读取事件": "Read event",

	"读取任务输出": "Read job output",

	"读取团队任务": "Read team task",

	"读取图片": "Read image",

	"读取失败：{message}": "Read failed: {message}",

	"读取子会话后才能确定是否可继续。": "Read the child session to determine whether it can be continued.",

	"读取插件清单失败：{message}": "Reading the plugin inventory failed: {message}",

	"读取终端": "Read terminal",

	"调整事件详情宽度": "Resize event details",

	"调用": "Calls",

	"调用 ID": "Call ID",

	"调用结果": "Recorded result",

	"负责人": "Owner",

	"账号与余额": "Account",

	"账号菜单": "Account menu",

	"账号资料暂不可用": "Account details are not available yet.",

	"资源使用与费用": "Resource usage and cost",

	"赠金余额": "Granted balance",

	"赠金已到账": "Bonus credited",

	"超出部分会转存到临时文件，而不是被丢弃。": "Output beyond this spills to a temporary file rather than being lost.",

	"跟随系统": "System",

	"跨会话召回": "Session recall",

	"路径含有无法引用的字符，请改名后再试": "The path contains characters a reference cannot carry; rename it and try again",

	"跳转到第 {turn} 轮": "Jump to turn {turn}",

	"跳过": "Skip",

	"跳过设置？": "Skip setup?",

	"轨迹": "Trajectory",

	"轨迹工具栏": "Trajectory toolbar",

	"轨迹时间线": "Trajectory timeline",

	"轮次之间": "Between turns",

	"轮次导航": "Turn navigation",

	"软件包": "Package",

	"载入历史…": "Loading history…",

	"辅助模型在一次 Messages 请求内最多可执行的搜索次数，仅适用于 Messages API。": "How many searches the auxiliary model may run within one Messages request. Applies only to the Messages API.",

	"输入 API 密钥": "Enter your API key",

	"输入 HTTP(S) 地址": "Enter an HTTP(S) address",

	"输入 HTTP(S) 地址开始浏览": "Enter an HTTP(S) address to start browsing",

	"输入 Schema": "Input schema",

	"输入你的答案": "Type your answer",

	"输入插件的包名、GitHub 仓库地址或本地目录路径。": "Enter the plugin's package name, GitHub repository address, or local directory path.",

	"输入目标，智能体将持续执行": "describe the objective for a long-running task",

	"输入类型": "Input types",

	"输入缓冲区已满，请重新连接后重试。": "The input buffer is full. Reconnect and try again.",

	"输出 Schema": "Output schema",

	"输出 token 数不可用": "Output tokens unavailable",

	"输出已截断": "Output truncated",

	"输出速度（TPS）": "Tokens per second (TPS)",

	"过大": "too large",

	"运行": "Run",

	"运行 Cordis 插件": "Run Cordis Plugin",

	"运行中 {count}": "Running {count}",

	"运行中…": "Running…",

	"运行了代码": "Ran code",

	"运行失败": "Run failed",

	"运行工作流": "Run workflow",

	"运行循环工作流": "Run ralph loop",

	"运行控制在左下角设置上方的 Cordis 面板": "Run controls live in the Cordis panel above Settings",

	"运行时间": "Run time",

	"运行状态": "Status",

	"运行限制": "Limits",

	"返回": "Back",

	"返回 DeepSeek Harness": "Back to DeepSeek Harness",

	"返回 {name}": "Back to {name}",

	"返回插件": "Back to plugins",

	"返回编辑": "Back to editing",

	"还没有安装任何插件。": "No plugins are installed yet.",

	"还没有定义任何插件": "No plugins defined yet",

	"还没有插件市场": "No plugin markets yet",

	"还没有自动化任务，在会话中创建的任务会显示在这里": "No tasks yet. Tasks created in your sessions appear here.",

	"这不是一个目录。": "That is not a directory.",

	"这不是文件或目录，没法打开。": "Not a file or a directory, so it cannot be opened.",

	"这个 profile 只在启动时应用更改。": "This profile applies changes only at startup.",

	"这个 profile 没有启用 HMR，正在使用的包要停止后用 dsh plugin 卸载": "This profile runs without HMR; stop it and uninstall the package with dsh plugin.",

	"这个会话没有工作区目录。": "This session has no workspace directory.",

	"这个包不属于当前 profile，或者是插件管理所需的组件": "This package is not owned by the profile, or plugin management needs it.",

	"这个包已经安装；要安装其他版本，请先卸载它": "This package is already installed; uninstall it before installing another version.",

	"这个包没有声明组合包，不能作为插件管理": "This package declares no bundle, so it cannot be managed as a plugin.",

	"这个包没有声明组合包，无法作为插件安装：{reason}": "This package declares no bundle, so it cannot be installed as a plugin: {reason}",

	"这个地址无效或过长。": "That address is invalid or too long.",

	"这个插件与当前 DSH 版本不兼容，运行它可能导致崩溃或数据丢失。": "This plugin is incompatible with the running DSH version; running it may cause crashes or data loss.",

	"这个插件包不包含任何组件。": "This plugin pack contains no components.",

	"这个目录不在了。可能已被移动或删除。": "That directory is gone. It may have been moved or deleted.",

	"这个目录在工作区之外，侧栏不会读取它。": "That directory is outside the workspace, so the sidebar will not read it.",

	"这只会影响工作过程的展示方式，不会影响 DeepSeek Harness 的工作能力。": "This only changes how progress is shown, not what DeepSeek Harness can do.",

	"这张卡片打开期间，这些设置已被其他地方改动。请关闭后重新打开，在当前值上编辑。": "Someone else changed these settings while this card was open. Close it and reopen to edit the current values.",

	"这条反馈已在别处改动，已显示最新状态": "This feedback changed elsewhere; the latest state is shown",

	"这条通知触发了本轮回复。": "This notification triggered this response.",

	"这类内容还没有可用的查看方式。": "Nothing here can view this kind of content yet.",

	"这轮改动的内容已不可用": "The contents of this turn’s changes are no longer available",

	"这道问题当时被跳过。": "This question was skipped.",

	"进入创造模式，制作属于你的 DSH 插件": "Enter Creator mode and make your own DSH plugin",

	"进入应用": "Open app",

	"进入或退出计划模式": "Enter or leave plan mode",

	"进入目录": "Browse folder",

	"进程 ID": "Process ID",

	"进程已退出（{code}）": "Process exited ({code})",

	"进程组": "Process group",

	"进行中的回合": "The turn in progress",

	"进行中的目标": "Ongoing Goal",

	"连接 GitHub 超时": "GitHub connection timed out",

	"连接中断，正在重试，点击立即重连": "Reconnecting, reconnect now",

	"连接中转站、自部署服务或其他兼容 OpenAI / Anthropic 协议的接口，需填写 API 地址、协议和模型。": "Connect a relay, a self-hosted server, or any other OpenAI- or Anthropic-compatible endpoint by its base URL, protocol, and models.",

	"连接已断开。": "Disconnected.",

	"连接异常，刷新重试": "Disconnected",

	"连接异常，点击立即重连": "Disconnected, reconnect now",

	"连接成功": "Connected",

	"追踪事件": "Trace event",

	"追踪会话": "Trace session",

	"退出全屏": "Exit fullscreen",

	"退出登录": "Sign out",

	"退出登录不会丢失任何数据，你仍可以登录此账号。": "Signing out will not delete any data. You can sign in to this account again.",

	"退出码": "Exit code",

	"退出计划模式失败": "Failed to exit plan mode",

	"适应宽度": "Fit width",

	"选择 Agent 的工具和工作方式。日常任务用「标准模式」，扩展 DSH 的能力用「创造模式」。": "Choose the agent’s tools and how it works. Use Standard mode for everyday tasks, or Creator mode to add capabilities to DSH.",

	"选择 Shell": "Choose shell",

	"选择一个工作区开始": "Choose a workspace to start",

	"选择何时自动收起工作步骤": "Choose when to automatically collapse work details",

	"选择工作区": "Choose workspace",

	"选择希望看到多少工具调用细节": "Choose how much detail to show for tool calls",

	"选择性能与用量信息展示的详细程度": "Choose how much performance and usage information to show",

	"选择新任务使用的 Agent 预设": "Choose the agent preset for your new task",

	"选择新会话的默认权限模式": "Choose the default permission mode for new sessions",

	"选择本会话使用的模型": "Select the model for this conversation",

	"选择模型，当前 {model}": "Select model, current {model}",

	"选择模型，当前 {model}，推理等级 {effort}": "Select model, current {model}, reasoning effort {effort}",

	"选择添加插件方式": "Choose how to add a plugin",

	"选择缩放比例": "Choose zoom",

	"选择菜单项": "Select menu item",

	"选择要查看的 Agent 预设": "Choose the agent preset to inspect",

	"选择要查看的文件": "Choose the file to review",

	"选择要添加的模型": "Choose models to add",

	"选项": "Options",

	"逐行对比超时，按整个文件替换显示": "Line comparison timed out; shown as a whole-file replacement",

	"通用设置": "General",

	"部分模型提供方暂时无法加载；已保存的选择仍可移除。": "Some model providers could not be loaded; saved choices remain removable.",

	"配置 DeepSeek 官方模型，即可开始使用。": "Configure the official DeepSeek provider to start building.",

	"配置 {name}": "Configure {name}",

	"配置状态": "Configuration",

	"重命名": "Rename",

	"重命名会话": "Rename session",

	"重命名工作区": "Rename workspace",

	"重复": "Repeat",

	"重复间隔": "Repeat every",

	"重新加载": "Reload",

	"重新启动 Harness": "restart Harness",

	"重新登录": "Sign in again",

	"重新读取": "Reload",

	"重新读取文件": "Read the file again",

	"重新载入": "Reload",

	"重新连接": "Reconnect",

	"重新连接中": "Reconnecting",

	"重新选择": "Choose again",

	"重试": "Retry",

	"重试上传 {name}": "Retry uploading {name}",

	"重试保存": "Retry save",

	"重试延迟": "Retry delay",

	"重试延迟：": "Retry delay: ",

	"重试恢复终端": "Retry terminal recovery",

	"重试更新": "Retry update",

	"重试本页面同步": "Retry this page",

	"链接已复制": "Link copied",

	"错误": "Error",

	"附件": "Attachments",

	"附加内容块": "Extra content block",

	"限制 Agent 创建子智能体的递归层级。": "Limits how many levels of Subagents an Agent can create.",

	"限制每条命令最多能跑多久、最多输出多少内容。": "Limit how long each command may run and how much it may output.",

	"随 DSH 提供": "Provided by DSH",

	"隐藏会话面板": "Hide session panel",

	"隐藏密钥": "Hide secret",

	"隐藏已归档": "Hide archived",

	"需以小写字母开头，之后可用小写字母、数字和短横线。": "Start with a lowercase letter; then lowercase letters, digits, and dashes.",

	"需要允许安装脚本": "Install scripts need permission",

	"需要先登录 DeepSeek 账号。": "Requires signing in to DeepSeek.",

	"需要迁移": "Migration required",

	"面板全屏／退出全屏": "Toggle panel fullscreen",

	"页面": "Page",

	"页面加载失败 ({code}): {description}": "Page load failed ({code}): {description}",

	"页面加载失败；请刷新重试或在系统浏览器中打开。": "The page could not load; reload or open it in the system browser.",

	"页面已切换，请重新聚焦": "The page changed; focus it again",

	"页面已跳转；当前载体无法读取新的 URL。": "The page navigated; this carrier cannot read its new URL.",

	"顺序调整": "Reordered",

	"预发布": "Prerelease",

	"预览": "Preview",

	"预览器 {name} 不可用": "The {name} preview is unavailable.",

	"预览版": "Preview",

	"预览版说明": "Preview Notice",

	"预设中启用": "Via presets",

	"频率": "Frequency",

	"首 token {ttft} · 解码 {decoding}": "TTFT {ttft} · Decoding {decoding}",

	"首 token 平均（TTFT）": "Avg time to first token (TTFT)",

	"首 token 延迟": "TTFT",

	"首 token 时间不可用": "First token unavailable",

	"首次记录": "Initial list",

	"默认": "Default",

	"默认关闭，搜索通过 DeepSeek Messages 完成。新版 Web 搜索 API 功能与计费详见": "Off by default: search runs through DeepSeek Messages. For the new Web Search API's features and pricing, see the ",

	"默认安装源": "Default registry",

	"默认工作区": "Default workspace",

	"默认浏览器": "Default Browser",

	"默认顺序": "Default order",

	"（仅工具调用）": "(tool call only)",

	"（其中推理 {tokens}）": " ({tokens} reasoning)",

	"（发送输入）": "(send input)",

	"（无工作目录）": "(no cwd)",

	"（无输出）": "(no output)",

	"（系统）": " (system)",

	"，手动打开登录页完成登录。": ", then open it in your browser to finish signing in.",
}

// Package-scoped translations for globally ambiguous Chinese strings.
var officialEnglishByPackage = map[string]map[string]string{
	"dsh-client-locale": {
		"… 已截断，共 {total} 字符": "… truncated at {total} characters",

		"上一步": "Previous",

		"保存": "Save",

		"已截断": "Truncated",

		"提交": "Submit",

		"收起": "Collapse",

		"自动换行": "Wrap lines",
	},
	"dsh-client-ui-agent-preset": {
		"内置": "Built-in",
	},
	"dsh-client-ui-approval": {
		"拒绝": "Reject",
	},
	"dsh-client-ui-chat": {
		"{minutes}分{seconds}秒": "{minutes}m{seconds}s",

		"… 已截断，共 {total} 字符": "… truncated, {total} characters total",

		"分": "m ",

		"对话": "Chat",

		"小时": "h ",

		"工具已更新": "Tools updated",

		"已完成": "Completed",

		"已截断": "truncated",

		"已移除": "removed",

		"思考": "Think",

		"指令": "Command",

		"秒": "s",

		"系统提示词": "System prompt",

		"缓存写入": "Cache write",

		"缓存读取": "Cached input",

		"自动化任务": "Automation task",

		"输出": "Output",

		"运行中": "Running",
	},
	"dsh-client-ui-commands": {
		"指令": "Commands",
	},
	"dsh-client-ui-conversation": {
		"{count} 个后台任务": "{count} background jobs",

		"上下文": "Context",

		"任务 ID": "Job ID",

		"取消编辑": "Cancel editing",

		"图片": "Image",

		"层级": "Depth",

		"工具调用": "Tool call",

		"已中断": "interrupted",

		"已关闭": "Closed",

		"已结束": "closed",

		"已继续工作，仍可回答": "continued; answer still available",

		"文件": "File",

		"未运行": "Inactive",

		"模型": "Model",

		"版本": "Revision",

		"移除": "Removed",

		"等待回答": "waiting",

		"系统提示词": "System prompt",

		"网页搜索": "Search",

		"轮次": "Turn",

		"输入": "IN",

		"输出": "OUT",

		"运行中": "Running",

		"退出码 {code}": "exit code {code}",
	},
	"dsh-client-ui-cordis": {
		"已移除": "Removed",

		"待审批": "Awaiting approval",

		"拒绝": "Decline",

		"版本": "Version",

		"移除": "Remove",

		"运行中": "Running",
	},
	"dsh-client-ui-deliverables": {
		"已中断": "Interrupted",

		"收起": "Collapse",

		"文件": "File",

		"自动换行": "Line wrap",
	},
	"dsh-client-ui-goal": {
		"取消编辑": "Cancel edit",
	},
	"dsh-client-ui-input-trigger": {
		"子智能体": "Subagents",

		"指令": "Commands",
	},
	"dsh-client-ui-jobs": {
		"{minutes}分{seconds}秒": "{minutes}m {seconds}s",

		"已取消": "cancelled",

		"收起": "Collapse",

		"运行中": "running",

		"进行中": "Running",

		"退出码 {code}": "exit {code}",
	},
	"dsh-client-ui-model-selection": {
		"推理等级": "Effort",

		"模型": "Model",
	},
	"dsh-client-ui-open-in-app": {
		"终端": "Terminal",
	},
	"dsh-client-ui-permission-presets": {
		"不可用": "Unavailable",

		"权限": "Permission",
	},
	"dsh-client-ui-plan": {
		"计划": "Plan",
	},
	"dsh-client-ui-plugin-manager": {
		"内置": "Built in",

		"刷新": "Refresh",

		"已关闭": "Off",

		"已取消": "Cancelled",

		"已完成": "Done",

		"插件": "Plugins",

		// locales.ts:11 settingsEntry: '插件管理' → 'Plugins' (the settings nav row).
		"插件管理": "Plugins",

		"收起": "Collapse",

		"未运行": "Not running",

		"运行中": "Running",

		"退出码 {code}": "exit code {code}",
	},
	"dsh-client-ui-plugin-market": {
		"刷新": "Refresh",

		"提交": "Commit",

		"版本": "Versions",

		"移除": "Remove",
	},
	"dsh-client-ui-reference": {
		"子智能体": "Subagents",

		"对话": "Sessions",

		"工作区": "Workspace",
	},
	"dsh-client-ui-schedule": {
		"任务 ID": "Task ID",

		"保存中…": "Saving…",

		"分": "Minute",

		"刷新": "Refresh",

		"已结束": "Inactive",

		"收起": "Collapse",

		"自动化任务": "Automation tasks",
	},
	"dsh-client-ui-settings-account": {
		"上一步": "Back",
	},
	"dsh-client-ui-settings-agent-loop": {
		"保存": "Save",

		"保存中…": "Saving…",

		"恢复默认": "Reset to default",
	},
	"dsh-client-ui-settings-models": {
		"保存": "Apply",

		"图片": "Image",

		"推理等级": "Reasoning levels",
	},
	"dsh-client-ui-settings-plugin-inventory": {
		"未运行": "Not running",

		"运行中": "Running",
	},
	"dsh-client-ui-settings-shell": {
		"保存": "Save",

		"保存中…": "Saving…",

		"恢复默认": "Reset to default",

		"终端": "Shell",
	},
	"dsh-client-ui-settings-subagent": {
		"保存": "Save",

		"保存中…": "Saving…",

		"子智能体": "Subagent",

		"恢复默认": "Reset to default",
	},
	"dsh-client-ui-settings-web-search": {
		"保存": "Save",

		"保存中…": "Saving…",

		"恢复默认": "Reset to default",

		"网页搜索": "Web search",
	},
	"dsh-client-ui-shortcuts": {
		"恢复默认": "Restore default",

		"移除": "Remove",
	},
	"dsh-client-ui-sidebar": {
		"新会话": "New Session",
	},
	"dsh-client-ui-sidebar-browser": {
		"刷新": "Reload",
	},
	"dsh-client-ui-sidebar-files": {
		"文件":                       "Files",
		"请输入名称或相对路径。":              "Enter a name or relative path.",
		"路径不能包含 NUL 字符。":           "The path cannot contain a NUL character.",
		"请使用相对于工作区的路径。":            "Use a path relative to the workspace.",
		"路径不能包含 . 或 .. 段。":         "The path cannot contain . or .. segments.",
		"路径不能包含通配符 * ? [ ] { } !。": "The path cannot contain wildcards * ? [ ] { } !.",
	},
	"dsh-client-ui-sidebar-terminal": {
		"不可用": "Unavailable",

		"终端": "Terminal",
	},
	"dsh-client-ui-subagent": {
		"{minutes}分{seconds}秒": "{minutes}m {seconds}s",

		"已完成": "completed",
	},
	"dsh-client-ui-trajectory": {
		"上下文": "CONTEXT",

		"不可用": "Not available",

		"压缩": "Compaction",

		"层级": "Hierarchy",

		"已完成": "Completed",

		"插件": "Plugin",

		"模型": "Model",

		"目标": "Goal",

		"系统提示词": "System Prompt",

		"缓存写入": "Cache created",

		"缓存读取": "Cached",

		"自动换行": "Wrap lines",

		"输入": "Input",

		"输出": "Output",
	},
	"dsh-client-ui-user-questions": {
		"已继续工作，仍可回答": "Work continued — you can still answer",

		"拒绝": "Refuse",

		"计划待审": "Plan review",
	},
	"dsh-client-ui-action-cards": {
		"已忽略": "Dismissed",

		"展开": "Show more",

		"收起": "Show less",

		"暂不需要": "Not now",

		"暂时无法执行，请到插件页面查看": "This action is unavailable. Check the plugin in Plugins.",

		"暂时无法确认结果，请重新连接并查看卡片状态后再重试": "Could not confirm the result. Reconnect and check the card before retrying.",
	},
	"dsh-client-ui-creation-recommendations": {
		"个性化页面": "Personalized pages",

		"创建": "Create",

		"创建方式与 token 消耗": "How creation works and token usage",

		"创建可能耗时较长，并消耗大量 token": "Creation may take a while and use a large number of tokens.",

		"添加到": "Add to",

		"右侧栏": "Right sidebar",

		"会话 Tab": "Session tab",

		"全局页面": "Global page",

		"自行撰写": "Write your own",

		"在当前会话旁查看": "View alongside this conversation",

		"与「对话」「轨迹」并列": "Open beside Chat and Trajectory",

		"从左侧入口打开": "Open from the left sidebar",

		"描述你希望放在哪里": "Describe where you want it",

		"你希望放在哪里？": "Where should it appear?",

		"例如：在左侧加一个入口，打开全屏日历": "For example, a left sidebar entry that opens a full-page calendar",

		"开始创建…": "Starting…",

		"展开内容": "View all content",

		"收起内容": "Collapse content",

		"点击「创建」后在后台运行，你可以继续聊天": "Click Create to start in the background. You can keep chatting here.",

		"用创造模式制作新页面，可随时移除": "Creator mode builds a new page you can remove at any time.",

		"暂不需要": "Not now",

		"预填内容": "Starts with",
	},
	"dsh-client-ui-file-actions": {
		"下载": "Download",

		"下载完成": "Download complete",

		"另存为…": "Save as…",

		"复制图片": "Copy image",

		"已保存": "Saved",

		"已复制": "Copied",

		"无法保存文件，请检查源文件和目标位置后重试": "Could not save. Check the source and destination, then retry.",

		"无法复制，请检查内容是否可用后重试": "Could not copy. Check that the content is available, then retry.",
	},
	"dsh-client-ui-plugin-recommendations": {
		"启用": "Enable",

		"启用后可在所有会话中使用": "Available in all conversations when enabled",

		"官方": "Official",

		"暂不需要": "Not now",

		"推荐插件": "Recommended plugin",

		"查看详情：{title}": "View details: {title}",

		"无法读取插件信息，请重试。": "Could not load this plugin’s details. Try again.",

		"重试": "Try again",

		"这个插件当前无法启用，请在插件页检查。": "This plugin cannot be enabled now. Check Plugins.",

		"已在插件页开启，可查看详情了解运行状态": "Already selected in Plugins. Open details to check its runtime status.",
	},
	"dsh-client-ui-skill": {
		"加载技能": "Skill",

		"正在加载 skill": "Loading skill",

		"skill 加载失败": "Skill load failed",

		"skill 加载已中止": "Skill load stopped",

		"说明": "Instructions",
	},
	"dsh-client-ui-workflow-run": {
		"已中断": "Interrupted",

		"已中断 {count}": "Interrupted {count}",

		"已取消": "Cancelled",

		"已取消 {count}": "Cancelled {count}",

		"已完成": "Completed",

		"已完成 {count}": "Completed {count}",

		"失败": "Failed",

		"失败 {count}": "Failed {count}",

		"未分阶段": "Unphased",

		"没有启动成员": "No members started",

		"空成员名": "Empty member name",

		"空阶段名": "Empty phase name",

		"运行中": "Running",

		"运行中 {count}": "Running {count}",
	},
	"dsh-client-ui-workspace": {
		"工作区": "Workspaces",

		"已完成": "Completed",

		"待审批": "Approval",

		"收起": "Show less",

		"等待回答": "Waiting for answer",

		"进行中": "Running",
	},
}

// END GENERATED OFFICIAL STRINGS
