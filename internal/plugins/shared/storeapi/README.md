# storeapi — DSH 客户端 snapshot store 契约的 Go 镜像

`internal/storeapi` 是官方 `@deepseek-ai/dsh-client-store`（`packages/client/store`）的 Go 契约镜像：
可观察快照、快照引用稳定、订阅/退订、同步与批量通知、`shallowEqual`、`defineStore`
声明层，以及可注入后端的整值 JSON 持久化。

上游依据（TypeScript）：

- `src/index.ts` — `createSnapshotStore`、`defineStore`、`notifySubscribers`、
  `shallowEqual`、`rafBatch`、`attachPersistence`、`devFreeze`
- `src/contract.ts` — `ObservableSnapshot`、`StoreSpec`、`StoreHandle`、`StoreInstance`、
  `ActionsDecl`、`BakedActions`
- `tests/store.client.spec.ts` — 契约测试（快照稳定性、每次写入通知、raf 合并、
  退订、`set` 整值替换、持久化、`defineStore`、`shallowEqual`）
- `README.md` / `README.zh.md`、`package.json`（zustand 4.5.7 / immer 10）
- 依赖语义：`zustand/esm/vanilla.mjs` 的 `setState(partial, replace)`、
  `zustand/esm/vanilla/shallow.mjs`
- `packages/api/session-controller/src/client/sessions/notifier.ts` 的
  `markDirty` / `markFrameDirty` / `notifyNow` / `flush`

## 契约点对照

| 官方行为 | Go 实现 | 测试 |
| --- | --- | --- |
| `getSnapshot()` 在事实变化前返回同一引用 | `Store.GetSnapshot` 返回同一快照；指针根可直接比较引用 | `TestSnapshotReferenceIsStableUntilAChangeCommits` |
| `Object.is` 判等：同一个引用不算变化 | `sameSnapshot`（`identical`）按引用/值判等，未变化不提交、不通知 | `TestNoChangeWritesKeepTheReferenceAndNotifyNobody`、`TestNoChangeValueRootWritesStaySilent` |
| 每次事实变化通知一次，订阅者按注册顺序 | 提交后复制监听表再派发，每个监听者一次 | `TestNotifiesSynchronouslyPerUpdateByDefault`、`TestSetReplacesWholesaleAndNotifiesOnce` |
| `update(mutator)` 通过 draft 改状态、保留未触及分支 | `Update(func(current T) T)`：调用方对根做浅拷贝、只替换变化分支（immer 结构共享） | `TestUpdateAppliesDraftAndPreservesUntouchedBranches` |
| `set(next)` 整值替换，不合并 | `Store.Set` 直接替换根快照 | `TestSetReplacesWholesaleAndNotifiesOnce` |
| `subscribe(fn)` 返回 `unsubscribe`，重复调用安全 | `Subscribe` 返回幂等退订函数；重复订阅相互独立 | `TestSubscribeIsPerCallAndUnsubscribeIsIdempotent` |
| `notifySubscribers` 复制监听表、单订阅者异常不影响其他人 | `NotifySubscribers` 先复制再派发，`PanicReporter` 上报后继续 | `TestSubscriberPanicIsContainedAndReported`、`TestNotifySubscribersCopiesTheListAndIsolatesPanics` |
| 默认 `flush: 'sync'`；`flush: 'raf'` 一帧内多次写入合并为一次通知 | `FlushSync`（默认）/ `FlushBatched`：写入立即提交，通知挂起到显式 `Flush` | `TestBatchedModeCoalescesABatchIntoOneNotification` |
| raf 模式下批次内退订的监听者不再收到通知 | `Flush` 派发前取当前监听表 | `TestBatchedModeSkipsListenersUnsubscribedBeforeFlush` |
| raf 模式下批次内新订阅者读新状态、在下一次 flush 收到通知 | 写入后、`Flush` 前订阅仍会收到该批次 | `TestBatchedModeDeliversAPendingBatchToALateSubscriber` |
| 无订阅者时 flush 不报错、批次被消费 | `Flush` 返回是否消费了批次，无监听者时不调用任何人 | `TestBatchedModeConsumesABatchWithNoSubscribers` |
| `shallowEqual` 只比较一层，嵌套引用按同一性 | `ShallowEqual`：slice/array 按长度+逐元素同一性，map 按键值，struct 按字段，指针根看 pointee | `TestShallowEqualMirrorsZustandShallow` |
| `defineStore`：init 工厂、actions 写集、persist 键、`create(scopeKey)` 独立实例 | `DefineStore` / `StoreHandle.Create`：每次 create 用 `Init()` 新建状态，实例互不影响 | `TestDefineStoreCreateYieldsFreshIndependentInstances`、`TestDefineStoreBakedActionsWriteThroughUpdate` |
| persist 键按 scope 后缀（`spec.chat` → `spec.chat.s1`），`clearPersisted` 只删该键 | `StoreHandle.PersistKey`、`StoreInstance.ClearPersisted` | `TestDefineStoreScopeKeySuffixesThePersistKeyAndClearPersistedCleansUp` |
| 持久化：构造时回灌、每次提交整值 JSON 保存、失败仅上报 | 注入 `Persistence` 后端；`WithPersist` / `WithStorage`；回灌与保存失败均不致命 | `TestPersistenceSavesAndRehydrates`、`TestPersistenceSaveFailureIsReportedAndTheWriteStillApplies` 等 |
| 非浏览器环境持久化静默禁用 | persist 键 + `nil` 后端 = 静默禁用 | `TestPersistenceIsInertWithoutABackend` |
| 持久化在提交点写入（不随 raf 延迟） | `onCommit` 钩子在提交后同步执行，批量通知仍延迟到 `Flush` | `TestPersistenceSavesAtTheCommitPointInBatchedMode` |

