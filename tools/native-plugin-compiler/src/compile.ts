/**
 * Package compiler: official UI plugin package -> IR v0 + logic.js + coverage.
 *
 * Scope of v0 (each deviation is either a hard error or recorded in
 * `coverage.json`, never a silent drop):
 *  - a package's `apply()` is not executed at compile time; slot registrations
 *    are recognised statically and become `ir.slots`. The emitted
 *    `__np.apply` is a no-op because the native runtime mounts IR slots
 *    directly (service wiring stays outside the transpiler).
 *  - only statically registered components are compiled. Other package modules
 *    are service/plugin logic and are not part of the render surface.
 *  - expressions are lowered onto the runtime `ctx` (`ctx.props`, `ctx.state`,
 *    `ctx.t`, `ctx.item`, `ctx.index`); anything else fails with `file:line`.
 */
import fs from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { transformSync as transpileNativeApply } from '@swc/core';
import type { ModuleInfo, TopLevel } from './parse.ts';
import { parseModule } from './parse.ts';
import {
  arrayElements, callArguments, functionExpressionBody, functionParams, isFunctionNode, isIdentifier, isNode, jsxSpreadExpression, literalValue,
  propertyName, unwrapTs, walk, type Node,
} from './ast.ts';
import { CompileError, SourceFile } from './diagnostics.ts';
import {
  compileCssModule, isCurrentColorMarker, parseCurrentColorMarker, splitSelectorCompounds,
  type CssModuleResult, type StructuralCssRule,
} from './css.ts';
import { createResolver, type ThemeName, type TokenResolver } from './tokens.ts';
import {
  EVENT_NAMES, ELEMENT_TAGS, IR_VERSION, SLOT_KINDS, SLOT_SCOPES,
  type EventName, type IrComponent, type IrFactory, type IrFactorySlotSpec, type IrHook, type IrNode, type IrPropValue, type IrProps,
  type IrPropsValue, type IrSlot, type IrSlotChildSpec, type IrSlotNode, type IrStyle, type IrStylePatch, type StyleState,
  type PluginIr, type SlotKind, type SlotScope,
} from './ir.ts';
import { validate } from './ir.ts';
import { OFFICIAL_LOCALES, registrationOptionNames, renderSlotOptionNames, slotDeclaration } from './slots.ts';

export interface CoverageEntry {
  file: string;
  line: number;
}

export interface Coverage {
  plugin: string;
  theme: ThemeName;
  supported: {
    tags: string[];
    cssProperties: string[];
    cssStates: string[];
    hooks: string[];
    events: string[];
    nodeKinds: string[];
    logicContext: string[];
  };
  unsupported: {
    tags: string[];
    cssProperties: string[];
    hooks: string[];
    modules: string[];
    propForms: string[];
  };
  compiled: {
    entry: string;
    components: { id: string; name: string; file: string; line: number }[];
    slots: { name: string; component: string; file: string; line: number }[];
    stylesheets: { file: string; classes: number; breakpoints: string[] }[];
    modulesRead: string[];
    /** Elements whose tag was mapped onto a neutral container/text tag. */
    tagAliases: { from: string; to: string; file: string; line: number }[];
    /** Registrations excluded by `--include-components` (explicit, never silent). */
    skippedRegistrations: { name: string; component: string; file: string; line: number; reason: string }[];
    /** Component Factory definitions replayed by `__np.apply` (not slot seats). */
    factories: {
      name: string;
      component: string;
      scope: string;
      locale?: string;
      /** Default Components per local position (`useFactorySlot` fallback, or a Component value). */
      slots?: Record<string, string>;
      /** Declared local position specs, carried in `ir.factories[].slots`. */
      slotSpecs?: Record<string, IrFactorySlotSpec>;
      file: string;
      line: number;
    }[];
    /** Store declarations replayed by `__np.apply` (`ctx.defineStore`, the props.useStore/actions seat). */
    stores: { name: string; init?: IrPropsValue; actions: Record<string, string>; file: string; line: number }[];
    /** Locale dictionaries carried in `ir.locale` (namespace → languages / keys). */
    locales: { namespace: string; languages?: string[]; keys: number; file: string; line: number }[];
  };
  notes: string[];
  breakpoints: string[];
  /**
   * Lowered but not yet *resolvable* by np-runtime v0. These are real render
   * inputs the Go integration must bind; nothing here is silently dropped from
   * the IR (callback props are the only omitted values, and each is listed).
   */
  deferred: {
    /** Inject-face hooks lowered to `ctx.props.__hooks.<name>` (owner data the runtime must supply). */
    injectHooks: { name: string; selector: string; form: string; file: string; line: number }[];
    /** Owner callback props omitted from component props (IR v0 has no callback value). */
    callbackProps: { name: string; component: string; file: string; line: number }[];
    /** Owner callbacks invoked through `ctx.hostCall("props.<name>", json)`. */
    hostCalls: { method: string; file: string; line: number }[];
    /**
     * useState(initial) where `initial` is not a JSON literal: the IR carries
     * `initExpr` (a logic expression id) and the runtime must evaluate it when
     * it creates the instance, before the first render.
     */
    stateInits: { component: string; slot: number; expr: string; file: string; line: number }[];
    /** Function values passed as component props (evaluated in logic.js; the runtime decides whether a primitive uses them). */
    functionProps: { component: string; name: string; file: string; line: number }[];
    /** Custom hooks inlined into the calling component (owner data still flows through props). */
    inlinedHooks: { name: string; component: string; file: string; line: number }[];
    /** Provider components passed as props: rendered as their single child (React context is not modelled). */
    providers: { name: string; file: string; line: number }[];
    /**
     * ReactNode values lowered through the new IR forms: `slot` nodes for
     * `renderSlot`/`renderFactorySlot` content, and `{node: "rN"}` prop values
     * for inline JSX used directly as a component prop.
     */
    reactNodes: { kind: 'slot' | 'node'; name?: string; component: string; file: string; line: number }[];
    /** Workspace/local classes lowered into logic.js (constructor + prototype methods). */
    classes: { name: string; file: string; line: number }[];
    /** Logic-runtime shims the generated module defines (Intl/Temporal/URLSearchParams/text-search/…). */
    shims: string[];
    /**
     * Slot seats the IR now carries but the native runtime must still bind
     * (`key`, `priority`, `select`, `children`, `store`, `locale`, `inject`,
     * the hoc `children` placeholder). The IR is not dropped: this list is what
     * np-runtime has to implement, per `.research/native-plugin/spec/00-overview.md`.
     */
    slotSeats: { feature: string; slot: string; component: string; file: string; line: number }[];
    /**
     * Locale namespaces the package registers (`ctx.locale.register(ns, ...)`).
     * The dictionaries are not part of IR v0; the runtime must load them for the
     * synthesized `t` seat of `ir.slots[].locale`.
     */
    localeNamespaces: { namespace: string; file: string; line: number }[];
    /**
     * `apply()` side effects the synthesized `__np.apply` cannot replay. Only
     * recorded when `applyEffects` is `report`; with the default `fail` the
     * compile stops at the first one instead.
     */
    applySideEffects: { call: string; file: string; line: number; reason?: string }[];
    /** Explicit approximations emitted with coverage (kind -> count + samples). */
    approximations: { kind: string; count: number; details: string[]; packages?: string[]; impact?: 'layout' | 'decorative' }[];
  };
  /**
   * Slot registrations replayed at runtime by `logic.js` `__np.apply(ctx)`.
   * The runtime calls apply with a minimal ctx (`slots.register`), collects the
   * registrations into `ctx.__slots`, and mounts them; `ir.slots` is the same
   * list resolved statically for runtimes that do not call apply yet.
   */
  apply: {
    role: 'static-replay';
    registrations: { name: string; component: string; id?: string; file: string; line: number }[];
  };
}

export interface CompileOptions {
  theme: ThemeName;
  /** Tokens snapshot override (tests use the bundled snapshot). */
  tokens?: unknown;
  /** Reduces output noise; the CLI prints warnings from `notes`. */
  quiet?: boolean;
  /**
   * Compile only these component names, skipping their other slot
   * registrations (recorded in coverage.compiled.skippedRegistrations).
   * A fixture-creation aid for real packages whose other registrations need
   * features outside IR v0; never used to hide a failure of a selected component.
   */
  includeComponents?: string[];
  /** Allow `{node}` inside object/array props for native-primitive components. */
  reactNodeProps?: boolean;
  /**
   * What to do with an `apply()` side effect the native runtime cannot replay
   * (a service call, a store built outside a registration, …). The default
   * `fail` is the rule of `.research/native-plugin/spec/00-overview.md`: an
   * interface we cannot express fails the compile with `file:line`. `report`
   * records the same findings in `coverage.deferred.applySideEffects` for
   * fixtures whose *render surface* (components, CSS, hooks) is what the
   * fixture exists to prove; it is an explicit, per-invocation opt-in, never a
   * silent downgrade.
   */
  applyEffects?: 'fail' | 'report';
}

export interface CompileResult {
  ir: PluginIr;
  logic: string;
  coverage: Coverage;
  warnings: string[];
}

interface CssBinding {
  module: CssModuleResult;
  file: string;
}

/** One class lowered from a workspace/local module into logic.js. */
interface LoweredClass {
  id: string;
  module: ModuleInfo;
  name: string;
  node: Node;
  code?: string;
  generating?: boolean;
  /** Classes that must be defined before this one (extends parent). */
  deps: string[];
}

interface ComponentEnv {
  module: ModuleInfo;
  name: string;
  compId: string;
  propsParam: string | null;
  /** local name -> prop name (`const { t, node } = props`). */
  propsNames: Map<string, string>;
  states: Map<string, { slot: number }>;
  setters: Map<string, { slot: number; callbackSlot?: number }>;
  refs: Map<string, { slot: number }>;
  memos: Map<string, { slot: number; body: Node; at: number }>;
  contexts: Map<string, { slot: number; name: string }>;
  locals: Map<string, { init: Node; at: number }>;
  hooks: IrHook[];
  slotCount: number;
  /** Render-time ref writes from this component and its inlined hooks, in source order. */
  renderEffects?: string[];
  itemNames: { item: string; index: string } | null;
  /** Registration-time expressions run inside the replayed apply closure, so a
   * name this module does not declare is a closure local there, not an error. */
  closureReads?: boolean;
  /** Destructured list-item names -> ctx.item access expressions. */
  itemBindings?: Map<string, string>;
  /** Refs bound through a handle `ref={id}` (no `.current`; runtime exposes ctx.ref). */
  handleRefs?: Set<string>;
  /** Component-body `let` bindings lowered to render-local slots. */
  letSlots?: Map<string, { slot: number }>;
  /** Recursive `{node}` props are allowed on this component (native primitive). */
  allowNodeProps?: boolean;
  eventParam: string | null;
  /** Code for the handler's first parameter (ev or ev.value). */
  eventValueExpr: string;
  inHandler: boolean;
  /** Effect-only: the cleanup returned by a concise effect arrow is passed to ctx.onCleanup. */
  effect?: boolean;
  jsLocals: Set<string>;
  /** Pre-lowered local code (destructuring from an expression). */
  codeLocals: Map<string, string>;
  /** Locals bound to an already-compiled IR node (a JSX value kept in a variable). */
  jsxLocals: Map<string, string>;
  /** Parameter bindings for inlined local functions: name -> lowered code. */
  paramBindings: Map<string, string>;
  /** Source name -> unique storage name, used when a custom hook body is inlined
   * into the calling component (two hooks may both declare `state`).
   */
  alias: Map<string, string>;
  /** Inlined-helper parameters bound to `ctx.props` (a props bag passed down). */
  propsAliases: Set<string>;
  /** Local names bound to an owner action object method (`props.actions.setTab`). */
  ownerActions: Map<string, string>;
  /** Inside a lowered class: the expression to use for `this` (usually `__self`). */
  thisCode?: string;
  /** Current lowered class id (private name mangling). */
  classId?: string;
  /** Parent constructor of the current class, when it extends one. */
  classParent?: { code: string; isError: boolean };
  /** Name of the class being lowered. */
  className?: string;
  /**
   * The component is registered with a `store:` seat, so its `props.actions`
   * share is the official `PropsStore.actions` face rather than a generic owner
   * callback bag.
   */
  storeSeat?: boolean;
  /**
   * `const Views = useFactorySlot('views')` bindings: local JSX component name
   * -> the factory local position it renders. `<Views />` becomes a
   * `factory:<local>` slot node (official `useFactorySlot`,
   * ui-slots/src/index.ts:508-512).
   */
  factoryLocals?: Map<string, string>;
}

const HOOK_NAMES = new Set([
  'useState', 'useEffect', 'useLayoutEffect', 'useMemo', 'useRef', 'useCallback', 'useContext',
  'useId', 'useSyncExternalStore', 'useDebugValue',
]);

/**
 * Official primitive callback props 鈫?IR node events (lead/np-runtime contract).
 * A prop outside both this table and `EVENT_NAMES` stays a deferred callback
 * prop (recorded in coverage, never silently used).
 */
const CALLBACK_PROP_EVENTS: Record<string, Record<string, EventName>> = {
  SettingsValueField: { onEdit: 'onChange', onChange: 'onChange' },
  SettingsForm: { onSave: 'onClick', onDiscard: 'onDiscard' },
  Toast: { onDone: 'onDone' },
};

/** Event handlers accept `(ctx, ev)` and the runtime's `(ctx, eventName, ev)` form. */
const HANDLER_PROLOGUE = "if (typeof ev === 'string') { ev = evt2 || {}; }";
const GLOBAL_ALLOWLIST = new Set([
  'Math', 'JSON', 'Number', 'String', 'Boolean', 'Array', 'Object', 'Date', 'RegExp', 'parseInt', 'parseFloat',
  'isNaN', 'isFinite', 'encodeURIComponent', 'decodeURIComponent', 'undefined', 'NaN', 'Infinity', 'console',
  'Reflect', 'Symbol', 'Promise', 'process', 'AbortController', 'Error', 'TypeError', 'RangeError',
  'window', 'document', 'globalThis', 'navigator', 'getComputedStyle',
  'setInterval', 'setTimeout', 'clearInterval', 'clearTimeout', 'requestAnimationFrame', 'cancelAnimationFrame',
  'IntersectionObserver', 'ResizeObserver', 'MutationObserver',
  'Element', 'HTMLElement', 'Node', 'HTMLInputElement', 'HTMLTextAreaElement', 'HTMLButtonElement', 'HTMLDivElement',
  'Intl', 'URLSearchParams', 'URL', 'Temporal', 'queueMicrotask', 'matchMedia',
]);

/** Constructors the goja runtime has: `new Map()`, `new Set()` … stay logic-side values. */
const NEWABLE_GLOBALS = new Set([
  'Map', 'Set', 'WeakMap', 'WeakSet', 'Date', 'RegExp', 'Error', 'TypeError', 'RangeError', 'Array', 'Object',
  'AbortController', 'IntersectionObserver', 'ResizeObserver', 'MutationObserver', 'URLSearchParams', 'URL',
]);

/** Globals that need an explicit native-environment stub in logic.js. */
const DOM_GLOBALS = new Set(['window', 'document', 'Element', 'HTMLElement', 'Node', 'navigator', 'getComputedStyle']);
const TIMER_GLOBALS = new Set(['setInterval', 'setTimeout', 'clearInterval', 'clearTimeout', 'requestAnimationFrame', 'cancelAnimationFrame']);
const OBSERVER_GLOBALS = new Set(['IntersectionObserver', 'ResizeObserver', 'MutationObserver']);
/** Intl constructors the minimal logic runtime shim implements. */
const INTL_CONSTRUCTORS = new Set(['DateTimeFormat', 'NumberFormat', 'Segmenter', 'Collator']);

/**
 * HTML tags with no native control of their own that map onto a container or
 * text run. Recorded per use in `coverage.compiled.tagAliases`.
 */
const TAG_ALIASES: Record<string, string> = {
  section: 'div', article: 'div', main: 'div', header: 'div', footer: 'div', nav: 'div', aside: 'div',
  form: 'div', fieldset: 'div', figure: 'div', figcaption: 'div', details: 'div', summary: 'div', dialog: 'div',
  dl: 'div', dt: 'div', dd: 'div', ol: 'ul',
  h4: 'h3', h5: 'h3', h6: 'h3',
  strong: 'span', b: 'span', em: 'span', i: 'span', small: 'span', code: 'span', mark: 'span', abbr: 'span',
  time: 'span', kbd: 'span', sub: 'span', sup: 'span', s: 'span', u: 'span', q: 'span', cite: 'span',
};

export class PackageCompiler {
  readonly pkgDir: string;
  readonly options: CompileOptions;
  readonly resolver: TokenResolver;
  readonly warnings: string[] = [];

  private readonly pkgName: string;
  private readonly entryFile: string;
  private readonly modules = new Map<string, ModuleInfo>();
  private readonly cssModules = new Map<string, CssBinding>();
  /** Style id 鈫?first CSS class that produced it (diagnostics only). */
  private readonly styleClassNames = new Map<string, string>();
  private readonly styles = new Map<string, IrStyle>();
  private readonly nodes = new Map<string, IrNode>();
  private readonly components = new Map<string, IrComponent>();
  private readonly componentNames = new Map<string, { name: string; file: string; line: number }>();
  private readonly componentCache = new Map<string, string>();
  private readonly exprs = new Map<string, string>();
  private readonly handlers = new Map<string, string>();
  private readonly lists = new Map<string, string>();
  private readonly slots: {
    name: string;
    component: string;
    id?: string;
    title?: string;
    icon?: string;
    order?: number;
    key?: string;
    keyExpr?: string;
    priority?: number;
    select?: string;
    children?: Record<string, IrSlotChildSpec>;
    store?: string;
    locale?: string;
    inject?: string[];
    injectCode?: string;
    injectSource?: { module: ModuleInfo; node: Node };
    registrant?: string;
    label?: string;
    labelExpr?: string;
    file: string;
    line: number;
  }[] = [];
  /** Chain routing selectors (`ir.slots[].select`), emitted as `__np.sN(owner)`. */
  private readonly selectors = new Map<string, string>();
  private selectorCounter = 0;
  /**
   * Component Factory definitions (`ctx.slots.registerFactory`): replayed by
   * `__np.apply`, never part of `ir.slots`. The render side reaches them through
   * `factory:<local>` slot nodes.
   */
  private readonly factories: {
    name: string;
    component: string;
    scope: string;
    locale?: string;
    slots?: Record<string, string>;
    slotSpecs?: Record<string, IrFactorySlotSpec>;
    file: string;
    line: number;
  }[] = [];
  /** The factory definition whose body is being compiled (for `useFactorySlot` defaults). */
  private currentFactoryName: string | undefined;
  /** Factory name -> local position -> default component id (from `useFactorySlot(name, Fallback)`). */
  private readonly factoryDefaults = new Map<string, Map<string, string>>();
  /**
   * Store declarations (`ctx.defineStore({name, init, actions})`), replayed by
   * `__np.apply` and read through the `props.useStore`/`props.actions` seat.
   * Official packages build the handle with `defineStore({init, actions})` from
   * `@deepseek-ai/dsh-client-store`; the compiler names it and emits the
   * runtime's data form (store_seat.go storeSpecFromValue).
   */
  private readonly stores: { name: string; init?: IrPropsValue; actions: Record<string, string>; file: string; line: number }[] = [];
  private readonly storeNames = new Set<string>();
  /** defineStore call (file#span) -> minted store name, so one handle is declared once. */
  private readonly declaredStoreCalls = new Map<string, string>();
  /** Action logic bodies (`aN`), emitted as `__np.aN(ctx)` with ctx.props.draft/params. */
  private readonly actionFns = new Map<string, string>();
  /** Recursive helpers, emitted once as named logic functions (id by module#span). */
  /** Inline-style custom properties dropped from the IR (recorded in coverage). */
  private readonly skippedStyleDeclarations: { property: string; file: string; line: number }[] = [];
  /** Store reads in components whose own registration declares no seat (checked at the end). */
  private readonly unseatedStoreCalls: { component: string; file: string; line: number; what: string }[] = [];
  private readonly seatedComponents = new Set<string>();
  private readonly recursiveFunctions = new Map<string, string>();
  private readonly recursiveFunctionCode: string[] = [];
  private recursiveCounter = 0;
  private actionCounter = 0;
  /** Cordis services the package declares (`export const inject = [...]`). */
  private readonly pluginInject: string[] = [];
  /**
   * `const t = ctx.locale.bind(NS)` binders in `apply()`: the local name the
   * registration options use, lowered to the logic runtime's `ctx.t`.
   */
  private readonly applyLocaleBinders = new Map<string, string>();
  /**
   * `apply()`-scope value bindings (`const store = createStore()`), so a
   * registration option that names one (`store: store`) lowers to the same
   * expression instead of failing as an unknown value.
   */
  private readonly applyBindings = new Map<string, { module: ModuleInfo; init: Node }>();
  private readonly deferredApplySideEffects: Coverage['deferred']['applySideEffects'] = [];
  private readonly deferredLocaleNamespaces: Coverage['deferred']['localeNamespaces'] = [];
  /** Locale dictionaries registered by the package, emitted as `ir.locale`. */
  private readonly localeDictionaries: Record<string, Record<string, string | Record<string, string>>> = {};
  private readonly localeCoverage: Coverage['compiled']['locales'] = [];
  private readonly deferredSlotSeats: Coverage['deferred']['slotSeats'] = [];
  private readonly skippedRegistrations: Coverage['compiled']['skippedRegistrations'] = [];
  private readonly compiledFiles = new Set<string>();
  private readonly unsupportedTags = new Set<string>();
  private readonly unsupportedHooks = new Set<string>();
  private readonly unsupportedProps = new Set<string>();
  private readonly notes: string[] = [];
  private readonly deferredInjectHooks: Coverage['deferred']['injectHooks'] = [];
  private readonly deferredCallbackProps: Coverage['deferred']['callbackProps'] = [];
  private readonly deferredHostCalls: Coverage['deferred']['hostCalls'] = [];
  private readonly deferredStateInits: Coverage['deferred']['stateInits'] = [];
  private readonly deferredFunctionProps: Coverage['deferred']['functionProps'] = [];
  private readonly inlinedHooks: Coverage['deferred']['inlinedHooks'] = [];
  private readonly deferredReactNodes: Coverage['deferred']['reactNodes'] = [];
  private readonly tagAliases: { from: string; to: string; file: string; line: number }[] = [];
  private readonly providerPassthrough: { name: string; file: string; line: number }[] = [];
  private readonly breakpoints = new Set<string>();
  private styleCounter = 0;
  private nodeCounter = 0;
  private exprCounter = 0;
  private handlerCounter = 0;
  private listCounter = 0;
  private compCounter = 0;
  private idCounter = 0;
  private hookInlineCounter = 0;
  private exprDepth = 0;
  private tempCounter = 0;
  /** Guards against recursive function values / render helpers blowing the stack. */
  private readonly loweringFunctionValues = new Set<string>();
  private readonly inlineRenderStack = new Set<string>();
  private readonly moduleConstCache = new Map<string, string>();
  /**
   * Module-level `let`/`var` bindings: mutable state lives in the logic module
   * (`globalThis.__npv`) so reads and writes share one value across handlers.
   */
  private readonly moduleVars = new Map<string, { id: string; module: ModuleInfo; name: string; init: Node | null }>();
  private moduleVarCounter = 0;
  /** Lowered classes (workspace/local) emitted as ES5 constructors into logic.js. */
  private readonly loweredClasses = new Map<string, LoweredClass>();
  private classCounter = 0;
  private workspaceRoot: string | null | undefined;
  private workspacePackages: Map<string, string> | undefined;
  private readonly notedWorkspaceHelpers = new Set<string>();
  /** Runtime shims the generated logic.js must define (process / AbortController). */
  private readonly usedShims = new Set<string>();
  /** Lazy index of class-local CSS custom properties declared anywhere in the workspace. */
  private workspaceCssVars: Map<string, { value: string; file: string; line: number; initial?: boolean }[]> | undefined;
  private readonly workspaceVarNotes = new Set<string>();
  private readonly notedSnapshotAliases = new Set<string>();
  /** Width breakpoints discovered across CSS modules (name -> max-width DIP). */
  private readonly breakpointsByName = new Map<string, number>();
  /** Selector rules awaiting compile-time structural matching over the IR tree. */
  private readonly structuralRules: StructuralCssRule[] = [];
  /** CSS class names carried by each generated style id (for structural matching). */
  private readonly classNamesByStyle = new Map<string, Set<string>>();

  constructor(pkgDir: string, options: CompileOptions) {
    this.pkgDir = path.resolve(pkgDir);
    this.options = options;
    this.resolver = createResolver(
      options.theme,
      options.tokens as never,
      undefined,
      (name) => this.workspaceCssVar(name),
      (message) => this.noteApproximation('percent-branch-dropped', message),
      (name) => this.unknownCssVar(name),
    );
    const manifestPath = path.join(this.pkgDir, 'package.json');
    if (!fs.existsSync(manifestPath)) throw new CompileError(`missing package.json in ${this.pkgDir}`);
    const manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8')) as { name?: string };
    this.pkgName = typeof manifest.name === 'string' ? manifest.name : path.basename(this.pkgDir);
    this.entryFile = this.findEntry();
  }

  private findEntry(): string {
    const candidates = [
      path.join(this.pkgDir, 'src', 'client', 'index.ts'),
      path.join(this.pkgDir, 'src', 'client', 'index.tsx'),
      path.join(this.pkgDir, 'src', 'index.ts'),
      path.join(this.pkgDir, 'src', 'index.tsx'),
    ];
    for (const candidate of candidates) if (fs.existsSync(candidate)) return candidate;
    throw new CompileError(`no browser entry found (expected src/client/index.ts or src/index.ts) in ${this.pkgDir}`);
  }

  // ---------------------------------------------------------------- modules

  private loadModule(file: string): ModuleInfo {
    const absolute = path.resolve(file);
    const cached = this.modules.get(absolute);
    if (cached !== undefined) return cached;
    if (!fs.existsSync(absolute)) throw new CompileError(`module not found: ${path.relative(process.cwd(), absolute)}`);
    const module = parseModule(absolute);
    this.modules.set(absolute, module);
    this.compiledFiles.add(absolute);
    return module;
  }

  private importBinding(module: ModuleInfo, local: string): { record: ModuleInfo['imports'][number]; imported: string } | undefined {
    for (const record of module.imports) {
      for (const binding of record.bindings) {
        if (binding.local === local) return { record, imported: binding.imported };
      }
    }
    return undefined;
  }

  private resolveSpecifier(from: ModuleInfo, specifier: string): string {
    const base = path.resolve(path.dirname(from.file), specifier);
    const candidates = [base, `${base}.ts`, `${base}.tsx`, path.join(base, 'index.ts'), path.join(base, 'index.tsx')];
    for (const candidate of candidates) {
      if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) return candidate;
    }
    const workspace = this.resolveWorkspaceSpecifier(specifier);
    if (workspace !== undefined) return workspace;
    throw new CompileError(`cannot resolve module '${specifier}' from ${path.relative(process.cwd(), from.file)}`);
  }

  // ------------------------------------------------------------ workspace

  /** The monorepo root (the nearest ancestor with pnpm-workspace.yaml), if any. */
  private findWorkspaceRoot(): string | undefined {
    if (this.workspaceRoot !== undefined) return this.workspaceRoot ?? undefined;
    let dir = this.pkgDir;
    for (let depth = 0; depth < 12; depth += 1) {
      if (fs.existsSync(path.join(dir, 'pnpm-workspace.yaml')) || fs.existsSync(path.join(dir, 'pnpm-workspace.yml'))) {
        this.workspaceRoot = dir;
        return dir;
      }
      const parent = path.dirname(dir);
      if (parent === dir) break;
      dir = parent;
    }
    this.workspaceRoot = null;
    return undefined;
  }

  /** package name -> package directory for every workspace package under `packages/`. */
  private workspaceIndex(): Map<string, string> {
    if (this.workspacePackages !== undefined) return this.workspacePackages;
    const packages = new Map<string, string>();
    this.workspacePackages = packages;
    const root = this.findWorkspaceRoot();
    if (root === undefined) return packages;
    const visit = (dir: string, depth: number): void => {
      if (depth > 4) return;
      let entries: fs.Dirent[];
      try {
        entries = fs.readdirSync(dir, { withFileTypes: true });
      } catch {
        return;
      }
      for (const entry of entries) {
        if (!entry.isDirectory() || entry.name === 'node_modules' || entry.name.startsWith('.')) continue;
        const full = path.join(dir, entry.name);
        const manifest = path.join(full, 'package.json');
        if (fs.existsSync(manifest)) {
          try {
            const parsed = JSON.parse(fs.readFileSync(manifest, 'utf8')) as { name?: unknown };
            if (typeof parsed.name === 'string') packages.set(parsed.name, full);
          } catch {
            // an unreadable manifest cannot name a package
          }
        }
        visit(full, depth + 1);
      }
    };
    visit(path.join(root, 'packages'), 1);
    return packages;
  }

  /**
   * Resolve a workspace package subpath to its TypeScript source (the `exports`
   * types path mirrors the `src/` layout). Used for pure helpers the package
   * imports from sibling workspace packages; a package dependency is inlined
   * only when the referenced function body is lowerable.
   */
  /** The primitives package's root or a subpath entry of it
   * (`@deepseek-ai/dsh-client-ui-primitives/client`): the official packages
   * import the client entry, the primitive set is the same either way. */
  private isPrimitivesSpecifier(specifier: string): boolean {
    return specifier === '@deepseek-ai/dsh-client-ui-primitives'
      || specifier.startsWith('@deepseek-ai/dsh-client-ui-primitives/');
  }

  private resolveWorkspaceSpecifier(specifier: string): string | undefined {
    if (!specifier.startsWith('@')) return undefined;
    const segments = specifier.split('/');
    if (segments.length < 2) return undefined;
    const name = `${segments[0]}/${segments[1]}`;
    const dir = this.workspaceIndex().get(name);
    if (dir === undefined) return undefined;
    const subpath = segments.slice(2).join('/');
    const src = path.join(dir, 'src');
    const candidates: string[] = [];
    if (subpath === '') {
      candidates.push(path.join(src, 'index.ts'), path.join(src, 'index.tsx'), path.join(dir, 'index.ts'));
    } else {
      candidates.push(
        path.join(src, `${subpath}.ts`),
        path.join(src, `${subpath}.tsx`),
        path.join(src, subpath, 'index.ts'),
        path.join(src, subpath, 'index.tsx'),
      );
      try {
        const manifest = JSON.parse(fs.readFileSync(path.join(dir, 'package.json'), 'utf8')) as { exports?: Record<string, unknown> };
        const entry = manifest.exports?.[`./${subpath}`];
        const types = typeof entry === 'object' && entry !== null ? (entry as { types?: unknown }).types : undefined;
        if (typeof types === 'string') {
          const rest = types
            .replace(/^\.\//, '')
            .replace(/^lib\/types\//, '')
            .replace(/^lib\//, '')
            .replace(/\.d\.ts$/, '')
            .replace(/\.js$/, '');
          candidates.push(path.join(src, `${rest}.ts`), path.join(src, `${rest}.tsx`), path.join(src, rest, 'index.ts'));
        }
      } catch {
        // no manifest exports: the src candidates above still apply
      }
    }
    for (const candidate of candidates) {
      if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) return candidate;
    }
    return undefined;
  }

  /** Follow `export { x } from '…'` chains to the declaring module. */
  private resolveExported(module: ModuleInfo, name: string, seen = new Set<string>()): { module: ModuleInfo; entry: TopLevel } | undefined {
    const entry = module.exports.get(name) ?? module.declarations.get(name);
    if (entry === undefined) {
      for (const from of module.exportAll) {
        const key = `${module.file}#all#${from}#${name}`;
        if (seen.has(key)) continue;
        seen.add(key);
        const target = this.resolveValueModule(module, { record: { specifier: from } });
        if (target === undefined) continue;
        const found = this.resolveExported(target, name, seen);
        if (found !== undefined) return found;
      }
      return undefined;
    }
    if (entry.kind !== 're-export') return { module, entry };
    const key = `${module.file}#${name}`;
    if (seen.has(key)) return undefined;
    seen.add(key);
    const target = this.resolveValueModule(module, { record: { specifier: entry.from } });
    if (target === undefined) return undefined;
    return this.resolveExported(target, entry.imported, seen);
  }

  /** Last-resort value for a custom property set by runtime code (not in CSS). */
  private unknownCssVar(name: string): string {
    this.noteApproximation('undefined-token', `custom property '${name}' has no definition; approximated`);
    return /color|bg|background|label|border|shadow|fill|stroke/i.test(name) ? '#00000000' : '0px';
  }

  /**
   * A class-local custom property declared in another workspace package
   * (`--dsh-composer-side-clearance` in ui-conversation). The theme snapshot
   * cannot know these, so the compiler indexes workspace CSS once and inlines a
   * static value; every approximation is recorded in coverage.notes.
   */
  private workspaceCssVar(name: string): string | undefined {
    if (name === '--dsh-windows-titlebar-height') {
      this.noteApproximation('titlebar-height-zero', 'runtime window titlebar variable approximated as 0px');
      return '0px';
    }
    if (this.workspaceCssVars === undefined) {
      this.workspaceCssVars = new Map();
      const root = this.findWorkspaceRoot();
      if (root !== undefined) {
        const visit = (dir: string, depth: number): void => {
          if (depth > 8) return;
          let entries: fs.Dirent[];
          try {
            entries = fs.readdirSync(dir, { withFileTypes: true });
          } catch {
            return;
          }
          for (const entry of entries) {
            if (entry.isDirectory()) {
              if (entry.name === 'node_modules' || entry.name === 'lib' || entry.name === 'dist' || entry.name.startsWith('.')) continue;
              visit(path.join(dir, entry.name), depth + 1);
              continue;
            }
            if (!entry.name.endsWith('.css')) continue;
            const file = path.join(dir, entry.name);
            let text: string;
            try {
              text = fs.readFileSync(file, 'utf8');
            } catch {
              continue;
            }
            const declaration = /(--[A-Za-z0-9_-]+)\s*:\s*([^;]+);/g;
            for (let match = declaration.exec(text); match !== null; match = declaration.exec(text)) {
              const value = match[2]!.replace(/\s+/g, ' ').trim();
              const line = text.slice(0, match.index).split('\n').length;
              const list = this.workspaceCssVars!.get(match[1]!) ?? [];
              list.push({ value, file, line });
              this.workspaceCssVars!.set(match[1]!, list);
            }
            // `@property --x { initial-value: … }` also defines the value the
            // browser uses while nothing sets the property (lower priority than
            // a real declaration).
            const propertyDeclaration = /@property\s+(--[A-Za-z0-9_-]+)\s*\{([^}]*)\}/g;
            for (let match = propertyDeclaration.exec(text); match !== null; match = propertyDeclaration.exec(text)) {
              const initial = /initial-value\s*:\s*([^;]+);/.exec(match[2]!);
              if (initial === null) continue;
              const line = text.slice(0, match.index).split('\n').length;
              const list = this.workspaceCssVars!.get(match[1]!) ?? [];
              list.push({ value: initial[1]!.trim(), file, line, initial: true });
              this.workspaceCssVars!.set(match[1]!, list);
            }
          }
        };
        visit(path.join(root, 'packages'), 1);
      }
    }
    const entries = this.workspaceCssVars.get(name);
    if (entries === undefined || entries.length === 0) return undefined;
    const ordered = [...entries].sort((a, b) => Number(a.initial === true) - Number(b.initial === true));
    const values = [...new Set(ordered.map((entry) => entry.value))];
    const chosen = values[0]!;
    if (!this.workspaceVarNotes.has(name)) {
      this.workspaceVarNotes.add(name);
      const sources = entries.slice(0, 3).map((entry) => `${this.rel(entry.file)}:${entry.line}=${entry.value}`).join(', ');
      this.notes.push(
        `CSS custom property '${name}' is not in the theme snapshot; inlined from workspace CSS `
          + `(${sources}${entries.length > 3 ? ', …' : ''}); using '${chosen}'${values.length > 1 ? ` (approximation of ${values.join(' / ')})` : ''}`,
      );
    }
    return chosen;
  }

  /** Published DSH utilities export their TS sources alongside the JS bundle.
   * Resolve from the importer so nested installs use the correct version.
   * Only parse the source; never execute a package to discover its exports. */
  private installedUtilitySource(module: ModuleInfo, specifier: string): string | undefined {
    if (!/^@deepseek-ai\/dsh-util-[a-z0-9-]+$/.test(specifier)) return undefined;
    try {
      return createRequire(module.file).resolve(`${specifier}/src/index.ts`);
    } catch (error) {
      const code = (error as NodeJS.ErrnoException).code;
      if (code === 'MODULE_NOT_FOUND' || code === 'ERR_PACKAGE_PATH_NOT_EXPORTED') return undefined;
      throw error;
    }
  }

  /** Resolve a value import to its source for normal, strict helper lowering. */
  private resolveValueModule(module: ModuleInfo, binding: { record: { specifier: string } }): ModuleInfo | undefined {
    const specifier = binding.record.specifier;
    if (specifier.startsWith('.')) return this.loadModule(this.resolveSpecifier(module, specifier));
    const workspace = this.resolveWorkspaceSpecifier(specifier);
    const target = workspace ?? this.installedUtilitySource(module, specifier);
    if (target !== undefined) {
      if (!this.notedWorkspaceHelpers.has(specifier)) {
        this.notedWorkspaceHelpers.add(specifier);
        const source = workspace === undefined ? 'installed' : 'workspace';
        this.notes.push(`${this.rel(module.file)}: value import '${specifier}' resolved to ${source} source (helper inlined)`);
      }
      return this.loadModule(target);
    }
    return undefined;
  }


  private cssModuleFor(module: ModuleInfo, specifier: string, at: number): CssBinding {
    const file = this.resolveSpecifier(module, specifier);
    const cached = this.cssModules.get(file);
    if (cached !== undefined) return cached;
    const sourceText = fs.readFileSync(file, 'utf8');
    if (sourceText.includes('--dsw-alias-label-quaternary') && !this.notedSnapshotAliases.has('quaternary')) {
      this.notedSnapshotAliases.add('quaternary');
      this.notes.push(
        `--dsw-alias-label-quaternary has no upstream definition; the token snapshot aliases it to --dsw-alias-label-tertiary `
          + '(recorded as a compile-time approximation)',
      );
    }
    const result = compileCssModule(file, this.resolver, () => `s${this.styleCounter++}`, {
      followImports: new Map(),
    });
    for (const [styleId, style] of result.styles) this.styles.set(styleId, style);
    for (const [className, styleId] of result.classes) {
      if (!this.styleClassNames.has(styleId)) this.styleClassNames.set(styleId, `.${className}`);
      const names = this.classNamesByStyle.get(styleId) ?? new Set<string>();
      names.add(className);
      this.classNamesByStyle.set(styleId, names);
    }
    for (const rule of result.structuralRules) this.structuralRules.push(rule);
    for (const query of result.breakpoints) this.breakpoints.add(query);
    for (const [breakpoint, width] of result.mediaBreakpoints) {
      const existing = this.breakpointsByName.get(breakpoint);
      if (existing !== undefined && existing !== width) {
        throw new CompileError(`breakpoint '${breakpoint}' is ${existing}px in one stylesheet and ${width}px in another`, [{ file, line: 1, column: 1 }]);
      }
      this.breakpointsByName.set(breakpoint, width);
    }
    for (const note of result.notes) {
      this.notes.push(`${this.rel(file)}: ${note}`);
      this.categorizeCssNote(note);
    }
    if (/(?:cqh|cqw|cqmin|cqmax)\b/i.test(sourceText)) {
      this.noteApproximation('container-query-unit', `${this.rel(file)}: cqh/cqw approximated with viewport units`);
    }
    const binding: CssBinding = { module: result, file };
    this.cssModules.set(file, binding);
    this.compiledFiles.add(file);
    void at;
    return binding;
  }

  // ------------------------------------------------------------ entry scan

  /**
   * Find the render surface by scanning the entry's `apply` in source order,
   * including registrations that sit behind a local helper function
   * (`registerAgentTeamUi(ctx)`) or inside a `ctx.slots.inject(...)` callback.
   * The registrations become `ir.slots` *and* a runtime `__np.apply` replay, so
   * the native runtime can also discover them by executing the plugin.
   */
  private collectSlots(): void {
    const { module, applyEntry } = this.applyDeclaration();
    this.readPluginInject(module);
    const found = this.scanFunction(module, applyEntry, new Set<string>());
    let nativeRegistration = false;
    walk(applyEntry, node => {
      if (node.type === 'CallExpression' && this.calleeText(unwrapTs(node.callee as Node)) === 'ctx.inputTriggers.registerSource') nativeRegistration = true;
    });
    if (found === 0 && this.actionCardBodies.size === 0 && !nativeRegistration) {
      throw new CompileError(
        `${path.relative(process.cwd(), this.entryFile)}: no ctx.slots.register({name}, Component) call found -> the transpiler cannot find a render surface`,
      );
    }
    this.auditApply(module, applyEntry);
    this.deferUnsupportedApplyClosures();
  }

  // -------------------------------------------------------- apply contract

  /** One `apply()` side effect the synthesized `__np.apply` cannot replay. */
  private readonly applyAuditFindings: {
    module: ModuleInfo;
    at: number;
    call: string;
    file: string;
    line: number;
    message: string;
  }[] = [];
  private readonly auditedApplyFunctions = new Set<string>();
  private readonly declaredOwnerCallbacks = new Set<string>();
  private readonly nativeApplyClosures: Node[] = [];
  private readonly nativeApplyReplays: { module: ModuleInfo; node: Node }[] = [];
  private readonly actionCardBodies = new Map<string, { module: ModuleInfo; call: Node; body: Node; component: string }>();
  private compilingActionCard = false;
  private readonly actionCardComponents = new Set<string>();

  private isActionCardRegister(callee: Node): boolean {
    if (callee.type !== 'MemberExpression' || propertyName(callee) !== 'register') return false;
    const face = unwrapTs(callee.object as Node);
    return face.type === 'MemberExpression' && propertyName(face) === 'actionCards';
  }

  private nativeApplyBoundCall(path: string): boolean {
    return ['ctx.inputTriggers.registerSource', 'ctx.sidebarRightTabs.register', 'ctx.slots.provideRoot', 'ctx.resources.register', 'ctx.resources.source', 'ctx.resources.pin', 'ctx.resources.dispose'].includes(path)
      || path.endsWith('.actionCards.register')
      || (this.options.applyEffects !== 'report' && ['ctx.uiSession.registerPendingInteraction', 'ctx.remote.$on'].includes(path));
  }
  private nativeApplyBoundNode(node: Node): boolean {
    const callee = unwrapTs(node.callee as Node);
    const path = this.calleeText(callee);
    if (this.isActionCardRegister(callee) || this.nativeApplyBoundCall(path)) return true;
    if (this.options.applyEffects === 'report' || path !== 'ctx.inject') return false;
    const services = callArguments(node)[0];
    if (services?.type !== 'ArrayExpression') return false;
    const names = arrayElements(services);
    return names.length > 0 && names.every(name => name?.type === 'StringLiteral' && ['shortcuts', 'actionCards', 'inputTriggers'].includes(String(name.value)));
  }
  private rememberNativeApply(module: ModuleInfo, node: Node): void {
    if (!this.nativeApplyReplays.some(item => item.module.file === module.file && item.node.span.start === node.span.start)) this.nativeApplyReplays.push({ module, node });
  }
  private recordActionCard(module: ModuleInfo, call: Node): void {
    const key = `${module.file}#${call.span.start}`;
    if (this.actionCardBodies.has(key)) return;
    const descriptor = callArguments(call)[0];
    if (descriptor === undefined || unwrapTs(descriptor).type !== 'ObjectExpression') {
      throw module.source.error('actionCards.register requires an object descriptor with a compiled Body component', call.span.start);
    }
    const entries = this.objectOptionEntries(unwrapTs(descriptor));
    const body = entries?.find(entry => entry.name === 'Body')?.value;
    if (body === undefined) throw module.source.error('actionCards.register descriptor requires Body', descriptor.span.start);
    const previous = this.compilingActionCard;
    this.compilingActionCard = true;
    let component: string;
    try { component = this.referencedComponentId(module, body, body.span.start); }
    finally { this.compilingActionCard = previous; }
    this.actionCardComponents.add(component);
    this.actionCardBodies.set(key, { module, call, body, component });
  }

  private actionCardBodySource(module: ModuleInfo, node: Node): string {
    const replacements: { start: number; end: number; code: string }[] = [];
    for (const body of this.actionCardBodies.values()) {
      if (body.module.file !== module.file || body.body.span.start < node.span.start || body.body.span.end > node.span.end) continue;
      const descriptor = callArguments(body.call)[0]!;
      const shorthand = ((unwrapTs(descriptor).properties as Node[] | undefined) ?? []).some(property => property.type === 'Identifier' && property.span.start === body.body.span.start);
      replacements.push({ start: body.body.span.start, end: body.body.span.end, code: (shorthand ? `${body.body.value}: ` : '') + JSON.stringify(body.component) });
    }
    let cursor = node.span.start;
    let source = '';
    for (const replacement of replacements.sort((a, b) => a.start - b.start)) {
      source += module.source.slice(cursor, replacement.start) + replacement.code;
      cursor = replacement.end;
    }
    return source + module.source.slice(cursor, node.span.end);
  }

  private nativeApplyWalk(module: ModuleInfo, node: Node, visit: (node: Node) => void): void {
    // Body functions become IR; their React imports are not apply dependencies.
    const bodies = [...this.actionCardBodies.values()].filter(body => body.module.file === module.file);
    walk(node, value => {
      if (bodies.some(body => value.span.start >= body.body.span.start && value.span.end <= body.body.span.end)) return;
      visit(value);
    });
  }

  private nativeApplyExpression(module: ModuleInfo, node: Node): string {
    let code = this.actionCardBodySource(module, node);
    if (node.type === 'MethodProperty') code = 'function' + code.slice(code.indexOf('('));
    const compiled = transpileNativeApply('var __nativeValue = (' + code + ');', { jsc: { parser: { syntax: 'typescript', tsx: true }, target: 'es5' }, isModule: false }).code;
    return '(function(){' + compiled + 'return __nativeValue;})()';
  }
  private nativeApplyStatement(module: ModuleInfo, node: Node): string {
    return transpileNativeApply(this.actionCardBodySource(module, node), { jsc: { parser: { syntax: 'typescript', tsx: true }, target: 'es5' }, isModule: false }).code;
  }
  private nativeApplyReplayLines(): string[] {
    const { module, applyEntry } = this.applyDeclaration();
    const captures: Node[] = [];
    if (this.nativeApplyReplays.length === 0 && !this.slots.some(slot => slot.injectCode !== undefined)) return [];
    const body = applyEntry.body as Node;
    const statements = (body.stmts as Node[] | undefined) ?? [];
    const referenced = new Set<string>();
    for (const item of this.nativeApplyReplays) this.nativeApplyWalk(item.module, item.node, value => { if (isIdentifier(value)) referenced.add(value.value); });
    for (const closure of this.nativeApplyClosures) walk(closure, value => { if (isIdentifier(value)) referenced.add(value.value); });
    let changed = true;
    while (changed) {
      changed = false;
      for (const statement of statements) {
        if (statement.type === 'FunctionDeclaration' && isIdentifier(statement.identifier) && referenced.has(statement.identifier.value)) {
          this.nativeApplyWalk(module, statement, value => { if (isIdentifier(value) && !referenced.has(value.value)) { referenced.add(value.value); changed = true; } });
        }
        if (statement.type !== 'VariableDeclaration') continue;
        for (const declaration of (statement.declarations as Node[] | undefined) ?? []) {
          if (isIdentifier(declaration.id) && referenced.has(declaration.id.value)) this.nativeApplyWalk(module, declaration, value => { if (isIdentifier(value) && !referenced.has(value.value)) { referenced.add(value.value); changed = true; } });
        }
      }
    }
    for (const statement of statements) {
      if (statement.type === 'FunctionDeclaration' && isIdentifier(statement.identifier) && referenced.has(statement.identifier.value)) captures.push(statement);
      if (statement.type === 'VariableDeclaration') {
        const declarations = (statement.declarations as Node[] | undefined) ?? [];
        if (declarations.some(value => isIdentifier(value.id) && referenced.has(value.id.value))) captures.push(statement);
      }
    }
    const calls = this.nativeApplyReplays.filter(item => !this.nativeApplyReplays.some(parent => parent !== item && parent.module.file === item.module.file && parent.node.span.start <= item.node.span.start && parent.node.span.end >= item.node.span.end));
    const statementsToReplay = [...captures.map(node => ({ module, node })), ...calls.filter(call => !captures.some(node => call.module.file === module.file && node.span.start <= call.node.span.start && node.span.end >= call.node.span.end))];
    const capturedNames = new Set<string>();
    for (const node of captures) {
      if (node.type === 'FunctionDeclaration' && isIdentifier(node.identifier)) capturedNames.add(node.identifier.value);
      for (const item of (node.declarations as Node[] | undefined) ?? []) if (isIdentifier(item.id)) capturedNames.add(item.id.value);
    }
    const dependencies: string[] = [];
    const emitted = new Set<string>();
    const bindings = new Map<string, string>();
    const captureDependency = (owner: ModuleInfo, name: string): void => {
      if (capturedNames.has(name) || GLOBAL_ALLOWLIST.has(name) || NEWABLE_GLOBALS.has(name)) return;
      const imported = this.importBinding(owner, name);
      if (imported?.record.typeOnly === true || imported?.record.bindings.find(binding => binding.local === name)?.typeOnly === true) return;
      if (!owner.declarations.has(name) && imported === undefined) return;
      const key = `${owner.file}#${name}`;
      if (emitted.has(key)) return;
      emitted.add(key);
      const previous = bindings.get(name);
      if (previous !== undefined && previous !== key) throw owner.source.error(`native apply dependency '${name}' has conflicting module owners`, 1);
      bindings.set(name, key);
      const target = imported === undefined ? undefined : this.resolveValueModule(owner, imported);
      const resolved = this.resolveExported(owner, name) ?? (target === undefined ? undefined : this.resolveExported(target, imported!.imported));
      const entry = resolved?.entry;
      const classEntry = this.resolveClass(owner, name);
      if (classEntry !== undefined) {
        this.classCode(classEntry);
        dependencies.push(`var ${name} = ${this.loweredClassReference(classEntry)};`);
        return;
      }
      const functionNode = entry?.kind === 'function' ? entry.node
        : entry?.kind === 'variable' && isNode(entry.init) && isFunctionNode(entry.init) ? entry.init : undefined;
      const fn = functionNode === undefined || resolved === undefined ? undefined : {module:resolved.module,node:functionNode};
      if (fn !== undefined && isFunctionNode(fn.node)) {
        this.nativeApplyWalk(fn.module, fn.node, value => { if (isIdentifier(value)) captureDependency(fn.module, value.value); });
        dependencies.push(`var ${name} = ${this.nativeApplyExpression(fn.module, fn.node)};`);
      } else {
        dependencies.push(`var ${name} = ${this.lowerIdentifier(this.moduleEnv(owner), {type:'Identifier',value:name,span:{start:1,end:1}} as Node)};`);
      }
    };
    for (const item of statementsToReplay) this.nativeApplyWalk(item.module, item.node, value => { if (isIdentifier(value)) captureDependency(item.module, value.value); });
    return [...dependencies, ...statementsToReplay.sort((a,b) => a.node.span.start - b.node.span.start).map(item => this.nativeApplyStatement(item.module, item.node) + ';')];
  }


  /**
   * `export const inject = ['slots', 'locale']` — the Cordis service list the
   * package declares (`ops/plugin-api.md` §2 A6). Resolved through re-exports
   * (`export { apply, inject } from './mount.ts'`) and carried in
   * `ir.plugin.inject`.
   */
  private readPluginInject(entry: ModuleInfo): void {
    let module = entry;
    for (let depth = 0; depth < 8; depth += 1) {
      const declaration = module.exports.get('inject') ?? module.declarations.get('inject');
      if (declaration === undefined) return;
      if (declaration.kind === 're-export') {
        module = this.loadModule(this.resolveSpecifier(module, declaration.from));
        continue;
      }
      if (declaration.kind !== 'variable' || declaration.init === null) {
        throw new CompileError(
          `${path.relative(process.cwd(), module.file)}: 'inject' must be an exported array literal of service names (Cordis inject declaration)`,
        );
      }
      const init = unwrapTs(declaration.init);
      if (init.type !== 'ArrayExpression') {
        throw new CompileError(
          `${path.relative(process.cwd(), module.file)}: 'inject' must be an array literal of service names (Cordis inject declaration)`,
        );
      }
      for (const element of arrayElements(init)) {
        if (element === undefined) continue;
        const value = unwrapTs(element);
        if (value.type !== 'StringLiteral' || typeof value.value !== 'string') {
          throw new CompileError(
            `${path.relative(process.cwd(), module.file)}: 'inject' entries must be string literals (Cordis service names)`,
          );
        }
        if (!this.pluginInject.includes(value.value)) this.pluginInject.push(value.value);
      }
      return;
    }
  }

  /**
   * Audit `apply()` against what the synthesized `__np.apply` actually replays:
   * slot registrations (plus the declarations that are pure metadata:
   * `ctx.locale.register`/`bind`, `ctx.effect` wrappers, local helper calls and
   * `ctx.slots.inject` callbacks). Everything else — a service call the native
   * runtime cannot bind, a store built outside a registration, an assignment —
   * used to be dropped without a word; it now fails the compile with
   * `文件:行号` and the official interface name, or lands in
   * `coverage.deferred.applySideEffects` when `--apply-effects report` asked for
   * the render surface only.
   */
  private auditApply(module: ModuleInfo, applyEntry: Node): void {
    this.auditApplyFunction(module, applyEntry);
    if (this.applyAuditFindings.length === 0) return;
    const mode = this.options.applyEffects ?? 'fail';
    if (mode === 'report') {
      for (const finding of this.applyAuditFindings) {
        this.deferredApplySideEffects.push({ call: finding.call, file: finding.file, line: finding.line });
      }
      return;
    }
    const first = this.applyAuditFindings[0]!;
    const rest = this.applyAuditFindings.length > 1
      ? `\n  apply() has ${this.applyAuditFindings.length - 1} more effect(s) the native replay cannot express: `
        + this.applyAuditFindings.slice(1, 6).map((finding) => `${finding.file}:${finding.line} ${finding.call}`).join('; ')
      : '';
    throw first.module.source.error(first.message + rest, first.at);
  }

  /** Report mode preserves the render surface without hoisting a callback out of
   * an unsupported parent scope or replaying an unsupported captured initializer. */
  private deferUnsupportedApplyClosures(): void {
    if (this.options.applyEffects !== 'report') return;
    const deferred = new Set<Node>();
    for (const slot of this.slots) {
      const source = slot.injectSource;
      if (source === undefined) continue;
      const { module, node } = source;
      const findings = this.applyAuditFindings.filter(finding => finding.module.file === module.file);
      if (findings.length === 0) continue;
      const unsupported: { node: Node; call: string; file: string; line: number }[] = [];
      walk(module.program, value => {
        for (const finding of findings) {
          if (value.span.start === finding.at) unsupported.push({ node: value, ...finding });
        }
      });
      const contains = (parent: Node, child: Node): boolean => parent.span.start <= child.span.start && parent.span.end >= child.span.end;
      const scopes: Node[] = [];
      walk(module.program, value => {
        if (value.type === 'BlockStatement' && contains(value, node)) scopes.push(value);
      });
      scopes.sort((a, b) => (b.span.end - b.span.start) - (a.span.end - a.span.start));
      const declarations = new Map<string, Node>();
      for (const scope of scopes) for (const statement of (scope.stmts as Node[] | undefined) ?? []) {
        if (statement.type === 'VariableDeclaration') for (const declaration of (statement.declarations as Node[] | undefined) ?? []) {
          if (isIdentifier(declaration.id)) declarations.set(declaration.id.value, declaration);
        }
        if (statement.type === 'FunctionDeclaration' && isIdentifier(statement.identifier)) declarations.set(statement.identifier.value, statement);
      }
      const visited = new Set<Node>();
      const reasonFor = (value: Node): typeof unsupported[number] | undefined => {
        if (visited.has(value)) return undefined;
        visited.add(value);
        const direct = unsupported.find(finding => contains(finding.node, value) || contains(value, finding.node));
        if (direct !== undefined) return direct;
        let reason: typeof unsupported[number] | undefined;
        walk(value, identifier => {
          if (reason !== undefined || !isIdentifier(identifier)) return;
          const declaration = declarations.get(identifier.value);
          if (declaration !== undefined) reason = reasonFor(declaration);
        });
        return reason;
      };
      const finding = reasonFor(node);
      if (finding === undefined) continue;
      delete slot.injectCode;
      deferred.add(node);
      this.deferredApplySideEffects.push({
        call: 'slots.register(' + JSON.stringify(slot.name) + ').inject',
        file: this.rel(module.file),
        line: this.lineOf(module, node.span.start),
        reason: 'callback scope or captured initializer depends on deferred ' + finding.call + ' at ' + finding.file + ':' + finding.line,
      });
    }
    for (let index = this.nativeApplyClosures.length - 1; index >= 0; index--) {
      if (deferred.has(this.nativeApplyClosures[index]!)) this.nativeApplyClosures.splice(index, 1);
    }
  }

  private auditApplyFunction(module: ModuleInfo, fnNode: Node): void {
    const body = fnNode.body as Node | undefined;
    if (!isNode(body) || body.type !== 'BlockStatement') return;
    const key = `${module.file}#${body.span.start}`;
    if (this.auditedApplyFunctions.has(key)) return;
    this.auditedApplyFunctions.add(key);
    const aliases = { slotFaces: new Set<string>(), registerFns: new Set<string>() };
    this.collectSlotAliases(module, body, aliases);
    for (const statement of (body.stmts as Node[] | undefined) ?? []) this.auditApplyStatement(module, statement, aliases);
  }

  private auditApplyStatement(module: ModuleInfo, node: Node, aliases: { slotFaces: Set<string>; registerFns: Set<string> }): void {
    const value = unwrapTs(node);
    switch (value.type) {
      case 'VariableDeclaration':
        for (const item of (value.declarations as Node[] | undefined) ?? []) {
          const init = item.init as Node | undefined;
          if (isNode(init)) this.auditApplyValue(module, init, aliases);
        }
        return;
      case 'ExpressionStatement':
        this.auditApplyEffect(module, unwrapTs(value.expression as Node), aliases);
        return;
      case 'IfStatement': {
        this.auditApplyValue(module, unwrapTs(value.test as Node), aliases);
        const consequent = unwrapTs(value.consequent as Node);
        if (consequent.type === 'BlockStatement') {
          for (const statement of (consequent.stmts as Node[] | undefined) ?? []) this.auditApplyStatement(module, statement, aliases);
        } else this.auditApplyStatement(module, consequent, aliases);
        const alternate = value.alternate === undefined || value.alternate === null ? undefined : unwrapTs(value.alternate as Node);
        if (alternate !== undefined) {
          if (alternate.type === 'BlockStatement') {
            for (const statement of (alternate.stmts as Node[] | undefined) ?? []) this.auditApplyStatement(module, statement, aliases);
          } else this.auditApplyStatement(module, alternate, aliases);
        }
        return;
      }
      case 'BlockStatement':
        for (const statement of (value.stmts as Node[] | undefined) ?? []) this.auditApplyStatement(module, statement, aliases);
        return;
      case 'ReturnStatement':
        if (isNode(value.argument)) this.auditApplyValue(module, value.argument as Node, aliases);
        return;
      case 'ForOfStatement': {
        this.auditApplyValue(module, unwrapTs(value.right as Node), aliases);
        const body = unwrapTs(value.body as Node);
        if (body.type === 'BlockStatement') {
          for (const statement of (body.stmts as Node[] | undefined) ?? []) this.auditApplyStatement(module, statement, aliases);
        } else this.auditApplyStatement(module, body, aliases);
        return;
      }
      case 'TryStatement': {
        const block = unwrapTs(value.block as Node);
        if (block.type === 'BlockStatement') {
          for (const statement of (block.stmts as Node[] | undefined) ?? []) this.auditApplyStatement(module, statement, aliases);
        }
        const handler = value.handler as Node | undefined;
        if (isNode(handler)) {
          const handlerBody = unwrapTs(handler.body as Node);
          if (handlerBody.type === 'BlockStatement') {
            for (const statement of (handlerBody.stmts as Node[] | undefined) ?? []) this.auditApplyStatement(module, statement, aliases);
          }
        }
        return;
      }
      case 'EmptyStatement':
      case 'FunctionDeclaration':
      case 'ClassDeclaration':
        // Not executed by apply(): a declaration is a value the registrations may use.
        return;
      default:
        this.applyAuditFindings.push({
          module,
          at: value.span.start,
          call: `<${value.type}>`,
          file: this.rel(module.file),
          line: this.lineOf(module, value.span.start),
          message:
            `apply() statement '${value.type}' is not replayable: the native runtime only re-registers slots, so this statement would be dropped `
            + '(see .research/native-plugin/spec/00-overview.md: apply() service wiring must be bound by np-integration/np-runtime)',
        });
    }
  }

  /** Expression statement: only effectful calls reach here. */
  private auditApplyEffect(module: ModuleInfo, node: Node, aliases: { slotFaces: Set<string>; registerFns: Set<string> }): void {
    if (node.type === 'YieldExpression' || node.type === 'AwaitExpression') {
      // A generator inject callback yields its registration calls
      // (`ctx.slots.inject(name, function* () { yield ctx.slots.register(...) })`).
      const argument = node.argument as Node | undefined;
      if (isNode(argument)) this.auditApplyEffect(module, unwrapTs(argument), aliases);
      return;
    }
    if (node.type !== 'CallExpression') {
      this.auditApplyValue(module, node, aliases);
      this.applyAuditFindings.push({
        module,
        at: node.span.start,
        call: `<${node.type}>`,
        file: this.rel(module.file),
        line: this.lineOf(module, node.span.start),
        message: `apply() expression '${node.type}' is a side effect the native replay cannot express (only slot registrations and locale declarations are replayed)`,
      });
      return;
    }
    const callee = unwrapTs(node.callee as Node);
    const path = this.calleeText(callee);
    const args = callArguments(node);
    if (this.isSlotRegisterCall(callee, aliases)) {
      for (const argument of args) this.auditApplyValue(module, argument, aliases);
      return;
    }
    if (this.isSlotInjectCall(callee, aliases)) {
      const callback = args[args.length - 1];
      if (callback !== undefined && isNode(callback)) this.auditApplyFunctionLike(module, callback);
      return;
    }
    if (this.nativeApplyBoundNode(node)) { this.rememberNativeApply(module, node); return; }
    if (path === 'ctx.effect') {
      let native = false; walk(node, value => { if (value.type === 'CallExpression' && this.nativeApplyBoundNode(value)) native = true; });
      if (native) this.rememberNativeApply(module, node);
      const callback = args[0];
      if (callback !== undefined && isNode(callback)) this.auditApplyFunctionLike(module, callback);
      return;
    }
    if (path === 'ctx.locale.register') {
      this.recordLocaleRegister(module, node, 'ctx.locale.register');
      return;
    }
    if (path === 'ctx.locale.bind') return;
    if (path === 'ctx.defineStore') {
      // Store declarations are replayed by the synthesized apply.
      this.declareStore(module, node);
      return;
    }
    if (path === 'ctx.slots.registerFactory') {
      // Factory definitions are replayed by the synthesized apply; audit the
      // arguments (the component identifier is a value) and keep going.
      for (const argument of args) this.auditApplyValue(module, argument, aliases);
      return;
    }
    if (isIdentifier(callee)) {
      const helper = this.resolveLocalFunction(module, callee.value);
      if (helper !== undefined) {
        this.auditApplyFunction(helper.module, helper.node);
        return;
      }
    }
    this.applyAuditFindings.push({
      module,
      at: node.span.start,
      call: path,
      file: this.rel(module.file),
      line: this.lineOf(module, node.span.start),
      message:
        `apply() calls '${path}', an official interface the native apply replay does not bind: only ctx.slots.register / ctx.slots.inject / `
        + 'ctx.effect / ctx.locale.register / ctx.locale.bind are replayed, so this wiring would be dropped '
        + '(见 ops/plugin-api.md §2 A7、§1.5 服务面). Bind it in np-integration/np-runtime before compiling the package.',
    });
  }

  /** Expression position: flag only the service calls the replay cannot bind. */
  private auditApplyValue(module: ModuleInfo, node: Node, aliases: { slotFaces: Set<string>; registerFns: Set<string> }): void {
    const value = unwrapTs(node);
    if (isFunctionLike(value)) return;
    if (value.type === 'CallExpression' || value.type === 'NewExpression') {
      const callee = unwrapTs(value.callee as Node);
      const path = this.calleeText(callee);
      const args = callArguments(value);
      if (value.type === 'CallExpression' && (this.isSlotRegisterCall(callee, aliases) || this.isSlotInjectCall(callee, aliases))) {
        for (const argument of args) this.auditApplyValue(module, argument, aliases);
        return;
      }
      if (this.nativeApplyBoundNode(value)) { this.rememberNativeApply(module, value); return; }
      if (path === 'ctx.effect') {
        let native = false; walk(value, item => { if (item.type === 'CallExpression' && this.nativeApplyBoundNode(item)) native = true; });
        if (native) this.rememberNativeApply(module, value);
        const callback = args[0];
        if (callback !== undefined && isNode(callback)) this.auditApplyFunctionLike(module, callback);
        return;
      }
      if (path === 'ctx.locale.register') {
        this.recordLocaleRegister(module, value, path);
        return;
      }
      if (path === 'ctx.locale.bind' || path === 'ctx.slots') return;
      if (path === 'ctx.defineStore') {
        this.declareStore(module, value);
        return;
      }
      if (path === 'ctx.slots.registerFactory') {
        for (const argument of args) this.auditApplyValue(module, argument, aliases);
        return;
      }
      if (path.startsWith('ctx.') && path !== 'ctx.slots.register') {
        this.applyAuditFindings.push({
          module,
          at: value.span.start,
          call: path,
          file: this.rel(module.file),
          line: this.lineOf(module, value.span.start),
          message:
            `apply() reads '${path}', an official service face (Cordis inject, ops/plugin-api.md §1.5) that the native apply replay does not bind; `
            + 'the value would be silently missing at runtime. Bind it in np-integration/np-runtime first.',
        });
      }
      for (const argument of args) this.auditApplyValue(module, argument, aliases);
      return;
    }
    for (const child of this.childNodesInSourceOrder(value)) this.auditApplyValue(module, child, aliases);
  }

  /** A callback passed to `ctx.effect` / `ctx.slots.inject`: scan its body as apply code. */
  private auditApplyFunctionLike(module: ModuleInfo, node: Node): void {
    const value = unwrapTs(node);
    const body = value.body as Node | undefined;
    if (!isNode(body)) return;
    if (body.type === 'BlockStatement') {
      this.auditApplyFunction(module, value);
      return;
    }
    this.auditApplyValue(module, body, { slotFaces: new Set<string>(), registerFns: new Set<string>() });
  }

  private recordLocaleRegister(module: ModuleInfo, call: Node, callText: string): void {
    const args = callArguments(call);
    const first = args[0] === undefined ? undefined : unwrapTs(args[0]!);
    const namespace = first === undefined ? undefined : this.staticStringValue(module, first);
    if (namespace === undefined) {
      this.applyAuditFindings.push({
        module,
        at: call.span.start,
        call: callText,
        file: this.rel(module.file),
        line: this.lineOf(module, call.span.start),
        message:
          'ctx.locale.register needs a static namespace string (official ctx.locale.register(ns, dicts), packages/client/locale/src/client/index.ts:379-421) '
          + 'so ir.slots[].locale can point at it',
      });
      return;
    }
    if (!this.deferredLocaleNamespaces.some((entry) => entry.namespace === namespace)) {
      this.deferredLocaleNamespaces.push({
        namespace,
        file: this.rel(module.file),
        line: this.lineOf(module, call.span.start),
      });
    }
    // The dictionaries themselves travel in `ir.locale` (the runtime loads them
    // for the `t` seat). They are read only when statically resolvable: an
    // unresolvable dictionary is a LocaleNote at render time, never invented.
    if (this.localeDictionaries[namespace] !== undefined) return;
    const dictionaries = args[1] === undefined ? undefined : this.staticDictionary(module, unwrapTs(args[1]!), namespace);
    if (dictionaries === undefined) {
      this.notes.push(
        `${this.rel(module.file)}:${this.lineOf(module, call.span.start)}: ctx.locale.register('${namespace}') dictionaries are not statically resolvable, `
          + 'so ir.locale carries no entries for this namespace and the host falls back to the translation keys (LocaleNote)',
      );
      return;
    }
    this.localeDictionaries[namespace] = dictionaries;
    const languages = Object.entries(dictionaries)
      .filter(([, value]) => typeof value === 'object')
      .map(([key]) => key);
    const keys = languages.length > 0
      ? new Set(languages.flatMap((language) => Object.keys(dictionaries[language] as Record<string, string>))).size
      : Object.keys(dictionaries).length;
    this.localeCoverage.push({
      namespace,
      ...(languages.length === 0 ? {} : { languages }),
      keys,
      file: this.rel(module.file),
      line: this.lineOf(module, call.span.start),
    });
  }

  /**
   * Resolve one `ctx.locale.register(ns, dicts)` dictionary table:
   * `{ zh, en, … }` (language -> {key: text}) or a single-language
   * `{ key: text }`. Only static string translations convert; anything dynamic
   * (a function, a computed value) makes the whole namespace unresolvable.
   */
  private staticDictionary(module: ModuleInfo, node: Node, namespace: string): Record<string, string | Record<string, string>> | undefined {
    const value = this.resolveStaticObject(module, node, 0);
    if (value === undefined) return undefined;
    const nested = new Map<string, Record<string, string>>();
    const flat = new Map<string, string>();
    for (const entry of value) {
      const map = this.resolveStaticObject(entry.module, entry.value, 0);
      if (map !== undefined) {
        const translations: Record<string, string> = {};
        for (const inner of map) {
          const text = this.staticTranslation(inner.module, inner.value);
          if (text === undefined) return undefined;
          translations[inner.name] = text;
        }
        nested.set(entry.name, translations);
        continue;
      }
      const text = this.staticTranslation(entry.module, entry.value);
      if (text === undefined) return undefined;
      flat.set(entry.name, text);
    }
    const languageNames = [...nested.keys()].filter((name) => (OFFICIAL_LOCALES as readonly string[]).includes(name));
    if (languageNames.length > 0) {
      // Multi-language table: every object member must be an official language.
      if (nested.size !== languageNames.length || flat.size > 0) {
        this.notes.push(
          `${this.rel(module.file)}: ctx.locale.register('${namespace}') mixes language tables with other members; only the official-language tables are carried in ir.locale`,
        );
      }
      const languages: Record<string, Record<string, string>> = {};
      for (const name of languageNames) languages[name] = nested.get(name)!;
      return languages;
    }
    if (nested.size > 0) {
      // Object-valued members that are not language codes: not a shape the
      // runtime dictionary loader understands.
      return undefined;
    }
    return Object.fromEntries(flat);
  }

  /** A static translation string: a literal, a template without holes, or a module const. */
  private staticTranslation(module: ModuleInfo, node: Node): string | undefined {
    return this.staticStringValue(module, node);
  }

  /**
   * Resolve a value to its static object entries: an object literal, a
   * `{ zh, en }` shorthand table, or a module-level const (possibly imported).
   */
  private resolveStaticObject(module: ModuleInfo, node: Node, depth: number): { name: string; module: ModuleInfo; value: Node }[] | undefined {
    if (depth > 6) return undefined;
    const value = unwrapTs(node);
    if (value.type === 'ObjectExpression') {
      const entries = this.objectOptionEntries(value);
      if (entries === undefined) return undefined;
      return entries.map((entry) => ({ name: entry.name, module, value: entry.value }));
    }
    if (!isIdentifier(value)) return undefined;
    const declaration = module.declarations.get(value.value) ?? module.exports.get(value.value);
    if (declaration !== undefined) {
      if (declaration.kind !== 'variable' || declaration.init === null) return undefined;
      return this.resolveStaticObject(module, declaration.init, depth + 1);
    }
    const binding = this.importBinding(module, value.value);
    if (binding === undefined || !binding.record.specifier.startsWith('.')) return undefined;
    const target = this.loadModule(this.resolveSpecifier(module, binding.record.specifier));
    const imported = target.exports.get(binding.imported) ?? target.declarations.get(binding.imported);
    if (imported === undefined || imported.kind !== 'variable' || imported.init === null) return undefined;
    return this.resolveStaticObject(target, imported.init, depth + 1);
  }

  private isSlotInjectCall(callee: Node, aliases: { slotFaces: Set<string>; registerFns: Set<string> }): boolean {
    if (callee.type !== 'MemberExpression') return false;
    if (propertyName(callee) !== 'inject') return false;
    const object = unwrapTs(callee.object as Node);
    if (isIdentifier(object)) return aliases.slotFaces.has(object.value);
    return object.type === 'MemberExpression' && propertyName(object) === 'slots';
  }

  /** The dotted source text of a callee (`ctx.locale.register`, `registerUi`). */
  private calleeText(node: Node): string {
    const value = unwrapTs(node);
    if (isIdentifier(value)) return value.value;
    if (value.type === 'MemberExpression') {
      const object = this.calleeText(value.object as Node);
      const name = propertyName(value);
      if (name === undefined) return object;
      return object === '' ? name : `${object}.${name}`;
    }
    return `<${value.type}>`;
  }

  /** Scan one function for registrations; returns how many were recorded. */
  private scanFunction(module: ModuleInfo, fnNode: Node, seenFns: Set<string>, subs?: Map<string, { text?: string; node?: Node }>): number {
    const body = fnNode.body as Node | undefined;
    if (!isNode(body) || body.type !== 'BlockStatement') return 0;
    const aliases = { slotFaces: new Set<string>(), registerFns: new Set<string>() };
    this.collectSlotAliases(module, body, aliases);
    const statements = (body.stmts as Node[] | undefined) ?? [];
    let found = 0;
    for (const statement of statements) found += this.scanNode(module, statement, seenFns, aliases, subs);
    return found;
  }

  /**
   * The declarations the apply body itself makes, descending into blocks and
   * control statements but never into a nested function or class: those are the
   * bindings a registration expression can name from anywhere in `apply`.
   */
  private topLevelDeclarations(root: Node): Set<Node> {
    const found = new Set<Node>();
    const visit = (node: Node | undefined | null): void => {
      if (!isNode(node)) return;
      if (node.type === 'BlockStatement') { for (const statement of (node.stmts as Node[] | undefined) ?? []) visit(statement); return; }
      if (node.type === 'VariableDeclaration') { found.add(node); return; }
      if (node.type === 'IfStatement') { visit(node.consequent as Node); visit(node.alternate as Node); return; }
      if (node.type === 'ForStatement' || node.type === 'ForOfStatement' || node.type === 'ForInStatement') { visit(node.body as Node); return; }
      if (node.type === 'TryStatement') { visit(node.block as Node); visit(node.handler?.body as Node); visit(node.finalizer as Node); return; }
    };
    visit(root);
    return found;
  }

  /**
   * `const { register } = ctx.slots` / `const slots = ctx.slots` / `const bind =
   * ctx.slots.register.bind(ctx.slots)` — names that behave like the slot face.
   */
  private collectSlotAliases(module: ModuleInfo, root: Node, aliases: { slotFaces: Set<string>; registerFns: Set<string> }): void {
    // Only the apply body's own declarations are registration-time bindings: a
    // `const id = …` inside a helper function is a closure local of that call,
    // and inlining it at another registration site would read the wrong scope.
    const topLevel = this.topLevelDeclarations(root);
    walk(root, (node) => {
      if (node.type !== 'VariableDeclaration') return;
      for (const item of (node.declarations as Node[] | undefined) ?? []) {
        const init = item.init as Node | undefined;
        if (!isNode(init)) continue;
        const boundName = unwrapTs(item.id as Node);
        if (isIdentifier(boundName) && topLevel.has(node)) this.applyBindings.set(boundName.value, { module, init });
        const value = unwrapTs(init);
        if (value.type === 'CallExpression') {
          // `const t = ctx.locale.bind(NS)`: the locale reader used by thunked
          // labels and selector bodies is the logic runtime's ctx.t.
          const callee = unwrapTs(value.callee as Node);
          if (callee.type === 'MemberExpression' && propertyName(callee) === 'bind') {
            const face = unwrapTs(callee.object as Node);
            if (face.type === 'MemberExpression' && propertyName(face) === 'locale') {
              const target = unwrapTs(item.id as Node);
              if (isIdentifier(target)) this.applyLocaleBinders.set(target.value, 'ctx.t');
            }
          }
          continue;
        }
        if (value.type !== 'MemberExpression') continue;
        if (propertyName(value) !== 'slots') continue;
        const target = unwrapTs(item.id as Node);
        if (isIdentifier(target)) { aliases.slotFaces.add(target.value); continue; }
        if (target.type === 'ObjectPattern') {
          for (const property of (target.properties as Node[] | undefined) ?? []) {
            if (property.type !== 'AssignmentPatternProperty') continue;
            const key = property.key;
            if (isNode(key) && key.value === 'register') aliases.registerFns.add(String(key.value));
          }
        }
      }
    });
    void module;
  }

  /** Depth-first, source-ordered scan of one node for slot registrations. */
  private scanNode(
    module: ModuleInfo,
    node: Node,
    seenFns: Set<string>,
    aliases: { slotFaces: Set<string>; registerFns: Set<string> },
    subs?: Map<string, { text?: string; node?: Node }>,
  ): number {
    if (node.type === 'ForOfStatement') {
      const unrolled = this.scanStaticEntriesLoop(module, node, seenFns, aliases, subs);
      if (unrolled !== undefined) return unrolled;
    }
    if (node.type === 'CallExpression') {
      const callee = unwrapTs(node.callee as Node);
      if (this.isActionCardRegister(callee)) {
        this.recordActionCard(module, node);
        return 0;
      }
      if (this.isSlotRegisterCall(callee, aliases)) {
        this.recordRegistration(module, node, subs);
        return 1;
      }
      if (this.isSlotFactoryCall(callee, aliases)) {
        // A Component Factory definition: not a slot seat, and registered by the
        // apply replay (`ctx.slots.registerFactory`) rather than by ir.slots.
        this.recordFactory(module, node);
        return 0;
      }
      const helper = isIdentifier(callee) ? this.resolveLocalFunction(module, callee.value) : undefined;
      if (helper !== undefined) {
        const key = `${helper.module.file}#${helper.name}`;
        if (!seenFns.has(key)) {
          seenFns.add(key);
          return this.scanFunction(helper.module, helper.node, seenFns);
        }
        return 0;
      }
    }
    const ordered = this.childNodesInSourceOrder(node);
    let found = 0;
    for (const child of ordered) found += this.scanNode(module, child, seenFns, aliases, subs);
    return found;
  }

  private isSlotFactoryCall(callee: Node, aliases: { slotFaces: Set<string>; registerFns: Set<string> }): boolean {
    if (callee.type !== 'MemberExpression') return false;
    if (propertyName(callee) !== 'registerFactory') return false;
    const object = unwrapTs(callee.object as Node);
    if (isIdentifier(object)) return aliases.slotFaces.has(object.value);
    return object.type === 'MemberExpression' && propertyName(object) === 'slots';
  }

  /**
   * `for (const [key, Icon] of Object.entries({ a: A, b: B })) { yield slots.register({ name, key }, Icon) }`
   * unrolled into one registration per entry, so every component is compiled.
   */
  private scanStaticEntriesLoop(
    module: ModuleInfo,
    node: Node,
    seenFns: Set<string>,
    aliases: { slotFaces: Set<string>; registerFns: Set<string> },
    subs?: Map<string, { text?: string; node?: Node }>,
  ): number | undefined {
    const left = unwrapTs(node.left as Node);
    if (left.type !== 'VariableDeclaration') return undefined;
    const item = ((left.declarations as Node[] | undefined) ?? [])[0];
    const id = item === undefined ? undefined : unwrapTs(item.id as Node);
    if (id === undefined || id.type !== 'ArrayPattern') return undefined;
    const elements = (id.elements as (Node | null | undefined)[] | undefined) ?? [];
    const keyNode = elements[0];
    const valueNode = elements[1];
    if (keyNode === undefined || valueNode === undefined || !isNode(keyNode) || !isNode(valueNode)) return undefined;
    const keyLocal = unwrapTs(keyNode);
    const valueLocal = unwrapTs(valueNode);
    if (!isIdentifier(keyLocal) || !isIdentifier(valueLocal)) return undefined;
    const right = unwrapTs(node.right as Node);
    if (right.type !== 'CallExpression') return undefined;
    const callee = unwrapTs(right.callee as Node);
    if (callee.type !== 'MemberExpression' || propertyName(callee) !== 'entries') return undefined;
    const object = unwrapTs(callee.object as Node);
    if (!isIdentifier(object) || object.value !== 'Object') return undefined;
    const args = callArguments(right);
    if (args.length !== 1) return undefined;
    const source = unwrapTs(args[0]!);
    if (source.type !== 'ObjectExpression') return undefined;
    const body = node.body as Node | undefined;
    if (!isNode(body)) return undefined;
    const statements = body.type === 'BlockStatement' ? ((body.stmts as Node[] | undefined) ?? []) : [body];
    let found = 0;
    for (const property of (source.properties as Node[] | undefined) ?? []) {
      if (property.type !== 'KeyValueProperty') return undefined;
      const key = property.key;
      const keyName = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
      if (keyName === undefined) return undefined;
      const next = new Map(subs ?? []);
      next.set(keyLocal.value, { text: keyName });
      next.set(valueLocal.value, { node: unwrapTs(property.value as Node) });
      for (const statement of statements) found += this.scanNode(module, statement, seenFns, aliases, next);
    }
    return found;
  }

  private childNodesInSourceOrder(node: Node): Node[] {
    const result: Node[] = [];
    for (const [key, value] of Object.entries(node)) {
      if (key === 'span' || key === 'type') continue;
      const items = Array.isArray(value) ? value : [value];
      for (const item of items) {
        if (isNode(item)) result.push(item);
        else if (item !== null && typeof item === 'object') {
          // swc wraps call arguments / array elements in `{spread, expression}` records.
          for (const inner of Object.values(item as Record<string, unknown>)) {
            if (isNode(inner)) result.push(inner);
          }
        }
      }
    }
    result.sort((left, right) => left.span.start - right.span.start);
    return result;
  }

  private isSlotRegisterCall(callee: Node, aliases: { slotFaces: Set<string>; registerFns: Set<string> }): boolean {
    if (isIdentifier(callee)) return aliases.registerFns.has(callee.value);
    if (callee.type !== 'MemberExpression') return false;
    if (propertyName(callee) !== 'register') return false;
    const object = unwrapTs(callee.object as Node);
    if (isIdentifier(object)) return aliases.slotFaces.has(object.value);
    return object.type === 'MemberExpression' && propertyName(object) === 'slots';
  }

  private resolveLocalFunction(module: ModuleInfo, name: string): { module: ModuleInfo; name: string; node: Node } | undefined {
    const local = this.resolveExported(module, name);
    if (local !== undefined) return this.functionOfExport(local, name);
    const binding = this.importBinding(module, name);
    if (binding === undefined) return undefined;
    const target = this.resolveValueModule(module, binding);
    if (target === undefined) return undefined;
    const imported = this.resolveExported(target, binding.imported);
    if (imported === undefined) return undefined;
    return this.functionOfExport(imported, binding.imported);
  }

  private functionOfExport(entry: { module: ModuleInfo; entry: TopLevel }, name: string): { module: ModuleInfo; name: string; node: Node } | undefined {
    if (entry.entry.kind === 'function') return { module: entry.module, name, node: entry.entry.node };
    if (entry.entry.kind === 'variable' && entry.entry.init !== null) {
      const fn = this.unwrapComponentFunction(entry.module, entry.entry.init);
      if (fn !== undefined) return { module: entry.module, name, node: fn };
    }
    return undefined;
  }

  /** Turn one `slots.register(options, Component)` call into an `ir.slots` entry. */
  private recordRegistration(module: ModuleInfo, call: Node, subs?: Map<string, { text?: string; node?: Node }>): void {
    const args = callArguments(call);
    if (args.length < 2) {
      throw module.source.error('slot registration needs (options, Component)', call.span.start);
    }
    const optionsNode = unwrapTs(args[0]!);
    let componentNode = unwrapTs(args[1]!);
    if (isIdentifier(componentNode) && subs?.get(componentNode.value)?.node !== undefined) {
      componentNode = subs.get(componentNode.value)!.node!;
    }
    if (optionsNode.type !== 'ObjectExpression') {
      throw module.source.error('slot registration options must be an object literal with a static name', optionsNode.span.start);
    }
    const slotName = this.staticProperty(optionsNode, 'name', subs);
    if (slotName === undefined) {
      throw module.source.error('slot registration needs a static `name` string in its options', optionsNode.span.start);
    }
    const location = module.source.location(call.span.start);
    // Every official registration option is read (and checked against the
    // official declaration) before the component is compiled, so an option the
    // native host cannot carry fails here, naming the official interface,
    // instead of being dropped from the seat.
    const closureStart = this.nativeApplyClosures.length;
    const parsed = this.registrationOptions(module, optionsNode, slotName, subs);
    const included = this.options.includeComponents;
    const componentName = isIdentifier(componentNode) ? componentNode.value : undefined;
    if (included !== undefined && componentName !== undefined && !included.includes(componentName)) {
      this.nativeApplyClosures.length = closureStart;
      this.skippedRegistrations.push({
        name: slotName,
        component: componentName,
        file: this.rel(module.file),
        line: location.line,
        reason: 'excluded by --include-components (fixture compile)',
      });
      return;
    }
    let componentId: string;
    const storeSeat = parsed.store !== undefined;
    if (isIdentifier(componentNode)) {
      const iconName = this.iconPrimitiveName(module, componentNode.value);
      if (iconName !== undefined) {
        componentId = this.syntheticComponent(module, componentNode.value, location, { kind: 'svgUse', icon: iconName });
      } else {
        const binding = this.importBinding(module, componentNode.value);
        if (binding !== undefined && this.isPrimitivesSpecifier(binding.record.specifier)) {
          componentId = this.syntheticComponent(module, componentNode.value, location, { kind: 'component', ref: this.primitiveRef(binding.imported) });
        } else {
          componentId = this.componentFor(module, componentNode.value, componentNode.span.start, true, storeSeat);
        }
      }
    } else if (isFunctionNode(componentNode)) {
      componentId = this.compileComponent(module, componentNode, componentNode.type === 'FunctionDeclaration'
        ? String((componentNode.identifier as Node | undefined)?.value ?? `Slot${this.compCounter + 1}`)
        : `Slot${this.compCounter + 1}`, storeSeat);
    } else {
      throw module.source.error(
        'slot registration must pass a component identifier or an inline function so the component can be compiled',
        componentNode.span.start,
      );
    }
    this.slots.push({
      name: slotName,
      component: componentId,
      ...parsed,
      file: this.rel(module.file),
      line: location.line,
    });
  }

  /**
   * The static entries of one object literal: `{ name: value }`, shorthand
   * `{ store }` (an Identifier member) and method shorthand `{ inject() {} }`.
   * Returns undefined for a spread, a computed key or an unsupported member, so
   * the caller can report "needs static keys" with the official contract name.
   */
  private objectOptionEntries(node: Node): { name: string; value: Node }[] | undefined {
    const entries: { name: string; value: Node }[] = [];
    for (const property of (node.properties as Node[] | undefined) ?? []) {
      if (property.type === 'KeyValueProperty') {
        const key = property.key;
        const name = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
        if (name === undefined) return undefined;
        entries.push({ name, value: unwrapTs(property.value as Node) });
        continue;
      }
      if (property.type === 'Identifier' && typeof property.value === 'string') {
        entries.push({ name: property.value, value: property });
        continue;
      }
      if (property.type === 'MethodProperty') {
        const key = property.key;
        const name = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
        if (name === undefined) return undefined;
        entries.push({ name, value: property });
        continue;
      }
      return undefined;
    }
    return entries;
  }

  /**
   * Read one `slots.register(options, Component)` options object against the
   * official registration contract (`BaseOptions` + `KindOptions`, official
   * `packages/client/ui-slots/src/index.ts:802-887`, declaration per slot in
   * `src/slots.ts`). Returning the IR fields directly keeps the IR and the
   * official option names one table.
   */
  private registrationOptions(
    module: ModuleInfo,
    optionsNode: Node,
    slotName: string,
    subs: Map<string, { text?: string; node?: Node }> | undefined,
  ): Pick<IrSlot, 'id' | 'title' | 'icon' | 'order' | 'key' | 'priority' | 'select' | 'children' | 'store' | 'locale' | 'inject' | 'registrant' | 'label' | 'labelExpr'> & { injectCode?: string; injectSource?: { module: ModuleInfo; node: Node } } {
    const declaration = slotDeclaration(slotName);
    const allowed = new Set(registrationOptionNames(declaration));
    const parsed: ReturnType<PackageCompiler['registrationOptions']> = {};
    const entries = this.objectOptionEntries(optionsNode);
    if (entries === undefined) {
      throw module.source.error(
        `slot registration options need static keys (a spread or computed key cannot be checked against the official '${slotName}' declaration)`,
        optionsNode.span.start,
      );
    }
    for (const entry of entries) {
      const optionName = entry.name;
      if (!allowed.has(optionName)) {
        const where = declaration === undefined
          ? `'${slotName}' has no transcribed SlotMap declaration`
          : `'${slotName}' is ${declaration.kind}/${declaration.scope} (${declaration.file}:${declaration.line})`;
        throw module.source.error(
          `slots.register option '${optionName}' is not an official registration option here: ${where} accepts ${[...allowed].join(', ')} `
            + '(official KindOptions/BaseOptions, ui-slots/src/index.ts:802-887)',
          entry.value.span.start,
        );
      }
      const value = entry.value;
      const at = value.span.start;
      switch (optionName) {
        case 'name':
          break;
        case 'id':
        case 'title':
        case 'icon':
        case 'registrant':
        case 'locale':
        case 'label':
          if (optionName === 'label' && isFunctionNode(value)) {
            parsed.labelExpr = this.addLabelExpr(module, value, at);
            break;
          }
          {
            const text = this.staticStringProperty(module, optionsNode, optionName, subs);
            if (text === undefined) {
              throw module.source.error(
                `slots.register option '${optionName}' must be a static string so the IR can carry it (official ${optionName === 'locale' ? 'BaseOptions.locale, ui-slots/src/index.ts:884' : 'registration option'})`,
                at,
              );
            }
            if (optionName === 'label') parsed.label = text;
            else if (optionName === 'locale') parsed.locale = text;
            else if (optionName === 'registrant') parsed.registrant = text;
            else if (optionName === 'title') parsed.title = text;
            else if (optionName === 'icon') parsed.icon = text;
            else if (optionName === 'id') parsed.id = text;
          }
          break;
        case 'order':
        case 'priority': {
          const number = this.numericOption(optionsNode, optionName);
          if (number === undefined) {
            throw module.source.error(
              `slots.register option '${optionName}' must be a numeric literal (${optionName === 'priority' ? 'official cell shadowing rank, ui-slots/src/index.ts:788-800' : 'official list order, ui-slots/src/index.ts:812-817'})`,
              at,
            );
          }
          if (optionName === 'order') parsed.order = number;
          else parsed.priority = number;
          break;
        }
        case 'key': {
          const text = this.staticStringProperty(module, optionsNode, 'key', subs);
          if (text !== undefined) {
            parsed.key = text;
            break;
          }
          // A keyed registration whose key is computed at run time (a tab
          // implementation id, a module constant): the IR carries the lowering
          // as an expression id and the runtime dispatches the entry under the
          // value it evaluates to at registration time.
          parsed.keyExpr = this.addKeyExpr(module, value, at);
          break;
        }
        case 'select':
          parsed.select = this.addSelector(module, value, at);
          break;
        case 'children':
          parsed.children = this.childSlotSpecs(module, value, slotName);
          break;
        case 'store': {
          const nameHint = isIdentifier(value) ? value.value : undefined;
          parsed.store = this.storeNameFrom(module, value, nameHint);
          break;
        }
        case 'inject': {
          const faceNames = this.injectFaceNames(module, value, slotName, at);
          if (faceNames !== undefined) { parsed.inject = faceNames; for (const name of faceNames) this.declaredOwnerCallbacks.add(name); }
          if (isFunctionLike(value) || value.type === 'MethodProperty') { this.nativeApplyClosures.push(value); parsed.injectCode = this.nativeApplyExpression(module, value); parsed.injectSource = { module, node: value }; }
          break;
        }
        default:
          throw module.source.error(`slots.register option '${optionName}' is not implemented by this compiler`, at);
      }
    }
    // The official declaration decides which options are owed, not just allowed.
    if (declaration?.kind === 'keyed' && parsed.key === undefined && parsed.keyExpr === undefined) {
      throw module.source.error(
        `slot '${slotName}' is a keyed slot (${declaration.file}:${declaration.line}) and every registration owes a static 'key' (official KindOptions, ui-slots/src/index.ts:807-811)`,
        optionsNode.span.start,
      );
    }
    if (declaration?.kind === 'chain' && parsed.select === undefined) {
      throw module.source.error(
        `slot '${slotName}' is a chain slot (${declaration.file}:${declaration.line}) and every registration owes a 'select' function (official ChainSelect, ui-slots/src/index.ts:819-824)`,
        optionsNode.span.start,
      );
    }
    for (const optionName of ['key', 'order', 'priority'] as const) {
      if (parsed[optionName] !== undefined && declaration !== undefined && !allowed.has(optionName)) {
        throw module.source.error(
          `slot '${slotName}' is ${declaration.kind} (${declaration.file}:${declaration.line}) and takes no '${optionName}' option`,
          optionsNode.span.start,
        );
      }
    }
    // Every seat the IR now carries but the native runtime must still bind is
    // listed once per registration, so `coverage.deferred.slotSeats` is the
    // runtime worklist rather than a grep through the IR.
    const seatFields: [keyof typeof parsed, string][] = [
      ['key', 'keyed-dispatch'], ['keyExpr', 'keyed-dispatch-dynamic'], ['priority', 'priority-shadowing'], ['select', 'chain-election'],
      ['children', 'children-declaration'], ['store', 'store-seat'], ['locale', 'locale-seat'],
      ['inject', 'inject-face'], ['labelExpr', 'label-thunk'],
    ];
    for (const [field, feature] of seatFields) {
      if (parsed[field] === undefined) continue;
      this.deferredSlotSeats.push({
        feature,
        slot: slotName,
        component: '',
        file: this.rel(module.file),
        line: this.lineOf(module, optionsNode.span.start),
      });
    }
    return parsed;
  }

  private lineOf(module: ModuleInfo, at: number): number {
    return module.source.location(at).line;
  }

  /**
   * The static string a value denotes: a literal, a no-substitution template,
   * or a module-level `const X = '…'` (possibly imported from a package-local
   * module). Official registrations spell option values as constants
   * (`locale: NS`, `key: ACTION_CARD_FENCE`), so this resolver is what keeps
   * those registrations expressible instead of "dynamic option" errors.
   */
  private staticStringValue(module: ModuleInfo, node: Node, depth = 0): string | undefined {
    if (depth > 8) return undefined;
    const value = unwrapTs(node);
    if (value.type === 'StringLiteral' && typeof value.value === 'string') return value.value;
    if (value.type === 'TemplateLiteral' && ((value.expressions as Node[] | undefined) ?? []).length === 0) {
      const quasis = (value.quasis as Node[] | undefined) ?? [];
      const cooked = quasis[0]?.cooked ?? quasis[0]?.raw;
      return typeof cooked === 'string' ? cooked : undefined;
    }
    if (!isIdentifier(value)) return undefined;
    const declaration = module.declarations.get(value.value) ?? module.exports.get(value.value);
    if (declaration !== undefined) {
      if (declaration.kind === 'variable' && declaration.init !== null) return this.staticStringValue(module, declaration.init, depth + 1);
      return undefined;
    }
    // `apply()`-scope bindings (`const namespace = 'session-log-deepseek'`,
    // `const NS = 'job'`): the registration options name them.
    const applyBinding = this.applyBindings.get(value.value);
    if (applyBinding !== undefined && applyBinding.module.file === module.file) {
      return this.staticStringValue(applyBinding.module, applyBinding.init, depth + 1);
    }
    const binding = this.importBinding(module, value.value);
    if (binding === undefined || !binding.record.specifier.startsWith('.')) return undefined;
    const target = this.loadModule(this.resolveSpecifier(module, binding.record.specifier));
    const imported = target.exports.get(binding.imported) ?? target.declarations.get(binding.imported);
    if (imported === undefined || imported.kind !== 'variable' || imported.init === null) return undefined;
    return this.staticStringValue(target, imported.init, depth + 1);
  }

  /** The value node of one static option key in an object literal. */
  private optionValueNode(objectNode: Node, name: string): Node | undefined {
    const entries = this.objectOptionEntries(objectNode);
    if (entries === undefined) return undefined;
    return entries.find((entry) => entry.name === name)?.value;
  }

  /**
   * One static string option of an object literal: a literal, a loop-renamed
   * name (`subs`), or a module-level constant (`locale: NS`).
   */
  private staticStringProperty(module: ModuleInfo, objectNode: Node, name: string, subs?: Map<string, { text?: string; node?: Node }>): string | undefined {
    const value = this.optionValueNode(objectNode, name);
    if (value === undefined) return undefined;
    return this.staticStringValue(module, value) ?? this.staticProperty(objectNode, name, subs);
  }

  /** A numeric literal option (`order`, `priority`); `undefined` when absent. */
  private numericOption(objectNode: Node, name: string): number | undefined {
    const value = this.optionValueNode(objectNode, name);
    if (value === undefined) return undefined;
    if (value.type === 'NumericLiteral' && typeof value.value === 'number' && Number.isFinite(value.value)) return value.value;
    if (value.type === 'UnaryExpression' && value.operator === '-' && isNode(value.argument)) {
      const argument = unwrapTs(value.argument as Node);
      if (argument.type === 'NumericLiteral' && typeof argument.value === 'number') return -argument.value;
    }
    return undefined;
  }

  /**
   * `children: { '<slot>': { kind, scope, inline? } }` — the official
   * `ChildrenDecl` (`ui-slots/src/index.ts:165-182`). Declaring a child slot is
   * how an entry proves it may render it; the spec is compile-time checked
   * against `SlotKind`/`SlotScope` (`:101`/`:104`).
   */
  private childSlotSpecs(module: ModuleInfo, node: Node, slotName: string): Record<string, IrSlotChildSpec> {
    if (node.type !== 'ObjectExpression') {
      throw module.source.error(
        `'children' on the '${slotName}' registration must be an object literal { '<child slot>': { kind, scope, inline? } } `
          + '(official ChildrenDecl, ui-slots/src/index.ts:182)',
        node.span.start,
      );
    }
    const specs: Record<string, IrSlotChildSpec> = {};
    for (const property of (node.properties as Node[] | undefined) ?? []) {
      if (property.type !== 'KeyValueProperty') {
        throw module.source.error('child slot declarations need static slot names', property.span?.start ?? node.span.start);
      }
      const key = property.key;
      const childName = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
      if (childName === undefined) throw module.source.error('child slot declarations need static string slot names', property.span?.start ?? node.span.start);
      const specNode = unwrapTs(property.value as Node);
      if (specNode.type !== 'ObjectExpression') {
        throw module.source.error(
          `child slot '${childName}' needs an object literal { kind, scope } (official SlotSpec, ui-slots/src/index.ts:165-179)`,
          specNode.span.start,
        );
      }
      const kindText = this.staticStringProperty(module, specNode, 'kind');
      const scopeText = this.staticStringProperty(module, specNode, 'scope');
      if (kindText === undefined || !(SLOT_KINDS as readonly string[]).includes(kindText)) {
        throw module.source.error(
          `child slot '${childName}' needs a kind of ${SLOT_KINDS.join('|')} (official SlotKind, ui-slots/src/index.ts:101)`,
          specNode.span.start,
        );
      }
      if (scopeText === undefined || !(SLOT_SCOPES as readonly string[]).includes(scopeText)) {
        throw module.source.error(
          `child slot '${childName}' needs a scope of ${SLOT_SCOPES.join('|')} (official SlotScope, ui-slots/src/index.ts:104)`,
          specNode.span.start,
        );
      }
      const kind = kindText;
      const scope = scopeText;
      let inline = false;
      let inject: string[] | undefined;
      for (const specProperty of (specNode.properties as Node[] | undefined) ?? []) {
        if (specProperty.type !== 'KeyValueProperty') {
          throw module.source.error(`child slot '${childName}' spec needs static keys (kind, scope, inline, inject)`, specProperty.span?.start ?? specNode.span.start);
        }
        const specKey = specProperty.key;
        const specName = isNode(specKey) && typeof specKey.value === 'string' ? specKey.value : undefined;
        if (specName === 'inline') {
          const inlineValue = unwrapTs(specProperty.value as Node);
          if (inlineValue.type !== 'BooleanLiteral' || inlineValue.value !== true) {
            throw module.source.error(`child slot '${childName}' inline must be the literal true (official SlotSpec.inline, ui-slots/src/index.ts:171)`, inlineValue.span.start);
          }
          inline = true;
          continue;
        }
        if (specName === 'inject') {
          // Slot-level inject face of a child declaration: the runtime binds
          // these members on every entry of the child slot.
          const faceNames = this.injectFaceNames(module, unwrapTs(specProperty.value as Node), childName, specProperty.span?.start ?? specNode.span.start);
          if (faceNames !== undefined) inject = faceNames;
          continue;
        }
        if (specName !== undefined && ['kind', 'scope'].includes(specName)) continue;
        throw module.source.error(
          `child slot '${childName}' spec key '${String(specName)}' is not official; a child spec is { kind, scope, inline?, inject? } (ui-slots/src/index.ts:165-179)`,
          specProperty.span?.start ?? specNode.span.start,
        );
      }
      specs[childName] = {
        kind: kind as SlotKind,
        scope: scope as SlotScope,
        ...(inline ? { inline: true } : {}),
        ...(inject === undefined ? {} : { inject }),
      };
    }
    return specs;
  }

  /**
   * The keys of a registration's injected face (`inject: () => ({ hooks, onX })`).
   * The values are service closures that live in `logic.js`; the IR records the
   * names so the host can report a face it cannot bind (official `StoredEntry.inject`,
   * `ui-slots/src/index.ts:900`).
   *
   * A face the compiler cannot enumerate (`inject: () => controller.inject()`, an
   * official pattern in ui-settings-shell/ui-settings-agent-loop) returns
   * undefined: the IR carries no invented names, and
   * `coverage.deferred.slotSeats` records `inject-face-dynamic` so np-runtime
   * reports the unbound face instead of silently rendering an empty one.
   */
  private injectFaceNames(module: ModuleInfo, node: Node, slotName: string, at: number): string[] | undefined {
    const value = unwrapTs(node);
    let returned: Node | undefined;
    if (isFunctionNode(value) || value.type === 'MethodProperty') {
      const body = value.body as Node | undefined;
      if (!isNode(body)) return this.dynamicInjectFace(module, slotName, at);
      if (body.type !== 'BlockStatement') returned = unwrapTs(body);
      else {
        const statements = (body.stmts as Node[] | undefined) ?? [];
        const last = statements[statements.length - 1];
        if (statements.length !== 1 || last?.type !== 'ReturnStatement' || !isNode(last.argument)) {
          return this.dynamicInjectFace(module, slotName, at);
        }
        returned = unwrapTs(last.argument as Node);
      }
    } else {
      returned = value;
    }
    if (returned === undefined || returned.type !== 'ObjectExpression') {
      return this.dynamicInjectFace(module, slotName, at);
    }
    const entries = this.objectOptionEntries(returned);
    if (entries === undefined) {
      // A spread (`{ ...injected, sessionId }`) or a computed key: the members are
      // only known when the face runs, so the IR carries no invented names and
      // records the deferred seat the runtime reports. Same policy as a face the
      // compiler cannot follow into another module.
      return this.dynamicInjectFace(module, slotName, returned.span.start);
    }
    return entries.map((entry) => entry.name);
  }

  private dynamicInjectFace(module: ModuleInfo, slotName: string, at: number): undefined {
    this.deferredSlotSeats.push({
      feature: 'inject-face-dynamic',
      slot: slotName,
      component: '',
      file: this.rel(module.file),
      line: this.lineOf(module, at),
    });
    this.notes.push(
      `${this.rel(module.file)}:${this.lineOf(module, at)}: '${slotName}' inject face is produced by an expression the compiler cannot enumerate `
        + '(official BaseOptions.inject, ui-slots/src/index.ts:900); the IR carries no face names, and np-runtime must report the unbound face',
    );
    return undefined;
  }

  /**
   * Lower a chain `select` (`ui-slots/src/index.ts:819-824`) to a logic
   * selector: `globalThis.__np.sN(owner)` over `ctx.props`.
   */
  private addSelector(module: ModuleInfo, node: Node, at: number): string {
    if (!isFunctionNode(node)) {
      throw module.source.error(
        "chain slot 'select' must be a function (official ChainSelect, ui-slots/src/index.ts:819-824); a value cannot route a chain",
        at,
      );
    }
    const params = functionParams(node);
    const first = params[0] === undefined ? undefined : unwrapTs(params[0]!);
    if (first === undefined || (!isIdentifier(first) && first.type !== 'ObjectPattern')) {
      throw module.source.error(
        'a chain select needs an owner-props parameter, e.g. `select: (owner) => owner.mode === "x" ? "x" : null` (official ChainSelect, ui-slots/src/index.ts:819-824)',
        at,
      );
    }
    const env = this.applyExprEnv(module);
    // The selector's parameter is the owner props bag: `owner.x` -> ctx.props.x.
    if (isIdentifier(first)) env.paramBindings.set(first.value, 'ctx.props');
    else this.bindCode(env, first, 'ctx.props', at);
    const body = node.body as Node | undefined;
    if (!isNode(body)) throw module.source.error('a chain select needs a body', at);
    let code: string;
    if (body.type === 'BlockStatement') {
      const statements = (body.stmts as Node[] | undefined) ?? [];
      const last = statements[statements.length - 1];
      if (statements.length !== 1 || last?.type !== 'ReturnStatement' || !isNode(last.argument)) {
        throw module.source.error(
          "a chain select must be a single expression or one 'return …' (selectors are pure owner-prop reads, ui-slots/src/index.ts:819-824)",
          at,
        );
      }
      code = this.lowerExpr(env, last.argument as Node);
    } else {
      code = this.lowerExpr(env, body);
    }
    const id = `s${this.selectorCounter++}`;
    this.selectors.set(id, code);
    return id;
  }

  /** Lower a registration option computed at run time (`key: id`) to an expression id. */
  private addKeyExpr(module: ModuleInfo, node: Node, at: number): string {
    if (!isNode(node)) throw module.source.error('a key expression is required', at);
    const env = { ...this.applyExprEnv(module), closureReads: true };
    return this.addExpr(this.lowerExpr(env, node));
  }

  /** Lower a thunked list label (`() => t('title')`) to an expression id. */
  private addLabelExpr(module: ModuleInfo, node: Node, at: number): string {
    const env = this.applyExprEnv(module);
    const body = node.body as Node | undefined;
    if (!isNode(body)) throw module.source.error('a label thunk needs a body', at);
    let expression = body;
    if (body.type === 'BlockStatement') {
      const statements = (body.stmts as Node[] | undefined) ?? [];
      const last = statements[statements.length - 1];
      if (statements.length !== 1 || last?.type !== 'ReturnStatement' || !isNode(last.argument)) {
        throw module.source.error("a label thunk must be a single expression or one 'return …' (official SlotLabel, ui-slots/src/index.ts:819)", at);
      }
      expression = last.argument as Node;
    }
    return this.addExpr(this.lowerExpr(env, expression));
  }

  /**
   * The lowering environment for expressions evaluated at registration time
   * (`select`, `store`, thunked `label`). It is a module-level context plus the
   * locale binders `apply()` declared (`const t = ctx.locale.bind(NS)`), which
   * the logic runtime exposes as `ctx.t`.
   */
  /**
   * Resolve a registration's `store:` value to the store's IR name. The native
   * store is data, not a closure: the compiler finds the `defineStore(...)` the
   * handle came from (directly, through a package-local factory such as
   * `createJobsSectionStore()`, or through `ctx.defineStore`) and mints the name
   * the runtime seats (store_seat.go).
   */
  private storeNameFrom(module: ModuleInfo, node: Node, nameHint?: string): string {
    const resolved = this.resolveDefineStoreCall(module, node);
    if (resolved === undefined) {
      throw module.source.error(
        'the `store:` seat must come from defineStore(...): the native store declaration travels as data '
          + '(`ctx.defineStore({name, init, actions})`, store_seat.go storeSpecFromValue; official defineStore, packages/client/store/src/index.ts:218). '
          + 'Declare the store with defineStore({init, actions}) and pass its handle to `store:`.',
        node.span.start,
      );
    }
    const hint = nameHint ?? (isIdentifier(unwrapTs(node)) ? undefined : this.calleeTextOf(unwrapTs(node)));
    return this.declareStore(resolved.module, resolved.call, hint);
  }

  /**
   * The nearest `const NAME = …` declared before `at` in the same module,
   * including declarations inside nested closures: a slot registration lives in
   * the generator `ctx.slots.inject` receives, whose bindings never reach
   * `applyBindings` (that table is the apply body's own declarations).
   */
  private localVariableInit(module: ModuleInfo, name: string, at: number): Node | undefined {
    let best: Node | undefined;
    let bestStart = -1;
    walk(module.program as unknown as Node, (node) => {
      if (node.type !== 'VariableDeclaration') return;
      if (node.span.start >= at) return;
      for (const declaration of (node.declarations as Node[] | undefined) ?? []) {
        if (!isNode(declaration) || !isNode(declaration.id)) continue;
        const id = unwrapTs(declaration.id as Node);
        if (!isIdentifier(id) || id.value !== name) continue;
        const init = declaration.init as Node | undefined;
        if (!isNode(init)) continue;
        if (node.span.start > bestStart) {
          bestStart = node.span.start;
          best = init;
        }
      }
    });
    return best;
  }

  /** The dotted callee of a call expression, for a store name hint (`createXStore`). */
  private calleeTextOf(node: Node): string | undefined {
    if (node.type !== 'CallExpression') return undefined;
    const callee = unwrapTs(node.callee as Node);
    if (isIdentifier(callee)) return callee.value;
    return undefined;
  }

  /**
   * Find the `defineStore({...})` call behind a store handle expression,
   * following `const store = createXStore()` bindings and package-local factory
   * functions (`return defineStore({...})`).
   */
  private resolveDefineStoreCall(
    module: ModuleInfo,
    node: Node,
    depth = 0,
    visited: Set<string> = new Set(),
  ): { module: ModuleInfo; call: Node } | undefined {
    if (depth > 8) return undefined;
    const value = unwrapTs(node);
    if (isFunctionNode(value)) {
      const body = value.body as Node | undefined;
      if (!isNode(body)) return undefined;
      if (body.type !== 'BlockStatement') return this.resolveDefineStoreCall(module, body, depth + 1, visited);
      const statements = (body.stmts as Node[] | undefined) ?? [];
      const last = statements[statements.length - 1];
      if (last?.type !== 'ReturnStatement' || !isNode(last.argument)) return undefined;
      return this.resolveDefineStoreCall(module, last.argument as Node, depth + 1, visited);
    }
    if (value.type === 'Identifier') {
      const key = `${module.file}#binding#${value.value}`;
      if (visited.has(key)) return undefined;
      visited.add(key);
      const binding = this.applyBindings.get(value.value as string);
      if (binding !== undefined) return this.resolveDefineStoreCall(binding.module, binding.init, depth + 1, visited);
      const local = this.resolveLocalFunction(module, value.value as string);
      if (local !== undefined) return this.resolveDefineStoreCall(local.module, local.node, depth + 1, visited);
      // A slot registration usually sits inside the closure `ctx.slots.inject`
      // passes, so the handle it names is a function-local the apply scanner
      // never sees: follow the nearest preceding `const NAME = …`.
      const scoped = this.localVariableInit(module, value.value as string, value.span.start);
      if (scoped !== undefined) return this.resolveDefineStoreCall(module, scoped, depth + 1, visited);
      return undefined;
    }
    if (value.type === 'ObjectExpression') {
      // `const store = { ...handle, create: … }`: the declaration is the spread's.
      // A spread node carries no `span` of its own, so read it as a record
      // rather than requiring isNode.
      for (const property of (value.properties as unknown[] | undefined) ?? []) {
        if (property === null || typeof property !== 'object') continue;
        const record = property as Record<string, unknown>;
        const type = typeof record.type === 'string' ? record.type : '';
        if (type !== 'SpreadElement' && type !== 'SpreadAssignment') continue;
        // swc shapes a spread differently by version: `argument`, `expression`,
        // or an `arguments` list, sometimes wrapped in `{ spread, expression }`.
        // swc puts an object spread's operand in `arguments` (a node, not a list).
        const candidates: unknown[] = [record.argument, record.expression, record.arguments];
        if (Array.isArray(record.arguments)) candidates.push(...record.arguments);
        let spread: Node | undefined;
        for (const candidate of candidates) {
          if (candidate === undefined) continue;
          if (isNode(candidate)) { spread = candidate as Node; break; }
          if (candidate === null || typeof candidate !== 'object') continue;
          const wrapped = (candidate as { expression?: unknown }).expression;
          if (isNode(wrapped)) { spread = wrapped as Node; break; }
        }
        if (spread === undefined) continue;
        const resolved = this.resolveDefineStoreCall(module, unwrapTs(spread), depth + 1, visited);
        if (process.env.NP_DEBUG !== undefined) console.error('[np] spread resolved', resolved === undefined ? 'no' : 'yes');
        if (resolved !== undefined) return resolved;
      }
      return undefined;
    }
    if (value.type !== 'CallExpression') return undefined;
    const callee = unwrapTs(value.callee as Node);
    if (isIdentifier(callee)) {
      const binding = this.importBinding(module, callee.value);
      if (binding !== undefined && binding.imported === 'defineStore') return { module, call: value };
      if (callee.value === 'defineStore' && binding === undefined) return { module, call: value };
      const local = this.resolveLocalFunction(module, callee.value);
      if (local !== undefined) {
        const key = `${local.module.file}#fn#${local.name}`;
        if (visited.has(key)) return undefined;
        visited.add(key);
        return this.resolveDefineStoreCall(local.module, local.node, depth + 1, visited);
      }
      // An imported factory (`createSidebarRightStore` from './stores.ts'): the
      // defineStore it wraps lives in the target module.
      const factory = this.importBinding(module, callee.value);
      if (factory !== undefined) {
        const target = this.resolveValueModule(module, factory);
        const exported = target === undefined ? undefined : this.resolveExported(target, factory.imported);
        const fn = exported === undefined ? undefined : this.functionOfExport(exported, factory.imported);
        if (fn !== undefined) {
          const key = `${fn.module.file}#fn#${callee.value}`;
          if (visited.has(key)) return undefined;
          visited.add(key);
          return this.resolveDefineStoreCall(fn.module, fn.node, depth + 1, visited);
        }
      }
      return undefined;
    }
    if (callee.type === 'MemberExpression' && propertyName(callee) === 'defineStore') return { module, call: value };
    return undefined;
  }

  /**
   * Declare one store: `defineStore({name?, init, actions})` (official
   * `DefineStore`, packages/client/store/src/index.ts:218) →
   * `ctx.defineStore({name, init, actions: {<name>: <logic id>}})`.
   */
  private declareStore(module: ModuleInfo, call: Node, nameHint?: string): string {
    const key = `${module.file}#${call.span.start}`;
    const existing = this.declaredStoreCalls.get(key);
    if (existing !== undefined) return existing;
    const args = callArguments(call);
    const optionsNode = args[0] === undefined ? undefined : unwrapTs(args[0]!);
    if (optionsNode === undefined || optionsNode.type !== 'ObjectExpression') {
      throw module.source.error('defineStore needs an options object literal { name?, init, actions }', call.span.start);
    }
    const entries = this.objectOptionEntries(optionsNode);
    if (entries === undefined) throw module.source.error('defineStore options need static keys', optionsNode.span.start);
    let name: string | undefined;
    let init: IrPropsValue | undefined;
    const actions: Record<string, string> = {};
    for (const entry of entries) {
      const value = entry.value;
      switch (entry.name) {
        case 'name':
        case 'id':
          name = this.staticStringValue(module, value);
          if (name === undefined) throw module.source.error('defineStore name must be a static string', value.span.start);
          break;
        case 'init': {
          // Official `init: () => ({…})` thunk; only a pure JSON-literal state
          // converts (the declaration is data the runtime applies at load time).
          let initNode = value;
          if (isFunctionNode(value)) {
            const body = value.body as Node | undefined;
            if (!isNode(body)) throw module.source.error('defineStore init needs a body', value.span.start);
            if (body.type === 'BlockStatement') {
              const statements = (body.stmts as Node[] | undefined) ?? [];
              const last = statements[statements.length - 1];
              if (statements.length !== 1 || last?.type !== 'ReturnStatement' || !isNode(last.argument)) {
                throw module.source.error(
                  'defineStore init must be a JSON literal or a thunk returning one (the state declaration travels as data; move computation into an action)',
                  value.span.start,
                );
              }
              initNode = unwrapTs(last.argument as Node);
            } else {
              initNode = unwrapTs(body);
            }
          }
          init = this.literalToPropsValue(module, initNode, `${this.rel(module.file)} defineStore init`);
          break;
        }
        case 'actions': {
          if (value.type !== 'ObjectExpression') {
            throw module.source.error('defineStore actions must be an object literal { name: (draft, …args) => … }', value.span.start);
          }
          for (const action of this.objectOptionEntries(value) ?? []) {
            actions[action.name] = this.addStoreAction(module, action.value, action.name);
          }
          break;
        }
        default:
          throw module.source.error(
            `defineStore option '${entry.name}' is not part of the native store declaration (name, init, actions; official StoreSpec, packages/client/store/src/contract.ts:56-93)`,
            value.span.start,
          );
      }
    }
    const minted = this.uniqueStoreName(name ?? nameHint ?? `store${this.stores.length + 1}`);
    this.declaredStoreCalls.set(key, minted);
    this.stores.push({
      name: minted,
      ...(init === undefined ? {} : { init }),
      actions,
      file: this.rel(module.file),
      line: this.lineOf(module, call.span.start),
    });
    return minted;
  }

  private uniqueStoreName(hint: string): string {
    const base = hint.replace(/[^A-Za-z0-9_.-]+/g, '-') || 'store';
    let name = base;
    let index = 2;
    while (this.storeNames.has(name)) {
      name = `${base}.${index}`;
      index += 1;
    }
    this.storeNames.add(name);
    return name;
  }

  /** A JSON-literal value for a store `init` declaration. */
  private literalToPropsValue(module: ModuleInfo, node: Node, what: string): IrPropsValue {
    const value = unwrapTs(node);
    switch (value.type) {
      case 'StringLiteral': return String(value.value ?? '');
      case 'NumericLiteral': return Number(value.value);
      case 'BooleanLiteral': return value.value === true;
      case 'NullLiteral': return null;
      case 'ArrayExpression':
        return arrayElements(value).map((element) => (element === undefined ? null : this.literalToPropsValue(module, element, what)));
      case 'ObjectExpression': {
        const entries = this.objectOptionEntries(value);
        if (entries === undefined) throw module.source.error(`${what} must be a JSON literal (static keys only)`, value.span.start);
        const object: Record<string, IrPropsValue> = {};
        for (const entry of entries) object[entry.name] = this.literalToPropsValue(module, entry.value, what);
        return object;
      }
      default:
        throw module.source.error(
          `${what} must be a JSON literal so the store state can be declared at load time; move computation into an action`,
          value.span.start,
        );
    }
  }

  /**
   * Lower one store action to a logic function id (runtime `aN`):
   * `(draft, …args) => { … }` becomes `function (ctx) { … }` reading
   * `ctx.props.draft` (a cloned draft) and `ctx.props.params` (the call
   * arguments, always an array) — store_seat.go runStoreAction.
   */
  private addStoreAction(module: ModuleInfo, fn: Node, actionName: string): string {
    const value = unwrapTs(fn);
    if (!isFunctionNode(value)) {
      throw module.source.error(
        `store action '${actionName}' must be a function: the runtime calls it by logic function id (store_seat.go runStoreAction)`,
        value.span.start,
      );
    }
    if (value.async === true) {
      throw module.source.error(
        `store action '${actionName}' is async: a store write is a synchronous draft mutation (official ActionsDecl, packages/client/store/src/contract.ts:56-93)`,
        value.span.start,
      );
    }
    // An action body closes over the factory that declares the store
    // (`createSidebarRightStore(seed)`): names the module does not declare are
    // that closure's, bound where the declaration is replayed.
    const env = { ...this.moduleEnv(module), closureReads: true };
    const params = functionParams(value);
    params.forEach((param, index) => {
      const p = unwrapTs(param);
      if (!isIdentifier(p)) {
        throw module.source.error(`store action '${actionName}' parameters must be plain identifiers`, p.span.start);
      }
      env.paramBindings.set(p.value, index === 0 ? 'ctx.props.draft' : `ctx.props.params[${index - 1}]`);
    });
    const body = value.body as Node | undefined;
    if (!isNode(body)) throw module.source.error(`store action '${actionName}' needs a body`, value.span.start);
    const code = body.type === 'BlockStatement'
      ? this.lowerStatements(env, (body.stmts as Node[] | undefined) ?? [], `store action '${actionName}'`)
      : `return ${this.lowerExpr(env, body)};`;
    const id = `a${this.actionCounter++}`;
    this.actionFns.set(id, code);
    return id;
  }

  private applyExprEnv(module: ModuleInfo): ComponentEnv {
    const env = this.moduleEnv(module);
    for (const [name, code] of this.applyLocaleBinders) env.codeLocals.set(name, code);
    for (const [name, binding] of this.applyBindings) {
      if (binding.module.file !== module.file) continue;
      env.locals.set(name, { init: binding.init, at: binding.init.span.start });
    }
    return env;
  }

  /**
   * The module and node that declare `apply`, following `export { apply } from
   * './mount.ts'` re-exports (a common official-package layout).
   */
  private applyDeclaration(): { module: ModuleInfo; applyEntry: Node } {
    let module = this.loadModule(this.entryFile);
    const seen = new Set<string>();
    for (let depth = 0; depth < 8; depth += 1) {
      const declaration = module.declarations.get('apply') ?? module.exports.get('apply');
      if (declaration === undefined) {
        throw new CompileError(`${path.relative(process.cwd(), module.file)}: no 'apply(ctx)' export -> not a UI plugin package`);
      }
      if (declaration.kind === 'function') return { module, applyEntry: declaration.node };
      if (declaration.kind === 're-export') {
        if (seen.has(declaration.from)) break;
        seen.add(declaration.from);
        module = this.loadModule(this.resolveSpecifier(module, declaration.from));
        continue;
      }
      break;
    }
    throw new CompileError(`${path.relative(process.cwd(), this.entryFile)}: 'apply' is not a function declaration`);
  }

  /** A slot registered directly with artwork or a primitive: wrap it in a one-node component. */
  private syntheticComponent(
    module: ModuleInfo,
    label: string,
    location: { file: string; line: number },
    node: IrNode,
  ): string {
    const render = this.addNode(node);
    const compId = `comp${++this.compCounter}`;
    this.components.set(compId, { render, hooks: [] });
    this.componentNames.set(compId, { name: label, file: location.file, line: location.line });
    this.notes.push(
      `${this.rel(module.file)}:${location.line}: slot component '${label}' is ${node.kind === 'svgUse' ? 'artwork' : 'a primitive'}; wrapped in a one-node component`,
    );
    return compId;
  }

  private staticProperty(objectNode: Node, name: string, subs?: Map<string, { text?: string; node?: Node }>): string | undefined {
    for (const property of (objectNode.properties as Node[] | undefined) ?? []) {
      if (property.type !== 'KeyValueProperty') continue;
      const key = property.key;
      const keyName = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
      if (keyName !== name) continue;
      const value = unwrapTs(property.value as Node);
      if (isNode(value) && value.type === 'StringLiteral' && typeof value.value === 'string') return value.value;
      if (value.type === 'Identifier' && subs !== undefined) {
        const text = subs.get(String(value.value))?.text;
        if (text !== undefined) return text;
      }
    }
    return undefined;
  }

  // ------------------------------------------------------------ components

  /** Compile a component referenced by an identifier in `module`. */
  private componentFor(module: ModuleInfo, localName: string, at: number, registered: boolean, storeSeat = false): string {
    const cacheKey = `${module.file}#${localName}`;
    const cached = this.componentCache.get(cacheKey);
    if (cached !== undefined) return cached;

    const localDeclaration = module.declarations.get(localName) ?? module.exports.get(localName);
    if (localDeclaration !== undefined) return this.compileComponentFromDeclaration(module, localDeclaration, localName, storeSeat);

    const binding = this.importBinding(module, localName);
    if (binding === undefined) {
      throw module.source.error(`'${localName}' is not a component declared or imported in this module`, at);
    }
    const specifier = binding.record.specifier;
    if (this.isPrimitivesSpecifier(specifier)) {
      return this.primitiveRef(binding.imported);
    }
    if (specifier.startsWith('.')) {
      if (binding.record.typeOnly) {
        throw module.source.error(`'${localName}' is a type-only import and cannot be used as a JSX component`, at);
      }
      const target = this.loadModule(this.resolveSpecifier(module, specifier));
      const declaration = target.exports.get(binding.imported) ?? target.declarations.get(binding.imported);
      if (declaration === undefined) {
        throw module.source.error(`'${specifier}' does not export a value named '${binding.imported}'`, at);
      }
      return this.compileComponentFromDeclaration(target, declaration, binding.imported);
    }
    // A component from a sibling workspace package (`ui-dockkit/client`): its
    // source resolves through the workspace index, so it compiles like a local
    // module's component instead of being refused.
    const workspaceFile = this.resolveWorkspaceSpecifier(specifier);
    if (workspaceFile !== undefined) {
      const target = this.loadModule(workspaceFile);
      // The package entry usually re-exports its components (`export {
      // DockLayout } from './components/DockSurface.tsx'`), so follow the
      // export to the module that declares it.
      const exported = this.resolveExported(target, binding.imported);
      if (exported !== undefined) return this.compileComponentFromDeclaration(exported.module, exported.entry, binding.imported);
    }
    void registered;
    throw module.source.error(
      `component '${localName}' is imported from '${specifier}'; only primitives (@deepseek-ai/dsh-client-ui-primitives[/subpath]) and local modules can provide components in v0`,
      at,
    );
  }

  private primitiveRef(name: string): string {
    if (name === 'default' || name === '*' || name === '') {
      throw new CompileError('primitive namespace imports are not supported; import the component by name');
    }
    return name;
  }

  private compileComponentFromDeclaration(module: ModuleInfo, declaration: TopLevel, name: string, storeSeat = false): string {
    let functionNode: Node | undefined;
    if (declaration.kind === 'function') functionNode = declaration.node;
    else if (declaration.kind === 'variable' && declaration.init !== null) {
      functionNode = this.unwrapComponentFunction(module, declaration.init);
    }
    if (functionNode === undefined) {
      throw new CompileError(
        `${this.rel(module.file)}: '${name}' is not a function component (React.memo(...) is supported)`,
      );
    }
    return this.compileComponent(module, functionNode, name, storeSeat);
  }

  /**
   * `memo(function X(){})` / `memo(X)` / plain function. `memo` may be the bare
   * import (`import { memo } from 'react'`) or `React.memo`; the wrapped argument
   * is the component either way, and `memo(LocalView)` resolves `LocalView` in the
   * declaring module (`ui-sidebar-files/src/client/FileTree.tsx:317`).
   */
  private unwrapComponentFunction(module: ModuleInfo, node: Node, depth = 0): Node | undefined {
    if (depth > 8) return undefined;
    const value = unwrapTs(node);
    if (isFunctionNode(value)) return value;
    if (value.type === 'CallExpression') {
      const args = callArguments(value);
      if (args.length > 0) {
        const inner = unwrapTs(args[0]!);
        if (isFunctionNode(inner)) return inner;
        if (isIdentifier(inner)) {
          const callee = unwrapTs(value.callee as Node);
          const isMemo = (isIdentifier(callee) && callee.value === 'memo')
            || (callee.type === 'MemberExpression' && propertyName(callee) === 'memo');
          if (!isMemo) return undefined;
          const declaration = module.declarations.get(inner.value) ?? module.exports.get(inner.value);
          if (declaration === undefined || declaration.kind === 're-export') return undefined;
          const wrapped = declaration.kind === 'variable' && declaration.init !== null ? declaration.init : declaration.node;
          return this.unwrapComponentFunction(module, wrapped, depth + 1);
        }
      }
    }
    return undefined;
  }

  compileComponent(module: ModuleInfo, functionNode: Node, name: string, storeSeat = false): string {
    const cacheKey = `${module.file}#${name}`;
    const cached = this.componentCache.get(cacheKey);
    if (cached !== undefined) {
      if (storeSeat) this.seatedComponents.add(cached);
      return cached;
    }
    const compId = `comp${++this.compCounter}`;
    if (storeSeat) this.seatedComponents.add(compId);
    // Register the id before compiling the body: a component that (indirectly)
    // renders itself must resolve to this id instead of recursing.
    this.componentCache.set(cacheKey, compId);
    const seat = storeSeat;
    const location = module.source.location(functionNode.span.start);
    this.componentNames.set(compId, { name, file: location.file, line: location.line });

    if (this.compilingActionCard) this.actionCardComponents.add(compId);
    const env: ComponentEnv = {
      module,
      name,
      compId,
      propsParam: null,
      propsNames: new Map(),
      states: new Map(),
      setters: new Map(),
      refs: new Map(),
      memos: new Map(),
      contexts: new Map(),
      locals: new Map(),
      hooks: [],
      slotCount: 0,
      itemNames: null,
      eventParam: null,
      eventValueExpr: 'ev',
      inHandler: false,
      jsLocals: new Set(),
      codeLocals: new Map(),
      jsxLocals: new Map(),
      paramBindings: new Map(),
      alias: new Map(),
      propsAliases: new Set(),
      ownerActions: new Map(),
      ...(seat ? { storeSeat: true } : {}),
    };

    // Bind the props parameter (`props` or `{ t, node }`).
    const params = functionParams(functionNode);
    const first = params[0];
    if (first !== undefined) this.bindPropsParameter(env, first);

    const body = functionNode.body as Node | undefined;
    if (!isNode(body) || body.type !== 'BlockStatement') {
      // Arrow component with an expression body.
      const rootId = this.compileReturnValue(env, body as Node);
      this.finishComponent(env, rootId);
      this.componentCache.set(cacheKey, compId);
      return compId;
    }

    const statements = (body.stmts as Node[] | undefined) ?? [];
    const rootId = this.compileComponentBody(env, statements);
    this.finishComponent(env, rootId);
    this.componentCache.set(cacheKey, compId);
    return compId;
  }

  private bindPropsParameter(env: ComponentEnv, param: Node): void {
    const value = unwrapTs(param);
    if (isIdentifier(value)) {
      env.propsParam = value.value;
      return;
    }
    if (value.type === 'ObjectPattern') {
      const excluded = new Set<string>(['__hooks']);
      let restName: string | undefined;
      for (const property of (value.properties as Node[] | undefined) ?? []) {
        if (property.type === 'RestElement') {
          const argument = unwrapTs(property.argument as Node);
          if (!isIdentifier(argument)) throw env.module.source.error('the rest props binding must be an identifier', (property.span?.start ?? 0));
          restName = argument.value;
          continue;
        }
        if (property.type === 'AssignmentPatternProperty') {
          const key = property.key;
          if (!isNode(key) || typeof key.value !== 'string') {
            throw env.module.source.error('destructured props support only static names', (property.span?.start ?? 0));
          }
          excluded.add(String(key.value));
          const fallback = property.value as Node | null | undefined;
          if (!isNode(fallback)) {
            env.propsNames.set(key.value, key.value);
          } else {
            // A default: `{ size = 16 }` reads the prop when present, else the default.
            env.codeLocals.set(key.value, `(ctx.props.${key.value} !== undefined ? ctx.props.${key.value} : ${this.lowerExpr(env, unwrapTs(fallback))})`);
          }
          continue;
        }
        if (property.type !== 'KeyValuePatternProperty') {
          throw env.module.source.error(`destructured props support only {name} / {name: local} forms (${property.type})`, (property.span?.start ?? 0));
        }
        const key = property.key;
        const propName = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
        const localRaw = unwrapTs(property.value as Node);
        const local = localRaw.type === 'AssignmentPattern' && isNode(localRaw.left) ? unwrapTs(localRaw.left as Node) : localRaw;
        if (propName !== undefined && (local.type === 'ObjectPattern' || local.type === 'ArrayPattern')) {
          this.bindPatternCodeLocals(env, local, `ctx.props[${JSON.stringify(propName)}]`);
          excluded.add(propName);
          continue;
        }
        if (propName === undefined || !isIdentifier(local)) {
          throw env.module.source.error(`destructured props support only {name} / {name: local} forms (${local.type})`, (property.span?.start ?? 0));
        }
        excluded.add(propName);
        env.propsNames.set(local.value, propName);
      }
      if (restName !== undefined) {
        const skip = [...excluded].map((name) => `k === ${JSON.stringify(name)}`).join(' || ');
        env.codeLocals.set(restName, `(function (o) { var r = {}; for (var k in o) { if (${skip}) continue; r[k] = o[k]; } return r; })(ctx.props)`);
      }
      return;
    }
    throw env.module.source.error(`unsupported props parameter '${value.type}' (use props or a destructured object)`, value.span.start);
  }

  private finishComponent(env: ComponentEnv, rootId: string): void {
    this.components.set(env.compId, { render: rootId, hooks: env.hooks });
  }

  private compileComponentBody(env: ComponentEnv, statements: Node[]): string {
    let root: string | null = null;
    /** Early returns, in order: condition + returned value (node id or null). */
    const earlyReturns: { condition: string; value: string | null }[] = [];
    /** Render-time ref writes: evaluated through a truthy conditional wrapper. */
    const sideEffects = env.renderEffects ??= [];
    /** `let body;` awaiting an if/else assignment chain (JSX value). */
    let pendingLet: { name: string; at: number } | null = null;
    // Component-scope function declarations are hoisted and inlinable at call sites.
    for (const statement of statements) {
      if (statement.type !== 'FunctionDeclaration') continue;
      const nameNode = statement.identifier as Node | undefined;
      if (isNode(nameNode) && typeof nameNode.value === 'string') {
        env.locals.set(this.keyOf(env, nameNode.value), { init: statement, at: statement.span.start });
      }
    }
    for (const statement of statements) {
      if (statement.type === 'FunctionDeclaration') continue;
      if (statement.type === 'EmptyStatement' || statement.type === 'TsTypeAliasDeclaration'
        || statement.type === 'TsInterfaceDeclaration' || statement.type === 'TsEnumDeclaration') continue;
      if (statement.type === 'VariableDeclaration') {
        const declarations = (statement.declarations as Node[] | undefined) ?? [];
        const uninitialized = declarations.filter((item) => !isNode(item.init));
        if (uninitialized.length > 0 && declarations.length === 1) {
          const id = unwrapTs(uninitialized[0]!.id as Node);
          if (!isIdentifier(id)) {
            throw env.module.source.error(`'${this.patternText(env.module, id)}' has no initializer; locals must be initialised`, id.span.start);
          }
          pendingLet = { name: id.value, at: id.span.start };
          continue;
        }
        const declarationKind = String(statement.kind ?? 'var');
        if ((declarationKind === 'let' || declarationKind === 'var')
          && declarations.every((item) => isIdentifier(unwrapTs(item.id as Node)) && isNode(item.init))) {
          for (const item of declarations) {
            const id = unwrapTs(item.id as Node);
            if (!isIdentifier(id)) continue;
            const allocated = this.allocateLetSlot(env, item.init as Node);
            env.letSlots ??= new Map();
            env.letSlots.set(this.keyOf(env, id.value), { slot: allocated.slot });
            env.codeLocals.set(this.keyOf(env, id.value), `ctx.local(${allocated.slot})`);
            if (allocated.initCode !== undefined) sideEffects.push(`ctx.setLocal(${allocated.slot}, ${allocated.initCode})`);
          }
          continue;
        }
        this.bindHookOrLocal(env, statement);
        continue;
      }
      if (statement.type === 'ExpressionStatement') {
        // Bare hook statements: `useEffect(() => {...}, [])`.
        const expression = unwrapTs(statement.expression as Node);
        const callee = expression.type === 'CallExpression' ? unwrapTs(expression.callee as Node) : undefined;
        const calleeName = callee !== undefined && isIdentifier(callee) ? callee.value : undefined;
        const reactHook = calleeName === undefined ? undefined : this.reactHookName(env.module, calleeName);
        const importedFromReact = calleeName !== undefined
          && this.importBinding(env.module, calleeName)?.record.specifier === 'react'
          && /^use[A-Z]/.test(calleeName);
        if (expression.type === 'CallExpression' && (reactHook !== undefined || importedFromReact)) {
          if (reactHook === undefined) {
            this.unsupportedHooks.add(calleeName!);
            throw env.module.source.error(
              `React hook '${calleeName}' is not supported by the transpiler (no IR v0 lowering)`,
              statement.span.start,
            );
          }
          this.lowerHook(env, reactHook, statement, expression);
          continue;
        }
        if (expression.type === 'CallExpression' && calleeName !== undefined && calleeName.startsWith('use')) {
          // A package hook used as a bare statement (side-effect hooks).
          const custom = this.resolveLocalFunction(env.module, calleeName);
          if (custom !== undefined) {
            this.inlineCustomHook(env, custom, expression, { type: 'Identifier', span: statement.span, value: '__discard' } as Node, statement.span.start);
            continue;
          }
        }
        if (expression.type === 'AssignmentExpression') {
          const left = unwrapTs(expression.left as Node);
          if (isIdentifier(left) && env.letSlots?.has(this.keyOf(env, left.value))) {
            sideEffects.push(this.lowerExpr(env, expression));
            continue;
          }
          if (left.type === 'MemberExpression') {
            // `outcome.current = props` during render: the write is a state-slot
            // update; run it through a truthy conditional wrapper so it has no
            // visual node of its own.
            sideEffects.push(this.lowerExpr(env, expression));
            continue;
          }
        }
        throw env.module.source.error(
          'side-effect statements are not supported in a component body (only hooks, const bindings, if-guards and return)',
          statement.span.start,
        );
      }
      if (statement.type === 'IfStatement') {
        if (pendingLet !== null) {
          const chainId = this.compileLetAssignmentChain(env, statement, pendingLet.name);
          if (chainId !== undefined) {
            env.jsxLocals.set(this.keyOf(env, pendingLet.name), chainId);
            pendingLet = null;
            continue;
          }
        }
        const consequent = this.singleReturn(statement.consequent);
        if (consequent === undefined) {
          // `if (c) { const x = …; return <jsx> }` (locals scoped to the branch).
          const blockReturn = this.blockReturn(env, statement.consequent);
          if (blockReturn !== undefined) {
            earlyReturns.push({ condition: this.lowerExpr(env, statement.test as Node), value: blockReturn });
            continue;
          }
          // `if (cond) setX(...)` during render: a state sync, not a branch.
          const effect = this.singleExpressionStatement(statement.consequent);
          if (effect !== undefined && (statement.alternate === undefined || statement.alternate === null)) {
            const test = this.lowerExpr(env, statement.test as Node);
            const code = this.lowerExpr({ ...env, inHandler: true }, effect);
            sideEffects.push(`(${test} ? ${code} : true)`);
            continue;
          }
          // A render-time state sync block (`if (c) { setX(); if (d) setY() }`).
          if (!this.containsReturn(statement.consequent) && !this.containsReturn(statement.alternate)) {
            const test = this.lowerExpr(env, statement.test as Node);
            const thenCode = this.lowerComponentEffect(env, statement.consequent as Node);
            const elseCode = statement.alternate === undefined || statement.alternate === null
              ? ''
              : this.lowerComponentEffect(env, statement.alternate as Node);
            sideEffects.push(
              `(${test} ? (function () { ${thenCode} return true; })() : ${elseCode === '' ? 'true' : `(function () { ${elseCode} return true; })()`})`,
            );
            continue;
          }
          throw env.module.source.error('only `if (cond) return <jsx|null>` guards are lowered in a component body', statement.span.start);
        }
        const condition = this.lowerExpr(env, statement.test as Node);
        const isNothing = consequent === null
          || (consequent.type === 'Identifier' && consequent.value === 'undefined')
          || (consequent.type === 'BooleanLiteral' && consequent.value === false);
        if (isNothing) {
          // `if (c) return null` renders the rest only when `!c`.
          earlyReturns.push({ condition: `!(${condition})`, value: null });
        } else {
          earlyReturns.push({ condition, value: this.compileReturnValue(env, consequent) });
        }
        continue;
      }
      if (statement.type === 'FunctionDeclaration') {
        const nameNode = statement.identifier as Node | undefined;
        const name = isNode(nameNode) && typeof nameNode.value === 'string' ? nameNode.value : undefined;
        if (name === undefined) throw env.module.source.error('a component-body function needs a name', statement.span.start);
        env.locals.set(this.keyOf(env, name), { init: statement, at: statement.span.start });
        continue;
      }
      if (statement.type === 'SwitchStatement') {
        root = this.compileSwitchReturn(env, statement);
        continue;
      }
      if (statement.type === 'ReturnStatement') {
        const argument = statement.argument;
        root = this.compileReturnValue(env, isNode(argument) ? argument : null);
        continue;
      }
      throw env.module.source.error(
        `statement '${statement.type}' is not supported in a component body (only hooks, const bindings, if-guards and return)`,
        statement.span.start,
      );
    }
    if (root === null) {
      throw env.module.source.error(`component '${env.name}' has no return statement`, env.module.program.span.start);
    }
    // Fold guards inside-out: `if (c) return X` becomes conditional(c, [X, rest]).
    for (let index = earlyReturns.length - 1; index >= 0; index -= 1) {
      const guard = earlyReturns[index]!;
      if (guard.value === null) {
        // `if (c) return null` -> render rest only when `!c`.
        const negated = this.addExpr(`!(${guard.condition})`);
        root = this.addNode({ kind: 'conditional', expr: negated, children: [root] });
        continue;
      }
      root = this.addNode({ kind: 'conditional', expr: this.addExpr(guard.condition), children: [guard.value, root] });
    }
    for (let index = sideEffects.length - 1; index >= 0; index -= 1) {
      root = this.addNode({ kind: 'conditional', expr: this.addExpr(`(${sideEffects[index]}, true)`), children: [root] });
    }
    if (pendingLet !== null) {
      throw env.module.source.error(`'${pendingLet.name}' has no initializer; locals must be initialised`, pendingLet.at);
    }
    return root;
  }

  private singleReturn(node: unknown): Node | null | undefined {
    if (!isNode(node)) return undefined;
    const value = unwrapTs(node);
    if (value.type === 'ReturnStatement') {
      const argument = value.argument;
      return isNode(argument) ? unwrapTs(argument) : null;
    }
    if (value.type === 'BlockStatement') {
      const statements = (value.stmts as Node[] | undefined) ?? [];
      if (statements.length !== 1) return undefined;
      return this.singleReturn(statements[0]!);
    }
    return undefined;
  }

  /** The expression of a one-statement block (`if (c) setX()`), or undefined. */
  private singleExpressionStatement(node: unknown): Node | undefined {
    if (!isNode(node)) return undefined;
    const value = unwrapTs(node);
    if (value.type === 'ExpressionStatement') {
      const expression = value.expression;
      return isNode(expression) ? unwrapTs(expression) : undefined;
    }
    if (value.type === 'BlockStatement') {
      const statements = (value.stmts as Node[] | undefined) ?? [];
      if (statements.length !== 1) return undefined;
      return this.singleExpressionStatement(statements[0]!);
    }
    return undefined;
  }

  /** `switch (x) { case A: return <Y/>; default: return null }` as nested conditionals (first match wins). */
  private compileSwitchReturn(env: ComponentEnv, statement: Node): string {
    const discriminant = this.lowerExpr(env, statement.discriminant as Node);
    const cases = (statement.cases as Node[] | undefined) ?? [];
    const branches: { conditions: string[]; value: string }[] = [];
    let pending: string[] = [];
    let root: string | null = null;
    for (const branch of cases) {
      const test = branch.test as Node | null | undefined;
      const consequent = (branch.consequent as Node[] | undefined) ?? [];
      if (!isNode(test)) {
        const returned = this.returnFromCase(env, consequent, 'switch default');
        root = returned === null ? this.addText('') : this.compileReturnValue(env, returned);
        continue;
      }
      pending.push(`(${discriminant} === ${this.lowerExpr(env, unwrapTs(test))})`);
      if (consequent.length === 0) continue; // fallthrough: the next case shares this condition
      const returned = this.returnFromCase(env, consequent, 'switch case');
      branches.push({ conditions: pending, value: this.compileReturnValue(env, returned) });
      pending = [];
    }
    if (root === null) {
      throw env.module.source.error('switch in a component body needs a default branch that returns', statement.span.start);
    }
    for (let index = branches.length - 1; index >= 0; index -= 1) {
      const entry = branches[index]!;
      root = this.addNode({ kind: 'conditional', expr: this.addExpr(entry.conditions.join(' || ')), children: [entry.value, root] });
    }
    return root;
  }

  private returnFromCase(env: ComponentEnv, consequent: Node[], label: string): Node | null {
    if (consequent.length !== 1) {
      throw env.module.source.error(`${label} must contain a single return statement`, consequent[0]?.span.start ?? 1);
    }
    const statement = unwrapTs(consequent[0]!);
    if (statement.type !== 'ReturnStatement') {
      throw env.module.source.error(`${label} must contain a single return statement`, statement.span.start);
    }
    const argument = statement.argument;
    return isNode(argument) ? unwrapTs(argument) : null;
  }

  /** `return <jsx>` / `return cond ? <A/> : null` / `return t('x')` / `return null`. */
  private compileReturnValue(env: ComponentEnv, node: Node | null): string {
    if (node === null) return this.addText('');
    return this.compileRenderValue(env, unwrapTs(node));
  }

  /**
   * One IR node for a value that occupies a render position (component return
   * value or JSX child expression). JSX, `cond ? <A/> : <B/>`, `cond && <A/>`
   * and calls to local render helpers become nodes; anything else becomes a
   * dynamic text node (the runtime coerces the value).
   */
  /** One `children` node per component, recorded once in `deferred.slotSeats`. */
  private readonly childrenNodeComponents = new Set<string>();

  /**
   * Whether a render expression is the framework-injected `children` prop:
   * `{children}` after `function Layer({ hero, children })`, or
   * `{props.children}` (`HocShare.children`, official
   * `ui-slots/src/index.ts:377-378`). A local variable of the same name wins,
   * as in React.
   */
  private isInjectedChildrenRef(env: ComponentEnv, value: Node): boolean {
    if (value.type === 'Identifier') {
      if (value.value !== 'children') return false;
      const name = value.value;
      if (env.jsLocals.has(name) || env.codeLocals.has(name) || env.locals.has(name) || env.paramBindings.has(name)) return false;
      return env.propsNames.get(name) === 'children';
    }
    if (value.type === 'MemberExpression') {
      if (propertyName(value) !== 'children') return false;
      const object = unwrapTs(value.object as Node);
      if (!isIdentifier(object)) return false;
      return object.value === env.propsParam || env.propsNames.get(object.value) === 'props';
    }
    return false;
  }

  private addChildrenNode(env: ComponentEnv, at: number): string {
    if (!this.childrenNodeComponents.has(env.compId)) {
      this.childrenNodeComponents.add(env.compId);
      this.deferredSlotSeats.push({
        feature: 'children-node',
        slot: '',
        component: env.compId,
        file: this.rel(env.module.file),
        line: this.lineOf(env.module, at),
      });
    }
    return this.addNode({ kind: 'children' });
  }

  private compileRenderValue(env: ComponentEnv, value: Node): string {
    if (value.type === 'Identifier') {
      const node = env.jsxLocals.get(this.keyOf(env, value.value as string));
      if (node !== undefined) return node;
    }
    if (this.actionCardComponents.has(env.compId)) {
      const prop = value.type === 'Identifier' ? env.propsNames.get(String(value.value))
        : value.type === 'MemberExpression' && this.isPropsObject(env, unwrapTs(value.object as Node)) ? propertyName(value) : undefined;
      if (prop === 'summary' || prop === 'fallback') {
        return this.addNode({ kind: 'component', ref: 'NativeRenderContent', props: { content: { expr: this.addExpr(this.lowerExpr(env, value)) } } });
      }
    }
    if (this.isInjectedChildrenRef(env, value)) return this.addChildrenNode(env, value.span.start);
    if (value.type === 'JSXElement' || value.type === 'JSXFragment') return this.compileJsx(env, value);
    if (value.type === 'NullLiteral' || (value.type === 'Identifier' && value.value === 'undefined')
      || (value.type === 'BooleanLiteral' && value.value === false)) {
      return this.addText('');
    }
    if (value.type === 'StringLiteral') return this.addText(String(value.value ?? ''));
    if (value.type === 'ConditionalExpression') {
      const consequent = unwrapTs(value.consequent as Node);
      const alternate = unwrapTs(value.alternate as Node);
      const thenId = this.renderBranch(env, consequent, value.span.start);
      const elseId = this.renderBranch(env, alternate, value.span.start);
      if (thenId === null) {
        const test = this.addExpr(`!(${this.lowerExpr(env, value.test as Node)})`);
        return this.addNode({ kind: 'conditional', expr: test, children: [elseId!] });
      }
      if (elseId === null) {
        return this.addNode({ kind: 'conditional', expr: this.addExpr(this.lowerExpr(env, value.test as Node)), children: [thenId] });
      }
      return this.addNode({ kind: 'conditional', expr: this.addExpr(this.lowerExpr(env, value.test as Node)), children: [thenId, elseId] });
    }
    const logical = (value.type === 'LogicalExpression' || value.type === 'BinaryExpression') ? String(value.operator) : '';
    if (logical === '&&') {
      const right = unwrapTs(value.right as Node);
      const rightId = this.renderBranch(env, right, value.span.start);
      if (rightId !== null) {
        return this.addNode({ kind: 'conditional', expr: this.addExpr(this.lowerExpr(env, value.left as Node)), children: [rightId] });
      }
    }
    if (logical === '||') {
      const right = unwrapTs(value.right as Node);
      const left = unwrapTs(value.left as Node);
      const rightId = this.renderBranch(env, right, value.span.start);
      const leftId = this.renderBranch(env, left, value.span.start);
      if (rightId !== null && leftId !== null) {
        return this.addNode({ kind: 'conditional', expr: this.addExpr(this.lowerExpr(env, left as Node)), children: [leftId, rightId] });
      }
    }
    if (value.type === 'CallExpression') {
      const slot = this.renderSlotCallOf(env, value);
      if (slot !== undefined) return this.compileSlotValue(env, value, slot);
      const callee = unwrapTs(value.callee as Node);
      // `createElement(Component, props, ...children)` is JSX in function form.
      const calleeName = isIdentifier(callee) ? callee.value : (callee.type === 'MemberExpression' ? propertyName(callee) : undefined);
      if (calleeName === 'createElement' || (isIdentifier(callee) && this.importBinding(env.module, callee.value)?.imported === 'createElement')) {
        return this.compileCreateElement(env, value);
      }
      // Body portals retain their owner scope and enter the native overlay queue.
      const calleeImport = isIdentifier(callee) ? this.importBinding(env.module, callee.value) : undefined;
      if (calleeName === 'createPortal' || calleeImport?.imported === 'createPortal') {
        const portalArgs = callArguments(value);
        const target = portalArgs[1] === undefined ? undefined : unwrapTs(portalArgs[1]!);
        if (portalArgs.length < 2 || target?.type !== 'MemberExpression' || propertyName(target) !== 'body'
          || !isIdentifier(unwrapTs(target.object as Node)) || (unwrapTs(target.object as Node) as { value?: string }).value !== 'document') {
          throw env.module.source.error('createPortal supports only document.body as the native overlay target', value.span.start);
        }
        return this.addNode({ kind: 'portal', target: 'body', children: [this.compileRenderValue(env, unwrapTs(portalArgs[0]!))] });
      }
      // A local render helper returning JSX (`renderRow(item)`, `family('body')`).
      const helper = isIdentifier(callee) ? this.resolveRenderFunction(env, callee.value) : undefined;
      if (helper !== undefined) {
        const codes = callArguments(value).map((argument) => this.lowerExpr(env, argument));
        return this.compileFunctionRender(env, helper, this.parameterBindings(env, helper.node, codes, value.span.start), value.span.start);
      }
    }
    // Any other expression becomes a dynamic text node (the runtime coerces).
    return this.addNode({ kind: 'text', expr: this.addExpr(this.lowerExpr(env, value)) });
  }

  /** One branch of a render ternary: a node id, or null when the branch renders nothing. */
  private renderBranch(env: ComponentEnv, value: Node, at: number): string | null {
    if (value.type === 'NullLiteral' || (value.type === 'BooleanLiteral' && value.value === false)
      || (value.type === 'Identifier' && value.value === 'undefined')) {
      return null;
    }
    if (value.type === 'JSXElement' || value.type === 'JSXFragment') return this.compileJsx(env, value);
    if (value.type === 'ConditionalExpression' || (value.type === 'LogicalExpression' && ['&&', '||'].includes(String(value.operator)))) {
      return this.compileRenderValue(env, value);
    }
    void at;
    return this.compileRenderValue(env, value);
  }

  /** `props.renderSlot(name, props)` / destructured `renderFactorySlot(name, props)`. */
  /** `renderSlot` / `renderFactorySlot` / `renderSlotChain` on the owner props. */
  private renderSlotCallOf(env: ComponentEnv, call: Node): {
    name: 'renderSlot' | 'renderFactorySlot' | 'renderSlotChain';
    props: Node | null;
    options: Node | null;
  } | undefined {
    const callee = unwrapTs(call.callee as Node);
    const methods = ['renderSlot', 'renderFactorySlot', 'renderSlotChain'] as const;
    type Method = (typeof methods)[number];
    const isMethod = (text: string | undefined): text is Method => (methods as readonly string[]).includes(text ?? '');
    let method: Method | undefined;
    if (isIdentifier(callee)) {
      if (isMethod(callee.value) && env.propsNames.has(callee.value)) method = callee.value;
    } else if (callee.type === 'MemberExpression') {
      const name = propertyName(callee);
      if (isMethod(name)) {
        const object = unwrapTs(callee.object as Node);
        const objectIsProps = isIdentifier(object)
          && (object.value === env.propsParam || env.propsNames.get(object.value) === 'props');
        if (objectIsProps) method = name;
      }
    }
    if (method === undefined) return undefined;
    const args = callArguments(call);
    return {
      name: method,
      props: args.length > 1 ? unwrapTs(args[1]!) : null,
      options: args.length > 2 ? unwrapTs(args[2]!) : null,
    };
  }

  /**
   * A render-position slot call becomes one `slot` node:
   *
   * - `renderSlot(name, owner, {children, entryKey})` — the plain/hoc seat; the
   *   owner bag rides `spreads` so function values survive, hoc `children` are
   *   the wrapped content, `entryKey` is the dispatch key.
   * - `renderSlotChain(name, owner, {fallback})` — chain seat: the node's
   *   `children` are the all-decline fallback body (slot dispatch elects an
   *   entry with `__np.sN(owner)` and renders this when every selector declines).
   * - `renderFactorySlot(name, input, {slots, fallback})` — a Component Factory
   *   occurrence: `props.factory` names the factory, `props.slots` carries the
   *   caller-selected local components, `children` the missing-definition fallback.
   */
  private compileSlotValue(env: ComponentEnv, call: Node, slot: { name: string; props: Node | null; options: Node | null }): string {
    const args = callArguments(call);
    const nameNode = args[0] === undefined ? undefined : unwrapTs(args[0]!);
    if (nameNode === undefined || nameNode.type !== 'StringLiteral' || typeof nameNode.value !== 'string') {
      throw env.module.source.error(
        `${slot.name} needs a static string slot name so the runtime can look up the content`,
        (nameNode ?? call).span.start,
      );
    }
    const slotName = String(nameNode.value);
    const node: IrSlotNode = { kind: 'slot', name: slotName };
    if (slot.props !== null && slot.props.type !== 'NullLiteral'
      && !(isIdentifier(slot.props) && slot.props.value === 'undefined')) {
      // Owner data for the content: lowered like a component spread so function
      // values (canAnswer/onAllow) survive into the logic runtime.
      node.spreads = [this.addExpr(this.lowerExpr(env, slot.props))];
    }
    const optionNames = slot.name === 'renderFactorySlot'
      ? ['slots', 'fallback']
      : slot.name === 'renderSlotChain'
        ? ['fallback', 'fallbackOnly', 'overlay']
        : renderSlotOptionNames(slotDeclaration(slotName));
    if (slot.name === 'renderFactorySlot') {
      // factoryNameOf reads a factory-name string; the node name stays the same
      // so diagnostics and the runtime's occurrence stack agree.
      node.props = { factory: slotName };
    }
    if (slot.options !== null && !(isIdentifier(slot.options) && slot.options.value === 'undefined') && slot.options.type !== 'NullLiteral') {
      const optionsNode = unwrapTs(slot.options);
      if (optionsNode.type !== 'ObjectExpression') {
        throw env.module.source.error(
          `${slot.name}('${slotName}') options must be an object literal so ${optionNames.join('/')} can be lowered `
            + '(official HocRenderOpts/ChainRenderOpts/FactoryRenderOpts, ui-slots/src/index.ts:280-316,733-760)',
          optionsNode.span.start,
        );
      }
      const entries = this.objectOptionEntries(optionsNode);
      if (entries === undefined) {
        throw env.module.source.error(`${slot.name}('${slotName}') options need static keys`, optionsNode.span.start);
      }
      for (const entry of entries) {
        const optionName = entry.name;
        if (!optionNames.includes(optionName)) {
          throw env.module.source.error(
            `${slot.name}('${slotName}') option '${optionName}' is not an official render option for this slot `
              + `(allowed: ${optionNames.join(', ')}; official HocRenderOpts/ChainRenderOpts/FactoryRenderOpts, ui-slots/src/index.ts:280-316,733-760)`,
            entry.value.span.start,
          );
        }
        const value = entry.value;
        if (optionName === 'children') {
          // Hoc owner content: the innermost content every layer wraps.
          const contentId = this.compileRenderValue(env, value);
          node.children = [contentId];
          continue;
        }
        if (optionName === 'entryKey') {
          const key = this.staticStringValue(env.module, value);
          if (key === undefined) {
            throw env.module.source.error(
              `${slot.name}('${slotName}') entryKey must be a static string: a dynamic dispatch key cannot be resolved by the native slot seat `
                + '(official HocRenderOpts.entryKey, ui-slots/src/index.ts:304-309)',
              value.span.start,
            );
          }
          node.entryKey = key;
          continue;
        }
        if (optionName === 'fallback') {
          // A null/undefined fallback is exactly "render nothing": no children.
          if (value.type === 'NullLiteral' || (isIdentifier(value) && value.value === 'undefined')) continue;
          node.children = [this.compileRenderValue(env, value)];
          continue;
        }
        if (optionName === 'slots') {
          // Caller-selected local components of a Factory occurrence.
          const slotsNode = value;
          if (slotsNode.type !== 'ObjectExpression') {
            throw env.module.source.error(
              `${slot.name}('${slotName}') 'slots' must be an object literal { localName: Component } (official FactoryRenderOpts.slots, ui-slots/src/index.ts:733-760)`,
              slotsNode.span.start,
            );
          }
          const locals: IrProps = {};
          for (const local of this.objectOptionEntries(slotsNode) ?? []) {
            locals[local.name] = this.referencedComponentId(env.module, local.value, local.value.span.start);
          }
          node.props = { ...(node.props ?? {}), slots: locals };
          continue;
        }
        // `fallbackOnly` / `overlay` are ChainRenderOpts hints the native chain
        // dispatch does not implement yet; they change nothing in the IR, so a
        // note keeps them visible instead of silently assuming them.
        if (optionName === 'fallbackOnly' || optionName === 'overlay') {
          const literal = unwrapTs(value);
          if (literal.type !== 'BooleanLiteral') {
            throw env.module.source.error(`${slot.name}('${slotName}') ${optionName} must be a boolean literal`, literal.span.start);
          }
          if (literal.value === true) {
            const location = env.module.source.location(call.span.start);
            this.deferredSlotSeats.push({
              feature: `chain-render-option:${optionName}`,
              slot: slotName,
              component: env.compId,
              file: this.rel(env.module.file),
              line: location.line,
            });
            this.notes.push(
              `${this.rel(env.module.file)}:${location.line}: renderSlotChain('${slotName}') ${optionName}: true is recorded but the native chain dispatch `
                + 'does not implement it yet (official ChainRenderOpts, ui-slots/src/index.ts:280-287)',
            );
          }
          continue;
        }
        throw env.module.source.error(
          `${slot.name}('${slotName}') option '${optionName}' has no lowering yet`,
          value.span.start,
        );
      }
    }
    const location = env.module.source.location(call.span.start);
    this.deferredReactNodes.push({ kind: 'slot', name: slotName, component: env.compId, file: this.rel(env.module.file), line: location.line });
    this.notes.push(
      `${this.rel(env.module.file)}:${location.line}: ${slot.name}('${slotName}') lowered to a slot node (runtime looks up the owner content)`,
    );
    return this.addNode(node);
  }

  /**
   * The component id of one JSX/component value in a prop position: icons, native
   * primitives and package components all become compiled components. Used by
   * `renderFactorySlot(..., {slots: {local: Component}})`.
   */
  private referencedComponentId(module: ModuleInfo, node: Node, at: number): string {
    const value = unwrapTs(node);
    const location = { file: this.rel(module.file), line: this.lineOf(module, at) };
    if (isIdentifier(value)) {
      const iconName = this.iconPrimitiveName(module, value.value);
      if (iconName !== undefined) return this.syntheticComponent(module, value.value, location, { kind: 'svgUse', icon: iconName });
      const binding = this.importBinding(module, value.value);
      if (binding !== undefined && this.isPrimitivesSpecifier(binding.record.specifier)) {
        return this.syntheticComponent(module, value.value, location, { kind: 'component', ref: this.primitiveRef(binding.imported) });
      }
      return this.componentFor(module, value.value, at, true);
    }
    if (isFunctionNode(value)) return this.compileComponent(module, value, `Slot${this.compCounter + 1}`);
    throw module.source.error(
      'a factory local must name a component imported or declared in the package (`slots: { accessory: Component }`)',
      at,
    );
  }

  /** `createElement(Component, props, ...children)` -> a component node. */
  private compileCreateElement(env: ComponentEnv, call: Node): string {
    const args = callArguments(call);
    const target = args[0] === undefined ? undefined : unwrapTs(args[0]!);
    if (target === undefined || !isIdentifier(target)) {
      throw env.module.source.error('createElement needs a statically named component as its first argument', call.span.start);
    }
    const ref = this.componentFor(env.module, target.value, target.span.start, false, env.storeSeat === true);
    const propsNode = args[1] === undefined ? undefined : unwrapTs(args[1]!);
    const props: Record<string, string> = {};
    if (propsNode !== undefined && propsNode.type !== 'NullLiteral' && !(isIdentifier(propsNode) && propsNode.value === 'undefined')) {
      if (propsNode.type !== 'ObjectExpression') {
        throw env.module.source.error('createElement props must be an object literal (or null)', propsNode.span.start);
      }
      for (const property of (propsNode.properties as Node[] | undefined) ?? []) {
        if (property.type !== 'KeyValueProperty') {
          throw env.module.source.error('createElement props support only static keys', (property.span?.start ?? 0));
        }
        const key = property.key;
        const keyName = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
        if (keyName === undefined) throw env.module.source.error('createElement props support only static keys', (property.span?.start ?? 0));
        props[keyName] = this.lowerExpr(env, property.value as Node);
      }
    }
    const children: string[] = [];
    for (const child of args.slice(2)) {
      if (child.type === 'NullLiteral') continue;
      children.push(this.compileRenderValue(env, unwrapTs(child)));
    }
    const node: IrNode = {
      kind: 'component',
      ref,
      ...(Object.keys(props).length === 0 ? {} : { props: Object.fromEntries(Object.entries(props).map(([name, code]) => [name, { expr: this.addExpr(code) }])) }),
      ...(children.length === 0 ? {} : { children }),
    };
    return this.addNode(node);
  }

  /** `if (c) { const x = …; return <jsx> }`: a branch-local bind + return. */
  private blockReturn(env: ComponentEnv, node: unknown): string | undefined {
    if (!isNode(node)) return undefined;
    const value = unwrapTs(node);
    if (value.type !== 'BlockStatement') return undefined;
    const statements = (value.stmts as Node[] | undefined) ?? [];
    if (statements.length === 0) return undefined;
    const last = statements[statements.length - 1]!;
    if (last.type !== 'ReturnStatement') return undefined;
    const scoped: ComponentEnv = {
      ...env,
      jsLocals: new Set(env.jsLocals),
      codeLocals: new Map(env.codeLocals),
      locals: new Map(env.locals),
      jsxLocals: new Map(env.jsxLocals),
      alias: new Map(env.alias),
    };
    for (const statement of statements.slice(0, -1)) {
      if (statement.type === 'VariableDeclaration') {
        this.bindHookOrLocal(scoped, statement);
        continue;
      }
      if (statement.type === 'EmptyStatement') continue;
      return undefined;
    }
    const argument = last.argument;
    env.slotCount = scoped.slotCount;
    return this.compileReturnValue(scoped, isNode(argument) ? argument : null);
  }

  /** Bind a nested destructuring pattern to a code expression (component/props locals). */
  private bindPatternCodeLocals(env: ComponentEnv, pattern: Node, code: string): void {
    const value = unwrapTs(pattern);
    if (isIdentifier(value)) { env.codeLocals.set(this.keyOf(env, value.value), code); return; }
    if (value.type === 'AssignmentPattern' && isNode(value.left)) {
      this.bindPatternCodeLocals(env, value.left as Node, code);
      return;
    }
    if (value.type === 'ObjectPattern') {
      for (const property of (value.properties as Node[] | undefined) ?? []) {
        if (property.type === 'RestElement') {
          const argument = unwrapTs(property.argument as Node);
          if (isIdentifier(argument)) env.codeLocals.set(this.keyOf(env, argument.value), code);
          continue;
        }
        const key = property.key as Node | undefined;
        const field = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
        if (field === undefined) throw new CompileError('nested props destructuring needs static keys');
        const child = property.value as Node | undefined;
        if (isNode(child)) this.bindPatternCodeLocals(env, child, `(${code})[${JSON.stringify(field)}]`);
      }
      return;
    }
    if (value.type === 'ArrayPattern') {
      for (const [index, element] of ((value.elements as (Node | null | undefined)[] | undefined) ?? []).entries()) {
        if (!isNode(element)) continue;
        const local = unwrapTs(element);
        if (local.type === 'RestElement') {
          const argument = unwrapTs(local.argument as Node);
          if (isIdentifier(argument)) env.codeLocals.set(this.keyOf(env, argument.value), `(${code}).slice(${index})`);
          continue;
        }
        this.bindPatternCodeLocals(env, local, `(${code})[${index}]`);
      }
      return;
    }
    throw new CompileError('nested props destructuring supports identifiers, objects and arrays');
  }

  /** True when a statement subtree returns (nested functions excluded). */
  private containsReturn(node: unknown): boolean {
    if (!isNode(node)) return false;
    if (isFunctionNode(node)) return false;
    if (node.type === 'ReturnStatement') return true;
    for (const [key, value] of Object.entries(node)) {
      if (key === 'span') continue;
      const items = Array.isArray(value) ? value : [value];
      for (const item of items) {
        if (isNode(item) && this.containsReturn(item)) return true;
      }
    }
    return false;
  }

  /** Lower a render-time state-sync block (`if (c) { setX(); setY() }`). */
  private lowerComponentEffect(env: ComponentEnv, node: Node): string {
    const value = unwrapTs(node);
    const statements = value.type === 'BlockStatement' ? ((value.stmts as Node[] | undefined) ?? []) : [value];
    return this.lowerStatements({ ...env, inHandler: true, jsLocals: new Set(env.jsLocals) }, statements, 'render effect');
  }

  /** `let body; if (c) body = <A>; else body = <B>` -> nested conditional nodes. */
  private compileLetAssignmentChain(env: ComponentEnv, node: Node, name: string): string | undefined {
    const value = unwrapTs(node);
    if (value.type === 'BlockStatement') {
      const statements = (value.stmts as Node[] | undefined) ?? [];
      if (statements.length !== 1) return undefined;
      return this.compileLetAssignmentChain(env, statements[0]!, name);
    }
    if (value.type === 'ExpressionStatement') {
      const expression = unwrapTs(value.expression as Node);
      if (expression.type !== 'AssignmentExpression' || String(expression.operator) !== '=') return undefined;
      const left = unwrapTs(expression.left as Node);
      if (!isIdentifier(left, name)) return undefined;
      return this.compileRenderValue(env, unwrapTs(expression.right as Node));
    }
    if (value.type === 'IfStatement') {
      const thenId = this.compileLetAssignmentChain(env, value.consequent as Node, name);
      if (thenId === undefined) return undefined;
      const condition = this.addExpr(this.lowerExpr(env, value.test as Node));
      if (value.alternate === undefined || value.alternate === null) {
        return this.addNode({ kind: 'conditional', expr: condition, children: [thenId] });
      }
      const elseId = this.compileLetAssignmentChain(env, value.alternate as Node, name);
      if (elseId === undefined) return undefined;
      return this.addNode({ kind: 'conditional', expr: condition, children: [thenId, elseId] });
    }
    return undefined;
  }

  private bindHookOrLocal(env: ComponentEnv, declaration: Node): void {
    const kind = String(declaration.kind ?? 'const');
    for (const item of (declaration.declarations as Node[] | undefined) ?? []) {
      const id = item.id as Node | undefined;
      const init = item.init as Node | undefined;
      if (!isNode(id)) continue;
      const target = unwrapTs(id);
      if (!isNode(init)) {
        // `let x;` -> a mutable local without initializer cannot be expressed.
        throw env.module.source.error(`'${kind} ${this.patternText(env.module, target)}' has no initializer; locals must be initialised`, target.span.start);
      }
      const value = unwrapTs(init);
      if (value.type === 'CallExpression') {
        // Inject-face hooks (`useUpload` / `props.useShellCard`) lower to an
        // owner-data accessor; np-runtime v0 has no service to bind them yet, so
        // each one is recorded in coverage.deferred.injectHooks.
        const factoryLocal = this.factoryLocalCallOf(env, value);
        if (factoryLocal !== undefined) {
          if (!isIdentifier(target)) {
            throw env.module.source.error("useFactorySlot binds a component position and must be assigned to an identifier (`const Views = useFactorySlot('views')`)", target.span.start);
          }
          env.factoryLocals ??= new Map();
          env.factoryLocals.set(this.keyOf(env, target.value), factoryLocal.local);
          if (factoryLocal.fallback !== null) {
            if (this.currentFactoryName === undefined) {
              throw env.module.source.error(
                "useFactorySlot's default component is only lowered inside a registerFactory definition body "
                  + '(official useFactorySlot(name, Fallback), ui-slots/src/index.ts:508-512)',
                factoryLocal.fallback.span.start,
              );
            }
            const defaultId = this.referencedComponentId(env.module, factoryLocal.fallback, factoryLocal.fallback.span.start);
            let defaults = this.factoryDefaults.get(this.currentFactoryName);
            if (defaults === undefined) {
              defaults = new Map();
              this.factoryDefaults.set(this.currentFactoryName, defaults);
            }
            defaults.set(factoryLocal.local, defaultId);
          }
          this.deferredSlotSeats.push({
            feature: 'factory-local',
            slot: `factory:${factoryLocal.local}`,
            component: env.compId,
            file: this.rel(env.module.file),
            line: this.lineOf(env.module, value.span.start),
          });
          continue;
        }
        const injected = this.injectedHookOf(env, value);
        if (injected !== undefined) {
          this.lowerInjectedHook(env, injected.name, injected.selector, injected.at, target, injected.args);
          continue;
        }
        const callee = unwrapTs(value.callee as Node);
        if (isIdentifier(callee)) {
          const hookName = this.reactHookName(env.module, callee.value);
          if (hookName !== undefined) {
            this.lowerHook(env, hookName, target, value);
            continue;
          }
          if (callee.value.startsWith('use') && callee.value !== 'useStore') {
            const reactBinding = this.importBinding(env.module, callee.value);
            if (reactBinding !== undefined && reactBinding.record.specifier === 'react') {
              this.unsupportedHooks.add(callee.value);
              throw env.module.source.error(
                `React hook '${callee.value}' is not supported by the transpiler (no IR v0 lowering)`,
                callee.span.start,
              );
            }
            // A hook defined by the package itself: expand its body into this
            // component (hook graph), renumbering slots in call order.
            const custom = this.resolveLocalFunction(env.module, callee.value);
            if (custom !== undefined) {
              try {
                this.inlineCustomHook(env, custom, value, target, callee.span.start);
              } catch (error) {
                this.unsupportedHooks.add(callee.value);
                this.notes.push(
                  `${this.rel(env.module.file)}:${env.module.source.location(callee.span.start).line}: custom hook '${callee.value}' could not be inlined; see coverage.unsupported.hooks`,
                );
                throw error;
              }
              continue;
            }
            this.unsupportedHooks.add(callee.value);
            throw env.module.source.error(
              `custom hook '${callee.value}' is neither a React hook nor an inject-face hook nor declared in the package; `
                + 'its body cannot be inlined (no hook graph)',
              callee.span.start,
            );
          }
          // `const settled = useStore(selector)`: the store seat read. It stays a
          // normal local binding; lowerCall lowers the call once it is read.
          if (callee.value === 'useStore' && env.propsNames.get('useStore') === 'useStore') {
            // fall through to the identifier binding path below
          } else if (callee.value === 'useStore') {
            throw env.module.source.error(
              "useStore is not bound from the component props; destructure it (`{ useStore }` or `props.useStore`) — it is the official store seat "
                + '(PropsStore.useStore, packages/client/store/src/contract.ts:134-135)',
              callee.span.start,
            );
          }
        }
        const calleeType = callee.type === 'MemberExpression' ? propertyName(callee) : undefined;
        if (calleeType !== undefined && /^use[A-Z]/.test(calleeType) && calleeType !== 'useStore' && calleeType !== 'useFactorySlot') {
          this.unsupportedHooks.add(`props.${calleeType}`);
          throw env.module.source.error(
            `'${calleeType}()' is called on an object that is not the props parameter; only props.useXxx (inject face) can be lowered`,
            callee.span.start,
          );
        }
      }
      if (target.type === 'ObjectPattern') {
        let base: string;
        let ownerBase: string | undefined;
        if (isIdentifier(value) && value.value === env.propsParam) {
          base = 'props';
        } else if (isIdentifier(value) && env.propsNames.has(value.value)) {
          // Destructuring a prop *bag* (`const { setTab } = actions`): the values
          // are props.actions.* and calls on them are owner host calls.
          const propName = env.propsNames.get(value.value)!;
          base = `ctx.props.${propName}`;
          ownerBase = `props.${propName}`;
        } else {
          base = this.lowerExpr(env, value);
          ownerBase = this.ownerPathOf(env, value);
        }
        for (const property of (target.properties as Node[] | undefined) ?? []) {
          if (property.type === 'AssignmentPatternProperty') {
            const key = property.key;
            const name = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
            if (name === undefined) throw env.module.source.error('destructured keys must be static names', (property.span?.start ?? 0));
            const propName = env.propsNames.get(name) ?? name;
            if (base === 'props') {
              env.propsNames.set(name, propName);
            } else {
              env.codeLocals.set(this.keyOf(env, name), base + '[' + JSON.stringify(propName) + ']');
              if (ownerBase !== undefined) env.ownerActions.set(this.keyOf(env, name), `${ownerBase}.${propName}`);
            }
            continue;
          }
          if (property.type === 'KeyValuePatternProperty') {
            const key = property.key;
            const name = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
            const local = unwrapTs(property.value as Node);
            if (name !== undefined && (local.type === 'ObjectPattern' || local.type === 'ArrayPattern')) {
              this.bindPatternCodeLocals(env, local, base === 'props' ? `ctx.props[${JSON.stringify(name)}]` : `${base}[${JSON.stringify(name)}]`);
              continue;
            }
            if (name === undefined || !isIdentifier(local)) throw env.module.source.error('destructuring supports {name} / {name: local} #1', (property.span?.start ?? 0));
            if (base === 'props') env.propsNames.set(local.value, env.propsNames.get(name) ?? name);
            else {
              env.codeLocals.set(this.keyOf(env, local.value), base + '[' + JSON.stringify(name) + ']');
              if (ownerBase !== undefined) env.ownerActions.set(this.keyOf(env, local.value), `${ownerBase}.${name}`);
            }
            continue;
          }
          if (property.type === 'RestElement') {
            const argument = unwrapTs(property.argument as Node);
            if (isIdentifier(argument)) {
              env.codeLocals.set(
                this.keyOf(env, argument.value),
                base === 'props' ? 'ctx.props' : `(function (o) { var r = {}; for (var k in o) { r[k] = o[k]; } return r; })(${base})`,
              );
              this.noteApproximation('object-rest-shallow', `${this.rel(env.module.file)}: object rest keeps bound keys (shallow copy)`);
              continue;
            }
            throw env.module.source.error('object rest needs an identifier binding', (property.span?.start ?? 0));
          }
          throw env.module.source.error('unsupported destructuring pattern', (property.span?.start ?? 0));
        }
        continue;
      }
      if (target.type === 'ArrayPattern') {
        // `const [a, b] = makePair()`: each element is a member of one lowered expression.
        const base = this.lowerExpr(env, value);
        const elements = (target.elements as (Node | null | undefined)[] | undefined) ?? [];
        elements.forEach((element, index) => {
          if (!isNode(element)) return;
          const local = unwrapTs(element);
          if (local.type === 'RestElement') {
            const argument = unwrapTs(local.argument as Node);
            if (isIdentifier(argument)) {
              env.codeLocals.set(this.keyOf(env, argument.value), `(${base}).slice(${index})`);
              return;
            }
          }
          if (!isIdentifier(local)) throw env.module.source.error('array destructuring supports identifiers only', local.span.start);
          env.codeLocals.set(this.keyOf(env, local.value), `(${base})[${index}]`);
        });
        continue;
      }
      if (!isIdentifier(target)) {
        throw env.module.source.error('only a single identifier, object or array destructuring can bind a render value', target.span.start);
      }
      if (value.type === 'JSXElement' || value.type === 'JSXFragment') {
        // The JSX is compiled now and the local refers to that IR node.
        env.jsxLocals.set(this.keyOf(env, target.value), this.compileJsx(env, value));
        continue;
      }
      if (value.type === 'ConditionalExpression') {
        const left = unwrapTs(value.consequent as Node);
        const right = unwrapTs(value.alternate as Node);
        const leftSlot = left.type === 'CallExpression' && this.renderSlotCallOf(env, left) !== undefined;
        const rightSlot = right.type === 'CallExpression' && this.renderSlotCallOf(env, right) !== undefined;
        if ((leftSlot && right.type === 'NullLiteral') || (rightSlot && left.type === 'NullLiteral')) {
          env.jsxLocals.set(this.keyOf(env, target.value), this.compileRenderValue(env, value));
          const condition = this.lowerExpr(env, value.test as Node);
          env.codeLocals.set(this.keyOf(env, target.value), `(${condition} ? ${leftSlot ? 'true' : 'null'} : ${rightSlot ? 'true' : 'null'})`);
          continue;
        }
      }
      env.locals.set(this.keyOf(env, target.value), { init: value, at: value.span.start });
    }
  }

  private reactHookName(module: ModuleInfo, localName: string): string | undefined {
    const binding = this.importBinding(module, localName);
    if (binding !== undefined && binding.record.specifier === 'react' && HOOK_NAMES.has(binding.imported)) return binding.imported;
    if (binding === undefined && HOOK_NAMES.has(localName)) {
      // A bare hook identifier without the react import would be a bug in the plugin.
      throw module.source.error(`hook '${localName}' is used without importing it from 'react'`, 1);
    }
    return undefined;
  }

  private patternText(module: ModuleInfo, node: Node): string {
    return module.source.slice(node.span.start, node.span.end);
  }

  /** True when an identifier names the props object or a helper parameter bound to it. */
  private isPropsObject(env: ComponentEnv, node: Node): boolean {
    if (!isIdentifier(node)) return false;
    return node.value === env.propsParam
      || env.propsNames.has(node.value)
      || env.propsNames.get(node.value) === 'props'
      || env.propsAliases.has(node.value);
  }

  /**
   * One Component Factory definition (`ctx.slots.registerFactory(options,
   * Component)`, official `SlotFactoryMap`/`SlotFactoryDef`,
   * `ui-slots/src/index.ts:149-157,752-774`). Factory definitions are not slot
   * seats, so they never enter `ir.slots`: the synthesized `__np.apply` replays the
   * call and the runtime's `factoryFromValue` records name, scope, locale and the
   * default local component table (slot_factory.go).
   *
   * Local Component positions (`SlotFactoryDef.slots`, `:156`) have two source
   * forms:
   *
   *  - the official spec object `{ scope }` (`RuntimeFactorySlots`, `:686-688`,
   *    erased form `StoredFactory.slots`, `:785`) — recorded in
   *    `ir.factories[].slots`, because the replay has no place for it;
   *  - a Component value, this compiler's default-local shorthand, the same table
   *    `useFactorySlot(name, Fallback)` fills — carried by the replay.
   */
  private recordFactory(module: ModuleInfo, call: Node): void {
    const args = callArguments(call);
    if (args.length < 2) {
      throw module.source.error('slots.registerFactory needs (options, Component)', call.span.start);
    }
    const optionsNode = unwrapTs(args[0]!);
    if (optionsNode.type !== 'ObjectExpression') {
      throw module.source.error('slots.registerFactory options must be an object literal with a static name', optionsNode.span.start);
    }
    const entries = this.objectOptionEntries(optionsNode);
    if (entries === undefined) {
      throw module.source.error('slots.registerFactory options need static keys', optionsNode.span.start);
    }
    let name: string | undefined;
    let scope: string | undefined;
    let locale: string | undefined;
    const declaredLocals: Record<string, string> = {};
    const declaredSpecs: Record<string, IrFactorySlotSpec> = {};
    const droppedOptions: string[] = [];
    for (const entry of entries) {
      const value = entry.value;
      switch (entry.name) {
        case 'name':
          name = this.staticStringValue(module, value);
          if (name === undefined) {
            throw module.source.error('slots.registerFactory needs a static `name` (official SlotFactoryMap key)', value.span.start);
          }
          break;
        case 'scope':
          scope = this.staticStringValue(module, value);
          if (scope === undefined || !(SLOT_SCOPES as readonly string[]).includes(scope)) {
            throw module.source.error(`slots.registerFactory scope must be one of ${SLOT_SCOPES.join('|')} (official SlotScope, ui-slots/src/index.ts:104)`, value.span.start);
          }
          break;
        case 'locale':
          locale = this.staticStringValue(module, value);
          if (locale === undefined) {
            throw module.source.error('slots.registerFactory locale must be a static dictionary namespace (official SlotFactoryDef.locale)', value.span.start);
          }
          break;
        case 'slots': {
          // Default local components (`SlotFactoryDef.slots`) or the official
          // per-position spec objects.
          if (value.type !== 'ObjectExpression') {
            throw module.source.error(
              "slots.registerFactory slots must be an object literal { localName: { scope } } "
                + '(official RuntimeFactorySlots, ui-slots/src/index.ts:686-688)',
              value.span.start,
            );
          }
          const locals = this.objectOptionEntries(value);
          if (locals === undefined) {
            throw module.source.error(
              "slots.registerFactory slots need static local position names (a computed key cannot name a "
                + 'SlotFactoryMap local position, official RuntimeFactorySlots, ui-slots/src/index.ts:686-688)',
              value.span.start,
            );
          }
          for (const local of locals) {
            const localNode = unwrapTs(local.value);
            if (localNode.type === 'ObjectExpression') {
              declaredSpecs[local.name] = this.factoryLocalSlotSpec(module, name ?? '<factory>', local.name, localNode);
              continue;
            }
            if (isIdentifier(localNode) || isFunctionNode(localNode)) {
              declaredLocals[local.name] = this.referencedComponentId(module, localNode, local.value.span.start);
              continue;
            }
            throw module.source.error(
              `registerFactory('${name ?? '<factory>'}') local '${local.name}' must be a spec object { scope } or a Component `
                + '(official RuntimeFactorySlots, ui-slots/src/index.ts:686-688; StoredFactory.slots, :785)',
              local.value.span.start,
            );
          }
          break;
        }
        case 'children':
        case 'store':
        case 'inject':
        case 'registrant':
          // The runtime's factoryFromValue records name/scope/locale/slots only;
          // these seats would be dropped, so each one is recorded as a runtime
          // work item instead of disappearing.
          droppedOptions.push(entry.name);
          break;
        default:
          throw module.source.error(
            `slots.registerFactory option '${entry.name}' is not an official factory option (official SlotFactoryDef, ui-slots/src/index.ts:149-157: name, scope, slots, children, store, inject, locale)`,
            value.span.start,
          );
      }
    }
    if (name === undefined) {
      throw module.source.error('slots.registerFactory needs a static `name` (official SlotFactoryMap key)', optionsNode.span.start);
    }
    if (scope === undefined) {
      throw module.source.error(
        "slots.registerFactory needs a static 'scope' (official SlotFactoryDef.scope, ui-slots/src/index.ts:150; RuntimeFactorySlots locals inherit it)",
        optionsNode.span.start,
      );
    }
    const componentNode = unwrapTs(args[1]!);
    // The definition body may read local positions (`useFactorySlot('views',
    // Fallback)`); compiling it under this factory name turns each fallback into
    // the factory's DefaultLocals entry.
    const previousFactory = this.currentFactoryName;
    this.currentFactoryName = name;
    let componentId: string;
    try {
      componentId = this.referencedComponentId(module, componentNode, componentNode.span.start);
    } finally {
      this.currentFactoryName = previousFactory;
    }
    const defaults = this.factoryDefaults.get(name);
    const slots: Record<string, string> = { ...(defaults === undefined ? {} : Object.fromEntries(defaults)), ...declaredLocals };
    const location = module.source.location(call.span.start);
    const file = this.rel(module.file);
    this.factories.push({
      name,
      component: componentId,
      scope,
      ...(locale === undefined ? {} : { locale }),
      ...(Object.keys(slots).length === 0 ? {} : { slots }),
      ...(Object.keys(declaredSpecs).length === 0 ? {} : { slotSpecs: declaredSpecs }),
      file,
      line: location.line,
    });
    if (droppedOptions.length > 0) {
      this.deferredSlotSeats.push({
        feature: `factory-option:${droppedOptions.join('+')}`,
        slot: name,
        component: componentId,
        file: this.rel(module.file),
        line: location.line,
      });
      this.notes.push(
        `${this.rel(module.file)}:${location.line}: registerFactory('${name}') declares ${droppedOptions.join('/')} that the native factory seat does not `
          + 'read yet (factoryFromValue records name/scope/locale/slots); recorded as a runtime work item',
      );
    }
    // A local position's `kind`/`inline`/`inject` are declaration facts of the
    // document; the slotsapi seat this runtime seats a definition in binds the
    // declared scope only (slotsapi.FactoryLocalSlotDef.Scope). Recorded, never
    // silently dropped.
    const declarationOnly = (['kind', 'inline', 'inject'] as const).filter((member) =>
      Object.values(declaredSpecs).some((spec) => spec[member] !== undefined));
    if (declarationOnly.length > 0) {
      const locals = Object.keys(declaredSpecs).join(', ');
      this.deferredSlotSeats.push({
        feature: `factory-local:${declarationOnly.join('+')}`,
        slot: name,
        component: componentId,
        file,
        line: location.line,
      });
      this.notes.push(
        `${file}:${location.line}: registerFactory('${name}') local positions (${locals}) declare ${declarationOnly.join('/')}; `
          + 'the native factory local seat binds the declared scope only (official FactoryLocalSlotDef, ui-slots/src/index.ts:143-146), '
          + 'so the IR carries the rest as declaration facts',
      );
    }
  }

  /**
   * One Factory local Component position spec (`{ scope, kind?, inline?, inject? }`).
   *
   * The official registration form is `{ scope }` (`RuntimeFactorySlots`,
   * `ui-slots/src/index.ts:686-688`; declaration `FactoryLocalSlotDef`, `:143-146`);
   * `kind`/`inline`/`inject` are the remaining `SlotSpec` members (`:165-174`) and
   * are recorded when a declaration states them. A member the native seat cannot
   * place is a compile error here, never a dropped option.
   */
  private factoryLocalSlotSpec(module: ModuleInfo, factory: string, local: string, node: Node): IrFactorySlotSpec {
    const entries = this.objectOptionEntries(node);
    if (entries === undefined) {
      throw module.source.error(
        `registerFactory('${factory}') local '${local}' needs static keys { scope } (official RuntimeFactorySlots, ui-slots/src/index.ts:686-688)`,
        node.span.start,
      );
    }
    let scope: string | undefined;
    let kind: string | undefined;
    let inline = false;
    let inject: string[] | undefined;
    for (const entry of entries) {
      const value = entry.value;
      switch (entry.name) {
        case 'scope':
          scope = this.staticStringValue(module, value);
          if (scope === undefined || !(SLOT_SCOPES as readonly string[]).includes(scope)) {
            throw module.source.error(
              `registerFactory('${factory}') local '${local}' scope must be one of ${SLOT_SCOPES.join('|')} `
                + '(official SlotScope, ui-slots/src/index.ts:104)',
              value.span.start,
            );
          }
          break;
        case 'kind':
          kind = this.staticStringValue(module, value);
          if (kind === undefined || !(SLOT_KINDS as readonly string[]).includes(kind)) {
            throw module.source.error(
              `registerFactory('${factory}') local '${local}' kind must be one of ${SLOT_KINDS.join('|')} `
                + '(official SlotKind, ui-slots/src/index.ts:101)',
              value.span.start,
            );
          }
          break;
        case 'inline':
          if (value.type !== 'BooleanLiteral' || value.value !== true) {
            throw module.source.error(
              `registerFactory('${factory}') local '${local}' inline must be the literal true (official SlotSpec.inline, ui-slots/src/index.ts:169)`,
              value.span.start,
            );
          }
          inline = true;
          break;
        case 'inject': {
          // Slot-level inject face of the declaration: the runtime binds these
          // members on every component of the position.
          const faceNames = this.injectFaceNames(module, value, `${factory}.${local}`, entry.value.span.start);
          if (faceNames !== undefined) inject = faceNames;
          break;
        }
        default:
          throw module.source.error(
            `registerFactory('${factory}') local '${local}' spec key '${entry.name}' is not a local position member; `
              + 'a local position is { scope, kind?, inline?, inject? } (official FactoryLocalSlotDef, ui-slots/src/index.ts:143-146; '
              + 'RuntimeFactorySlots, :686-688)',
            value.span.start,
          );
      }
    }
    if (scope === undefined) {
      throw module.source.error(
        `registerFactory('${factory}') local '${local}' needs a scope of ${SLOT_SCOPES.join('|')} `
          + '(official RuntimeFactorySlots, ui-slots/src/index.ts:686-688)',
        node.span.start,
      );
    }
    return {
      scope: scope as SlotScope,
      ...(kind === undefined ? {} : { kind: kind as SlotKind }),
      ...(inline ? { inline: true } : {}),
      ...(inject === undefined ? {} : { inject }),
    };
  }

  /**
   * `const Views = useFactorySlot('views', FallbackComponent)` — a component
   * position filled by the enclosing Component Factory (official
   * `useFactorySlot`, `ui-slots/src/index.ts:508-512`). The IR renders it as a
   * `factory:<local>` slot node; the runtime resolves the caller's selection or
   * the definition's default (slot_factory.go renderFactoryLocal).
   *
   * The official second argument is the definition's default component. The
   * runtime cannot render it from the body, so it is compiled once and becomes
   * the factory's DefaultLocals entry (`registerFactory({slots: {local: id}})`),
   * which is exactly the upstream default-local semantics.
   */
  private factoryLocalCallOf(env: ComponentEnv, call: Node): { local: string; fallback: Node | null } | undefined {
    const callee = unwrapTs(call.callee as Node);
    let isCall = false;
    if (isIdentifier(callee) && callee.value === 'useFactorySlot') {
      isCall = env.propsNames.get(callee.value) === 'useFactorySlot';
    } else if (callee.type === 'MemberExpression' && propertyName(callee) === 'useFactorySlot') {
      const object = unwrapTs(callee.object as Node);
      isCall = isIdentifier(object) && this.isPropsObject(env, object);
    }
    if (!isCall) return undefined;
    const args = callArguments(call);
    const nameNode = args[0] === undefined ? undefined : unwrapTs(args[0]!);
    if (nameNode === undefined || nameNode.type !== 'StringLiteral' || typeof nameNode.value !== 'string') {
      throw env.module.source.error(
        "useFactorySlot needs a static local position name (`useFactorySlot('views')`, official PropsRenderFactories.useFactorySlot, ui-slots/src/index.ts:508-512)",
        (nameNode ?? call).span.start,
      );
    }
    const fallback = args[1] === undefined ? undefined : unwrapTs(args[1]!);
    if (fallback !== undefined && (fallback.type === 'NullLiteral' || (isIdentifier(fallback) && fallback.value === 'undefined'))) {
      return { local: String(nameNode.value), fallback: null };
    }
    return { local: String(nameNode.value), fallback: fallback ?? null };
  }

  /**
   * The store seat props share (`PropsStore`, packages/client/store/src/contract.ts:134-135):
   *
   * - `props.useStore(selector)` -> `ctx.props.useStore("<logic id>")`; the
   *   selector logic function reads the current snapshot as `ctx.props.state`
   *   (same value as `ctx.props.snapshot`) and returns the selected value, as
   *   the runtime's storeSelect does.
   * - `props.actions.<verb>(args…)` -> `ctx.props.actions.<verb>(args…)`; the
   *   verb's logic function is declared by `ctx.defineStore` in apply and reads
   *   the draft as `ctx.props.draft` and the call arguments as
   *   `ctx.props.params` (`runStoreAction`).
   *
   * The seat is only added to a component whose registration declares `store:`,
   * so a component without one fails instead of reading an undefined seat.
   */
  private storeSeatCallOf(env: ComponentEnv, call: Node, args: Node[]): string | undefined {
    const callee = unwrapTs(call.callee as Node);
    if (callee.type === 'MemberExpression') {
      const object = unwrapTs(callee.object as Node);
      if (this.isActionsObject(env, object)) {
        if (env.storeSeat !== true) this.noteUnseatedStoreCall(env, call, 'props.actions');
        const verb = propertyName(callee);
        if (verb === undefined) throw env.module.source.error('props.actions needs a static action name', callee.span.start);
        return `ctx.props.actions.${verb}(${args.map((arg) => this.lowerExpr(env, arg)).join(', ')})`;
      }
    }
    let isSelect = false;
    if (isIdentifier(callee) && callee.value === 'useStore') {
      isSelect = env.propsNames.get('useStore') === 'useStore';
    } else if (callee.type === 'MemberExpression' && propertyName(callee) === 'useStore') {
      const object = unwrapTs(callee.object as Node);
      isSelect = isIdentifier(object) && this.isPropsObject(env, object);
    }
    if (!isSelect) return undefined;
    if (env.storeSeat !== true) this.noteUnseatedStoreCall(env, call, 'props.useStore');
    if (args.length === 0) return 'ctx.props.useStore()';
    const selectorId = this.addStoreSelector(env.module, unwrapTs(args[0]!), call.span.start, env);
    return `ctx.props.useStore(${JSON.stringify(selectorId)})`;
  }

  /**
   * A store read in a component whose own registration declares no `store:`:
   * the package may seat another component (a parent hands the slot props down)
   * or the seat may arrive through a props spread at run time. The call stays,
   * and the gap is recorded so np-runtime reports a missing seat instead of the
   * compiler guessing at one component out of a subtree.
   */
  private noteUnseatedStoreCall(env: ComponentEnv, call: Node, what: string): void {
    const line = this.lineOf(env.module, call.span.start);
    // A later registration may compile the same component with a seat (the
    // package seats the wrapper, not every component in its subtree), so the
    // contract is checked once every registration is known.
    this.unseatedStoreCalls.push({ component: env.compId, file: this.rel(env.module.file), line, what });
    this.deferredSlotSeats.push({
      feature: 'store-seat',
      slot: '',
      component: env.compId,
      file: this.rel(env.module.file),
      line,
    });
    this.notes.push(
      `${this.rel(env.module.file)}:${line}: ${what} is read without a declared store seat `
        + '(the seat comes from the registration that mounts the component, or from a props spread); np-runtime must report a missing seat',
    );
  }

  /** `actions` / `props.actions`: the store write face of the component props. */
  private isActionsObject(env: ComponentEnv, node: Node): boolean {
    const value = unwrapTs(node);
    if (isIdentifier(value)) return env.propsNames.get(value.value) === 'actions';
    if (value.type === 'MemberExpression' && propertyName(value) === 'actions') {
      const object = unwrapTs(value.object as Node);
      return isIdentifier(object) && this.isPropsObject(env, object);
    }
    return false;
  }

  /**
   * Lower a `useStore` selector to a logic expression id. The runtime calls the
   * function with the snapshot under `ctx.props.state` (store_seat.go
   * storeSelect), so the selector's first parameter is bound to that value.
   */
  private addStoreSelector(module: ModuleInfo, selector: Node, at: number, callerEnv?: ComponentEnv): string {
    let fn: Node | undefined;
    let fnModule = module;
    if (isFunctionNode(selector)) {
      fn = selector;
    } else if (isIdentifier(selector)) {
      const resolved = this.resolveLocalFunction(module, selector.value);
      if (resolved !== undefined) {
        const node = unwrapTs(resolved.node);
        if (isFunctionNode(node)) {
          fn = node;
          fnModule = resolved.module;
        } else if (node.type === 'VariableDeclaration') {
          const init = ((node.declarations as Node[] | undefined) ?? [])[0]?.init;
          if (isNode(init)) {
            const value = unwrapTs(init);
            if (isFunctionNode(value)) fn = value;
          }
        }
      }
    }
    if (fn === undefined) {
      throw module.source.error(
        'a useStore selector must be a function (`useStore((state) => state.open)`) or a package-local/imported function; '
          + 'the runtime calls it by logic function id (official PropsStore.useStore, packages/client/store/src/contract.ts:134-135)',
        at,
      );
    }
    // The selector runs against the same component ctx, so its body may read
    // the component's props (a sessionId) as well as the snapshot.
    const env = callerEnv === undefined
      ? this.moduleEnv(fnModule)
      : { ...callerEnv, module: fnModule, inHandler: true, effect: false, closureReads: true };
    const params = functionParams(fn);
    const first = params[0] === undefined ? undefined : unwrapTs(params[0]!);
    if (first !== undefined && isIdentifier(first)) {
      // The snapshot the runtime hands the selector.
      env.paramBindings.set(first.value, 'ctx.props.state');
    }
    const body = fn.body as Node | undefined;
    if (!isNode(body)) throw module.source.error('a useStore selector needs a body', at);
    let code: string;
    if (body.type === 'BlockStatement') {
      const statements = (body.stmts as Node[] | undefined) ?? [];
      const last = statements[statements.length - 1];
      if (statements.length !== 1 || last?.type !== 'ReturnStatement' || !isNode(last.argument)) {
        throw module.source.error(
          'a useStore selector must be a single expression or one `return …` (selectors are pure snapshot reads)',
          at,
        );
      }
      code = this.lowerExpr(env, last.argument as Node);
    } else {
      code = this.lowerExpr(env, body);
    }
    return this.addExpr(code);
  }

  /** `props.useShellCard(sel)` / destructured `useUpload(sel)` 闂?hook name + selector. */
  private injectedHookOf(env: ComponentEnv, call: Node): { name: string; selector: Node | null; args: Node[]; at: number } | undefined {
    const callee = unwrapTs(call.callee as Node);
    let localName: string | undefined;
    if (isIdentifier(callee)) {
      localName = callee.value;
      if (!/^use[A-Z]/.test(localName)) return undefined;
      const supplied = env.propsNames.get(localName) ?? (localName === 'props' ? undefined : undefined);
      if (supplied === undefined) return undefined;
    } else if (callee.type === 'MemberExpression') {
      const object = unwrapTs(callee.object as Node);
      const method = propertyName(callee);
      if (!isIdentifier(object) || method === undefined) return undefined;
      const objectIsProps = this.isPropsObject(env, object)
        || (isIdentifier(object) && (env.codeLocals.get(this.keyOf(env, object.value))?.startsWith('ctx.props') ?? false));
      if (!objectIsProps || !/^use[A-Z]/.test(method)) return undefined;
      localName = method;
    }
    if (localName === undefined) return undefined;
    if (localName === 'useFactorySlot') {
      // The supported form (`const X = useFactorySlot('name')`) is lowered by
      // factoryLocalCallOf before this point; any other call has no component
      // position to render into.
      throw env.module.source.error(
        "props.useFactorySlot(...) is only lowered as `const X = useFactorySlot('local')` (a JSX component position, official ui-slots/src/index.ts:508-512)",
        call.span.start,
      );
    }
    if (localName === 'useStore' || localName === 'actions') {
      // The store seat is handled by storeSeatCallOf in lowerCall: it needs the
      // registration's `store:` seat and lowers the selector to a logic id. This
      // fallthrough keeps `const open = props.useStore(sel)` on the normal local
      // binding path instead of lowering it as an inject-face hook.
      return undefined;
    }
    const hookName = localName.charAt(3).toLowerCase() + localName.slice(4);
    const args = callArguments(call);
    const selector = args.length > 0 ? unwrapTs(args[0]!) : null;
    return { name: hookName, selector, args: args.map(unwrapTs), at: call.span.start };
  }

  /**
   * Lower an inject-face hook to an owner-data accessor. The snapshot lives in
   * `ctx.props.__hooks.<name>`; a selector function is inlined over it, and a
   * non-function selector (`useProjection('plan')`, `useRemoteAccess('session/create')`)
   * is used as a key into the same snapshot map.
   */
  private lowerInjectedHook(env: ComponentEnv, name: string, selector: Node | null, at: number, target: Node, args: Node[]): void {
    const code = this.injectedHookCode(env, name, selector, at, args);
    const pattern = unwrapTs(target);
    if (isIdentifier(pattern)) {
      env.codeLocals.set(this.keyOf(env, pattern.value), code);
      return;
    }
    if (pattern.type === 'ObjectPattern') {
      for (const property of (pattern.properties as Node[] | undefined) ?? []) {
        if (property.type === 'AssignmentPatternProperty') {
          const key = property.key;
          const field = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
          if (field === undefined) throw env.module.source.error('destructured hook fields need static names', (property.span?.start ?? 0));
          env.codeLocals.set(this.keyOf(env, field), `(${code})[${JSON.stringify(field)}]`);
          continue;
        }
        if (property.type === 'KeyValuePatternProperty') {
          const key = property.key;
          const field = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
          const local = unwrapTs(property.value as Node);
          if (field === undefined || !isIdentifier(local)) throw env.module.source.error('destructuring supports {name} / {name: local} #2', (property.span?.start ?? 0));
          env.codeLocals.set(this.keyOf(env, local.value), `(${code})[${JSON.stringify(field)}]`);
          continue;
        }
        throw env.module.source.error('unsupported destructuring pattern for an injected hook', (property.span?.start ?? 0));
      }
      return;
    }
    throw env.module.source.error('an injected hook must bind to an identifier or an object pattern', pattern.span.start);
  }

  /** Code for the snapshot of an inject-face hook, with its selector applied. */
  private injectedHookCode(env: ComponentEnv, name: string, selector: Node | null, at: number, args: Node[]): string {
    let legacy = this.legacyInjectedHookCode(env, name, selector, at);
    if (args.length > 1 && args[0] !== undefined && !isFunctionNode(args[0])) {
      const second = this.lowerExpr(env, args[1]!);
      legacy = '(typeof (' + second + ') === "function" ? (' + second + ')(' + legacy + ') : typeof (' + second + ') === "string" ? ((' + legacy + ') || {})[' + second + '] : (' + legacy + '))';
    }
    const prop = JSON.stringify('use' + name.charAt(0).toUpperCase() + name.slice(1));
    const argumentsCode = args.map(argument => this.lowerExpr(env, argument)).join(', ');
    return '(typeof ctx.props[' + prop + '] === "function" ? ctx.props[' + prop + '](' + argumentsCode + ') : (' + legacy + '))';
  }

  private legacyInjectedHookCode(env: ComponentEnv, name: string, selector: Node | null, at: number): string {

    const location = env.module.source.location(at);
    const snapshot = `(ctx.props.__hooks && ctx.props.__hooks.${name})`;
    let code = snapshot;
    let selectorText = '';
    let form = 'none';
    if (selector !== null) {
      selectorText = this.patternText(env.module, selector);
      if (isFunctionNode(selector)) {
        form = 'selector-function';
        const params = functionParams(selector);
        const bindings = new Map(env.paramBindings);
        if (params[0] !== undefined) bindings.set(this.bindingName(unwrapTs(params[0])), `(${snapshot} || {})`);
        const scoped: ComponentEnv = { ...env, paramBindings: bindings, inHandler: true, effect: false, jsLocals: new Set(env.jsLocals) };
        const body = functionExpressionBody(selector);
        if (body !== null) {
          code = this.lowerExpr(scoped, body);
        } else {
          // A block-bodied selector (`useChat(snapshot => { for (...) {...} })`).
          const selectorBody = selector.body as Node | undefined;
          if (!isNode(selectorBody) || selectorBody.type !== 'BlockStatement') {
            throw env.module.source.error(`injected hook '${name}' selector must be a function`, selector.span.start);
          }
          const statements = (selectorBody.stmts as Node[] | undefined) ?? [];
          const paramName = params[0] === undefined ? '__sel' : this.bindingName(unwrapTs(params[0]));
          const inner = { ...scoped, paramBindings: new Map(bindings) };
          inner.paramBindings.set(paramName, '__sel');
          const lowered = this.lowerStatements(inner, statements, `selector of ${name}`);
          code = `(function (__sel) {\n${indent(lowered)}\n})(${snapshot})`;
        }
      } else {
        form = `key:${selector.type}`;
        code = `((${snapshot}) || {})[${this.lowerExpr(env, selector)}]`;
      }
    }
    this.deferredInjectHooks.push({
      name,
      selector: selectorText,
      form,
      file: this.rel(env.module.file),
      line: location.line,
    });
    this.notes.push(
      `${this.rel(env.module.file)}:${location.line}: inject-face hook '${name}' lowered to ctx.props.__hooks.${name} (${form}; runtime binding deferred)`,
    );
    return code;
  }

  /**
   * The dotted name of an owner callback reached through `props`: `props.save`
   * 闂?`save`, `props.edit` 闂?`edit`, destructured `save` 闂?`save`.
   */
  private ownerCallbackOf(env: ComponentEnv, callee: Node): string | undefined {
    if (isIdentifier(callee)) {
      const prop = env.propsNames.get(callee.value);
      if (prop !== undefined && !/^use[A-Z]/.test(callee.value)) return prop;
      return undefined;
    }
    if (callee.type !== 'MemberExpression') return undefined;
    const object = unwrapTs(callee.object as Node);
    const method = propertyName(callee);
    if (method === undefined) return undefined;
    if (isIdentifier(object) && (object.value === env.propsParam || env.propsNames.get(object.value) === 'props')) {
      return method === 't' ? undefined : method;
    }
    return undefined;
  }

  /** Invoke the actual owner callback; preserve the legacy host bridge for undeclared owners. */
  private hostCallCode(env: ComponentEnv, prop: string, args: Node[], at: number): string {
    const direct = 'ctx.props[' + JSON.stringify(prop) + ']';
    const params = args.map(argument => this.lowerExpr(env, argument)).join(', ');
    const fallback = this.declaredOwnerCallbacks.has(prop) ? '(function(){throw new Error(' + JSON.stringify('declared owner callback is unavailable: ' + prop) + ')})()' : this.hostCallMethod(env, 'props.' + prop, args, at);
    return '(typeof ' + direct + ' === "function" ? ' + direct + '(' + params + ') : ' + fallback + ')';
  }

  /** A call to an owner-provided callback: `props.<name>` or `props.actions.<name>`. */
  private hostCallMethod(env: ComponentEnv, method: string, args: Node[], at: number): string {
    const location = env.module.source.location(at);
    const last = method.slice(method.lastIndexOf('.') + 1);
    if (method === 'props.actions' || method.startsWith('props.actions.')) {
      if (env.storeSeat === true) {
        throw env.module.source.error(
          `'${method}' is the official slot store actions seat (PropsStore.actions, packages/client/store/src/contract.ts:134-135); it has no native `
            + 'component binding yet, so it must not be bridged as an owner callback — np-runtime has to create the store instance and expose ctx.actions',
          at,
        );
      }
    }
    if (last === 'renderSlotChain' || last === 'renderFactorySlot' || last === 'renderSlot' || last === 'children') {
      throw env.module.source.error(
        `${method}() produces ReactNode content; only a direct call in a render position is lowered (renderSlot / renderSlotChain(fallback) / `
          + `renderFactorySlot(slots,fallback) become slot nodes) — assign it to a JSX component position or wrap it in a render position first`,
        at,
      );
    }
    this.deferredHostCalls.push({
      method,
      file: this.rel(env.module.file),
      line: location.line,
    });
    const payload = `JSON.stringify([${args.map((argument) => this.lowerExpr(env, argument)).join(', ')}])`;
    return `(function () { var __r = ctx.hostCall(${JSON.stringify(method)}, ${payload}); try { return JSON.parse(__r); } catch (__e) { return __r; } })()`;
  }

  /**
   * The dotted owner path of a value reached through props:
   * `props.actions.setTab`, `props.save`, `actions.setTab` (destructured bag).
   */
  private ownerPathOf(env: ComponentEnv, node: Node): string | undefined {
    const value = unwrapTs(node);
    if (isIdentifier(value)) {
      if (value.value === env.propsParam) return 'props';
      if (env.propsNames.get(value.value) === 'props') return 'props';
      const propName = env.propsNames.get(value.value);
      if (propName !== undefined && !/^use[A-Z]/.test(value.value)) return `props.${propName}`;
      if (env.propsAliases.has(value.value)) return 'props';
      return undefined;
    }
    if (value.type === 'MemberExpression') {
      const objectPath = this.ownerPathOf(env, value.object as Node);
      if (objectPath === undefined) return undefined;
      const name = propertyName(value);
      return name === undefined ? undefined : `${objectPath}.${name}`;
    }
    return undefined;
  }


  private nextSlot(env: ComponentEnv): number {
    return env.slotCount++;
  }

  /** Cache a function in the component owner; dependency comparison follows Object.is. */
  private cacheFunction(env: ComponentEnv, code: string, deps: string): { slot: number; value: string } {
    const slot = this.nextSlot(env);
    env.hooks.push({ kind: 'ref', slot, init: {} });
    (env.renderEffects ??= []).push(`(function () {
  var previous = ctx.state(${slot}).current;
  var deps = ${deps};
  var same = previous && deps !== undefined && previous.deps !== undefined && deps.length === previous.deps.length;
  if (same) {
    for (var i = 0; i < deps.length; i++) {
      var a = deps[i], b = previous.deps[i];
      if (!(a === b ? (a !== 0 || 1 / a === 1 / b) : (a !== a && b !== b))) { same = false; break; }
    }
  }
  if (!same) ctx.setState(${slot}, { current: { deps: deps, callback: ${code} } });
})()`);
    return { slot, value: `ctx.state(${slot}).current.callback` };
  }

  /** Component-body `let` binding: a render-local cell (reset each render by the runtime). */
  private allocateLetSlot(env: ComponentEnv, init: Node | undefined): { slot: number; initCode?: string } {
    const slot = this.nextSlot(env);
    let initial: IrPropValue = null;
    let initCode: string | undefined;
    if (init !== undefined) {
      const value = unwrapTs(init);
      if (isLiteralNode(value)) initial = literalToProp(value);
      else initCode = this.lowerExpr(env, value);
    }
    env.hooks.push({ kind: 'local', slot, init: initial });
    return { slot, ...(initCode === undefined ? {} : { initCode }) };
  }

  private lowerHook(env: ComponentEnv, hookName: string, target: Node, call: Node): void {
    const args = callArguments(call);
    const at = call.span.start;
    const module = env.module;
    switch (hookName) {
      case 'useState': {
        const slot = this.nextSlot(env);
        let initial: IrPropValue = null;
        let initExpr: string | undefined;
        if (args.length > 0) {
          const init = unwrapTs(args[0]!);
          if (isLiteralNode(init)) {
            initial = literalToProp(init);
          } else if (isFunctionNode(init)) {
            // A lazy initializer runs once when the instance is created.
            const body = functionExpressionBody(init);
            if (body === null) throw module.source.error('useState lazy initializer must be a single expression', init.span.start);
            initExpr = this.addExpr(this.lowerExpr(env, body));
          } else {
            initExpr = this.addExpr(this.lowerExpr(env, init));
          }
        }
        const location = module.source.location(at);
        const pattern = unwrapTs(target);
        if (pattern.type === 'ArrayPattern') {
          const elements = (pattern.elements as (Node | null | undefined)[] | undefined) ?? [];
          const valueName = elements[0];
          const setterName = elements[1];
          if (isNode(valueName)) env.states.set(this.keyOf(env, this.bindingName(valueName)), { slot });
          if (isNode(setterName)) env.setters.set(this.keyOf(env, this.bindingName(setterName)), { slot });
          if (!isNode(valueName)) {
            throw module.source.error('useState must destructure [value, setValue]', pattern.span.start);
          }
          if (!isNode(setterName)) {
            this.notes.push(
              `${this.rel(module.file)}:${module.source.location(at).line}: useState binds the value only (no setter in the pattern)`,
            );
          }
        } else if (isIdentifier(pattern)) {
          env.states.set(this.keyOf(env, pattern.value), { slot });
          this.notes.push(`${this.rel(module.file)}:${location.line}: useState value without a setter (state is read-only in this component)`);
        } else {
          throw module.source.error('useState must destructure [value, setValue]', pattern.span.start);
        }
        env.hooks.push({
          kind: 'state',
          slot,
          init: initial,
          ...(initExpr === undefined ? {} : { initExpr }),
        });
        const setter = [...env.setters.values()].find(value => value.slot === slot);
        if (setter !== undefined) {
          setter.callbackSlot = this.cacheFunction(env, `function (__value) { return ctx.setState(${slot}, __value); }`, '[]').slot;
        }
        if (initExpr !== undefined) {
          this.deferredStateInits.push({
            component: env.compId,
            slot,
            expr: initExpr,
            file: this.rel(module.file),
            line: location.line,
          });
          this.notes.push(
            `${this.rel(module.file)}:${location.line}: useState init is not a JSON literal; IR carries initExpr ${initExpr} (runtime evaluates it at instance init)`,
          );
        }
        return;
      }
      case 'useRef': {
        const slot = this.nextSlot(env);
        const pattern = this.bindingName(unwrapTs(target));
        // A ref is a state slot holding `{ current }`; the runtime gives ref
        // slots an empty object when no initial value is provided.
        let init: IrPropsValue = {};
        if (args.length > 0) {
          const initNode = unwrapTs(args[0]!);
          if (isLiteralNode(initNode)) init = { current: literalToProp(initNode) };
          else {
            this.notes.push(
              `${this.rel(module.file)}:${module.source.location(at).line}: useRef initial value is not a literal; the ref starts as {}`,
            );
          }
        }
        env.refs.set(this.keyOf(env, pattern), { slot });
        env.hooks.push({ kind: 'ref', slot, init });
        return;
      }
      case 'useMemo': {
        const slot = this.nextSlot(env);
        const fn = args.length > 0 ? unwrapTs(args[0]!) : undefined;
        if (fn === undefined || !isFunctionNode(fn)) throw module.source.error('useMemo needs an inline function', at);
        const body = functionExpressionBody(fn);
        const name = this.keyOf(env, this.bindingName(unwrapTs(target)));
        if (body === null) {
          // Block body: inline the whole IIFE (no cache, same as expression bodies).
          env.codeLocals.set(name, this.inlineLocalFunction(env, fn, [], at));
          env.hooks.push({ kind: 'memo', slot });
          return;
        }
        env.memos.set(name, { slot, body, at });
        env.hooks.push({ kind: 'memo', slot });
        return;
      }
      case 'useCallback': {
        const fn = args.length > 0 ? unwrapTs(args[0]!) : undefined;
        if (fn === undefined || !isFunctionNode(fn)) throw module.source.error('useCallback needs an inline function', at);
        const depsArg = args.length > 1 ? unwrapTs(args[1]!) : undefined;
        if (depsArg !== undefined && depsArg.type !== 'ArrayExpression') throw module.source.error('useCallback dependencies must be an array literal', depsArg.span.start);
        const deps = depsArg === undefined ? 'undefined' : `[${arrayElements(depsArg).map(dep => dep === undefined ? 'undefined' : this.lowerExpr(env, dep)).join(', ')}]`;
        const name = this.bindingName(unwrapTs(target));
        const cached = this.cacheFunction(env, this.lowerFunctionValue(env, fn), deps);
        env.codeLocals.set(this.keyOf(env, name), cached.value);
        this.notes.push(`${this.rel(module.file)}:${module.source.location(at).line}: useCallback '${name}' memoized in owner ref slot ${cached.slot}`);
        return;
      }
      case 'useId': {
        // Stable per component: two instances share the id, which is enough for
        // the label/aria wiring official plugins build with it.
        const id = `np-${env.compId}-${++this.idCounter}`;
        const pattern = unwrapTs(target);
        if (!isIdentifier(pattern)) throw module.source.error('useId must bind a single identifier', pattern.span.start);
        env.codeLocals.set(this.keyOf(env, pattern.value), JSON.stringify(id));
        this.notes.push(`${this.rel(module.file)}:${module.source.location(at).line}: useId lowered to the constant '${id}'`);
        return;
      }
      case 'useSyncExternalStore': {
        // The native runtime re-renders the whole tree after every host event,
        // so the snapshot is read directly; the subscription is not modelled.
        const snapshotFn = args.length > 1 ? unwrapTs(args[1]!) : undefined;
        if (snapshotFn === undefined || !isFunctionNode(snapshotFn)) {
          throw module.source.error('useSyncExternalStore needs a getSnapshot function as its second argument', at);
        }
        const body = functionExpressionBody(snapshotFn);
        if (body === null) throw module.source.error('useSyncExternalStore getSnapshot must be a single expression', snapshotFn.span.start);
        const pattern = unwrapTs(target);
        if (!isIdentifier(pattern)) throw module.source.error('useSyncExternalStore must bind a single identifier', pattern.span.start);
        env.codeLocals.set(this.keyOf(env, pattern.value), this.lowerExpr(env, body));
        this.notes.push(
          `${this.rel(module.file)}:${module.source.location(at).line}: useSyncExternalStore lowered to getSnapshot() (no subscription; host events re-render)`,
        );
        return;
      }
      case 'useContext': {
        const slot = this.nextSlot(env);
        const arg = args.length > 0 ? unwrapTs(args[0]!) : undefined;
        const name = arg !== undefined && isIdentifier(arg) ? arg.value : undefined;
        if (name === undefined) throw module.source.error('useContext needs an identifier context constant', at);
        env.contexts.set(this.keyOf(env, this.bindingName(unwrapTs(target))), { slot, name });
        env.hooks.push({ kind: 'context', slot, name });
        throw module.source.error(`useContext('${name}') is lowered to a hook slot but the native runtime has no React context to read`, at);
      }
      case 'useEffect':
      case 'useLayoutEffect': {
        const slot = this.nextSlot(env);
        if (hookName === 'useLayoutEffect') {
          this.notes.push(`${this.rel(module.file)}:${module.source.location(at).line}: useLayoutEffect lowered as useEffect`);
        }
        const fn = args.length > 0 ? unwrapTs(args[0]!) : undefined;
        if (fn === undefined || !isFunctionNode(fn)) throw module.source.error(`${hookName} needs an inline function`, at);
        const body = fn.body as Node | undefined;
        if (!isNode(body)) throw module.source.error(`${hookName} callback needs a body`, fn.span.start);
        let runId: string;
        if (body.type === 'BlockStatement') {
          runId = this.compileHandler(env, body, null, `effect ${env.name}`);
        } else {
          // Concise arrow: the returned function is the cleanup.
          const code = this.lowerExpr({ ...env, inHandler: true, jsLocals: new Set(env.jsLocals) }, body);
          runId = this.addHandler(
            `function (ctx, ev, evt2) {\n  ${HANDLER_PROLOGUE}\n  var __cleanup = ${code};\n`
              + `  if (typeof __cleanup === 'function' && ctx.onCleanup) { ctx.onCleanup(__cleanup); }\n  return __cleanup;\n}`,
          );
        }
        const depsArg = args.length > 1 ? unwrapTs(args[1]!) : undefined;
        if (depsArg !== undefined && depsArg.type !== 'ArrayExpression') throw module.source.error(`${hookName} dependencies must be an array literal`, depsArg.span.start);
        const deps = depsArg === undefined ? 'undefined' : `[${arrayElements(depsArg).map(dep => dep === undefined ? 'undefined' : this.lowerExpr(env, dep)).join(', ')}]`;
        env.hooks.push({ kind: 'effect', slot, depsExpr: this.addExpr(deps), run: runId });
        return;
      }
      default:
        this.unsupportedHooks.add(hookName);
        throw module.source.error(`hook '${hookName}' is not supported`, at);
    }
  }

  private bindingName(pattern: Node): string {
    const value = unwrapTs(pattern);
    if (!isIdentifier(value)) throw new CompileError('expected an identifier binding');
    return value.value;
  }

  // --------------------------------------------------------- custom hooks

  /** True when a value is (or branches to) JSX. */
  private returnsJsxValue(node: Node | null | undefined): boolean {
    if (node === null || node === undefined) return false;
    const value = unwrapTs(node);
    switch (value.type) {
      case 'JSXElement':
      case 'JSXFragment':
        return true;
      case 'ConditionalExpression':
        return this.returnsJsxValue(value.consequent as Node) || this.returnsJsxValue(value.alternate as Node);
      case 'LogicalExpression':
        return this.returnsJsxValue(value.right as Node);
      default:
        return false;
    }
  }

  private functionReturnsJsx(fn: Node): boolean {
    const body = fn.body as Node | undefined;
    if (!isNode(body)) return false;
    if (body.type !== 'BlockStatement') return this.returnsJsxValue(body);
    let found = false;
    walk(body, (node) => {
      if (node.type === 'ReturnStatement' && this.returnsJsxValue(node.argument as Node | undefined)) found = true;
    });
    return found;
  }

  /** A local function *value* (`const Row = (x) => <div/>`) used as a JSX element. */
  private resolveLocalRenderHelper(env: ComponentEnv, name: string): { module: ModuleInfo; name: string; node: Node } | undefined {
    const local = env.locals.get(this.keyOf(env, name));
    if (local === undefined) return undefined;
    const init = unwrapTs(local.init);
    if (isFunctionNode(init) && this.functionReturnsJsx(init)) return { module: env.module, name, node: init };
    return undefined;
  }

  /** A local / module function that returns JSX and can be inlined as a render helper. */
  private resolveRenderFunction(env: ComponentEnv, name: string): { module: ModuleInfo; name: string; node: Node } | undefined {
    const local = env.locals.get(this.keyOf(env, name));
    if (local !== undefined) {
      const init = unwrapTs(local.init);
      if (isFunctionNode(init) && this.functionReturnsJsx(init)) return { module: env.module, name, node: init };
    }
    const declaration = env.module.declarations.get(name) ?? env.module.exports.get(name);
    if (declaration !== undefined && declaration.kind === 'function' && this.functionReturnsJsx(declaration.node)) {
      return { module: env.module, name, node: declaration.node };
    }
    const binding = this.importBinding(env.module, name);
    if (binding !== undefined) {
      const target = this.resolveValueModule(env.module, binding);
      if (target !== undefined) {
        const resolved = this.resolveExported(target, binding.imported);
        if (resolved !== undefined && resolved.entry.kind === 'function' && this.functionReturnsJsx(resolved.entry.node)) {
          return { module: resolved.module, name: binding.imported, node: resolved.entry.node };
        }
      }
    }
    return undefined;
  }

  /** Bind every name of a parameter pattern to a lowered code fragment. */
  private bindPatternToCode(env: ComponentEnv, pattern: Node, code: string, bindings: Map<string, string>): void {
    const value = unwrapTs(pattern);
    if (isIdentifier(value)) {
      bindings.set(value.value, code);
      return;
    }
    if (value.type === 'AssignmentPattern') {
      const left = value.left as Node | undefined;
      if (isNode(left)) this.bindPatternToCode(env, left, code, bindings);
      return;
    }
    if (value.type === 'ObjectPattern') {
      for (const property of (value.properties as Node[] | undefined) ?? []) {
        if (property.type === 'RestElement') {
          const argument = unwrapTs(property.argument as Node);
          if (isIdentifier(argument)) { bindings.set(argument.value, code); continue; }
          throw env.module.source.error('object rest needs an identifier binding', (property.span?.start ?? 0));
        }
        if (property.type === 'AssignmentPatternProperty') {
          const key = property.key;
          const field = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
          if (field === undefined) throw env.module.source.error('destructured parameters need static keys', (property.span?.start ?? 0));
          bindings.set(field, `(${code})[${JSON.stringify(field)}]`);
          continue;
        }
        if (property.type === 'KeyValuePatternProperty') {
          const key = property.key;
          const field = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
          const local = unwrapTs(property.value as Node);
          if (field === undefined || !isIdentifier(local)) throw env.module.source.error('destructuring supports {name} / {name: local} #3', (property.span?.start ?? 0));
          bindings.set(local.value, `(${code})[${JSON.stringify(field)}]`);
          continue;
        }
        throw env.module.source.error('unsupported parameter destructuring pattern', (property.span?.start ?? 0));
      }
      return;
    }
    if (value.type === 'ArrayPattern') {
      const elements = (value.elements as (Node | null | undefined)[] | undefined) ?? [];
      elements.forEach((element, index) => {
        if (!isNode(element)) return;
        this.bindPatternToCode(env, element, `(${code})[${index}]`, bindings);
      });
      return;
    }
    throw env.module.source.error(`parameter pattern '${value.type}' is not lowered`, value.span.start);
  }

  /** Bindings for one inlined render-helper call: parameter name -> lowered code. */
  private parameterBindings(env: ComponentEnv, fn: Node, codes: string[], at: number): Map<string, string> {
    const params = functionParams(fn);
    const bindings = new Map(env.paramBindings);
    params.forEach((param, index) => {
      this.bindPatternToCode(env, param, codes[index] ?? 'undefined', bindings);
    });
    void at;
    return bindings;
  }

  /** Compile an inlined render helper (its body must return JSX or a value per branch). */
  private compileFunctionRender(env: ComponentEnv, helper: { module: ModuleInfo; node: Node }, bindings: Map<string, string>, at: number): string {
    const guardKey = `${helper.module.file}#${helper.node.span.start}`;
    if (this.inlineRenderStack.has(guardKey)) {
      throw helper.module.source.error('render helper recurses into itself; recursive render helpers are not lowered in v0', at);
    }
    this.inlineRenderStack.add(guardKey);
    try {
      return this.compileFunctionRenderBody(env, helper, bindings, at);
    } finally {
      this.inlineRenderStack.delete(guardKey);
    }
  }

  private compileFunctionRenderBody(env: ComponentEnv, helper: { module: ModuleInfo; node: Node }, bindings: Map<string, string>, at: number): string {
    const scoped: ComponentEnv = {
      ...env,
      module: helper.module,
      paramBindings: bindings,
      inHandler: true,
      jsLocals: new Set(env.jsLocals),
      alias: env.alias,
    };
    const body = helper.node.body as Node | undefined;
    if (!isNode(body)) throw env.module.source.error('inlined render helper needs a body', at);
    if (body.type !== 'BlockStatement') return this.compileRenderValue(scoped, unwrapTs(body));
    let root: string | null = null;
    for (const statement of (body.stmts as Node[] | undefined) ?? []) {
      if (statement.type === 'VariableDeclaration') {
        this.bindHookOrLocal(scoped, statement);
        continue;
      }
      if (statement.type === 'ReturnStatement') {
        const argument = statement.argument;
        root = isNode(argument) ? this.compileRenderValue(scoped, unwrapTs(argument)) : this.addText('');
        continue;
      }
      if (statement.type === 'EmptyStatement' || statement.type === 'TsTypeAliasDeclaration') continue;
      throw helper.module.source.error(
        `inlined render helper statement '${statement.type}' is not supported (only const bindings and return)`,
        statement.span.start,
      );
    }
    if (root === null) throw helper.module.source.error('inlined render helper has no return value', at);
    return root;
  }

  /** Bind a lowered code fragment to a local pattern. */
  private bindCode(env: ComponentEnv, target: Node, code: string, at: number): void {
    const pattern = unwrapTs(target);
    if (isIdentifier(pattern)) {
      env.codeLocals.set(this.keyOf(env, pattern.value), code);
      return;
    }
    if (pattern.type === 'ObjectPattern') {
      for (const property of (pattern.properties as Node[] | undefined) ?? []) {
        if (property.type === 'AssignmentPatternProperty') {
          const key = property.key;
          const field = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
          if (field === undefined) throw env.module.source.error('destructured hook fields need static names', (property.span?.start ?? 0));
          env.codeLocals.set(this.keyOf(env, field), `(${code})[${JSON.stringify(field)}]`);
          continue;
        }
        if (property.type === 'KeyValuePatternProperty') {
          const key = property.key;
          const field = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
          const local = unwrapTs(property.value as Node);
          if (field === undefined || !isIdentifier(local)) throw env.module.source.error('destructuring supports {name} / {name: local} #4', (property.span?.start ?? 0));
          env.codeLocals.set(this.keyOf(env, local.value), `(${code})[${JSON.stringify(field)}]`);
          continue;
        }
        throw env.module.source.error('unsupported destructuring pattern for an inlined hook', (property.span?.start ?? 0));
      }
      return;
    }
    if (pattern.type === 'ArrayPattern') {
      const elements = (pattern.elements as (Node | null | undefined)[] | undefined) ?? [];
      elements.forEach((element, index) => {
        if (!isNode(element)) return;
        const local = unwrapTs(element);
        if (local.type === 'RestElement') {
          const argument = unwrapTs(local.argument as Node);
          if (isIdentifier(argument)) {
            env.codeLocals.set(this.keyOf(env, argument.value), `(${code}).slice(${index})`);
            return;
          }
        }
        if (!isIdentifier(local)) throw env.module.source.error('array destructuring supports identifiers only', local.span.start);
        env.codeLocals.set(this.keyOf(env, local.value), `(${code})[${index}]`);
      });
      return;
    }
    throw env.module.source.error('an inlined hook must bind to an identifier, object or array pattern', pattern.span.start);
    void at;
  }

  private collectDeclaredNames(statement: Node, into: Set<string>): void {
    walk(statement, (node) => {
      if (node.type !== 'VariableDeclaration') return;
      for (const item of (node.declarations as Node[] | undefined) ?? []) {
        const id = item.id as Node | undefined;
        if (!isNode(id)) continue;
        walk(id, (binding) => {
          if (binding.type === 'Identifier' && typeof binding.value === 'string') into.add(binding.value);
        });
      }
    });
  }

  /**
   * Inline a package-defined hook into the calling component: the body's hooks
   * allocate slots in call order, its locals are renamed, and its return value
   * is bound to the call's target.
   */
  private inlineCustomHook(env: ComponentEnv, helper: { module: ModuleInfo; name: string; node: Node }, call: Node, target: Node, at: number): void {
    const fn = helper.node;
    const body = fn.body as Node | undefined;
    if (!isNode(body) || body.type !== 'BlockStatement') {
      throw helper.module.source.error(`custom hook '${helper.name}' must have a block body to be inlined`, at);
    }
    const args = callArguments(call);
    const childEnv: ComponentEnv = {
      ...env,
      module: helper.module,
      name: `${env.name}.${helper.name}`,
      alias: new Map(env.alias),
      jsLocals: new Set(env.jsLocals),
      paramBindings: new Map(env.paramBindings),
    };
    const codes = args.map((argument) => this.lowerExpr(env, argument));
    childEnv.paramBindings = this.parameterBindings(env, fn, codes, at);
    const hookParams = functionParams(fn);
    hookParams.forEach((param, index) => {
      const value = unwrapTs(param);
      if (isIdentifier(value) && codes[index] === 'ctx.props') childEnv.propsAliases.add(value.value);
    });    const prefix = `__h${++this.hookInlineCounter}_`;
    const declared = new Set<string>();
    const statements = (body.stmts as Node[] | undefined) ?? [];
    for (const statement of statements) this.collectDeclaredNames(statement, declared);
    for (const name of declared) childEnv.alias.set(name, `${prefix}${name}`);

    let returnValue: Node | null = null;
    for (const statement of statements) {
      if (statement.type === 'VariableDeclaration') {
        this.bindHookOrLocal(childEnv, statement);
        continue;
      }
      if (statement.type === 'ExpressionStatement') {
        const expression = unwrapTs(statement.expression as Node);
        if (expression.type === 'CallExpression') {
          const callee = unwrapTs(expression.callee as Node);
          if (isIdentifier(callee)) {
            const hookName = this.reactHookName(helper.module, callee.value);
            if (hookName !== undefined) {
              this.lowerHook(childEnv, hookName, { type: 'Identifier', span: statement.span, value: '__discard' } as Node, expression);
              continue;
            }
            if (callee.value.startsWith('use')) {
              const nested = this.resolveHookFunction(helper.module, callee.value);
              if (nested !== undefined) {
                this.inlineCustomHook(childEnv, nested, expression, { type: 'Identifier', span: statement.span, value: '__discard' } as Node, expression.span.start);
                continue;
              }
            }
          }
        }
        if (expression.type === 'AssignmentExpression' && unwrapTs(expression.left as Node).type === 'MemberExpression') {
          (env.renderEffects ??= []).push(this.lowerExpr(childEnv, expression));
          continue;
        }
        throw helper.module.source.error(`custom hook '${helper.name}' side-effect statement '${expression.type}' is not supported (hooks and ref assignments only)`, statement.span.start);
      }
      if (statement.type === 'ReturnStatement') {
        const argument = statement.argument;
        returnValue = isNode(argument) ? unwrapTs(argument) : null;
        continue;
      }
      if (statement.type === 'EmptyStatement' || statement.type === 'TsTypeAliasDeclaration' || statement.type === 'TsInterfaceDeclaration') continue;
      throw helper.module.source.error(
        `custom hook '${helper.name}' body statement '${statement.type}' is not supported by the hook inliner`,
        statement.span.start,
      );
    }
    env.slotCount = childEnv.slotCount;
    if (returnValue === null) {
      const location = helper.module.source.location(at);
      this.inlinedHooks.push({ name: helper.name, component: env.compId, file: this.rel(helper.module.file), line: location.line });
      this.notes.push(
        `${this.rel(helper.module.file)}:${location.line}: custom hook '${helper.name}' inlined as a side-effect hook (no return value)`,
      );
      return;
    }
    const location = helper.module.source.location(at);
    if (this.returnsJsxValue(returnValue)) {
      const pattern = unwrapTs(target);
      if (!isIdentifier(pattern)) throw helper.module.source.error('a custom hook returning JSX must bind a single identifier', pattern.span.start);
      env.jsxLocals.set(this.keyOf(env, pattern.value), this.compileJsx(childEnv, returnValue));
    } else {
      this.bindCode(env, target, this.lowerExpr(childEnv, returnValue), at);
    }
    this.inlinedHooks.push({ name: helper.name, component: env.compId, file: this.rel(helper.module.file), line: location.line });
    this.notes.push(
      `${this.rel(helper.module.file)}:${location.line}: custom hook '${helper.name}' inlined into ${env.name} (hook graph expanded in call order)`,
    );
  }

  /** A package-local function used as a hook (`useSessionScheduleFacts`). */
  private resolveHookFunction(module: ModuleInfo, name: string): { module: ModuleInfo; name: string; node: Node } | undefined {
    const resolved = this.resolveLocalFunction(module, name);
    if (resolved === undefined) return undefined;
    return resolved;
  }

  // ----------------------------------------------------------- expressions

  private addNode(node: IrNode): string {
    const id = `r${this.nodeCounter++}`;
    this.nodes.set(id, node);
    return id;
  }

  private addText(value: string): string {
    return this.addNode({ kind: 'text', value });
  }

  private addExpr(code: string): string {
    const id = `e${this.exprCounter++}`;
    this.exprs.set(id, code);
    return id;
  }

  private addHandler(code: string): string {
    const id = `h${this.handlerCounter++}`;
    this.handlers.set(id, code);
    return id;
  }

  private addList(code: string): string {
    const id = `l${this.listCounter++}`;
    this.lists.set(id, code);
    return id;
  }

  /** Lower an expression to ES5 code over the runtime `ctx`. */
  lowerExpr(env: ComponentEnv, node: Node): string {
    if (this.exprDepth >= 200) {
      this.exprDepth = 0;
      throw env.module.source.error(
        'expression expansion exceeded 200 nested levels: a local, memo or inline helper refers to itself',
        node.span.start,
      );
    }
    this.exprDepth += 1;
    try {
      return this.lowerExprValue(env, node);
    } finally {
      this.exprDepth -= 1;
    }
  }

  private lowerExprValue(env: ComponentEnv, node: Node): string {
    const value = unwrapTs(node);
    switch (value.type) {
      case 'StringLiteral':
        return JSON.stringify(String(value.value ?? ''));
      case 'NumericLiteral':
        return String(value.value);
      case 'BooleanLiteral':
        return value.value === true ? 'true' : 'false';
      case 'NullLiteral':
        return 'null';
      case 'Identifier':
        return this.lowerIdentifier(env, value);
      case 'ThisExpression':
        return env.thisCode ?? 'this';
      case 'PrivateName': {
        if (env.classId === undefined) throw env.module.source.error('private class member used outside a lowered class', value.span.start);
        return JSON.stringify(this.privateNameFor(env, String(value.value)));
      }
      case 'TemplateLiteral':
        return this.lowerTemplate(env, value);
      case 'RegExpLiteral':
        return `(new RegExp(${JSON.stringify(String(value.pattern ?? ''))}, ${JSON.stringify(String(value.flags ?? ''))}))`;
      case 'ParenthesisExpression':
        return this.lowerExpr(env, value.expression as Node);
      case 'MemberExpression':
        return this.lowerMember(env, value);
      case 'SuperPropExpression':
        return this.lowerMember(env, value);
      case 'CallExpression':
        return this.lowerCall(env, value);
      case 'UnaryExpression':
        return this.lowerUnary(env, value);
      case 'BinaryExpression': {
        if (String(value.operator) === '??') {
          const left = this.lowerExpr(env, value.left as Node);
          return `(function (v) { return v != null ? v : ${this.lowerExpr(env, value.right as Node)}; })(${left})`;
        }
        return `(${this.lowerExpr(env, value.left as Node)} ${String(value.operator)} ${this.lowerExpr(env, value.right as Node)})`;
      }
      case 'OptionalChainingExpression':
        return this.lowerOptionalChain(env, value);
      case 'LogicalExpression':
        return `(${this.lowerExpr(env, value.left as Node)} ${String(value.operator)} ${this.lowerExpr(env, value.right as Node)})`;
      case 'ConditionalExpression':
        return `(${this.lowerExpr(env, value.test as Node)} ? ${this.lowerExpr(env, value.consequent as Node)} : ${this.lowerExpr(env, value.alternate as Node)})`;
      case 'ArrayExpression':
        return `[${arrayElements(value).map((element) => element === undefined ? '' : this.lowerExpr(env, element)).join(', ')}]`;
      case 'ObjectExpression':
        return this.lowerObject(env, value);
      case 'AssignmentExpression':
        return this.lowerAssignment(env, value);
      case 'SpreadElement':
        throw env.module.source.error('spread is only supported inside object/array literals or JSX props', value.span.start);
      case 'OptionalChaining':
      case 'ArrowFunctionExpression':
      case 'FunctionExpression':
        return this.lowerFunctionValue(env, value);
      case 'NewExpression': {
        const callee = unwrapTs(value.callee as Node);
        if (callee.type === 'MemberExpression') {
          const object = unwrapTs(callee.object as Node);
          const method = propertyName(callee);
          if (isIdentifier(object) && object.value === 'Intl' && method !== undefined) {
            if (!INTL_CONSTRUCTORS.has(method)) {
              throw env.module.source.error(`Intl.${method} is not in the minimal native Intl shim (DateTimeFormat/NumberFormat/Segmenter/Collator only)`, value.span.start);
            }
            this.usedShims.add('intl');
            if (method === 'Collator') this.usedShims.add('intlCollator');
            const args = callArguments(value).map((argument) => this.lowerExpr(env, argument)).join(', ');
            return `(new Intl.${method}(${args}))`;
          }
          throw env.module.source.error(
            `constructor '${propertyName(callee) ?? '<computed>'}' is not available in the native runtime`,
            value.span.start,
          );
        }
        if (!isIdentifier(callee) || !NEWABLE_GLOBALS.has(callee.value)) {
          if (isIdentifier(callee)) {
            const textSearch = this.importBinding(env.module, callee.value);
            if (textSearch !== undefined && textSearch.record.specifier === '@deepseek-ai/dsh-util-text-search'
              && textSearch.imported === 'TextSearchIndex') {
              this.usedShims.add('textSearch');
              const args = callArguments(value).map((argument) => this.lowerExpr(env, argument)).join(', ');
              return `(new (globalThis.__npTextSearchIndex)(${args}))`;
            }
            const cls = this.resolveClass(env.module, callee.value);
            if (cls !== undefined) {
              this.classCode(cls);
              const args = callArguments(value).map((argument) => this.lowerExpr(env, argument)).join(', ');
              return `(new (${this.loweredClassReference(cls)})(${args}))`;
            }
          }
          throw env.module.source.error(
            `constructor '${callee.type === 'Identifier' ? String(callee.value) : callee.type}' is not available in the native runtime`,
            value.span.start,
          );
        }
        if (callee.value === 'AbortController') this.usedShims.add('AbortController');
        this.markShim(callee.value);
        const args = callArguments(value).map((argument) => this.lowerExpr(env, argument)).join(', ');
        return `(new ${callee.value}(${args}))`;
      }
      case 'UpdateExpression': {
        const argument = unwrapTs(value.argument as Node);
        const operator = String(value.operator);
        const delta = operator === '++' ? 1 : -1;
        const prefix = value.prefix === true;
        if (isIdentifier(argument)) {
          const name = argument.value;
          const key = this.keyOf(env, name);
          const letSlot = env.letSlots?.get(key);
          if (letSlot !== undefined) {
            const next = `ctx.local(${letSlot.slot}) + (${delta})`;
            if (prefix) return `ctx.setLocal(${letSlot.slot}, ${next})`;
            return `(function () { var __old = ctx.local(${letSlot.slot}); ctx.setLocal(${letSlot.slot}, __old + (${delta})); return __old; })()`;
          }
          if (env.jsLocals.has(name) || env.jsLocals.has(key)) {
            return prefix ? `(${operator}${name})` : `(${name}${operator})`;
          }
          const ref = env.refs.get(key);
          if (ref !== undefined) return this.refIncrementCode(ref.slot, 'current', delta, prefix);
        }
        if (argument.type === 'MemberExpression') {
          const object = unwrapTs(argument.object as Node);
          const property = propertyName(argument);
          const ref = isIdentifier(object) ? env.refs.get(this.keyOf(env, object.value)) : undefined;
          if (ref !== undefined && property !== undefined) return this.refIncrementCode(ref.slot, property, delta, prefix);
        }
        // A counter on a helper-local object (e.g. `state.count++`).
        const target = this.lowerExpr(env, argument);
        const updated = `(${target} = ${target} + (${delta}))`;
        return prefix ? updated : `(${updated}, ${target} - (${delta}))`;
      }
      case 'AwaitExpression':
        // Native host calls are synchronous; an awaited bridge promise is the
        // value itself. Recorded as an approximation because rejections become
        // synchronous throws instead of rejected promises.
        this.notes.push('await lowered to its value (native bridge calls are synchronous; promise rejections become throws)');
        this.noteApproximation('await-sync', 'await lowered to its value (native bridge calls are synchronous)');
        return this.lowerExpr(env, value.argument as Node);
      case 'SequenceExpression':
      case 'TaggedTemplateExpression':
        throw env.module.source.error(`expression '${value.type}' is not lowered (ES5 render subset)`, value.span.start);
      default:
        throw env.module.source.error(`expression '${value.type}' is not supported by the render lowering`, value.span.start);
    }
  }

  /**
   * Lower `a?.b` / `f?.()` / `a?.b?.c` to ES5 guards. Each link is evaluated
   * through a function parameter so the receiver is not evaluated twice.
   */
  private lowerOptionalChain(env: ComponentEnv, node: Node): string {
    const base = unwrapTs(node.base as Node);
    if (base.type === 'MemberExpression') {
      const object = this.lowerExpr(env, base.object as Node);
      const propertyWrapper = (base.property as Node | undefined)?.type === 'Computed';
      const computed = base.computed === true || propertyWrapper;
      if (computed) {
        const propertyNode = propertyWrapper ? ((base.property as Node).expression as Node) : (base.property as Node | undefined);
        if (!isNode(propertyNode)) {
          throw env.module.source.error('optional computed access needs an expression', base.span.start);
        }
        const property = this.lowerExpr(env, propertyNode);
        return `(function (o) { return o == null ? void 0 : o[${property}]; })(${object})`;
      }
      const name = propertyName(base);
      if (name === undefined) throw env.module.source.error('unsupported optional member access', base.span.start);
      return `(function (o) { return o == null ? void 0 : o.${name}; })(${object})`;
    }
    if (base.type === 'CallExpression') {
      const args = callArguments(base).map((argument) => this.lowerExpr(env, argument)).join(', ');
      const calleeNode = unwrapTs(base.callee as Node);
      if (calleeNode.type === 'MemberExpression') {
        // `obj?.method(args)`: guard the receiver and keep `this` as obj.
        const method = propertyName(calleeNode);
        const receiver = calleeNode.computed === true
          ? undefined
          : this.lowerExpr(env, calleeNode.object as Node);
        if (method !== undefined && receiver !== undefined) {
          return `(function (o) { return o == null ? void 0 : o.${method}(${args}); })(${receiver})`;
        }
      }
      const callee = this.lowerExpr(env, base.callee as Node);
      return `(function (f) { return f == null ? void 0 : f(${args}); })(${callee})`;
    }
    return `(function (v) { return v == null ? void 0 : v; })(${this.lowerExpr(env, base)})`;
  }

  /** Storage key for a source name (custom-hook inlining renames its locals). */
  private keyOf(env: ComponentEnv, name: string): string {
    return env.alias.get(name) ?? name;
  }

  private lowerIdentifier(env: ComponentEnv, node: Node & { value?: unknown }): string {
    const name = String(node.value ?? '');
    const key = this.keyOf(env, name);
    const binding = env.paramBindings.get(name);
    if (binding !== undefined) return binding;
    if (env.eventParam !== null && env.eventParam === name) return env.eventValueExpr;
    // Function locals (parameters and `var`s) shadow the component scope.
    if (env.jsLocals.has(name)) return name;
    const propName = env.propsNames.get(name);
    if (propName !== undefined) {
      if (propName === 't') return 'ctx.t';
      return `ctx.props.${propName}`;
    }
    if (name === 'props' && env.propsParam !== null) return 'ctx.props';
    // A component that names its props parameter otherwise (`function X(panel)`).
    if (env.propsParam !== null && name === env.propsParam) return 'ctx.props';
    if (env.states.has(key)) return `ctx.state(${env.states.get(key)!.slot})`;
    const setter = env.setters.get(key);
    if (setter !== undefined) return setter.callbackSlot === undefined ? `function (__value) { return ctx.setState(${setter.slot}, __value); }` : `ctx.state(${setter.callbackSlot}).current.callback`;
    if (env.refs.has(key)) return `ctx.state(${env.refs.get(key)!.slot})`;
    if (env.contexts.has(key)) throw env.module.source.error(`context value '${name}' cannot be read in v0`, node.span.start);
    const memo = env.memos.get(key);
    if (memo !== undefined) return this.lowerExpr(env, memo.body);
    const codeLocal = env.codeLocals.get(key);
    if (codeLocal !== undefined) return codeLocal;
    const local = env.locals.get(key);
    if (local !== undefined) {
      const init = unwrapTs(local.init);
      // A function value stays a function: it can be passed as a prop or
      // argument (`rows.filter(isLive)`), and calling it is lowered too.
      if (isFunctionNode(init)) return this.lowerFunctionValueGuarded(env, init, name, node.span.start);
      return this.lowerExpr(env, local.init);
    }
    if (env.itemNames !== null) {
      if (name === env.itemNames.item) return 'ctx.item';
      if (name === env.itemNames.index) return 'ctx.index';
    }
    const itemBinding = env.itemBindings?.get(this.keyOf(env, name));
    if (itemBinding !== undefined) return itemBinding;
    const moduleVar = this.moduleVarFor(env.module, name);
    if (moduleVar !== undefined) return `globalThis.__npv[${JSON.stringify(moduleVar)}]`;
    const cls = this.resolveClass(env.module, name);
    if (cls !== undefined) {
      this.classCode(cls);
      return this.loweredClassReference(cls);
    }
    const moduleConst = this.lowerModuleConst(env.module, name, node.span.start);
    if (moduleConst !== undefined) return moduleConst;
    // A module-level function used as a value (`filter(isLive)`, `onClick={handle}`).
    const fn = this.resolveLocalFunction(env.module, name);
    if (fn !== undefined) return this.lowerFunctionValueGuarded({ ...env, module: fn.module }, fn.node, name, node.span.start);
    if (GLOBAL_ALLOWLIST.has(name)) {
      if (name === 'process') this.usedShims.add('process');
      this.markShim(name);
      return name;
    }
    if (HOST_VALUE_WHITELIST.has(name) || /^(host|owner)[A-Z_]/.test(name)) {
      this.noteApproximation('host-value-dropped', `${this.rel(env.module.file)}: host/owner value '${name}' replaced with undefined`);
      return 'undefined';
    }
    if (env.closureReads) return name;
    throw env.module.source.error(`'${name}' is not a render value (props, state, local const, module const, ctx.t or a global)`, node.span.start);
  }

  /** Record which native-environment stub the generated logic.js needs for a global. */
  private markShim(name: string): void {
    if (DOM_GLOBALS.has(name)) this.usedShims.add('dom');
    else if (TIMER_GLOBALS.has(name)) this.usedShims.add('timers');
    else if (OBSERVER_GLOBALS.has(name)) this.usedShims.add('observers');
    else if (name === 'Intl') this.usedShims.add('intl');
    else if (name === 'URLSearchParams' || name === 'URL') this.usedShims.add('url');
    else if (name === 'queueMicrotask') this.usedShims.add('microtask');
    else if (name === 'matchMedia') this.usedShims.add('matchmedia');
    else if (name === 'Temporal') this.usedShims.add('temporal');
  }

  /** Lower a function used as a value, refusing recursion (which has no ES5 closure equivalent here). */
  private lowerFunctionValueGuarded(env: ComponentEnv, fn: Node, name: string, at: number): string {
    const guardKey = `${env.module.file}#${fn.span.start}`;
    if (this.loweringFunctionValues.has(guardKey)) {
      throw env.module.source.error(
        `function '${name}' is recursive; recursive function values are not lowered in v0`,
        at,
      );
    }
    this.loweringFunctionValues.add(guardKey);
    try {
      return `(${this.lowerFunctionValue(env, fn)})`;
    } finally {
      this.loweringFunctionValues.delete(guardKey);
    }
  }

  // --------------------------------------------------------------- classes

  private loweredClassReference(entry: LoweredClass): string {
    return `globalThis.__npc[${JSON.stringify(entry.id)}]`;
  }

  private resolveClass(module: ModuleInfo, name: string): LoweredClass | undefined {
    let resolved = this.resolveExported(module, name);
    if (resolved === undefined) {
      const binding = this.importBinding(module, name);
      if (binding !== undefined) {
        const target = this.resolveValueModule(module, binding);
        if (target !== undefined) resolved = this.resolveExported(target, binding.imported);
      }
    }
    if (resolved === undefined || resolved.entry.kind !== 'class') return undefined;
    const key = `${resolved.module.file}#class#${resolved.entry.node.span.start}`;
    const existing = this.loweredClasses.get(key);
    if (existing !== undefined) return existing;
    const entry: LoweredClass = { id: `cls${++this.classCounter}`, module: resolved.module, name, node: resolved.entry.node, deps: [] };
    this.loweredClasses.set(key, entry);
    return entry;
  }

  private privateNameFor(env: ComponentEnv, name: string): string {
    if (env.classId === undefined) throw new CompileError('private class member used outside a lowered class');
    return `__p${env.classId}_${name}`;
  }

  /** A class member key: identifier, private name or literal; computed keys are rejected. */
  private classMemberKey(env: ComponentEnv, keyNode: Node | undefined): string {
    if (!isNode(keyNode)) throw new CompileError('class member needs a static key');
    if (keyNode.type === 'Identifier') return String(keyNode.value);
    if (keyNode.type === 'PrivateName') return this.privateNameFor(env, String(keyNode.value));
    if (keyNode.type === 'StringLiteral' || keyNode.type === 'NumericLiteral') return String(keyNode.value);
    throw env.module.source.error(`class member key '${keyNode.type}' is not lowered`, keyNode.span.start);
  }

  /**
   * Lower one workspace/local class to an ES5 constructor + prototype methods.
   * Constructor fields, parameter properties, `extends` (incl. Error), private
   * members and static members are supported; accessors/static blocks are not.
   */
  private classCode(entry: LoweredClass): string {
    if (entry.code !== undefined) return entry.code;
    if (entry.generating === true) return '';
    entry.generating = true;
    const node = entry.node;
    const module = entry.module;
    const members = (node.body as Node[] | undefined) ?? [];
    const classEnv: ComponentEnv = {
      ...this.moduleEnv(module),
      thisCode: '__self',
      classId: entry.id,
      className: entry.name,
      inHandler: true,
    };
    const superNode = node.superClass as Node | undefined;
    let parentCode = 'null';
    let parentIsError = false;
    if (isNode(superNode)) {
      const parentValue = unwrapTs(superNode);
      if (isIdentifier(parentValue) && ['Error', 'TypeError', 'RangeError'].includes(parentValue.value)) {
        parentCode = parentValue.value;
        parentIsError = true;
      } else if (isIdentifier(parentValue)) {
        const parent = this.resolveClass(module, parentValue.value);
        if (parent === undefined) {
          throw module.source.error(`class '${entry.name}' extends '${parentValue.value}', which is not a lowered class`, parentValue.span.start);
        }
        parentCode = this.loweredClassReference(parent);
        entry.deps.push(parent.id);
        this.classCode(parent);
      } else {
        throw module.source.error(`class '${entry.name}' extends an expression; only a class name or Error is lowered`, parentValue.span.start);
      }
    }
    classEnv.classParent = { code: parentCode, isError: parentIsError };

    const constructor = members.find((member) => member.type === 'Constructor');
    const methods = members.filter((member) => member.type === 'ClassMethod' || member.type === 'PrivateMethod');
    const properties = members.filter((member) => member.type === 'ClassProperty' || member.type === 'PrivateProperty');
    for (const member of members) {
      if (member.type === 'StaticBlock') throw module.source.error('static blocks are not lowered in classes', member.span.start);
    }

    const functionName = `__cls_${entry.id}`;
    const lines: string[] = [];
    lines.push(`globalThis.__npc = globalThis.__npc || {};`);
    lines.push(`(function () {`);
    lines.push(`  var __parent = ${parentCode};`);

    // Constructor: extract super(...) from the body so field init runs after it.
    const ctorParams: string[] = [];
    const paramProps: string[] = [];
    const paramPatterns: { pattern: Node; temp: string }[] = [];
    const initLines: string[] = [];
    let ctorBody: Node[] = [];
    let superCallArgs: string[] | null = null;
    let superArgNodes: Node[] = [];
    if (constructor !== undefined) {
      for (const raw of (constructor.params as Node[] | undefined) ?? []) {
        let param = unwrapTs(raw);
        if (param.type === 'Parameter' && isNode(param.pat)) param = unwrapTs(param.pat as Node);
        if (param.type === 'TsParameterProperty') {
          const inner = unwrapTs(param.param as Node);
          if (!isIdentifier(inner)) throw module.source.error('parameter properties must be identifiers', inner.span.start);
          ctorParams.push(inner.value);
          paramProps.push(`__self.${inner.value} = ${inner.value};`);
          continue;
        }
        if (!isIdentifier(param)) {
          const temp = `__p${ctorParams.length}`;
          ctorParams.push(temp);
          paramPatterns.push({ pattern: param, temp });
          continue;
        }
        ctorParams.push(param.value);
      }
      const body = constructor.body as Node | undefined;
      if (isNode(body) && body.type === 'BlockStatement') {
        const remaining: Node[] = [];
        for (const statement of (body.stmts as Node[] | undefined) ?? []) {
          const expression = statement.type === 'ExpressionStatement' ? unwrapTs(statement.expression as Node) : undefined;
          if (superCallArgs === null && expression !== undefined && expression.type === 'CallExpression'
            && unwrapTs(expression.callee as Node).type === 'Super') {
            superCallArgs = [];
            superArgNodes = callArguments(expression);
            continue;
          }
          remaining.push(statement);
        }
        ctorBody = remaining;
      }
    } else {
      if (isNode(superNode)) superCallArgs = ['arguments'];
    }
    if (!isNode(superNode) && superCallArgs !== null) {
      throw module.source.error(`class '${entry.name}' calls super() but does not extend a class`, node.span.start);
    }
    if (isNode(superNode) && superCallArgs === null) superCallArgs = [];
    const ctorEnv: ComponentEnv = { ...classEnv, jsLocals: new Set(ctorParams), eventParam: null, inHandler: true };
    for (const entryPattern of paramPatterns) {
      this.destructureParameterLines(ctorEnv, entryPattern.pattern, entryPattern.temp, paramProps);
    }
    if (superCallArgs !== null && superArgNodes.length > 0) {
      superCallArgs = superArgNodes.map((argument) => this.lowerExpr(ctorEnv, argument));
    }
    // Instance field initializers run after super() and parameter properties.
    for (const property of properties) {
      if (property.isStatic === true) continue;
      const key = this.classMemberKey(ctorEnv, property.key as Node | undefined);
      const value = property.value as Node | undefined;
      const code = isNode(value) ? this.lowerExpr(ctorEnv, value) : 'undefined';
      initLines.push(`__self.${key} = ${code};`);
    }
    lines.push(`  function ${functionName}(${ctorParams.join(', ')}) {`);
    lines.push(`    var __self = this;`);
    if (superCallArgs !== null && parentCode !== 'null') {
      if (parentIsError) {
        lines.push(superCallArgs.length > 0 ? `    __self.message = ${superCallArgs[0]};` : '');
      } else {
        lines.push(superCallArgs[0] === 'arguments'
          ? `    __parent.apply(__self, arguments);`
          : `    __parent.call(__self${superCallArgs.length === 0 ? '' : `, ${superCallArgs.join(', ')}`});`);
      }
    }
    for (const line of paramProps) lines.push(`    ${line}`);
    for (const line of initLines) lines.push(`    ${line}`);
    const bodyCode = ctorBody.length === 0 ? '' : this.lowerStatements(ctorEnv, ctorBody, `constructor of ${entry.name}`);
    if (bodyCode !== '') lines.push(indent(bodyCode, 4));
    lines.push(`  }`);
    if (parentCode !== 'null') {
      lines.push(`  ${functionName}.prototype = Object.create(__parent.prototype);`);
      lines.push(`  ${functionName}.prototype.constructor = ${functionName};`);
    }
    // Accessors (get/set) become Object.defineProperty descriptors.
    const accessors = new Map<string, { key: string; isStatic: boolean; get?: Node; set?: Node }>();
    for (const method of methods) {
      if (method.kind !== 'getter' && method.kind !== 'setter') continue;
      const key = this.classMemberKey(classEnv, method.key as Node | undefined);
      const isStatic = method.isStatic === true;
      const groupKey = `${isStatic ? 'static' : 'instance'}:${key}`;
      const group = accessors.get(groupKey) ?? { key, isStatic };
      const fnRecord = method.function as { params?: unknown; body?: unknown } | undefined;
      const fnNode = fnRecord === undefined ? undefined : ({
        type: 'FunctionExpression',
        span: method.span,
        params: fnRecord.params,
        body: fnRecord.body,
      } as unknown as Node);
      if (fnNode === undefined) throw module.source.error('malformed class accessor', method.span.start);
      if (method.kind === 'getter') group.get = fnNode;
      else group.set = fnNode;
      accessors.set(groupKey, group);
    }
    for (const group of accessors.values()) {
      const accessorCode = (fnNode: Node, params: string): string => {
        const accessorEnv: ComponentEnv = { ...classEnv, jsLocals: new Set(params === '' ? [] : [params]), eventParam: null, inHandler: true };
        const body = fnNode.body as Node | undefined;
        let bodyCode = '';
        if (isNode(body) && body.type === 'BlockStatement') {
          bodyCode = this.lowerStatements(accessorEnv, (body.stmts as Node[] | undefined) ?? [], `accessor ${entry.name}.${group.key}`);
        } else if (isNode(body)) {
          bodyCode = `return ${this.lowerExpr(accessorEnv, body)};`;
        }
        return `function (${params}) {\n  var __self = this;\n${indent(bodyCode, 2)}\n}`;
      };
      const descriptor: string[] = ['configurable: true'];
      if (group.get !== undefined) descriptor.push(`get: ${accessorCode(group.get, '')}`);
      if (group.set !== undefined) descriptor.push(`set: ${accessorCode(group.set, 'value')}`);
      const target = group.isStatic ? functionName : `${functionName}.prototype`;
      lines.push(`  Object.defineProperty(${target}, ${JSON.stringify(group.key)}, { ${descriptor.join(', ')} });`);
    }
    // Methods.
    for (const method of methods) {
      if (method.kind === 'getter' || method.kind === 'setter') continue;
      const key = this.classMemberKey(classEnv, method.key as Node | undefined);
      const fnRecord = method.function as { params?: unknown; body?: unknown } | undefined;
      const fn = fnRecord === undefined ? undefined : ({
        type: 'FunctionExpression',
        span: method.span,
        params: fnRecord.params,
        body: fnRecord.body,
      } as unknown as Node);
      if (fn === undefined) throw module.source.error('malformed class method', method.span.start);
      const params: string[] = [];
      for (const raw of functionParams(fn)) {
        const param = unwrapTs(raw);
        if (!isIdentifier(param)) throw module.source.error('class method parameters must be identifiers', param.span.start);
        params.push(param.value);
      }
      const methodEnv: ComponentEnv = { ...classEnv, jsLocals: new Set(params), eventParam: null, inHandler: true };
      const body = fn.body as Node | undefined;
      let methodBody = '';
      if (isNode(body) && body.type === 'BlockStatement') {
        methodBody = this.lowerStatements(methodEnv, (body.stmts as Node[] | undefined) ?? [], `method ${entry.name}.${key}`);
      } else if (isNode(body)) {
        methodBody = `return ${this.lowerExpr(methodEnv, body)};`;
      }
      const target = method.isStatic === true ? `${functionName}.${key}` : `${functionName}.prototype.${key}`;
      lines.push(`  ${target} = function (${params.join(', ')}) {`);
      lines.push(`    var __self = this;`);
      if (methodBody !== '') lines.push(indent(methodBody, 4));
      lines.push(`  };`);
    }
    // Static properties.
    for (const property of properties) {
      if (property.isStatic !== true) continue;
      const key = this.classMemberKey(classEnv, property.key as Node | undefined);
      const value = property.value as Node | undefined;
      const code = isNode(value) ? this.lowerExpr({ ...classEnv, thisCode: functionName }, value) : 'undefined';
      lines.push(`  ${functionName}.${key} = ${code};`);
    }
    lines.push(`  globalThis.__npc[${JSON.stringify(entry.id)}] = ${functionName};`);
    lines.push(`})();`);
    entry.code = lines.join('\n');
    entry.generating = false;
    return entry.code;
  }

  /** Storage id for a module-level mutable binding (`let`/`var`), or undefined. */
  private moduleVarFor(module: ModuleInfo, name: string): string | undefined {    const resolved = this.resolveExported(module, name);
    if (resolved === undefined) return undefined;
    const entry = resolved.entry;
    if (entry.kind !== 'variable') return undefined;
    if (entry.declarationKind !== 'let' && entry.declarationKind !== 'var') return undefined;
    const key = `${resolved.module.file}#var#${name}`;
    const existing = this.moduleVars.get(key);
    if (existing !== undefined) return existing.id;
    const id = `v${++this.moduleVarCounter}`;
    this.moduleVars.set(key, { id, module: resolved.module, name, init: entry.init });
    return id;
  }

  /** Inline a module-level constant (literal or pure expression) into an expression. */
  private lowerModuleConst(module: ModuleInfo, name: string, at: number): string | undefined {
    const cacheKey = `${module.file}#const#${name}`;
    const cached = this.moduleConstCache.get(cacheKey);
    if (cached !== undefined) return cached;
    const declaration = module.declarations.get(name);
    if (declaration === undefined) {
      const binding = this.importBinding(module, name);
      if (binding === undefined) return undefined;
      const target = this.resolveValueModule(module, binding);
      if (target === undefined) return undefined;
      const resolved = this.resolveExported(target, binding.imported);
      if (resolved === undefined || resolved.entry.kind !== 'variable' || resolved.entry.init === null) return undefined;
      const env = this.moduleEnv(resolved.module);
      this.moduleConstCache.set(cacheKey, '\u0000pending');
      const code = this.lowerExpr(env, resolved.entry.init);
      this.moduleConstCache.set(cacheKey, code);
      return code;
    }
    if (declaration.kind !== 'variable' || declaration.init === null) return undefined;
    const env = this.moduleEnv(module);
    this.moduleConstCache.set(cacheKey, '\u0000pending');
    const code = this.lowerExpr(env, declaration.init);
    this.moduleConstCache.set(cacheKey, code);
    void at;
    return code;
  }

  private moduleEnv(module: ModuleInfo): ComponentEnv {
    return {
      module,
      name: '<module>',
      compId: 'comp0',
      propsParam: null,
      propsNames: new Map(),
      states: new Map(),
      setters: new Map(),
      refs: new Map(),
      memos: new Map(),
      contexts: new Map(),
      locals: new Map(),
      hooks: [],
      slotCount: 0,
      itemNames: null,
      eventParam: null,
      eventValueExpr: 'ev',
      inHandler: false,
      jsLocals: new Set(),
      codeLocals: new Map(),
      jsxLocals: new Map(),
      paramBindings: new Map(),
      alias: new Map(),
      propsAliases: new Set(),
      ownerActions: new Map(),
    };
  }

  /**
   * Lower an inline function *value* (an argument of an array method, a
   * Promise continuation, 鈥? to an ES5 function expression. The body keeps the
   * same ctx lowering as handlers; parameters shadow outer names.
   */
  private lowerFunctionValue(env: ComponentEnv, fn: Node): string {
    const params = functionParams(fn);
    const names: string[] = [];
    const preamble: string[] = [];
    const scoped: ComponentEnv = { ...env, inHandler: true, effect: false, jsLocals: new Set(env.jsLocals) };
    params.forEach((param, index) => {
      const value = unwrapTs(param);
      if (isIdentifier(value)) {
        names.push(value.value);
        scoped.jsLocals.add(value.value);
        return;
      }
      // A destructured parameter becomes a synthetic positional argument plus
      // `var` bindings at the top of the body (ES5).
      const temp = `__p${index}`;
      names.push(temp);
      this.destructureParameterLines(scoped, value, temp, preamble);
    });
    const body = fn.body as Node | undefined;
    if (!isNode(body)) throw env.module.source.error('inline function needs a body', fn.span.start);
    const prefix = preamble.length === 0 ? '' : `${preamble.join('\n')}\n`;
    if (body.type === 'BlockStatement') {
      const code = this.lowerStatements(scoped, (body.stmts as Node[] | undefined) ?? [], 'inline function');
      return `function (${names.join(', ')}) {\n${indent(prefix + code)}\n}`;
    }
    return `function (${names.join(', ')}) {\n${indent(`${prefix}return ${this.lowerExpr(scoped, body)};`)}\n}`;
  }

  /** Lines binding the names of a destructured parameter from a positional value. */
  private destructureParameterLines(env: ComponentEnv, pattern: Node, code: string, lines: string[]): void {
    const value = unwrapTs(pattern);
    if (isIdentifier(value)) {
      env.jsLocals.add(value.value);
      lines.push(`var ${value.value} = ${code};`);
      return;
    }
    if (value.type === 'ObjectPattern') {
      for (const property of (value.properties as Node[] | undefined) ?? []) {
        if (property.type === 'AssignmentPatternProperty') {
          const key = property.key;
          const field = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
          if (field === undefined) throw env.module.source.error('destructured parameters need static keys', (property.span?.start ?? 0));
          env.jsLocals.add(field);
          lines.push(`var ${field} = (${code})[${JSON.stringify(field)}];`);
          continue;
        }
        if (property.type === 'KeyValuePatternProperty') {
          const key = property.key;
          const field = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
          const local = unwrapTs(property.value as Node);
          if (field === undefined || !isIdentifier(local)) throw env.module.source.error('destructuring supports {name} / {name: local} #5', (property.span?.start ?? 0));
          env.jsLocals.add(local.value);
          lines.push(`var ${local.value} = (${code})[${JSON.stringify(field)}];`);
          continue;
        }
        throw env.module.source.error('unsupported parameter destructuring pattern', (property.span?.start ?? 0));
      }
      return;
    }
    if (value.type === 'ArrayPattern') {
      const elements = (value.elements as (Node | null | undefined)[] | undefined) ?? [];
      elements.forEach((element, index) => {
        if (!isNode(element)) return;
        this.destructureParameterLines(env, element, `(${code})[${index}]`, lines);
      });
      return;
    }
    throw env.module.source.error(`parameter pattern '${value.type}' is not lowered`, value.span.start);
  }

  private lowerTemplate(env: ComponentEnv, node: Node): string {
    const quasis = (node.quasis as Node[] | undefined) ?? [];
    const expressions = (node.expressions as Node[] | undefined) ?? [];
    let code = '';
    quasis.forEach((quasi, index) => {
      const cooked = (quasi.cooked ?? quasi.raw) as string | undefined;
      code += ` + ${JSON.stringify(cooked ?? '')}`;
      const expression = expressions[index];
      if (expression !== undefined) code += ` + ${this.lowerExpr(env, expression)}`;
    });
    return `(${code.replace(/^ \+ /, '')})`;
  }

  /** Walk member/optional chains down to the root identifier, if any. */
  private rootIdentifierOf(node: Node): (Node & { value: string }) | undefined {
    let current = unwrapTs(node);
    for (let depth = 0; depth < 16; depth += 1) {
      if (current.type === 'MemberExpression') {
        const object = current.object as Node | undefined;
        if (!isNode(object)) return undefined;
        current = unwrapTs(object);
        continue;
      }
      if (current.type === 'OptionalChaining') {
        const base = current.base as Node | undefined;
        if (!isNode(base)) return undefined;
        current = unwrapTs(base);
        continue;
      }
      break;
    }
    return isIdentifier(current) ? current : undefined;
  }

  private lowerMember(env: ComponentEnv, node: Node): string {
    if (node.type === 'SuperPropExpression') {
      if (env.classParent === undefined) throw env.module.source.error('super used outside a lowered class method', node.span.start);
      const property = node.property as Node | undefined;
      const name = property?.type === 'PrivateName'
        ? this.privateNameFor(env, String(property.value))
        : isNode(property) && typeof property.value === 'string' ? String(property.value) : undefined;
      if (name === undefined) throw env.module.source.error('unsupported super member access', node.span.start);
      return `${env.classParent.code}.prototype.${name}`;
    }
    const object = unwrapTs(node.object as Node);
    const rawProperty = node.property as Node | undefined;
    const memberName = rawProperty?.type === 'Identifier' ? String(rawProperty.value) : undefined;
    if (memberName === 'current' && isIdentifier(object) && env.handleRefs?.has(this.keyOf(env, object.value))) {
      throw env.module.source.error(
        `'${object.value}.current' is not available: element refs are native handles (ctx.ref) with focus/blur/scrollIntoView/rect`,
        node.span.start,
      );
    }
    if (object.type === 'Super') {
      if (env.classParent === undefined) throw env.module.source.error('super used outside a lowered class method', node.span.start);
      const name = rawProperty?.type === 'PrivateName'
        ? this.privateNameFor(env, String(rawProperty.value))
        : propertyName(node);
      if (name === undefined) throw env.module.source.error('unsupported super member access', node.span.start);
      return `${env.classParent.code}.prototype.${name}`;
    }
    if (rawProperty?.type === 'PrivateName') {
      return `${this.lowerExpr(env, object)}.${this.privateNameFor(env, String(rawProperty.value))}`;
    }
    // swc wraps a computed property in `Computed`; ESTree-shaped output sets `computed: true`.
    const computedWrapper = rawProperty?.type === 'Computed' ? rawProperty : undefined;
    const property = computedWrapper === undefined ? rawProperty : (computedWrapper.expression as Node | undefined);
    const computed = node.computed === true || computedWrapper !== undefined;
    // `props.t` and `props.x` resolve to ctx.
    if (isIdentifier(object) && object.value === 'props' && env.propsParam !== null && !computed && isNode(property)) {
      const name = propertyName(node);
      if (name === 't') return 'ctx.t';
      if (name !== undefined) return `ctx.props.${name}`;
    }
    if (computed) {
      if (!isNode(property)) throw env.module.source.error('computed member access needs an expression', node.span.start);
      return `${this.lowerExpr(env, object)}[${this.lowerExpr(env, property)}]`;
    }
    const name = propertyName(node);
    if (name === undefined) throw env.module.source.error('unsupported member access', node.span.start);
    if (isIdentifier(object) && object.value === 'css') {
      throw env.module.source.error('css.<class> is only lowered in className (one static style per node)', node.span.start);
    }
    // Refs are state slots holding `{ current }`: `ref.current` reads the slot.
    if (isIdentifier(object) && env.refs.has(this.keyOf(env, object.value))) {
      return `ctx.state(${env.refs.get(this.keyOf(env, object.value))!.slot}).${name}`;
    }
    return `${this.lowerExpr(env, object)}.${name}`;
  }

  private lowerCall(env: ComponentEnv, node: Node): string {
    const args = callArguments(node);
    const callee = unwrapTs(node.callee as Node);
    if (callee.type === 'Super') {
      throw env.module.source.error('super() is only lowered as the first call of a derived class constructor', callee.span.start);
    }
    if (callee.type === 'SuperPropExpression') {
      if (env.classParent === undefined) throw env.module.source.error('super used outside a lowered class method', callee.span.start);
      const property = callee.property as Node | undefined;
      const name = property?.type === 'PrivateName'
        ? this.privateNameFor(env, String(property.value))
        : isNode(property) && typeof property.value === 'string' ? String(property.value) : undefined;
      if (name === undefined) throw env.module.source.error('unsupported super method call', callee.span.start);
      return `${env.classParent.code}.prototype.${name}.call(${env.thisCode ?? 'this'}${args.length === 0 ? '' : `, ${args.map((arg) => this.lowerExpr(env, arg)).join(', ')}`})`;
    }
    const injected = this.injectedHookOf(env, node);
    if (injected !== undefined) {
      return this.injectedHookCode(env, injected.name, injected.selector, injected.at, injected.args);
    }
    // Store seat: `props.useStore(selectorId)` and `props.actions.<verb>(...)`
    // are runtime-provided props of a component whose registration declares
    // `store:` (official PropsStore, packages/client/store/src/contract.ts:134-135).
    const storeCall = this.storeSeatCallOf(env, node, args);
    if (storeCall !== undefined) return storeCall;
    if (isIdentifier(callee)) {
      const name = callee.value;
      if (name === 't') return `ctx.t(${args.map((arg) => this.lowerExpr(env, arg)).join(', ')})`;
      const setter = env.setters.get(this.keyOf(env, name));
      if (setter !== undefined) {
        if (!env.inHandler) {
          throw env.module.source.error(`state setter '${name}' is only callable inside an event handler or effect`, callee.span.start);
        }
        if (args.length !== 1) throw env.module.source.error(`state setter '${name}' takes exactly one argument`, callee.span.start);
        return `ctx.setState(${setter.slot}, ${this.lowerExpr(env, args[0]!)})`;
      }
      const paramCode = env.paramBindings.get(this.keyOf(env, name));
      if (paramCode !== undefined) {
        return `(${paramCode})(${args.map((arg) => this.lowerExpr(env, arg)).join(', ')})`;
      }
      const local = env.locals.get(this.keyOf(env, name));
      if (local !== undefined && isFunctionNode(unwrapTs(local.init))) {
        return this.inlineLocalFunction(env, unwrapTs(local.init), args, callee.span.start);
      }
      const declaration = env.module.declarations.get(name) ?? env.module.exports.get(name);
      if (declaration !== undefined && declaration.kind === 'function') {
        return this.inlineLocalFunction(env, declaration.node, args, callee.span.start);
      }
      const binding = this.importBinding(env.module, name);
      if (binding !== undefined && binding.record.specifier !== 'react') {
        const target = this.resolveValueModule(env.module, binding);
        if (target !== undefined) {
          const exported = this.resolveExported(target, binding.imported);
          const fn = exported === undefined ? undefined : this.functionOfExport(exported, binding.imported);
          if (fn !== undefined) {
            return this.inlineLocalFunction({ ...env, module: fn.module }, fn.node, args, callee.span.start, env);
          }
        }
      }
      if (binding !== undefined && binding.record.specifier === 'react') {
        if (name === 'useSyncExternalStore') {
          // A custom hook inlined into a render (`return useSyncExternalStore(...)`)
          // lowers exactly as the hook position does: the runtime re-renders after
          // every host event, so the snapshot is read and no subscription is modelled.
          const snapshotFn = args.length > 1 ? unwrapTs(args[1]!) : undefined;
          if (snapshotFn === undefined || !isFunctionNode(snapshotFn)) {
            throw env.module.source.error('useSyncExternalStore needs a getSnapshot function as its second argument', callee.span.start);
          }
          const snapshot = functionExpressionBody(snapshotFn);
          if (snapshot === null) throw env.module.source.error('useSyncExternalStore getSnapshot must be a single expression', snapshotFn.span.start);
          this.notes.push(
            `${this.rel(env.module.file)}:${this.lineOf(env.module, callee.span.start)}: useSyncExternalStore lowered to getSnapshot() (no subscription; host events re-render)`,
          );
          return this.lowerExpr(env, snapshot);
        }
        throw env.module.source.error(`React API '${name}' is not lowered in render expressions`, callee.span.start);
      }
      const ownerCallback = this.ownerCallbackOf(env, callee);
      if (ownerCallback !== undefined) return this.hostCallCode(env, ownerCallback, args, callee.span.start);
      const ownerAction = env.ownerActions.get(this.keyOf(env, name));
      if (ownerAction !== undefined) return this.hostCallMethod(env, ownerAction, args, callee.span.start);
      if (GLOBAL_ALLOWLIST.has(name)) {
        this.markShim(name);
        return `${name}(${args.map((arg) => this.lowerExpr(env, arg)).join(', ')})`;
      }
      // A handler/helper-local function (declared in the same lowered scope) or
      // a function value destructured from an inlined hook/helper.
      if (env.jsLocals.has(name)) {
        return `${name}(${args.map((arg) => this.lowerExpr(env, arg)).join(', ')})`;
      }
      const codeLocalCall = env.codeLocals.get(this.keyOf(env, name));
      if (codeLocalCall !== undefined) {
        return `(${codeLocalCall})(${args.map((arg) => this.lowerExpr(env, arg)).join(', ')})`;
      }
      if (HOST_CALL_WHITELIST.has(name)) {
        this.noteApproximation('host-call-dropped', `${this.rel(env.module.file)}: host/owner call '${name}' replaced with undefined`);
        return 'undefined';
      }
      throw env.module.source.error(`function '${name}' is not a lowered helper (t, local pure functions and globals only)`, callee.span.start);
    }
    if (callee.type === 'MemberExpression') {
      const object = unwrapTs(callee.object as Node);
      const rawProperty = callee.property as Node | undefined;
      if (object.type === 'Super') {
        if (env.classParent === undefined) throw env.module.source.error('super used outside a lowered class method', callee.span.start);
        const name = rawProperty?.type === 'PrivateName'
          ? this.privateNameFor(env, String(rawProperty.value))
          : propertyName(callee);
        if (name === undefined) throw env.module.source.error('unsupported super method call', callee.span.start);
        return `${env.classParent.code}.prototype.${name}.call(${env.thisCode ?? 'this'}${args.length === 0 ? '' : `, ${args.map((arg) => this.lowerExpr(env, arg)).join(', ')}`})`;
      }
      let method = propertyName(callee);
      if (method === undefined && rawProperty?.type === 'PrivateName') {
        method = this.privateNameFor(env, String(rawProperty.value));
      }
      // Methods on JSON owner data run locally; the callback itself remains an owner function.
      const dataPath = this.ownerPathOf(env, object);
      if (dataPath !== undefined && dataPath !== 'props' && method !== undefined
        && ['split', 'replace', 'replaceAll', 'trim', 'toLowerCase', 'toUpperCase', 'slice', 'substring', 'includes', 'startsWith', 'endsWith', 'map', 'filter', 'find', 'some', 'every', 'join', 'at'].includes(method)) {
        return `${this.lowerExpr(env, object)}.${method}(${args.map(arg => this.lowerExpr(env, arg)).join(', ')})`;
      }
      // Owner callbacks are invoked through the host bridge; their `this` is the owner face.
      const ownerCallback = this.ownerCallbackOf(env, callee);
      if (ownerCallback !== undefined) return this.hostCallCode(env, ownerCallback, args, callee.span.start);
      const ownerPath = this.ownerPathOf(env, callee);
      if (ownerPath === 'props.t') {
        return `ctx.t(${args.map((arg) => this.lowerExpr(env, arg)).join(', ')})`;
      }
      if (ownerPath !== undefined && ownerPath !== 'props' && !/^use[A-Z]/.test(method ?? '')) {
        return this.hostCallMethod(env, ownerPath, args, callee.span.start);
      }
      if (isIdentifier(object) && this.isPropsObject(env, object)) {
        if (method === 't') {
          return `ctx.t(${args.map((arg) => this.lowerExpr(env, arg)).join(', ')})`;
        }
        throw env.module.source.error(
          `'${method ?? '<computed>'}' is read from the owner props and called; only direct owner callbacks (props.save(), props.edit()) are bridged`,
          callee.span.start,
        );
      }
      if (method === undefined) throw env.module.source.error('computed method calls are not supported', callee.span.start);
      if (isIdentifier(object) && object.value === 'Intl') this.usedShims.add('intl');
      // `.map` over a plain expression is fine as long as the callback returns a
      // value (strings/numbers); a JSX-returning callback still fails in lowering.
      // An owner callback returns a JSON value; when the source continues with
      // `.then/.catch/.finally`, make it a resolved Promise so the continuation
      // still runs (the host call itself stays synchronous).
      const receiver = this.isOwnerCallbackCall(env, object)
        ? `Promise.resolve(${this.lowerExpr(env, object)})`
        : this.lowerExpr(env, object);
      return `${receiver}.${method}(${args.map((arg) => this.lowerExpr(env, arg)).join(', ')})`;
    }
    throw env.module.source.error(`call target '${callee.type}' is not lowered`, callee.span.start);
  }

  private isOwnerCallbackCall(env: ComponentEnv, node: Node): boolean {
    const value = unwrapTs(node);
    if (value.type !== 'CallExpression') return false;
    return this.ownerCallbackOf(env, unwrapTs(value.callee as Node)) !== undefined;
  }

  private inlineLocalFunction(env: ComponentEnv, fn: Node, args: Node[], at: number, callerEnv: ComponentEnv = env): string {
    const guardKey = `${env.module.file}#${fn.span.start}`;
    if (this.loweringFunctionValues.has(guardKey)) {
      // Recursion has no inline form: the helper is emitted once as a named
      // logic function and every call goes through it by name.
      const id = this.emitRecursiveFunction(env, fn);
      const argCode = args.map((arg) => this.lowerExpr(callerEnv, arg)).join(', ');
      return `globalThis.__np.${id}(${argCode})`;
    }
    this.loweringFunctionValues.add(guardKey);
    try {
      return this.inlineLocalFunctionBody(env, fn, args, at, callerEnv);
    } finally {
      this.loweringFunctionValues.delete(guardKey);
    }
  }

  /**
   * Emit one recursive helper as a named logic function (`globalThis.__np.rN`)
   * and return its id. The name is registered before the body is lowered, so the
   * recursive call inside the body resolves to the same function instead of
   * starting another emission. Its parameters are function locals (the logic
   * module is plain ES5), and names the module does not declare are closure
   * reads, as in an inlined helper.
   */
  private emitRecursiveFunction(env: ComponentEnv, fn: Node): string {
    const guardKey = `${env.module.file}#${fn.span.start}`;
    const existing = this.recursiveFunctions.get(guardKey);
    if (existing !== undefined) return existing;
    const id = `r${this.recursiveCounter++}`;
    this.recursiveFunctions.set(guardKey, id);
    const scoped: ComponentEnv = {
      ...env,
      paramBindings: new Map(env.paramBindings),
      jsLocals: new Set(env.jsLocals),
      inHandler: true,
      effect: false,
      closureReads: true,
    };
    const names: string[] = [];
    for (const param of functionParams(fn)) {
      const p = unwrapTs(param);
      if (!isIdentifier(p)) throw env.module.source.error('a recursive helper needs plain parameter names', p.span.start);
      names.push(p.value);
      scoped.jsLocals.add(p.value);
    }
    let body: string;
    const expressionBody = functionExpressionBody(fn);
    if (expressionBody !== null) {
      body = `return ${this.lowerExpr(scoped, expressionBody)};`;
    } else {
      const block = fn.body as Node | undefined;
      if (!isNode(block) || block.type !== 'BlockStatement') {
        throw env.module.source.error('a recursive helper needs an expression or block body', fn.span.start);
      }
      body = this.lowerStatements(scoped, (block.stmts as Node[] | undefined) ?? [], 'recursive helper');
    }
    this.recursiveFunctionCode.push(`globalThis.__np.${id} = function ${id}(${names.join(', ')}) {
${body}
};`);
    return id;
  }

  private inlineLocalFunctionBody(env: ComponentEnv, fn: Node, args: Node[], at: number, callerEnv: ComponentEnv): string {
    const params = functionParams(fn);
    const bindings = new Map(env.paramBindings);
    const scoped: ComponentEnv = {
      ...env,
      paramBindings: bindings,
      inHandler: true,
      effect: false,
      jsLocals: new Set(env.jsLocals),
      propsAliases: new Set(env.propsAliases),
    };
    params.forEach((param, index) => {
      const arg = args[index];
      const code = arg === undefined ? 'undefined' : this.lowerExpr(callerEnv, arg);
      this.bindPatternToCode(callerEnv, param, code, bindings);
      const value = unwrapTs(param);
      if (isIdentifier(value) && code === 'ctx.props') scoped.propsAliases.add(value.value);
    });
    const expressionBody = functionExpressionBody(fn);
    if (expressionBody !== null) return this.lowerExpr(scoped, expressionBody);
    const body = fn.body as Node | undefined;
    if (isNode(body) && body.type === 'BlockStatement') {
      const statements = (body.stmts as Node[] | undefined) ?? [];
      const lowered = this.lowerStatements(scoped, statements, 'inlined helper');
      return `(function(){ ${lowered} })()`;
    }
    void at;
    throw env.module.source.error('inlined helper must return an expression', fn.span.start);
  }

  /** `ref.current++` / `++ref.current` as a state-slot update that returns the value. */
  private refIncrementCode(slot: number, property: string, delta: number, prefix: boolean): string {
    const step = delta > 0 ? '+ 1' : '- 1';
    if (prefix) {
      return `(function () { var o = ctx.state(${slot}) || {}; var r = {}; for (var k in o) { r[k] = o[k]; }`
        + ` r.${property} = (r.${property} || 0) ${step}; ctx.setState(${slot}, r); return r.${property}; })()`;
    }
    return `(function () { var o = ctx.state(${slot}) || {}; var v = o.${property} || 0; var r = {}; for (var k in o) { r[k] = o[k]; }`
      + ` r.${property} = v ${step}; ctx.setState(${slot}, r); return v; })()`;
  }

  private lowerUnary(env: ComponentEnv, node: Node): string {
    const operator = String(node.operator);
    const argument = unwrapTs(node.argument as Node);
    if (operator === 'typeof') return `(typeof ${this.lowerExpr(env, argument)})`;
    if (operator === 'void') return `(void ${this.lowerExpr(env, argument)})`;
    return `(${operator}${this.lowerExpr(env, argument)})`;
  }

  private lowerObject(env: ComponentEnv, node: Node): string {
    const parts: string[] = [];
    for (const property of (node.properties as Node[] | undefined) ?? []) {
      if (property.type === 'SpreadElement' || property.type === 'SpreadAssignment') {
        const spread = jsxSpreadExpression(property);
        if (spread === undefined) throw env.module.source.error('spread property needs an expression', (property.span?.start ?? 0));
        parts.push(`...${this.lowerExpr(env, spread)}`);
        continue;
      }
      if (property.type === 'KeyValueProperty') {
        const key = property.key;
        if (isNode(key) && key.type === 'Computed' && isNode(key.expression)) {
          // `{ [expr]: value }` stays a JS object literal: the logic module runs in
          // goja, which evaluates the key expression at run time.
          const propertyValue = unwrapTs(property.value as Node);
          parts.push(`[${this.lowerExpr(env, unwrapTs(key.expression as Node))}]: ${this.lowerExpr(env, propertyValue)}`);
          continue;
        }
        const keyName = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
        if (keyName === undefined) throw env.module.source.error('computed object keys are not supported', (property.span?.start ?? 0));
        const propertyValue = unwrapTs(property.value as Node);
        if (propertyValue.type === 'JSXElement' || propertyValue.type === 'JSXFragment') {
          throw env.module.source.error(`JSX in object property '${keyName}' has no IR representation`, propertyValue.span.start);
        }
        parts.push(`${JSON.stringify(keyName)}: ${this.lowerExpr(env, propertyValue)}`);
        continue;
      }
      if (property.type === 'Identifier') {
        parts.push(`${String(property.value)}: ${this.lowerIdentifier(env, property)}`);
        continue;
      }
      throw env.module.source.error(`object property '${property.type}' is not supported`, (property.span?.start ?? 0));
    }
    return `{${parts.join(', ')}}`;
  }

  private lowerAssignment(env: ComponentEnv, node: Node): string {
    const left = unwrapTs(node.left as Node);
    const operator = String(node.operator);
    const key = isIdentifier(left) ? this.keyOf(env, left.value) : undefined;
    if (key !== undefined) {
      const letSlot = env.letSlots?.get(key);
      if (letSlot !== undefined) {
        const current = `ctx.local(${letSlot.slot})`;
        const value = this.lowerExpr(env, node.right as Node);
        if (operator === '=') return `ctx.setLocal(${letSlot.slot}, ${value})`;
        if (operator === '+=' || operator === '-=') {
          return `ctx.setLocal(${letSlot.slot}, ${current} ${operator.slice(0, 1)} ${value})`;
        }
        throw env.module.source.error(`let assignment operator '${operator}' is not lowered (use =, +=, -=)`, left.span.start);
      }
    }
    if (key !== undefined && env.jsLocals.has(key)) {
      return `${key} ${operator} ${this.lowerExpr(env, node.right as Node)}`;
    }
    if (key !== undefined && env.states.has(key)) {
      throw env.module.source.error(`assign to state '${left.value}' directly; use its setter (ctx.setState)`, left.span.start);
    }
    if (key !== undefined) {
      const moduleVar = this.moduleVarFor(env.module, String(left.value));
      if (moduleVar !== undefined) {
        return `globalThis.__npv[${JSON.stringify(moduleVar)}] ${operator} ${this.lowerExpr(env, node.right as Node)}`;
      }
    }
    if (left.type === 'MemberExpression') {
      const object = unwrapTs(left.object as Node);
      const rawProperty = left.property as Node | undefined;
      const property = rawProperty?.type === 'PrivateName'
        ? this.privateNameFor(env, String(rawProperty.value))
        : propertyName(left);
      const refSlot = isIdentifier(object) ? env.refs.get(this.keyOf(env, object.value)) : undefined;
      if (isIdentifier(object) && env.handleRefs?.has(this.keyOf(env, object.value))) {
        throw env.module.source.error(
          `'${object.value}.current' is not available: element refs are native handles (ctx.ref) with no mutable .current`,
          left.span.start,
        );
      }
      if (refSlot !== undefined) {
        if (property === undefined) throw env.module.source.error('ref assignment needs a static field name', left.span.start);
        if (operator !== '=' && operator !== '+=' && operator !== '-=') {
          throw env.module.source.error(`ref assignment with operator '${operator}' is not lowered`, left.span.start);
        }
        const value = this.lowerExpr(env, node.right as Node);
        const assignment = operator === '='
          ? `r.${property} = ${value}`
          : `r.${property} = (r.${property} || 0) ${operator.slice(0, 1)} ${value}`;
        return `ctx.setState(${refSlot.slot}, (function (o) { var r = {}; for (var k in (o || {})) { r[k] = o[k]; } ${assignment}; return r; })(ctx.state(${refSlot.slot})))`;
      }
      // Member writes on `this` inside a lowered class method.
      if (object.type === 'ThisExpression') {
        if (property === undefined) throw env.module.source.error('unsupported this member write', left.span.start);
        return `${this.lowerExpr(env, object)}.${property} ${operator} ${this.lowerExpr(env, node.right as Node)}`;
      }
      // Member writes on a handler/helper-local object (DOM stub, accumulator,
      // observer bookkeeping). Reads from ctx.props/ctx.state stay immutable.
      const root = this.rootIdentifierOf(left);
      if (root !== undefined) {
        const rootKey = this.keyOf(env, root.value);
        const localRoot = env.jsLocals.has(root.value) || env.jsLocals.has(rootKey)
          || env.codeLocals.has(rootKey) || env.paramBindings.has(root.value);
        if (localRoot) {
          const objectCode = this.lowerExpr(env, left.object as Node);
          // A store action mutates the cloned draft it was handed
          // (`ctx.props.draft`, store_seat.go runStoreAction): that write is the
          // action contract, not an immutable owner value.
          const mutableDraft = env.paramBindings.has(root.value) && objectCode.startsWith('ctx.props.draft');
          if (mutableDraft || (!objectCode.startsWith('ctx.props') && !objectCode.startsWith('ctx.state('))) {
            const computedWrapper = (left.property as Node | undefined)?.type === 'Computed';
            const computed = left.computed === true || computedWrapper;
            const propertyNode = computedWrapper ? ((left.property as Node).expression as Node) : (left.property as Node | undefined);
            let access: string;
            if (computed) {
              if (!isNode(propertyNode)) throw env.module.source.error('computed member write needs an expression', left.span.start);
              access = `[${this.lowerExpr(env, propertyNode)}]`;
            } else {
              if (property === undefined) throw env.module.source.error('unsupported member write', left.span.start);
              access = `.${property}`;
            }
            return `${objectCode}${access} ${operator} ${this.lowerExpr(env, node.right as Node)}`;
          }
        }
      }
      const nestedRefRoot = object.type === 'MemberExpression' ? this.rootIdentifierOf(object) : undefined;
      if (nestedRefRoot !== undefined && env.refs.has(this.keyOf(env, nestedRefRoot.value))) {
        this.noteApproximation('ref-nested-write', `${this.rel(env.module.file)}: ref.current.<field> write dropped (no DOM)`);
        return '0';
      }
      throw env.module.source.error('assignment to object members is not lowered (only refs and handler/helper locals support member writes)', left.span.start);
    }
    throw env.module.source.error(`assignment to '${left.type}' is not lowered`, left.span.start);
  }

  // --------------------------------------------------------------- handlers

  /** Compile a function body into an `__np.hN(ctx, ev)` handler. */
  private compileHandler(env: ComponentEnv, body: Node, eventParam: string | null, label: string, valueExpr = 'ev'): string {
    const scoped: ComponentEnv = {
      ...env,
      eventParam,
      eventValueExpr: valueExpr,
      inHandler: true,
      effect: label.startsWith('effect'),
      jsLocals: new Set(env.jsLocals),
    };
    const statements = (body.stmts as Node[] | undefined) ?? [];
    const code = this.lowerStatements(scoped, statements, label);
    return this.addHandler(`function (ctx, ev, evt2) {\n  ${HANDLER_PROLOGUE}\n${indent(code)}\n}`);
  }

  /**
   * A callback prop whose value is the owner's own callback: the event handler
   * forwards it to the host bridge (`props.save` 鈥?. `onChange` handlers receive
   * the control's `value`; the other mapped events receive no arguments.
   */
  private callbackEventHandler(env: ComponentEnv, prop: string, eventName: EventName, at: number): string {
    const location = env.module.source.location(at);
    this.deferredHostCalls.push({
      method: `props.${prop}`,
      file: this.rel(env.module.file),
      line: location.line,
    });
    this.notes.push(`${this.rel(env.module.file)}:${location.line}: callback prop mapped to '${eventName}' -> ctx.hostCall("props.${prop}")`);
    const payload = eventName === 'onChange' ? '[ev.value]' : '[]';
    const code = `function (ctx, ev, evt2) {
  ${HANDLER_PROLOGUE}
  if (typeof ctx.props[${JSON.stringify(prop)}] === 'function') return ctx.props[${JSON.stringify(prop)}].apply(ctx.props, ${payload});
  ${this.declaredOwnerCallbacks.has(prop) ? 'throw new Error(' + JSON.stringify('declared owner callback is unavailable: ' + prop) + ');' : ''}
  var __r = ctx.hostCall(${JSON.stringify(`props.${prop}`)}, JSON.stringify(${payload}));
  try { return JSON.parse(__r); } catch (__e) { return __r; }
}`;
    return this.addHandler(code);
  }

  /** `onEdit={(text) => 鈥` compiles like an onChange handler; `onSave={props.save}` bridges to the host. */
  private mappedCallbackHandler(env: ComponentEnv, rawValue: Node, eventName: EventName, at: number): string {
    return this.eventAttributeHandler(env, rawValue, eventName, at);
  }

  /** An event attribute value: inline handler, a local function value (`useCallback`), or an owner callback forwarded through the host bridge. */
  private eventAttributeHandler(env: ComponentEnv, rawValue: Node, eventName: EventName, at: number): string {
    if (rawValue.type !== 'JSXExpressionContainer') {
      throw env.module.source.error(`event '${eventName}' needs a handler function`, at);
    }
    const expression = rawValue.expression as Node | undefined;
    if (!isNode(expression)) throw env.module.source.error(`event '${eventName}' is empty`, at);
    const value = unwrapTs(expression);
    if (isFunctionNode(value)) return this.compileEventAttribute(env, rawValue, at, eventName);
    if (isIdentifier(value) && this.localFunctionNode(env, value.value) !== undefined) {
      return this.compileEventAttribute(env, rawValue, at, eventName);
    }
    if (isIdentifier(value) && env.codeLocals.has(this.keyOf(env, value.value))) {
      const callback = this.lowerIdentifier(env, value);
      return this.addHandler(`function (ctx, ev, evt2) {\n  ${HANDLER_PROLOGUE}\n  return (${callback})(ev);\n}`);
    }
    const owner = this.ownerCallbackOf(env, value);
    if (owner !== undefined) return this.callbackEventHandler(env, owner, eventName, at);
    throw env.module.source.error(
      `event handler '${value.type}' is not lowered (inline function, local function value or owner callback required)`,
      value.span.start,
    );
  }

  /** An inline function bound to a local name (`const fn = () => 鈥 or `useCallback`) or a module function. */
  private localFunctionNode(env: ComponentEnv, name: string): Node | undefined {
    const local = env.locals.get(this.keyOf(env, name));
    if (local !== undefined && isFunctionNode(unwrapTs(local.init))) return unwrapTs(local.init);
    const declaration = env.module.declarations.get(name);
    if (declaration !== undefined && declaration.kind === 'function') return declaration.node;
    return undefined;
  }

  /** Add the names of every function-scope local (including later declarations) to jsLocals. */
  private hoistLocalNames(statements: Node[], env: ComponentEnv): void {
    const visit = (node: Node | undefined): void => {
      if (!isNode(node)) return;
      switch (node.type) {
        case 'VariableDeclaration':
          for (const item of (node.declarations as Node[] | undefined) ?? []) {
            const id = item.id as Node | undefined;
            if (!isNode(id)) continue;
            walk(id, (binding) => {
              if (binding.type === 'Identifier' && typeof binding.value === 'string') env.jsLocals.add(binding.value);
            });
          }
          return;
        case 'FunctionDeclaration': {
          const name = node.identifier as Node | undefined;
          if (isNode(name) && typeof name.value === 'string') env.jsLocals.add(name.value);
          return;
        }
        case 'BlockStatement':
          for (const child of (node.stmts as Node[] | undefined) ?? []) visit(child);
          return;
        case 'IfStatement':
          visit(node.consequent as Node | undefined);
          visit(node.alternate as Node | undefined);
          return;
        case 'ForStatement':
        case 'ForOfStatement':
        case 'ForInStatement':
        case 'WhileStatement':
        case 'DoWhileStatement':
          visit(node.body as Node | undefined);
          return;
        case 'TryStatement':
          visit(node.block as Node | undefined);
          visit(node.handler as Node | undefined);
          visit(node.finalizer as Node | undefined);
          return;
        case 'CatchClause': {
          const param = node.param as Node | undefined;
          if (isNode(param)) {
            walk(param, (binding) => {
              if (binding.type === 'Identifier' && typeof binding.value === 'string') env.jsLocals.add(binding.value);
            });
          }
          visit(node.body as Node | undefined);
          return;
        }
        case 'SwitchStatement':
          for (const branch of (node.cases as Node[] | undefined) ?? []) {
            for (const statement of (branch.consequent as Node[] | undefined) ?? []) visit(statement);
          }
          return;
        default:
          return;
      }
    };
    for (const statement of statements) visit(statement);
  }

  private lowerStatements(env: ComponentEnv, statements: Node[], label: string): string {
    // Function-scope locals are visible to closures created earlier in the body.
    this.hoistLocalNames(statements, env);
    const lines: string[] = [];
    for (const statement of statements) {
      switch (statement.type) {
        case 'EmptyStatement':
          break;
        case 'VariableDeclaration': {
          const kind = String(statement.kind ?? 'var') === 'const' ? 'var' : String(statement.kind ?? 'var');
          for (const item of (statement.declarations as Node[] | undefined) ?? []) {
            const id = unwrapTs(item.id as Node);
            const init = item.init as Node | undefined;
            const code = isNode(init) ? this.lowerExpr(env, init) : 'undefined';
            if (isIdentifier(id)) {
              env.jsLocals.add(id.value);
              lines.push(`${kind} ${id.value} = ${code};`);
              continue;
            }
            if (id.type === 'ObjectPattern' || id.type === 'ArrayPattern') {
              const temp = `__d${this.tempCounter++}`;
              lines.push(`var ${temp} = ${code};`);
              if (id.type === 'ObjectPattern') {
                for (const property of (id.properties as Node[] | undefined) ?? []) {
                  if (property.type === 'RestElement') {
                    const argument = unwrapTs(property.argument as Node);
                    if (isIdentifier(argument)) {
                      env.jsLocals.add(argument.value);
                      lines.push(`var ${argument.value} = (function (o) { var r = {}; for (var k in o) { r[k] = o[k]; } return r; })(${temp});`);
                      continue;
                    }
                  }
                  if (property.type === 'AssignmentPatternProperty') {
                    const key = property.key;
                    const field = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
                    if (field === undefined) throw env.module.source.error('destructured handler locals need static names', (property.span?.start ?? 0));
                    env.jsLocals.add(field);
                    lines.push(`var ${field} = ${temp}[${JSON.stringify(field)}];`);
                    continue;
                  }
                  if (property.type === 'KeyValuePatternProperty') {
                    const key = property.key;
                    const field = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
                    const valueNode = unwrapTs(property.value as Node);
                    const local = valueNode.type === 'AssignmentPattern' && isNode(valueNode.left)
                      ? unwrapTs(valueNode.left as Node)
                      : valueNode;
                    if (field === undefined || !isIdentifier(local)) throw env.module.source.error(`destructuring supports {name} / {name: local} #6 (${property.type}/${local.type})`, (property.span?.start ?? 0));
                    env.jsLocals.add(local.value);
                    lines.push(`var ${local.value} = ${temp}[${JSON.stringify(field)}];`);
                    continue;
                  }
                  throw env.module.source.error('unsupported destructuring pattern in a handler local', (property.span?.start ?? 0));
                }
                continue;
              }
              const elements = (id.elements as (Node | null | undefined)[] | undefined) ?? [];
              elements.forEach((element, index) => {
                if (!isNode(element)) return;
                const local = unwrapTs(element);
                if (local.type === 'RestElement') {
                  const argument = unwrapTs(local.argument as Node);
                  if (isIdentifier(argument)) {
                    env.jsLocals.add(argument.value);
                    lines.push(`var ${argument.value} = ${temp}.slice(${index});`);
                    return;
                  }
                }
                if (!isIdentifier(local)) throw env.module.source.error('array destructuring supports identifiers only', local.span.start);
                env.jsLocals.add(local.value);
                lines.push(`var ${local.value} = ${temp}[${index}];`);
              });
              continue;
            }
            throw env.module.source.error('handler locals must be identifiers or destructuring patterns', id.span.start);
          }
          break;
        }
        case 'SwitchStatement': {
          const discriminant = this.lowerExpr(env, statement.discriminant as Node);
          const cases = (statement.cases as Node[] | undefined) ?? [];
          const parts: string[] = [];
          for (const branch of cases) {
            const test = branch.test as Node | null | undefined;
            const head = isNode(test) ? `case ${this.lowerExpr(env, unwrapTs(test))}:` : 'default:';
            const body = this.lowerStatements(env, (branch.consequent as Node[] | undefined) ?? [], label);
            parts.push(`${head}\n${indent(body)}\n${indent('break;')}`);
          }
          lines.push(`switch (${discriminant}) {\n${parts.join('\n')}\n}`);
          break;
        }
        case 'ExpressionStatement': {
          const expression = unwrapTs(statement.expression as Node);
          lines.push(`${this.lowerExpr(env, expression)};`);
          break;
        }
        case 'IfStatement': {
          const test = this.lowerExpr(env, statement.test as Node);
          const consequent = this.singleStatementBlock(env, statement.consequent, label);
          const alternate = statement.alternate === undefined || statement.alternate === null
            ? ''
            : ` else {\n${indent(this.singleStatementBlock(env, statement.alternate, label))}\n}`;
          lines.push(`if (${test}) {\n${indent(consequent)}\n}${alternate}`);
          break;
        }
        case 'WhileStatement': {
          const test = this.lowerExpr(env, statement.test as Node);
          const body = this.singleStatementBlock(env, statement.body, label);
          lines.push(`while (${test}) {\n${indent(body)}\n}`);
          break;
        }
        case 'DoWhileStatement': {
          const body = this.singleStatementBlock(env, statement.body, label);
          const test = this.lowerExpr(env, statement.test as Node);
          lines.push(`do {\n${indent(body)}\n} while (${test});`);
          break;
        }
        case 'ForStatement': {
          const init = statement.init as Node | undefined;
          let initCode = '';
          if (isNode(init)) {
            if (init.type === 'VariableDeclaration') {
              const kind = String(init.kind ?? 'var') === 'const' ? 'var' : String(init.kind ?? 'var');
              const parts: string[] = [];
              for (const item of (init.declarations as Node[] | undefined) ?? []) {
                const id = unwrapTs(item.id as Node);
                if (!isIdentifier(id)) throw env.module.source.error('for-loop initializers must be identifiers', id.span.start);
                env.jsLocals.add(id.value);
                const value = isNode(item.init as Node) ? this.lowerExpr(env, item.init as Node) : 'undefined';
                parts.push(`${id.value} = ${value}`);
              }
              initCode = `${kind} ${parts.join(', ')}`;
            } else {
              initCode = this.lowerExpr(env, init);
            }
          }
          const test = isNode(statement.test as Node) ? this.lowerExpr(env, statement.test as Node) : '';
          const update = isNode(statement.update as Node) ? this.lowerExpr(env, statement.update as Node) : '';
          const body = this.singleStatementBlock(env, statement.body, label);
          lines.push(`for (${initCode}; ${test}; ${update}) {\n${indent(body)}\n}`);
          break;
        }
        case 'ForOfStatement': {          const left = unwrapTs(statement.left as Node);
          let name: string | undefined;
          let pattern: Node | undefined;
          if (left.type === 'VariableDeclaration') {
            const item = ((left.declarations as Node[] | undefined) ?? [])[0];
            const id = item === undefined ? undefined : unwrapTs(item.id as Node);
            if (id !== undefined && isIdentifier(id)) name = id.value;
            else if (id !== undefined) pattern = id;
          } else if (isIdentifier(left)) {
            name = left.value;
          }
          if (name === undefined && pattern === undefined) throw env.module.source.error('for...of needs an identifier or destructuring binding', statement.span.start);
          const binding = name ?? `__i${this.tempCounter++}`;
          const bindingLines: string[] = [];
          if (pattern !== undefined) this.destructureParameterLines(env, pattern, binding, bindingLines);
          env.jsLocals.add(binding);
          const right = this.lowerExpr(env, statement.right as Node);
          const body = this.singleStatementBlock(env, statement.body, label);
          const prefix = bindingLines.length === 0 ? '' : `${bindingLines.join('\n')}\n`;
          lines.push(`for (var ${binding} of ${right}) {\n${indent(prefix + body)}\n}`);
          break;
        }
        case 'ForInStatement': {
          const left = unwrapTs(statement.left as Node);
          let name: string | undefined;
          if (left.type === 'VariableDeclaration') {
            const item = ((left.declarations as Node[] | undefined) ?? [])[0];
            const id = item === undefined ? undefined : unwrapTs(item.id as Node);
            if (id !== undefined && isIdentifier(id)) name = id.value;
          } else if (isIdentifier(left)) {
            name = left.value;
          }
          if (name === undefined) throw env.module.source.error('for...in needs a single identifier binding', statement.span.start);
          env.jsLocals.add(name);
          const right = this.lowerExpr(env, statement.right as Node);
          const body = this.singleStatementBlock(env, statement.body, label);
          lines.push(`for (var ${name} in ${right}) {\n${indent(body)}\n}`);
          break;
        }
        case 'ReturnStatement': {
          const argument = statement.argument;
          const value = isNode(argument) ? this.lowerExpr(env, argument) : 'undefined';
          if (env.effect === true) {
            // An effect's returned function is its cleanup.
            lines.push(
              `var __cleanup = ${value};\nif (typeof __cleanup === 'function' && ctx.onCleanup) { ctx.onCleanup(__cleanup); }\nreturn __cleanup;`,
            );
          } else {
            lines.push(`return ${value};`);
          }
          break;
        }
        case 'ContinueStatement':
          lines.push('continue;');
          break;
        case 'BreakStatement':
          lines.push('break;');
          break;
        case 'ThrowStatement': {
          const argument = statement.argument as Node | undefined;
          lines.push(isNode(argument) ? `throw ${this.lowerExpr(env, argument)};` : 'throw undefined;');
          break;
        }
        case 'TryStatement': {
          const block = statement.block as Node | undefined;
          const tryBody = isNode(block) && block.type === 'BlockStatement'
            ? this.lowerStatements({ ...env, jsLocals: new Set(env.jsLocals) }, (block.stmts as Node[] | undefined) ?? [], label)
            : '';
          let catchCode = '';
          const handler = statement.handler as Node | undefined;
          if (isNode(handler)) {
            const param = handler.param as Node | undefined;
            let binding = '';
            if (isNode(param)) {
              const pattern = unwrapTs(param);
              if (isIdentifier(pattern)) {
                env.jsLocals.add(pattern.value);
                binding = `var ${pattern.value} = __err;\n`;
              } else {
                const bindingLines: string[] = [];
                this.destructureParameterLines(env, pattern, '__err', bindingLines);
                binding = `${bindingLines.join('\n')}\n`;
              }
            }
            const handlerBody = handler.body as Node | undefined;
            const body = isNode(handlerBody) && handlerBody.type === 'BlockStatement'
              ? this.lowerStatements({ ...env, jsLocals: new Set(env.jsLocals) }, (handlerBody.stmts as Node[] | undefined) ?? [], label)
              : '';
            catchCode = ` catch (__err) {\n${indent(binding + body)}\n}`;
          }
          let finallyCode = '';
          const finalizer = statement.finalizer as Node | undefined;
          if (isNode(finalizer) && finalizer.type === 'BlockStatement') {
            const body = this.lowerStatements({ ...env, jsLocals: new Set(env.jsLocals) }, (finalizer.stmts as Node[] | undefined) ?? [], label);
            finallyCode = ` finally {\n${indent(body)}\n}`;
          }
          lines.push(`try {\n${indent(tryBody)}\n}${catchCode}${finallyCode}`);
          break;
        }
        case 'FunctionDeclaration': {
          const nameNode = statement.identifier as Node | undefined;
          const name = isNode(nameNode) && typeof nameNode.value === 'string' ? nameNode.value : undefined;
          if (name === undefined) throw env.module.source.error('function declarations need a name', statement.span.start);
          env.jsLocals.add(name);
          lines.push(`var ${name} = ${this.lowerFunctionValue(env, statement)};`);
          break;
        }
        case 'BlockStatement': {
          lines.push(`{\n${indent(this.lowerStatements(env, (statement.stmts as Node[] | undefined) ?? [], label))}\n}`);
          break;
        }
        case 'TsTypeAliasDeclaration':
        case 'TsInterfaceDeclaration':
          break;
        default:
          throw env.module.source.error(`'${statement.type}' is not supported in a ${label} body (ES5, no async/await)`, statement.span.start);
      }
    }
    return lines.join('\n');
  }

  private singleStatementBlock(env: ComponentEnv, node: unknown, label: string): string {
    if (!isNode(node)) return '';
    const value = unwrapTs(node);
    if (value.type === 'BlockStatement') return this.lowerStatements(env, (value.stmts as Node[] | undefined) ?? [], label);
    return this.lowerStatements(env, [value], label);
  }

  // ------------------------------------------------------------------- JSX

  compileJsx(env: ComponentEnv, node: Node): string {
    const value = unwrapTs(node);
    if (value.type === 'JSXFragment') {
      const children = (value.children as Node[] | undefined) ?? [];
      const compiled = this.compileJsxChildren(env, children);
      if (compiled.length === 0) {
        throw env.module.source.error('a JSX fragment needs at least one child', value.span.start);
      }
      return compiled.length === 1 ? compiled[0]! : this.addNode({ kind: 'fragment', children: compiled });
    }
    if (value.type !== 'JSXElement') throw env.module.source.error(`expected JSX, got '${value.type}'`, value.span.start);
    const opening = value.opening as Node | undefined;
    if (!isNode(opening)) throw env.module.source.error('malformed JSX element', value.span.start);
    const nameNode = opening.name as Node | undefined;
    if (!isNode(nameNode)) throw env.module.source.error('malformed JSX element name', value.span.start);
    const name = this.jsxName(nameNode);
    if (name.startsWith('svg') && name !== 'svg' && !ELEMENT_TAGS.includes(name as never)) {
      throw env.module.source.error(`SVG element '${name}' is not lowered (only svg/path/use)`, nameNode.span.start);
    }
    const isIntrinsic = /^[a-z]/.test(name);
    if (!isIntrinsic) return this.compileComponentElement(env, value, opening, name);
    if (!(ELEMENT_TAGS as readonly string[]).includes(name)) {
      const alias = TAG_ALIASES[name];
      if (alias === undefined) {
        this.unsupportedTags.add(name);
        throw env.module.source.error(`tag '${name}' is not supported (whitelist: ${ELEMENT_TAGS.join(' ')})`, nameNode.span.start);
      }
      const location = env.module.source.location(nameNode.span.start);
      this.tagAliases.push({ from: name, to: alias, file: this.rel(env.module.file), line: location.line });
      this.notes.push(
        `${this.rel(env.module.file)}:${location.line}: tag <${name}> lowered to <${alias}> (no native control of its own; style comes from its class)`,
      );
      return this.compileIntrinsicElement(env, value, opening, alias);
    }
    return this.compileIntrinsicElement(env, value, opening, name);
  }

  private jsxName(nameNode: Node): string {
    if (nameNode.type === 'Identifier') return String(nameNode.value);
    if (nameNode.type === 'JSXMemberExpression' || nameNode.type === 'JSXNamespacedName') {
      throw new CompileError('member/namespaced JSX names are not lowered');
    }
    throw new CompileError(`unsupported JSX name '${nameNode.type}'`);
  }

  private compileIntrinsicElement(env: ComponentEnv, element: Node, opening: Node, tag: string): string {
    const attributes = this.lowerAttributes(env, (opening.attributes as Node[] | undefined) ?? [], false);
    const children = this.compileJsxChildren(env, (element.children as Node[] | undefined) ?? []);
    if (tag === 'use') {
      const href = attributes.props.href;
      if (typeof href !== 'string' || !href.startsWith('#')) {
        throw env.module.source.error('<use> needs a static href="#icon-name" to become an svgUse node', opening.span.start);
      }
      return this.addNode({
        kind: 'svgUse',
        icon: href.slice(1),
        ...(attributes.styleId === undefined ? {} : { style: attributes.styleId }),
      });
    }
    const props = attributes.props;
    const node: IrNode = {
      kind: 'element',
      tag: tag as never,
      ...(attributes.styleId === undefined ? {} : { style: attributes.styleId }),
      ...(attributes.anchorNameExpr === undefined ? {} : { anchorNameExpr: attributes.anchorNameExpr }),
      ...(attributes.positionAnchorExpr === undefined ? {} : { positionAnchorExpr: attributes.positionAnchorExpr }),
      ...(children.length === 0 ? {} : { children }),
      ...(Object.keys(attributes.events).length === 0 ? {} : { events: attributes.events }),
      ...(Object.keys(props).length === 0 ? {} : { props }),
      ...(attributes.keyValue === undefined ? {} : { key: attributes.keyValue }),
      ...(attributes.keyExpr === undefined ? {} : { keyExpr: attributes.keyExpr }),
      ...(attributes.refCallback === undefined ? {} : { refCallback: attributes.refCallback }),
    };
    const nodeId = this.addNode(node);
    if (attributes.refRequested) {
      const stored = this.nodes.get(nodeId);
      if (stored !== undefined && stored.kind === 'element') stored.ref = nodeId;
    }
    return nodeId;
  }

  /** True when the component comes from the native primitives package. */
  private isPrimitiveComponent(env: ComponentEnv, name: string): boolean {
    const binding = this.importBinding(env.module, name);
    return binding !== undefined && binding.record.specifier.includes('ui-primitives');
  }

  /** Lower a component prop value recursively, allowing `{node}` placeholders. */
  private lowerPropsValue(env: ComponentEnv, node: Node, depth = 0): IrPropsValue {
    if (depth > 64) throw env.module.source.error('nested prop value is deeper than 64 levels', node.span.start);
    const value = unwrapTs(node);
    if (isLiteralNode(value)) return literalToProp(value);
    if (isIdentifier(value) && value.value === 'undefined') return null;
    if (value.type === 'JSXElement' || value.type === 'JSXFragment') {
      const id = this.compileJsx(env, value);
      const location = env.module.source.location(value.span.start);
      this.deferredReactNodes.push({ kind: 'node', component: env.compId, file: this.rel(env.module.file), line: location.line });
      this.notes.push(`${this.rel(env.module.file)}:${location.line}: nested JSX prop lowered to node ${id}`);
      return { node: id };
    }
    if (value.type === 'ObjectExpression') {
      const out: Record<string, IrPropsValue> = {};
      for (const property of (value.properties as Node[] | undefined) ?? []) {
        if (property.type === 'KeyValueProperty') {
          const key = property.key as Node | undefined;
          const keyName = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
          if (keyName === undefined) throw env.module.source.error('nested prop keys must be static strings', (property.span?.start ?? 0));
          out[keyName] = this.lowerPropsValue(env, property.value as Node, depth + 1);
          continue;
        }
        if (property.type === 'Identifier') {
          out[String(property.value)] = { expr: this.addExpr(this.lowerIdentifier(env, property)) };
          continue;
        }
        throw env.module.source.error(`nested prop object property '${property.type}' is not lowered`, (property.span?.start ?? 0));
      }
      return out;
    }
    if (value.type === 'ArrayExpression') {
      return ((value.elements as (Node | null | undefined)[] | undefined) ?? []).map((element) => (
        isNode(element) ? this.lowerPropsValue(env, element, depth + 1) : null
      ));
    }
    return { expr: this.addExpr(this.lowerExpr(env, value)) };
  }

  private compileComponentElement(env: ComponentEnv, element: Node, opening: Node, name: string): string {
    if (this.actionCardComponents.has(env.compId) && env.propsNames.get(name) === 'Folded') {
      const attributes = this.lowerAttributes(env, (opening.attributes as Node[] | undefined) ?? [], true, name);
      return this.addNode({ kind: 'component', ref: 'NativeRenderContent', props: { ...attributes.props, content: { expr: this.addExpr('ctx.props.Folded') } } });
    }
    if (name === 'Fragment') {
      const binding = this.importBinding(env.module, name);
      if (binding !== undefined && binding.record.specifier === 'react' && binding.imported === 'Fragment') {
        const children = this.compileJsxChildren(env, (element.children as Node[] | undefined) ?? []);
        if (children.length === 0) throw env.module.source.error('Fragment needs at least one child', opening.span.start);
        return children.length === 1 ? children[0]! : this.addNode({ kind: 'fragment', children });
      }
    }
    // `const Views = useFactorySlot('views')` … `<Views foo={bar} />`: a Factory
    // local component position. The IR carries the position name plus the props
    // the definition component will receive once the factory renders it.
    const factoryLocal = env.factoryLocals?.get(this.keyOf(env, name));
    if (factoryLocal !== undefined) {
      const attributes = this.lowerAttributes(env, (opening.attributes as Node[] | undefined) ?? [], true, name);
      if (Object.keys(attributes.events).length > 0 || attributes.styleId !== undefined) {
        throw env.module.source.error(
          `factory local component '${name}' cannot take events or className at the element; put them on the component's root node`,
          opening.span.start,
        );
      }
      const children = this.compileJsxChildren(env, (element.children as Node[] | undefined) ?? []);
      if (children.length > 0) {
        throw env.module.source.error(`factory local component '${name}' cannot take JSX children`, opening.span.start);
      }
      const node: IrNode = {
        kind: 'slot',
        name: `factory:${factoryLocal}`,
        ...(Object.keys(attributes.props).length === 0 ? {} : { props: attributes.props }),
        ...(attributes.spreads.length === 0 ? {} : { spreads: attributes.spreads }),
        ...(attributes.keyValue === undefined ? {} : { key: attributes.keyValue }),
        ...(attributes.keyExpr === undefined ? {} : { keyExpr: attributes.keyExpr }),
      };
      return this.addNode(node);
    }
    // Official icon primitives (`IconInfoOutlineRegular`, 鈥? are artwork, not
    // components: the IR represents them as svgUse with a kebab-case icon name
    // that np-primitives resolves from assets/official.
    const iconName = this.iconPrimitiveName(env.module, name);
    if (iconName !== undefined) {
      const attributes = this.lowerAttributes(env, (opening.attributes as Node[] | undefined) ?? [], false, iconName);
      const children = this.compileJsxChildren(env, (element.children as Node[] | undefined) ?? []);
      if (children.length > 0) throw env.module.source.error(`icon '${name}' must not have children`, opening.span.start);
      if (Object.keys(attributes.events).length > 0) {
        throw env.module.source.error(`icon '${name}' cannot take event handlers (svgUse has no events)`, opening.span.start);
      }
      const node: IrNode = {
        kind: 'svgUse',
        icon: iconName,
        ...(attributes.styleId === undefined ? {} : { style: attributes.styleId }),
        ...(Object.keys(attributes.props).length === 0 ? {} : { props: attributes.props }),
        ...(attributes.keyValue === undefined ? {} : { key: attributes.keyValue }),
        ...(attributes.keyExpr === undefined ? {} : { keyExpr: attributes.keyExpr }),
      };
      return this.addNode(node);
    }
    const renderHelper = this.resolveLocalRenderHelper(env, name);
    if (renderHelper !== undefined) {
      const attributes = (opening.attributes as Node[] | undefined) ?? [];
      const children = this.compileJsxChildren(env, (element.children as Node[] | undefined) ?? []);
      if (children.length > 0) {
        throw env.module.source.error(
          `inline component '${name}' cannot take JSX children (IR v0 has no children prop for inlined functions)`,
          opening.span.start,
        );
      }
      const codes = new Map<string, string>();
      for (const attribute of attributes) {
        const attributeStart = (attribute as { span?: { start?: number } }).span?.start ?? opening.span.start;
        if (attribute.type !== 'JSXAttribute') {
          throw env.module.source.error(`inline component '${name}' supports only static JSX attributes`, attributeStart);
        }
        const attributeName = isNode(attribute.name as Node) && typeof (attribute.name as Node).value === 'string'
          ? String((attribute.name as Node).value)
          : undefined;
        if (attributeName === undefined) throw env.module.source.error(`inline component '${name}' has an unsupported attribute`, attributeStart);
        const rawValue = attribute.value as Node | null | undefined;
        if (!isNode(rawValue)) { codes.set(attributeName, 'true'); continue; }
        if (rawValue.type === 'StringLiteral') { codes.set(attributeName, JSON.stringify(String(rawValue.value ?? ''))); continue; }
        if (rawValue.type !== 'JSXExpressionContainer') {
          throw env.module.source.error(`inline component '${name}' attribute '${attributeName}' needs a string or {expression}`, attributeStart);
        }
        const expression = rawValue.expression as Node | undefined;
        if (!isNode(expression) || expression.type === 'JSXEmptyExpression') {
          throw env.module.source.error(`inline component '${name}' attribute '${attributeName}' is empty`, attributeStart);
        }
        codes.set(attributeName, this.lowerExpr(env, unwrapTs(expression)));
      }
      const params = functionParams(renderHelper.node);
      const bindings = new Map(env.paramBindings);
      const first = params[0] === undefined ? undefined : unwrapTs(params[0]!);
      if (first !== undefined && isIdentifier(first)) {
        const entries: string[] = [];
        for (const [key, code] of codes) entries.push(`${JSON.stringify(key)}: ${code}`);
        bindings.set(first.value, `({${entries.join(', ')}})`);
      } else if (first !== undefined && first.type === 'ObjectPattern') {
        for (const property of (first.properties as Node[] | undefined) ?? []) {
          if (property.type === 'AssignmentPatternProperty') {
            const key = property.key;
            const propName = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
            if (propName === undefined) throw env.module.source.error('inline component destructured keys must be static names', (property.span?.start ?? 0));
            const fallback = isNode(property.value as Node) ? this.lowerExpr(env, unwrapTs(property.value as Node)) : 'undefined';
            bindings.set(propName, codes.get(propName) ?? fallback);
            continue;
          }
          if (property.type === 'KeyValuePatternProperty') {
            const key = property.key;
            const propName = isNode(key) && typeof key.value === 'string' ? key.value : undefined;
            const local = unwrapTs(property.value as Node);
            if (propName === undefined || !isIdentifier(local)) throw env.module.source.error('inline component destructuring supports {name} / {name: local}', (property.span?.start ?? 0));
            bindings.set(local.value, codes.get(propName) ?? 'undefined');
            continue;
          }
          if (property.type === 'RestElement') {
            const argument = unwrapTs(property.argument as Node);
            if (!isIdentifier(argument)) throw env.module.source.error('inline component rest needs an identifier binding', (property.span?.start ?? 0));
            const entries: string[] = [];
            for (const [key, code] of codes) entries.push(`${JSON.stringify(key)}: ${code}`);
            bindings.set(argument.value, `({${entries.join(', ')}})`);
            continue;
          }
          throw env.module.source.error('inline component destructuring supports only {name} / {name: local}', (property.span?.start ?? 0));
        }
      }
      return this.compileFunctionRender(env, renderHelper, bindings, opening.span.start);
    }
    if (env.propsNames.get(name) === 'SessionProvider') {
      let target = 'undefined';
      let empty: string | undefined;
      for (const attribute of (opening.attributes as Node[] | undefined) ?? []) {
        if (attribute.type !== 'JSXAttribute') throw env.module.source.error('SessionProvider attributes must be explicit', (attribute.span?.start ?? 0));
        const key = String((attribute.name as Node).value);
        const value = attribute.value as Node | undefined;
        if (key === 'key') continue;
        if (key !== 'session' && key !== 'empty') throw env.module.source.error('unknown SessionProvider attribute ' + key, (attribute.span?.start ?? 0));
        if (value?.type !== 'JSXExpressionContainer' || !isNode(value.expression)) throw env.module.source.error('SessionProvider needs an expression for ' + key, (attribute.span?.start ?? 0));
        const expression = unwrapTs(value.expression as Node);
        if (key === 'session') target = this.lowerExpr(env, expression);
        else {
          if (!isFunctionNode(expression)) throw env.module.source.error('SessionProvider empty needs a render callback', (attribute.span?.start ?? 0));
          empty = this.compileFunctionRender(env, {module: env.module, node: expression}, new Map(env.paramBindings), (attribute.span?.start ?? 0));
        }
      }
      const content = this.compileJsxChildren(env, (element.children as Node[] | undefined) ?? []);
      const ready = content.length === 0 ? this.addNode({kind: 'text', value: ''}) : content.length === 1 ? content[0]! : this.addNode({kind: 'fragment', children: content});
      return this.addNode({kind: 'sessionArea', expr: this.addExpr('ctx.__sessionArea(' + target + ')'), children: empty === undefined ? [ready] : [ready, empty]});
    }
    // A PascalCase prop used as a JSX element is a React context provider (the
    // owner passes one in). Providers render only their children, so the IR
    // renders the child and records the provider as deferred context.
    if (/^[A-Z]/.test(name) && env.propsNames.has(name)) {
      const children = this.compileJsxChildren(env, (element.children as Node[] | undefined) ?? []);
      if (children.length !== 1) {
        throw env.module.source.error(
          `provider component '${name}' must wrap exactly one child so its content can be rendered (IR v0 has no provider node)`,
          opening.span.start,
        );
      }
      const location = env.module.source.location(opening.span.start);
      this.providerPassthrough.push({ name, file: this.rel(env.module.file), line: location.line });
      this.notes.push(
        `${this.rel(env.module.file)}:${location.line}: provider '${name}' lowered to its child (React context is not modelled)`,
      );
      return children[0]!;
    }
    // A component rendered inside a seated registration inherits the seat: the
    // official framework hands the slot props down, so props.useStore/actions
    // stay available in the subtree.
    const ref = this.componentFor(env.module, name, opening.span.start, false, env.storeSeat === true);
    const primitiveProps = this.isPrimitiveComponent(env, name) && this.options.reactNodeProps === true;
    const attributes = this.lowerAttributes(primitiveProps ? { ...env, allowNodeProps: true } : env, (opening.attributes as Node[] | undefined) ?? [], true, ref, this.isPrimitiveComponent(env, name));
    const children = this.compileJsxChildren(env, (element.children as Node[] | undefined) ?? []);
    const node: IrNode = {
      kind: 'component',
      ref,
      ...(Object.keys(attributes.props).length === 0 ? {} : { props: attributes.props }),
      ...(attributes.spreads.length === 0 ? {} : { spreads: attributes.spreads }),
      ...(children.length === 0 ? {} : { children }),
      ...(attributes.styleId === undefined ? {} : { style: attributes.styleId }),
      ...(attributes.anchorNameExpr === undefined ? {} : { anchorNameExpr: attributes.anchorNameExpr }),
      ...(attributes.positionAnchorExpr === undefined ? {} : { positionAnchorExpr: attributes.positionAnchorExpr }),
      ...(attributes.refCallback === undefined ? {} : { refCallback: attributes.refCallback }),
      ...(Object.keys(attributes.events).length === 0 ? {} : { events: attributes.events }),
      ...(attributes.keyValue === undefined ? {} : { key: attributes.keyValue }),
      ...(attributes.keyExpr === undefined ? {} : { keyExpr: attributes.keyExpr }),
    };
    return this.addNode(node);
  }

  /**
   * `IconChevronDownOutlineRegular` 鈫?`chevron-down-outline-regular`, the name
   * np-primitives uses for `assets/official` artwork. Only primitives icon
   * imports are rewritten; a local component called `IconX` stays a component.
   */
  private iconPrimitiveName(module: ModuleInfo, localName: string): string | undefined {
    const binding = this.importBinding(module, localName);
    if (binding === undefined || !this.isPrimitivesSpecifier(binding.record.specifier)) return undefined;
    const imported = binding.imported;
    if (!/^Icon[A-Z]/.test(imported)) return undefined;
    const stem = imported.slice(4);
    return stem
      .replace(/([a-z0-9])([A-Z])/g, '$1-$2')
      .replace(/([A-Z]+)([A-Z][a-z])/g, '$1-$2')
      .toLowerCase();
  }

  private lowerAttributes(env: ComponentEnv, attributes: Node[], forComponent: boolean, componentLabel = 'component', nativeRef = false): {
    props: IrProps;
    spreads: string[];
    events: Partial<Record<EventName, string>>;
    styleId?: string;
    anchorNameExpr?: string;
    positionAnchorExpr?: string;
    keyValue?: string;
    keyExpr?: string;
    refRequested?: boolean;
    refCallback?: string;
  } {
    const props: IrProps = {};
    const spreads: string[] = [];
    const events: Partial<Record<EventName, string>> = {};
    let styleId: string | undefined;
    let anchorNameExpr: string | undefined;
    let positionAnchorExpr: string | undefined;
    let keyValue: string | undefined;
    let keyExpr: string | undefined;
    let refRequested = false;
    let refCallback: string | undefined;
    for (const attribute of attributes) {
      if (attribute.type === 'SpreadElement') {
        const spreadAt = attribute.span?.start ?? 0;
        if (!forComponent) {
          const location = env.module.source.location(spreadAt);
          this.notes.push(`${this.rel(env.module.file)}:${location.line}: spread attributes on DOM elements dropped (IR v0 has static props only)`);
          this.noteApproximation('spread-dropped', `${this.rel(env.module.file)}:${location.line}: DOM spread`);
          continue;
        }
        const spread = jsxSpreadExpression(attribute);
        if (spread === undefined) throw env.module.source.error('spread attribute needs an expression', spreadAt);
        spreads.push(this.addExpr(this.lowerExpr(env, spread)));
        continue;
      }
      if (attribute.type === 'JSXAttribute') {
        const nameNode = attribute.name as Node | undefined;
        if (!isNode(nameNode) || attribute.name === undefined) throw env.module.source.error('malformed JSX attribute', (attribute.span?.start ?? 0));
        const attributeName = nameNode.type === 'Identifier' ? String(nameNode.value) : String((nameNode as { value?: unknown }).value ?? '');
        const rawValue = attribute.value as Node | null | undefined;
        // Events.
        if (attributeName.startsWith('on')) {
          if (!(EVENT_NAMES as readonly string[]).includes(attributeName)) {
            const mapped = CALLBACK_PROP_EVENTS[componentLabel]?.[attributeName];
            if (forComponent && mapped !== undefined) {
              if (!isNode(rawValue)) throw env.module.source.error(`callback prop '${attributeName}' needs a handler`, (attribute.span?.start ?? 0));
              if (events[mapped] !== undefined) {
                throw env.module.source.error(
                  `both '${attributeName}' and another prop map to event '${mapped}' on '${componentLabel}'; only one handler per node event is supported`,
                  (attribute.span?.start ?? 0),
                );
              }
              events[mapped] = this.mappedCallbackHandler(env, rawValue, mapped, (attribute.span?.start ?? 0));
              continue;
            }
            if (forComponent) {
              const location = env.module.source.location((attribute.span?.start ?? 0));
              this.deferredCallbackProps.push({
                name: attributeName,
                component: componentLabel,
                file: this.rel(env.module.file),
                line: location.line,
              });
              this.notes.push(`${this.rel(env.module.file)}:${location.line}: callback prop '${attributeName}' on '${componentLabel}' omitted (no event mapping; recorded in coverage)`);
              continue;
            }
            const droppable = ['onError', 'onLoad', 'onSubmit', 'onInput', 'onScroll', 'onMouseDown', 'onMouseUp', 'onMouseEnter', 'onMouseLeave', 'onPointerDownCapture', 'onPointerUpCapture', 'onPointerMove', 'onPointerDown', 'onPointerUp', 'onContextMenu', 'onFocusCapture', 'onBlurCapture', 'onKeyDownCapture', 'onKeyUp', 'onKeyPress', 'onWheel', 'onDragStart', 'onDragOver', 'onDrop', 'onTransitionEnd', 'onTransitionStart', 'onTransitionRun', 'onTransitionCancel', 'onAnimationEnd', 'onAnimationStart', 'onAnimationIteration'];
            if (droppable.includes(attributeName)) {
              const location = env.module.source.location((attribute.span?.start ?? 0));
              this.notes.push(`${this.rel(env.module.file)}:${location.line}: event '${attributeName}' has no native dispatch; dropped (recorded in coverage)`);
              this.noteApproximation('event-dropped', `${this.rel(env.module.file)}:${location.line}: ${attributeName}`);
              continue;
            }
            throw env.module.source.error(
              `event '${attributeName}' is not dispatchable by the native runtime (allowed: ${EVENT_NAMES.join(' ')})`,
              (attribute.span?.start ?? 0),
            );
          }
          const eventName = attributeName as EventName;
          if (!isNode(rawValue)) {
            throw env.module.source.error(`event '${attributeName}' needs a handler function`, (attribute.span?.start ?? 0));
          }
          events[eventName] = this.eventAttributeHandler(env, rawValue, eventName, (attribute.span?.start ?? 0));
          continue;
        }
        if (attributeName === 'className') {
          if (!isNode(rawValue)) throw env.module.source.error('className needs a value', (attribute.span?.start ?? 0));
          styleId = this.resolveClassName(env, rawValue, (attribute.span?.start ?? 0));
          continue;
        }
        if (attributeName === 'style') {
          const expression = isNode(rawValue) && rawValue.type === 'JSXExpressionContainer' ? unwrapTs(rawValue.expression as Node) : undefined;
          if (!isNode(expression) || expression.type !== 'ObjectExpression') throw env.module.source.error('style supports only an object with anchorName or positionAnchor expressions', (attribute.span?.start ?? 0));
          for (const property of (expression.properties as Node[] | undefined) ?? []) {
            const key = property.type === 'KeyValueProperty' ? property.key as Node : property;
            const name = typeof key.value === 'string' ? key.value : '';
            if (name.startsWith('--')) {
              // A CSS custom property set from a render value (a panel width, a
              // measured height): IR style is build-time data and has no seat for
              // it, so the declaration is dropped and recorded rather than
              // silently rendered at the stylesheet's own value.
              const line = this.lineOf(env.module, (property.span?.start ?? 0));
              this.skippedStyleDeclarations.push({ property: name, file: this.rel(env.module.file), line });
              this.notes.push(
                `${this.rel(env.module.file)}:${line}: inline style custom property '${name}' dropped (IR style is static; the stylesheet's own value applies)`,
              );
              continue;
            }
            if (name !== 'anchorName' && name !== 'positionAnchor') throw env.module.source.error('style only lowers anchorName and positionAnchor', (property.span?.start ?? 0));
            const value = property.type === 'KeyValueProperty' ? unwrapTs(property.value as Node) : property;
            const expr = this.addExpr(this.lowerExpr(env, value));
            if (name === 'anchorName') anchorNameExpr = expr;
            else positionAnchorExpr = expr;
          }
          continue;
        }
        if (attributeName === 'key') {
          if (isNode(rawValue) && rawValue.type === 'StringLiteral') {
            keyValue = String(rawValue.value);
            continue;
          }
          if (isNode(rawValue) && rawValue.type === 'NumericLiteral') {
            keyValue = String(rawValue.value);
            continue;
          }
          if (isNode(rawValue) && rawValue.type === 'JSXExpressionContainer') {
            const expression = rawValue.expression as Node | undefined;
            if (isNode(expression) && expression.type !== 'JSXEmptyExpression') {
              keyExpr = this.addExpr(this.lowerExpr(env, unwrapTs(expression)));
              continue;
            }
          }
          this.notes.push(
            `${this.rel(env.module.file)}:${env.module.source.location((attribute.span?.start ?? 0)).line}: key needs a string literal, number literal or {expression}; omitted and recorded in coverage`,
          );
          continue;
        }
        if (attributeName === 'ref') {
          if (forComponent && !nativeRef) {
            throw env.module.source.error(
              'ref on a component cannot be sunk to the element it renders at compile time; put ref on the element explicitly',
              (attribute.span?.start ?? 0),
            );
          }
          if (!isNode(rawValue)) throw env.module.source.error('ref needs a value', (attribute.span?.start ?? 0));
          const expression = rawValue.type === 'JSXExpressionContainer' ? unwrapTs(rawValue.expression as Node) : unwrapTs(rawValue);
          if (isFunctionNode(expression)) {
            const params = functionParams(expression);
            const paramNode = params[0] === undefined ? undefined : unwrapTs(params[0]!);
            const paramName = paramNode !== undefined && isIdentifier(paramNode) ? paramNode.value : 'el';
            const body = functionExpressionBody(expression);
            if (body === null) throw env.module.source.error('ref callback needs a body', (attribute.span?.start ?? 0));
            refCallback = this.compileHandler(env, body, paramName, 'ref callback', 'ev.ref');
            continue;
          }
          if (isIdentifier(expression)) {
            if (env.itemNames !== null) {
              throw env.module.source.error('ref inside a list template has no per-item handle in IR v0', (attribute.span?.start ?? 0));
            }
            const key = this.keyOf(env, expression.value);
            if (nativeRef) {
              const ref = env.refs.get(key);
              if (ref === undefined) throw env.module.source.error('native primitive ref must be a useRef binding', (attribute.span?.start ?? 0));
              refCallback = this.addHandler(`function (ctx, ev) { return ctx.setState(${ref.slot}, { current: ev.mounted === false ? null : ev.ref }); }`);
              continue;
            }
            env.handleRefs ??= new Set();
            env.handleRefs.add(key);
            refRequested = true;
            continue;
          }
          throw env.module.source.error('ref must be a callback function or an identifier handle', (attribute.span?.start ?? 0));
        }
        const propValue = this.attributeValue(env, rawValue, (attribute.span?.start ?? 0), attributeName, forComponent);
        props[attributeName] = propValue;
        continue;
      }
      throw env.module.source.error(`JSX attribute '${attribute.type}' is not supported`, (attribute.span?.start ?? 0));
    }
    return {
      props, spreads, events,
      ...(styleId === undefined ? {} : { styleId }),
      ...(anchorNameExpr === undefined ? {} : { anchorNameExpr }),
      ...(positionAnchorExpr === undefined ? {} : { positionAnchorExpr }),
      ...(keyValue === undefined ? {} : { keyValue }),
      ...(keyExpr === undefined ? {} : { keyExpr }),
      ...(refRequested ? { refRequested: true } : {}),
      ...(refCallback === undefined ? {} : { refCallback }),
    };
  }

  private attributeValue(env: ComponentEnv, rawValue: Node | null | undefined, at: number, name: string, allowNode = false): IrPropValue {
    if (!isNode(rawValue)) return true;
    if (rawValue.type === 'StringLiteral') return String(rawValue.value ?? '');
    if (rawValue.type !== 'JSXExpressionContainer') {
      throw env.module.source.error(`attribute '${name}' needs a string literal or {expression}`, at);
    }
    const expression = rawValue.expression as Node | undefined;
    if (!isNode(expression)) return true;
    if (expression.type === 'JSXEmptyExpression') throw env.module.source.error(`attribute '${name}' has an empty expression`, at);
    const value = unwrapTs(expression);
    if (isLiteralNode(value)) return literalToProp(value);
    if (value.type === 'JSXElement' || value.type === 'JSXFragment') {
      if (!allowNode) {
        throw env.module.source.error(
          `JSX in attribute '${name}' on a DOM element has no IR v0 representation; pass it to a component prop instead`,
          value.span.start,
        );
      }
      // A JSX value in a component prop position: the runtime materialises the
      // referenced node into a native element for that prop.
      const nodeId = this.compileJsx(env, value);
      const location = env.module.source.location(at);
      this.deferredReactNodes.push({ kind: 'node', component: env.compId, file: this.rel(env.module.file), line: location.line });
      this.notes.push(
        `${this.rel(env.module.file)}:${location.line}: JSX prop '${name}' lowered to node ${nodeId} (runtime materialises it for the primitive)`,
      );
      return { node: nodeId };
    }
    if (isIdentifier(value)) {
      const bound = env.jsxLocals.get(this.keyOf(env, value.value));
      if (bound !== undefined) return { node: bound };
    }
    if (env.allowNodeProps === true && (value.type === 'ObjectExpression' || value.type === 'ArrayExpression')) {
      return this.lowerPropsValue(env, value) as IrPropValue;
    }
    return { expr: this.addExpr(this.lowerExpr(env, value)) };
  }

  private compileEventAttribute(env: ComponentEnv, rawValue: Node, at: number, eventName?: EventName): string {
    let fn: Node | undefined;
    if (rawValue.type === 'JSXExpressionContainer') {
      const expression = rawValue.expression as Node | undefined;
      if (!isNode(expression)) throw env.module.source.error('event handler expression is empty', at);
      const value = unwrapTs(expression);
      if (isFunctionNode(value)) fn = value;
      else if (isIdentifier(value)) {
        fn = this.localFunctionNode(env, value.value);
        if (fn === undefined) {
          throw env.module.source.error(`event handler '${value.value}' must be an inline function or a local function declaration`, value.span.start);
        }
      } else {
        throw env.module.source.error(`event handler '${value.type}' is not lowered (inline function required)`, value.span.start);
      }
    } else {
      throw env.module.source.error('event handlers must be written as {() => ...} expressions', at);
    }
    const body = fn.body as Node | undefined;
    if (!isNode(body) || body.type !== 'BlockStatement') {
      // Concise arrow: `() => setX(true)`.
      const concise = functionExpressionBody(fn);
      if (concise === null) throw env.module.source.error('event handler needs a block or expression body', fn.span.start);
      const scoped: ComponentEnv = { ...env, eventParam: null, eventValueExpr: 'ev', inHandler: true, jsLocals: new Set(env.jsLocals) };
      const code = this.lowerExpr(scoped, concise);
      return this.addHandler(`function (ctx, ev, evt2) {\n  ${HANDLER_PROLOGUE}\n  ${code};\n}`);
    }
    const params = functionParams(fn);
    const eventParam = params.length > 0 ? this.bindingName(unwrapTs(params[0]!)) : null;
    // `onChange={(enabled) => ...}` receives the control's value; handlers that
    // name their parameter `event`/`e`/`ev` receive the whole event record.
    const wantsEvent = eventParam === 'event' || eventParam === 'e' || eventParam === 'ev';
    const valueExpr = eventName === 'onChange' && eventParam !== null && !wantsEvent ? 'ev.value' : 'ev';
    return this.compileHandler(env, body, eventParam, 'event handler', valueExpr);
  }

  /** Resolve a static `className` expression to one style id (CSS Modules only). */
  private resolveClassName(env: ComponentEnv, rawValue: Node, at: number): string {
    let value = rawValue.type === 'JSXExpressionContainer' ? unwrapTs(rawValue.expression as Node) : unwrapTs(rawValue);
    if (value.type === 'ConditionalExpression') {
      const consequent = unwrapTs(value.consequent as Node);
      const alternate = value.alternate as Node | undefined;
      const isNothing = (node: Node | undefined): boolean => node === undefined
        || (isIdentifier(node) && node.value === 'undefined') || node.type === 'NullLiteral';
      value = isNothing(consequent) && isNode(alternate) ? unwrapTs(alternate) : consequent;
      this.noteApproximation('className-conditional', `${this.rel(env.module.file)}: conditional className kept its non-empty branch`);
    }
    if ((value.type === 'LogicalExpression' || value.type === 'BinaryExpression') && ['&&', '||'].includes(String(value.operator))) {
      value = unwrapTs(value.right as Node);
      this.noteApproximation('className-conditional', `${this.rel(env.module.file)}: conditional className kept its class branch`);
    }
    if (value.type === 'StringLiteral') {
      throw env.module.source.error(`className "${String(value.value)}" is a global class; only CSS Modules classes (css.x) are lowered`, value.span.start);
    }
    const classes: { module: CssModuleResult; className: string }[] = [];
    if (value.type === 'CallExpression') {
      const callee = unwrapTs(value.callee as Node);
      const binding = isIdentifier(callee) ? this.importBinding(env.module, callee.value) : undefined;
      if (isIdentifier(callee) && (binding?.record.specifier === 'clsx' || callee.value === 'clsx')) {
        const conditional: boolean[] = [];
        const collect = (node: Node, isConditional: boolean): void => {
          const entry = unwrapTs(node);
          if (entry.type === 'MemberExpression') {
            classes.push(this.classReference(env, entry));
            conditional.push(isConditional);
            return;
          }
          if ((entry.type === 'LogicalExpression' || entry.type === 'BinaryExpression') && ['&&', '||'].includes(String(entry.operator))) {
            collect(entry.right as Node, true);
            return;
          }
          if (entry.type === 'ConditionalExpression') {
            collect(entry.consequent as Node, true);
            collect(entry.alternate as Node, true);
            return;
          }
          throw env.module.source.error('clsx() arguments must be css.<class> members (optionally behind && / ternary)', entry.span.start);
        };
        for (const argument of callArguments(value)) collect(argument, false);
        if (conditional.some(Boolean)) {
          this.notes.push(`${this.rel(env.module.file)}: clsx() conditional classes merged unconditionally (IR v0 has one style per node)`);
          this.noteApproximation('clsx-conditional-merge', `${this.rel(env.module.file)}: clsx() conditional classes merged unconditionally`);
        }
      } else {
        throw env.module.source.error('className call is not a css.<class> reference', value.span.start);
      }
    }
    if (classes.length > 0) {
      if (classes.length === 1) {
        const styleId = classes[0]!.module.classes.get(classes[0]!.className);
        if (styleId === undefined) {
          this.noteApproximation('unknown-css-class', `${this.rel(env.module.file)}: class '${classes[0]!.className}' has no rule; empty style`);
          const id = `s${this.styleCounter++}`;
          this.styles.set(id, {});
          this.classNamesByStyle.set(id, new Set([classes[0]!.className]));
          return id;
        }
        return styleId;
      }
      const merged: IrStyle = {};
      for (const entry of classes) {
        const styleId = entry.module.classes.get(entry.className);
        if (styleId === undefined) {
          this.noteApproximation('unknown-css-class', `${this.rel(env.module.file)}: class '${entry.className}' has no rule; skipped`);
          continue;
        }
        mergeStyle(merged, this.styles.get(styleId)!);
      }
      const composedId = `s${this.styleCounter++}`;
      this.styles.set(composedId, merged);
      this.classNamesByStyle.set(composedId, new Set(classes.map((entry) => entry.className)));
      return composedId;
    }
    if (value.type === 'TemplateLiteral') {
      const quasis = (value.quasis as Node[] | undefined) ?? [];
      const expressions = (value.expressions as Node[] | undefined) ?? [];
      for (const quasi of quasis) {
        const text = String((quasi.cooked ?? quasi.raw ?? '') as string).trim();
        if (text !== '') {
          throw env.module.source.error(`className template literal contains non-class text '${text}'`, value.span.start);
        }
      }
      for (const expression of expressions) {
        classes.push(this.classReference(env, unwrapTs(expression)));
      }
    } else if (value.type === 'Identifier') {
      throw env.module.source.error(`className '${value.value}' must be a css.<class> member or template of them`, at);
    } else {
      classes.push(this.classReference(env, value));
    }
    if (classes.length === 0) throw env.module.source.error('className resolved to no class', at);
    const primary = classes[0]!;
    if (classes.length === 1) {
      const styleId = primary.module.classes.get(primary.className);
      if (styleId === undefined) {
        this.noteApproximation('unknown-css-class', `${this.rel(env.module.file)}: class '${primary.className}' has no rule; empty style`);
        const id = `s${this.styleCounter++}`;
        this.styles.set(id, {});
        this.classNamesByStyle.set(id, new Set([primary.className]));
        return id;
      }
      return styleId;
    }
    // Compose several classes by merging their styles (CSS Module composition).
    const merged: IrStyle = {};
    for (const entry of classes) {
      const styleId = entry.module.classes.get(entry.className);
      if (styleId === undefined) {
        this.noteApproximation('unknown-css-class', `${this.rel(env.module.file)}: class '${entry.className}' has no rule; skipped`);
        continue;
      }
      mergeStyle(merged, this.styles.get(styleId)!);
    }
    const composedId = `s${this.styleCounter++}`;
    this.styles.set(composedId, merged);
    this.classNamesByStyle.set(composedId, new Set(classes.map((entry) => entry.className)));
    return composedId;
  }

  private classReference(env: ComponentEnv, node: Node): { module: CssModuleResult; className: string } {
    if (node.type !== 'MemberExpression') {
      throw env.module.source.error('className supports only css.<class> references', node.span.start);
    }
    const object = unwrapTs(node.object as Node);
    let className = propertyName(node);
    if (className === undefined) {
      const property = node.property as Node | undefined;
      const expression = property?.type === 'Computed' ? (property.expression as Node | undefined) : property;
      if (isNode(expression)) {
        const value = unwrapTs(expression);
        if (value.type === 'StringLiteral' || value.type === 'NumericLiteral') {
          className = String(value.value);
        } else if (value.type === 'TemplateLiteral' && ((value.expressions as Node[] | undefined) ?? []).length === 0) {
          const quasis = (value.quasis as Node[] | undefined) ?? [];
          className = String((quasis[0]?.cooked ?? quasis[0]?.raw ?? '') as string);
        } else {
          try {
            const code = this.lowerExpr(env, value);
            const literal = /^"([^"]*)"$/.exec(code) ?? /^'([^']*)'$/.exec(code);
            if (literal !== null) className = literal[1];
          } catch {
            className = undefined;
          }
        }
      }
    }
    if (!isIdentifier(object) || className === undefined) {
      throw env.module.source.error('className supports only css.<class> references', node.span.start);
    }
    const binding = this.importBinding(env.module, object.value);
    if (binding === undefined || !binding.record.specifier.endsWith('.module.css')) {
      throw env.module.source.error(`'${object.value}' is not a CSS Modules import`, object.span.start);
    }
    const css = this.cssModuleFor(env.module, binding.record.specifier, object.span.start);
    return { module: css.module, className };
  }

  private compileJsxChildren(env: ComponentEnv, children: Node[]): string[] {
    const result: string[] = [];
    for (const child of children) {
      if (child.type === 'JSXText') {
        const text = normalizeJsxText(String(child.value ?? ''));
        if (text !== '') result.push(this.addText(text));
        continue;
      }
      // swc keeps element children as JSXElement/JSXFragment (not wrapped in a container).
      if (child.type === 'JSXElement' || child.type === 'JSXFragment') {
        result.push(this.compileJsx(env, child));
        continue;
      }
      if (child.type === 'JSXExpressionContainer') {
      const expression = child.expression as Node | undefined;
      if (!isNode(expression) || expression.type === 'JSXEmptyExpression') continue;
      this.compileChildExpression(env, unwrapTs(expression), result);
      continue;
      }
      throw env.module.source.error(`JSX child '${child.type}' is not supported`, child.span.start);
    }
    return result;
  }

  private compileChildExpression(env: ComponentEnv, expression: Node, result: string[]): void {
    if (expression.type === 'NumericLiteral') {
      result.push(this.addText(String(literalValue(expression))));
      return;
    }
    if (expression.type === 'TemplateLiteral') {
      const expressions = (expression.expressions as Node[] | undefined) ?? [];
      if (expressions.length === 0) {
        const quasis = (expression.quasis as Node[] | undefined) ?? [];
        result.push(this.addText(String((quasis[0]?.cooked ?? quasis[0]?.raw ?? '') as string)));
        return;
      }
      result.push(this.addNode({ kind: 'text', expr: this.addExpr(this.lowerExpr(env, expression)) }));
      return;
    }
    if (expression.type === 'CallExpression') {
      const callee = unwrapTs(expression.callee as Node);
      if (callee.type === 'MemberExpression' && propertyName(callee) === 'map') {
        result.push(this.compileList(env, expression, callee));
        return;
      }
    }
    result.push(this.compileRenderValue(env, expression));
  }

  /** Kept for callers that need the old "nothing or element" branch rule. */
  private emptyForBranch(env: ComponentEnv, branch: Node, at: number): string | null {
    if (branch.type === 'NullLiteral') return null;
    if (branch.type === 'BooleanLiteral' && branch.value === false) return null;
    if (branch.type === 'Identifier' && branch.value === 'undefined') return null;
    throw env.module.source.error(
      'a conditional JSX child needs an element or null in each branch (text branches become dynamic text instead)',
      at,
    );
  }

  private compileList(env: ComponentEnv, call: Node, callee: Node): string {
    const args = callArguments(call);
    let callback = args.length > 0 ? unwrapTs(args[0]!) : undefined;
    if (callback !== undefined && !isFunctionNode(callback) && isIdentifier(callback)) {
      const helper = this.resolveLocalFunction(env.module, callback.value);
      if (helper !== undefined) {
        let candidate = helper.node;
        if (candidate.type === 'VariableDeclaration') {
          const declaration = ((candidate.declarations as Node[] | undefined) ?? [])[0];
          const init = declaration?.init;
          if (isNode(init)) candidate = unwrapTs(init);
        }
        if (isFunctionNode(candidate)) callback = candidate;
      }
    }
    if (callback === undefined || !isFunctionNode(callback)) {
      const itemsExprFallback = this.lowerExpr(env, callee.object as Node);
      this.noteApproximation('list-callback-dropped', `${this.rel(env.module.file)}: items.map callback could not be inlined; list items render empty`);
      return this.addNode({ kind: 'list', expr: this.addList(this.addListCode(itemsExprFallback)), children: [this.addText('')] });
    }
    const params = functionParams(callback);
    if (params.length === 0) throw env.module.source.error('items.map callback needs an item parameter', callback.span.start);
    const first = unwrapTs(params[0]!);
    const itemBindings = new Map<string, string>();
    let itemName = 'item';
    if (isIdentifier(first)) itemName = first.value;
    else if (first.type === 'ArrayPattern') {
      for (const [index, element] of ((first.elements as (Node | null | undefined)[] | undefined) ?? []).entries()) {
        if (!isNode(element)) continue;
        const local = unwrapTs(element);
        if (local.type === 'RestElement') {
          const argument = unwrapTs(local.argument as Node);
          if (isIdentifier(argument)) itemBindings.set(this.keyOf(env, argument.value), `ctx.item.slice(${index})`);
          continue;
        }
        if (isIdentifier(local)) itemBindings.set(this.keyOf(env, local.value), `ctx.item[${index}]`);
      }
    } else if (first.type === 'ObjectPattern') {
      for (const property of ((first.properties as Node[] | undefined) ?? [])) {
        if (property.type !== 'KeyValuePatternProperty' && property.type !== 'Property') continue;
        const key = property.key as Node | undefined;
        const value = unwrapTs(property.value as Node);
        if (!isNode(key) || !isIdentifier(value)) continue;
        itemBindings.set(this.keyOf(env, value.value), `ctx.item[${JSON.stringify(String(key.value))}]`);
      }
    } else {
      throw env.module.source.error('items.map callback item must be an identifier or destructuring pattern', first.span.start);
    }
    const indexNode = params[1] === undefined ? undefined : unwrapTs(params[1]);
    const indexName = indexNode !== undefined && isIdentifier(indexNode) ? indexNode.value : 'index';
    const body = functionExpressionBody(callback);
    if (body === null) {
      const itemsExprFallback = this.lowerExpr(env, callee.object as Node);
      this.noteApproximation('list-callback-dropped', `${this.rel(env.module.file)}: items.map block-body callback not inlined; list items render empty`);
      return this.addNode({ kind: 'list', expr: this.addList(this.addListCode(itemsExprFallback)), children: [this.addText('')] });
    }
    const bodyValue = unwrapTs(body);
    if (bodyValue.type !== 'JSXElement' && bodyValue.type !== 'JSXFragment') {
      const itemsExprFallback = this.lowerExpr(env, callee.object as Node);
      this.noteApproximation('list-callback-dropped', `${this.rel(env.module.file)}: items.map callback does not return JSX; list items render empty`);
      return this.addNode({ kind: 'list', expr: this.addList(this.addListCode(itemsExprFallback)), children: [this.addText('')] });
    }
    const itemsExpr = this.lowerExpr(env, callee.object as Node);
    const itemEnv: ComponentEnv = { ...env, itemNames: { item: itemName, index: indexName }, itemBindings };
    const itemRoot = this.compileJsx(itemEnv, bodyValue);
    return this.addNode({ kind: 'list', expr: this.addList(this.addListCode(itemsExpr)), children: [itemRoot], item: 'item', index: 'index' });
  }

  private addListCode(code: string): string {
    return `function (ctx) { return ${code}; }`;
  }

  // ----------------------------------------------------------------- output

  /**
   * Resolve `currentColor` markers against the color the element inherits.
   *
   * IR v0 styles are per CSS class, not per element, so the inherited color is
   * taken from the nearest styled ancestor in the compiled IR tree; a class with
   * no styled ancestor inherits the host document's text color, which the theme
   * snapshot carries as `--dsw-alias-label-primary`. When the same class is used
   * under ancestors with different colors the style cannot carry both values,
   * so the compile fails at the declaration instead of picking one.
   */
  private resolveCurrentColors(): void {
    const rootColor = this.rootTextColor();
    const usages = new Map<string, string[]>();
    const parentOf = new Map<string, string>();
    for (const [nodeId, node] of this.nodes) {
      const styleId = (node as { style?: string }).style;
      if (styleId !== undefined) {
        const list = usages.get(styleId) ?? [];
        list.push(nodeId);
        usages.set(styleId, list);
      }
      for (const child of (node as { children?: string[] }).children ?? []) parentOf.set(child, nodeId);
    }

    for (const [styleId, style] of this.styles) {
      const markers: string[] = [];
      collectCurrentColorMarkers(style, markers, true);
      if (markers.length === 0) continue;
      const at = (parseCurrentColorMarker(markers[0]!) ?? { file: '<style>', line: 1, column: 1 });
      const ownColor = typeof style.color === 'string' && !isCurrentColorMarker(style.color) ? style.color : undefined;
      const context = ownColor ?? this.inheritedColorFor(styleId, usages.get(styleId) ?? [], parentOf, rootColor, at);
      // Base values resolve to the block's own color (or the inherited one);
      // each state patch then resolves against its own `color` when it sets one.
      replaceCurrentColorMarkers(style, context, false);
      for (const patch of Object.values(style.states ?? {})) {
        if (patch === undefined) continue;
        const patchColor = typeof patch.color === 'string' && !isCurrentColorMarker(patch.color) ? patch.color : undefined;
        replaceCurrentColorMarkers(patch, patchColor ?? context, false);
      }
    }
  }

  /** The host document's text color: what a plugin root inherits when no ancestor sets `color`. */
  private rootTextColor(): string | undefined {
    try {
      return this.resolver.color('var(--dsw-alias-label-primary)', { file: '<theme>', line: 1, column: 1 });
    } catch {
      return undefined;
    }
  }

  private inheritedColorFor(
    styleId: string,
    usages: string[],
    parentOf: Map<string, string>,
    rootColor: string | undefined,
    at: { file: string; line: number; column: number },
  ): string {
    const resolveOne = (nodeId: string): string | undefined => {
      let cursor = parentOf.get(nodeId);
      while (cursor !== undefined) {
        const parentStyleId = (this.nodes.get(cursor) as { style?: string } | undefined)?.style;
        if (parentStyleId !== undefined) {
          const parentColor = this.styles.get(parentStyleId)?.color;
          if (typeof parentColor === 'string' && !isCurrentColorMarker(parentColor)) return parentColor;
        }
        cursor = parentOf.get(cursor);
      }
      return rootColor;
    };
    const colors = new Set<string>();
    for (const nodeId of usages) {
      const color = resolveOne(nodeId);
      if (color === undefined) {
        throw new CompileError(
          'currentColor has no inherited color here: no ancestor style sets color and the theme snapshot has no '
            + '--dsw-alias-label-primary root text color',
          [at],
        );
      }
      colors.add(color);
    }
    if (colors.size === 0) {
      if (rootColor === undefined) {
        throw new CompileError(
          'currentColor has no inherited color here: the class is never used and the theme snapshot has no '
            + '--dsw-alias-label-primary root text color',
          [at],
        );
      }
      return rootColor;
    }
    if (colors.size > 1) {
      throw new CompileError(
        `currentColor resolves to different inherited colors (${[...colors].join(', ')}) for class `
          + `'${this.styleClassNames.get(styleId) ?? styleId}'; set an explicit color on this class`,
        [at],
      );
    }
    return [...colors][0]!;
  }

  /**
   * Layout constraints the runtime imposes beyond IR schema validation:
   * `position:absolute` targets the direct parent's padding box (not the
   * nearest positioned ancestor), and `display:contents` drops the element's
   * own style box. Fix the direct parent when possible, otherwise fail loudly.
   */
  private finalizeLayout(): void {
    if (this.layoutFinalized) return;
    this.layoutFinalized = true;
    const nodes = this.nodes;
    const parents = new Map<string, string>();
    const link = (parent: string, children: unknown): void => {
      if (!Array.isArray(children)) return;
      for (const child of children) if (typeof child === 'string') parents.set(child, parent);
    };
    for (const [id, node] of nodes) {
      if ('children' in node) link(id, (node as { children?: unknown }).children);
    }
    const transparent = new Set(['conditional', 'list', 'fragment', 'slot']);
    const nearestMaterialParent = (id: string): string | undefined => {
      let current = parents.get(id);
      while (current !== undefined) {
        const node = nodes.get(current);
        if (node === undefined) return undefined;
        if (!transparent.has(node.kind)) return current;
        current = parents.get(current);
      }
      return undefined;
    };
    const styleOf = (id: string | undefined): IrStyle | undefined => {
      if (id === undefined) return undefined;
      const node = nodes.get(id);
      if (node === undefined || node.kind !== 'element' || node.style === undefined) return undefined;
      return this.styles.get(node.style);
    };
    const cloneStyle = (style: IrStyle | undefined): string => {
      const copy: IrStyle = style === undefined ? {} : structuredClone(style);
      const id = `s${this.styleCounter++}`;
      this.styles.set(id, copy);
      return id;
    };
    const noteOnce = (message: string): void => {
      if (!this.notes.includes(message)) this.notes.push(message);
    };

    // display:contents drops the box; move any real style onto a single child.
    for (const [id, node] of nodes) {
      if (node.kind !== 'element' || node.style === undefined) continue;
      const style = this.styles.get(node.style);
      if (style?.display !== 'contents') continue;
      const childIds = node.children ?? [];
      if (node.events !== undefined && Object.keys(node.events).length > 0) {
        if (childIds.length !== 1) {
          this.noteApproximation('contents-events-dropped', `${this.pkgName}: display:contents events dropped (${childIds.length} children)`);
          node.events = undefined;
        } else {
          const child = nodes.get(childIds[0]!);
          if (child === undefined || child.kind !== 'element') {
            throw new CompileError(`display:contents events can only move to a single element child (style ${node.style})`, []);
          }
          child.events = { ...(child.events ?? {}), ...node.events };
          node.events = undefined;
          noteOnce('display:contents events moved to its single child (runtime drops the contents box)');
        }
      }
      const extras = Object.keys(style).filter((key) => key !== 'display');
      if (extras.length === 0) continue;
      if (childIds.length !== 1) {
        throw new CompileError(
          `display:contents node '${this.styleClassNames.get(node.style) ?? node.style}' carries styles but has ${childIds.length} children; `
            + 'move the styles to a child (runtime ignores the contents box)',
          [],
        );
      }
      const child = nodes.get(childIds[0]!);
      if (child === undefined || child.kind !== 'element') {
        throw new CompileError(`display:contents styles can only move to a single element child (style ${node.style})`, []);
      }
      const merged = cloneStyle(child.style === undefined ? undefined : this.styles.get(child.style));
      const mergedStyle = this.styles.get(merged)!;
      for (const key of extras) {
        if ((mergedStyle as Record<string, unknown>)[key] === undefined) {
          (mergedStyle as Record<string, unknown>)[key] = structuredClone((style as Record<string, unknown>)[key]);
        }
      }
      child.style = merged;
      const contentsOnly: IrStyle = { display: 'contents' };
      node.style = cloneStyle(contentsOnly);
      noteOnce(`display:contents style dropped its own box; ${extras.join(', ')} moved to its single child`);
      void id;
    }

    // position:absolute is relative to the direct parent's padding box.
    const positioned = (style: IrStyle | undefined): boolean =>
      style?.position !== undefined && style.position.kind !== 'static';
    for (const [id, node] of nodes) {
      if (node.kind !== 'element' || node.style === undefined) continue;
      if (this.styles.get(node.style)?.position?.kind !== 'absolute') continue;
      const parentId = nearestMaterialParent(id);
      if (parentId === undefined) {
        throw new CompileError(`position:absolute node '${this.styleClassNames.get(node.style) ?? node.style}' has no IR parent to position against`, []);
      }
      const parentNode = nodes.get(parentId);
      if (parentNode === undefined || parentNode.kind === 'component' || parentNode.kind === 'slot') {
        throw new CompileError(
          `position:absolute node '${this.styleClassNames.get(node.style) ?? node.style}' sits at a component boundary; `
            + 'the runtime would position it against the parent component, not the intended ancestor',
          [],
        );
      }
      let ancestor: string | undefined = parentId;
      let positionedAncestor: string | undefined;
      while (ancestor !== undefined) {
        const current = nodes.get(ancestor);
        if (current === undefined || current.kind === 'component') break;
        if (current.kind === 'element' && positioned(styleOf(ancestor))) { positionedAncestor = ancestor; break; }
        ancestor = parents.get(ancestor);
      }
      const parentStyle = parentNode.kind === 'element' && parentNode.style !== undefined
        ? this.styles.get(parentNode.style)
        : undefined;
      if (positionedAncestor === parentId) continue;
      if (positionedAncestor !== undefined) {
        throw new CompileError(
          `position:absolute node '${this.styleClassNames.get(node.style) ?? node.style}' has containing block `
            + `'${this.styleClassNames.get((nodes.get(positionedAncestor) as { style?: string }).style ?? '') ?? positionedAncestor}' above its direct parent; `
            + 'runtime positions against the direct parent, so this layout is not lowered',
          [],
        );
      }
      // No positioned ancestor: give the direct parent position:relative so the
      // runtime's containing block matches the CSS initial containing block use.
      const relativeStyle = cloneStyle(parentStyle);
      const relative = this.styles.get(relativeStyle)!;
      relative.position = { kind: 'relative' };
      (parentNode as { style?: string }).style = relativeStyle;
      noteOnce(`added position:relative to the direct parent of an absolute node (runtime containing block is the parent padding box)`);
    }
  }

  private categorizeCssNote(note: string): void {
    if (/inline-block/.test(note)) this.noteApproximation('inline-block-to-inline', note);
    if (/display '.*grid'|grid placement/.test(note)) this.noteApproximation('grid-1d-flex', note);
    if (/visibility:/.test(note)) this.noteApproximation('visibility-hidden-opacity', note);
    if (/border[- ]style/.test(note)) this.noteApproximation('border-style-solid', note);
    if (/has no IR v0 field; dropped|lowered to color|background 'none'/.test(note)) this.noteApproximation('css-dropped', note);
    if (/structural pseudo-class/.test(note)) this.noteApproximation('structural-pseudo-ignored', note);
  }

  /** Record a lowering approximation: category, occurrence count, detail samples. */
  private noteApproximation(kind: string, detail: string): void {
    const entry = this.approximations.get(kind) ?? { count: 0, details: new Set<string>() };
    entry.count += 1;
    if (entry.details.size < 8) entry.details.add(detail);
    this.approximations.set(kind, entry);
  }

  private readonly approximations = new Map<string, { count: number; details: Set<string> }>();

  /**
   * Resolve descendant/child/sibling/attribute/`:global()` selectors against the
   * static IR tree. Matching rules merge into the matched node's style in
   * specificity + source order; a rule matching no node is a compile error.
   */
  private applyStructuralSelectors(): void {
    if (this.structuralRules.length === 0) return;
    const nodes = this.nodes;
    const parents = new Map<string, string>();
    for (const [id, node] of nodes) {
      if ('children' in node && Array.isArray((node as { children?: unknown }).children)) {
        for (const child of (node as { children: unknown[] }).children) {
          if (typeof child === 'string') parents.set(child, id);
        }
      }
    }
    const transparent = new Set(['conditional', 'list', 'fragment', 'slot']);
    const materialParent = (id: string): string | undefined => {
      let current = parents.get(id);
      while (current !== undefined) {
        const node = nodes.get(current);
        if (node === undefined) return undefined;
        if (!transparent.has(node.kind)) return current;
        current = parents.get(current);
      }
      return undefined;
    };
    const siblingCache = new Map<string, string[]>();
    const materialChildren = (id: string): string[] => {
      const cached = siblingCache.get(id);
      if (cached !== undefined) return cached;
      const out: string[] = [];
      const visit = (children: unknown): void => {
        if (!Array.isArray(children)) return;
        for (const child of children) {
          if (typeof child !== 'string') continue;
          const node = nodes.get(child);
          if (node === undefined) continue;
          if (transparent.has(node.kind) && 'children' in node) visit((node as { children?: unknown }).children);
          else out.push(child);
        }
      };
      const node = nodes.get(id);
      if (node !== undefined && 'children' in node) visit((node as { children?: unknown }).children);
      siblingCache.set(id, out);
      return out;
    };
    const classesOf = (id: string): Set<string> => {
      const node = nodes.get(id);
      if (node === undefined || node.kind !== 'element' || node.style === undefined) return new Set();
      return this.classNamesByStyle.get(node.style) ?? new Set();
    };
    const matchCompound = (id: string, compound: SelectorCompound): boolean => {
      const node = nodes.get(id);
      if (node === undefined || node.kind !== 'element') return false;
      if (compound.tag !== undefined && compound.tag !== '*' && node.tag.toLowerCase() !== compound.tag) return false;
      if (compound.classes.length > 0) {
        const names = classesOf(id);
        for (const name of compound.classes) if (!names.has(name)) return false;
      }
      for (const attr of compound.attrs) {
        const value = node.props?.[attr.name];
        if (value === undefined) return false;
        if (attr.op === undefined) continue;
        const text = typeof value === 'string' ? value : String(value);
        if (attr.op === '=' && text !== attr.value) return false;
        if (attr.op === '~=' && !text.split(/\s+/).includes(attr.value ?? '')) return false;
        if (attr.op === '^=' && !text.startsWith(attr.value ?? '')) return false;
        if (attr.op === '$=' && !text.endsWith(attr.value ?? '')) return false;
        if (attr.op === '*=' && !text.includes(attr.value ?? '')) return false;
        if (attr.op === '|=' && !(text === attr.value || text.startsWith(`${attr.value}-`))) return false;
      }
      for (const negated of compound.nots) if (matchCompound(id, negated)) return false;
      for (const hasCompound of compound.has) {
        let found = false;
        const visit = (children: unknown): void => {
          if (found || !Array.isArray(children)) return;
          for (const child of children) {
            if (typeof child !== 'string') continue;
            const childNode = nodes.get(child);
            if (childNode === undefined) continue;
            if (childNode.kind === 'element' && matchCompound(child, hasCompound)) { found = true; return; }
            if ('children' in childNode) visit((childNode as { children?: unknown }).children);
          }
        };
        const node = nodes.get(id);
        if (node !== undefined && 'children' in node) visit((node as { children?: unknown }).children);
        if (!found) return false;
      }
      if (compound.structural.length > 0) {
        const parent = materialParent(id);
        const siblings = parent === undefined ? [] : materialChildren(parent);
        const index = siblings.indexOf(id);
        for (const pseudo of compound.structural) {
          if (pseudo.name === 'first-child' && index !== 0) return false;
          if (pseudo.name === 'last-child' && index !== siblings.length - 1) return false;
          if (pseudo.name === 'only-child' && (siblings.length !== 1 || index !== 0)) return false;
          if (pseudo.name === 'nth-child' && !nthMatches(pseudo.arg ?? '', index)) return false;
          if (pseudo.name === 'empty') {
            const children = node.kind === 'element' ? (node.children ?? []) : [];
            const hasContent = children.some((child) => {
              const childNode = nodes.get(child);
              return childNode !== undefined && !(childNode.kind === 'text' && String(childNode.value ?? '').trim() === '');
            });
            if (hasContent) return false;
          }
        }
      }
      for (const name of compound.pseudos) {
        if (!['hover', 'focus', 'focus-visible', 'active', 'disabled'].includes(name)) return false;
      }
      return true;
    };
    const matchStep = (id: string, steps: SelectorStep[], index: number, ancestorOnly = false): boolean => {
      const step = steps[index]!;
      if (!matchCompound(id, step.compound)) return false;
      if (index === 0) return true;
      const combinator = step.combinator;
      if (combinator === '>') {
        const parent = materialParent(id);
        return parent !== undefined && matchStep(parent, steps, index - 1);
      }
      if (combinator === ' ') {
        let ancestor = materialParent(id);
        while (ancestor !== undefined) {
          if (matchStep(ancestor, steps, index - 1)) return true;
          ancestor = materialParent(ancestor);
        }
        return false;
      }
      if (combinator === '+' || combinator === '~') {
        const parent = materialParent(id);
        if (parent === undefined) return false;
        const siblings = materialChildren(parent);
        const position = siblings.indexOf(id);
        if (position <= 0) return false;
        if (combinator === '+') return matchStep(siblings[position - 1]!, steps, index - 1);
        for (let previous = position - 1; previous >= 0; previous -= 1) {
          if (matchStep(siblings[previous]!, steps, index - 1)) return true;
        }
        return false;
      }
      void ancestorOnly;
      return false;
    };

    const annotated = this.structuralRules.map((rule) => {
      const cleaned = stripGlobal(rule.selector);
      const global = cleaned !== rule.selector;
      return { rule, steps: parseSelectorSteps(cleaned), global };
    });
    const matched = new Map<string, { rule: StructuralCssRule; specificity: number }[]>();
    for (const entry of annotated) {
      const unsupportedSyntax = entry.steps.flatMap((step) => step.compound.unsupported);
      if (unsupportedSyntax.length > 0) {
        throw new CompileError(
          `selector '${entry.rule.selector}' uses unsupported selector syntax ${[...new Set(unsupportedSyntax)].join(', ')}`,
          [{ file: entry.rule.file, line: entry.rule.line, column: entry.rule.column }],
        );
      }
      let count = 0;
      for (const id of nodes.keys()) {
        if (!matchStep(id, entry.steps, entry.steps.length - 1)) continue;
        count += 1;
        const list = matched.get(id) ?? [];
        list.push({ rule: entry.rule, specificity: specificityOf(entry.steps) });
        matched.set(id, list);
      }
      if (count === 0) {
        this.noteApproximation('unused-selector', `${this.rel(entry.rule.file)}: selector '${entry.rule.selector}' matched no node; skipped`);
        continue;
      }
      if (entry.global) {
        this.notes.push(`selector '${entry.rule.selector}': :global() ancestor condition treated as satisfied (no html root in IR)`);
        this.noteApproximation('global-selector', `:global() treated as satisfied: ${entry.rule.selector}`);
      }
    }
    for (const [id, list] of matched) {
      const node = nodes.get(id);
      if (node === undefined || node.kind !== 'element') continue;
      const style = this.styles.get(node.style ?? '') === undefined
        ? {}
        : structuredClone(this.styles.get(node.style!)!);
      list.sort((a, b) => a.specificity - b.specificity || a.rule.order - b.rule.order);
      for (const entry of list) {
        if (entry.rule.media !== undefined) {
          const media = style.media ??= {};
          const patch = media[entry.rule.media] ?? {};
          mergeStyle(patch as IrStyle, entry.rule.patch);
          media[entry.rule.media] = patch;
        } else if (entry.rule.state !== undefined) {
          const states = style.states ??= {};
          const patch = states[entry.rule.state] ?? {};
          mergeStyle(patch as IrStyle, entry.rule.patch);
          states[entry.rule.state] = patch;
        } else {
          mergeStyle(style, entry.rule.patch);
        }
      }
      const newId = `s${this.styleCounter++}`;
      this.styles.set(newId, style);
      node.style = newId;
    }
    this.noteApproximation(
      'structural-selector',
      `${this.structuralRules.length} structural selector(s) matched over the static IR tree; conditional/list branches treated as simultaneously present`,
    );
  }

  private layoutFinalized = false;

  compile(): CompileResult {
    this.collectSlots();
    this.resolveCurrentColors();
    const slots = this.slots.map((slot) => ({
      name: slot.name,
      component: slot.component,
      ...(slot.id === undefined ? {} : { id: slot.id }),
      ...(slot.title === undefined ? {} : { title: slot.title }),
      ...(slot.icon === undefined ? {} : { icon: slot.icon }),
      ...(slot.order === undefined ? {} : { order: slot.order }),
      ...(slot.key === undefined ? {} : { key: slot.key }),
      ...(slot.keyExpr === undefined ? {} : { keyExpr: slot.keyExpr }),
      ...(slot.priority === undefined ? {} : { priority: slot.priority }),
      ...(slot.select === undefined ? {} : { select: slot.select }),
      ...(slot.children === undefined ? {} : { children: slot.children }),
      ...(slot.store === undefined ? {} : { store: slot.store }),
      ...(slot.locale === undefined ? {} : { locale: slot.locale }),
      ...(slot.inject === undefined ? {} : { inject: slot.inject }),
      ...(slot.registrant === undefined ? {} : { registrant: slot.registrant }),
      ...(slot.label === undefined ? {} : { label: slot.label }),
      ...(slot.labelExpr === undefined ? {} : { labelExpr: slot.labelExpr }),
    }));
    // Registries can contribute render surfaces without mounting a slot page.
    const root = slots.length > 0 ? this.components.get(slots[0]!.component)!.render
      : this.nativeApplyReplays.length > 0 ? this.addText('') : undefined;
    this.applyStructuralSelectors();
    this.finalizeLayout();
    // Factory declarations that name local Component positions: the definition
    // itself (default local Components, store, inject) is replayed by
    // `__np.apply`, and only the declared position spec has no replay form, so
    // exactly those declarations travel in `ir.factories`.
    const factories: IrFactory[] = this.factories.flatMap((factory) => (factory.slotSpecs === undefined ? [] : [{
      name: factory.name,
      component: factory.component,
      scope: factory.scope as SlotScope,
      ...(factory.locale === undefined ? {} : { locale: factory.locale }),
      slots: factory.slotSpecs,
    }]));
    const ir: PluginIr = {
      version: IR_VERSION,
      plugin: {
        name: this.pkgName,
        entry: 'logic.js',
        ...(root === undefined ? {} : { root }),
        ...(this.pluginInject.length === 0 ? {} : { inject: [...this.pluginInject] }),
      },
      styles: Object.fromEntries(this.styles),
      components: Object.fromEntries(this.components),
      nodes: Object.fromEntries(this.nodes),
      slots,
      ...(factories.length === 0 ? {} : { factories }),
      ...(Object.keys(this.localeDictionaries).length === 0 ? {} : { locale: this.localeDictionaries }),
      ...(this.breakpointsByName.size === 0 ? {} : { breakpoints: Object.fromEntries(this.breakpointsByName) }),
    };
    // The store-seat contract is checked once every registration is known: a
    // component may be reached first through an unseated registration and be
    // seated by the registration that actually mounts it.
    const unseated = this.unseatedStoreCalls.find((entry) => !this.seatedComponents.has(entry.component));
    if (unseated !== undefined) {
      // The official wording, so the contract reads the same as the direct case.
      const message = unseated.what === 'props.actions'
        ? "props.actions needs the component's registration to declare a `store:` seat (official PropsStore.actions, packages/client/store/src/contract.ts:134-135)"
        : "props.useStore(selector) needs the component's registration to declare a `store:` seat (official PropsStore.useStore, packages/client/store/src/contract.ts:134-135): "
          + 'the runtime does not add the seat to a component whose slot entry declares no store';
      throw new CompileError(message, [{ file: unseated.file, line: unseated.line, column: 1 }]);
    }
    const logic = this.emitLogic();
    const logicIds = {
      exprs: new Set(this.exprs.keys()),
      handlers: new Set(this.handlers.keys()),
      lists: new Set(this.lists.keys()),
      selectors: new Set(this.selectors.keys()),
    };
    const problems = validate(ir, logicIds);
    if (problems.length > 0) {
      throw new CompileError(`internal IR validation failed:\n  - ${problems.join('\n  - ')}`);
    }
    const coverage = this.emitCoverage();
    return { ir, logic, coverage, warnings: [...this.warnings] };
  }

  private emitLogic(): string {
    const functions: string[] = [];
    functions.push(`globalThis.__np = globalThis.__np || {};`);
    if (this.usedShims.has('process')) {
      functions.push('// Build-time process.env reads: the native runtime has no build metadata.');
      functions.push(`if (typeof globalThis.process === 'undefined') { globalThis.process = { env: {}, platform: 'native', versions: {} }; }`);
    }
    if (this.usedShims.has('AbortController')) {
      functions.push(`// AbortController stub: native scans are synchronous, so abort() only flips the flag.`);
      functions.push(`if (typeof globalThis.AbortController === 'undefined') {`);
      functions.push(`  globalThis.AbortController = function AbortController() {`);
      functions.push(`    this.signal = { aborted: false, reason: undefined, onabort: null,`);
      functions.push(`      addEventListener: function () {}, removeEventListener: function () {} };`);
      functions.push(`  };`);
      functions.push(`  globalThis.AbortController.prototype.abort = function abort() {`);
      functions.push(`    this.signal.aborted = true;`);
      functions.push(`  };`);
      functions.push(`}`);
    }
    if (this.usedShims.has('dom')) {
      functions.push('// Native environment stub: browser DOM queries answer "no DOM" (see coverage.notes).');
      functions.push(`if (typeof globalThis.document === 'undefined') {`);
      functions.push(`  var __style = {`);
      functions.push(`    getPropertyValue: function () { return ''; }, setProperty: function () {}, removeProperty: function () {},`);
      functions.push(`    getPropertyPriority: function () { return ''; }`);
      functions.push(`  };`);
      functions.push(`  var __el = {`);
      functions.push(`    hasAttribute: function () { return false; }, getAttribute: function () { return null; },`);
      functions.push(`    setAttribute: function () {}, removeAttribute: function () {},`);
      functions.push(`    toggleAttribute: function () { return false; }, hasAttributeNS: function () { return false; },`);
      functions.push(`    addEventListener: function () {}, removeEventListener: function () {},`);
      functions.push(`    closest: function () { return null; }, contains: function () { return false; },`);
      functions.push(`    focus: function () {}, blur: function () {}, click: function () {},`);
      functions.push(`    appendChild: function () {}, removeChild: function () {}, insertBefore: function () {},`);
      functions.push(`    querySelector: function () { return null; }, querySelectorAll: function () { return []; },`);
      functions.push(`    getBoundingClientRect: function () { return { x: 0, y: 0, width: 0, height: 0, top: 0, left: 0, right: 0, bottom: 0 }; },`);
      functions.push(`    style: __style, dataset: {}, textContent: '', className: '', innerText: '', value: '',`);
      functions.push(`    checked: false, disabled: false, parentElement: null, parentNode: null, firstChild: null,`);
      functions.push(`    nextElementSibling: null, children: [], childNodes: [],`);
      functions.push(`    classList: { add: function () {}, remove: function () {}, toggle: function () {}, contains: function () { return false; } }`);
      functions.push(`  };`);
      functions.push(`  var __doc = { documentElement: __el, body: __el, activeElement: null,`);
      functions.push(`    addEventListener: function () {}, removeEventListener: function () {},`);
      functions.push(`    querySelector: function () { return null; }, querySelectorAll: function () { return []; },`);
      functions.push(`    createElement: function () { return __el; }, createElementNS: function () { return __el; },`);
      functions.push(`    createTextNode: function () { return __el; }, getElementById: function () { return null; } };`);
      functions.push(`  globalThis.document = __doc;`);
      functions.push(`  globalThis.window = { innerWidth: 0, innerHeight: 0, devicePixelRatio: 1, document: __doc,`);
      functions.push(`    addEventListener: function () {}, removeEventListener: function () {},`);
      functions.push(`    matchMedia: function () { return { matches: false, addEventListener: function () {}, removeEventListener: function () {}, addListener: function () {}, removeListener: function () {} }; },`);
      functions.push(`    setTimeout: function () { return 0; }, clearTimeout: function () {}, setInterval: function () { return 0; }, clearInterval: function () {},`);
      functions.push(`    location: { href: '', protocol: 'native:', hostname: '' }, getComputedStyle: function () { return __style; } };`);
      functions.push(`  globalThis.getComputedStyle = function () { return __style; };`);
      functions.push(`  globalThis.navigator = { userAgent: '', platform: 'native', maxTouchPoints: 0, language: 'en-US', languages: ['en-US'] };`);
      functions.push(`  globalThis.Element = function Element() {};`);
      functions.push(`  globalThis.HTMLElement = function HTMLElement() {};`);
      functions.push(`  globalThis.Node = function Node() {};`);
      functions.push(`}`);
    }
    if (this.usedShims.has('intl')) {
      functions.push('// Minimal Intl stub: DateTimeFormat/NumberFormat subset, locale fixed to zh-CN or en-US.');
      functions.push('// Differences from ICU are recorded in coverage.notes (no calendars, time zones, or CLDR data).');
      functions.push(`if (typeof globalThis.Intl === 'undefined' || typeof globalThis.Intl.DateTimeFormat === 'undefined') {`);
      functions.push(`  var __pad = function (n) { return (n < 10 ? '0' : '') + n; };`);
      functions.push(`  var __isZh = function (locale) { return typeof locale === 'string' && locale.toLowerCase().indexOf('zh') === 0; };`);
      functions.push(`  var __asDate = function (value) { return value instanceof Date ? value : new Date(value === undefined ? Date.now() : value); };`);
      functions.push(`  var __dateParts = function (date, options) {`);
      functions.push(`    var o = options || {}; var parts = [];`);
      functions.push(`    if (o.year) parts.push({ type: 'year', value: String(date.getFullYear()) });`);
      functions.push(`    if (o.month) parts.push({ type: 'month', value: __pad(date.getMonth() + 1) });`);
      functions.push(`    if (o.day) parts.push({ type: 'day', value: __pad(date.getDate()) });`);
      functions.push(`    if (o.hour) parts.push({ type: 'hour', value: __pad(date.getHours()) });`);
      functions.push(`    if (o.minute) parts.push({ type: 'minute', value: __pad(date.getMinutes()) });`);
      functions.push(`    if (o.second) parts.push({ type: 'second', value: __pad(date.getSeconds()) });`);
      functions.push(`    return parts;`);
      functions.push(`  };`);
      functions.push(`  var DateTimeFormat = function (locale, options) {`);
      functions.push(`    if (!(this instanceof DateTimeFormat)) return new DateTimeFormat(locale, options);`);
      functions.push(`    this.__locale = locale; this.__options = options || {};`);
      functions.push(`  };`);
      functions.push(`  DateTimeFormat.prototype.formatToParts = function (value) { return __dateParts(__asDate(value), this.__options); };`);
      functions.push(`  DateTimeFormat.prototype.format = function (value) {`);
      functions.push(`    var parts = this.formatToParts(value); var zh = __isZh(this.__locale);`);
      functions.push(`    if (this.__options.dateStyle || !this.__options.year && !this.__options.month && !this.__options.day && !this.__options.hour) {`);
      functions.push(`      return __asDate(value).toISOString().slice(0, 10);`);
      functions.push(`    }`);
      functions.push(`    var by = function (type) { for (var i = 0; i < parts.length; i += 1) { if (parts[i].type === type) return parts[i].value; } return undefined; };`);
      functions.push(`    var dateText = zh ? (by('year') || '') + '/' + (by('month') || '') + '/' + (by('day') || '')`);
      functions.push(`      : (by('month') || '') + '/' + (by('day') || '') + '/' + (by('year') || '');`);
      functions.push(`    var timeText = (by('hour') || '00') + ':' + (by('minute') || '00');`);
      functions.push(`    if (by('second') !== undefined) timeText += ':' + by('second');`);
      functions.push(`    var hasDate = by('year') !== undefined || by('month') !== undefined || by('day') !== undefined;`);
      functions.push(`    var hasTime = by('hour') !== undefined || by('minute') !== undefined || by('second') !== undefined;`);
      functions.push(`    if (hasDate && !hasTime) return dateText;`);
      functions.push(`    if (!hasDate && hasTime) return timeText;`);
      functions.push(`    return dateText + ' ' + timeText;`);
      functions.push(`  };`);
      functions.push(`  DateTimeFormat.prototype.formatRange = function (start, end) { return this.format(start) + ' – ' + this.format(end); };`);
      functions.push(`  DateTimeFormat.prototype.resolvedOptions = function () { return { locale: __isZh(this.__locale) ? 'zh-CN' : 'en-US', timeZone: 'local' }; };`);
      functions.push(`  var NumberFormat = function (locale, options) {`);
      functions.push(`    if (!(this instanceof NumberFormat)) return new NumberFormat(locale, options);`);
      functions.push(`    this.__locale = locale; this.__options = options || {};`);
      functions.push(`  };`);
      functions.push(`  NumberFormat.prototype.format = function (value) {`);
      functions.push(`    var o = this.__options; var n = Number(value);`);
      functions.push(`    if (!isFinite(n)) return String(value);`);
      functions.push(`    var digits = o.maximumFractionDigits === undefined ? 3 : o.maximumFractionDigits;`);
      functions.push(`    var minDigits = o.minimumFractionDigits === undefined ? 0 : o.minimumFractionDigits;`);
      functions.push(`    if (o.style === 'percent') n = n * 100;`);
      functions.push(`    var text = n.toFixed(digits);`);
      functions.push(`    var dot = text.indexOf('.');`);
      functions.push(`    if (dot !== -1) { while (text.length - dot - 1 > minDigits && text.charAt(text.length - 1) === '0') text = text.slice(0, -1); }`);
      functions.push(`    if (text.charAt(text.length - 1) === '.') text = text.slice(0, -1);`);
      functions.push(`    var negative = text.charAt(0) === '-'; if (negative) text = text.slice(1);`);
      functions.push(`    var intPart = text; var frac = ''; var point = text.indexOf('.');`);
      functions.push(`    if (point !== -1) { intPart = text.slice(0, point); frac = text.slice(point); }`);
      functions.push(`    var grouped = ''; for (var i = 0; i < intPart.length; i += 1) { grouped += intPart.charAt(i); var left = intPart.length - i - 1; if (left > 0 && left % 3 === 0) grouped += ','; }`);
      functions.push(`    var out = grouped + frac;`);
      functions.push(`    if (o.style === 'percent') out += '%';`);
      functions.push(`    if (o.style === 'currency') out = (o.currency === 'CNY' ? '¥' : '$') + out;`);
      functions.push(`    return (negative ? '-' : '') + out;`);
      functions.push(`  };`);
      functions.push(`  NumberFormat.prototype.formatToParts = function (value) { return [{ type: 'literal', value: this.format(value) }]; };`);
      functions.push(`  NumberFormat.prototype.resolvedOptions = function () { return { locale: __isZh(this.__locale) ? 'zh-CN' : 'en-US' }; };`);
      functions.push(`  var Segmenter = function (locale, options) {`);
      functions.push(`    if (!(this instanceof Segmenter)) return new Segmenter(locale, options);`);
      functions.push(`    this.__granularity = (options || {}).granularity || 'grapheme';`);
      functions.push(`  };`);
      functions.push(`  Segmenter.prototype.segment = function (input) {`);
      functions.push(`    var text = String(input); var out = []; var index = 0;`);
      functions.push(`    if (this.__granularity === 'word') {`);
      functions.push(`      var words = text.match(/\\S+|\\s+/g) || [];`);
      functions.push(`      for (var w = 0; w < words.length; w += 1) { out.push({ segment: words[w], index: index, input: text, isWordLike: !/^\\s+$/.test(words[w]) }); index += words[w].length; }`);
      functions.push(`    } else {`);
      functions.push(`      for (var i = 0; i < text.length; i += 1) { out.push({ segment: text.charAt(i), index: i, input: text }); }`);
      functions.push(`    }`);
      functions.push(`    out[Symbol.iterator] = function () { return this.slice()[Symbol.iterator](); };`);
      functions.push(`    return out;`);
      functions.push(`  };`);
      // Name ordering: case- and (optionally) number-aware, no locale tailoring.
      // Emitted only when a component uses it, so a package that never compares
      // names keeps the DateTimeFormat/NumberFormat/Segmenter shim unchanged.
      if (this.usedShims.has('intlCollator')) {
        functions.push(`  var Collator = function (locale, options) {`);
        functions.push(`    if (!(this instanceof Collator)) return new Collator(locale, options);`);
        functions.push(`    this.__locale = locale; this.__options = options || {};`);
        functions.push(`  };`);
        functions.push(`  Collator.prototype.compare = function (left, right) {`);
        functions.push(`    var a = String(left === undefined || left === null ? '' : left);`);
        functions.push(`    var b = String(right === undefined || right === null ? '' : right);`);
        functions.push(`    var an = a.toLowerCase(); var bn = b.toLowerCase();`);
        functions.push(`    if (this.__options.numeric) {`);
        functions.push(`      var ax = an.match(/\\d+|\\D+/g) || []; var bx = bn.match(/\\d+|\\D+/g) || [];`);
        functions.push(`      for (var i = 0; i < ax.length && i < bx.length; i += 1) {`);
        functions.push(`        if (/^\\d/.test(ax[i]) && /^\\d/.test(bx[i])) { var d = Number(ax[i]) - Number(bx[i]); if (d !== 0) return d < 0 ? -1 : 1; continue; }`);
        functions.push(`        if (ax[i] !== bx[i]) return ax[i] < bx[i] ? -1 : 1;`);
        functions.push(`      }`);
        functions.push(`      return ax.length === bx.length ? 0 : (ax.length < bx.length ? -1 : 1);`);
        functions.push(`    }`);
        functions.push(`    return an === bn ? 0 : (an < bn ? -1 : 1);`);
        functions.push(`  };`);
        functions.push(`  Collator.prototype.resolvedOptions = function () { return { locale: __isZh(this.__locale) ? 'zh-CN' : 'en-US' }; };`);
      }
      functions.push(`  globalThis.Intl = { DateTimeFormat: DateTimeFormat, NumberFormat: NumberFormat, Segmenter: Segmenter${this.usedShims.has('intlCollator') ? ', Collator: Collator' : ''} };`);
      functions.push(`}`);
    }
    if (this.usedShims.has('timers')) {
      functions.push('// Native runtime has no timer loop: timer registrations are inert (see coverage.notes).');
      functions.push(`if (typeof globalThis.setTimeout === 'undefined') {`);
      functions.push(`  globalThis.setTimeout = function () { return 0; }; globalThis.clearTimeout = function () {};`);
      functions.push(`  globalThis.setInterval = function () { return 0; }; globalThis.clearInterval = function () {};`);
      functions.push(`  globalThis.requestAnimationFrame = function () { return 0; }; globalThis.cancelAnimationFrame = function () {};`);
      functions.push(`}`);
    }
    if (this.usedShims.has('microtask')) {
      functions.push('// queueMicrotask runs synchronously in the native runtime.');
      functions.push(`if (typeof globalThis.queueMicrotask === 'undefined') { globalThis.queueMicrotask = function (callback) { callback(); }; }`);
    }
    if (this.usedShims.has('matchmedia')) {
      functions.push('// matchMedia stub: no media query is active at compile time.');
      functions.push(`if (typeof globalThis.matchMedia === 'undefined') {`);
      functions.push(`  globalThis.matchMedia = function (query) { return { matches: false, media: String(query), onchange: null, addEventListener: function () {}, removeEventListener: function () {}, addListener: function () {}, removeListener: function () {} }; };`);
      functions.push(`}`);
      functions.push(`if (globalThis.window !== undefined && typeof globalThis.window.matchMedia === 'undefined') { globalThis.window.matchMedia = globalThis.matchMedia; }`);
    }
    if (this.usedShims.has('observers')) {
      functions.push('// Native runtime has no observation loop: observers never call back (see coverage.notes).');
      functions.push(`if (typeof globalThis.IntersectionObserver === 'undefined') {`);
      functions.push(`  var __observer = function () { this.observe = function () {}; this.unobserve = function () {}; this.disconnect = function () {}; this.takeRecords = function () { return []; }; };`);
      functions.push(`  globalThis.IntersectionObserver = __observer; globalThis.ResizeObserver = __observer; globalThis.MutationObserver = __observer;`);
      functions.push(`}`);
    }
    if (this.usedShims.has('url')) {
      functions.push('// Minimal URLSearchParams shim: query-string subset (get/set/has/append/delete/toString).');
      functions.push(`if (typeof globalThis.URLSearchParams === 'undefined') {`);
      functions.push(`  globalThis.URLSearchParams = function URLSearchParams(init) {`);
      functions.push(`    this.__pairs = [];`);
      functions.push(`    if (typeof init === 'string') {`);
      functions.push(`      var text = init.charAt(0) === '?' ? init.slice(1) : init;`);
      functions.push(`      if (text !== '') {`);
      functions.push(`        var parts = text.split('&');`);
      functions.push(`        for (var i = 0; i < parts.length; i += 1) {`);
      functions.push(`          var eq = parts[i].indexOf('=');`);
      functions.push(`          var key = eq === -1 ? parts[i] : parts[i].slice(0, eq);`);
      functions.push(`          var value = eq === -1 ? '' : parts[i].slice(eq + 1);`);
      functions.push(`          try { this.append(decodeURIComponent(key.replace(/\\+/g, ' ')), decodeURIComponent(value.replace(/\\+/g, ' '))); } catch (e) { this.append(key, value); }`);
      functions.push(`        }`);
      functions.push(`      }`);
      functions.push(`    } else if (init !== undefined && init !== null) {`);
      functions.push(`      for (var p = 0; p < init.length; p += 1) this.append(init[p][0], init[p][1]);`);
      functions.push(`    }`);
      functions.push(`  };`);
      functions.push(`  globalThis.URLSearchParams.prototype.append = function (key, value) { this.__pairs.push([String(key), String(value)]); };`);
      functions.push(`  globalThis.URLSearchParams.prototype.get = function (key) { for (var i = 0; i < this.__pairs.length; i += 1) { if (this.__pairs[i][0] === String(key)) return this.__pairs[i][1]; } return null; };`);
      functions.push(`  globalThis.URLSearchParams.prototype.has = function (key) { return this.get(key) !== null; };`);
      functions.push(`  globalThis.URLSearchParams.prototype.set = function (key, value) { this['delete'](key); this.append(key, value); };`);
      functions.push(`  globalThis.URLSearchParams.prototype['delete'] = function (key) { this.__pairs = this.__pairs.filter(function (pair) { return pair[0] !== String(key); }); };`);
      functions.push(`  globalThis.URLSearchParams.prototype.toString = function () { return this.__pairs.map(function (pair) { return encodeURIComponent(pair[0]) + '=' + encodeURIComponent(pair[1]); }).join('&'); };`);
      functions.push(`}`);
      functions.push(`if (typeof globalThis.URL === 'undefined') {`);
      functions.push(`  globalThis.URL = function URL(value, base) {`);
      functions.push(`    var text = String(value);`);
      functions.push(`    if (base !== undefined) { try { text = new globalThis.URL(base).href.replace(/\\/?$/, '/') + text; } catch (e) {} }`);
      functions.push(`    var match = /^([a-z][a-z0-9+.-]*:)\\/\\/([^/?#]*)([^?#]*)(\\?[^#]*)?(#.*)?$/i.exec(text);`);
      functions.push(`    if (match === null) throw new TypeError('Invalid URL');`);
      functions.push(`    this.protocol = match[1]; this.host = match[2]; this.hostname = match[2].replace(/:\\d+$/, '');`);
      functions.push(`    this.pathname = match[3] || '/'; this.search = match[4] || ''; this.hash = match[5] || '';`);
      functions.push(`    this.origin = this.protocol + '//' + this.host; this.href = text;`);
      functions.push(`    this.searchParams = new globalThis.URLSearchParams(this.search);`);
      functions.push(`  };`);
      functions.push(`  globalThis.URL.canParse = function (value) { try { new globalThis.URL(value); return true; } catch (e) { return false; } };`);
      functions.push(`}`);
    }
    if (this.usedShims.has('textSearch')) {
      functions.push('// TextSearchIndex shim: substring/subsequence matching only (no fuzzysort scoring; see coverage.notes).');
      functions.push(`if (typeof globalThis.__npTextSearchIndex === 'undefined') {`);
      functions.push(`  globalThis.__npTextSearchIndex = function TextSearchIndex(items, keys) {`);
      functions.push(`    this.__items = items; this.__keys = keys;`);
      functions.push(`  };`);
      functions.push(`  globalThis.__npTextSearchIndex.prototype.update = function (items, keys) { return new globalThis.__npTextSearchIndex(items, keys); };`);
      functions.push(`  globalThis.__npTextSearchIndex.prototype.search = function (query) {`);
      functions.push(`    var terms = String(query === undefined ? '' : query).trim().toLowerCase().split(/\\s+/);`);
      functions.push(`    var filtered = [];`);
      functions.push(`    for (var i = 0; i < terms.length; i += 1) { if (terms[i] !== '') filtered.push(terms[i]); }`);
      functions.push(`    if (filtered.length === 0) return this.__items;`);
      functions.push(`    var ranked = [];`);
      functions.push(`    for (var index = 0; index < this.__items.length; index += 1) {`);
      functions.push(`      var keys = this.__keys(this.__items[index]) || {};`);
      functions.push(`      var fuzzy = (keys.fuzzy || []).filter(function (v) { return typeof v === 'string'; }).map(function (v) { return v.toLowerCase(); });`);
      functions.push(`      var substring = (keys.substring || []).filter(function (v) { return typeof v === 'string'; }).map(function (v) { return v.toLowerCase(); });`);
      functions.push(`      var score = 0; var matched = true;`);
      functions.push(`      for (var t = 0; t < filtered.length; t += 1) {`);
      functions.push(`        var term = filtered[t]; var best = 0;`);
      functions.push(`        for (var f = 0; f < fuzzy.length; f += 1) {`);
      functions.push(`          if (fuzzy[f].indexOf(term) === 0) best = Math.max(best, 4);`);
      functions.push(`          else if (fuzzy[f].indexOf(term) !== -1) best = Math.max(best, 3);`);
      functions.push(`          else { var at = 0; var ok = true; for (var c = 0; c < term.length; c += 1) { at = fuzzy[f].indexOf(term.charAt(c), at); if (at === -1) { ok = false; break; } at += 1; } if (ok) best = Math.max(best, 2); }`);
      functions.push(`        }`);
      functions.push(`        for (var s = 0; s < substring.length; s += 1) { if (substring[s].indexOf(term) !== -1) best = Math.max(best, 1); }`);
      functions.push(`        if (best === 0) { matched = false; break; }`);
      functions.push(`        score += best;`);
      functions.push(`      }`);
      functions.push(`      if (matched) ranked.push({ index: index, score: score });`);
      functions.push(`    }`);
      functions.push(`    ranked.sort(function (a, b) { return b.score - a.score || a.index - b.index; });`);
      functions.push(`    var out = []; for (var r = 0; r < ranked.length; r += 1) out.push(this.__items[ranked[r].index]);`);
      functions.push(`    return out;`);
      functions.push(`  };`);
      functions.push(`}`);
    }
    if (this.usedShims.has('temporal')) {
      functions.push('// Temporal shim: UTC-only Instant/PlainDate/PlainDateTime subset (no DST/time-zone database).');
      functions.push(`if (typeof globalThis.Temporal === 'undefined') {`);
      functions.push(`  var __iso = function (date) { return date.toISOString(); };`);
      functions.push(`  var __plainDate = function (year, month, day) {`);
      functions.push(`    if (!(this instanceof __plainDate)) return new __plainDate(year, month, day);`);
      functions.push(`    this.year = year; this.month = month; this.day = day;`);
      functions.push(`  };`);
      functions.push(`  __plainDate.prototype.toString = function () { return String(this.year).padStart(4, '0') + '-' + String(this.month).padStart(2, '0') + '-' + String(this.day).padStart(2, '0'); };`);
      functions.push(`  __plainDate.prototype.equals = function (other) { return other && this.year === other.year && this.month === other.month && this.day === other.day; };`);
      functions.push(`  __plainDate.prototype.toPlainDateTime = function (time) {`);
      functions.push(`    var t = time || {}; return new __plainDateTime(this.year, this.month, this.day, t.hour || 0, t.minute || 0, t.second || 0, 0);`);
      functions.push(`  };`);
      functions.push(`  __plainDate.compare = function (left, right) { if (left.year !== right.year) return left.year < right.year ? -1 : 1; if (left.month !== right.month) return left.month < right.month ? -1 : 1; if (left.day !== right.day) return left.day < right.day ? -1 : 1; return 0; };`);
      functions.push(`  var __plainDateTime = function (year, month, day, hour, minute, second, millisecond) {`);
      functions.push(`    if (!(this instanceof __plainDateTime)) return new __plainDateTime(year, month, day, hour, minute, second, millisecond);`);
      functions.push(`    this.year = year; this.month = month; this.day = day; this.hour = hour || 0; this.minute = minute || 0; this.second = second || 0; this.millisecond = millisecond || 0;`);
      functions.push(`  };`);
      functions.push(`  __plainDateTime.from = function (value) {`);
      functions.push(`    if (value instanceof __plainDateTime) return value;`);
      functions.push(`    if (typeof value === 'string') {`);
      functions.push(`      var m = /^(\\d{4})-(\\d{2})-(\\d{2})(?:[T ](\\d{2}):(\\d{2})(?::(\\d{2}))?)?/.exec(value);`);
      functions.push(`      if (m !== null) return new __plainDateTime(Number(m[1]), Number(m[2]), Number(m[3]), Number(m[4] || 0), Number(m[5] || 0), Number(m[6] || 0), 0);`);
      functions.push(`      throw new RangeError('invalid PlainDateTime: ' + value);`);
      functions.push(`    }`);
      functions.push(`    return new __plainDateTime(value.year, value.month, value.day, value.hour, value.minute, value.second, value.millisecond);`);
      functions.push(`  };`);
      functions.push(`  __plainDateTime.prototype.toString = function () { return new Date(Date.UTC(this.year, this.month - 1, this.day, this.hour, this.minute, this.second, this.millisecond)).toISOString(); };`);
      functions.push(`  __plainDateTime.prototype.equals = function (other) { return other !== undefined && other !== null && this.toString() === other.toString(); };`);
      functions.push(`  __plainDateTime.prototype.toPlainDateTime = function () { return this; };`);
      functions.push(`  __plainDateTime.prototype.toZonedDateTime = function () { return new __zonedDateTime(Date.UTC(this.year, this.month - 1, this.day, this.hour, this.minute, this.second, this.millisecond)); };`);
      functions.push(`  __plainDateTime.prototype.toZonedDateTimeISO = function () { return this.toZonedDateTime(); };`);
      functions.push(`  __plainDateTime.prototype.toPlainDate = function () { return new __plainDate(this.year, this.month, this.day); };`);
      functions.push(`  var __zonedDateTime = function (epochMilliseconds) { this.epochMilliseconds = epochMilliseconds; this.offsetNanoseconds = 0; };`);
      functions.push(`  __zonedDateTime.prototype.toPlainDateTime = function () { var d = new Date(this.epochMilliseconds); return new __plainDateTime(d.getUTCFullYear(), d.getUTCMonth() + 1, d.getUTCDate(), d.getUTCHours(), d.getUTCMinutes(), d.getUTCSeconds(), d.getUTCMilliseconds()); };`);
      functions.push(`  __zonedDateTime.prototype.toPlainDate = function () { return this.toPlainDateTime().toPlainDate(); };`);
      functions.push(`  __zonedDateTime.prototype.toString = function () { return __iso(new Date(this.epochMilliseconds)); };`);
      functions.push(`  var __instant = function (epochMilliseconds) { this.epochMilliseconds = epochMilliseconds; };`);
      functions.push(`  __instant.fromEpochMilliseconds = function (ms) { return new __instant(Number(ms)); };`);
      functions.push(`  __instant.prototype.toZonedDateTimeISO = function () { return new __zonedDateTime(this.epochMilliseconds); };`);
      functions.push(`  __instant.prototype.toString = function () { return __iso(new Date(this.epochMilliseconds)); };`);
      functions.push(`  globalThis.Temporal = {`);
      functions.push(`    Instant: { fromEpochMilliseconds: __instant.fromEpochMilliseconds },`);
      functions.push(`    PlainDate: __plainDate, PlainDateTime: __plainDateTime`);
      functions.push(`  };`);
      functions.push(`}`);
    }
    functions.push(`globalThis.__np.apply = function apply(ctx) {`);
    functions.push(`  // Slot discovery at runtime: the host calls apply() with a minimal ctx`);
    functions.push(`  // { slots.register(options, component) }, collects ctx.__slots, then mounts`);
    functions.push(`  // the named components from plugin.ir.json. ir.slots is the same list.`);
    functions.push(...this.nativeApplyReplayLines());
    for (const slot of this.slots) {
      const options: Record<string, string | number | Record<string, IrSlotChildSpec> | string[]> = { name: slot.name };
      if (slot.id !== undefined) options.id = slot.id;
      if (slot.title !== undefined) options.title = slot.title;
      if (slot.icon !== undefined) options.icon = slot.icon;
      if (slot.order !== undefined) options.order = slot.order;
      if (slot.key !== undefined) options.key = slot.key;
      if (slot.priority !== undefined) options.priority = slot.priority;
      if (slot.locale !== undefined) options.locale = slot.locale;
      if (slot.registrant !== undefined) options.registrant = slot.registrant;
      if (slot.children !== undefined) options.children = slot.children;
      if (slot.inject !== undefined) options.inject = slot.inject;
      const replayOptions = slot.injectCode === undefined ? JSON.stringify(options) : 'Object.assign(' + JSON.stringify(options) + ', {inject: ' + slot.injectCode + '})';
      functions.push(`  ctx.slots.register(${replayOptions}, ${JSON.stringify(slot.component)});`);
    }
    // Component Factory definitions: the runtime records name/scope/locale and
    // the default local component table (slot_factory.go factoryFromValue). The
    // declared spec of each local position travels in `ir.factories` instead:
    // the replay carries default Components only.
    for (const factory of this.factories) {
      const options: Record<string, unknown> = { name: factory.name };
      if (factory.scope !== undefined) options.scope = factory.scope;
      if (factory.locale !== undefined) options.locale = factory.locale;
      if (factory.slots !== undefined) options.slots = factory.slots;
      functions.push(`  ctx.slots.registerFactory(${JSON.stringify(options)}, ${JSON.stringify(factory.component)});`);
    }
    // Store declarations: the runtime mints one instance per plugin and hands it
    // to the seated component as props.useStore/props.actions (store_seat.go).
    for (const store of this.stores) {
      const options: Record<string, unknown> = { name: store.name };
      if (store.init !== undefined) options.init = store.init;
      if (Object.keys(store.actions).length > 0) options.actions = store.actions;
      functions.push(`  ctx.defineStore(${JSON.stringify(options)});`);
    }
    functions.push(`};`);
    if (this.loweredClasses.size > 0) {
      functions.push('// Lowered classes (ES5 constructors + prototype methods).');
      let pending = true;
      while (pending) {
        pending = false;
        for (const entry of this.loweredClasses.values()) {
          if (entry.code !== undefined) continue;
          this.classCode(entry);
          pending = true;
        }
      }
      const byId = new Map([...this.loweredClasses.values()].map((entry) => [entry.id, entry]));
      const emitted = new Set<string>();
      const emitOne = (entry: LoweredClass): void => {
        if (emitted.has(entry.id)) return;
        emitted.add(entry.id);
        for (const dep of entry.deps) {
          const parent = byId.get(dep);
          if (parent !== undefined) emitOne(parent);
        }
        if (entry.code !== undefined) functions.push(entry.code);
      };
      for (const entry of this.loweredClasses.values()) emitOne(entry);
    }
    if (this.moduleVars.size > 0) {
      functions.push('// Module-level let/var state shared by handlers and expressions.');
      functions.push('globalThis.__npv = globalThis.__npv || {};');
      for (const entry of this.moduleVars.values()) {
        functions.push(`globalThis.__npv[${JSON.stringify(entry.id)}] = undefined;`);
      }
      for (const entry of this.moduleVars.values()) {
        if (entry.init === null) continue;
        const code = this.lowerExpr(this.moduleEnv(entry.module), entry.init);
        functions.push(`globalThis.__npv[${JSON.stringify(entry.id)}] = ${code};`);
      }
    }
    for (const code of this.recursiveFunctionCode) functions.push(code);
    for (const [id, code] of this.exprs) functions.push(`globalThis.__np[${JSON.stringify(id)}] = function (ctx) { return ${code.replace(/^\s+|\s+$/g, '')}; };`);
    for (const [id, code] of this.lists) functions.push(`globalThis.__np[${JSON.stringify(id)}] = ${code};`);
    for (const [id, code] of this.handlers) functions.push(`globalThis.__np[${JSON.stringify(id)}] = ${code};`);
    // Chain routing selectors (ir.slots[].select): pure functions of the owner
    // props (official ChainSelect, ui-slots/src/index.ts:819-824). The lowered
    // body reads `ctx.props`, so the wrapper hands it the owner bag.
    for (const [id, code] of this.selectors) {
      functions.push(`globalThis.__np[${JSON.stringify(id)}] = function (owner) { var ctx = { props: owner }; return ${code.replace(/^\s+|\s+$/g, '')}; };`);
    }
    // Store actions (ir.slots[].store + ctx.defineStore actions): the runtime
    // calls them with the cloned draft as ctx.props.draft and the call
    // arguments as ctx.props.params (store_seat.go runStoreAction).
    for (const [id, code] of this.actionFns) {
      functions.push(`globalThis.__np[${JSON.stringify(id)}] = function (ctx) {\n${indent(code)}\n};`);
    }
    const header = [
      '/* Generated by @mygo/native-plugin-compiler - do not edit. */',
      '/* IR v0 logic module for the MyGo native runtime (goja, ES5). */',
      '/* Contract: __np.apply(ctx), __np.eN(ctx), __np.hN(ctx, ev) | __np.hN(ctx, eventName, ev), __np.lN(ctx).',
      '   ctx: state(slot), setState(slot, v), setStyle(nodeId, style), t(text), props, item, index, log, hostCall.',
      '   apply ctx: slots.register(options, component) records into ctx.__slots.',
      '   selectors: __np.sN(owner) returns the chain entry key or null; owner is the render-site props bag.',
      '   ctx.t: locale text lookup; ir.slots[].locale names the dictionary namespace (runtime loads it). */',
    ].join('\n');
    return `${header}\n${functions.join('\n')}\n`;
  }

  /** Paths in generated artifacts are relative to the package root (portable goldens). */
  private rel(file: string): string {
    return path.relative(this.pkgDir, file).replace(/\\/g, '/');
  }

  private emitCoverage(): Coverage {
    const stylesheets = [...this.cssModules.values()].map((binding) => ({
      file: this.rel(binding.file),
      classes: binding.module.classes.size,
      breakpoints: binding.module.breakpoints,
    }));
    return {
      plugin: this.pkgName,
      theme: this.options.theme,
      supported: {
        tags: [...ELEMENT_TAGS],
        cssProperties: [
          'display', 'flex-direction', 'align-items', 'align-self', 'justify-content', 'flex-wrap',
          'gap (one value, or row/column values via gap/rowGap/columnGap)', 'padding', 'padding-top', 'padding-right', 'padding-bottom', 'padding-left', 'padding-block', 'padding-inline',
          'margin', 'margin-top', 'margin-right', 'margin-bottom', 'margin-left', 'margin-block', 'margin-inline',
          'width', 'height', 'min-width', 'min-height', 'max-width', 'max-height',
          'box-sizing (border-box is the native default; content-box sizes are converted)',
          'flex', 'flex-grow', 'flex-shrink', 'flex-basis',
          'border', 'border-top', 'border-right', 'border-bottom', 'border-left',
          'border-width', 'border-color', 'border-style', 'border-{top,right,bottom,left}-{width,color}', 'border-radius',
          'background', 'background-color', 'color', 'currentColor (resolved to the inherited color)',
          'background-image linear-gradient(...) (CSS angle + 2..32 stops, over a background color)',
          'box-shadow (one layer, outer or inset)',
          'font-size', 'font-weight', 'font-family', 'line-height', 'letter-spacing',
          'em/rem/ch lengths (16px root)',
          'opacity', 'overflow', 'overflow-x/overflow-y (same value)', 'cursor', 'text-align', 'white-space', 'text-overflow', 'text-transform',
        ],
        cssStates: ['hover', 'focus', 'focus-visible', 'active', 'disabled'],
        hooks: [
          'useState (JSON literal init, or initExpr evaluated by the runtime)',
          'useEffect', 'useLayoutEffect (lowered as useEffect)',
          'useMemo', 'useRef (state slot holding {current})',
          'useCallback (owner-local memoized function; Object.is dependencies)',
          'useId (compile-time constant id)',
          'useSyncExternalStore (value = getSnapshot(); subscription deferred)',
          'custom hooks defined in the package (body inlined into the caller)',
          'inject-face hooks useXxx(selector) (ctx.props.__hooks.<name>)',
          'useContext (rejected: no React context)',
        ],
        events: [...EVENT_NAMES],
        nodeKinds: ['element', 'text', 'component', 'svgUse', 'conditional', 'list', 'slot'],
        logicContext: ['ctx.props', 'ctx.state(slot)', 'ctx.setState(slot, value)', 'ctx.t(text)', 'ctx.item', 'ctx.index', 'ctx.__slots (apply only)'],
      },
      unsupported: {
        tags: [...this.unsupportedTags],
        cssProperties: [
          'multiple box-shadow layers (MyGo paints one outer and one inner shadow per element)',
          'radial-gradient / conic-gradient (IR v0 carries a linear gradient only)',
          'gradient stop positions in px or mixed units (they need the rendered gradient length)',
          'position/top/right/bottom/left/inset', 'transform', 'transition', 'animation', '@keyframes',
          'outline/outline-offset', 'z-index',
          'url() images',
          'CSS custom properties in class blocks', '@media with declarations', '@supports', '@container', '@position-try',
          'vendor-prefixed properties', 'descendant/child/attribute/:not()/:first-child selectors', ':global()',
        ],
        hooks: [...this.unsupportedHooks],
        modules: [
          'value imports from other @deepseek-ai/* packages (services, stores, react runtime)',
          'the package apply() service wiring (only slot registrations are replayed by __np.apply)',
        ],
        propForms: [
          'owner callback props passed to components (functions are not JSON data; IR v0 has no host binding)',
          'render-time style={{...}} (dynamic styles only via ctx.setStyle from a handler)',
          'ref on a non-primitive component (not sinkable to the element it renders)', 'children prop / ReactNode-valued props', 'JSX spread on DOM elements',
        ],
      },
      compiled: {
        entry: this.rel(this.entryFile),
        components: [...this.components.keys()].map((id) => ({
          id,
          name: this.componentNames.get(id)?.name ?? '',
          file: this.rel(this.componentNames.get(id)?.file ?? ''),
          line: this.componentNames.get(id)?.line ?? 0,
        })),
        slots: this.slots.map((slot) => ({
          name: slot.name,
          component: slot.component,
          ...(slot.id === undefined ? {} : { id: slot.id }),
          ...(slot.title === undefined ? {} : { title: slot.title }),
          ...(slot.icon === undefined ? {} : { icon: slot.icon }),
          ...(slot.order === undefined ? {} : { order: slot.order }),
          ...(slot.key === undefined ? {} : { key: slot.key }),
          ...(slot.priority === undefined ? {} : { priority: slot.priority }),
          ...(slot.select === undefined ? {} : { select: slot.select }),
          ...(slot.locale === undefined ? {} : { locale: slot.locale }),
          ...(slot.children === undefined ? {} : { children: Object.keys(slot.children) }),
          ...(slot.store === undefined ? {} : { store: slot.store }),
          ...(slot.inject === undefined ? {} : { inject: slot.inject }),
          file: slot.file,
          line: slot.line,
        })),
        stylesheets,
        modulesRead: [...this.compiledFiles].map((file) => this.rel(file)),
        tagAliases: this.tagAliases,
        skippedRegistrations: this.skippedRegistrations,
        factories: this.factories,
        stores: this.stores,
        locales: this.localeCoverage,
      },
      notes: [
        ...this.notes,
        ...(this.usedShims.has('dom')
          ? ['native environment stub: document/window/Element queries answer "no DOM" (layout sizes are 0, attributes absent)']
          : []),
        ...(this.usedShims.has('timers') ? ['native runtime has no timer loop: setTimeout/setInterval registrations are inert'] : []),
        ...(this.usedShims.has('observers') ? ['native runtime has no observation loop: Intersection/Resize/Mutation observers never call back'] : []),
        ...(this.usedShims.has('process') ? ['process.env is empty: build-time metadata branches render their absent-value path'] : []),
        ...(this.usedShims.has('AbortController') ? ['AbortController is a synchronous stub: abort() flips signal.aborted only'] : []),
        ...(this.usedShims.has('intl')
          ? ['minimal Intl shim: DateTimeFormat/NumberFormat/Segmenter subset, locale fixed to zh-CN/en-US, no ICU calendars/time zones/CLDR patterns']
          : []),
        ...(this.usedShims.has('intlCollator')
          ? ['minimal Intl.Collator shim: case- and number-aware string order, no locale collation tailoring (a level may order differently from ICU for non-ASCII names)']
          : []),
        ...(this.usedShims.has('url')
          ? ['minimal URLSearchParams shim: query-string subset (get/set/has/append/delete/toString)']
          : []),
        ...(this.usedShims.has('textSearch')
          ? ['TextSearchIndex shim: substring/subsequence tiers only (no fuzzysort scoring), used by workspace search helpers']
          : []),
        ...(this.usedShims.has('temporal')
          ? ['minimal Temporal shim: UTC-only Instant/PlainDate/PlainDateTime subset; no DST or time-zone database (offsetNanoseconds is 0)']
          : []),
      ],
      breakpoints: [...this.breakpoints],
      deferred: {
        injectHooks: this.deferredInjectHooks,
        callbackProps: this.deferredCallbackProps,
        hostCalls: this.deferredHostCalls,
        stateInits: this.deferredStateInits,
        functionProps: this.deferredFunctionProps,
        inlinedHooks: this.inlinedHooks,
        providers: this.providerPassthrough,
        reactNodes: this.deferredReactNodes,
        classes: [...this.loweredClasses.values()].map((entry) => ({
          name: entry.name,
          file: this.rel(entry.module.file),
          line: entry.module.source.location(entry.node.span.start).line,
        })),
        shims: [...this.usedShims].sort(),
        slotSeats: this.deferredSlotSeats,
        ...(this.skippedStyleDeclarations.length === 0 ? {} : { inlineStyleDeclarations: this.skippedStyleDeclarations }),
        localeNamespaces: this.deferredLocaleNamespaces,
        applySideEffects: this.deferredApplySideEffects,
        approximations: [...this.approximations].map(([kind, entry]) => ({
          kind,
          count: entry.count,
          details: [...entry.details],
          packages: [this.pkgName],
          impact: LAYOUT_APPROXIMATIONS.has(kind) ? 'layout' : 'decorative',
        })),
      },
      apply: {
        role: 'static-replay',
        registrations: this.slots.map((slot) => ({
          name: slot.name,
          component: slot.component,
          ...(slot.id === undefined ? {} : { id: slot.id }),
          ...(slot.key === undefined ? {} : { key: slot.key }),
          ...(slot.children === undefined ? {} : { children: Object.keys(slot.children) }),
          file: slot.file,
          line: slot.line,
        })),
      },
    };
  }
}

function isLiteralNode(node: Node): boolean {
  return ['StringLiteral', 'NumericLiteral', 'BooleanLiteral', 'NullLiteral'].includes(unwrapTs(node).type);
}

/** Function-shaped AST nodes: declarations, expressions, arrows and generators. */
function isFunctionLike(node: Node): boolean {
  return isFunctionNode(node) || node.type === 'GeneratorFunction' || node.type === 'AsyncFunction'
    || (typeof node.params !== 'undefined' && isNode(node.body));
}

function literalToProp(node: Node): IrPropValue {
  const value = unwrapTs(node);
  switch (value.type) {
    case 'StringLiteral': return String(value.value ?? '');
    case 'NumericLiteral': return Number(value.value);
    case 'BooleanLiteral': return value.value === true;
    case 'NullLiteral': return null;
    default: throw new CompileError(`not a literal: ${value.type}`);
  }
}

/** React's JSX text normalization for the shapes this compiler lowers. */
function normalizeJsxText(text: string): string {
  const lines = text.split(/\r?\n/);
  const kept: string[] = [];
  for (const line of lines) {
    const trimmed = line.replace(/^\s+|\s+$/g, '');
    if (trimmed === '') continue;
    kept.push(trimmed);
  }
  return kept.join(' ');
}

/** Collect every `currentColor` marker in a style object (state patches included unless excluded). */
function collectCurrentColorMarkers(value: unknown, found: string[], includeStates: boolean): void {
  if (typeof value === 'string') {
    if (isCurrentColorMarker(value)) found.push(value);
    return;
  }
  if (Array.isArray(value)) {
    for (const item of value) collectCurrentColorMarkers(item, found, includeStates);
    return;
  }
  if (value === null || typeof value !== 'object') return;
  for (const [key, child] of Object.entries(value)) {
    if (!includeStates && key === 'states') continue;
    collectCurrentColorMarkers(child, found, includeStates);
  }
}

/** Replace every `currentColor` marker in a style object with the resolved inherited color. */
function replaceCurrentColorMarkers(value: unknown, color: string, includeStates: boolean): void {
  if (value === null || typeof value !== 'object') return;
  const record = value as Record<string, unknown>;
  for (const [key, child] of Object.entries(record)) {
    if (!includeStates && key === 'states') continue;
    if (typeof child === 'string' && isCurrentColorMarker(child)) {
      record[key] = color;
      continue;
    }
    replaceCurrentColorMarkers(child, color, includeStates);
  }
}

const HOST_CALL_WHITELIST = new Set([
  'hostCall', 'ownerCall', 'emit', 'dispatch', 'navigate', 'openExternal', 'copyText', 'notify', 'toast',
  'open', 'close', 'focus', 'blur', 'scrollIntoView', 'execute',
]);
const HOST_VALUE_WHITELIST = new Set(['host', 'owner', 'hostApi', 'ownerApi', 'bridge']);

const LAYOUT_APPROXIMATIONS = new Set([
  'structural-selector', 'global-selector', 'percent-branch-dropped', 'grid-1d-flex',
  'container-query-unit', 'inline-block-to-inline', 'className-conditional', 'clsx-conditional-merge',
  'css-dropped', 'jsx-in-object-dropped', 'list-callback-dropped', 'spread-dropped',
  'unknown-css-class', 'object-rest-shallow', 'matchmedia-stub', 'display-contents-downshift',
  'position-parent-relative', 'border-style-solid', 'visibility-hidden-opacity',
]);

type SelectorCombinator = ' ' | '>' | '+' | '~';

interface SelectorAttr {
  name: string;
  op?: string;
  value?: string;
}

interface SelectorPseudo {
  name: string;
  arg?: string;
}

interface SelectorCompound {
  tag?: string;
  classes: string[];
  attrs: SelectorAttr[];
  pseudos: string[];
  structural: SelectorPseudo[];
  nots: SelectorCompound[];
  has: SelectorCompound[];
  /** Selector syntax the matcher cannot analyse (must fail, never count as unused). */
  unsupported: string[];
}

interface SelectorStep {
  compound: SelectorCompound;
  combinator: SelectorCombinator;
}

/** Remove every balanced `:global(...)` wrapper (its content is an ancestor condition). */
function stripGlobal(selector: string): string {
  let result = selector;
  for (;;) {
    const start = result.indexOf(':global(');
    if (start === -1) return result.trim();
    let depth = 0;
    let end = -1;
    for (let index = start + ':global('.length - 1; index < result.length; index += 1) {
      const char = result[index]!;
      if (char === '(') depth += 1;
      else if (char === ')') {
        depth -= 1;
        if (depth === 0) { end = index; break; }
      }
    }
    if (end === -1) return result.slice(0, start).trim();
    result = `${result.slice(0, start)} ${result.slice(end + 1)}`;
  }
}

function parseSelectorSteps(selector: string): SelectorStep[] {
  const trimmed = selector.trim();
  if (trimmed === '') return [{ compound: { classes: [], attrs: [], pseudos: [], structural: [], nots: [], has: [], unsupported: [] }, combinator: ' ' }];
  const tokens: string[] = [];
  let buffer = '';
  let depth = 0;
  let quote: string | undefined;
  const flush = (): void => {
    const value = buffer.trim();
    if (value !== '') tokens.push(value);
    buffer = '';
  };
  for (const char of trimmed) {
    if (quote !== undefined) {
      buffer += char;
      if (char === quote) quote = undefined;
      continue;
    }
    if (char === '"' || char === "'") { quote = char; buffer += char; continue; }
    if (char === '(' || char === '[') depth += 1;
    else if (char === ')' || char === ']') depth -= 1;
    if (depth === 0 && (char === '>' || char === '+' || char === '~')) {
      flush();
      tokens.push(char);
      continue;
    }
    if (depth === 0 && /\s/.test(char)) { flush(); continue; }
    buffer += char;
  }
  flush();
  const steps: SelectorStep[] = [];
  let combinator: SelectorCombinator = ' ';
  for (const token of tokens) {
    if (token === '>' || token === '+' || token === '~') { combinator = token; continue; }
    steps.push({ compound: parseSelectorCompound(token), combinator });
    combinator = ' ';
  }
  if (steps.length === 0) return [{ compound: { classes: [], attrs: [], pseudos: [], structural: [], nots: [], has: [], unsupported: [] }, combinator: ' ' }];
  steps[0]!.combinator = ' ';
  return steps;
}

function parseSelectorCompound(text: string): SelectorCompound {
  const compound: SelectorCompound = { classes: [], attrs: [], pseudos: [], structural: [], nots: [], has: [], unsupported: [] };
  let index = 0;
  const readBalanced = (start: number): string => {
    let depth = 0;
    for (let cursor = start; cursor < text.length; cursor += 1) {
      const char = text[cursor]!;
      if (char === '(') depth += 1;
      else if (char === ')') {
        depth -= 1;
        if (depth === 0) return text.slice(start + 1, cursor);
      }
    }
    return text.slice(start + 1);
  };
  while (index < text.length) {
    const char = text[index]!;
    if (char === '*') { index += 1; continue; }
    if (char === '.') {
      const match = /^\.([A-Za-z_][A-Za-z0-9_-]*)/.exec(text.slice(index));
      if (match === null) { index += 1; continue; }
      compound.classes.push(match[1]!);
      index += match[0].length;
      continue;
    }
    if (char === '#') {
      const match = /^#([A-Za-z0-9_-]+)/.exec(text.slice(index));
      if (match === null) { index += 1; continue; }
      compound.attrs.push({ name: 'id', op: '=', value: match[1]! });
      index += match[0].length;
      continue;
    }
    if (char === '[') {
      const end = text.indexOf(']', index);
      if (end === -1) break;
      const match = /^\s*([A-Za-z0-9_-]+)\s*(?:([~|^$*]?=)\s*["']?([^"'\]]*)["']?)?\s*$/.exec(text.slice(index + 1, end));
      if (match !== null) {
        compound.attrs.push({ name: match[1]!, ...(match[2] === undefined ? {} : { op: match[2], value: match[3] ?? '' }) });
      }
      index = end + 1;
      continue;
    }
    if (char === ':') {
      if (text[index + 1] === ':') {
        compound.unsupported.push('pseudo-element');
        index += 2;
        continue;
      }
      const match = /^:([a-z-]+)/.exec(text.slice(index));
      if (match === null) { index += 1; continue; }
      const name = match[1]!;
      let cursor = index + match[0].length;
      let arg: string | undefined;
      if (text[cursor] === '(') {
        arg = readBalanced(cursor);
        cursor = text.indexOf(')', cursor) + 1;
      }
      if (name === 'not') compound.nots.push(parseSelectorCompound(arg ?? ''));
      else if (name === 'has') compound.has.push(parseSelectorCompound(arg ?? ''));
      else if (['hover', 'focus', 'focus-visible', 'active', 'disabled'].includes(name)) compound.pseudos.push(name);
      else if (name === 'enabled') { /* default state: no patch */ }
      else if (['first-child', 'last-child', 'only-child', 'nth-child', 'empty'].includes(name)) compound.structural.push({ name, ...(arg === undefined ? {} : { arg }) });
      else compound.unsupported.push(`:${name}${arg === undefined ? '' : '(...)'}`);
      index = cursor;
      continue;
    }
    if (/[A-Za-z_]/.test(char)) {
      const match = /^[A-Za-z][A-Za-z0-9_-]*/.exec(text.slice(index));
      if (match !== null) {
        compound.tag = match[0].toLowerCase();
        index += match[0].length;
        continue;
      }
    }
    index += 1;
  }
  return compound;
}

function specificityOf(steps: SelectorStep[]): number {
  let value = 0;
  for (const step of steps) {
    value += 10 * (step.compound.classes.length + step.compound.attrs.length + step.compound.pseudos.length + step.compound.structural.length);
    if (step.compound.tag !== undefined) value += 1;
  }
  return value;
}

function nthMatches(arg: string, index: number): boolean {
  const text = arg.trim().toLowerCase();
  if (text === 'odd') return index % 2 === 0;
  if (text === 'even') return index % 2 === 1;
  if (/^\d+$/.test(text)) return index === Number(text) - 1;
  const match = /^([+-]?\d*)n(?:([+-]\d+))?$/.exec(text);
  if (match === null) return false;
  const a = match[1] === '' || match[1] === '+' ? 1 : match[1] === '-' ? -1 : Number(match[1]);
  const b = match[2] === undefined ? 0 : Number(match[2]);
  for (let n = 0; n < 100; n += 1) {
    const value = a * n + b;
    if (value === index + 1) return true;
    if (a > 0 && value > index + 1) break;
  }
  return false;
}

function mergeStyle(target: IrStyle, source: IrStyle): void {
  for (const [key, value] of Object.entries(source)) {
    if (key === 'states') {
      const states = (target.states ??= {});
      for (const [state, patch] of Object.entries(value as Record<string, IrStylePatch>)) {
        states[state as StyleState] = { ...(states[state as StyleState] ?? {}), ...patch };
      }
      continue;
    }
    (target as Record<string, unknown>)[key] = value;
  }
}

function indent(code: string, spaces = 2): string {
  const prefix = ' '.repeat(spaces);
  return code.split('\n').map((line) => (line === '' ? line : `${prefix}${line}`)).join('\n');
}

/** Compile one package directory. */
export function compilePackage(pkgDir: string, options: CompileOptions): CompileResult {
  return new PackageCompiler(pkgDir, options).compile();
}













