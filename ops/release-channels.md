# DSH-MyGo 发布与更新体系

三条通道共用一套更新代码，区别只在构建目标、数据目录和更新源。正式版和本地测试版可以同时运行。

| 通道 | 用途 | 更新源 | 数据目录 | 应用身份 |
| --- | --- | --- | --- | --- |
| `stable` 正式版 | 日常使用 | GitHub Release `stable` 的 `latest.json`，只换桌面程序 | `%APPDATA%\DSH-MyGo`（安装版）或 exe 旁 `DSH-MyGo-data` | `DSH-MyGo` |
| `nightly` 开发版 | 提前验证 | GitHub Release `nightly` 的 `latest.json`，只换桌面程序 | 同上，按用户选择切换渠道 | `DSH-MyGo` |
| 本地测试端 | 测试当前源码实现 | `http://127.0.0.1:8765/latest.json`，只换 exe | `.research/test-channel/data` | `DSH-MyGo-Test` |

版本分两条：应用版本（`0.1.0`、`0.1.0-beta.2`，每个产物一个）和 DSH 内核版本（`0.3.0-rc.4`，由 `ops/release-runtime` 锁定）。整包名把两者写在一起，例如 `DSH-MyGo-0.2.3-beta.1+dsh-0.3.0-rc.4-windows-amd64.zip`。桌面程序更新不改变内核；需要换内核时发布新的内核包，客户端按兼容范围自行取用。

## 1. 本地测试端

首次构建并启动：

```powershell
.\scripts\test-channel.ps1 -Action fresh -Reset
```

窗口标题和进程名是 `DSH-MyGo-Test`，与已安装的正式版互不干扰。脚本会自动：

- 用当前工作区构建测试 exe；
- 生成 `format=shell` 的本地清单；
- 在 8765 端口启动静态更新源；
- 用独立数据目录启动测试端。

发布一个测试更新，但在更新前不替换正在运行的 exe：

```powershell
.\scripts\test-channel.ps1 -Action update -Version 0.0.0-test.2
```

然后在测试端窗口里点「应用 → 检查更新」。更新框显示 `0.0.0-test.2`，下载校验后替换 exe 并重启；数据目录和 `DSH-MyGo-Test` 身份保持不变。

常用命令：

```powershell
.\scripts\test-channel.ps1 -Action status
.\scripts\test-channel.ps1 -Action run
.\scripts\test-channel.ps1 -Action serve
.\scripts\test-channel.ps1 -Action stop
```

测试端默认复用本机已安装的 DSH SDK 和 Node，不打整包，所以一次构建通常只需十几秒到几十秒。需要显式指定时：

```powershell
.\scripts\test-channel.ps1 -Action fresh -Runtime "E:\DSH-Tauri-data\dependencies\dsh-0.2.1-rc.5-41234040595" -Node "C:\Program Files\nodejs\node.exe"
```

本地更新源只监听 `127.0.0.1`，不对外提供服务。

## 2. 正式版

构建正式版整包和更新清单（不发布）：

```powershell
.\scripts\release.ps1 -Channel stable -Version 0.1.0 -NotesFile .\notes.md
```

产物（每次三个 zip，共用一个应用版本）：

```text
dist/releases/stable/0.1.0/
  DSH-MyGo-0.1.0-windows-amd64.zip                         桌面程序，只含 exe 和 DLL
  DSH-MyGo-runtime-dsh-<内核>-<SHA-256>-windows-amd64.zip   内核和 Node，zip 根即 runtime 内容
  DSH-MyGo-0.1.0+dsh-<内核>-windows-amd64.zip              整包：桌面程序加 runtime
  latest.json                                              format=app，指向桌面程序
  runtime.json                                             format=runtime-index，列出可用内核
  SHA256SUMS
  payload/                                                 latest.json 与安装器共用的解包目录
```

`latest.json` 只描述桌面程序；`runtime.json` 是内核索引：

