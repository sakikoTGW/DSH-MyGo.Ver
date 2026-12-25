/**
 * CSS Modules → IR styles.
 *
 * Strict by construction: every declaration is mapped onto an IR v0 style key
 * or the compile fails with `file:line`. A class becomes one style entry;
 * `:hover` / `:focus` / `:focus-visible` / `:active` / `:disabled` become
 * `states`; anything the Go loader would reject is an error here instead of a
 * silently dropped style.
 */
import fs from 'node:fs';
import path from 'node:path';
import postcss, { type AtRule, type ChildNode, type Declaration, type Rule } from 'postcss';
import { CompileError, SourceFile } from './diagnostics.ts';
import type {
  IrBackgroundImage, IrBorder, IrBoxShadow, IrEdges, IrGradientStop, IrLength, IrLengthExpression, IrPosition,
  IrStyle, IrStylePatch, IrPositionTryFallback, StyleState,
} from './ir.ts';
import type { TokenResolver } from './tokens.ts';

/** Split a selector into compound selectors (combinators are discarded). */
export function splitSelectorCompounds(selector: string): string[] {
  const parts: string[] = [];
  let depth = 0;
  let start = 0;
  for (let index = 0; index < selector.length; index += 1) {
    const char = selector[index]!;
    if (char === '(' || char === '[') depth += 1;
    else if (char === ')' || char === ']') depth -= 1;
    else if (depth === 0 && (char === ' ' || char === '>' || char === '+' || char === '~' || char === '\n' || char === '\t')) {
      const part = selector.slice(start, index).trim();
      if (part !== '') parts.push(part);
      start = index + 1;
    }
  }
  const tail = selector.slice(start).trim();
  if (tail !== '') parts.push(tail);
  return parts;
}

/** The pseudo state declared on the subject (last compound), if any. */
function subjectStateOf(selector: string): StyleState | undefined {
  const compounds = splitSelectorCompounds(selector);
  const subject = compounds[compounds.length - 1] ?? '';
  const tokens = subject.match(/:[a-z-]+/g) ?? [];
  for (const token of tokens) {
    const mapped = token === ':hover' ? 'hover' : token === ':focus' ? 'focus'
      : token === ':focus-visible' ? 'focus-visible' : token === ':active' ? 'active'
        : token === ':disabled' ? 'disabled' : undefined;
    if (mapped !== undefined) return mapped;
  }
  return undefined;
}

/** One selector rule that cannot be reduced to a single class style entry. */
export interface StructuralCssRule {
  selector: string;
  file: string;
  line: number;
  column: number;
  order: number;
  patch: IrStylePatch;
  state?: StyleState;
  /** Width breakpoint this structural rule is scoped to. */
  media?: string;
}

export interface CssModuleResult {
  file: string;  /** Local class name → style id. */
  classes: Map<string, string>;
  /** Style id → style. */
  styles: Map<string, IrStyle>;
  /** `@media` queries seen (recorded in coverage; width queries become `ir.breakpoints`). */
  breakpoints: string[];
  /** Width breakpoints discovered in this stylesheet (name -> max-width). */
  mediaBreakpoints: Map<string, number>;
  /** Selector rules that need compile-time structural matching over the IR tree. */
  structuralRules: StructuralCssRule[];
  /** CSS custom properties seen in class blocks (rejected before recording). */
  unsupported: string[];
  /** Compile-time approximations this stylesheet needed (recorded in coverage.notes). */
  notes: string[];
}

const SIDE_TO_EDGE = { top: 'top', right: 'right', bottom: 'bottom', left: 'left' } as const;
const LOGICAL_EDGES: Record<string, readonly ('top' | 'right' | 'bottom' | 'left')[]> = {
  'padding-block': ['top', 'bottom'],
  'padding-inline': ['left', 'right'],
  'margin-block': ['top', 'bottom'],
  'margin-inline': ['left', 'right'],
};

/** LTR logical single-side properties (the native UI is left-to-right only). */
const LOGICAL_SIDES: Record<string, { box: 'padding' | 'margin'; side: 'top' | 'right' | 'bottom' | 'left' }> = {
  'padding-block-start': { box: 'padding', side: 'top' },
  'padding-block-end': { box: 'padding', side: 'bottom' },
  'padding-inline-start': { box: 'padding', side: 'left' },
  'padding-inline-end': { box: 'padding', side: 'right' },
  'margin-block-start': { box: 'margin', side: 'top' },
  'margin-block-end': { box: 'margin', side: 'bottom' },
  'margin-inline-start': { box: 'margin', side: 'left' },
  'margin-inline-end': { box: 'margin', side: 'right' },
};

const STATE_PSEUDO: Record<string, StyleState> = {
  ':hover': 'hover',
  ':focus': 'focus',
  ':focus-within': 'focus',
  ':focus-visible': 'focus-visible',
  ':active': 'active',
  ':disabled': 'disabled',
};

const SIMPLE_LENGTHS = ['width', 'height', 'min-width', 'min-height', 'max-width', 'max-height', 'border-radius', 'flex-basis', 'inline-size', 'block-size', 'min-inline-size', 'max-inline-size', 'min-block-size', 'max-block-size'] as const;
const SIMPLE_NUMBERS = ['font-size', 'opacity', 'letter-spacing'] as const;
const SIMPLE_ENUMS: Record<string, readonly string[]> = {
  display: ['flex', 'inline-flex', 'block', 'inline', 'none', 'contents'],
  'flex-direction': ['row', 'column', 'row-reverse', 'column-reverse'],
  'align-items': ['flex-start', 'center', 'flex-end', 'stretch', 'baseline'],
  'align-self': ['flex-start', 'center', 'flex-end', 'stretch', 'baseline'],
  'justify-content': ['flex-start', 'center', 'flex-end', 'space-between', 'space-around', 'space-evenly'],
  'flex-wrap': ['wrap', 'nowrap', 'wrap-reverse'],
  overflow: ['visible', 'hidden', 'auto', 'scroll'],
  'text-align': ['left', 'center', 'right', 'justify', 'start', 'end'],
  'white-space': ['normal', 'nowrap', 'pre-wrap', 'pre'],
  'text-overflow': ['ellipsis', 'clip'],
};
/** `flex-grow` / `flex-shrink` follow the number path; `flex` is expanded above. */
const UNSUPPORTED_HINT: Record<string, string> = {
}

/**
 * `currentColor` marker. The value of `currentColor` is the inherited `color`
 * of the element, which is only known once the IR tree exists, so a declaration
 * carries `currentcolor@<file>#<line>#<column>` until `PackageCompiler` resolves
 * it against the nearest styled ancestor (or the theme's root text color).
 */
const CURRENT_COLOR_PREFIX = 'currentcolor@';

export function currentColorMarker(at: { file: string; line: number; column: number }): string {
  return `${CURRENT_COLOR_PREFIX}${at.file}#${at.line}#${at.column}`;
}

export function isCurrentColorMarker(value: unknown): value is string {
  return typeof value === 'string' && value.startsWith(CURRENT_COLOR_PREFIX);
}

export function parseCurrentColorMarker(value: string): { file: string; line: number; column: number } | undefined {
  if (!isCurrentColorMarker(value)) return undefined;
  const match = /^currentcolor@([\s\S]*)#(\d+)#(\d+)$/.exec(value);
  if (match === null) return undefined;
  return { file: match[1]!, line: Number(match[2]), column: Number(match[3]) };
}

/** Resolve a color declaration, keeping `currentColor` for the tree pass. */
function colorValue(value: string, resolver: TokenResolver, at: { file: string; line: number; column: number }): string {
  const substituted = resolver.substitute(value, at).trim();
  if (/^currentcolor$/i.test(substituted)) return currentColorMarker(at);
  if (/^inherit$/i.test(substituted)) return currentColorMarker(at);
  return resolver.color(substituted, at);
}

/**
 * Largest |DIP| a box-shadow field may carry. Not a CSS restriction: the native
 * layout speaks DIPs and paints the shadow around the element, so a value this
 * large is a typo rather than a shadow, and float32 would still hold it.
 */
const SHADOW_MAX_DIP = 1e6;

const ANGLE_KEYWORDS: Record<string, number> = {
  'to top': 0,
  'to right': 90,
  'to bottom': 180,
  'to left': 270,
};

/** One CSS absolute angle (`90deg`, `-0.5turn`, bare `0`), or undefined when the token is a color. */
function gradientAngle(token: string, at: { file: string; line: number; column: number }): number | undefined {
  const value = token.trim().toLowerCase();
  const keyword = ANGLE_KEYWORDS[value];
  if (keyword !== undefined) return keyword;
  if (/^to\s+/.test(value)) {
    throw new CompileError(
      `linear-gradient direction '${token}' is not supported: only the four axis keywords and degree angles are; `
        + 'a corner needs the box size to resolve',
      [at],
    );
  }
  const degrees = /^(-?\d*\.?\d+)deg$/.exec(value);
  if (degrees !== null) return Number(degrees[1]);
  const turns = /^(-?\d*\.?\d+)turn$/.exec(value);
  if (turns !== null) return Number(turns[1]) * 360;
  if (/^-?\d*\.?\d+$/.test(value) && Number(value) === 0) return 0;
  return undefined;
}

