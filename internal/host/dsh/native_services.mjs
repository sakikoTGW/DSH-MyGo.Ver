import { installNativeSessionStatus } from "./native_status.mjs";
import { installNativeConnectors } from "./native_connectors.mjs";
import { registerNativeCLIAccounts } from "./native_connectors_cli.mjs";
import { registerNativeMCPAccounts } from "./native_connectors_mcp.mjs";
import { officialModule } from "./native_profile.mjs";
import { installNativeMCPManager } from "./native_mcp.mjs";

/**
 * Mount the Host services the official Web app gets from packages this runtime
 * does not ship. The instances are built on the booted profile Context, which
 * owns the services they read; each one is then provided from its own plugin
 * fiber so its lifetime follows that fiber.
 * @param root - the activated profile Context.
 * @param options - which plane this runtime owns, and the Session reader
 *   (native_compat.mjs createSessionInspector) the action cards fold.
 */
export async function installNativeServices(root, { administration, inspect, followers, emitEvent }) {
  // Both planes load enabled bundles. Their CLI/MCP contributions must have
  // the official Host registries, even though only administration watches UI.
  await installNativeMCPManager(root);
  await mount(root, "native-connectors", { connectorAccounts: installNativeConnectors(root) });
  const { Service } = await import(officialModule(process.env.DSH_RUNTIME_ROOT, "cordis"));
  await registerNativeCLIAccounts(root, { Service });
  await registerNativeMCPAccounts(root, { Service });
  if (!administration) {
    // A project runtime owns sessions, so Session reading and the action-card
    // decision log belong here.
    const sessionStatus = installNativeSessionStatus(root, { followers, emitEvent });
    await mount(root, "native-session-status", { sessionStatus });
    // The compatibility constructors register skills and lifecycle hooks
    // immediately. A disabled official row also owns the decision to opt out.
    if (root.get("actionCards", false) || [...root.loader.entries()].some(
      entry => entry.options.name === "@deepseek-ai/dsh-action-cards")) return;
    const { installNativeActionCards, installNativePluginRecommendations } = await import("./native_actions.mjs");
    const { installNativeCreationRecommendations } = await import("./native_actions_creation.mjs");
    const actionCards = installNativeActionCards(root, { inspect });
    const pluginRecommendations = installNativePluginRecommendations(root, actionCards);
    const creationRecommendations = await installNativeCreationRecommendations(root, actionCards);
    await mount(root, "native-actions", { actionCards, pluginRecommendations }, async () => {
      await creationRecommendations.close();
      await pluginRecommendations.close?.();
      await actionCards.close?.();
    });
    return;
  }
  // Administration publishes this registry through the bridge watch stream.
}

// A plugin fiber may replay its effects when it activates, and a strict read
// cannot see a registration made before activation, so the check below reads
// without the active-fiber requirement.
async function mount(root, name, services, close) {
  await root.plugin({
    name,
    apply(ctx) {
      for (const [service, instance] of Object.entries(services)) {
        ctx.effect(() => {
          if (ctx.get(service, false)) return () => {};
          ctx.provide(service, instance);
          return close ? () => {} : () => instance.close?.();
        }, name + ": " + service);
      }
      if (close) ctx.effect(() => close, name + ": close owned services");
    },
  });
}