```json
{"product":"DSH-MyGo","format":"runtime-index","target":"windows-amd64",
 "versions":[{"kernel":"0.3.0-rc.4","url":"...","sha256":"...","size":0,"minApp":"0.2.3-beta.1"}]}
```

没有内核的桌面程序启动时读 `runtime.json`，按 `minApp` 过滤后取最高版本，校验 SHA-256、解包到 `<数据目录>\runtimes\<内核>` 并重启；已装的内核直接复用，不再下载。`minApp` 由 `ops/release-runtime/package.json` 的 `mygo.minimumAppVersion` 声明（目前 `0.2.3-beta.1`），不是每次发布的 shell 版本。新目录会合并仍可用的旧内核项，`-PruneOldAssets` 保留最终 `runtime.json` 引用的 ZIP；同一内核由本次构建项覆盖以匹配可能被 `--clobber` 更新的哈希，无法安全合并的历史冲突会中止发布。`-Publish` 会先读取远端目录，网络或读取失败时不会发布覆盖。旧的整包（`format=bundle`）仍被接受，用于整包替换升级。

`latest.json` 里的下载地址指向 GitHub Release 的 `stable` 标签：

```text
https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/download/stable/
```

发布到 GitHub（需要已登录 `gh`，有 `repo` 权限；先 commit 并 push 这次发布的源码）：

```powershell
.\scripts\release.ps1 -Channel stable -Version 0.1.0 -NotesFile .\notes.md -Publish -PruneOldAssets
```

脚本会创建/更新 `stable` Release，先上传 zip 和 `SHA256SUMS`，再上传指向它的 `latest.json`，最后才清理旧 zip，并把 `stable` 标记为 Latest。发布说明末尾自动附上内核版本和源码提交。正式版客户端默认读取：

```text
https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/download/{channel}/latest.json
```

`{channel}` 由用户设置里的「正式版 / 开发版」决定，所以正式版客户端切到开发版后会读 `nightly`。

构建开发版（测试版）：

```powershell
.\scripts\release.ps1 -Channel nightly -Version 0.1.0-beta.1 -NotesFile .\notes.md -Publish
```

开发版是 prerelease，不会抢走 GitHub 的 Latest；用开发版包装的客户端默认读 `nightly`。

注意：客户端只读自己渠道的清单。发正式版 `0.1.0` 后，停在 `nightly` 的测试版用户要等下一个更高的开发版，或在设置里切到正式版。

### 安装包

整包 zip 支持已有安装的一键更新；首次安装仍用 NSIS 安装包。本机装有 NSIS 时：

```powershell
$env:DSH_MYGO_PACKAGE_RUNTIME = "<与 ops/release-runtime 同版本的 SDK 目录>"
.\scripts\build-installer.ps1 -Version 0.1.0
```

然后把生成的 `DSH-MyGo-Setup-0.1.0.exe` 上传到同一个 Release：

```powershell
gh release upload stable .\dist\DSH-MyGo-Setup-0.1.0.exe --repo sakikoTGW/DSH-MyGo.Ver --clobber
```

没有 `makensis.exe` 时只发绿色整包 zip，不影响已有客户端更新。

## 3. 一键更新

### 应用内

「应用 → 检查更新」或设置页的更新入口：

1. 拉取当前渠道的 `latest.json`；
2. 版本高于当前版本时显示更新框；
3. 下载 zip 并校验 SHA-256；
4. 「安装并重启」整包替换 exe + runtime，失败自动回滚。

替换由临时目录里的 helper 完成，不占用安装目录。整包里没有的条目（安装版的 `Uninstall.exe`、绿色版 exe 旁的 `DSH-MyGo-data`）会原样搬进新目录。旧版本已下载的更新包在下次启动时清掉。

发布版只按整包更新：DSH 内核跟着 zip 走，不再单独用 npm 升级内核，也不读旧版本记下的内核目录。

### 旧构建怎么升到第一个编号版本

