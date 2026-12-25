import assert from "node:assert/strict";
import test from "node:test";
import { summarize } from "./observe.mjs";

const alpha = "file:///runtime/node_modules/@deepseek-ai/alpha/index.js";
const beta = "file:///runtime/node_modules/@deepseek-ai/beta/index.js";
const shared = "file:///runtime/node_modules/shared/index.js";
const nested = String.raw`C:\runtime\node_modules\@deepseek-ai\alpha\node_modules\@helper\codec\index.js`;
const cpuNode = (id, url, hitCount, children = [], functionName = "") =>
  ({ id, callFrame: { url, functionName }, hitCount, children });
const heapNode = (url, selfSize, children = []) => ({ callFrame: { url }, selfSize, children });

test("builtins inherit their nearest caller and package totals conserve all samples", () => {
  const adapter = "file:///app/bridge.mjs";
  const nodes = [
    cpuNode(1, "", 0, [2, 3]),
    cpuNode(2, "node:internal/timers", 1),
    cpuNode(3, adapter, 2, [4]),
    cpuNode(4, alpha, 3, [5]),
    cpuNode(5, "node:fs", 4, [6]),
    cpuNode(6, "node:internal/fs/utils", 5),
  ];
  const head = heapNode("", 0, [
    heapNode("node:buffer", 64),
    heapNode(adapter, 128, [heapNode(alpha, 256, [heapNode("node:fs", 512)])]),
  ]);
  const { packages } = summarize({ nodes }, { head });
  assert.deepEqual(packages, [
    { name: "@deepseek-ai/alpha", ticks: 12, bytes: 768 },
    { name: "(adapter)", ticks: 2, bytes: 128 },
    { name: "(unattributed)", ticks: 1, bytes: 64 },
  ]);
  assert.equal(packages.reduce((n, p) => n + p.ticks, 0), 15);
  assert.equal(packages.reduce((n, p) => n + p.bytes, 0), 960);
});

test("shared dependencies aggregate across callers and nested packages own their samples", () => {
  const nodes = [
    cpuNode(1, "", 0, [2, 3]),
    cpuNode(2, alpha, 1, [4, 5]),
    cpuNode(3, beta, 2, [6]),
    cpuNode(4, shared, 3),
    cpuNode(5, nested, 4),
    cpuNode(6, shared, 5, [7]),
    cpuNode(7, "node:crypto", 6),
  ];
  const head = heapNode("", 0, [
    heapNode(alpha, 0, [heapNode(shared, 32), heapNode(nested, 64)]),
    heapNode(beta, 0, [heapNode(shared, 128)]),
  ]);
  assert.deepEqual(summarize({ nodes }, { head }).packages, [
    { name: "shared", ticks: 14, bytes: 160 },
    { name: "@helper/codec", ticks: 4, bytes: 64 },
    { name: "@deepseek-ai/beta", ticks: 2, bytes: 0 },
    { name: "@deepseek-ai/alpha", ticks: 1, bytes: 0 },
  ]);
});

test("inclusive CPU counts a recursive package/function only once per sample", () => {
  const nodes = [
    cpuNode(1, "", 0, [2, 6]),
    cpuNode(2, alpha, 1, [3], "walk"),
    cpuNode(3, alpha, 2, [4], "visit"),
    cpuNode(4, alpha, 3, [5], "walk"),
    cpuNode(5, shared, 4, [], "parse"),
    cpuNode(6, beta, 5, [], "walk"),
  ];
  const { inclusive } = summarize({ nodes }, { head: heapNode(alpha, 2048) });
  assert.deepEqual(inclusive, {
    "@deepseek-ai/alpha/walk": 10,
    "@deepseek-ai/alpha/visit": 9,
    "@deepseek-ai/beta/walk": 5,
  });
});
