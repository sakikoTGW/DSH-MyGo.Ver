import test from "node:test";
import assert from "node:assert/strict";
import { officialModule } from "./native_profile.mjs";
import { createAdministration } from "./administration.mjs";

const runtimeRoot = process.env.DSH_MYGO_RUNTIME_ROOT;

test("web registry changes reach the desktop and listProviders preserves both description forms", {
  skip: !runtimeRoot, timeout: 10_000,
}, async t => {
  // Only in-memory services. No profile, login, connection, or actual search.
  const load = name => import(officialModule(runtimeRoot, name));
  const { Context } = await load("cordis");
  const root = new Context();
  let admin;
  t.after(async () => {
    try { await admin?.close(); }
    finally { await root.fiber.dispose(); }
  });
  for (const name of ["dsh-typert-registry", "dsh-api-remote-access", "dsh-api-gateway", "dsh-web"]) {
    await root.plugin((await load(name)).default, {});
  }
  const { TYPERT } = await import(officialModule(runtimeRoot, "dsh-web", "lib/typert.host.js"));
  root.typert.register(TYPERT);
  const events = [];
  admin = await createAdministration(root, {
    runtimeRoot, administration: false, managed: false,
    emitEvent: event => events.push(event),
  });
  const list = () => admin.call("remote", "invoke", [{ namespace: "web", method: "listProviders", args: [] }]);
  assert.deepEqual(await list(), { search: [], fetch: [] });
  const search = { id: "sample-search", title: "Sample", description: "Plain text" };
  const fetch = { id: "sample-fetch", description: { en: "Localized text", zh: "本地化描述" } };
  const remove = root.web.registerSearchProvider({ ...search, available: () => false });
  root.web.registerFetchProvider({ ...fetch, available: () => true });
  assert.deepEqual(await list(), { search: [search], fetch: [fetch] });
  remove();
  assert.deepEqual(await list(), { search: [], fetch: [fetch] });
  assert.deepEqual(events, Array.from({ length: 3 }, () => ({ type: "web/providers-changed" })));
});
