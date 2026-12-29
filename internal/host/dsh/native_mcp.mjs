import { nativeMCPDependencies } from "./native_mcp_runtime.mjs";
import { createNativeMCPClient } from "./native_mcp_client.mjs";
import { createNativeMCPManager } from "./native_mcp_manager.mjs";

// Publish the same Cordis service at boot, even for an empty server list.
// The vendored host owns only its registration context. Dispatch its methods
// with that same owner so mounts, probes and OAuth all end with this fiber.
function deferredClient(Service, loadProtocol) {
  let host;
  function methods() {
    return host ??= createNativeMCPClient(loadProtocol()).McpClientHost.prototype;
  }
  class McpClientHost extends Service {
    constructor(ctx) {
      super(ctx, "mcpClientHost");
      this.ownerContext = ctx;
    }
    validate(input, path) { return methods().validate.call(this, input, path); }
    mount(config) { return methods().mount.call(this, config); }
    probe(config, options) { return methods().probe.call(this, config, options); }
    authorization(config, changed) { return methods().authorization.call(this, config, changed); }
  }
  return { McpClientHost };
}

/**
 * Mount the official MCP manager and its real client Host below an owned Cordis fiber.
 * The booted SDK supplies tools and credentials; explicit OAuth starts also use
 * authorization and webServer. Passive connection never opens an authorization flow.
 * @param root Activated profile Context with its official runtime resolver.
 * @param options Installed runtimeRoot and optional initial managed servers.
 * @returns The official mcpManager service; disposing the profile removes its children.
 */
export async function installNativeMCPManager(root, { runtimeRoot = process.env.DSH_RUNTIME_ROOT, servers = {} } = {}) {
  const existing = root.get("mcpManager", false);
  if (existing !== undefined) return existing;
  const { shared: dependencies, loadProtocol } = await nativeMCPDependencies(runtimeRoot, Object.keys(servers).length === 0);
  const client = loadProtocol ? deferredClient(dependencies["@deepseek-ai/cordis"].Service, loadProtocol) : createNativeMCPClient(dependencies);
  const { default: Manager } = createNativeMCPManager({ ...dependencies, "@deepseek-ai/dsh-mcp-client": client });
  const fiber = root.plugin(Manager, { servers });
  await fiber.await();
  return root.get("mcpManager", false);
}
