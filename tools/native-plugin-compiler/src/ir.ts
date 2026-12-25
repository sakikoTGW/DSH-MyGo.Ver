/**
 * IR v0 鈥?the frozen boundary between the transpiler (this package) and the Go
 * native runtime (`internal/nativeplugin`).
 *
 * Version 0 was agreed in `.research/native-plugin/spec/00-overview.md` and
 * extended additively with np-runtime: every field below is either from the
 * overview example or an optional additive field np-runtime's `ir.go` accepts.
 * Unknown style keys / enum members must not be emitted: the Go loader rejects
 * them with the styleId and field name.
 *
 * Expression / handler / list ids (`e*`, `h*`, `l*`) are only referenced here;
 * their bodies live in `logic.js` (`__np.e3(ctx)`, `__np.h1(ctx, ev)` ...).
 */

export const IR_VERSION = 0 as const;

export const ELEMENT_TAGS = [
  'div', 'span', 'button', 'input', 'label', 'a', 'ul', 'li', 'p', 'h1', 'h2', 'h3', 'svg', 'path', 'use', 'img', 'textarea',
  'select', 'option',
] as const;
export type ElementTag = (typeof ELEMENT_TAGS)[number];

/** Events the Go runtime dispatches (`events` keys). */
export const EVENT_NAMES = [
  'onClick', 'onChange', 'onKeyDown', 'onFocus', 'onBlur', 'onPointerEnter', 'onPointerLeave',
  'onDiscard', 'onDone', 'onKeyUpCapture', 'onCompositionStartCapture', 'onCompositionEndCapture',
] as const;
export type EventName = (typeof EVENT_NAMES)[number];

export const STYLE_STATES = ['hover', 'focus', 'focus-visible', 'active', 'disabled'] as const;
export type StyleState = (typeof STYLE_STATES)[number];

/**
 * Slot cardinality and data context, verbatim from the official contract
 * (`packages/client/ui-slots/src/index.ts:101` `SlotKind`, `:104` `SlotScope`).
 * The compiler only needs them for a `children` declaration and for the kind a
 * registration's options are checked against (`src/slots.ts`).
 */
export const SLOT_KINDS = ['single', 'list', 'keyed', 'chain', 'hoc'] as const;
export type SlotKind = (typeof SLOT_KINDS)[number];

export const SLOT_SCOPES = ['root', 'session', 'session-maybe'] as const;
export type SlotScope = (typeof SLOT_SCOPES)[number];

/**
 * One child-slot declaration (`ChildrenDecl` / `SlotSpec`, official
 * `ui-slots/src/index.ts:165-182`): declaring a child slot authorizes the
 * registering entry to render it and fixes its kind/scope at registration time.
 */
export interface IrSlotChildSpec {
  kind: SlotKind;
  scope: SlotScope;
  /** Official `inline: true`: the seat renders inline content, not a block. */
  inline?: boolean;
  /**
   * Slot-level inject face the declaration binds (`SlotSpec.inject`, official
   * `ui-slots/src/index.ts:165-179`): the member names every entry of the child
   * slot receives (`inject: { hooks: { tabInfo } }` -> `["hooks"]`).
   */
  inject?: string[];
}

/** CSS lengths: px as a number, or a percentage / `fill` / `auto` as a string. */
/** A viewport-relative length expression (allowed only in width/height/min/max/flexBasis/position.inset). */
export type IrLengthExpression =
  | { kind: 'anchor'; side: 'top' | 'right' | 'bottom' | 'left' }
  | { kind: 'vw' | 'vh' | 'vmin' | 'vmax'; value: number }
  | { kind: 'calc'; op: 'add' | 'sub' | 'mul' | 'div'; terms: IrLength[] }
  | { kind: 'min' | 'max'; terms: IrLength[] }
  | { kind: 'clamp'; min: IrLength; value: IrLength; max: IrLength };

/** A CSS length: px number, percentage / auto / fill string, or a viewport-relative expression. */
export type IrLength = number | string | IrLengthExpression;

/** CSS positioning of one element (runtime absolute targets the direct parent padding box). */
export interface IrPosition {
  kind: 'relative' | 'absolute' | 'fixed' | 'static';
  inset?: IrEdges;
  zIndex?: number;
}

/** Ordered CSS fallback placement consumed by native AttachTo flip and window fit. */
export interface IrPositionTryFallback {
  name: string;
  inset?: IrEdges;
  alignSelf?: 'start' | 'end' | 'safe start' | 'safe end';
  justifySelf?: 'start' | 'end' | 'safe start' | 'safe end';
}

export interface IrEdges {
  top?: IrLength;
  right?: IrLength;
  bottom?: IrLength;
  left?: IrLength;
}

export interface IrBorder {
  width: number;
  color: string;
}

/** One `box-shadow` layer (IR v0 carries one; MyGo paints one outer + one inner shadow). */
export interface IrBoxShadow {
  x: number;
  y: number;
  blur: number;
  spread: number;
  color: string;
  inset?: boolean;
}

export interface IrGradientStop {
  /** Place along the gradient line, 0..1 (CSS color stops). */
  pos: number;
  color: string;
}

/** The gradient an element paints (`background-image`), as runtime §13 defines it. */
export interface IrBackgroundImage {
  kind: 'linear';
  /** CSS degrees clockwise from upwards; 0 = to top, 90 = to right, 180 (default) = to bottom. */
  angle?: number;
  /** Two-color shorthand; ignored when `stops` has two or more entries. */
  from?: string;
  to?: string;
  stops?: IrGradientStop[];
}

export type IrDisplay = 'flex' | 'inline-flex' | 'block' | 'inline' | 'none' | 'contents';
export type IrFlexDirection = 'row' | 'column' | 'row-reverse' | 'column-reverse';
export type IrAlign = 'flex-start' | 'center' | 'flex-end' | 'stretch' | 'baseline';
export type IrJustify = 'flex-start' | 'center' | 'flex-end' | 'space-between' | 'space-around' | 'space-evenly';
export type IrOverflow = 'visible' | 'hidden' | 'auto' | 'scroll';
export type IrTextAlign = 'left' | 'center' | 'right' | 'justify' | 'start' | 'end';
export type IrWhiteSpace = 'normal' | 'nowrap' | 'pre-wrap' | 'pre';
export type IrTextOverflow = 'ellipsis' | 'clip';

/** One resolved style entry (`styles[styleId]`). Every field is optional. */
export interface IrStyle {
  padding?: IrEdges;
  margin?: IrEdges;
  gap?: number;
  rowGap?: number;
  columnGap?: number;
  radius?: IrLength;
  fontSize?: number;
  lineHeight?: IrLength;
  fontWeight?: number;
  opacity?: number;
  background?: string;
  backgroundImage?: IrBackgroundImage;
  /** One shadow layer, or several merged by the runtime (one outer + one inset are painted). */
  boxShadow?: IrBoxShadow | IrBoxShadow[];
  color?: string;
  border?: IrBorder;
  borderTop?: IrBorder;
  borderRight?: IrBorder;
  borderBottom?: IrBorder;
  borderLeft?: IrBorder;
  flexDirection?: IrFlexDirection;
  alignItems?: IrAlign;
  justifyContent?: IrJustify;
  alignSelf?: IrAlign;
  flexWrap?: 'wrap' | 'nowrap' | 'wrap-reverse';
  display?: IrDisplay;
  overflow?: IrOverflow;
  width?: IrLength;
  height?: IrLength;
  minWidth?: IrLength;
  minHeight?: IrLength;
  maxWidth?: IrLength;
  maxHeight?: IrLength;
  flexGrow?: number;
  flexShrink?: number;
  flexBasis?: IrLength;
  /** CSS positioning; absolute is relative to the direct parent's padding box. */
  position?: IrPosition;
  anchorName?: string;
  positionAnchor?: string;
  justifySelf?: 'start' | 'end' | 'safe start' | 'safe end';
  positionTryFallbacks?: IrPositionTryFallback[];
  textAlign?: IrTextAlign;
  whiteSpace?: IrWhiteSpace;
  textOverflow?: IrTextOverflow;
  cursor?: string;
  fontFamily?: string;
  letterSpacing?: number;
  states?: Partial<Record<StyleState, IrStylePatch>>;
  /** Width breakpoint patches, keyed by `ir.breakpoints` names (wide → narrow merge). */
  media?: Record<string, IrStylePatch>;
}

/** Same keys as `IrStyle` minus the nested state map (pseudo-class deltas). */
export type IrStylePatch = Omit<IrStyle, 'states'>;

