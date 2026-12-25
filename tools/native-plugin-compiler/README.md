# @mygo/native-plugin-compiler

Official DSH UI plugin package (TSX + `*.module.css`) → MyGo native plugin
**IR v0** (`plugin.ir.json`) + `logic.js` (ES5, goja) + `coverage.json`.

This is the DSH Client Plugin → MyGo Plugin boundary. CSS becomes IR style data
and JavaScript becomes `logic.js`; it does not generate Go source.

```sh
pnpm install          # registry: https://registry.npmmirror.com (.npmrc)
node build.mjs        # → dist/cli.js (single-file CLI; @swc/core stays external)
node dist/cli.js compile <pkgDir> -o <outDir> [--theme dark|light] [--apply-effects fail|report]
node dist/cli.js validate <plugin.ir.json>
node --test           # golden / negative / IR schema / reference-render tests
```

- IR schema + `validate()`: `src/ir.ts` (frozen v0; field ownership is shared with np-runtime).
- Strict by default: unsupported tag / CSS property / hook fails with `file:line:column` and
  writes no output. There is no silent fallback and no `--no-strict`.
- Design tokens are a build-time snapshot: `src/tokens.snapshot.json`, regenerated with
  `node scripts/snapshot-tokens.mjs <ui-theme/src/styles>`.
- Fixtures (real packages + one synthetic) and goldens: `tests/native-plugin/fixtures/<name>/expected/`.
- Full support matrix, deviations from the spec, deferred runtime bindings and upstream rejection
  evidence: `.research/native-plugin/compiler.md`.

## Slot schema layer (`src/slots.ts`)

`src/slots.ts` transcribes the official slot contract: the 11 domains and one
`interface SlotMap` row per seat the host knows, each with its declaring
`packages/client/<pkg>/src/...:<line>`. The compiler reads it to check the
registration against the declaration instead of silently accepting an option the
official registry would reject:

- `keyed` owes a static `key`; `chain` owes `select`; `list` takes `id`/`order`/`label`;
  `hoc` takes `id`/`key`/`order`; every kind takes `priority`;
  `children`/`store`/`locale`/`registrant`/`inject` are common.
- A name outside the table is still accepted (the runtime seats by name); an option
  that is not official for a known declaration, or one the IR cannot carry
  (dynamic `key`/`order`/`locale`), fails with `file:line` and the official row.
- IR additions carried per registration: `key`, `priority`, `select` (logic selector
  id `sN`), `children` (`{slot: {kind, scope, inline?, inject?}}`), `store` (logic
  expression id), `locale`, `inject` (face member names), `registrant`, `label`,
  `labelExpr`; plus `plugin.inject` and the `children` node / hoc slot-node
  `children`+`entryKey`.
- `coverage.deferred.slotSeats` lists every seat the IR now carries but np-runtime
  must still bind (`keyed-dispatch`, `priority-shadowing`, `chain-election`,
  `children-declaration`, `store-seat`, `locale-seat`, `inject-face`,
  `inject-face-dynamic`, `label-thunk`, `children-node`).
- `locale:` carries the dictionary **namespace**, and the dictionaries
  themselves travel in the document-level `ir.locale` table (namespace →
  `{lang: {key: text}}` for the 8 official language codes, or the flat
  `{key: text}` single-language shorthand), extracted statically from
  `ctx.locale.register(ns, dicts)`. `{name}` placeholders are preserved for the
  runtime's interpolation; `coverage.compiled.locales` lists the namespaces,
  languages and key counts. A dictionary that is not statically resolvable
  stays out of the IR (with a note) and the host falls back to the keys.

## Render-position slot calls

The three official ReactNode-producing calls lower to `slot` nodes, because the
runtime dispatches slots itself (`slot_dispatch.go`, `slot_factory.go`):

| source | IR |
|---|---|
| `renderSlot(name, owner, {children, entryKey})` | `{"kind":"slot","name":…,"spreads":[owner],"children":[content],"entryKey":…}` |
| `renderSlotChain(name, owner, {fallback, overlay})` | `{"kind":"slot","name":…,"spreads":[owner],"children":[fallback]}` (chain election runs `__np.sN(owner)`; `overlay`/`fallbackOnly` are recorded as runtime work items) |
| `renderFactorySlot(name, input, {slots, fallback})` | `{"kind":"slot","name":…,"props":{"factory":name,"slots":{local:"compN"}},"spreads":[input],"children":[fallback]}` |
| `const X = useFactorySlot('local', Default)` + `<X … />` | `{"kind":"slot","name":"factory:local","props":…,"spreads":…}`; `Default` becomes the factory's `DefaultLocals` entry |
| the factory definition itself (`ctx.slots.registerFactory`) | replayed by `__np.apply` (`recordFactory`), listed in `coverage.compiled.factories`; never in `ir.slots` |

A call outside a render position (assigned to a local and rendered, passed as a
prop) still fails with `file:line`: the ReactNode value has no IR form there, and
a `hostCall` would silently render nothing.

## Session areas

The framework SessionProvider prop, including a destructured alias, lowers to a nonvisual sessionArea node. Its expression resolves the owned Session reference; its first child is ready content and its optional second child is the inline empty callback. Descendant slot kits and scoped stores use that binding. The native current-UI binding and hooks already captured by the parent keep their own owners. The area subscribes to the shared generation source: releasing one reference preserves a live peer generation, and the last owner makes the area empty. Materialization does not await the readiness Promise. Other PascalCase provider props retain their existing deferred treatment.

## Store seat (`store:` + `props.useStore` / `props.actions`)

The official store is a closure (`defineStore({init, actions})` from
`@deepseek-ai/dsh-client-store`), which a native host cannot receive. The
compiler turns it into data, following the runtime's contract
(`store_seat.go`):

- `defineStore({name?, init, actions})` (directly, through a package-local
  factory such as `createJobsSectionStore()`, or `ctx.defineStore`) is lowered
  and replayed by `__np.apply` as
  `ctx.defineStore({name, init, actions: {<verb>: "<aN>"}})`; the declaration is
  listed in `coverage.compiled.stores`. `init` must be a JSON literal (or a
  thunk returning one); action bodies become `aN` logic functions that read the
  cloned draft as `ctx.props.draft` and the arguments as `ctx.props.params`.
- `slots.register({store: <handle>})` carries the declared store **name** (the
  runtime's superset also accepts a logic id it evaluates to the name).
- In a component registered with `store:`:
  - `useStore((state) => …)` → `ctx.props.useStore("<eN>")`, the selector being a
    logic function that reads the snapshot as `ctx.props.state`;
  - `actions.<verb>(args…)` → `ctx.props.actions.<verb>(args…)`.
- A component without a `store:` seat that reads `useStore`/`actions` fails the
  compile: the runtime never adds the seat there.

## `apply()` is audited, not ignored

The emitted `__np.apply` only replays slot registrations. The compiler therefore
audits the source `apply()` body: `ctx.slots.register`/`inject`, `ctx.effect`,
`ctx.locale.register`/`bind` and package-local helper calls are replayed; any other
effect (a service call like `ctx.configForms.get`, `ctx.contextMenus.register`,
`ctx.slots.registerFactory`, an assignment, …) fails the compile with `file:line`
and the official interface name. `--apply-effects report` records the same findings
in `coverage.deferred.applySideEffects` for fixtures whose render surface is what
they exist to prove — an explicit opt-in, never a silent downgrade.

