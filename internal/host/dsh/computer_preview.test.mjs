import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";

const source = readFileSync(new URL("./bridge.mjs", import.meta.url), "utf8");
const setup = source.slice(source.indexOf("function watchComputerUse(ctx) {"), source.indexOf("function installInteractions() {"));

test("the preview requires Windows, a live turn, consent and native validation", async () => {
  const events = [], listeners = {}, disposers = [];
  const session = {};
  let blocked = false, turn = 0, changed;
  const ctx = {
    inject: (deps, install) => {
      assert.ok(deps.includes("cuaEnabled"));
      install(ctx);
    },
    on: (key, fn) => { listeners[key] = fn; },
    effect: (fn) => disposers.push(fn()),
    agents: { get: () => ({ session }), turnBoundaryOf: () => ({ openTurnStartSeq: turn }) },
    cuaPreviewPreference: {
      blocked: { get: () => blocked },
      register: () => () => {},
      onChange: (fn) => { changed = fn; return () => {}; },
    },
  };
  const start = platform => runInNewContext(setup + ";watchComputerUse", {process:{platform},emitEvent:e=>events.push(e)})(ctx);
  start("linux");
  assert.deepEqual(Object.keys(listeners),[]);
  start("win32");
  const submit = listeners["cua/operation-submit"], prepare = listeners["cua/operation-prepare"];
  const request = {sessionId:"chat",method:"typeText",target:{windowId:"123",appId:"app",appName:"Paint"},finished:Promise.resolve()};
  const ready = {sessionId:"chat",method:"typeText",windowId:"123",input:{text:"private input"}};
  prepare(ready);
  submit({...request,target:{windowId:"123"}});
  prepare(ready);
  submit(request);
  prepare({...ready,sessionId:"other"});
  prepare({...ready,windowId:"124"});
  await Promise.resolve();
  prepare(ready);
  turn=null;
  submit(request);
  turn=0;
  prepare(ready);
  submit(request);
  turn=1;
  prepare(ready);
  await Promise.resolve();
  assert.equal(events.length,0);
  submit(request);
  prepare(ready);
  prepare(ready);
  assert.deepEqual(JSON.parse(JSON.stringify(events)),[{type:"native/cua-preview",sessionId:"chat",status:"show",windowId:"123",text:"Paint"}]);
  submit(request);
  blocked=true;
  changed();
  prepare(ready);
  submit(request);
  blocked=false;
  prepare(ready);
  assert.equal(events.length,2);
  assert.equal(events.at(-1).status,"clear");
  submit(request);
  listeners["agent/disposed"]({agent:{id:"chat"}});
  prepare(ready);
  assert.equal(events.length,3);
  assert.equal(events.at(-1).sessionId,"chat");
  assert.equal(events.at(-1).status,"clear");
  for(const dispose of disposers) dispose();
  assert.equal(events.length,4);
  assert.equal(events.at(-1).status,"clear");
});
