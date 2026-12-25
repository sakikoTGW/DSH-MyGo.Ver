# 插件分层与目录边界

DSH-MyGo 把插件相关代码按运行责任分成四类。目录和依赖方向必须保持下面的对应关系。

| 类别 | 所属目录 | 说明 |
|---|---|---|
| 1. DSH Host Plugin | `internal/host/dsh/**`、`internal/app/official_plugins*.go` | Host 侧插件由 DSH 的 Node/Cordis 进程加载。MyGo 只通过 Host 桥接管理清单、安装、启停和读取能力，不在客户端执行其前端代码。 |
| 2. DSH Client Plugin | `internal/plugins/dshclient/**`、`tools/native-plugin-compiler/**` | 面向官方 DSH 客户端前端的插件。`pluginmanifest` 解析 `dsh.client` 清单，`reacthost` 是 React 客户端兼容运行时。通用 UI 包由编译器转成 MyGo Plugin 格式。 |
| 3. MyGo Core | `internal/features/**`、`internal/app/official_genui*.go` 等 | MyGo 自己编入桌面程序的实现。GenUI 的原生客户端实现在 `internal/features/genui/**`，不是 DSH 内核插件，也不通过 `<stateDir>/native-plugins` 安装。 |
| 4. MyGo Plugin | `internal/plugins/nativeplugin/**`、`internal/app/native_plugins*.go`、`internal/app/bundled-plugins/**` | MyGo 自己的 IR v0 插件格式和运行时。安装在 `<stateDir>/native-plugins/<id>/`，入口为 `plugin.ir.json` 与 `logic.js`。`slotrender` 也属于这一层的运行时适配。 |

共享基础设施统一放在 `internal/plugins/shared/**`：

- `shared/primitives`：原生控件渲染原语。
- `shared/slots`、`shared/slotsapi`：官方槽位语义的 Go 实现。
- `shared/storeapi`：官方 snapshot store 的 Go 契约。

## 目录规则

```text
internal/plugins/
  dshclient/
    pluginmanifest/     # DSH Client 插件清单
    reacthost/          # DSH Client React 兼容运行时
  nativeplugin/         # MyGo Plugin 运行时
    slotrender/         # IR 槽位适配
  shared/
    primitives/
    slots/
    slotsapi/
    storeapi/
  README.md
```

- DSH Client 兼容层不能依赖 MyGo Plugin 运行时。
- MyGo Plugin 运行时不能依赖 DSH Client 兼容层。
- MyGo Core 功能不能依赖任一插件运行时，只能依赖 `internal/plugins/shared` 中的共享契约。
- DSH Host 桥接继续位于 `internal/host/dsh`，由 Host 协议层拥有。

这些边界由 `go test ./tools/check-architecture` 检查。