/** A JSX value compiled into an IR node, used in a component prop position. */
export interface IrNodeRefValue {
  /** Node id (`r<number>`) the runtime materialises and passes as the prop value. */
  node: string;
}

export type IrPropValue =
  | string
  | number
  | boolean
  | null
  | { expr: string }
  | IrNodeRefValue;

/** Component props may nest node/expr placeholders inside objects/arrays. */
export type IrPropsValue =
  | IrPropValue
  | IrPropsValue[]
  | { [key: string]: IrPropsValue };

export type IrProps = Record<string, IrPropsValue>;

export interface IrElementNode {
  kind: 'element';
  tag: ElementTag;
  style?: string;
  /** Logic expression ids evaluated in the component owner scope. */
  anchorNameExpr?: string;
  positionAnchorExpr?: string;
  children?: string[];
  events?: Partial<Record<EventName, string>>;
  key?: string;
  /** Explicit dynamic JSX key (`key={expr}`), evaluated before the list index fallback. */
  keyExpr?: string;
  /** Native ref handle id (the runtime exposes `ctx.ref(id)`; handle ids are node ids). */
  ref?: string;
  /** `ref={fn}` callback handler id (`ev={type:'ref', ref, mounted}`). */
  refCallback?: string;
  /** Static attributes for form controls / accessibility (`input` & friends). */
  props?: IrProps;
}

export interface IrTextNode {
  kind: 'text';
  /** Exactly one of `value` / `expr`. */
  value?: string;
  expr?: string;
}

export interface IrComponentNode {
  kind: 'component';
  /** Native primitives sink ref callbacks to their rendered element. */
  refCallback?: string;
  /** Key of `components` for a plugin component, otherwise a primitive name. */
  ref: string;
  props?: IrProps;
  /** Expressions returning prop bags merged left-to-right over `props`. */
  spreads?: string[];
  children?: string[];
  style?: string;
  anchorNameExpr?: string;
  positionAnchorExpr?: string;
  key?: string;
  /** Explicit dynamic JSX key (`key={expr}`), evaluated before the list index fallback. */
  keyExpr?: string;
}

export interface IrSvgUseNode {
  kind: 'svgUse';
  icon: string;
  style?: string;
  key?: string;
  /** Explicit dynamic JSX key (`key={expr}`), evaluated before the list index fallback. */
  keyExpr?: string;
  /** Icon presentation props (`size`, `aria-hidden`) the runtime may honour. */
  props?: IrProps;
}

export interface IrConditionalNode {
  kind: 'conditional';
  expr: string;
  /** 1 or 2 child node ids: then, optionally else. */
  children: string[];
}

/** A nonvisual SessionProvider: owned-reference expression, ready child, optional empty child. */
export interface IrSessionAreaNode {
  kind: 'sessionArea';
  expr: string;
  children: string[];
}

export interface IrListNode {
  kind: 'list';
  expr: string;
  /** Item template; rendered once per array element. */
  children: string[];
  /** Names bound in item scope; defaults documented in `compiler.md`. */
  item?: string;
  index?: string;
}

/**
 * Owner-provided content for a named slot (`props.renderSlot(name, props)` /
 * `renderFactorySlot(name, props)`). The runtime looks the content up in its
 * slot registry and passes the resolved props; a missing slot renders an empty
 * placeholder and reports a diagnostic, never a silent drop.
 */
export interface IrSlotNode {
  kind: 'slot';
  /** Static slot name from the source. */
  name: string;
  /** Expressions returning prop bags merged in order (function values allowed). */
  spreads?: string[];
  /** Static prop values (rarely used; spreads cover dynamic bags). */
  props?: IrProps;
  key?: string;
  /** Explicit dynamic JSX key (`key={expr}`), evaluated before the list index fallback. */
  keyExpr?: string;
  /**
   * Owner content of a hoc dispatch (`HocRenderOpts.children`, official
   * `ui-slots/src/index.ts:289-303`): the node ids every live layer wraps, and
   * the innermost content a layer that renders its `children` prop shows. A hoc
   * slot with no layer renders these unchanged.
   */
  children?: string[];
  /**
   * Dispatch key of one render occurrence (`HocRenderOpts.entryKey` / the
   * keyed `RenderOpts` key): only entries registered under this key (plus
   * wildcard entries) apply. Static in the IR; a dynamic key is a compile error.
   */
  entryKey?: string;
}

/**
 * The framework-injected children of the component being rendered
 * (`HocShare.children`, official `ui-slots/src/index.ts:377-378`): a hoc layer
 * component receives the next inner layer, or the owner's content at the
 * innermost layer, as its `children` prop and renders it here.
 */
export interface IrChildrenNode {
  kind: 'children';
}

export interface IrFragmentNode {
  kind: 'fragment';
  /** Children render in this order in the parent layout; no box of its own. */
  children: string[];
}

/** Body portal children enter the native overlay queue in their owner scope. */
export interface IrPortalNode {
  kind: 'portal';
  target: 'body';
  children: string[];
}

export type IrNode =
  | IrPortalNode
  | IrElementNode
  | IrTextNode
  | IrComponentNode
  | IrSvgUseNode
  | IrConditionalNode
  | IrSessionAreaNode
  | IrListNode
  | IrSlotNode
  | IrFragmentNode
  | IrChildrenNode;

export type IrHook =
  | { kind: 'state'; slot: number; init: IrPropValue; initExpr?: string }
  | { kind: 'ref'; slot: number; init?: IrPropsValue }
  | { kind: 'local'; slot: number; init: IrPropValue }
  | { kind: 'memo'; slot: number }
  | { kind: 'callback'; slot: number }
  /** depsExpr returns undefined for every commit, [] for mount, or current dependency values. */
  | { kind: 'effect'; slot: number; deps?: string[]; depsExpr?: string; run?: string }
  | { kind: 'context'; slot: number; name: string };

export interface IrComponent {
  /** Root node id rendered for this component. */
  render: string;
  hooks: IrHook[];
}

export interface IrSlot {
  name: string;
  component: string;
  id?: string;
  /** Display title (`slots.register({ title })`), when statically known. */
  title?: string;
  /** Icon name (`slots.register({ icon })`), when statically known. */
  icon?: string;
  /** Ordering hint (`slots.register({ order })`), when statically known. */
  order?: number;
  /**
   * Keyed dispatch key (`KindOptions` for keyed slots, official
   * `ui-slots/src/index.ts:807-811`): the owner dispatch renders only entries
   * registered under its `entryKey`, plus wildcard entries registered without a
   * key. Official keyed registrations always carry one.
   */
  key?: string;
  /**
   * Cell shadowing rank (`KindOptions`, official `ui-slots/src/index.ts:788-800,
   * 840-846`): ascending, default 0, the lowest renders in one cell; a second
   * registration at the same priority is an official runtime error.
   */
  priority?: number;
  /**
   * Chain routing selector (`KindOptions` for chain slots, official
   * `ui-slots/src/index.ts:819-824`): a logic function id (`sN`) that receives
   * the owner props and returns the component's `matched` prop, or null to pass
   * to the next chain entry. Every chain entry owes one.
   */
  select?: string;
  /**
   * Child-slot declaration (`BaseOptions.children`, `ChildrenDecl`, official
   * `ui-slots/src/index.ts:864-887`): declares + authorizes + fixes the runtime
   * spec of the slots this entry renders. Slot name -> spec.
   */
  children?: Record<string, IrSlotChildSpec>;
  /**
   * Store seat (`BaseOptions.store`, `StoreDecl`, official
   * `ui-slots/src/index.ts:876-877`): the name of the store the component reads
   * through `props.useStore(selectorId)` / writes through `props.actions.<verb>`
   * (`packages/client/store/src/contract.ts:134`). The store itself is declared
   * by `ctx.defineStore({name, init, actions})` in `__np.apply` (see
   * `coverage.compiled.stores`); the runtime's superset also accepts a logic id
   * (`eN`/`sN`/`aN`) it evaluates to the name at registration time.
   */
  store?: string;
  /**
   * Dictionary namespace (`BaseOptions.locale`, official
   * `ui-slots/src/index.ts:884`): the framework synthesizes the `t` seat from
   * this namespace, so the IR carries the namespace, never the dictionaries.
   */
  locale?: string;
  /**
   * Injected face keys (`BaseOptions` sibling `inject`, official
   * `ui-slots/src/index.ts:900`): the names the registration's `inject()`
   * returns. The values are service closures that live in `logic.js`; the IR
   * records the names so the host can report a face it cannot bind.
   */
  inject?: string[];
  /** Registrant identity label for diagnostics (`BaseOptions.registrant`). */
  registrant?: string;
  /** Static display label (`SlotLabel`, list slots). */
  label?: string;
  /** Thunked display label lowered to an expression id: `() => t('title')`. */
  labelExpr?: string;
  /**
   * Keyed dispatch key lowered to an expression id: the plugin computes the key
   * at registration time (`key: id`), so the IR carries the lowering and the
   * runtime dispatches the entry under the value it evaluates to.
   */
  keyExpr?: string;
}

