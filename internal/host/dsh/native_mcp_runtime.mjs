import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";
import { join } from "node:path";
import { installedPackageDir } from "./native_profile.mjs";

/** Resolve MCP externals from the installed SDK, including its active official profile resolver. */
export function nativeMCPImport(runtimeRoot) {
  if (typeof runtimeRoot !== "string" || !runtimeRoot) throw new TypeError("MCP requires runtimeRoot");
  const require = createRequire(pathToFileURL(join(installedPackageDir(runtimeRoot, "@deepseek-ai/dsh-mcp-client"), "lib", "index.js")));
  return (specifier) => import(pathToFileURL(require.resolve(specifier)).href);
}

/** Import the audited external modules once per installation. */
export async function nativeMCPDependencies(runtimeRoot) {
  const load = nativeMCPImport(runtimeRoot);
  const names = ["@deepseek-ai/cordis", "@deepseek-ai/schemastery", "@deepseek-ai/dsh-scope",
    "@modelcontextprotocol/client", "@deepseek-ai/dsh-util-values", "@deepseek-ai/dsh-timeout",
    "@deepseek-ai/dsh-llm", "@modelcontextprotocol/client/stdio", "@deepseek-ai/dsh-subprocess",
    "@modelcontextprotocol/client/validators/ajv", "@deepseek-ai/dsh-attachment", "@deepseek-ai/dsh-tools",
    "@deepseek-ai/dsh-output-retention", "@deepseek-ai/dsh-credentials", "@modelcontextprotocol/core",
    "zod", "@deepseek-ai/dsh-brand", "@deepseek-ai/dsh-typert-protocol"];
  return Object.fromEntries(await Promise.all(names.map(async name => [name, await load(name)])));
}