## 公开 API

```go
// 引擎
type ObservableSnapshot[T any] interface {
    GetSnapshot() T
    Subscribe(fn func()) (unsubscribe func())
}
type SnapshotStore[T any] interface {
    ObservableSnapshot[T]
    Update(mutator func(current T) T)
    Set(next T)
    Flush() bool
}
type Store[T any] struct{ /* ... */ }
func NewSnapshotStore[T any](init T, opts ...Option) *Store[T]

type FlushMode uint8
const (FlushSync FlushMode = iota; FlushBatched)

type PanicReporter func(label string, panicValue any)
func NotifySubscribers(listeners []func(), label string, report PanicReporter)

func ShallowEqual(a, b any) bool

// 选项
type Option func(*options)
func WithFlushMode(mode FlushMode) Option
func WithPersist(name string) Option
func WithStorage(storage Persistence) Option
func WithPanicReporter(report PanicReporter) Option
func WithPersistenceReporter(report PersistenceReporter) Option

// 持久化后端（官方 localStorage 的注入点）
type Persistence interface {
    Load(name string) (data []byte, found bool, err error)
    Save(name string, data []byte) error
    Remove(name string) error
}
type PersistenceReporter func(action, name string, err error)
const (PersistenceRehydrate = "rehydration"; PersistenceSave = "persistence")

// defineStore 声明层
type StoreSpec[T any] struct {
    Init    func() T
    Persist string
    Actions ActionsDecl[T]
}
type ActionsDecl[T any] map[string]func(draft T, params ...any) T
type BakedActions[T any] map[string]func(params ...any)
type StoreHandle[T any] struct{ /* ... */ }
func DefineStore[T any](spec StoreSpec[T], opts ...Option) *StoreHandle[T]
func (h *StoreHandle[T]) Spec() StoreSpec[T]
func (h *StoreHandle[T]) PersistKey(scopeKey string) string
func (h *StoreHandle[T]) Create(scopeKey string) *StoreInstance[T]

type StoreInstance[T any] struct{ /* ... */ }
func (i *StoreInstance[T]) Actions() BakedActions[T]
func (i *StoreInstance[T]) GetSnapshot() T
func (i *StoreInstance[T]) Subscribe(fn func()) func()
func (i *StoreInstance[T]) Store() *Store[T]
func (i *StoreInstance[T]) Flush() bool
func (i *StoreInstance[T]) ClearPersisted()
```