/**
 * One caller-selectable local Component position of a Component Factory
 * (official `FactoryLocalSlotDef`, `ui-slots/src/index.ts:143-146`; the erased
 * definition field `StoredFactory.slots`, `:785`): a registration declares the
 * position and its data scope (`RuntimeFactorySlots`, `:686-688`), and the
 * remaining `SlotSpec` members (`:165-174`) travel with it when the source states
 * them, so nothing a registration wrote is dropped here.
 *
 * `scope` is the only member the native factory seat binds
 * (`slotsapi.FactoryLocalSlotDef`); `kind`/`inline`/`inject` stay declaration
 * facts of the document.
 */
export interface IrFactorySlotSpec {
  scope: SlotScope;
  /** Declared cardinality (`SlotSpec.kind`, official `:166`), when the source states one. */
  kind?: SlotKind;
  /** Declared inline rendering (`SlotSpec.inline`, official `:169`). */
  inline?: boolean;
  /**
   * Slot-level inject face member names (`SlotSpec.inject`, official `:170-174`):
   * name -> the members every entry of that position receives.
   */
  inject?: string[];
}

/**
 * One Component Factory definition (`SlotFactoryDef`, official
 * `ui-slots/src/index.ts:149-157`; the definition Component itself is the second
 * argument of `registerFactory`, `:769-774`).
 *
 * A Factory definition is not a slot seat, so it never appears in `ir.slots`: the
 * synthesized `__np.apply` replays the call and the runtime records the
 * definition (`slot_factory.go`). The IR records the declaration the replay
 * cannot express — the declared spec of each local Component position — which is
 * why a definition without local positions carries no entry here: its name,
 * scope, locale and default local Components already travel in the replay.
 */
export interface IrFactory {
  name: string;
  /** The definition Component (`ir.components` id). */
  component: string;
  /** Data scope every occurrence inherits (`SlotFactoryDef.scope`, `:150`). */
  scope: SlotScope;
  /** Dictionary namespace (`SlotFactoryDef.locale`, `:155`), when declared. */
  locale?: string;
  /** Local Component positions by position name (official `RuntimeFactorySlots`, `:686-688`). */
  slots?: Record<string, IrFactorySlotSpec>;
}

export interface IrPlugin {
  name: string;
  entry: string;
  /** Node the runtime renders when the plugin has no slots. */
  root?: string;
  /**
   * Cordis service dependencies the package declares (`export const inject =
   * [...]`). Informational for the host: the native runtime must bind these
   * faces before `apply` replays, and a missing one is a load-time diagnostic,
   * never a silently absent service.
   */
  inject?: string[];
}

/**
 * One locale namespace's dictionaries, as the host loads them
 * (`ctx.locale.register(ns, dicts)`, official
 * `packages/client/locale/src/client/index.ts:379-421`):
 *
 * - multi-language: `{ "zh": { "key": "文本" }, "en": { "key": "text" } }`
 * - single-language shorthand: `{ "key": "文本" }` (applies to the active language)
 *
 * `{name}` placeholders stay in the text: the runtime interpolates them.
 */
export type IrLocaleNamespace = Record<string, string | Record<string, string>>;

