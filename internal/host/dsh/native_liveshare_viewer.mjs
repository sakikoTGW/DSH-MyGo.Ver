/** Official viewer resources for LiveShare published by a native owner. */
import { accessSync } from "node:fs";
import { join } from "node:path";
import { installedPackageDir, officialModule } from "./native_profile.mjs";

export const name = "native-liveshare-viewer";
export const inject = ["connection", "clientModules"];

export async function apply(ctx, config) {
  if (typeof config?.runtimeRoot !== "string") throw new Error("native-liveshare-viewer: runtimeRoot is required");
  const runtimeRoot = config.runtimeRoot;
  const distIndex = join(installedPackageDir(runtimeRoot, "@deepseek-ai/dsh-web-frontend"), "dist", "index.html");
  accessSync(distIndex);
  const [{ default: WebServer }, FrontendStatic] = await Promise.all([
    import(officialModule(runtimeRoot, "dsh-host-webserver")),
    import(officialModule(runtimeRoot, "dsh-host-frontend-static")),
  ]);
  // Only the optional remote viewer needs these official web resources. MyGo's
  // owner interface remains native. A loopback ephemeral listener supplies the
  // maintained resource, boot injection and connection registries together.
  // An explicitly configured server keeps its address and TLS configuration.
  if (ctx.get("webServer") === undefined) await ctx.plugin(WebServer, { host: "127.0.0.1", port: 0 });
  ctx.inject(["webServer"], (viewer) => {
    // 0.3's remote-connection asks the Web application for its advertised
    // origin. Use the existing listener, without starting a second Web app.
    if (!viewer.get("webApp") && typeof viewer.webServer.getOrigin === "function") {
      viewer.provide("webApp", { getAdvertisedUrl: () => viewer.webServer.getOrigin() });
    }
    const existingFrontend = [...(viewer.get("loader")?.entries() ?? [])].some(entry =>
      ["@deepseek-ai/dsh-host-frontend-static", "@deepseek-ai/dsh-host-frontend-vite"].includes(entry.options.name) && !entry.disabled);
    if (config.serveFrontend !== false && !existingFrontend) viewer.plugin(FrontendStatic, { distIndex });
  });
}
