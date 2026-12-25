import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { prepareForkReader } from "./native_compat.mjs";
import { officialModule } from "./native_profile.mjs";

const root = process.env.DSH_MYGO_RUNTIME_ROOT;

test("v4 forks preserve inherited delivery ownership and validate the new tail", { skip: !root }, async () => {
  const path = new URL(officialModule(root, "dsh-session-format-v3-to-v4"));
  const original = readFileSync(path);
  await prepareForkReader(root);
  const { restoreReleasedV4Artifact } = await import(path);
  const delivery = "session-log-deepseek/delivery-accepted";
  const known = new Set([delivery, "session/end-seed"]);
  const event = (seq, sessionId) => ({
    seq, type: delivery, data: { sessionId, throughSeq: seq - 1, sessionFormatVersion: 4 },
  });
  const artifact = {
    header: { version: 4, id: "child", isSeeded: true, createdAt: 1, delegationDepth: 0 },
    inheritedEventCount: 2,
    events: [
      { type: "ignored", seq: 0, ignorable: true },
      event(1, "source"),
      { seq: 2, type: "session/end-seed", data: { inherited: true } },
      event(3, "child"),
    ],
  };
  const restore = () => restoreReleasedV4Artifact(artifact, known);
  assert.equal(restore().events[1].data.sessionId, "source");
  artifact.events[3] = event(3, "source");
  assert.throws(restore, /wrong Session/);
  artifact.events[3] = event(3, "child");
  artifact.inheritedEventCount = 3;
  assert.throws(restore, /end-seed/);
  artifact.inheritedEventCount = 2;
  artifact.events[1].data.throughSeq = 1;
  assert.throws(restore, /throughSeq/);
  assert.deepEqual(readFileSync(path), original);
});
