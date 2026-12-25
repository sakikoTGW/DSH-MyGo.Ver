/*!
MIT License

Copyright (c) 2026 dsh-external

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

Official source SHA-256: {"blocks/diagram/layout.ts":"a1cde5b695c6bacc64e8ced9401ee611457cae7ba8ddbdd7af81c5a958e6afac","blocks/diagram/geometry.ts":"72fbdb72493698c9b5bfbb8d10a544bb0a9fbd9c4ec0ff258c46e8fe1dab1a39","genui-runtime/limits.ts":"20501c1990bb0ed6cc529c2f359de4a68196db8b81280b4a7baebe06d1fee073"}
*/
var MyGoOfficialDiagram = (() => {
  var __defProp = Object.defineProperty;
  var __getOwnPropDesc = Object.getOwnPropertyDescriptor;
  var __getOwnPropNames = Object.getOwnPropertyNames;
  var __hasOwnProp = Object.prototype.hasOwnProperty;
  var __export = (target, all) => {
    for (var name in all)
      __defProp(target, name, { get: all[name], enumerable: true });
  };
  var __copyProps = (to, from, except, desc) => {
    if (from && typeof from === "object" || typeof from === "function") {
      for (let key of __getOwnPropNames(from))
        if (!__hasOwnProp.call(to, key) && key !== except)
          __defProp(to, key, { get: () => from[key], enumerable: !(desc = __getOwnPropDesc(from, key)) || desc.enumerable });
    }
    return to;
  };
  var __toCommonJS = (mod) => __copyProps(__defProp({}, "__esModule", { value: true }), mod);

  // tools/genui-diagram/entry.ts
  var entry_exports = {};
  __export(entry_exports, {
    resolveJSON: () => resolveJSON
  });

  // internal/plugins/genui/vendor/diagram/genui-runtime/limits.ts
  var GENUI_LIMITS = {
    /** Maximum nesting depth of the component tree. */
    maxDepth: 8,
    /** Maximum total nodes across the whole spec. */
    maxNodes: 200,
    /** Maximum length of any plain string field. */
    maxString: 2e3,
    /** Maximum length of a `code` body. */
    maxCode: 12e3,
    /** Copy preview only; clipboard text keeps the existing maxCode limit. */
    maxCopyPreview: 2e3,
    maxCopyPreviewLines: 30,
    /** Maximum length of a mermaid source. */
    maxMermaid: 8e3,
    /** Maximum `grid` columns. */
    maxGridCols: 12,
    /** Maximum `tabs` count. */
    maxTabs: 12,
    /** Bounded gallery/slide counts; carousel children also consume maxNodes. */
    maxCarouselItems: 24,
    maxImageGroupItems: 24,
    /** Maximum `accordion` items. */
    maxAccordionItems: 24,
    /** Maximum `list` items. */
    maxListItems: 50,
    /** Maximum `select`/`radio` options. */
    maxOptions: 50,
    /** Maximum `table` rows / columns. */
    maxTableRows: 50,
    maxTableCols: 12,
    /** Maximum `chart` data points per series. */
    maxChartPoints: 60,
    /** Maximum `plot` series and per-series parameters. */
    maxPlotSeries: 8,
    maxPlotParams: 6,
    /** Maximum computed fields evaluated for one GenUI specification. */
    maxComputedFields: 50,
    /** Maximum `scene3d` meshes. */
    maxMeshes: 5,
    maxMapLocations: 50,
    maxMapRoutes: 8,
    maxMapRoutePoints: 500,
    /** Maximum editable text length and entity-card record counts. */
    maxEditorChars: 12e3,
    maxEntityMetadata: 24,
    maxEntityActions: 8,
    /** Social post previews: posts per X thread, images per post, text length. */
    maxXThreadPosts: 25,
    maxSocialImages: 4,
    maxXPostText: 1e4,
    maxLinkedInText: 6e3,
    /** Maximum `quiz` options. */
    maxQuizOptions: 8,
    /** Maximum `steps` / `timeline` / `breadcrumb` / `keyvalue` entries. */
    maxSteps: 24,
    maxTimelineItems: 24,
    maxBreadcrumbItems: 12,
    maxKeyValuePairs: 24,
    /** Maximum `schedule` / `gantt` top-level rows and items per group. */
    maxScheduleRows: 60,
    maxScheduleItemsPerGroup: 60,
    /** Maximum `file-tree` nesting. */
    maxTreeDepth: 6,
    /** Maximum `blocks` figure rows / cells per row. Cells are data, not nodes,
     *  so a wide figure still costs one node against `maxNodes`. */
    maxBlocksRows: 14,
    maxBlocksCells: 16,
    /** Maximum `diagram` nodes / edges / zones / focal accents. */
    maxDiagramNodes: 9,
    maxDiagramEdges: 12,
    maxDiagramZones: 3,
    maxDiagramFocal: 2,
    maxDiagramLabel: 14,
    /** Maximum depth of an `echart` option object. */
    maxEChartOptionDepth: 10,
    /** Maximum length of any single array inside an `echart` option. */
    maxEChartArrayLen: 500,
    /** Maximum entries traversed while sanitizing an `echart` option. */
    maxEChartOptionNodes: 2e3,
    /** Maximum nesting depth of a `json` node value. Deeper payloads cannot be
     *  serialized by the block fingerprints (`JSON.stringify`) or drawn by the
     *  JSON tree without overflowing the stack. */
    maxJsonDepth: 32
  };

  // internal/plugins/genui/vendor/diagram/blocks/diagram/geometry.ts
  var R = 8;
  var EDGE_LABEL_FONT_SIZE = 8;
  var EDGE_LABEL_LETTER_SPACING = 0.5;
  var EDGE_LABEL_HORIZONTAL_PADDING = 4;
  var EDGE_LABEL_LATIN_ADVANCE = EDGE_LABEL_FONT_SIZE * 0.6;
  var EDGE_LABEL_WIDE_ADVANCE = EDGE_LABEL_FONT_SIZE;
  var EDGE_LABEL_SEGMENTER = typeof Intl.Segmenter === "undefined" ? void 0 : new Intl.Segmenter("en", { granularity: "grapheme" });
  function isWideCodePoint(codePoint) {
    return codePoint >= 4352 && codePoint <= 4607 || codePoint >= 11904 && codePoint <= 42191 || codePoint >= 44032 && codePoint <= 55215 || codePoint >= 63744 && codePoint <= 64255 || codePoint >= 65040 && codePoint <= 65135 || codePoint >= 65281 && codePoint <= 65376 || codePoint >= 65504 && codePoint <= 65510 || codePoint >= 126976 && codePoint <= 129791 || codePoint >= 131072 && codePoint <= 262141;
  }
  function graphemes(text) {
    return EDGE_LABEL_SEGMENTER === void 0 ? Array.from(text) : Array.from(EDGE_LABEL_SEGMENTER.segment(text), (item) => item.segment);
  }
  function isWide(grapheme) {
    return Array.from(grapheme).some((character) => isWideCodePoint(character.codePointAt(0) ?? 0));
  }
  function wrapNodeText(text, width, fontSize, maxLines) {
    const lines = [];
    const line = [];
    let advance = 0;
    const measure = (g) => isWide(g) ? fontSize : fontSize * 0.6;
    for (const g of graphemes(text)) {
      const size = measure(g);
      if (line.length && advance + size > width) {
        if (lines.length + 1 === maxLines) {
          while (line.length && advance + fontSize > width) advance -= measure(line.pop());
          lines.push({ text: line.join("") + "\u2026", width: advance + fontSize });
          return lines;
        }
        lines.push({ text: line.join(""), width: advance });
        line.length = 0;
        advance = 0;
      }
      line.push(g);
      advance += size;
    }
    if (line.length) lines.push({ text: line.join(""), width: advance });
    return lines;
  }
  function edgeLabelMetrics(label) {
    const advances = graphemes(label).map((g) => isWide(g) ? EDGE_LABEL_WIDE_ADVANCE : EDGE_LABEL_LATIN_ADVANCE);
    const textWidth = Math.round((advances.reduce((sum, advance) => sum + advance, 0) + Math.max(0, advances.length - 1) * EDGE_LABEL_LETTER_SPACING) * 100) / 100;
    return { textWidth, boxWidth: textWidth + EDGE_LABEL_HORIZONTAL_PADDING * 2 };
  }
  function centerOf(b) {
    return { x: b.x + b.w / 2, y: b.y + b.h / 2 };
  }
  function attachPoint(box, toward, prefer) {
    if (prefer === "left") return { x: box.x, y: box.y + box.h / 2, port: "left" };
    if (prefer === "right") return { x: box.x + box.w, y: box.y + box.h / 2, port: "right" };
    if (prefer === "top") return { x: box.x + box.w / 2, y: box.y, port: "top" };
    if (prefer === "bottom") return { x: box.x + box.w / 2, y: box.y + box.h, port: "bottom" };
    const horizSeparated = toward.x >= box.x + box.w || box.x >= toward.x + toward.w;
    const vertSeparated = toward.y >= box.y + box.h || box.y >= toward.y + toward.h;
    const c = centerOf(box);
    const t = centerOf(toward);
    const dx = t.x - c.x;
    const dy = t.y - c.y;
    if (vertSeparated && !horizSeparated) {
      return dy >= 0 ? { x: box.x + box.w / 2, y: box.y + box.h, port: "bottom" } : { x: box.x + box.w / 2, y: box.y, port: "top" };
    }
    if (horizSeparated && !vertSeparated) {
      return dx >= 0 ? { x: box.x + box.w, y: box.y + box.h / 2, port: "right" } : { x: box.x, y: box.y + box.h / 2, port: "left" };
    }
    if (vertSeparated && horizSeparated) {
      if (Math.abs(dx) > Math.abs(dy) * 1.8) {
        return dx >= 0 ? { x: box.x + box.w, y: box.y + box.h / 2, port: "right" } : { x: box.x, y: box.y + box.h / 2, port: "left" };
      }
      return dy >= 0 ? { x: box.x + box.w / 2, y: box.y + box.h, port: "bottom" } : { x: box.x + box.w / 2, y: box.y, port: "top" };
    }
    if (Math.abs(dx) >= Math.abs(dy)) {
      return dx >= 0 ? { x: box.x + box.w, y: box.y + box.h / 2, port: "right" } : { x: box.x, y: box.y + box.h / 2, port: "left" };
    }
    return dy >= 0 ? { x: box.x + box.w / 2, y: box.y + box.h, port: "bottom" } : { x: box.x + box.w / 2, y: box.y, port: "top" };
  }
  function orthogonalPath(a, b) {
    return roundedPath(orthogonalPoints(a, b));
  }
  function routeEdge(from, to, opts) {
    const a = attachPoint(from, to, opts?.fromPort);
    const b = attachPoint(to, from, opts?.toPort);
    return { d: orthogonalPath(a, b), a, b };
  }
  function labelGeometry(a, b) {
    const cx = (a.x + b.x) / 2;
    const cy = (a.y + b.y) / 2;
    const vertical = Math.abs(a.x - b.x) < Math.abs(a.y - b.y);
    if (vertical) {
      const side = b.x >= a.x ? 1 : -1;
      return { cx: cx + side * 16, cy, maskY: cy - 6, vertical };
    }
    return { cx, cy, maskY: cy - 20, vertical };
  }
  function orthogonalPoints(a, b) {
    if (a.x === b.x || a.y === b.y) return [{ x: a.x, y: a.y }, { x: b.x, y: b.y }];
    const horizA = a.port === "left" || a.port === "right";
    const horizB = b.port === "left" || b.port === "right";
    if (horizA && horizB) {
      const midX = (a.x + b.x) / 2;
      return [{ x: a.x, y: a.y }, { x: midX, y: a.y }, { x: midX, y: b.y }, { x: b.x, y: b.y }];
    }
    if (!horizA && !horizB) {
      const midY = (a.y + b.y) / 2;
      return [{ x: a.x, y: a.y }, { x: a.x, y: midY }, { x: b.x, y: midY }, { x: b.x, y: b.y }];
    }
    if (horizA) return [{ x: a.x, y: a.y }, { x: b.x, y: a.y }, { x: b.x, y: b.y }];
    return [{ x: a.x, y: a.y }, { x: a.x, y: b.y }, { x: b.x, y: b.y }];
  }
  function segmentHitsBox(p1, p2, box, pad = 2) {
    const minX = Math.min(p1.x, p2.x);
    const maxX = Math.max(p1.x, p2.x);
    const minY = Math.min(p1.y, p2.y);
    const maxY = Math.max(p1.y, p2.y);
    return maxX > box.x - pad && minX < box.x + box.w + pad && maxY > box.y - pad && minY < box.y + box.h + pad;
  }
  var PORTS = ["right", "bottom", "left", "top"];
  function distance(a, b) {
    return Math.abs(b.x - a.x) + Math.abs(b.y - a.y);
  }
  function roundedPath(points) {
    const first = points[0];
    const last = points[points.length - 1];
    if (points.length === 2) return `M ${first.x} ${first.y} L ${last.x} ${last.y}`;
    let d = `M ${first.x} ${first.y}`;
    for (let i = 1; i < points.length; i++) {
      const p = points[i];
      const before = points[i - 1];
      const after = points[i + 1];
      const r = after ? Math.min(R, distance(before, p) / 2, distance(p, after) / 2) : 0;
      d += p.x === before.x ? ` V ${p.y - Math.sign(p.y - before.y) * r}` : ` H ${p.x - Math.sign(p.x - before.x) * r}`;
      if (after) d += ` Q ${p.x} ${p.y} ${p.x + Math.sign(after.x - p.x) * r} ${p.y + Math.sign(after.y - p.y) * r}`;
    }
    return d;
  }
  function detourAroundNodes(from, to, obstacles) {
    const a = attachPoint(from, to, void 0);
    const b = attachPoint(to, from, void 0);
    const direct = orthogonalPoints(a, b);
    const blocked = direct.some((p, i) => i > 0 && obstacles.some((box) => segmentHitsBox(direct[i - 1], p, box)));
    if (from !== to && !blocked) return void 0;
    const boxes = [from, to, ...obstacles];
    const channel = R * 2;
    const xs = [...new Set(boxes.flatMap((box) => [box.x - channel, box.x + box.w / 2, box.x + box.w + channel]))].filter((x) => x >= 0).sort((x, y) => x - y);
    const ys = [...new Set(boxes.flatMap((box) => [box.y - channel, box.y + box.h / 2, box.y + box.h + channel]))].filter((y) => y >= 0).sort((x, y) => x - y);
    const gridPoint = (id) => ({ x: xs[id % xs.length], y: ys[Math.floor(id / xs.length)] });
    const exits = (box, other) => PORTS.flatMap((port) => {
      const at = attachPoint(box, other, port);
      const outside = {
        x: at.x + (port === "left" ? -channel : port === "right" ? channel : 0),
        y: at.y + (port === "top" ? -channel : port === "bottom" ? channel : 0)
      };
      if (outside.x < 0 || outside.y < 0 || boxes.some((n) => n !== box && segmentHitsBox(at, outside, n))) return [];
      return [{ at, id: ys.indexOf(outside.y) * xs.length + xs.indexOf(outside.x), horizontal: at.y === outside.y }];
    });
    const starts = exits(from, to);
    if (from === to) starts.splice(1);
    const ends = new Map(exits(to, from).filter((exit) => from !== to || exit.id !== starts[0]?.id).map((exit) => [exit.id, exit.at]));
    if (!ends.size) return void 0;
    const queue = starts.map((exit) => ({ id: exit.id, horizontal: exit.horizontal, cost: 0, start: exit.at }));
    const best = new Map(queue.map((step) => [step.id * 2 + Number(step.horizontal), step.cost]));
    const visited = /* @__PURE__ */ new Set();
    while (queue.length) {
      queue.sort((x2, y2) => y2.cost - x2.cost);
      const step = queue.pop();
      const key = step.id * 2 + Number(step.horizontal);
      if (visited.has(key)) continue;
      visited.add(key);
      const point = gridPoint(step.id);
      const end = ends.get(step.id);
      if (end) {
        const reverse = [end];
        for (let at = step; at; at = at.previous) reverse.push(gridPoint(at.id));
        reverse.push(step.start);
        const path = reverse.reverse();
        return path.filter((p, i) => {
          const before = path[i - 1], after = path[i + 1];
          return !before || !after || !(before.x === p.x && p.x === after.x || before.y === p.y && p.y === after.y);
        });
      }
      const x = step.id % xs.length;
      const y = Math.floor(step.id / xs.length);
      for (const [dx, dy] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
        const nx = x + dx, ny = y + dy;
        if (xs[nx] === void 0 || ys[ny] === void 0) continue;
        const id = ny * xs.length + nx;
        const horizontal = dx !== 0;
        const key2 = id * 2 + Number(horizontal);
        if (visited.has(key2)) continue;
        const next = gridPoint(id);
        const cost = step.cost + distance(point, next) + (horizontal === step.horizontal ? 0 : channel);
        if (cost >= (best.get(key2) ?? Infinity)) continue;
        if (boxes.some((box) => segmentHitsBox(point, next, box, R))) continue;
        best.set(key2, cost);
        queue.push({ id, horizontal, start: step.start, previous: step, cost });
      }
    }
    return void 0;
  }
  function drawDetour(points) {
    let longest = 1;
    for (let i = 2; i < points.length; i++) {
      if (distance(points[i - 1], points[i]) > distance(points[longest - 1], points[longest])) longest = i;
    }
    const a = points[longest - 1], b = points[longest];
    return { d: roundedPath(points), labelCx: (a.x + b.x) / 2, labelCy: (a.y + b.y) / 2 };
  }

  // internal/plugins/genui/vendor/diagram/blocks/diagram/layout.ts
  var COORDINATE_KINDS = [
    "architecture",
    "it-state",
    "high-level",
    "process",
    "medallion",
    "data-flow",
    "dp-integration"
  ];
  var GAP = 32;
  var NODE_W = 204;
  var NODE_H = 64;
  var ROW_NODE_W = 128;
  var MARGIN = 40;
  function isCoord(kind) {
    return COORDINATE_KINDS.includes(kind);
  }
  function columnLayout(nodes, edges) {
    const hasLabels = edges.some((e) => e.label !== void 0 && e.label.trim() !== "");
    const rowGap = hasLabels ? 56 : 36;
    return nodes.map((node, i) => ({
      node,
      box: { x: MARGIN, y: MARGIN + i * (NODE_H + rowGap), w: NODE_W, h: NODE_H }
    }));
  }
  var EDGE_LABEL_CLEARANCE = 12;
  var EDGE_LABEL_SLOT_GAP = 8;
  var LAYOUT_GRID = 4;
  function roundUpToGrid(value) {
    return Math.ceil(value / LAYOUT_GRID) * LAYOUT_GRID;
  }
  function placeRowNodes(nodes, gaps) {
    let x = MARGIN;
    return nodes.map((node, i) => {
      const placed = { node, box: { x, y: MARGIN, w: ROW_NODE_W, h: NODE_H } };
      x += ROW_NODE_W + (gaps[i] ?? 0);
      return placed;
    });
  }
  function zoneMembership(placed, zones) {
    return placed.map(({ box }) => {
      const cx = box.x + box.w / 2;
      const cy = box.y + box.h / 2;
      return zones.flatMap((zone, index) => {
        const x = zone.x ?? 0;
        const y = zone.y ?? 0;
        const w = zone.w ?? 100;
        const h = zone.h ?? 100;
        return cx >= x && cx <= x + w && cy >= y && cy <= y + h ? [index] : [];
      });
    });
  }
  function sameZoneMembership(before, after) {
    return before.length === after.length && before.every((membership, index) => {
      const candidate = after[index] ?? [];
      return membership.length === candidate.length && membership.every((zone, i) => zone === candidate[i]);
    });
  }
  function boxesOverlap(a, b) {
    return a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y;
  }
  function placeLabel(initial, obstacles, width, height) {
    const gap = 4;
    const clampX = (x) => Math.max(gap, Math.min(width - initial.w - gap, x));
    const clampY = (y) => Math.max(gap, Math.min(height - initial.h - gap, y));
    const origin = { ...initial, x: clampX(initial.x), y: clampY(initial.y) };
    const free = (box) => !obstacles.some((obstacle) => boxesOverlap(box, obstacle));
    if (free(origin)) return origin;
    const xs = /* @__PURE__ */ new Set([origin.x, ...obstacles.flatMap((b) => [clampX(b.x - initial.w - gap), clampX(b.x + b.w + gap)])]);
    const ys = /* @__PURE__ */ new Set([origin.y, ...obstacles.flatMap((b) => [clampY(b.y - initial.h - gap), clampY(b.y + b.h + gap)])]);
    let best;
    let closest = Infinity;
    for (const x of xs) {
      for (const y of ys) {
        const distance2 = (x - initial.x) ** 2 + (y - initial.y) ** 2;
        if (distance2 >= closest) continue;
        const candidate = { ...initial, x, y };
        if (!free(candidate)) continue;
        best = candidate;
        closest = distance2;
      }
    }
    return best;
  }
  function zoneTitleBox(zone) {
    const width = zone.label.length * 7 + 12;
    const x = zone.x ?? 0;
    const y = zone.y ?? 0;
    const w = zone.w ?? 100;
    return { x: x + w / 2 - width / 2, y: y + 4, w: width, h: 12 };
  }
  function isValidRowLayout(candidate, baseline, edges, labelCenters, zones) {
    if (!sameZoneMembership(zoneMembership(baseline, zones), zoneMembership(candidate, zones))) return false;
    const byId = new Map(candidate.map((item) => [item.node.id, item.box]));
    const labels = [];
    for (const [edgeIndex, edge] of edges.entries()) {
      if (edge.label === void 0) continue;
      const from = byId.get(edge.from);
      const to = byId.get(edge.to);
      if (from === void 0 || to === void 0) continue;
      const routed = routeEdge(from, to);
      const geometry = labelGeometry(routed.a, routed.b);
      const metrics = edgeLabelMetrics(edge.label);
      const managed = labelCenters.has(edgeIndex);
      const cx = labelCenters.get(edgeIndex) ?? geometry.cx;
      const box = { x: cx - metrics.boxWidth / 2, y: geometry.maskY, w: metrics.boxWidth, h: 12 };
      if (managed) {
        if (candidate.some((item) => boxesOverlap(box, item.box))) return false;
        if (zones.some((zone) => boxesOverlap(box, zoneTitleBox(zone)))) return false;
      }
      labels.push({ box, managed });
    }
    for (let i = 0; i < labels.length; i++) {
      for (let j = i + 1; j < labels.length; j++) {
        const a = labels[i];
        const b = labels[j];
        if ((a.managed || b.managed) && boxesOverlap(a.box, b.box)) return false;
      }
    }
    return true;
  }
  function rowLayout(nodes, edges, zones) {
    const baseGaps = Array.from({ length: Math.max(0, nodes.length - 1) }, () => GAP);
    const baseline = placeRowNodes(nodes, baseGaps);
    const nodeIndex = new Map(nodes.map((node, index) => [node.id, index]));
    const groups = /* @__PURE__ */ new Map();
    for (const [edgeIndex, edge] of edges.entries()) {
      if (edge.label === void 0) continue;
      const from = nodeIndex.get(edge.from);
      const to = nodeIndex.get(edge.to);
      if (from === void 0 || to === void 0 || Math.abs(from - to) !== 1) continue;
      const boundary = Math.min(from, to);
      const group = groups.get(boundary) ?? [];
      group.push({ edgeIndex, boxWidth: edgeLabelMetrics(edge.label).boxWidth });
      groups.set(boundary, group);
    }
    if (groups.size === 0) return { placed: baseline, labelCenters: /* @__PURE__ */ new Map() };
    const gaps = [...baseGaps];
    for (const [boundary, group] of groups) {
      const labelsWidth = group.reduce((sum, label) => sum + label.boxWidth, 0) + Math.max(0, group.length - 1) * EDGE_LABEL_SLOT_GAP;
      gaps[boundary] = Math.max(GAP, roundUpToGrid(labelsWidth + EDGE_LABEL_CLEARANCE));
    }
    const candidate = placeRowNodes(nodes, gaps);
    const labelCenters = /* @__PURE__ */ new Map();
    for (const [boundary, group] of groups) {
      const left = candidate[boundary].box.x + candidate[boundary].box.w;
      const gap = gaps[boundary] ?? GAP;
      const labelsWidth = group.reduce((sum, label) => sum + label.boxWidth, 0) + Math.max(0, group.length - 1) * EDGE_LABEL_SLOT_GAP;
      let cursor = left + (gap - labelsWidth) / 2;
      for (const label of group) {
        labelCenters.set(label.edgeIndex, cursor + label.boxWidth / 2);
        cursor += label.boxWidth + EDGE_LABEL_SLOT_GAP;
      }
    }
    if (!isValidRowLayout(candidate, baseline, edges, labelCenters, zones)) {
      return { placed: baseline, labelCenters: /* @__PURE__ */ new Map() };
    }
    return { placed: candidate, labelCenters };
  }
  function dynamicSpacing(edges) {
    const maxLabelW = edges.reduce((max, e) => e.label ? Math.max(max, edgeLabelMetrics(e.label).boxWidth) : max, 0);
    const colGap = maxLabelW > 0 ? roundUpToGrid(Math.max(88, maxLabelW + 28)) : 44;
    const rowGap = maxLabelW > 0 ? 64 : 40;
    return { colGap, rowGap };
  }
  function dagLayeredLayout(nodes, edges, maxPerRow = 3) {
    if (nodes.length === 0) return [];
    const byId = new Map(nodes.map((n) => [n.id, n]));
    const adj = new Map(nodes.map((n) => [n.id, []]));
    const incoming = /* @__PURE__ */ new Set();
    for (const e of edges) {
      if (!byId.has(e.from) || !byId.has(e.to) || e.from === e.to) continue;
      adj.get(e.from).push(e.to);
      incoming.add(e.to);
    }
    if (!incoming.size) return serpentineGridLayout(nodes, edges, maxPerRow);
    const roots = nodes.filter((n) => !incoming.has(n.id));
    if (nodes.length >= 4 && roots.length === 1 && [...adj.values()].every((next) => next.length <= 1)) {
      const chain = [];
      const visited = /* @__PURE__ */ new Set();
      let current = roots[0];
      while (current && !visited.has(current.id)) {
        chain.push(current);
        visited.add(current.id);
        const nextId = adj.get(current.id)?.[0];
        current = nextId === void 0 ? void 0 : byId.get(nextId);
      }
      if (chain.length === nodes.length && !current) return serpentineGridLayout(chain, edges, maxPerRow);
    }
    const state = /* @__PURE__ */ new Map();
    const dagOut = new Map(nodes.map((n) => [n.id, []]));
    const dagIn = new Map(nodes.map((n) => [n.id, []]));
    const dfs = (u) => {
      state.set(u, 1);
      for (const v of adj.get(u) ?? []) {
        const s = state.get(v) ?? 0;
        if (s === 1) continue;
        dagOut.get(u).push(v);
        dagIn.get(v).push(u);
        if (s === 0) dfs(v);
      }
      state.set(u, 2);
    };
    for (const n of nodes) {
      if ((state.get(n.id) ?? 0) === 0) dfs(n.id);
    }
    const rank = /* @__PURE__ */ new Map();
    const memoRank = (id) => {
      const cached = rank.get(id);
      if (cached !== void 0) return cached;
      const parents = dagIn.get(id) ?? [];
      const r = parents.length === 0 ? 0 : Math.max(...parents.map((p) => memoRank(p) + 1));
      rank.set(id, r);
      return r;
    };
    for (const n of nodes) memoRank(n.id);
    const maxRank = Math.max(...rank.values());
    const rawBuckets = Array.from({ length: maxRank + 1 }, () => []);
    for (const n of nodes) rawBuckets[rank.get(n.id) ?? 0].push(n);
    const colIndex = /* @__PURE__ */ new Map();
    const rows = [];
    for (const bucket of rawBuckets) {
      if (bucket.length === 0) continue;
      bucket.sort((a, b) => {
        const pa = dagIn.get(a.id) ?? [];
        const pb = dagIn.get(b.id) ?? [];
        const avgA = pa.length > 0 ? pa.reduce((s, p) => s + (colIndex.get(p) ?? 0), 0) / pa.length : Number.POSITIVE_INFINITY;
        const avgB = pb.length > 0 ? pb.reduce((s, p) => s + (colIndex.get(p) ?? 0), 0) / pb.length : Number.POSITIVE_INFINITY;
        if (avgA !== avgB) return avgA - avgB;
        return nodes.indexOf(a) - nodes.indexOf(b);
      });
      for (let start = 0; start < bucket.length; start += maxPerRow) {
        const slice = bucket.slice(start, start + maxPerRow);
        slice.forEach((n, idx) => colIndex.set(n.id, idx));
        rows.push(slice);
      }
    }
    const { colGap, rowGap } = dynamicSpacing(edges);
    const maxCols = Math.max(...rows.map((r) => r.length));
    const totalWidth = maxCols * NODE_W + Math.max(0, maxCols - 1) * colGap;
    const placedMap = /* @__PURE__ */ new Map();
    rows.forEach((rowNodes, rowIdx) => {
      const rowWidth = rowNodes.length * NODE_W + Math.max(0, rowNodes.length - 1) * colGap;
      const startX = MARGIN + Math.round((totalWidth - rowWidth) / 2);
      const y = MARGIN + rowIdx * (NODE_H + rowGap);
      rowNodes.forEach((node, colIdx) => {
        placedMap.set(node.id, {
          x: startX + colIdx * (NODE_W + colGap),
          y,
          w: NODE_W,
          h: NODE_H
        });
      });
    });
    return nodes.map((node) => ({
      node,
      box: placedMap.get(node.id) ?? { x: MARGIN, y: MARGIN, w: NODE_W, h: NODE_H }
    }));
  }
  function treeLayout(nodes, edges, parentOf) {
    const { colGap, rowGap } = dynamicSpacing(edges);
    const treeColGap = Math.min(colGap, 64);
    const byId = new Map(nodes.map((n) => [n.id, n]));
    const childrenOf = /* @__PURE__ */ new Map();
    const roots = [];
    for (const n of nodes) {
      const p = parentOf(n.id);
      if (p === void 0 || !byId.has(p)) {
        roots.push(n.id);
      } else {
        const list = childrenOf.get(p) ?? [];
        list.push(n.id);
        childrenOf.set(p, list);
      }
    }
    const placed = /* @__PURE__ */ new Map();
    const depthOf = /* @__PURE__ */ new Map();
    const measure = (id, depth) => {
      depthOf.set(id, depth);
      const kids = childrenOf.get(id) ?? [];
      if (kids.length === 0) return 1;
      return kids.reduce((sum, k) => sum + measure(k, depth + 1), 0);
    };
    const assign = (id, left2) => {
      const depth = depthOf.get(id) ?? 0;
      const kids = childrenOf.get(id) ?? [];
      const w = NODE_W;
      let cursor = left2;
      if (kids.length === 0) {
        placed.set(id, { x: left2, y: MARGIN + depth * (NODE_H + rowGap), w, h: NODE_H });
        return left2 + w + treeColGap;
      }
      for (const k of kids) cursor = assign(k, cursor);
      const first = placed.get(kids[0]);
      const last = placed.get(kids[kids.length - 1]);
      const cx = (first.x + last.x + last.w) / 2 - w / 2;
      placed.set(id, { x: Math.max(left2, cx), y: MARGIN + depth * (NODE_H + rowGap), w, h: NODE_H });
      return cursor;
    };
    let left = MARGIN;
    for (const r of roots) {
      measure(r, 0);
      left = assign(r, left);
    }
    if (placed.size !== nodes.length) return dagLayeredLayout(nodes, edges);
    return nodes.map((n) => ({ node: n, box: placed.get(n.id) }));
  }
  function serpentineGridLayout(nodes, edges, cols = 3) {
    const { colGap, rowGap } = dynamicSpacing(edges);
    return nodes.map((node, i) => {
      const row = Math.floor(i / cols);
      const posInRow = i % cols;
      const col = row % 2 === 1 ? cols - 1 - posInRow : posInRow;
      return {
        node,
        box: {
          x: MARGIN + col * (NODE_W + colGap),
          y: MARGIN + row * (NODE_H + rowGap),
          w: NODE_W,
          h: NODE_H
        }
      };
    });
  }
  function resolveLayout(diagram, parentOf) {
    const nodes = diagram.nodes.slice(0, GENUI_LIMITS.maxDiagramNodes);
    const edges = (diagram.edges ?? []).slice(0, GENUI_LIMITS.maxDiagramEdges);
    const zones = (diagram.zones ?? []).slice(0, GENUI_LIMITS.maxDiagramZones);
    let placed;
    let edgeLabelCenters = /* @__PURE__ */ new Map();
    const hasGeometry = nodes.some((n) => n.x !== void 0 || n.y !== void 0 || n.w !== void 0 || n.h !== void 0);
    if (isCoord(diagram.kind) && (hasGeometry || zones.length)) {
      placed = nodes.map((node, i) => ({
        node,
        box: {
          x: node.x ?? MARGIN + i % 3 * (ROW_NODE_W + GAP),
          y: node.y ?? MARGIN + Math.floor(i / 3) * (NODE_H + GAP),
          w: node.w ?? ROW_NODE_W,
          h: node.h ?? NODE_H
        }
      }));
    } else if (diagram.kind === "tree" || diagram.kind === "org-chart" || diagram.kind === "nested") {
      placed = treeLayout(nodes, edges, parentOf ?? (() => void 0));
    } else if (diagram.kind === "sequence" || diagram.kind === "flowchart") {
      const hasBranch = new Set(edges.map((e) => e.from)).size < edges.length;
      placed = diagram.kind === "flowchart" && hasBranch ? dagLayeredLayout(nodes, edges) : columnLayout(nodes, edges);
    } else if (diagram.kind === "timeline" || diagram.kind === "line" || diagram.kind === "scatter" || diagram.kind === "bar") {
      const row = rowLayout(nodes, edges, zones);
      placed = row.placed;
      edgeLabelCenters = row.labelCenters;
    } else {
      placed = dagLayeredLayout(nodes, edges, nodes.length <= 4 ? 2 : 3);
    }
    let width = 0;
    let height = 0;
    for (const l of placed) {
      width = Math.max(width, l.box.x + l.box.w);
      height = Math.max(height, l.box.y + l.box.h);
    }
    for (const z of zones) {
      width = Math.max(width, (z.x ?? 0) + (z.w ?? 100));
      height = Math.max(height, (z.y ?? 0) + (z.h ?? 100));
    }
    const byId = new Map(placed.map((l) => [l.node.id, l.box]));
    const edgesOut = edges.map((edge, index) => {
      const result = { edge, fromId: edge.from, toId: edge.to, labelCx: edgeLabelCenters.get(index) };
      const from = byId.get(edge.from);
      const to = byId.get(edge.to);
      if (!from || !to) return result;
      const obstacles = placed.filter((n) => n.box !== from && n.box !== to).map((n) => n.box);
      const points = detourAroundNodes(from, to, obstacles);
      let cx;
      let maskY;
      if (points) {
        const detour = drawDetour(points);
        result.path = detour.d;
        cx = detour.labelCx;
        maskY = detour.labelCy - 6;
        width = Math.max(width, ...points.map((p) => p.x));
        height = Math.max(height, ...points.map((p) => p.y));
      } else {
        const route = routeEdge(from, to);
        result.path = route.d;
        const label = labelGeometry(route.a, route.b);
        cx = result.labelCx ?? label.cx;
        maskY = label.maskY;
      }
      if (edge.label?.trim()) {
        const w = edgeLabelMetrics(edge.label).boxWidth;
        result.labelBox = { x: cx - w / 2, y: maskY, w, h: 12 };
        width = Math.max(width, w);
      }
      return result;
    });
    width = Math.max(260, roundUpToGrid(width + MARGIN));
    height = Math.max(88, roundUpToGrid(height + MARGIN));
    const occupied = [...placed.map((n) => n.box), ...zones.map(zoneTitleBox)];
    for (const e of edgesOut) {
      if (!e.labelBox) continue;
      const box = placeLabel(e.labelBox, occupied, width, height) ?? { ...e.labelBox, x: Math.max(4, Math.min(width - e.labelBox.w - 4, e.labelBox.x)), y: height + 4 };
      e.labelBox = box;
      height = Math.max(height, box.y + box.h + 4);
      occupied.push(box);
    }
    return { nodes: placed, edges: edgesOut, width, height };
  }

  // tools/genui-diagram/entry.ts
  function resolveJSON(input, positions = "{}") {
    let diagram = JSON.parse(input);
    const moved = JSON.parse(positions);
    if (Object.keys(moved).length) {
      const initial = resolve(diagram);
      diagram = { ...diagram, kind: "architecture", nodes: initial.nodes.map(({ node, box }) => ({
        ...node,
        ...box,
        ...moved[node.id] ?? {}
      })) };
    }
    const layout = resolve(diagram);
    return JSON.stringify({ ...layout, nodes: layout.nodes.map((item) => ({ ...item, text: {
      name: wrapNodeText(item.node.label, item.box.w - 12, 12, 2),
      sub: item.node.sub ? wrapNodeText(item.node.sub, item.box.w - 12, 9, 1)[0] : void 0,
      tag: item.node.tag ? wrapNodeText(item.node.tag, item.box.w - 18, 7, 1)[0] : void 0
    } })) });
  }
  function resolve(diagram) {
    const parents = /* @__PURE__ */ new Map();
    for (const edge of diagram.edges ?? []) if (!parents.has(edge.to)) parents.set(edge.to, edge.from);
    return resolveLayout(diagram, (id) => parents.get(id));
  }
  return __toCommonJS(entry_exports);
})();
