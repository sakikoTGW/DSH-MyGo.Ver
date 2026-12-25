# 检查 MyGo 连接的 DSH

这个工具在独立的临时目录中测量 MyGo 的 native-desktop 配置，只运行本机已有的 DSH。选择可信的安装目录，使用与该版本配套的 Node。它会运行安装中的插件代码。临时工作区、只读权限和清理过的环境变量不能替代操作系统沙箱。

## 重跑

在仓库根目录运行下面的 PowerShell 命令。使用新的输出目录，以便保留之前的基线。

```powershell
$node = '.research/node-v24.24.0-win-x64/node.exe'
& $node tools/dsh-profile/index.mjs .research/runtime-030rc4 .research/survey-current
& $node tools/dsh-profile/index.mjs .research/runtime-030rc4 .research/survey-next .research/survey-current/report.json
& $node --test tools/dsh-profile/observe.test.mjs tools/dsh-profile/report.test.mjs
```

第二行生成基线。第三行演示对照，比较升级时应将运行时目录换成候选安装。打开输出目录内的 `index.html`，可离线搜索、点击服务的提供方和依赖方。附带 `report.json` 和四份 CSV。提供基线时另有 `changes.json`。同一 ID 的模块名、状态、提供的服务或绑定关系改变也会记录。预设比较保留条目顺序。对照不会比较绝对计时。

## 对照启动期间的安装包读取

Windows 下可用同一份官方 DSH 和配套 Node，交替测量常规文件读取与 MyGo 的启动读取缓存。以下示例中的 `$sdk` 指向已解包的 DSH 根目录，`$primary` 指向对应版本的 `primary-runtime`。输出路径须为新文件。

```powershell
& (Join-Path $primary 'dependencies/node/bin/node.exe') tools/dsh-profile/paired-startup.mjs $sdk $primary .research/paired-startup.json 3
```

两组使用同一个空工作区和同一套原生桌面配置，每次启动使用全新的状态目录。先预热一对，再每轮交替顺序。计时从创建进程前开始，到收到 Host 的 `ready` 为止。随后通过本机模型替身实际发送一轮，核验完整 Host 条目、预设、工具定义、分支和退出。加载环境的工具必须在列，且不应提前展开环境。任一检查不符就中止。该测试只比较同一个 Host 的两种读取方式，不测量两款桌面软件的界面速度。

用同一个运行时分别生成关闭和默认策略的报告。`--no-boot-cache` 只修改临时测量副本，和 Node 的磁盘编译缓存开关独立。比较 `report.json` 的 `plain` 各次记录，`bootCache` 表示本次是否实际接入了临时读取接口。未验证的 DSH 入口在两组中都应为 `false`。历史快照缺少该字段时无法据此判断。

```powershell
& $node tools/dsh-profile/index.mjs --no-boot-cache .research/runtime-030rc4 .research/survey-no-boot-cache
& $node tools/dsh-profile/index.mjs .research/runtime-030rc4 .research/survey-default .research/survey-no-boot-cache/report.json
```

观察 `phases.ready` 和 `phases.extensions - phases.history`，同时确认插件结构和两次清单读取结果一致。测量使用 Node 进程内的 `performance.now()`，与父进程从启动 Node 开始的[实测记录](../../benchmarks/2026-12-20/dsh-profile/README.md#windows-启动期间的重复读盘)口径不同。

## 升级前的快速检查

```powershell
& $node tools/dsh-profile/upgrade.mjs .research/runtime-022 .research/runtime-030rc4 .research/changes.json
```

两个安装各启动一次隔离 Host，读取实际服务、预设、活动客户端模块，跳过 CPU 和堆采样。最后的文件名可省略，指定后会覆盖该文件。输出中的 `+`、`-`、`~` 分别代表新增、删除、变化。模块改名或可选依赖调整会列出供审阅。启动必需服务缺失、主依赖未绑定、已启用的 Host 插件失败、标准预设不再默认、基础预设或聊天和轨迹模块缺失都会使检查失败。若 Cordis 接口变化导致采集失败，先检查探针是否适配。实际请求、插件切换和历史读写请用[跨版本验证](../../docs/dsh-overlay.md#跨版本验证)。

## 测量约定

- 每次完整运行串行启动十个一次性 Host，复用同一次测量的临时配置。空配置一次，此后按普通、依赖跟踪、资源采样的顺序重复三次。不存在两个同时工作的测量 Host。每个子进程最长运行 120 秒，退出后删除临时目录。没有生产凭据、用户历史或第三方用户插件，也不发送模型请求。
- Windows 默认跟随单 Host 开发版，关闭 Node 磁盘编译缓存。对照旧策略时运行 `node tools/dsh-profile/index.mjs --compile-cache .research/runtime-030rc4 .research/survey-with-cache`。这会在临时目录生成并复用编译缓存，保留用户目录不变。报告中的缓存刷新列取自 `ready − flush`，这段时间已包含在总耗时内。历史快照没有对应时间点时显示横线。
- `measure.mjs` 按当前 MyGo 的桥生成临时副本。启动阶段以 Node 的 `performance.now()` 为准，终点在桥发送 ready 前。普通轮次不挂接 Loader 或启用分析器。就绪后等待约 1.6 秒，再读取两次 `listBundles` 与 `listPlugins`，每次两项并发。此处直接调用 Host 服务，计时不含前端渲染和桥传输。
- 跟踪轮次在一次性进程里观察 Cordis Entry.init 返回的原有 Promise。跨度从首次调度到首次 fiber.await 完成，包含模块导入、等待依赖和并行工作。握手时记录活动条目，约 1.6 秒后读取官方清单和实时服务绑定。主实例与子实例分开计数，同级的相同服务、提供方组合去重。按 committed 中实际实现的所属 fiber 确定提供方，保留隔离作用域。`(runtime)` 指根上下文或清单外服务，空提供方代表未绑定。动态 ctx.get、事件监听、远程调用、懒加载路径与插件代码内部行为无法从该图完全推断。
- 启动依赖链从当前桥明确检查的 sessionController、typertGateway、clientModules 出发，沿三者已绑定的主依赖反向遍历。它是可证明的一部分，不能单独用作可裁剪清单。管理器保护标记按当前安装中 PROTECTED_PLUGINS 精确匹配模块名。别名、不可寻址项及安装包本身可能另有保护。
- 资源轮次使用 V8 Inspector，从 bootstrap 前到 ready 前每 1,000 微秒请求一次 CPU 采样，V8 分配采样间隔为 16 KiB。将 CPU 命中与存活分配归到栈上最近的包，Node 内部帧可能继承上层包，无法判断时保留未归属项。函数表是包含该函数的调用栈比例，每个命中只对同一包的同名函数计一次。不同函数会重叠，不能相加。分配采样不含全部外部内存，峰值和独占常驻量仍需单独实验。
- 每个包统计三轮中位数。某轮无样本按零计，极小值会四舍五入。CSV 中没有数字表示没有可关联样本。按条目展示的同一包成本会重复，按包汇总请用 packages.csv。RSS、JS 堆和 external 的原始单位是字节，CPU user/system 的原始单位是微秒。首次只代表空应用缓存，不控制文件系统缓存或杀毒软件。
- 脚本检查三轮图结构一致性及服务归属。桥接入口、Loader 结构或服务命名有变化时，应先核对测量方法。观察失败、Host 失败和清单不一致不能解释为兼容或不兼容。升级验收还需运行项目已有的登录、工具、历史、分支、插件启停及前端交互测试。