/** A color stop position (`20%`, `0`, or a percentage-valued calc) as a 0..1 fraction. */
function gradientStopPosition(
  token: string,
  resolver: TokenResolver,
  at: { file: string; line: number; column: number },
): number | undefined {
  const value = token.trim();
  const percent = /^(-?\d*\.?\d+)%$/.exec(value);
  if (percent !== null) return Number(percent[1]) / 100;
  // A unitless number is only a position in 0..1 form; CSS otherwise wants a length.
  if (/^-?\d*\.?\d+$/.test(value)) return Number(value);
  if (/^-?\d*\.?\d+(?:px|em|rem|ch|vw|vh|vmin|vmax)$/i.test(value)) {
    throw new CompileError(
      `gradient stop position '${token}' is a length, but IR v0 carries 0..1 fractions: the rendered gradient `
        + 'length is unknown at compile time',
      [at],
    );
  }
  if (!/^(?:calc|min|max|clamp)\(/i.test(value)) return undefined;
  const resolved = resolver.length(value, at);
  if (typeof resolved === 'string' && /^-?\d*\.?\d+%$/.test(resolved)) return Number(resolved.slice(0, -1)) / 100;
  throw new CompileError(`gradient stop position '${token}' is not a percentage, so it needs the rendered gradient length`, [at]);
}

function parseGradientStops(
  args: string[],
  resolver: TokenResolver,
  at: { file: string; line: number; column: number },
): IrGradientStop[] {
  if (args.length < 2) throw new CompileError('linear-gradient needs at least two color stops', [at]);
  if (args.length > 32) throw new CompileError(`linear-gradient has ${args.length} color stops; the renderer carries at most 32`, [at]);
  const stops = args.map((arg) => {
    const tokens = splitValues(arg);
    let pos: number | undefined;
    if (tokens.length > 1) {
      pos = gradientStopPosition(tokens[tokens.length - 1]!, resolver, at);
      if (pos !== undefined) tokens.pop();
    }
    const color = colorValue(tokens.join(' '), resolver, at);
    return { color, pos } satisfies { color: string; pos?: number };
  });
  const withPositions = stops.filter((stop) => stop.pos !== undefined).length;
  if (withPositions !== 0 && withPositions !== stops.length) {
    throw new CompileError('linear-gradient stops must either all carry a position or none of them', [at]);
  }
  const positioned = stops.map((stop, index) => ({
    color: stop.color,
    pos: stop.pos ?? index / (stops.length - 1),
  }));
  let previous = 0;
  for (const [index, stop] of positioned.entries()) {
    if (stop.pos < 0 || stop.pos > 1) {
      throw new CompileError(`gradient stop ${index} position ${stop.pos} is outside 0..1`, [at]);
    }
    if (index > 0 && stop.pos < previous) {
      throw new CompileError(`gradient stop positions must be non-decreasing, but ${stop.pos} comes after ${previous}`, [at]);
    }
    previous = stop.pos;
  }
  return positioned;
}

/** `linear-gradient(...)` → the IR background image; radial/conic get their own diagnostics. */
function parseLinearGradient(
  value: string,
  resolver: TokenResolver,
  at: { file: string; line: number; column: number },
): IrBackgroundImage {
  const trimmed = value.trim();
  const radialOrConic = /^(repeating-)?(radial|conic)-gradient\(/i.exec(trimmed);
  if (radialOrConic !== null) {
    throw new CompileError(
      `${radialOrConic[2]} gradient is not supported: IR v0 carries a linear gradient (kind:"linear"); `
        + 'radial and conic would need a different IR field',
      [at],
    );
  }
  const call = /^linear-gradient\(([\s\S]*)\)$/i.exec(trimmed);
  if (call === null) throw new CompileError(`'${value}' is not a supported background image`, [at]);
  const args = splitTopLevel(call[1]!, ',').map((part) => part.trim()).filter(Boolean);
  let angle = 180;
  if (args.length > 0) {
    const parsed = gradientAngle(args[0]!, at);
    if (parsed !== undefined) {
      angle = parsed;
      args.shift();
    }
  }
  return { kind: 'linear', angle, stops: parseGradientStops(args, resolver, at) };
}

/**
 * `box-shadow` → one layer, or a layer array when the declaration lists
 * several. The runtime merges the layers into one outer and one inset shadow
 * (and records how many layers it merged); `third_party/mygo` can paint any
 * number of shadows, so the array form is not a lossy one.
 */
function parseBoxShadow(
  value: string,
  resolver: TokenResolver,
  at: { file: string; line: number; column: number },
): IrBoxShadow | IrBoxShadow[] | 'none' {
  const substituted = resolver.substitute(value, at).trim();
  if (/^none$/i.test(substituted)) return 'none';
  const layers = splitTopLevel(substituted, ',').map((layer) => layer.trim()).filter(Boolean);
  if (layers.length === 0) throw new CompileError(`box-shadow: '${value}' is empty`, [at]);
  const parsed = layers.map((layer) => parseBoxShadowLayer(layer, value, resolver, at));
  return parsed.length === 1 ? parsed[0]! : parsed;
}

function parseBoxShadowLayer(
  layer: string,
  value: string,
  resolver: TokenResolver,
  at: { file: string; line: number; column: number },
): IrBoxShadow {
  let inset = false;
  const lengths: number[] = [];
  let color: string | undefined;
  for (const token of splitValues(layer)) {
    if (token.toLowerCase() === 'inset') {
      inset = true;
      continue;
    }
    let length: number | undefined;
    try {
      const resolved = resolver.length(token, at);
      length = typeof resolved === 'number' ? resolved : undefined;
    } catch {
      length = undefined;
    }
    if (length !== undefined) {
      lengths.push(length);
      continue;
    }
    if (color !== undefined) throw new CompileError(`box-shadow '${value}' names two colors ('${color}', '${token}')`, [at]);
    color = colorValue(token, resolver, at);
  }
  if (lengths.length < 2) throw new CompileError(`box-shadow '${value}' needs an x and a y offset`, [at]);
  if (lengths.length > 4) throw new CompileError(`box-shadow '${value}' has more than the four lengths x y blur spread`, [at]);
  const [x, y, blur = 0, spread = 0] = lengths as [number, number, number?, number?];
  if (blur < 0) throw new CompileError(`box-shadow blur ${blur}px is negative`, [at]);
  for (const [name, amount] of [['x', x], ['y', y], ['blur', blur], ['spread', spread]] as const) {
    if (!Number.isFinite(amount) || Math.abs(amount) > SHADOW_MAX_DIP) {
      throw new CompileError(
        `box-shadow ${name} ${amount}px is outside the ±${SHADOW_MAX_DIP} DIP range the layout carries`,
        [at],
      );
    }
  }
  return {
    x, y, blur, spread,
    color: color ?? colorValue('currentColor', resolver, at),
    ...(inset ? { inset: true } : {}),
  };
}

/** `gap: row column` / `row-gap` / `column-gap` → px numbers (negative gaps are invalid CSS). */
function parseGapLength(
  value: string,
  resolver: TokenResolver,
  at: { file: string; line: number; column: number },
): number {
  const resolved = resolver.length(resolver.substitute(value, at), at);
  if (typeof resolved !== 'number') throw new CompileError(`gap must resolve to a px number, got '${value}'`, [at]);
  if (resolved < 0) throw new CompileError(`gap must not be negative, got ${resolved}px`, [at]);
  return resolved;
}

/** Split on a delimiter at paren depth zero (colors inside rgb()/var() keep their commas). */
function splitTopLevel(value: string, delimiter: string): string[] {
  const parts: string[] = [];
  let depth = 0;
  let start = 0;
  for (let index = 0; index < value.length; index += 1) {
    const char = value[index]!;
    if (char === '(') depth += 1;
    else if (char === ')') depth -= 1;
    else if (char === delimiter && depth === 0) {
      parts.push(value.slice(start, index));
      start = index + 1;
    }
  }
  parts.push(value.slice(start));
  return parts;
}

function declarationLocation(source: SourceFile, decl: Declaration): { file: string; line: number; column: number } {
  return source.location(decl.source?.start?.offset !== undefined ? decl.source.start.offset + 1 : 1);
}

function ruleLocation(source: SourceFile, rule: Rule | AtRule): { file: string; line: number; column: number } {
  return source.location(rule.source?.start?.offset !== undefined ? rule.source.start.offset + 1 : 1);
}

/** CSS edges collected before conversion to IR lengths (anchor/viewport expressions allowed). */
type EdgeSet = IrEdges;

/** Split a whitespace-separated shorthand list, respecting functions. */
function splitValues(value: string): string[] {
  const parts: string[] = [];
  let depth = 0;
  let current = '';
  for (const char of value.trim()) {
    if (char === '(') depth += 1;
    if (char === ')') depth -= 1;
    if (/\s/.test(char) && depth === 0) {
      if (current !== '') { parts.push(current); current = ''; }
      continue;
    }
    current += char;
  }
  if (current !== '') parts.push(current);
  return parts;
}

function fourSides(values: string[]): string[] {
  if (values.length === 1) return [values[0]!, values[0]!, values[0]!, values[0]!];
  if (values.length === 2) return [values[0]!, values[1]!, values[0]!, values[1]!];
  if (values.length === 3) return [values[0]!, values[1]!, values[2]!, values[1]!];
  if (values.length === 4) return values;
  throw new Error(`expected 1-4 values, got ${values.length}`);
}

function edgesFrom(shorthand: string, resolver: TokenResolver, at: { file: string; line: number; column: number }): IrEdges {
  const values = fourSides(splitValues(resolver.substitute(shorthand, at)));
  const [top, right, bottom, left] = values.map((value) => resolver.length(value, at));
  const edges: IrEdges = {};
  if (top !== undefined) edges.top = top;
  if (right !== undefined) edges.right = right;
  if (bottom !== undefined) edges.bottom = bottom;
  if (left !== undefined) edges.left = left;
  return edges;
}

function parseBorderShorthand(value: string, resolver: TokenResolver, at: { file: string; line: number; column: number }, notes?: string[]): IrBorder | 'none' {
  const substituted = resolver.substitute(value, at);
  if (/^none$/i.test(substituted.trim()) || substituted.trim() === '0') return 'none';
  const parts = splitValues(substituted);
  let width: number | undefined;
  let style: string | undefined;
  let color: string | undefined;
  for (const part of parts) {
    const lower = part.toLowerCase();
    if (['solid', 'none', 'dashed', 'dotted', 'double', 'groove', 'ridge', 'inset', 'outset'].includes(lower)) { style = lower; continue; }
    if (/^-?[\d.]+(px|em|rem)?$/.test(lower)) {
      const length = resolver.length(lower, at);
      if (typeof length !== 'number') throw new CompileError(`border width must be a px number, got '${part}'`, [at]);
      width = length;
      continue;
    }
    color = colorValue(part, resolver, at);
  }
  if (style !== undefined && style !== 'solid' && style !== 'none') {
    notes?.push(`${at.file}:${at.line}: border style '${style}' lowered to solid (IR v0 carries one border style)`);
    style = 'solid';
  }
  if (width === undefined) width = 1;
  if (style === 'none') return 'none';
  return { width, color: color ?? '#00000000' };
}

function parseBorderWidth(value: string, resolver: TokenResolver, at: { file: string; line: number; column: number }): number {
  const length = resolver.length(resolver.substitute(value, at), at);
  if (typeof length !== 'number') throw new CompileError(`border width must be a px number, got '${value}'`, [at]);
  return length;
}

/** One style block (base or pseudo state) collected per class. */
interface ClassBuild {
  styleId: string;
  base: IrStyle;
  states: Partial<Record<StyleState, IrStylePatch>>;
  /** Per-side borders collected across longhands. */
  borders: Partial<Record<'top' | 'right' | 'bottom' | 'left', IrBorder>>;
  uniformBorder?: IrBorder;
  borderColor?: string;
  borderWidth?: number;
  borderStyle?: string;
  /** `box-sizing` of this class; the native layout is border-box, so only content-box converts. */
  boxSizing?: 'border-box' | 'content-box';
  /** Where `box-sizing` was declared (diagnostics for the conversion). */
  boxSizingAt?: { file: string; line: number; column: number };
  /** Width-breakpoint patches by breakpoint name (`ir.breakpoints` key). */
  media: Record<string, IrStylePatch>;
}

/**
 * Commas join alternatives; "and" only joins conditions in one alternative.
 * Validate every branch, even if an earlier one already matches the desktop.
 */
function capabilityOf(query: string): 'applies' | 'never' | 'layout' {
  let applies = false;
  for (const branch of splitTopLevel(query, ',')) {
    let matches = true;
    for (const condition of branch.trim().split(/\s+and\s+/i)) {
      const match = /^\(\s*(?:any-)?(hover|pointer)\s*:\s*([a-z]+)\s*\)$/i.exec(condition);
      if (match === null) return 'layout';
      const hover = match[1]!.toLowerCase() === 'hover';
      const value = match[2]!.toLowerCase();
      if (value === 'none' || (!hover && value === 'coarse')) matches = false;
      else if (value !== (hover ? 'hover' : 'fine')) return 'layout';
    }
    if (matches) applies = true;
  }
  return applies ? 'applies' : 'never';
}

/** A viewport-relative term (`12vw`), which forces a structured length. */
const VIEWPORT_TERM = /^(-?\d*\.?\d+)(vw|vh|vmin|vmax)$/i;

/**
 * Parse a length that may need a runtime expression (`12vw`, `calc(...)`,
 * `min/max/clamp`). Lengths without viewport units keep the compile-time
 * evaluation (numbers/goldens unchanged).
 */
function parseLengthWithExpressions(
  value: string,
  resolver: TokenResolver,
  at: { file: string; line: number; column: number },
): IrLength {
  const substituted = resolver.substitute(value, at).trim();
  const normalized = substituted
    .replace(/(-?\d*\.?\d+)(cqh|cqw|cqmin|cqmax)\b/gi, (_match, number: string, unit: string) => {
      const mapped = unit.toLowerCase() === 'cqh' ? 'vh' : unit.toLowerCase() === 'cqw' ? 'vw' : unit.toLowerCase() === 'cqmin' ? 'vmin' : 'vmax';
      return `${number}${mapped}`;
    })
    .replace(/(-?\d*\.?\d+)(dvh|svh|lvh|dvw|svw|lvw|dvi|dvb)\b/gi, (_match, number: string, unit: string) => {
      const lower = unit.toLowerCase();
      const mapped = lower.endsWith('h') || lower === 'dvb' ? 'vh' : 'vw';
      return `${number}${mapped}`;
    })
    .replace(/(-?\d*\.?\d+)lh\b/gi, (_match, number: string) => `${Number(number) * 22}px`);
  if (!/(vw|vh|vmin|vmax)|anchor\(/i.test(normalized)) return resolver.length(normalized, at);
  return parseLengthTerm(normalized, resolver, at, false);
}

function splitCalc(value: string, at: { file: string; line: number; column: number }): { terms: string[]; op: string } {
  const terms: string[] = [];
  const ops: string[] = [];
  let depth = 0;
  let start = 0;
  for (let index = 0; index < value.length; index += 1) {
    const char = value[index]!;
    if (char === '(') depth += 1;
    else if (char === ')') depth -= 1;
    else if (depth === 0 && '+-*/'.includes(char)) {
      const before = value.slice(0, index).trimEnd();
      const previous = before[before.length - 1];
      if (before === '' || previous === undefined || '+-*/('.includes(previous)) continue;
      terms.push(value.slice(start, index));
      ops.push(char);
      start = index + 1;
    }
  }
  if (terms.length === 0) throw new CompileError(`calc '${value}' has no operator`, [at]);
  terms.push(value.slice(start));
  const op = ops[0]!;
  if (ops.some((entry) => entry !== op)) throw new CompileError(`calc '${value}' mixes operators`, [at]);
  const mapped = op === '+' ? 'add' : op === '-' ? 'sub' : op === '*' ? 'mul' : 'div';
  return { terms: terms.map((term) => term.trim()).filter((term) => term !== ''), op: mapped };
}

function parseLengthTerm(
  text: string,
  resolver: TokenResolver,
  at: { file: string; line: number; column: number },
  inside: boolean,
): IrLength {
  const value = text.trim();
  const anchor = /^anchor\(\s*(top|right|bottom|left)\s*\)$/i.exec(value);
  if (anchor !== null) return { kind: 'anchor', side: anchor[1]!.toLowerCase() as 'top' | 'right' | 'bottom' | 'left' };
  if (/^anchor\(/i.test(value)) throw new CompileError(`unsupported anchor term '${value}' (one top/right/bottom/left side required)`, [at]);
  const viewport = VIEWPORT_TERM.exec(value);
  if (viewport !== null) return { kind: viewport[2]!.toLowerCase() as 'vw' | 'vh' | 'vmin' | 'vmax', value: Number(viewport[1]) };
  if (value.endsWith('%')) {
    if (inside) throw new CompileError(`percentages are not allowed inside calc/min/max/clamp ('${value}')`, [at]);
    return value;
  }
  const call = /^(calc|min|max|clamp)\(([\s\S]*)\)$/i.exec(value);
  if (call !== null) {
    const name = call[1]!.toLowerCase();
    const inner = call[2]!.trim();
    if (name === 'calc') {
      if (inner === '') throw new CompileError(`calc() is empty in '${value}'`, [at]);
      return buildCalcTree(inner, resolver, at);
    }
    if (name === 'clamp') {
      const args = splitTopLevel(inner, ',').map((arg) => arg.trim()).filter(Boolean);
      if (args.length !== 3) throw new CompileError(`clamp() takes three arguments in '${value}'`, [at]);
      return {
        kind: 'clamp',
        min: parseLengthTerm(args[0]!, resolver, at, true),
        value: parseLengthTerm(args[1]!, resolver, at, true),
        max: parseLengthTerm(args[2]!, resolver, at, true),
      };
    }
    const terms = splitTopLevel(inner, ',').map((arg) => arg.trim()).filter(Boolean);
    if (terms.length === 0) throw new CompileError(`${name}() has no arguments in '${value}'`, [at]);
    return { kind: name as 'min' | 'max', terms: terms.map((term) => parseLengthTerm(term, resolver, at, true)) };
  }
  if (inside && /[+*/]|(?<!^)-/.test(value)) {
    // CSS allows math inside min()/max()/clamp() without a calc() wrapper
    // (`min(var(--x), 100vw - 0px)`); build the same tree calc() would.
    return buildCalcTree(value, resolver, at);
  }
  return resolver.length(value, at);
}

/**
 * Width breakpoints supported by `ir.breakpoints`: `(max-width: 767px)` with an
 * optional `screen`/`all` prefix. Anything else (min-width, orientation,
 * height, container queries) stays a compile error.
 */
function parseWidthBreakpoints(query: string): { name: string; width: number }[] | undefined {
  const stripped = query.trim().replace(/^(?:only\s+)?(?:screen|all)\s+and\s+/i, '').trim();
  const parts = splitTopLevel(stripped, ',').map((part) => part.trim()).filter(Boolean);
  const out: { name: string; width: number }[] = [];
  for (const part of parts) {
    const range = /^\(\s*width\s*(<=|<)\s*(-?\d*\.?\d+)px\s*\)$/i.exec(part);
    if (range !== null) {
      const raw = Number(range[2]);
      const width = range[1] === '<=' ? raw : raw - 0.02;
      if (!Number.isFinite(width) || width <= 0) return undefined;
      out.push({ name: `w${String(width).replace(/\./g, '_')}`, width });
      continue;
    }
    const match = /^\(\s*max-width\s*:\s*(-?\d*\.?\d+)px\s*\)$/i.exec(part);
    if (match === null) return undefined;
    const width = Number(match[1]);
    if (!Number.isFinite(width) || width <= 0) return undefined;
    out.push({ name: `w${String(width).replace(/\./g, '_')}`, width });
  }
  return out.length === 0 ? undefined : out;
}

function splitTopOps(value: string, operators: string): { terms: string[]; ops: string[] } {
  const terms: string[] = [];
  const ops: string[] = [];
  let depth = 0;
  let start = 0;
  for (let index = 0; index < value.length; index += 1) {
    const char = value[index]!;
    if (char === '(') depth += 1;
    else if (char === ')') depth -= 1;
    else if (depth === 0 && operators.includes(char)) {
      const before = value.slice(0, index).trimEnd();
      const previous = before[before.length - 1];
      if (before === '' || previous === undefined || '+-*/('.includes(previous)) continue;
      terms.push(value.slice(start, index));
      ops.push(char);
      start = index + 1;
    }
  }
  terms.push(value.slice(start));
  return { terms: terms.map((term) => term.trim()).filter((term) => term !== ''), ops };
}

/** Parse a `calc()` body with normal precedence into one-op IR nodes. */
function buildCalcTree(
  text: string,
  resolver: TokenResolver,
  at: { file: string; line: number; column: number },
): IrLength {
  const low = splitTopOps(text, '+-');
  if (low.terms.length > 1) {
    let current = parseCalcProduct(low.terms[0]!, resolver, at);
    for (let index = 0; index < low.ops.length; index += 1) {
      const right = parseCalcProduct(low.terms[index + 1]!, resolver, at);
      current = { kind: 'calc', op: low.ops[index] === '+' ? 'add' : 'sub', terms: [current, right] };
    }
    return current;
  }
  return parseCalcProduct(text, resolver, at);
}

function parseCalcProduct(
  text: string,
  resolver: TokenResolver,
  at: { file: string; line: number; column: number },
): IrLength {
  const high = splitTopOps(text, '*/');
  if (high.terms.length > 1) {
    let current = parseLengthTerm(high.terms[0]!, resolver, at, true);
    for (let index = 0; index < high.ops.length; index += 1) {
      const right = parseLengthTerm(high.terms[index + 1]!, resolver, at, true);
      current = { kind: 'calc', op: high.ops[index] === '*' ? 'mul' : 'div', terms: [current, right] };
    }
    return current;
  }
  return parseLengthTerm(text, resolver, at, true);
}

/** The position object of a style patch, created on first use. */
function positionOf(target: IrStylePatch): IrPosition {
  const existing = target.position as IrPosition | undefined;
  if (existing !== undefined) return existing;
  const created: IrPosition = { kind: 'static' };
  (target as Record<string, unknown>).position = created;
  return created;
}

function setStyleValue(target: IrStylePatch, key: keyof IrStylePatch, value: unknown): void {
  (target as Record<string, unknown>)[key as string] = value;
}

/**
 * Declarations with no IR v0 field that also do not change the element's own
 * box or typography: text-breaking hints and container-query participation.
 * Each use is recorded in coverage.notes instead of failing the package.
 */
const DROPPED_PROPERTIES = new Set([
  'overflow-wrap', 'word-break', 'hyphens', 'text-wrap', 'text-wrap-mode', 'text-wrap-style',
  'container-type', 'container-name', 'container',
  'font-variant-numeric', 'font-feature-settings', 'font-variant',
  'list-style', 'list-style-type', 'list-style-position', 'list-style-image',
  // Stacking/isolation and hit-testing hints have no IR field; the native panel
  // already isolates surfaces and keeps its own hit testing.
  'isolation', 'pointer-events', 'clip-path', 'outline', 'outline-offset', 'filter', 'backdrop-filter',
  'user-select', '-webkit-user-select', 'corner-shape', 'word-spacing', 'overscroll-behavior',
  'overscroll-behavior-x', 'overscroll-behavior-y', 'text-transform', 'box-decoration-break', 'box-decoration-break-clone',
  'background-clip', 'appearance', '-webkit-appearance', 'clip', 'resize', 'text-decoration', 'text-decoration-line',
  'caret-color', 'accent-color', 'aspect-ratio', 'border-collapse', 'border-spacing', 'vertical-align',
  'anchor-scope', 'position-area', 'position-visibility',
  'justify-items', 'align-content', 'field-sizing', 'touch-action', 'background-repeat',
  'background-position', 'background-size', 'background-attachment', 'tab-size', 'scrollbar-gutter',
  'text-decoration-color', 'text-decoration-style', 'text-underline-offset', 'text-decoration-thickness',
  // Scroll behaviour and the scrollbar are the native control's, not the page's.
  'scroll-behavior', 'scrollbar-width', 'scrollbar-color', 'scroll-margin', 'scroll-margin-top',
  'scroll-margin-right', 'scroll-margin-bottom', 'scroll-margin-left', 'scroll-padding', 'scroll-snap-type',
]);

/**
 * `font: [style] [variant] [weight] [stretch] size[/line-height] family`.
 * Only the parts IR v0 can carry are kept; `font: inherit` resets to the
 * inherited font, which is already the native default.
 */
function applyFontShorthand(
  target: IrStylePatch,
  value: string,
  resolver: TokenResolver,
  at: { file: string; line: number; column: number },
  notes: string[],
): void {
  const substituted = resolver.substitute(value, at).trim();
  const lower = substituted.toLowerCase();
  if (lower === 'inherit' || lower === 'unset' || lower === 'initial') {
    notes.push(`${at.file}:${at.line}: 'font: ${substituted}' is the native default; dropped`);
    return;
  }
  if (lower === 'caption' || lower === 'icon' || lower === 'menu' || lower === 'message-box'
    || lower === 'small-caption' || lower === 'status-bar') {
    notes.push(`${at.file}:${at.line}: 'font: ${substituted}' system font is not representable; dropped`);
    return;
  }
  const parts = splitValues(substituted);
  let sizeIndex = -1;
  for (let index = 0; index < parts.length; index += 1) {
    if (/^(?:\d|\.)/.test(parts[index]!)) { sizeIndex = index; break; }
  }
  if (sizeIndex === -1) {
    throw new CompileError(`font shorthand '${substituted}' has no size token`, [at]);
  }
  const before = parts.slice(0, sizeIndex);
  for (const token of before) {
    const keyword = token.toLowerCase();
    const weights: Record<string, number> = { normal: 400, bold: 700 };
    if (weights[keyword] !== undefined) { setStyleValue(target, 'fontWeight', weights[keyword]!); continue; }
    if (/^\d{3}$/.test(keyword)) { setStyleValue(target, 'fontWeight', Number(keyword)); continue; }
    if (keyword === 'italic' || keyword === 'oblique' || keyword === 'small-caps' || keyword === 'condensed') {
      notes.push(`${at.file}:${at.line}: font shorthand '${token}' has no IR v0 field; dropped`);
      continue;
    }
    throw new CompileError(`font shorthand '${substituted}' has an unsupported part '${token}'`, [at]);
  }
  const sizeToken = parts[sizeIndex]!;
  const slash = sizeToken.indexOf('/');
  const sizePart = slash === -1 ? sizeToken : sizeToken.slice(0, slash);
  setStyleValue(target, 'fontSize', resolver.length(sizePart, at));
  if (slash !== -1) {
    const linePart = sizeToken.slice(slash + 1);
    if (/^[\d.]+$/.test(linePart)) setStyleValue(target, 'lineHeight', Number(linePart));
    else setStyleValue(target, 'lineHeight', resolver.length(linePart, at));
  }
  const familyParts = parts.slice(sizeIndex + 1);
  if (familyParts.length > 0) setStyleValue(target, 'fontFamily', familyParts.join(' '));
}

/**
 * Replace `var(--local)` references with a class-local custom property value.
 * A class may declare its own custom properties (`--plan-card-fill: …`) and use
 * them in the same rule; they never escape the compiled style, so they are
 * substituted before the design-token resolver sees the value.
 */
function substituteLocalVars(value: string, localVars: Map<string, string>): string {
  if (localVars.size === 0) return value;
  let current = value;
  for (let pass = 0; pass < 16; pass += 1) {
    const match = /var\(\s*(--[A-Za-z0-9_-]+)/.exec(current);
    if (match === null) return current;
    const start = match.index;
    const open = current.indexOf('(', start);
    let depth = 0;
    let end = -1;
    for (let cursor = open; cursor < current.length; cursor += 1) {
      const char = current[cursor]!;
      if (char === '(') depth += 1;
      else if (char === ')') {
        depth -= 1;
        if (depth === 0) { end = cursor; break; }
      }
    }
    if (end === -1) return current;
    const replacement = localVars.get(match[1]!);
    if (replacement === undefined) return current;
    current = `${current.slice(0, start)}${replacement}${current.slice(end + 1)}`;
  }
  throw new CompileError(`class-local custom properties nest too deeply in '${value}'`);
}

function applyDeclaration(
  target: IrStylePatch,
  build: ClassBuild,
  decl: Declaration,
  resolver: TokenResolver,
  source: SourceFile,
  notes: string[],
  localVars: Map<string, string> = new Map(),
  positionTryRules: Map<string, AtRule> = new Map(),
): void {
  const at = declarationLocation(source, decl);
  const prop = decl.prop.toLowerCase();
  const rawValue = decl.value.trim();
  if (prop.startsWith('--')) return; // class-local custom property: collected before this pass
  let value = substituteLocalVars(rawValue, localVars);
  if (prop === 'justify-self') {
    setStyleValue(target, 'justifySelf', parseEnum(prop, value, ['start', 'end', 'safe start', 'safe end'], at));
    return;
  }
  if (prop === 'anchor-name' || prop === 'position-anchor') {
    const identifier = value.trim();
    if (identifier !== 'none' && !/^--[A-Za-z_][\w-]*$/.test(identifier)) throw new CompileError(`'${prop}' needs one named anchor or none`, [at]);
    setStyleValue(target, prop === 'anchor-name' ? 'anchorName' : 'positionAnchor', identifier);
    return;
  }
  if (prop === 'position-try-fallbacks') {
    const names = value === 'none' ? [] : splitTopLevel(value, ',').map(entry => entry.trim());
    const fallbacks: IrPositionTryFallback[] = names.map(name => {
      const rule = positionTryRules.get(name);
      if (rule === undefined) throw new CompileError(`position-try-fallbacks references unknown @position-try '${name}'`, [at]);
      const fallback: IrPositionTryFallback = { name };
      for (const child of rule.nodes ?? []) {
        if (child.type !== 'decl') continue;
        const field = child.prop.toLowerCase();
        const term = substituteLocalVars(child.value, localVars);
        if (['top', 'right', 'bottom', 'left'].includes(field)) {
          fallback.inset ??= {};
          fallback.inset[field as keyof IrEdges] = parseLengthWithExpressions(term, resolver, declarationLocation(source, child));
        } else {
          if (!['start', 'end', 'safe start', 'safe end'].includes(term.trim())) throw new CompileError(`@position-try '${name}' unsupported ${field}: ${term}`, [declarationLocation(source, child)]);
          const key = field === 'align-self' ? 'alignSelf' : 'justifySelf';
          fallback[key] = term.trim() as 'start' | 'end' | 'safe start' | 'safe end';
        }
      }
      return fallback;
    });
    setStyleValue(target, 'positionTryFallbacks', fallbacks);
    notes.push(`${at.file}:${at.line}: ordered @position-try rules preserved for native AttachTo edge flip and window fit`);
    return;
  }
  if (prop === 'font') {
    applyFontShorthand(target, value, resolver, at, notes);
    return;
  }
  if (prop === '-webkit-text-fill-color') {
    // Only text colour is expressible; the property is otherwise a text mask hint.
    if (target.color === undefined) setStyleValue(target, 'color', resolver.color(value, at));
    notes.push(`${at.file}:${at.line}: '-webkit-text-fill-color' lowered to color (text-mask semantics are native)`);
    return;
  }
  if (prop === '-webkit-user-select') {
    notes.push(`${at.file}:${at.line}: 'user-select' has no IR v0 field; dropped (selection is native)`);
    return;
  }
  if (prop === '-webkit-appearance') {
    notes.push(`${at.file}:${at.line}: '-webkit-appearance' has no IR v0 field; dropped (native controls are themed)`);
    return;
  }
  if (prop.startsWith('-webkit-box') || prop === '-webkit-line-clamp' || prop === '-webkit-box-orient') {
    notes.push(`${at.file}:${at.line}: '${prop}' has no IR v0 field; dropped (legacy flex/line-clamp hint)`);
    return;
  }
  if (prop.startsWith('grid-') || prop.startsWith('animation') || prop.startsWith('transition') || prop.startsWith('transform') || prop === 'translate' || prop === 'rotate' || prop === 'scale' || prop === 'perspective' || prop.startsWith('scroll-timeline') || prop.startsWith('scrollbar-') || ['timeline-scope', 'object-fit', 'object-position'].includes(prop)) {
    notes.push(`${at.file}:${at.line}: '${prop}: ${value}' has no IR v0 field; dropped (grid placement/animation/media fit is native)`);
    return;
  }
  if (prop === '-webkit-app-region') {
    notes.push(`${at.file}:${at.line}: '-webkit-app-region' has no IR v0 field; dropped (window chrome is native)`);
    return;
  }
  if (prop.startsWith('-webkit-mask') || prop === 'mask' || prop.startsWith('mask-')) {
    notes.push(`${at.file}:${at.line}: '${prop}: ${value}' has no IR v0 field; dropped (masking is native)`);
    return;
  }
  if (prop.startsWith('-webkit-') || prop.startsWith('-moz-') || prop.startsWith('-ms-')) {
    throw new CompileError(`vendor-prefixed property '${prop}' has no IR v0 representation`, [at]);
  }
  if (DROPPED_PROPERTIES.has(prop)) {
    // Properties that tune text breaking or container-query participation have
    // no IR v0 field; they do not change the element's own box or typography.
    notes.push(`${at.file}:${at.line}: '${prop}: ${value}' has no IR v0 field; dropped (visual/interaction hint not carried)`);
    return;
  }
  if (prop === 'place-items' || prop === 'place-content' || prop === 'place-self') {
    const parts = splitValues(resolver.substitute(value, at));
    const align = parts[0];
    const justify = parts[1] ?? parts[0];
    if (align !== undefined) {
      setStyleValue(target, prop === 'place-self' ? 'alignSelf' : 'alignItems', align);
    }
    if (justify !== undefined && prop !== 'place-self') {
      setStyleValue(target, 'justifyContent', justify);
    }
    notes.push(`${at.file}:${at.line}: '${prop}: ${value}' approximated with align/justify (grid axes collapsed)`);
    return;
  }
  if (prop === 'content') {
    notes.push(`${at.file}:${at.line}: 'content: ${value}' has no IR v0 field; dropped (pseudo-element content is not rendered)`);
    return;
  }
    if (prop === 'box-sizing') {
    // mygo ui lays every box out as border-box (ui/layout.go), which is the
    // native default, so border-box is a no-op. content-box is converted at the
    // end of the rule: the IR carries border-box sizes only.
    const mode = value.toLowerCase();
    if (mode !== 'border-box' && mode !== 'content-box') {
      throw new CompileError(`box-sizing: '${value}' is not supported (only border-box / content-box)`, [at]);
    }
    build.boxSizing = mode;
    build.boxSizingAt = at;
    return;
  }
  if (LOGICAL_SIDES[prop] !== undefined) {
    const info = LOGICAL_SIDES[prop]!;
    const edges: EdgeSet = (target[info.box] as IrEdges | undefined) ?? {};
    edges[info.side] = resolver.length(resolver.substitute(value, at), at);
    setStyleValue(target, info.box, edges);
    notes.push(`${at.file}:${at.line}: '${prop}' mapped to ${info.box}-${info.side} (LTR layout)`);
    return;
  }
  if (prop === 'box-shadow') {
    const shadow = parseBoxShadow(value, resolver, at);
    if (shadow !== 'none') setStyleValue(target, 'boxShadow', shadow);
    return;
  }
  if (prop === 'gap' || prop === 'row-gap' || prop === 'column-gap') {
    const parts = splitValues(resolver.substitute(value, at));
    if (prop === 'gap') {
      if (parts.length === 0 || parts.length > 2) {
        throw new CompileError(`gap '${value}' must be one or two lengths (row [column])`, [at]);
      }
      const row = parseGapLength(parts[0]!, resolver, at);
      const column = parts[1] === undefined ? row : parseGapLength(parts[1], resolver, at);
      // gap sets both axes; IR carries the per-axis fields, so equal values stay one number.
      if (row === column) setStyleValue(target, 'gap', row);
      else {
        setStyleValue(target, 'rowGap', row);
        setStyleValue(target, 'columnGap', column);
      }
      return;
    }
    if (parts.length !== 1) throw new CompileError(`'${prop}' takes one length, got '${value}'`, [at]);
    setStyleValue(target, prop === 'row-gap' ? 'rowGap' : 'columnGap', parseGapLength(parts[0]!, resolver, at));
    return;
  }
  if (prop === 'visibility') {
    let mode = value.toLowerCase();
    if (/^var\(/i.test(mode)) {
      const fallback = /,\s*([^)]+)\)$/.exec(mode);
      mode = fallback === null ? '' : fallback[1]!.trim().toLowerCase();
    }
    if (mode === 'hidden' || mode === 'collapse') {
      if (target.opacity === undefined) setStyleValue(target, 'opacity', 0);
      notes.push(`${at.file}:${at.line}: 'visibility: ${mode}' lowered to opacity:0 (keeps layout space; no IR visibility field)`);
      return;
    }
    if (mode === 'visible' || mode === 'inherit' || mode === '') return;
    throw new CompileError(`visibility '${value}' is not lowered`, [at]);
  }
  if (prop === 'position') {
    const kind = value.toLowerCase();
    if (kind === 'sticky') {
      throw new CompileError('position: sticky is not lowered (only static/relative/absolute/fixed)', [at]);
    }
    if (!['static', 'relative', 'absolute', 'fixed'].includes(kind)) {
      throw new CompileError(`position '${value}' is not lowered`, [at]);
    }
    positionOf(target).kind = kind as 'static' | 'relative' | 'absolute' | 'fixed';
    return;
  }
  if (prop === 'inset' || prop === 'inset-inline' || prop === 'inset-block' || prop === 'inset-inline-start' || prop === 'inset-inline-end' || prop === 'inset-block-start' || prop === 'inset-block-end' || ['top', 'right', 'bottom', 'left'].includes(prop)) {
    const position = positionOf(target);
    position.inset ??= {};
    if (prop === 'inset-inline' || prop === 'inset-block') {
      const parts = splitValues(resolver.substitute(value, at)).map((part) => parseLengthWithExpressions(part, resolver, at));
      const [first, second = first] = parts;
      if (prop === 'inset-inline') { position.inset.left = first; position.inset.right = second; }
      else { position.inset.top = first; position.inset.bottom = second; }
      notes.push(`${at.file}:${at.line}: '${prop}' mapped to logical inset sides (LTR layout)`);
      return;
    }
    const LOGICAL_INSET: Record<string, 'top' | 'right' | 'bottom' | 'left'> = {
      'inset-inline-start': 'left', 'inset-inline-end': 'right',
      'inset-block-start': 'top', 'inset-block-end': 'bottom',
    };
    const logicalSide = LOGICAL_INSET[prop];
    if (logicalSide !== undefined) {
      position.inset[logicalSide] = parseLengthWithExpressions(value, resolver, at);
      notes.push(`${at.file}:${at.line}: '${prop}' mapped to inset.${logicalSide} (LTR layout)`);
      return;
    }
    if (prop === 'inset') {
      const parts = splitValues(resolver.substitute(value, at));
      if (parts.length === 0 || parts.length > 4) {
        throw new CompileError(`inset '${value}' must be one to four lengths`, [at]);
      }
      const [top, right = top, bottom = top, left = right] = parts;
      position.inset.top = parseLengthWithExpressions(top!, resolver, at);
      position.inset.right = parseLengthWithExpressions(right!, resolver, at);
      position.inset.bottom = parseLengthWithExpressions(bottom!, resolver, at);
      position.inset.left = parseLengthWithExpressions(left!, resolver, at);
      return;
    }
    position.inset[prop as 'top' | 'right' | 'bottom' | 'left'] = parseLengthWithExpressions(value, resolver, at);
    return;
  }
  if (prop === 'z-index') {
    const substituted = resolver.substitute(value, at).trim();
    const zIndex = Number(substituted);
    if (!Number.isFinite(zIndex) || !Number.isInteger(zIndex)) {
      notes.push(`${at.file}:${at.line}: z-index '${value}' is not an integer; approximated as 0`);
      positionOf(target).zIndex = 0;
      return;
    }
    positionOf(target).zIndex = zIndex;
    return;
  }
  if (prop in UNSUPPORTED_HINT) throw new CompileError(`${prop} is not supported: ${UNSUPPORTED_HINT[prop]}`, [at]);
  if (prop === 'overflow-x' || prop === 'overflow-y') {
    const next = parseEnum(prop, value, SIMPLE_ENUMS.overflow!, at);
    const existing = target.overflow;
    if (existing === undefined) { setStyleValue(target, 'overflow', next); return; }
    if (existing === next) return;
    const rank: Record<string, number> = { visible: 0, hidden: 1, auto: 2, scroll: 3 };
    const chosen = (rank[next] ?? 0) > (rank[existing] ?? 0) ? next : existing;
    setStyleValue(target, 'overflow', chosen);
    notes.push(`${at.file}:${at.line}: '${prop}: ${value}' merged into one overflow '${chosen}' (IR v0 has one overflow enum)`);
    return;
  }
  if (prop === 'padding' || prop === 'margin') {
    setStyleValue(target, prop, edgesFrom(value, resolver, at));
    return;
  }
  if (LOGICAL_EDGES[prop] !== undefined) {
    const base = prop.startsWith('padding') ? 'padding' : 'margin';
    const edges: EdgeSet = (target[base] as IrEdges | undefined) ?? {};
    const component = prop.endsWith('-block') ? 'block' : 'inline';
    const values = splitValues(resolver.substitute(value, at)).map((part) => resolver.length(part, at));
    const [first, second] = values;
    if (component === 'block') { edges.top = first; edges.bottom = second ?? first; }
    else { edges.left = first; edges.right = second ?? first; }
    setStyleValue(target, base, edges);
    return;
  }
  for (const [side, edge] of Object.entries(SIDE_TO_EDGE) as [keyof typeof SIDE_TO_EDGE, (typeof SIDE_TO_EDGE)[keyof typeof SIDE_TO_EDGE]][]) {
    if (prop === `padding-${side}`) {
      const edges: IrEdges = (target.padding as IrEdges | undefined) ?? {};
      edges[edge] = resolver.length(resolver.substitute(value, at), at);
      setStyleValue(target, 'padding', edges);
      return;
    }
    if (prop === `margin-${side}`) {
      const edges: IrEdges = (target.margin as IrEdges | undefined) ?? {};
      edges[edge] = resolver.length(resolver.substitute(value, at), at);
      setStyleValue(target, 'margin', edges);
      return;
    }
    if (prop === `border-${side}`) {
      const parsed = parseBorderShorthand(value, resolver, at, notes);
      if (parsed === 'none') build.borders[side] = { width: 0, color: '#00000000' };
      else build.borders[side] = parsed;
      return;
    }
    if (prop === `border-${side}-width`) {
      const current = build.borders[side] ?? { width: 0, color: '#00000000' };
      build.borders[side] = { width: parseBorderWidth(value, resolver, at), color: current.color };
      return;
    }
    if (prop === `border-${side}-color`) {
      const current = build.borders[side] ?? { width: 1, color: '#00000000' };
      build.borders[side] = { width: current.width, color: colorValue(resolver.substitute(value, at), resolver, at) };
      return;
    }
  }
  if (/^border-(top|right|bottom|left)-style$/i.test(prop)) {
    notes.push(`${at.file}:${at.line}: '${prop}: ${value}' lowered to solid (IR v0 has one border style)`);
    return;
  }
  if (prop === 'border-block' || prop === 'border-inline') {
    const parsed = parseBorderShorthand(value, resolver, at, notes);
    const sides = prop === 'border-block' ? (['top', 'bottom'] as const) : (['left', 'right'] as const);
    for (const side of sides) {
      build.borders[side] = parsed === 'none' ? { width: 0, color: '#00000000' } : parsed;
    }
    notes.push(`${at.file}:${at.line}: '${prop}' mapped to ${sides.join('/')} borders (LTR layout)`);
    return;
  }
  if (prop === 'border') {
    const parsed = parseBorderShorthand(value, resolver, at, notes);
    if (parsed === 'none') build.uniformBorder = { width: 0, color: '#00000000' };
    else build.uniformBorder = parsed;
    return;
  }
  if (prop === 'border-width') { build.borderWidth = parseBorderWidth(value, resolver, at); return; }
  if (prop === 'border-color') { build.borderColor = colorValue(resolver.substitute(value, at), resolver, at); return; }
  if (prop === 'border-style') {
    const style = value.toLowerCase();
    if (style !== 'solid' && style !== 'none') {
      if (['dashed', 'dotted', 'double', 'groove', 'ridge', 'inset', 'outset'].includes(style)) {
        notes.push(`${at.file}:${at.line}: border-style '${style}' lowered to solid (IR v0 carries one border style)`);
        build.borderStyle = 'solid';
        return;
      }
      throw new CompileError(`border-style '${value}' has no IR v0 representation (only solid/none)`, [at]);
    }
    build.borderStyle = style;
    return;
  }
  if (prop === 'border-radius') {
    const parts = splitValues(resolver.substitute(value, at));
    if (parts.length > 1) {
      notes.push(`${at.file}:${at.line}: border-radius '${value}' approximated with its first radius (IR v0 has one radius)`);
    }
    setStyleValue(target, 'radius', parseLengthWithExpressions(parts[0] ?? value, resolver, at));
    return;
  }
  if (prop === 'background' || prop === 'background-color') {
    const substituted = resolver.substitute(value, at);
    if (/^none$/i.test(substituted)) {
      notes.push(`${at.file}:${at.line}: background 'none' paints nothing; dropped`);
      return;
    }
    const layers = splitTopLevel(substituted, ',').map((layer) => layer.trim()).filter(Boolean);
    const gradients = layers.filter((layer) => /gradient\(/i.test(layer));
    if (prop === 'background-color') {
      if (gradients.length > 0) throw new CompileError(`background-color cannot carry a gradient; use background-image`, [at]);
      if (/url\(/i.test(substituted)) {
        throw new CompileError('background-color url() is not a color; only solid background colors are lowered', [at]);
      }
      setStyleValue(target, 'background', colorValue(substituted, resolver, at));
      return;
    }
    if (gradients.length === 0) {
      if (/url\(/i.test(substituted)) throw new CompileError('background url() images have no IR v0 representation', [at]);
      setStyleValue(target, 'background', colorValue(substituted, resolver, at));
      return;
    }
    // `background: <gradient>, <color>` paints the gradient over the color; IR
    // splits that into background (color) + backgroundImage (gradient).
    if (gradients.length > 1) {
      notes.push(`${at.file}:${at.line}: background has ${gradients.length} image layers; only the first is kept (IR v0 carries one backgroundImage)`);
    }
    const others = layers.filter((layer) => layer !== gradients[0]);
    if (others.length > 1) {
      notes.push(`${at.file}:${at.line}: background has ${others.length + 1} layers; first color layer kept (IR v0 carries one background)`);
    }
    if (others.length === 1) {
      if (/url\(/i.test(others[0]!)) throw new CompileError('background url() images have no IR v0 representation', [at]);
      setStyleValue(target, 'background', colorValue(others[0]!, resolver, at));
    }
    setStyleValue(target, 'backgroundImage', parseLinearGradient(gradients[0]!, resolver, at));
    return;
  }
  if (prop === 'background-image') {
    const substituted = resolver.substitute(value, at);
    // `none` paints nothing, which is exactly the default.
    if (/^none$/i.test(substituted.trim())) return;
    if (/url\(/i.test(substituted)) {
      throw new CompileError('background-image url() has no IR v0 representation (IR carries a linear gradient only)', [at]);
    }
    const layers = splitTopLevel(substituted, ',').map((layer) => layer.trim()).filter(Boolean);
    if (layers.length === 0) return;
    if (layers.length > 1) {
      throw new CompileError(`background-image has ${layers.length} layers; IR v0 carries one backgroundImage`, [at]);
    }
    setStyleValue(target, 'backgroundImage', parseLinearGradient(layers[0]!, resolver, at));
    return;
  }
  if (prop === 'color') { setStyleValue(target, 'color', colorValue(resolver.substitute(value, at), resolver, at)); return; }
  if (prop === 'font-size') { setStyleValue(target, 'fontSize', resolver.length(resolver.substitute(value, at), at)); return; }
  if (prop === 'font-weight') {
    const substituted = resolver.substitute(value, at).toLowerCase();
    const named: Record<string, number> = { normal: 400, bold: 700 };
    const weight = named[substituted] ?? Number(substituted);
    if (!Number.isFinite(weight)) throw new CompileError(`unsupported font-weight '${value}'`, [at]);
    setStyleValue(target, 'fontWeight', weight);
    return;
  }
  if (prop === 'line-height') {
    const substituted = resolver.substitute(value, at);
    if (/^normal$/i.test(substituted.trim())) {
      notes.push(`${at.file}:${at.line}: line-height 'normal' lowered to auto`);
      setStyleValue(target, 'lineHeight', 'auto');
      return;
    }
    if (/^[\d.]+$/.test(substituted)) { setStyleValue(target, 'lineHeight', Number(substituted)); return; }
    setStyleValue(target, 'lineHeight', resolver.length(substituted, at));
    return;
  }
  if (prop === 'letter-spacing') { setStyleValue(target, 'letterSpacing', resolver.length(resolver.substitute(value, at), at)); return; }
  if (prop === 'font-family') { setStyleValue(target, 'fontFamily', resolver.substitute(value, at)); return; }
  if (prop === 'cursor') { setStyleValue(target, 'cursor', value); return; }
  if (prop === 'flex') { applyFlex(target, value, resolver, at); return; }
  if (prop === 'flex-grow') { setStyleValue(target, 'flexGrow', resolver.number(value, at)); return; }
  if (prop === 'flex-shrink') { setStyleValue(target, 'flexShrink', resolver.number(value, at)); return; }
  if (prop === 'flex-basis') { setStyleValue(target, 'flexBasis', parseLengthWithExpressions(value, resolver, at)); return; }
  if (prop === 'display' && /^var\(/i.test(value.trim())) {
    const fallback = /^var\([^,]+,\s*([^)]+)\)$/.exec(value.trim());
    if (fallback !== null) {
      notes.push(`${at.file}:${at.line}: display variable resolved to its fallback '${fallback[1]!.trim()}'`);
      value = fallback[1]!.trim();
    } else {
      throw new CompileError(`display '${value}' needs a fallback (runtime variables are not resolved at compile time)`, [at]);
    }
  }
  if (prop === 'display' && /^-webkit-box$/i.test(value.trim())) {
    notes.push(`${at.file}:${at.line}: display '-webkit-box' lowered to flex (legacy flexbox spelling)`);
    setStyleValue(target, 'display', 'flex');
    return;
  }
  if (prop === 'overflow' && /^clip$/i.test(value.trim())) {
    notes.push(`${at.file}:${at.line}: overflow 'clip' lowered to hidden`);
    setStyleValue(target, 'overflow', 'hidden');
    return;
  }
  if (prop === 'display' && /^(inline-)?grid$/i.test(value.trim())) {
    notes.push(`${at.file}:${at.line}: display '${value.trim()}' approximated as ${value.trim().toLowerCase() === 'inline-grid' ? 'inline-flex' : 'flex'} (1D layout only; grid placement is not lowered)`);
    setStyleValue(target, 'display', value.trim().toLowerCase() === 'inline-grid' ? 'inline-flex' : 'flex');
    return;
  }
  if (prop === 'display' && /^inline-block$/i.test(value.trim())) {
    notes.push(`${at.file}:${at.line}: display 'inline-block' lowered to inline (IR v0 has no atomic inline box)`);
    setStyleValue(target, 'display', 'inline');
    return;
  }
  if (SIMPLE_ENUMS[prop] !== undefined) {
    const key = prop.replace(/-([a-z])/g, (_, char: string) => char.toUpperCase());
    if (prop === 'white-space' && /^pre-line$/i.test(value.trim())) {
      notes.push(`${at.file}:${at.line}: white-space 'pre-line' lowered to pre-wrap`);
      setStyleValue(target, 'whiteSpace', 'pre-wrap');
      return;
    }
    let enumValue = value.trim().toLowerCase();
    if (['align-items', 'align-self', 'justify-content', 'place-items', 'place-content'].includes(prop)) {
      if (enumValue === 'start') enumValue = 'flex-start';
      if (enumValue === 'end') enumValue = 'flex-end';
    }
    if (/^(safe|unsafe)\s+/.test(enumValue)) {
      enumValue = enumValue.replace(/^(safe|unsafe)\s+/, '');
      if (enumValue === 'end') enumValue = 'flex-end';
      if (enumValue === 'start') enumValue = 'flex-start';
    }
    setStyleValue(target, key as keyof IrStylePatch, parseEnum(prop, enumValue, SIMPLE_ENUMS[prop]!, at));
    return;
  }
  if ((SIMPLE_LENGTHS as readonly string[]).includes(prop)) {
    const LOGICAL_SIZE: Record<string, string> = {
      'min-inline-size': 'minWidth', 'max-inline-size': 'maxWidth',
      'min-block-size': 'minHeight', 'max-block-size': 'maxHeight',
      'inline-size': 'width', 'block-size': 'height',
    };
    const logical = LOGICAL_SIZE[prop];
    if (logical !== undefined) {
      setStyleValue(target, logical as keyof IrStylePatch, parseLengthWithExpressions(value, resolver, at));
      notes.push(`${at.file}:${at.line}: '${prop}' mapped to ${logical} (LTR layout)`);
      return;
    }
    const key = prop.replace(/-([a-z])/g, (_, char: string) => char.toUpperCase());
    if (/^normal$/i.test(value.trim())) {
      notes.push(`${at.file}:${at.line}: '${prop}: normal' lowered to auto (no IR normal keyword)`);
      setStyleValue(target, key as keyof IrStylePatch, 'auto');
      return;
    }
    if (/^fit-content(?:\(.*\))?$/i.test(value.trim())) {
      notes.push(`${at.file}:${at.line}: '${prop}: ${value.trim()}' lowered to max-content (fit-content needs layout)`);
      setStyleValue(target, key as keyof IrStylePatch, 'max-content');
      return;
    }
    setStyleValue(target, key as keyof IrStylePatch, parseLengthWithExpressions(value, resolver, at));
    return;
  }
  if ((SIMPLE_NUMBERS as readonly string[]).includes(prop)) {
    const key = prop.replace(/-([a-z])/g, (_, char: string) => char.toUpperCase());
    const resolved = prop === 'opacity'
      ? resolver.number(value, at)
      : (resolver.length(resolver.substitute(value, at), at) as number);
    if (typeof resolved !== 'number') throw new CompileError(`'${prop}' must resolve to a px number, got '${value}'`, [at]);
    setStyleValue(target, key as keyof IrStylePatch, resolved);
    return;
  }
  throw new CompileError(`CSS property '${prop}' is not supported by IR v0`, [at]);
}

function applyFlex(target: IrStylePatch, value: string, resolver: TokenResolver, at: { file: string; line: number; column: number }): void {
  const substituted = resolver.substitute(value, at).trim().toLowerCase();
  if (substituted === 'none') { target.flexGrow = 0; target.flexShrink = 0; target.flexBasis = 'auto'; return; }
  if (substituted === 'auto') { target.flexGrow = 1; target.flexShrink = 1; target.flexBasis = 'auto'; return; }
  const parts = splitValues(substituted);
  const numbers: number[] = [];
  let basis: number | string | undefined;
  for (const part of parts) {
    if (/^-?[\d.]+$/.test(part)) {
      // Unitless zero is a valid flex-basis in the three-value form.
      if (numbers.length === 2 && Number(part) === 0) { basis = 0; continue; }
      numbers.push(Number(part));
      continue;
    }
    basis = resolver.length(part, at);
  }
  if (numbers.length > 2) throw new CompileError(`unsupported flex shorthand '${value}'`, [at]);
  target.flexGrow = numbers[0] ?? 1;
  target.flexShrink = numbers[1] ?? (numbers[0] === undefined ? 1 : 1);
  target.flexBasis = basis ?? (numbers.length === 1 ? '0%' : 'auto');
}

function parseEnum(prop: string, value: string, allowed: readonly string[], at: { file: string; line: number; column: number }): string {
  const normalized = value.trim().toLowerCase();
  if (!allowed.includes(normalized)) throw new CompileError(`${prop}: '${value}' is not one of ${allowed.join('|')}`, [at]);
  return normalized;
}

/** Parse `:hover`, `.a:hover`, `.a, .b:focus` style selectors into class + state. */
function parseSelector(rule: Rule, source: SourceFile): { className: string; state?: StyleState; raw: string; note?: string }[] {
  const raw = rule.selector;
  const at = ruleLocation(source, rule);
  if (/:global\(/.test(raw)) throw new CompileError(`:global() selectors have no native mapping ('${raw}')`, [at]);
  const parts = raw.split(',').map((part) => part.trim()).filter(Boolean);
  return parts.map((part) => {
    // `.dialog.dialog` is a CSS-Modules composition spelling of one class; the
    // duplicate compound adds no specificity the IR needs.
    const normalized = part.replace(/^\.([A-Za-z_][A-Za-z0-9_-]*)(?:\.\1)+/, '.$1');
    const match = /^\.([A-Za-z_][A-Za-z0-9_-]*)((?::[a-z-]+(?:\([^)]*\))?)*)$/.exec(normalized);
    if (match === null) {
      throw new CompileError(`selector '${part}' is not a single class selector (kinds: .class[:state])`, [at]);
    }
    const className = match[1]!;
    const pseudo = match[2] ?? '';
    if (pseudo === '') return { className, raw: part };
    const tokens = pseudo.match(/:[a-z-]+(?:\([^)]*\))?/g) ?? [];
    let state: StyleState | undefined;
    let note: string | undefined;
    for (const token of tokens) {
      if (token.startsWith(':not(')) {
        // `:hover:not(.selected)` has no negation in IR v0: the state patch
        // applies to the whole class, and the selector is recorded.
        note = `selector '${part}': '${token}' is ignored (IR v0 styles are per class, there is no negation)`;
        continue;
      }
      if (token === ':enabled') {
        note = `selector '${part}': ':enabled' ignored (enabled is the default state)`;
        continue;
      }
      const mapped = STATE_PSEUDO[token];
      if (mapped === undefined) {
        if (/^:(first|last|only)-child$/i.test(token) || /^:nth-(last-)?child\(/i.test(token)) {
          note = `selector '${part}': structural pseudo-class '${token}' ignored (IR v0 has no child index; rule applies to every instance of the class)`;
          continue;
        }
        throw new CompileError(`pseudo-class '${token}' is not supported (only :hover :focus :focus-visible :active :disabled)`, [at]);
      }
      if (state !== undefined && state !== mapped) {
        throw new CompileError(`selector '${part}' combines several states; IR v0 carries one state per patch`, [at]);
      }
      state = mapped;
    }
    return { className, ...(state === undefined ? {} : { state }), raw: part, ...(note === undefined ? {} : { note }) };
  });
}

/**
 * `box-sizing: content-box` sizes the content box, while IR v0 carries the
 * border box (mygo ui lays every box out with box-sizing: border-box). Convert
 * the size declarations by adding the final padding and border of the class.
 *
 * Run once per class after the whole stylesheet is read: converting per rule
 * would add the padding of a later rule twice.
 */
function flushBoxSizing(
  build: ClassBuild,
  target: IrStylePatch,
  padding: IrEdges,
  at: { file: string; line: number; column: number },
): void {
  if (build.boxSizing !== 'content-box') return;
  const paddingTotal = (axis: 'x' | 'y'): number => {
    const sides = axis === 'x' ? (['left', 'right'] as const) : (['top', 'bottom'] as const);
    let total = 0;
    for (const side of sides) {
      const value = padding[side];
      if (value === undefined) continue;
      if (typeof value !== 'number') {
        throw new CompileError(
          `box-sizing: content-box needs px padding to convert the border-box size, got padding-${side}: '${String(value)}'`,
          [at],
        );
      }
      total += value;
    }
    return total;
  };
  const borderWidth = (side: 'top' | 'right' | 'bottom' | 'left'): number => {
    const explicit = build.borders[side];
    if (explicit !== undefined) return explicit.width;
    if (build.uniformBorder !== undefined) return build.uniformBorder.width;
    if (build.borderStyle === 'none') return 0;
    return build.borderWidth ?? 0;
  };
  const extra = (axis: 'x' | 'y'): number => (axis === 'x'
    ? paddingTotal('x') + borderWidth('left') + borderWidth('right')
    : paddingTotal('y') + borderWidth('top') + borderWidth('bottom'));
  const sizes: [keyof IrStylePatch, 'x' | 'y'][] = [
    ['width', 'x'], ['height', 'y'], ['minWidth', 'x'], ['minHeight', 'y'], ['maxWidth', 'x'], ['maxHeight', 'y'], ['flexBasis', 'x'],
  ];
  for (const [key, axis] of sizes) {
    const value = target[key];
    if (value === undefined) continue;
    if (typeof value !== 'number') {
      throw new CompileError(
        `box-sizing: content-box cannot convert ${key} '${String(value)}' to a border-box size at compile time `
          + '(only px numbers are convertible)',
        [at],
      );
    }
    setStyleValue(target, key, value + extra(axis));
  }
}

function flushBorders(build: ClassBuild, target: IrStylePatch): void {
  const sides = Object.entries(build.borders) as [('top' | 'right' | 'bottom' | 'left'), IrBorder][];
  const uniform = build.uniformBorder;
  if (sides.length === 0) {
    if (uniform !== undefined) { if (uniform.width > 0) target.border = uniform; return; }
    if (build.borderWidth !== undefined || build.borderColor !== undefined || build.borderStyle !== undefined) {
      const width = build.borderWidth ?? 1;
      const style = build.borderStyle;
      if (style === 'none' || width === 0) return;
      if (build.borderColor === undefined) {
        throw new CompileError('border-width requires an explicit border-color (currentColor has no compile-time value)', [{ file: '', line: 1, column: 1 }]);
      }
      target.border = { width, color: build.borderColor };
    }
    return;
  }
  // Merge a uniform shorthand with per-side longhands; the four sides must keep
  // the same color (IR v0 has one border color per side set).
  const colors = new Set<string>();
  for (const side of ['top', 'right', 'bottom', 'left'] as const) {
    const sideBorder = build.borders[side] ?? uniform;
    if (sideBorder === undefined) continue;
    if (sideBorder.width === 0) continue;
    colors.add(sideBorder.color);
  }
  if (colors.size > 1) {
    throw new CompileError('per-side borders with different colors are not supported (IR v0 has one border color)', [{ file: '', line: 1, column: 1 }]);
  }
  for (const side of ['top', 'right', 'bottom', 'left'] as const) {
    const sideBorder = build.borders[side] ?? uniform;
    if (sideBorder === undefined || sideBorder.width === 0) continue;
    target[`border${side[0]!.toUpperCase()}${side.slice(1)}` as 'borderTop'] = sideBorder;
  }
}

/**
 * Compile one `.module.css` file into style ids. Classes are allocated through
 * `allocate` so ids stay unique across every stylesheet of the package.
 */
export function compileCssModule(
  file: string,
  resolver: TokenResolver,
  allocate: () => string,
  options: { followImports?: Map<string, CssModuleResult> } = {},
): CssModuleResult {
  const source = new SourceFile(file, fs.readFileSync(file, 'utf8'));
  const classes = new Map<string, string>();
  const styles = new Map<string, IrStyle>();
  const builds = new Map<string, ClassBuild>();
  const breakpoints: string[] = [];
  const mediaBreakpoints = new Map<string, number>();
  const structuralRules: StructuralCssRule[] = [];
  let structuralOrder = 0;
  const unsupported: string[] = [];
  const notes: string[] = [];
  const cssNodes = sourceNodes(source, file);
  const positionTryRules = new Map<string, AtRule>();
  for (const node of cssNodes) {
    if (node.type !== 'atrule' || node.name.toLowerCase() !== 'position-try') continue;
    const name = node.params.trim();
    const at = ruleLocation(source, node);
    if (!/^--[A-Za-z_][\w-]*$/.test(name) || node.nodes === undefined || node.nodes.length === 0) throw new CompileError('@position-try needs a named fallback and declarations', [at]);
    if (positionTryRules.has(name)) throw new CompileError(`duplicate @position-try '${name}'`, [at]);
    for (const child of node.nodes) {
      if (child.type === 'comment') continue;
      if (child.type !== 'decl' || !['top', 'right', 'bottom', 'left', 'align-self', 'justify-self'].includes(child.prop.toLowerCase())) throw new CompileError(`@position-try '${name}' contains a declaration not represented by native AttachTo`, [at]);
    }
    positionTryRules.set(name, node);
  }
  if (/(?:^|[^\w.])[\d.]+(?:em|rem|ch)\b/i.test(source.code)) {
    notes.push('relative units em/rem/ch resolved at compile time against a 16px root (ch = 8px digit advance)');
  }

  const buildFor = (className: string): ClassBuild => {
    const existing = builds.get(className);
    if (existing !== undefined) return existing;
    const styleId = allocate();
    const build: ClassBuild = { styleId, base: {}, states: {}, borders: {}, media: {} };
    builds.set(className, build);
    classes.set(className, styleId);
    styles.set(styleId, build.base);
    return build;
  };

  const handleRule = (rule: Rule, mediaName?: string): void => {
    // Class-local custom properties are substituted into this rule's values.
    const localVars = new Map<string, string>();
    rule.walkDecls((decl) => {
      const prop = decl.prop.trim().toLowerCase();
      if (prop.startsWith('--')) localVars.set(prop, decl.value.trim());
    });
    const selectorParts = splitTopLevel(rule.selector, ',').map((part) => part.trim()).filter(Boolean);
    if (selectorParts.some((part) => part.includes('::'))) {
      notes.push(`${ruleLocation(source, rule).file}:${ruleLocation(source, rule).line}: pseudo-element rule '${rule.selector}' dropped (IR renders elements only)`);
      return;
    }
    const isSimple = selectorParts.every((part) => !part.includes(':has(') && !part.includes(':empty')
      && /^\.[A-Za-z_][A-Za-z0-9_-]*(?::[a-z-]+(?:\([^)]*\))?)*$/.test(part));
    if (!isSimple) {
      const at = ruleLocation(source, rule);
      for (const part of selectorParts) {
        // A structural rule may be the only rule for its subject class (e.g.
        // `.dialog.dialog`), so ensure the class still has a style entry.
        const subject = splitSelectorCompounds(part).pop() ?? '';
        for (const classMatch of subject.matchAll(/\.([A-Za-z_][A-Za-z0-9_-]*)/g)) {
          buildFor(classMatch[1]!);
        }
        const state = subjectStateOf(part);
        const build: ClassBuild = { styleId: `rule${structuralOrder}`, base: {}, states: {}, borders: {}, media: {} };
        const target: IrStylePatch = state === undefined ? build.base : (build.states[state] ??= {});
        rule.walkDecls((decl) => applyDeclaration(target, build, decl, resolver, source, notes, localVars, positionTryRules));
        flushBorders(build, target);
        if (Object.keys(target).length === 0) continue;
        structuralRules.push({
          selector: part,
          file,
          line: at.line,
          column: at.column,
          order: structuralOrder++,
          patch: target,
          ...(state === undefined ? {} : { state }),
          ...(mediaName === undefined ? {} : { media: mediaName }),
        });
      }
      return;
    }
    const selectors = parseSelector(rule, source);
    const perClass = new Map<string, ClassBuild>();
    for (const selector of selectors) {
      if (selector.note !== undefined) notes.push(selector.note);
      if (mediaName !== undefined && selector.state !== undefined) {
        throw new CompileError(`state ':${selector.state}' inside @media is not lowered (breakpoint patches are base-only)`, [ruleLocation(source, rule)]);
      }
      const build = buildFor(selector.className);
      perClass.set(`${selector.className}:${selector.state ?? 'base'}`, build);
      const target: IrStylePatch = mediaName !== undefined
        ? (build.media[mediaName] ??= {})
        : selector.state === undefined ? build.base : (build.states[selector.state] ??= {});
      rule.walkDecls((decl) => applyDeclaration(target, build, decl, resolver, source, notes, localVars, positionTryRules));
    }
    if (mediaName !== undefined) return;
    for (const build of new Set(perClass.values())) {
      const isBase = [...perClass.entries()].some(([key, value]) => value === build && key.endsWith(':base'));
      flushBorders(build, isBase ? build.base : (build.states[[...perClass.entries()].find(([, value]) => value === build)![0].split(':')[1] as StyleState]!));
    }
  };

  const handleAtRule = (atRule: AtRule): void => {
    const name = atRule.name.toLowerCase();
    const at = ruleLocation(source, atRule);
    if (name === 'position-try') return; // Resolved into the referencing style in source order.
    if (name === 'import') {
      if (options.followImports === undefined) throw new CompileError('@import is only supported through the package CSS graph', [at]);
      const params = atRule.params.trim().replace(/^url\(\s*['"]?|['"]?\s*\)$/g, '').replace(/^['"]|['"]$/g, '');
      if (/^(https?:)?\/\//.test(params)) throw new CompileError(`remote @import '${params}' is not supported (offline compile)`, [at]);
      const imported = path.resolve(path.dirname(file), params);
      if (!fs.existsSync(imported)) throw new CompileError(`@import '${params}' does not resolve to a file`, [at]);
      if (!options.followImports.has(imported)) {
        const nested = compileCssModule(imported, resolver, allocate, options);
        options.followImports.set(imported, nested);
        for (const [className, styleId] of nested.classes) classes.set(className, styleId);
        for (const [styleId, style] of nested.styles) styles.set(styleId, style);
        for (const nestedRule of nested.structuralRules) {
          structuralRules.push({ ...nestedRule, order: structuralOrder++ });
        }
        breakpoints.push(...nested.breakpoints);
        for (const [breakpoint, width] of nested.mediaBreakpoints) {
          const existing = mediaBreakpoints.get(breakpoint);
          if (existing !== undefined && existing !== width) {
            throw new CompileError(`breakpoint '${breakpoint}' is imported with conflicting widths ${existing}px / ${width}px`, [at]);
          }
          mediaBreakpoints.set(breakpoint, width);
        }
      }
      return;
    }
    if (name === 'media') {
      const query = atRule.params.trim();
      if (atRule.nodes !== undefined && atRule.nodes.length > 0) {
        const hasDecls = atRule.nodes.some((child) => child.type === 'rule');
        if (hasDecls) {
          if (/\(\s*width\s*>=\s*\d*\.?\d+px\s*\)|\(\s*min-width\s*:/i.test(query)) {
            for (const child of atRule.nodes) {
              if (child.type === 'rule') handleRule(child as Rule);
              else if (child.type !== 'comment') throw new CompileError(`@media ${query} nests an unsupported at-rule`, [at]);
            }
            notes.push(`${at.file}:${at.line}: '@media ${query}' min-width rule applied unconditionally (native window is desktop width)`);
            breakpoints.push(query);
            return;
          }
          if (/prefers-reduced-motion/i.test(query)) {
            notes.push(`${at.file}:${at.line}: '@media ${query}' dropped (native runtime has no motion preference; transitions are JS-driven)`);
            breakpoints.push(query);
            return;
          }
          const widthBreakpoints = parseWidthBreakpoints(query);
          if (widthBreakpoints !== undefined) {
            for (const breakpoint of widthBreakpoints) {
              const existing = mediaBreakpoints.get(breakpoint.name);
              if (existing !== undefined && existing !== breakpoint.width) {
                throw new CompileError(`breakpoint '${breakpoint.name}' is defined as ${existing}px and ${breakpoint.width}px`, [at]);
              }
              mediaBreakpoints.set(breakpoint.name, breakpoint.width);
            }
            for (const child of atRule.nodes) {
              if (child.type === 'comment') continue;
              if (child.type === 'rule') {
                for (const breakpoint of widthBreakpoints) handleRule(child as Rule, breakpoint.name);
                continue;
              }
              if (child.type === 'atrule') {
                const nestedName = (child as AtRule).name.toLowerCase();
                if (nestedName === 'media' || nestedName === 'supports' || nestedName === 'layer') {
                  const nestedRules = ((child as AtRule).nodes ?? []).filter((node) => node.type === 'rule');
                  for (const nested of nestedRules) {
                    for (const breakpoint of widthBreakpoints) handleRule(nested as Rule, breakpoint.name);
                  }
                  notes.push(`${at.file}:${at.line}: nested @${nestedName} inside @media flattened (IR has one breakpoint per patch)`);
                  continue;
                }
              }
              throw new CompileError(`@media ${query} nests an unsupported at-rule`, [at]);
            }
            notes.push(`${at.file}:${at.line}: '@media ${query}' lowered to breakpoint${widthBreakpoints.length > 1 ? 's' : ''} ${widthBreakpoints.map((entry) => entry.name).join(', ')}`);
            breakpoints.push(query);
            return;
          }
          const capability = capabilityOf(query);
          if (capability === 'applies') {
            // The native runtime is a desktop pointer device: hover/fine rules
            // apply unconditionally, hover:none/coarse rules never do.
            for (const child of atRule.nodes) {
              if (child.type === 'rule') handleRule(child as Rule);
              else throw new CompileError(`@media ${query} nests an unsupported at-rule`, [at]);
            }
            notes.push(`${at.file}:${at.line}: '@media ${query}' applied unconditionally (native desktop is hover/fine)`);
            breakpoints.push(query);
            return;
          }
          if (capability === 'never') {
            notes.push(`${at.file}:${at.line}: '@media ${query}' does not match a desktop pointer device; rules dropped`);
            breakpoints.push(query);
            return;
          }
          throw new CompileError(
            `@media ${query} is not lowered (only max-width breakpoints, hover and pointer queries are supported)`,
            [at],
          );
        }
      }
      breakpoints.push(query);
      return;
    }
    if (name === 'property') {
      notes.push(`${at.file}:${at.line}: @property registration skipped (initial values are read by the compiler)`);
      return;
    }
    if (name === 'container' || name === 'supports' || name === 'layer') {
      notes.push(`${at.file}:${at.line}: @${atRule.name} has no IR v0 field; rules dropped (container/capability queries are native)`);
      return;
    }
    if (name === 'keyframes' || name === '-webkit-keyframes') {
      notes.push(`${at.file}:${at.line}: '@${atRule.name}' has no IR v0 field; dropped (animations are JS-driven)`);
      return;
    }
    if (name === 'starting-style') {
      // Entry-transition start values: the rule only says where a CSS transition
      // begins, and the native runtime has no CSS transitions to begin.
      notes.push(`${at.file}:${at.line}: '@${atRule.name}' dropped (transition entry values; transitions are JS-driven)`);
      return;
    }
    throw new CompileError(`CSS at-rule '@${atRule.name}' is not supported by IR v0`, [at]);
  };

  for (const node of cssNodes) {
    if (node.type === 'rule') handleRule(node as Rule);
    else if (node.type === 'atrule') handleAtRule(node as AtRule);
  }

  // Fold collected state patches / borders into the style entries.
  for (const build of builds.values()) {
    if (build.boxSizing === 'content-box' && build.boxSizingAt !== undefined) {
      flushBoxSizing(build, build.base, (build.base.padding ?? {}) as IrEdges, build.boxSizingAt);
      for (const patch of Object.values(build.states)) {
        if (patch === undefined) continue;
        flushBoxSizing(build, patch, ((patch.padding ?? build.base.padding) ?? {}) as IrEdges, build.boxSizingAt);
      }
    }
    const sideStates = build.states;
    if (Object.keys(sideStates).length > 0) {
      const states: Partial<Record<StyleState, IrStylePatch>> = {};
      for (const [state, patch] of Object.entries(sideStates)) {
        if (patch !== undefined && Object.keys(patch).length > 0) states[state as StyleState] = patch;
      }
      if (Object.keys(states).length > 0) build.base.states = states;
    }
    if (Object.keys(build.media).length > 0) build.base.media = build.media;
    const unsupportedKeys = Object.keys(build.base).filter((key) => key === 'borders');
    void unsupportedKeys;
  }
  return { file, classes, styles, breakpoints, mediaBreakpoints, structuralRules, unsupported, notes };
}

/** Parse CSS source into nodes, keeping comments out of the walk. */
function sourceNodes(source: SourceFile, file: string): ChildNode[] {
  try {
    return postcss.parse(source.code, { from: file }).nodes;
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    throw new CompileError(`cannot parse CSS: ${message}`, [{ file, line: 1, column: 1 }]);
  }
}