export interface PluginIr {
  version: 0;
  plugin: IrPlugin;
  styles: Record<string, IrStyle>;
  components: Record<string, IrComponent>;
  nodes: Record<string, IrNode>;
  slots: IrSlot[];
  /**
   * Component Factory declarations that carry local Component positions: the
   * declaration part the `__np.apply` replay cannot express. `name`/`component`/
   * `scope`/`locale` mirror the replay (the runtime cross-checks them, so a
   * document whose two halves disagree is reported instead of guessing), and
   * `slots` carries each position's declared spec (`slot_factory.go`).
   */
  factories?: IrFactory[];
  /** Named max-width breakpoints (DIP, inclusive); style.media references these names. */
  breakpoints?: Record<string, number>;
  /**
   * Locale dictionaries registered by the package, keyed by namespace. Only the
   * dictionaries travel: `ir.slots[].locale` names the namespace a seat uses,
   * and the host resolves `t(ns, key, params)` against this table (active
   * language → en → zh → any, then `common`).
   */
  locale?: Record<string, IrLocaleNamespace>;
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

const LENGTH_STRING = /^(?:-?\d+(?:\.\d+)?(?:px|%|em|rem|ch|vw|vh|vmin|vmax)?|auto|fill|fit-content|none|max-content|min-content)$/;

function checkLengthValue(value: unknown, where: string, problems: string[], allowExpression: boolean): void {
  if (typeof value === 'number') {
    if (!Number.isFinite(value)) problems.push(`${where}: length must be finite, got ${String(value)}`);
    return;
  }
  if (typeof value === 'string' && LENGTH_STRING.test(value)) {
    if (!allowExpression && /(?:vw|vh|vmin|vmax)$/.test(value)) {
      problems.push(`${where}: viewport units are only allowed in width/height/min/max/flexBasis/position.inset`);
    }
    return;
  }
  if (allowExpression && isPlainObject(value)) {
    checkLengthExpression(value, where, problems);
    return;
  }
  problems.push(`${where}: length must be a number, a length string, or a length expression, got ${JSON.stringify(value)}`);
}

function checkLengthExpression(value: Record<string, unknown>, where: string, problems: string[]): void {
  const kind = value.kind;
  const lengthTerm = (term: unknown, at: string): void => {
    if (typeof term === 'string' && term.endsWith('%')) {
      problems.push(`${at}: percentages are not allowed inside calc/min/max/clamp`);
      return;
    }
    if (typeof term === 'string' && /(?:vw|vh|vmin|vmax)$/.test(term)) return;
    if (isPlainObject(term)) checkLengthExpression(term, at, problems);
    else if (typeof term !== 'number' && typeof term !== 'string') problems.push(`${at}: invalid length term ${JSON.stringify(term)}`);
  };
  if (kind === 'anchor') {
    if (!['top', 'right', 'bottom', 'left'].includes(String(value.side))) problems.push(`${where}.side: top|right|bottom|left required`);
    if (Object.keys(value).some(key => key !== 'kind' && key !== 'side')) problems.push(`${where}: unknown key in anchor length expression`);
    return;
  }
  if (kind === 'vw' || kind === 'vh' || kind === 'vmin' || kind === 'vmax') {
    if (typeof value.value !== 'number' || !Number.isFinite(value.value)) problems.push(`${where}.value: finite number required`);
    if (Object.keys(value).some((key) => key !== 'kind' && key !== 'value')) problems.push(`${where}: unknown key in viewport length expression`);
    return;
  }
  if (kind === 'calc') {
    if (!['add', 'sub', 'mul', 'div'].includes(String(value.op))) problems.push(`${where}.op: add|sub|mul|div required`);
    if (!Array.isArray(value.terms) || value.terms.length < 2) problems.push(`${where}.terms: at least two terms required`);
    else value.terms.forEach((term, index) => lengthTerm(term, `${where}.terms[${index}]`));
    return;
  }
  if (kind === 'min' || kind === 'max') {
    if (!Array.isArray(value.terms) || value.terms.length === 0) problems.push(`${where}.terms: at least one term required`);
    else value.terms.forEach((term, index) => lengthTerm(term, `${where}.terms[${index}]`));
    return;
  }
  if (kind === 'clamp') {
    for (const key of ['min', 'value', 'max'] as const) {
      if (value[key] === undefined) problems.push(`${where}.${key}: required`);
      else lengthTerm(value[key], `${where}.${key}`);
    }
    return;
  }
  problems.push(`${where}.kind: vw|vh|vmin|vmax|calc|min|max|clamp required`);
}

function checkLength(value: unknown, where: string, problems: string[], allowExpression = false): void {
  checkLengthValue(value, where, problems, allowExpression);
}

const COLOR = /^#[0-9a-f]{3,8}$|^rgba?\(|^hsla?\(|^transparent$|^currentcolor$/i;

function checkColor(value: unknown, where: string, problems: string[]): void {
  if (typeof value !== 'string' || !COLOR.test(value)) problems.push(`${where}: color must be a css color string, got ${JSON.stringify(value)}`);
}

const STYLE_ENUMS: Record<string, readonly string[]> = {
  justifySelf: ['start', 'end', 'safe start', 'safe end'],
  display: ['flex', 'inline-flex', 'block', 'inline', 'none', 'contents'],
  flexDirection: ['row', 'column', 'row-reverse', 'column-reverse'],
  alignItems: ['flex-start', 'center', 'flex-end', 'stretch', 'baseline'],
  alignSelf: ['flex-start', 'center', 'flex-end', 'stretch', 'baseline'],
  justifyContent: ['flex-start', 'center', 'flex-end', 'space-between', 'space-around', 'space-evenly'],
  flexWrap: ['wrap', 'nowrap', 'wrap-reverse'],
  overflow: ['visible', 'hidden', 'auto', 'scroll'],
  textAlign: ['left', 'center', 'right', 'justify', 'start', 'end'],
  whiteSpace: ['normal', 'nowrap', 'pre-wrap', 'pre'],
  textOverflow: ['ellipsis', 'clip'],
};

const STYLE_NUMBERS = ['gap', 'rowGap', 'columnGap', 'fontSize', 'fontWeight', 'opacity', 'flexGrow', 'flexShrink', 'letterSpacing'] as const;
const STYLE_LENGTHS = ['radius', 'lineHeight', 'width', 'height', 'minWidth', 'minHeight', 'maxWidth', 'maxHeight', 'flexBasis'] as const;
/** Lengths that may carry viewport-relative expressions (runtime contract). */
const STYLE_EXPRESSION_LENGTHS = ['width', 'height', 'minWidth', 'minHeight', 'maxWidth', 'maxHeight', 'flexBasis'] as const;
const STYLE_COLORS = ['background', 'color'] as const;
const STYLE_EDGES = ['padding', 'margin'] as const;
const STYLE_BORDERS = ['border', 'borderTop', 'borderRight', 'borderBottom', 'borderLeft'] as const;
const STYLE_STRINGS = ['cursor', 'fontFamily', 'background', 'color', 'anchorName', 'positionAnchor'] as const;
/** Nested style objects the runtime decodes strictly (runtime.md §13). */
const STYLE_OBJECTS = ['boxShadow', 'backgroundImage'] as const;
const GAP_KEYS = ['gap', 'rowGap', 'columnGap'] as const;

/** Hex-only colors, the only form the runtime's boxShadow/backgroundImage decoder accepts. */
const HEX_COLOR = /^#(?:[0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})$/i;
/** Largest |DIP| a shadow field may carry (mirrors css.ts SHADOW_MAX_DIP). */
const SHADOW_MAX_DIP = 1e6;
const BOX_SHADOW_KEYS = ['x', 'y', 'blur', 'spread', 'color', 'inset'] as const;
const BACKGROUND_IMAGE_KEYS = ['kind', 'from', 'to', 'angle', 'stops'] as const;
const MAX_GRADIENT_STOPS = 32;

/** Keys every style object may carry (`states` is handled separately). */
export const STYLE_KEYS: readonly string[] = [
  ...STYLE_EDGES, ...STYLE_NUMBERS, ...STYLE_LENGTHS, ...STYLE_COLORS, ...STYLE_BORDERS,
  ...Object.keys(STYLE_ENUMS), ...STYLE_STRINGS, ...STYLE_OBJECTS, 'position', 'media', 'positionTryFallbacks',
];

const POSITION_KINDS = ['relative', 'absolute', 'fixed', 'static'] as const;

function checkPosition(value: unknown, where: string, problems: string[]): void {
  if (!isPlainObject(value)) {
    problems.push(`${where}: position must be {kind, inset?, zIndex?}`);
    return;
  }
  if (!(POSITION_KINDS as readonly string[]).includes(String(value.kind))) {
    problems.push(`${where}.kind: must be one of ${POSITION_KINDS.join('|')} (sticky is not lowered)`);
  }
  if (value.inset !== undefined) {
    if (!isPlainObject(value.inset)) problems.push(`${where}.inset: edges object required`);
    else {
      for (const side of ['top', 'right', 'bottom', 'left']) {
        const edge = (value.inset as Record<string, unknown>)[side];
        if (edge === undefined) continue;
        checkLength(edge, `${where}.inset.${side}`, problems, true);
      }
    }
  }
  if (value.zIndex !== undefined && (typeof value.zIndex !== 'number' || !Number.isFinite(value.zIndex))) {
    problems.push(`${where}.zIndex: finite number required`);
  }
}

function checkBoxShadow(value: unknown, where: string, problems: string[]): void {
  if (!isPlainObject(value)) {
    problems.push(`${where}: boxShadow must be {x, y, blur, spread, color, inset?}`);
    return;
  }
  for (const key of Object.keys(value)) {
    if (!(BOX_SHADOW_KEYS as readonly string[]).includes(key)) {
      problems.push(`${where}: unknown boxShadow key '${key}' (allowed: ${BOX_SHADOW_KEYS.join(', ')})`);
    }
  }
  for (const key of ['x', 'y', 'blur', 'spread'] as const) {
    const field = value[key];
    if (typeof field !== 'number' || !Number.isFinite(field)) problems.push(`${where}.${key}: a finite DIP number is required`);
    else if (Math.abs(field) > SHADOW_MAX_DIP) problems.push(`${where}.${key}: ${field} is outside the ±${SHADOW_MAX_DIP} DIP range`);
  }
  if (typeof value.blur === 'number' && value.blur < 0) problems.push(`${where}.blur: blur must not be negative, got ${value.blur}`);
  if (typeof value.color !== 'string' || !HEX_COLOR.test(value.color)) {
    problems.push(`${where}.color: '#rgb' / '#rgba' / '#rrggbb' / '#rrggbbaa' is required`);
  }
  if (value.inset !== undefined && typeof value.inset !== 'boolean') problems.push(`${where}.inset: boolean required`);
}

function checkBackgroundImage(value: unknown, where: string, problems: string[]): void {
  if (!isPlainObject(value)) {
    problems.push(`${where}: backgroundImage must be {kind: "linear", angle?, from?, to?, stops?}`);
    return;
  }
  for (const key of Object.keys(value)) {
    if (!(BACKGROUND_IMAGE_KEYS as readonly string[]).includes(key)) {
      problems.push(`${where}: unknown backgroundImage key '${key}' (allowed: ${BACKGROUND_IMAGE_KEYS.join(', ')})`);
    }
  }
  if (value.kind !== 'linear') {
    problems.push(`${where}.kind: 'linear' is required (IR v0 carries linear gradients only)`);
  }
  if (value.angle !== undefined && (typeof value.angle !== 'number' || !Number.isFinite(value.angle))) {
    problems.push(`${where}.angle: CSS degrees as a finite number required`);
  }
  const stops = value.stops;
  if (stops !== undefined) {
    if (!Array.isArray(stops)) {
      problems.push(`${where}.stops: an array of {pos, color} is required`);
      return;
    }
    if (stops.length === 0) {
      // An empty stop list defers to from/to, exactly like the runtime decoder.
    } else if (stops.length < 2) {
      problems.push(`${where}.stops: a gradient needs at least two color stops`);
      return;
    } else if (stops.length > MAX_GRADIENT_STOPS) {
      problems.push(`${where}.stops: ${stops.length} stops is more than the ${MAX_GRADIENT_STOPS} the renderer carries`);
      return;
    } else {
      let previous = 0;
      stops.forEach((stop, index) => {
        const at = `${where}.stops[${index}]`;
        if (!isPlainObject(stop)) {
          problems.push(`${at}: must be {pos, color}`);
          return;
        }
        for (const key of Object.keys(stop)) {
          if (key !== 'pos' && key !== 'color') problems.push(`${at}: unknown stop key '${key}' (allowed: pos, color)`);
        }
        if (typeof stop.pos !== 'number' || !Number.isFinite(stop.pos) || stop.pos < 0 || stop.pos > 1) {
          problems.push(`${at}.pos: a number in 0..1 is required`);
        } else {
          if (index > 0 && stop.pos < previous) problems.push(`${at}.pos: ${stop.pos} comes after ${previous}; stops must be non-decreasing`);
          previous = stop.pos;
        }
        if (typeof stop.color !== 'string' || !HEX_COLOR.test(stop.color)) {
          problems.push(`${at}.color: '#rgb' / '#rrggbb' / '#rrggbbaa' is required`);
        }
      });
      return;
    }
  }
  for (const field of ['from', 'to'] as const) {
    const color = value[field];
    if (color === undefined) {
      if (stops === undefined || (Array.isArray(stops) && stops.length === 0)) {
        problems.push(`${where}.${field}: a linear gradient needs from and to, or at least two stops`);
      }
      continue;
    }
    if (typeof color !== 'string' || !HEX_COLOR.test(color)) problems.push(`${where}.${field}: a hex color is required`);
  }
}

function checkStyleDecl(style: unknown, where: string, problems: string[], allowStates: boolean, breakpointNames: readonly string[] = []): void {
  if (!isPlainObject(style)) {
    problems.push(`${where}: style must be an object`);
    return;
  }
  for (const [key, value] of Object.entries(style)) {
    if (value === undefined) continue;
    const at = `${where}.${key}`;
    if (key === 'media') {
      if (!allowStates) {
        problems.push(`${at}: media is only allowed on a style entry, not inside a state/media patch`);
        continue;
      }
      if (!isPlainObject(value)) {
        problems.push(`${at}: media must be an object keyed by breakpoint name`);
        continue;
      }
      for (const [name, patch] of Object.entries(value)) {
        if (!breakpointNames.includes(name)) {
          problems.push(`${at}.${name}: unknown breakpoint (ir.breakpoints has ${breakpointNames.join(', ') || 'none'})`);
          continue;
        }
        checkStyleDecl(patch, `${at}.${name}`, problems, false);
      }
      continue;
    }
    if (key === 'positionTryFallbacks') {
      if (!Array.isArray(value)) { problems.push(`${at}: ordered fallback array required`); continue; }
      value.forEach((entry, index) => {
        const path = `${at}[${index}]`;
        if (!isPlainObject(entry)) { problems.push(`${path}: fallback object required`); return; }
        if (typeof entry.name !== 'string' || !/^--[A-Za-z_][\w-]*$/.test(entry.name)) problems.push(`${path}.name: named fallback required`);
        for (const field of Object.keys(entry)) if (!['name', 'inset', 'alignSelf', 'justifySelf'].includes(field)) problems.push(`${path}.${field}: unknown fallback field`);
        if (entry.inset !== undefined) checkPosition({ kind: 'fixed', inset: entry.inset }, path, problems);
        for (const field of ['alignSelf', 'justifySelf']) if (entry[field] !== undefined && !['start', 'end', 'safe start', 'safe end'].includes(String(entry[field]))) problems.push(`${path}.${field}: start|end|safe start|safe end required`);
      });
      continue;
    }
    if (key === 'anchorName' || key === 'positionAnchor') {
      if (typeof value !== 'string' || (value !== '' && value !== 'none' && !/^--[A-Za-z_][\w-]*$/.test(value))) problems.push(`${at}: one named anchor or none required`);
      continue;
    }
    if (key === 'position') {
      checkPosition(value, at, problems);
      continue;
    }
    if (key === 'states') {
      if (!allowStates) {
        problems.push(`${at}: states are only allowed on a style entry, not inside a state patch`);
        continue;
      }
      if (!isPlainObject(value)) {
        problems.push(`${at}: states must be an object`);
        continue;
      }
      for (const [state, patch] of Object.entries(value)) {
        if (!(STYLE_STATES as readonly string[]).includes(state)) {
          problems.push(`${at}: unknown state '${state}' (allowed: ${STYLE_STATES.join(', ')})`);
          continue;
        }
        checkStyleDecl(patch, `${at}.${state}`, problems, false);
      }
      continue;
    }
    if (key === 'boxShadow') {
      if (Array.isArray(value)) {
        if (value.length === 0) problems.push(`${at}: a shadow list needs at least one layer`);
        value.forEach((layer, index) => checkBoxShadow(layer, `${at}[${index}]`, problems));
        continue;
      }
      checkBoxShadow(value, at, problems);
      continue;
    }
    if (key === 'backgroundImage') {
      checkBackgroundImage(value, at, problems);
      continue;
    }
    if ((STYLE_EDGES as readonly string[]).includes(key)) {
      if (!isPlainObject(value)) {
        problems.push(`${at}: edges must be an object`);
        continue;
      }
      for (const side of ['top', 'right', 'bottom', 'left']) {
        if ((value as Record<string, unknown>)[side] === undefined) continue;
        checkLength((value as Record<string, unknown>)[side], `${at}.${side}`, problems);
      }
      continue;
    }
    if ((STYLE_BORDERS as readonly string[]).includes(key)) {
      if (!isPlainObject(value)) {
        problems.push(`${at}: border must be {width,color}`);
        continue;
      }
      if (typeof value.width !== 'number' || !Number.isFinite(value.width)) problems.push(`${at}.width: border width must be a number`);
      checkColor(value.color, `${at}.color`, problems);
      continue;
    }
    if ((STYLE_NUMBERS as readonly string[]).includes(key)) {
      if (typeof value !== 'number' || !Number.isFinite(value)) {
        problems.push(`${at}: must be a finite number`);
      } else if ((GAP_KEYS as readonly string[]).includes(key) && value < 0) {
        problems.push(`${at}: gaps must not be negative, got ${value}`);
      }
      continue;
    }
    if ((STYLE_LENGTHS as readonly string[]).includes(key)) {
      checkLength(value, at, problems, (STYLE_EXPRESSION_LENGTHS as readonly string[]).includes(key));
      continue;
    }
    if ((STYLE_COLORS as readonly string[]).includes(key)) {
      checkColor(value, at, problems);
      continue;
    }
    const allowed = STYLE_ENUMS[key];
    if (allowed !== undefined) {
      if (typeof value !== 'string' || !allowed.includes(value)) {
        problems.push(`${at}: must be one of ${allowed.join('|')}, got ${JSON.stringify(value)}`);
      }
      continue;
    }
    if ((STYLE_STRINGS as readonly string[]).includes(key)) {
      if (typeof value !== 'string') problems.push(`${at}: must be a string`);
      continue;
    }
    problems.push(`${at}: unknown style key '${key}'`);
  }
}

const NODE_KINDS = ['portal', 'element', 'text', 'component', 'svgUse', 'conditional', 'sessionArea', 'list', 'slot', 'fragment', 'children'] as const;

/**
 * Validate one IR document. Returns every problem found; the CLI treats a
 * non-empty result as a compile failure (the Go loader would reject it).
 *
 * `logicIds` lets the caller cross-check that every referenced `e*`/`h*`/`l*`
 * id is actually emitted into `logic.js`; pass undefined to skip that check.
 */
export function validate(ir: unknown, logicIds?: {
  exprs: Set<string>;
  handlers: Set<string>;
  lists: Set<string>;
  /** Chain selector ids (`sN`) emitted by the compiler (`ir.slots[].select`). */
  selectors?: Set<string>;
}): string[] {
  const problems: string[] = [];
  if (!isPlainObject(ir)) return ['ir: must be an object'];
  if (ir.version !== IR_VERSION) return [`ir.version: expected ${IR_VERSION}, got ${String(ir.version)}`];

  const plugin = ir.plugin;
  if (!isPlainObject(plugin)) problems.push('ir.plugin: must be an object');
  else {
    if (typeof plugin.name !== 'string' || plugin.name.length === 0) problems.push('ir.plugin.name: non-empty string required');
    if (typeof plugin.entry !== 'string' || plugin.entry.length === 0) problems.push('ir.plugin.entry: non-empty string required');
    if (plugin.root !== undefined && typeof plugin.root !== 'string') problems.push('ir.plugin.root: string required');
    if (plugin.inject !== undefined) {
      if (!Array.isArray(plugin.inject)) problems.push('ir.plugin.inject: an array of service names is required');
      else {
        plugin.inject.forEach((service, index) => {
          if (typeof service !== 'string' || service.length === 0) problems.push(`ir.plugin.inject[${index}]: non-empty service name required`);
        });
      }
    }
  }

  const nodes = isPlainObject(ir.nodes) ? ir.nodes : undefined;
  const components = isPlainObject(ir.components) ? ir.components : undefined;
  const styles = isPlainObject(ir.styles) ? ir.styles : undefined;
  if (nodes === undefined) problems.push('ir.nodes: must be an object');
  if (components === undefined) problems.push('ir.components: must be an object');
  if (styles === undefined) problems.push('ir.styles: must be an object');
  if (!Array.isArray(ir.slots)) problems.push('ir.slots: must be an array');
  const breakpointNames: string[] = [];
  if (ir.breakpoints !== undefined) {
    if (!isPlainObject(ir.breakpoints)) problems.push('ir.breakpoints: must be an object name -> maxWidth');
    else {
      for (const [name, width] of Object.entries(ir.breakpoints)) {
        if (name.length === 0) problems.push('ir.breakpoints: breakpoint names must be non-empty');
        if (typeof width !== 'number' || !Number.isFinite(width) || width <= 0) {
          problems.push(`ir.breakpoints.${name}: a positive max-width number is required`);
        }
        breakpointNames.push(name);
      }
    }
  }
  if (ir.locale !== undefined) {
    if (!isPlainObject(ir.locale)) problems.push('ir.locale: must be an object namespace -> dictionaries');
    else {
      for (const [namespace, dict] of Object.entries(ir.locale)) {
        const at = `ir.locale.${namespace}`;
        if (namespace.length === 0) problems.push('ir.locale: namespace names must be non-empty');
        if (!isPlainObject(dict)) { problems.push(`${at}: must be an object (language -> {key: text} or key -> text)`); continue; }
        for (const [key, value] of Object.entries(dict)) {
          if (typeof value === 'string') {
            if (key.length === 0) problems.push(`${at}: dictionary keys must be non-empty`);
            continue;
          }
          if (isPlainObject(value)) {
            for (const [innerKey, text] of Object.entries(value)) {
              if (innerKey.length === 0) problems.push(`${at}.${key}: dictionary keys must be non-empty`);
              if (typeof text !== 'string') problems.push(`${at}.${key}.${innerKey}: translated text must be a string`);
            }
            continue;
          }
          problems.push(`${at}.${key}: must be a translation string or a language -> {key: text} object`);
        }
      }
    }
  }
  if (nodes === undefined || components === undefined || styles === undefined) return problems;

  for (const [styleId, style] of Object.entries(styles)) {
    if (!/^s\d+$/.test(styleId)) problems.push(`styles.${styleId}: style ids must be s<number>`);
    checkStyleDecl(style, `styles.${styleId}`, problems, true, breakpointNames);
  }

  const nodeExists = (id: unknown, where: string): boolean => {
    if (typeof id !== 'string') { problems.push(`${where}: node id must be a string`); return false; }
    if (!/^r\d+$/.test(id)) { problems.push(`${where}: node ids must be r<number>, got '${id}'`); return false; }
    if (!(id in nodes)) { problems.push(`${where}: unknown node '${id}'`); return false; }
    return true;
  };
  const styleExists = (id: unknown, where: string): void => {
    if (id === undefined) return;
    if (typeof id !== 'string' || !(id in styles)) problems.push(`${where}: unknown style '${String(id)}'`);
  };
  const eventsOk = (events: unknown, where: string): void => {
    if (events === undefined) return;
    if (!isPlainObject(events)) { problems.push(`${where}: events must be an object`); return; }
    for (const [name, id] of Object.entries(events)) {
      if (!(EVENT_NAMES as readonly string[]).includes(name)) problems.push(`${where}: unsupported event '${name}'`);
      if (typeof id !== 'string' || !/^h\d+$/.test(id)) problems.push(`${where}.${name}: handler id must be h<number>`);
      else if (logicIds !== undefined && !logicIds.handlers.has(id)) problems.push(`${where}.${name}: handler '${id}' missing from logic.js`);
    }
  };
  const propsValueOk = (value: unknown, where: string, allowNested: boolean, depth = 0): void => {
    if (depth > 64) { problems.push(`${where}: nested prop value exceeds 64 levels`); return; }
    if (value === null || typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') return;
    if (isPlainObject(value)) {
      const keys = Object.keys(value);
      if (keys.length === 1 && typeof value.expr === 'string') {
        if (!/^e\d+$/.test(value.expr)) problems.push(`${where}: expression id must be e<number>`);
        else if (logicIds !== undefined && !logicIds.exprs.has(value.expr)) problems.push(`${where}: expression '${value.expr}' missing from logic.js`);
        return;
      }
      if (keys.length === 1 && typeof value.node === 'string') {
        if (!allowNested) problems.push(`${where}: {node} is only allowed inside component prop objects/arrays`);
        else if (!/^r\d+$/.test(value.node)) problems.push(`${where}: node reference must be r<number>`);
        else if (!(value.node in nodes)) problems.push(`${where}: unknown node '${value.node}'`);
        return;
      }
      if (!allowNested) { problems.push(`${where}: prop must be a JSON literal, {expr}, {node}`); return; }
      for (const [key, child] of Object.entries(value)) propsValueOk(child, `${where}.${key}`, true, depth + 1);
      return;
    }
    if (Array.isArray(value)) {
      if (!allowNested) { problems.push(`${where}: array props are only allowed on component nodes`); return; }
      value.forEach((child, index) => propsValueOk(child, `${where}[${index}]`, true, depth + 1));
      return;
    }
    problems.push(`${where}: prop must be a JSON literal, {expr}, {node}, object or array`);
  };
  const propsOk = (props: unknown, where: string, allowNested = false): void => {
    if (props === undefined) return;
    if (!isPlainObject(props)) { problems.push(`${where}: props must be an object`); return; }
    for (const [name, value] of Object.entries(props)) propsValueOk(value, `${where}.${name}`, allowNested);
  };
  const exprOk = (id: unknown, where: string): void => {
    if (typeof id !== 'string' || !/^e\d+$/.test(id)) { problems.push(`${where}: expression id must be e<number>`); return; }
    if (logicIds !== undefined && !logicIds.exprs.has(id)) problems.push(`${where}: expression '${id}' missing from logic.js`);
  };
  const listOk = (id: unknown, where: string): void => {
    if (typeof id !== 'string' || !/^l\d+$/.test(id)) { problems.push(`${where}: list id must be l<number>`); return; }
    if (logicIds !== undefined && !logicIds.lists.has(id)) problems.push(`${where}: list '${id}' missing from logic.js`);
  };

  for (const [nodeId, node] of Object.entries(nodes)) {
    if (!/^r\d+$/.test(nodeId)) problems.push(`nodes.${nodeId}: node ids must be r<number>`);
    if (!isPlainObject(node)) { problems.push(`nodes.${nodeId}: must be an object`); continue; }
    const kind = node.kind;
    if (typeof kind !== 'string' || !(NODE_KINDS as readonly string[]).includes(kind)) {
      problems.push(`nodes.${nodeId}.kind: unknown node kind '${String(kind)}'`);
      continue;
    }
    styleExists(node.style, `nodes.${nodeId}.style`);
    for (const key of ['anchorNameExpr', 'positionAnchorExpr']) {
      if (node[key] === undefined) continue;
      if (kind !== 'element' && kind !== 'component') problems.push(`nodes.${nodeId}.${key}: only element/component nodes carry anchor expressions`);
      exprOk(node[key], `nodes.${nodeId}.${key}`);
    }
    if (node.key !== undefined && typeof node.key !== 'string') problems.push(`nodes.${nodeId}.key: string required`);
    if (node.keyExpr !== undefined) {
      if (kind !== 'element' && kind !== 'component' && kind !== 'svgUse' && kind !== 'slot') {
        problems.push(`nodes.${nodeId}.keyExpr: only element/component/svgUse/slot nodes carry a dynamic key`);
      } else {
        exprOk(node.keyExpr, `nodes.${nodeId}.keyExpr`);
        if (node.key !== undefined) problems.push(`nodes.${nodeId}: key and keyExpr are mutually exclusive`);
      }
    }
    if (kind === 'element' && (node.ref !== undefined || node.refCallback !== undefined)) {
      if (node.ref !== undefined && node.refCallback !== undefined) problems.push(`nodes.${nodeId}: ref and refCallback are mutually exclusive`);
      if (node.ref !== undefined) {
        if (typeof node.ref !== 'string' || !/^r\d+$/.test(node.ref)) problems.push(`nodes.${nodeId}.ref: node id (r<number>) required`);
        else if (node.ref !== nodeId) problems.push(`nodes.${nodeId}.ref: handle id must equal the element node id`);
      }
      if (node.refCallback !== undefined) {
        if (typeof node.refCallback !== 'string' || !/^h\d+$/.test(node.refCallback)) problems.push(`nodes.${nodeId}.refCallback: handler id (h<number>) required`);
        else if (logicIds !== undefined && !logicIds.handlers.has(node.refCallback)) problems.push(`nodes.${nodeId}.refCallback: handler '${node.refCallback}' missing from logic.js`);
      }
    }
    if (node.children !== undefined) {
      if (!Array.isArray(node.children)) problems.push(`nodes.${nodeId}.children: array required`);
      else for (const [index, child] of node.children.entries()) nodeExists(child, `nodes.${nodeId}.children[${index}]`);
    }
    switch (kind) {
      case 'portal':
        if (node.target !== 'body') problems.push(`nodes.${nodeId}.target: portal target must be body`);
        if (!Array.isArray(node.children) || node.children.length === 0) problems.push(`nodes.${nodeId}.children: portal needs at least one child`);
        if (Object.keys(node).some(key => !['kind', 'target', 'children'].includes(key))) problems.push(`nodes.${nodeId}: portal carries only kind/target/children`);
        break;
      case 'element':
        if (typeof node.tag !== 'string' || !(ELEMENT_TAGS as readonly string[]).includes(node.tag)) {
          problems.push(`nodes.${nodeId}.tag: unsupported tag '${String(node.tag)}'`);
        }
        eventsOk(node.events, `nodes.${nodeId}.events`);
        propsOk(node.props, `nodes.${nodeId}.props`);
        break;
      case 'text': {
        const hasValue = typeof node.value === 'string';
        const hasExpr = typeof node.expr === 'string';
        if (hasValue === hasExpr) problems.push(`nodes.${nodeId}: text needs exactly one of value/expr`);
        if (hasExpr) exprOk(node.expr, `nodes.${nodeId}.expr`);
        break;
      }
      case 'component':
        eventsOk(node.events, `nodes.${nodeId}.events`);
        if (node.refCallback !== undefined) {
          if (typeof node.ref === 'string' && components[node.ref] !== undefined) problems.push(`nodes.${nodeId}.refCallback: only registered native primitives sink refs`);
          if (typeof node.refCallback !== 'string' || !/^h\d+$/.test(node.refCallback)) problems.push(`nodes.${nodeId}.refCallback: handler id (h<number>) required`);
          else if (logicIds !== undefined && !logicIds.handlers.has(node.refCallback)) problems.push(`nodes.${nodeId}.refCallback: handler '${node.refCallback}' missing from logic.js`);
        }
        if (typeof node.ref !== 'string' || node.ref.length === 0) problems.push(`nodes.${nodeId}.ref: non-empty string required`);
        propsOk(node.props, `nodes.${nodeId}.props`, true);
        if (node.spreads !== undefined) {
          if (!Array.isArray(node.spreads)) problems.push(`nodes.${nodeId}.spreads: array required`);
          else for (const [index, expr] of node.spreads.entries()) exprOk(expr, `nodes.${nodeId}.spreads[${index}]`);
        }
        break;
      case 'svgUse':
        if (typeof node.icon !== 'string' || node.icon.length === 0) problems.push(`nodes.${nodeId}.icon: non-empty string required`);
        propsOk(node.props, `nodes.${nodeId}.props`);
        break;
      case 'conditional':
      case 'sessionArea':
        exprOk(node.expr, `nodes.${nodeId}.expr`);
        if (!Array.isArray(node.children) || node.children.length < 1 || node.children.length > 2) {
          problems.push(`nodes.${nodeId}.children: conditional needs 1 or 2 child node ids`);
        }
        break;
      case 'list':
        listOk(node.expr, `nodes.${nodeId}.expr`);
        if (!Array.isArray(node.children) || node.children.length !== 1) {
          problems.push(`nodes.${nodeId}.children: list needs exactly one item template`);
        }
        if (node.item !== undefined && typeof node.item !== 'string') problems.push(`nodes.${nodeId}.item: string required`);
        if (node.index !== undefined && typeof node.index !== 'string') problems.push(`nodes.${nodeId}.index: string required`);
        break;
      case 'slot':
        if (typeof node.name !== 'string' || node.name.length === 0) problems.push(`nodes.${nodeId}.name: non-empty slot name required`);
        // Nested prop objects are allowed: a factory render carries
        // `props.slots = {local: "<component id>"}` (FactoryRenderOpts.slots).
        propsOk(node.props, `nodes.${nodeId}.props`, true);
        if (node.spreads !== undefined) {
          if (!Array.isArray(node.spreads)) problems.push(`nodes.${nodeId}.spreads: array required`);
          else for (const [index, expr] of node.spreads.entries()) exprOk(expr, `nodes.${nodeId}.spreads[${index}]`);
        }
        if (node.entryKey !== undefined && (typeof node.entryKey !== 'string' || node.entryKey.length === 0)) {
          problems.push(`nodes.${nodeId}.entryKey: non-empty dispatch key string required`);
        }
        break;
      case 'children':
        // The framework-injected children of this component instance: it takes
        // no content of its own.
        if (node.children !== undefined || node.style !== undefined || node.events !== undefined
          || node.props !== undefined || node.spreads !== undefined) {
          problems.push(`nodes.${nodeId}: a children node renders the injected children and carries nothing else`);
        }
        break;
      case 'fragment':
        if (!Array.isArray(node.children) || node.children.length === 0) {
          problems.push(`nodes.${nodeId}.children: a fragment needs at least one child`);
        } else {
          for (const [index, child] of node.children.entries()) nodeExists(child, `nodes.${nodeId}.children[${index}]`);
        }
        if (node.style !== undefined || node.events !== undefined || node.props !== undefined) {
          problems.push(`nodes.${nodeId}: a fragment carries only children (no style/events/props)`);
        }
        break;
    }
  }

  for (const [compId, component] of Object.entries(components)) {
    if (!/^comp\d+$/.test(compId)) problems.push(`components.${compId}: component ids must be comp<number>`);
    if (!isPlainObject(component)) { problems.push(`components.${compId}: must be an object`); continue; }
    nodeExists(component.render, `components.${compId}.render`);
    if (!Array.isArray(component.hooks)) { problems.push(`components.${compId}.hooks: array required`); continue; }
    component.hooks.forEach((hook, index) => {
      const where = `components.${compId}.hooks[${index}]`;
      if (!isPlainObject(hook)) { problems.push(`${where}: must be an object`); return; }
      if (!['state', 'ref', 'local', 'memo', 'callback', 'effect', 'context'].includes(String(hook.kind))) problems.push(`${where}.kind: unknown hook kind '${String(hook.kind)}'`);
      if (typeof hook.slot !== 'number' || !Number.isInteger(hook.slot) || hook.slot < 0) problems.push(`${where}.slot: non-negative integer required`);
      if (hook.kind === 'local') {
        const init = hook.init;
        if (init === undefined) problems.push(`${where}.init: a local slot requires init (use null or a JSON literal)`);
        else if (init !== null && typeof init !== 'string' && typeof init !== 'number' && typeof init !== 'boolean'
          && !(isPlainObject(init) && (typeof init.expr === 'string' || typeof init.node === 'string'))) {
          problems.push(`${where}.init: a local slot initial value must be a JSON literal`);
        }
        return;
      }
      if (hook.kind === 'state') {
        const init = hook.init;
        const hasInitExpr = typeof hook.initExpr === 'string';
        if (hasInitExpr) {
          if (!/^e\d+$/.test(hook.initExpr as string)) problems.push(`${where}.initExpr: expression id e<number> required`);
          else if (logicIds !== undefined && !logicIds.exprs.has(hook.initExpr as string)) problems.push(`${where}.initExpr: expression '${hook.initExpr}' missing from logic.js`);
          if (init !== null && init !== undefined) problems.push(`${where}.init: a state slot is either literal (init) or deferred (initExpr), not both`);
          return;
        }
        if (init === null || typeof init === 'string' || typeof init === 'number' || typeof init === 'boolean') return;
        problems.push(`${where}.init: state initial values must be JSON literals (official plugins often start undefined; omit init)`);
      }
      if (hook.kind === 'effect') {
        if (hook.depsExpr !== undefined) exprOk(hook.depsExpr, `${where}.depsExpr`);
        if (hook.deps !== undefined && !Array.isArray(hook.deps)) problems.push(`${where}.deps: array of strings required`);
        if (hook.run !== undefined && !/^h\d+$/.test(String(hook.run))) problems.push(`${where}.run: handler id h<number> required`);
      }
      if (hook.kind === 'context' && typeof hook.name !== 'string') problems.push(`${where}.name: string required`);
    });
  }

  if (Array.isArray(ir.slots)) {
    ir.slots.forEach((slot, index) => {
      const where = `ir.slots[${index}]`;
      if (!isPlainObject(slot)) { problems.push(`${where}: must be an object`); return; }
      if (typeof slot.name !== 'string' || slot.name.length === 0) problems.push(`${where}.name: non-empty string required`);
      if (typeof slot.component !== 'string' || !(slot.component in components)) problems.push(`${where}.component: unknown component '${String(slot.component)}'`);
      if (slot.id !== undefined && typeof slot.id !== 'string') problems.push(`${where}.id: string required`);
      if (slot.title !== undefined && typeof slot.title !== 'string') problems.push(`${where}.title: string required`);
      if (slot.icon !== undefined && typeof slot.icon !== 'string') problems.push(`${where}.icon: string required`);
      if (slot.order !== undefined && (typeof slot.order !== 'number' || !Number.isFinite(slot.order))) problems.push(`${where}.order: number required`);
      if (slot.key !== undefined && (typeof slot.key !== 'string' || slot.key.length === 0)) {
        problems.push(`${where}.key: non-empty keyed dispatch key required`);
      }
      if (slot.priority !== undefined && (typeof slot.priority !== 'number' || !Number.isFinite(slot.priority))) {
        problems.push(`${where}.priority: finite number required`);
      }
      if (slot.select !== undefined) {
        if (typeof slot.select !== 'string' || !/^s\d+$/.test(slot.select)) {
          problems.push(`${where}.select: chain selector id (s<number>) required`);
        } else if (logicIds?.selectors !== undefined && !logicIds.selectors.has(slot.select)) {
          problems.push(`${where}.select: selector '${slot.select}' missing from logic.js`);
        }
      }
      if (slot.store !== undefined) {
        // The compiler emits the declared store name; a logic id (`eN`/`sN`/`aN`)
        // is the superset form the runtime evaluates at registration time.
        if (typeof slot.store !== 'string' || slot.store.length === 0) {
          problems.push(`${where}.store: a store name or a logic id is required`);
        } else if (/^e\d+$/.test(slot.store) && logicIds !== undefined && !logicIds.exprs.has(slot.store)) {
          problems.push(`${where}.store: expression '${slot.store}' missing from logic.js`);
        }
      }
      if (slot.locale !== undefined && (typeof slot.locale !== 'string' || slot.locale.length === 0)) {
        problems.push(`${where}.locale: non-empty dictionary namespace required`);
      }
      if (slot.registrant !== undefined && typeof slot.registrant !== 'string') problems.push(`${where}.registrant: string required`);
      if (slot.label !== undefined && typeof slot.label !== 'string') problems.push(`${where}.label: string required`);
      if (slot.labelExpr !== undefined) {
        if (typeof slot.labelExpr !== 'string' || !/^e\d+$/.test(slot.labelExpr)) problems.push(`${where}.labelExpr: expression id (e<number>) required`);
        else if (logicIds !== undefined && !logicIds.exprs.has(slot.labelExpr)) problems.push(`${where}.labelExpr: expression '${slot.labelExpr}' missing from logic.js`);
      }
      if (slot.keyExpr !== undefined) {
        if (typeof slot.keyExpr !== 'string' || !/^e\d+$/.test(slot.keyExpr)) problems.push(`${where}.keyExpr: expression id (e<number>) required`);
        else if (logicIds !== undefined && !logicIds.exprs.has(slot.keyExpr)) problems.push(`${where}.keyExpr: expression '${slot.keyExpr}' missing from logic.js`);
      }
      if (slot.inject !== undefined) {
        if (!Array.isArray(slot.inject)) problems.push(`${where}.inject: an array of injected-face names is required`);
        else {
          slot.inject.forEach((name, at) => {
            if (typeof name !== 'string' || name.length === 0) problems.push(`${where}.inject[${at}]: non-empty face name required`);
          });
        }
      }
      if (slot.children !== undefined) {
        if (!isPlainObject(slot.children)) problems.push(`${where}.children: an object slotName -> {kind, scope} is required`);
        else {
          for (const [childName, spec] of Object.entries(slot.children)) {
            const at = `${where}.children.${childName}`;
            if (childName.length === 0) problems.push(`${at}: child slot name must be non-empty`);
            if (!isPlainObject(spec)) { problems.push(`${at}: {kind, scope, inline?} required`); continue; }
            if (!(SLOT_KINDS as readonly string[]).includes(String(spec.kind))) {
              problems.push(`${at}.kind: must be one of ${SLOT_KINDS.join('|')}, got ${JSON.stringify(spec.kind)}`);
            }
            if (!(SLOT_SCOPES as readonly string[]).includes(String(spec.scope))) {
              problems.push(`${at}.scope: must be one of ${SLOT_SCOPES.join('|')}, got ${JSON.stringify(spec.scope)}`);
            }
            if (spec.inline !== undefined && typeof spec.inline !== 'boolean') problems.push(`${at}.inline: boolean required`);
            if (spec.inject !== undefined) {
              if (!Array.isArray(spec.inject)) problems.push(`${at}.inject: an array of injected-face member names is required`);
              else spec.inject.forEach((name, index) => {
                if (typeof name !== 'string' || name.length === 0) problems.push(`${at}.inject[${index}]: non-empty face name required`);
              });
            }
            for (const key of Object.keys(spec)) {
              if (!['kind', 'scope', 'inline', 'inject'].includes(key)) problems.push(`${at}: unknown child spec key '${key}' (allowed: kind, scope, inline, inject)`);
            }
          }
        }
      }
    });
  }

  if (ir.factories !== undefined) {
    if (!Array.isArray(ir.factories)) problems.push('ir.factories: must be an array of factory declarations');
    else {
      const factoryNames = new Set<string>();
      ir.factories.forEach((factory, index) => {
        const where = `ir.factories[${index}]`;
        if (!isPlainObject(factory)) { problems.push(`${where}: must be an object`); return; }
        if (typeof factory.name !== 'string' || factory.name.length === 0) {
          problems.push(`${where}.name: non-empty factory name required`);
        } else if (factoryNames.has(factory.name)) {
          // The official registry rejects a second definition of one name
          // (ui-slots/src/index.ts:1095-1097); the document must not carry two.
          problems.push(`${where}.name: factory '${factory.name}' is declared twice`);
        } else {
          factoryNames.add(factory.name);
        }
        if (typeof factory.component !== 'string' || !(factory.component in components)) {
          problems.push(`${where}.component: unknown component '${String(factory.component)}'`);
        }
        if (!(SLOT_SCOPES as readonly string[]).includes(String(factory.scope))) {
          problems.push(`${where}.scope: must be one of ${SLOT_SCOPES.join('|')}, got ${JSON.stringify(factory.scope)}`);
        }
        if (factory.locale !== undefined && (typeof factory.locale !== 'string' || factory.locale.length === 0)) {
          problems.push(`${where}.locale: non-empty dictionary namespace required`);
        }
        if (factory.slots !== undefined) {
          if (!isPlainObject(factory.slots)) problems.push(`${where}.slots: an object localName -> {scope, kind?, inline?, inject?} required`);
          else {
            for (const [local, spec] of Object.entries(factory.slots)) {
              const at = `${where}.slots.${local}`;
              if (local.length === 0) problems.push(`${where}.slots: local position names must be non-empty`);
              if (!isPlainObject(spec)) { problems.push(`${at}: {scope, kind?, inline?, inject?} required`); continue; }
              if (!(SLOT_SCOPES as readonly string[]).includes(String(spec.scope))) {
                problems.push(`${at}.scope: must be one of ${SLOT_SCOPES.join('|')}, got ${JSON.stringify(spec.scope)}`);
              }
              if (spec.kind !== undefined && !(SLOT_KINDS as readonly string[]).includes(String(spec.kind))) {
                problems.push(`${at}.kind: must be one of ${SLOT_KINDS.join('|')}, got ${JSON.stringify(spec.kind)}`);
              }
              if (spec.inline !== undefined && typeof spec.inline !== 'boolean') problems.push(`${at}.inline: boolean required`);
              if (spec.inject !== undefined) {
                if (!Array.isArray(spec.inject)) problems.push(`${at}.inject: an array of injected-face member names is required`);
                else spec.inject.forEach((name, position) => {
                  if (typeof name !== 'string' || name.length === 0) problems.push(`${at}.inject[${position}]: non-empty face name required`);
                });
              }
              for (const key of Object.keys(spec)) {
                if (!['scope', 'kind', 'inline', 'inject'].includes(key)) {
                  problems.push(`${at}: unknown factory slot spec key '${key}' (allowed: scope, kind, inline, inject)`);
                }
              }
            }
          }
        }
        for (const key of Object.keys(factory)) {
          if (!['name', 'component', 'scope', 'locale', 'slots'].includes(key)) {
            problems.push(`${where}: unknown factory key '${key}' (allowed: name, component, scope, locale, slots)`);
          }
        }
      });
    }
  }

  return problems;
}