`0.1.0-beta.1` 之前的构建都没有版本号（设置页显示的是内核版本，如 `0.2.2-rc.5`），也没有内置更新源，检查更新找不到新版本。这些用户需要手动下载一次 zip，解压后覆盖原来的文件夹（或解压到新文件夹再运行）。数据在 `%APPDATA%\DSH-MyGo` 或 exe 旁的 `DSH-MyGo-data`，覆盖不影响。之后的版本都能在应用内一键更新。

### 桌面快捷方式

`scripts/check-update.cmd` 可以直接做成桌面快捷方式。应用未运行时，它会带 `-check-update` 启动并直接弹出更新检查；应用已经在运行时，它只把现有窗口带到前台，避免同一份数据被两个进程同时写入。

```powershell
.\scripts\check-update.ps1
```

## 4. 发布纪律

### 版本号

之前的构建（包括没发出去的「0.2.2」包、`0.0.0-test.N`、`dev`）都不算版本。编号从 `0.1.0` 系列开始，和 DSH 内核的 `0.2.x` 不会混淆。

| 渠道 | 格式 | 例子 |
| --- | --- | --- |
| `nightly` 开发版 / 测试版 | `MAJOR.MINOR.PATCH-beta.N`，候选版 `-rc.N` | `0.1.0-beta.1`、`0.1.0-beta.2`、`0.1.0-rc.1` |
| `stable` 正式版 | `MAJOR.MINOR.PATCH` | `0.1.0`，之后修复 `0.1.1`、加功能 `0.2.0` |

排序按语义化版本：`0.1.0-beta.2 < 0.1.0-beta.10 < 0.1.0-rc.1 < 0.1.0`。`release.ps1` 会拒绝不合格式的版本号；`-Publish` 必须显式写 `-Version`，工作区必须干净（Release 标签建在当前提交上）。

### 内核固定

发布包里的 DSH 由 `ops/release-runtime/package.json` 和 `package-lock.json` 固定（当前 DSH `0.3.0-rc.4`，pi-ai `1.10.0`），不取构建机上装的哪一版。`release.ps1` 用 `npm ci` 把它装进 `.research/release-runtime/<lock 哈希前 16 位>`，同一个 lock 只装一次。`-RuntimeSource` 只接受与固定版本相同的目录。换内核：改 pin、重新生成 lock、跑一遍 SDK 测试，再发版。

### 其他

- `latest.json` 的 `url` 必须指向同一次发布里实际存在的 zip；`sha256` 必须是该 zip 的哈希。
- 更新源必须是 HTTPS（本地测试源除外，仅监听 loopback）。
- 整包更新会校验 zip 内的 `DSH-MyGo.exe`、runtime 元数据和 Node 架构，失败会保留旧版本。
- 回滚：把上一个版本的 `latest.json` 重新上传到同渠道 Release，或把旧 zip 重新上传并生成对应清单。客户端只接受更高的版本，已经升上去的用户不会被降级，只有还没更新的用户停在旧版。
- `-PruneOldAssets` 只删除同渠道 Release 里的旧 zip/安装包，不删除 `latest.json`。
- 发布前先在本机试一次真实更新：用 `DSH_MYGO_APP_UPDATE_URL` 把上一版指向本地更新源（`scripts/local-release-feed.mjs`），从上一版点「检查更新 → 安装并重启」。

## 5. 依赖

- Go 工具链与 `.research/windows-probe` 缓存：由 `ops/go-env.ps1` 提供。
- 发布内核：`ops/release-runtime`（见上）；需要能访问 npm 镜像 `registry.npmmirror.com`。本地测试端仍复用本机已安装的 SDK（`DSH_MYGO_PACKAGE_RUNTIME` 或自动发现 `E:\DSH-Tauri-data\dependencies\dsh-*`）。
- Node（含 npm）：`DSH_MYGO_PACKAGE_NODE` 或 PATH 上的 `node.exe`。DSH 0.3.0-rc.4 要求 Node `^24.22.3 || >=26.13.1`。开发版可单独指定 Node 可执行文件，打包需配套 npm。
- `gh`：只有 `-Publish` 需要。
- `makensis`：只有安装包需要。
