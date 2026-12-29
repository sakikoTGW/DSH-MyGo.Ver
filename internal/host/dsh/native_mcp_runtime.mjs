import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";
import { join } from "node:path";
import { installedPackageDir } from "./native_profile.mjs";

/** Resolve MCP externals from the installed SDK, including its active official profile resolver. */
function mcpRequire(runtimeRoot) {
  if (typeof runtimeRoot !== "string" || !runtimeRoot) throw new TypeError("MCP requires runtimeRoot");
  return createRequire(pathToFileURL(join(installedPackageDir(runtimeRoot, "@deepseek-ai/dsh-mcp-client"), "lib", "index.js")));
}

export function nativeMCPImport(runtimeRoot) {
  const require = mcpRequire(runtimeRoot);
  return (specifier) => import(pathToFileURL(require.resolve(specifier)).href);
}

// Cordis validates new registrations synchronously. Only defer the protocol
// graph when every exact target chosen by the installed resolver is CommonJS.
// Keep the async import path for other layouts, including future ESM SDKs.
export async function nativeMCPDependencies(runtimeRoot, deferProtocol = false) {
  const require = mcpRequire(runtimeRoot);
  const names = ["@deepseek-ai/cordis", "@deepseek-ai/schemastery", "@deepseek-ai/dsh-scope",
    "@modelcontextprotocol/client", "@deepseek-ai/dsh-util-values", "@deepseek-ai/dsh-timeout",
    "@deepseek-ai/dsh-llm", "@modelcontextprotocol/client/stdio", "@deepseek-ai/dsh-subprocess",
    "@modelcontextprotocol/client/validators/ajv", "@deepseek-ai/dsh-attachment", "@deepseek-ai/dsh-tools",
    "@deepseek-ai/dsh-output-retention", "@deepseek-ai/dsh-credentials", "@modelcontextprotocol/core",
    "zod", "@deepseek-ai/dsh-brand", "@deepseek-ai/dsh-typert-protocol"];
  const paths = names.map(name => [name, require.resolve(name)]);
  const protocol = paths.filter(([name]) => name.startsWith("@modelcontextprotocol/") || name === "zod");
  const lazy = deferProtocol && protocol.every(([, path]) => path.endsWith(".cjs"));
  const eager = lazy ? paths.filter(entry => !protocol.includes(entry)) : paths;
  const shared = Object.fromEntries(await Promise.all(eager.map(async ([name, path]) =>
    [name, await import(pathToFileURL(path).href)])));
  if (!lazy) return { shared };
  function loadProtocol() {
    const modules = { ...shared };
    for (const [name, path] of protocol) {
      const exports = require(path);
      modules[name] = name === "zod" ? { default: exports } : exports;
    }
    return modules;
  }
  return { shared, loadProtocol };
}
