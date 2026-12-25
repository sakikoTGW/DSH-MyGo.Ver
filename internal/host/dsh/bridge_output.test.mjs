import { test } from "node:test";
import assert from "node:assert/strict";
import { PassThrough } from "node:stream";
import { createBridgeOutput } from "./bridge_output.mjs";

async function roundTrip(values, fragmentChars) {
  const pipe = new PassThrough();
  const chunks = [];
  pipe.on("data", (chunk) => chunks.push(chunk));
  const emit = createBridgeOutput(pipe, { fragmentChars });
  await Promise.all(values.map((value) => emit(value)));
  pipe.end();
  const lines = Buffer.concat(chunks).toString("utf8").trimEnd().split("\n");
  const restored = [];
  let pending;
  for (const line of lines) {
    const frame = JSON.parse(line);
    if (frame.kind !== "multipart") {
      assert.equal(pending, undefined);
      restored.push(frame);
      continue;
    }
    pending ??= { id: frame.id, index: 0, data: "" };
    assert.equal(frame.id, pending.id);
    assert.equal(frame.index, pending.index++);
    pending.data += frame.data;
    if (frame.last) {
      restored.push(JSON.parse(pending.data));
      pending = undefined;
    }
  }
  assert.equal(pending, undefined);
  return { restored, lines };
}

test("small bridge responses retain the existing wire shape", async () => {
  const values = [{ kind: "ready" }, { kind: "response", id: "1", ok: true, value: { id: "s" } }];
  const result = await roundTrip(values, 256 * 1024);
  assert.deepEqual(result.restored, values);
  assert.deepEqual(result.lines, values.map((value) => JSON.stringify(value)));
});

test("large history and concurrent event keep order and every character", async () => {
  const history = { kind: "response", id: "open", ok: true, value: { messages: Array.from({ length: 32 }, (_, index) => ({ id: index, text: "历史😀\n\"\\".repeat(1024) })) } };
  const values = [history, { kind: "event", event: { type: "snapshot", text: "尾部🌏" } }, { kind: "response", id: "list", value: [] }];
  const { restored, lines } = await roundTrip(values, 257);
  assert.deepEqual(restored, values);
  assert.ok(lines.length > 100);
  assert.ok(lines.every((line) => Buffer.byteLength(line) < 4096));
});

test("every surrogate boundary round trips", async () => {
  const values = [{ text: "😀🌏🐳🚀".repeat(15) }];
  for (let size = 2; size < 20; size++) assert.deepEqual((await roundTrip(values, size)).restored, values);
});

test("binary response values use canonical bytes and out-of-band paths, including multipart", async () => {
  const backing = Uint8Array.of(99, 0, 127, 255, 98);
  const value = {
    data: backing.subarray(1, 4),
    pages: [{ image: Buffer.from([3, 2, 1]) }, { image: new Uint8Array() }],
    ordinary: "AH//",
    marker: { type: "Uint8Array", encoding: "base64", data: "AQ==" },
  };
  for (const fragmentChars of [256 * 1024, 17]) {
    const { restored, lines } = await roundTrip([{ kind: "response", id: "bytes", ok: true, value }], fragmentChars);
    assert.deepEqual(restored, [{
      kind: "response", id: "bytes", ok: true,
      value: { data: "AH//", pages: [{ image: "AwIB" }, { image: "" }], ordinary: "AH//", marker: value.marker },
      binary: [
        { path: ["value", "data"], type: "Uint8Array", encoding: "base64", byteLength: 3 },
        { path: ["value", "pages", "0", "image"], type: "Uint8Array", encoding: "base64", byteLength: 3 },
        { path: ["value", "pages", "1", "image"], type: "Uint8Array", encoding: "base64", byteLength: 0 },
      ],
    }]);
    assert.equal(lines.length > 1, fragmentChars === 17);
  }
  assert.deepEqual([...backing], [99, 0, 127, 255, 98]);
});

test("top-level binary results remain distinct from ordinary base64 and marker-shaped values", async () => {
  const messages = [
    { kind: "response", value: Uint8Array.of(0, 255) },
    { kind: "response", value: "AP8=" },
    { kind: "response", value: { binary: [{ path: ["value"], type: "Uint8Array" }], data: "AP8=" } },
  ];
  const { restored } = await roundTrip(messages, 256 * 1024);
  assert.deepEqual(restored[0], { kind: "response", value: "AP8=", binary: [{ path: ["value"], type: "Uint8Array", encoding: "base64", byteLength: 2 }] });
  assert.deepEqual(restored.slice(1), messages.slice(1));
});

test("binary and undefined envelope metadata collisions fail explicitly", async () => {
  for (const message of [
    { kind: "response", value: Uint8Array.of(1), binary: [] },
    { kind: "response", value: undefined, undefined: [] },
  ]) {
    // A failed output retains its rejection, so exercise each field on a fresh pipe.
    const emit = createBridgeOutput(new PassThrough());
    await assert.rejects(emit(message), {
      name: "TypeError",
      message: "Bridge messages must not supply reserved typed metadata",
    });
  }
});

test("failed output rejects rather than silently losing a response", async () => {
  const pipe = new PassThrough();
  pipe.on("error", () => {});
  const emit = createBridgeOutput(pipe);
  pipe.destroy();
  await assert.rejects(emit({ kind: "response", id: "lost" }));
  await assert.rejects(emit({ kind: "response", id: "also-lost" }));
});