## 与官方语义的差距

1. **draft 可变改状态 → 函数式 mutator**：Go 无法代理任意值。`Update` 接收
   `func(current T) T`，调用方按 immer 的规矩拷贝根、替换变化分支；返回入参即
   "无变化"（等价 immer 的空 produce）。未触及分支的引用保留由调用方负责。
2. **没有 rAF 时钟**：官方 `flush: 'raf'` 由 `requestAnimationFrame`（无则
   microtask）驱动；Go 用显式 `Flush()` 表达同一"一批写入一次通知"的契约，
   flush 时机由宿主（通常 UI 帧边界）决定。没有隐式事件循环轮次，因此没有
   microtask 兜底。
3. **批次内读取**：两种模式读取都立即可见；批次内新订阅者的"先读到新值、下一
   次 flush 才收到通知"与官方 raf 模式一致。
4. **不冻结快照**：Go 没有 `Object.freeze`。store 自身从不改已发布快照，但调用方
   `Set` 之后原地改该值不会被发现——等同官方 production 构建（跳过 `devFreeze`）。
   本包永远表现为 production。
5. **持久化后端注入**：官方用浏览器 `localStorage`；Go 由宿主提供 `Persistence`。
   没有后端时 persist 键静默失效，与官方非浏览器运行时一致。官方的整值 JSON
   语义（原始字符串状态不会被摊成索引键）由 `json.Marshal`/`Unmarshal` 保证。
   后端 panic 也被收敛为上报错误（官方 try/catch 的对应物）。
6. **派发时复制监听表**：官方 sync 模式用 zustand 的 Set 实时迭代，派发中退订的
   监听者会被跳过；本包在派发前复制，本轮仍会调用它（与官方 raf 模式、
   `notifySubscribers`、`Notifier` 一致）。退订后的下一轮不再收到。
7. **值类型状态根没有引用同一性**：结构相同的值快照视为未变化。需要"内容相同但
   是新对象也算变化"时，用指针作为状态根。
8. **actions 参数被擦除**：一张表无法携带每个 action 的类型参数，`ActionsDecl`
   的 params 为 `...any`（draft 仍是 `T`），`BakedActions` 为
   `func(...any)`。官方 `BakedActions` 保留了每个 action 的参数类型。
9. **`notifySubscribers` 不转发可变参数**：官方签名可带 `...args`；本包只镜像
   store/Notifier 实际使用的无参回调形态。
10. **选择器订阅（`subscribeWithSelector`）与 React hook 不在本包**：官方该包的
    引擎产物同样只是裸 observable，`ShallowEqual` 供绑定处比较选择器切片。
11. **并发**：官方是单线程浏览器语义。本包对快照与监听表加锁、所有用户回调在锁
    外运行；但并发写入之间不排序（后提交者胜），多 goroutine 写同一 store 的
    宿主需自行串行化。`Flush` 的"批次"因此也没有严格跨 goroutine 的原子边界。
12. **额外的 Go 适配 API**：`Flush()` 与 `SnapshotStore` 接口上的 `Flush`、
    `WithFlushMode` 等选项、`Persistence` 后端接口、`StoreInstance.Flush` 都是
    Go 侧适配；官方对应物是 raf 调度与 localStorage。

## 测试

```powershell
. .\ops\go-env.ps1
go test ./internal/storeapi -count=1
```

Go 1.27.3（workspace toolchain），仅标准库，未改动 `go.mod`。
