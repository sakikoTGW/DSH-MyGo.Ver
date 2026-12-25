/** External owner authorization page, using the installed official login flow. */
import { randomBytes } from "node:crypto";
import { readFile } from "node:fs/promises";
import * as nodeModule from "node:module";
import { join } from "node:path";
import { installedPackageDir } from "./native_profile.mjs";

const PREFIX = "/mygo-liveshare-auth/";
const MODULES = ["owner-login.ts", "owner-identity.ts", "owner-routes.ts"];
const code = (value) => JSON.stringify(value).replaceAll("<", "\\u003c");

function authDocument(relay) {
  const nonce = randomBytes(24).toString("base64");
  const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>LiveShare 认证</title><style nonce="${nonce}">:root{color-scheme:dark;font-family:system-ui,sans-serif;background:#191a1d;color:#eee}body{max-width:32rem;margin:12vh auto;padding:24px;line-height:1.7}h1{font-size:24px;margin:0 0 16px}p{color:#bfc0c5;overflow-wrap:anywhere}button{font:inherit;padding:10px 20px;border:1px solid #70757d;border-radius:10px;background:#30343a;color:#fff;cursor:pointer}button:focus-visible{outline:3px solid #8faeff;outline-offset:3px}button:disabled{opacity:.6;cursor:default}#status{min-height:3em}</style></head><body><h1>认证 LiveShare 中继</h1><p>登录后返回 MyGo，刷新共享身份即可继续。</p><p id="relay"></p><button id="login" type="button">继续登录</button><p id="status" role="status" aria-live="polite"></p><script nonce="${nonce}" type="module">
import { hostOwnerLogin, beginOwnerLogin } from './owner-login.ts';
const relay = ${code(relay)};
const ownerHost = hostOwnerLogin(relay, (path, init) => fetch(new URL('/' + path, location.origin), init));
const button = document.querySelector('#login'), status = document.querySelector('#status');
document.querySelector('#relay').textContent = relay;
let attempt;
const phases = {opening:'正在打开登录窗口…',waiting:'请在登录窗口完成认证。',verifying:'正在向中继核验身份…',verified:'认证完成。可以关闭此页，返回 MyGo 刷新身份。'};
const reasons = {blocked:'浏览器阻止了弹窗，请允许此页弹窗后重试。',cancelled:'登录已取消，可以重试。',expired:'登录已过期，请重新登录。',mismatch:'中继配置已更改，请返回 MyGo 刷新后重试。',replayed:'此登录结果已使用，请重新登录。',unavailable:'无法连接中继，请检查中继地址后重试。',failed:'认证未完成，请重试。'};
button.onclick = () => {
  attempt?.cancel(); button.disabled = true;
  attempt = beginOwnerLogin({host:ownerHost,page:window,report(phase,failure){
    status.textContent = phase === 'failed' ? (reasons[failure] || reasons.failed) : phases[phase];
    button.disabled = phase !== 'failed' && phase !== 'verified';
    if (phase === 'verified') button.textContent = '重新认证';
  }});
};
window.addEventListener('pagehide',()=>attempt?.cancel(),{once:true});
</script></body></html>`;
  return { html, nonce };
}

export function createNativeLiveShareAuth(root, { peer, runtimeRoot, signal }) {
  const releases = [];
  let registration;
  let closed = signal?.aborted === true;
  async function register(server, connection) {
    if (typeof nodeModule.stripTypeScriptTypes !== "function") throw new Error("This Node runtime cannot load the official LiveShare authorization module");
    const directory = join(installedPackageDir(runtimeRoot, "@deepseek-ai/dsh-experimental-liveshare"), "src", "client");
    const modules = new Map(await Promise.all(MODULES.map(async (name) => [name, nodeModule.stripTypeScriptTypes(await readFile(join(directory, name), "utf8"), { sourceUrl: name })])));
    if (closed) throw new Error("The LiveShare authorization page is closed");
    for (const name of ["", ...MODULES]) {
      releases.push(server.register({ kind: "exact", path: PREFIX + name, handler: async (request, response) => {
        if (request.method !== "GET" && request.method !== "HEAD") { response.writeHead(405, { allow: "GET, HEAD" }); response.end(); return; }
        // The official one-use launch token establishes the ordinary Host
        // browser session. Unauthenticated requests never receive the page.
        // This exact route is an additional index entry. Project only its
        // index path to the official root exchange; keep method, authority,
        // token query and cookies intact. The official relative redirect then
        // stays in this authorization directory, with the token removed.
        const indexRequest = name === "" ? {
          method: request.method, headers: request.headers,
          url: request.url.replace(PREFIX, "/"),
        } : request;
        if (!connection.authorizeIndex(indexRequest, response)) return;
        if (name !== "") {
          response.writeHead(200, { "content-type": "text/javascript; charset=utf-8", "cache-control": "no-store", "x-content-type-options": "nosniff" });
          response.end(request.method === "HEAD" ? undefined : modules.get(name));
          return;
        }
        const value = await root.typertGateway.invoke({ namespace: "liveshareShares", method: "relay", args: {}, peer, signal });
        if (!value?.effective) { response.writeHead(409, { "content-type": "text/plain; charset=utf-8", "cache-control": "no-store" }); response.end("请先在 MyGo 保存 LiveShare 中继地址。"); return; }
        const { html, nonce } = authDocument(value.effective);
        response.writeHead(200, {
          "content-type": "text/html; charset=utf-8", "cache-control": "no-store", "referrer-policy": "no-referrer", "x-content-type-options": "nosniff",
          "content-security-policy": `default-src 'none'; script-src 'self' 'nonce-${nonce}'; style-src 'nonce-${nonce}'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'`,
        });
        response.end(request.method === "HEAD" ? undefined : html);
      } }));
    }
  }
  const dispose = () => { closed = true; for (const release of releases.splice(0).reverse()) release(); };
  signal?.addEventListener("abort", dispose, { once: true });
  return {
    async open() {
      if (closed) throw new Error("The LiveShare authorization page is closed");
      const server = root.get("webServer"), connection = root.get("connection");
      if (!server || !connection) throw new Error("Enable LiveShare viewer resources and restart the Host before signing in");
      registration ??= register(server, connection).catch((error) => { for (const release of releases.splice(0).reverse()) release(); registration = undefined; throw error; });
      await registration;
      if (closed) throw new Error("The LiveShare authorization page is closed");
      return { url: connection.authenticatedUrl(new URL(PREFIX, server.getOrigin()).href) };
    },
    async dispose() { dispose(); await registration?.catch(() => {}); dispose(); signal?.removeEventListener("abort", dispose); },
  };
}
