import assert from "node:assert/strict";
import test from "node:test";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { createNativeLiveShareAuth } from "./native_liveshare_auth.mjs";
import * as Viewer from "./native_liveshare_viewer.mjs";
import { officialModule, installedPackageDir } from "./native_profile.mjs";

const runtime = process.env.DSH_MYGO_RUNTIME_ROOT;

async function fixture(t, existingServer = false) {
  const [{ Context }, Connection, { default: WebServer }] = await Promise.all([
    import(officialModule(runtime, "cordis")), import(officialModule(runtime, "dsh-client-connection")),
    import(officialModule(runtime, "dsh-host-webserver")),
  ]);
  const root = new Context();
  t.after(() => root.fiber.dispose());
  let stored;
  root.provide("credentials", { async modifyRecord(_key, change) { stored = await change(stored) ?? stored; return stored; } });
  root.provide("clientModules", {});
  root.provide("typertGateway", { async invoke({ namespace, method }) {
    assert.equal(namespace, "liveshareShares"); assert.equal(method, "relay");
    return { effective: "https://relay.example.test" };
  } });
  const connectionFiber = root.plugin(Connection);
  await connectionFiber.await();
  assert.ok(root.get("connection"), `official connection is not active (state ${connectionFiber.state})`);
  if (existingServer) await root.plugin(WebServer, { host: "127.0.0.1", port: 0 }).await();
  const previous = root.get("webServer");
  const viewer = root.plugin(Viewer, { runtimeRoot: runtime });
  await viewer.await();
  const server = root.get("webServer");
  assert.ok(server, "the optional viewer must activate the official server");
  return { root, server, viewer, previous };
}

test("optional LiveShare viewer serves the installed frontend for admitted peers and keeps an existing server", { skip: !runtime, timeout: 20_000 }, async t => {
  for (const existing of [false, true]) {
    t.diagnostic(`viewer resources: existingServer=${existing}`);
    const f = await fixture(t, existing);
    if (existing) assert.equal(f.server.getOrigin(), f.previous.getOrigin());
    assert.match(f.server.getOrigin(), /^http:\/\/127\.0\.0\.1:\d+$/);
    const peer = f.root.connection.createPeer({ principal: { kind: "liveshare-viewer", shareId: "fixture" } });
    const response = await f.server.readResource(new Request("http://viewer.invalid/"), peer);
    assert.equal(response.status, 200);
    const html = await response.text();
    assert.match(html, /__DSH_CONNECTION_RECOVERY__/);
    assert.match(html, /<base href="\.\/">/);
    const original = await readFile(join(installedPackageDir(runtime, "@deepseek-ai/dsh-web-frontend"), "dist", "index.html"), "utf8");
    const asset = original.match(/(?:src|href)="((?:\.\/|\/)assets\/[^"?]+\.js)"/)?.[1];
    assert.ok(asset, "the installed frontend must contain its actual entry script");
    const script = await f.server.readResource(new Request(new URL(asset, "http://viewer.invalid")), peer);
    assert.equal(script.status, 200);
    assert.match(script.headers.get("content-type"), /javascript/);
    assert.ok((await script.text()).length > 100);
    const anonymous = await fetch(f.server.getOrigin());
    assert.equal(anonymous.status, 401);
    await anonymous.body?.cancel();
    await peer.dispose();
    await f.viewer.dispose();
    if (existing) assert.equal(f.root.get("webServer").getOrigin(), f.previous.getOrigin());
    else assert.equal(f.root.get("webServer"), undefined);
  }
});

test("owner authorization exchanges an official launch token, uses root API routes and releases its pages", { skip: !runtime, timeout: 20_000 }, async t => {
  const f = await fixture(t);
  const auth = createNativeLiveShareAuth(f.root, { peer: f.root.connection.browserPeer, runtimeRoot: runtime });
  t.after(() => auth.dispose());
  const opened = await auth.open();
  const target = new URL(opened.url);
  assert.equal(target.pathname, "/mygo-liveshare-auth/");
  assert.ok(target.searchParams.size > 0);
  const refused = await fetch(new URL(target.pathname, target.origin));
  assert.equal(refused.status, 401);
  await refused.body?.cancel();
  const exchange = await fetch(target, { redirect: "manual" });
  assert.equal(exchange.status, 303, "the real official BrowserAuth must accept the launch token on the owned index entry");
  assert.equal(exchange.headers.get("location"), "./");
  const cookie = exchange.headers.get("set-cookie").split(";")[0];
  const clean = new URL(target.pathname, target.origin);
  const page = await fetch(clean, { headers: { cookie } });
  assert.equal(page.status, 200);
  assert.equal(page.headers.get("cache-control"), "no-store");
  assert.match(page.headers.get("content-security-policy"), /frame-ancestors 'none'/);
  const html = await page.text();
  assert.equal(html.includes(target.searchParams.values().next().value), false);
  const moduleResponse = await fetch(new URL("owner-login.ts", clean), { headers: { cookie } });
  assert.equal(moduleResponse.status, 200);
  const moduleText = await moduleResponse.text();
  assert.ok(!moduleText.includes("export interface"));
  assert.match(moduleText, /hostOwnerLogin/);
  let routeCalls = 0;
  f.root.connection.fetch.register({ path: "/api/liveshare.ownerLoginStart", methods: ["POST"], requestBody: "buffered", async fetch() {
    routeCalls++;
    return Response.json({ authorizeUrl: "https://relay.example.test/login", messageOrigin: "https://relay.example.test", state: "fixture-state" });
  } });
  // Execute the page's actual inline module with the installed official host
  // helper. Only DOM/popup presentation is replaced; the HTTP registry and
  // cookie admission remain the real official implementations.
  const identities = await readFile(join(installedPackageDir(runtime, "@deepseek-ai/dsh-experimental-liveshare"), "src", "client", "owner-identity.ts"), "utf8");
  const routes = await readFile(join(installedPackageDir(runtime, "@deepseek-ai/dsh-experimental-liveshare"), "src", "client", "owner-routes.ts"), "utf8");
  const { stripTypeScriptTypes } = await import("node:module");
  const dataURL = text => "data:text/javascript;base64," + Buffer.from(text).toString("base64");
  const helper = await import(dataURL(moduleText.replace("'./owner-identity.ts'", JSON.stringify(dataURL(stripTypeScriptTypes(identities))))
    .replace("'./owner-routes.ts'", JSON.stringify(dataURL(stripTypeScriptTypes(routes))))));
  const button = {}, status = {}, relay = {};
  let captured;
  const inline = html.match(/<script[^>]+type="module">([\s\S]*?)<\/script>/)[1].replace(/^import[^\n]+\n/m, "");
  Function("hostOwnerLogin", "beginOwnerLogin", "fetch", "location", "document", "window", inline)(helper.hostOwnerLogin,
    ({ host }) => { captured = host; return { cancel() {} }; },
    (url, init) => fetch(url, { ...init, headers: { ...init?.headers, cookie, origin: target.origin } }),
    { origin: target.origin }, { querySelector: selector => ({ "#login": button, "#status": status, "#relay": relay })[selector] }, { addEventListener() {} });
  button.onclick();
  assert.equal((await captured.start()).ok, true);
  assert.equal(routeCalls, 1, "the page must call /api, not its directory-relative nonexistent route");
  await auth.dispose();
  const removed = await fetch(clean, { headers: { cookie } });
  assert.equal(removed.status, 404);
  await removed.body?.cancel();
  await assert.rejects(auth.open(), /closed/);
});
