import assert from "node:assert/strict";
import test from "node:test";
import { officialModule } from "./native_profile.mjs";
import { pocketMix } from "./pocket_mix.mjs";

const prompt = "保留最后一首，开头再加一首适合雨天的歌";
const request = {
  prompt,
  args: ["offline", "test-model", [
    { title: "One", artist: "A", path: "C:\\secret.mp3", id: "local:private" },
    { title: "Two", artist: "B", url: "https://invalid.test/token", source: "account" },
  ], [1]],
};
const block = text => ({ type: "block-end", index: 0, block: { type: "text", text } });
const finish = { type: "finish", reason: { kind: "stop" } };

function assertInput(options) {
  assert.equal(options.sessionId, undefined);
  assert.equal(options.tools, undefined);
  assert.equal(options.provider, "offline");
  assert.equal(options.model, "test-model");
  assert.equal(options.messages.length, 1);
  assert.equal(options.messages[0].role, "user");
  assert.deepEqual(JSON.parse(options.messages[0].content[0].text), {
    request: prompt, current: [1],
    tracks: [{ number: 1, title: "One", artist: "A" }, { number: 2, title: "Two", artist: "B" }],
  });
}

test("one-shot Pocket mix sends only the numbered catalog, queue and listener request", async () => {
  const { signal } = new AbortController();
  const llm = { async *stream(options) {
    assertInput(options);
    assert.equal(options.signal, signal);
    yield { type: "block-end", block: { type: "reasoning", text: "private" } };
    yield { type: "text-delta", text: "[2," };
    yield block("[2,1]");
    yield finish;
  } };
  assert.deepEqual(await pocketMix({ llm }, request, signal), [2, 1]);
});

test("no partial, invalid or tool-bearing mixes survive", async () => {
  const { signal } = new AbortController();
  for (const chunks of [
    [block("[1]")], [block("[1]"), { type: "finish", reason: { kind: "error" } }],
    [block("[1]"), finish, block("[2]")], [{ type: "block-end", block: { type: "tool-call" } }, finish],
    ...["[1,1]", "[0]", "[3]", "[1.1]", '["2"]', '{"queue":[2]}', "not JSON"].map(s => [block(s), finish]),
  ]) {
    await assert.rejects(pocketMix({ llm: { stream: () => chunks } }, request, signal));
  }
  const control = new AbortController();
  const llm = { async *stream() { yield block("[1]"); control.abort(); yield finish; } };
  await assert.rejects(pocketMix({ llm }, request, control.signal), { name: "AbortError" });
});

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;
test("installed DSH LLM service dispatches to a local test adapter without a session", { skip: !runtime }, async t => {
  const { Context } = await import(officialModule(runtime, "cordis"));
  const { LlmRuntime, LlmAdapter } = await import(officialModule(runtime, "dsh-llm"));
  const root = new Context();
  t.after(() => root.fiber.dispose());
  await root.plugin(LlmRuntime);
  let call;
  class Offline extends LlmAdapter {
    async *stream(options) {
      call = options;
      yield block("[2,1]");
      yield finish;
    }
  }
  root.llm.registerAdapter(["offline"], new Offline());
  const result = await pocketMix(root, request, new AbortController().signal);
  assertInput(call);
  assert.deepEqual(result, [2, 1]);
});
