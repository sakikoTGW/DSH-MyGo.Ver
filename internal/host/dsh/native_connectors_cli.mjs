// Ported from packages/connector/cli-account/src/{index,context,text}.ts.
/** Runtime context that tells the model the absolute path of an app plugin's CLI. */
import { posix, win32 } from 'node:path';
import { CliCommandExecutor } from './native_connectors_cli_executor.mjs';
import { CliAccountRuntime, failureDetails } from './native_connectors_cli_runtime.mjs';
/**
 * Write the runtime-context text in the dialect of the shell that shipped compositions give the model on `platform`:
 * PowerShell on Windows, where `tool-pwsh` replaces `tool-bash`, and a POSIX shell elsewhere. Paths are quoted as
 * literals of that shell, so a path keeps its exact characters.
 * @param cli - the CLI to describe.
 * @param platform - the Host platform.
 * @returns a line naming the absolute path, then, with `cli.scripts`, a line giving the PATH prefix for the commands that
 *   run the skill's scripts.
 */
export function cliPathContextText(cli, platform) {
    const { product, program, executable } = cli;
    if (platform === 'win32') {
        const lines = [`${product} CLI: run \`${program}\` by its absolute path with the call operator, & ${pwshLiteral(executable)}; the bare name may resolve to another installation or to none.`];
        if (cli.scripts === true) {
            lines.push(`Scripts in the ${product} skill call \`${program}\` by name; start only the commands that run them with $env:PATH = ${pwshLiteral(`${win32.dirname(executable)};`)} + $env:PATH, and never run \`${program}\` by name yourself.`);
        }
        return lines.join('\n');
    }
    const lines = [`${product} CLI: run \`${program}\` by its absolute path ${JSON.stringify(executable)}; the bare name may resolve to another installation or to none.`];
    if (cli.scripts === true) {
        lines.push(`Scripts in the ${product} skill call \`${program}\` by name; prefix only the commands that run them with PATH=${JSON.stringify(`${posix.dirname(executable)}:$PATH`)}, and never export PATH or run \`${program}\` by name yourself.`);
    }
    return lines.join('\n');
}
/** A PowerShell single-quoted string, which expands nothing; an embedded quote is doubled. */
function pwshLiteral(text) {
    return `'${text.replaceAll("'", "''")}'`;
}
/**
 * Register required runtime context that tells the model to run the CLI by its absolute path, not by name, and, when
 * the skill has scripts, to put the executable's directory first on PATH only in the commands that run them. The text
 * uses the Host platform's shell dialect ({@link cliPathContextText}) and is never interpolated.
 * @param ctx - the registering plugin's context, which reaches `systemPrompt`; disposing it removes the context.
 * @param name - the runtime-context name, unique across plugins, such as `feishu:cli`.
 * @param cli - the CLI to describe.
 * @param order - official PLUGIN_CLIS placement (220); rc5 has no named entry for it.
 * @returns the registration's effect disposer.
 */
export function registerCliPathContext(ctx, name, cli, order = 220) {
    const text = cliPathContextText(cli, process.platform);
    const { ready } = cli;
    return ctx.systemPrompt.context({
        name,
        order,
        required: true,
        interpolate: false,
        text: ready === undefined ? text : () => (ready() ? text : ''),
    });
}
/**
 * Bind a plugin's dictionaries into the function its presenter writes text with; the browser resolves the result in its
 * active language.
 * @param dictionaries - the plugin's dictionaries by language, English included.
 * @returns a function that renders one key in every language, replacing each `{name}` with `params[name]` and leaving a
 *   placeholder without a value as written.
 */
export function accountText(dictionaries) {
    return (key, params = {}) => {
        const fill = (template) => template.replace(/\{(\w+)\}/g, (placeholder, name) => params[name] ?? placeholder);
        const text = {};
        for (const [language, dictionary] of Object.entries(dictionaries))
            text[language] = fill(dictionary[key]);
        return { ...text, en: fill(dictionaries.en[key]) };
    };
}

/**
 * Mount the official CLI-account registration surface on the activated Host.
 * @param root - the real Cordis Context carrying subprocess and systemPrompt.
 * @param options - the installed SDK's Service class, command deadline and runtime-context order.
 * @returns the service plugin fork; await it before loading CLI connector bundles.
 */
export async function registerNativeCLIAccounts(root, { Service, commandTimeoutMs = 30_000, contextOrder = 220 }) {
    // 0.2.3 mounts the official cliAccounts service itself. Reuse it instead of
    // constructing a second Service with the same name, which Cordis refuses.
    const existing = root.get?.('cliAccounts', false);
    if (existing !== undefined && existing !== null && typeof existing.register === 'function') return existing;
    if (typeof Service !== 'function') throw new TypeError('cliAccounts: pass the installed Cordis Service class');
    if (!Number.isInteger(commandTimeoutMs) || commandTimeoutMs < 1 || commandTimeoutMs > 2_147_483_647) {
        throw new RangeError('cliAccounts: commandTimeoutMs must be between 1 and 2147483647');
    }
    if (!Number.isFinite(contextOrder)) throw new RangeError('cliAccounts: contextOrder must be finite');
    const subprocess = root.get('subprocess', false);
    const prompt = root.get('systemPrompt', false);
    if (typeof subprocess?.resolveExecutable !== 'function' || typeof subprocess?.spawn !== 'function' || typeof prompt?.context !== 'function') {
        throw Object.assign(new Error('cliAccounts requires the real subprocess and systemPrompt services'), {
            code: 'connector-accounts/missing-cli-dependency', required: ['subprocess', 'systemPrompt'],
        });
    }
    class NativeCLIAccounts extends Service {
        static inject = ['subprocess', 'systemPrompt'];
        constructor(ctx) { super(ctx, 'cliAccounts'); }

        /**
         * Register a plugin's CLI, account operations and Plugins page projection.
         * @param registration - the official CliAccountRegistration, including perform and dictionaries.
         * @returns the plugin-owned snapshot/publish/refresh/dispose handle.
         */
        register(registration) {
            const caller = this.ctx;
            const { name, packageName, cli } = registration;
            const text = accountText(registration.dictionaries);
            const runtime = new CliAccountRuntime({
                name,
                account: registration.account,
                check: registration.check,
                cancellable: registration.cancellable,
                authorizationHosts: registration.authorizationHosts,
                perform: (kind, control, signal) => registration.perform(kind, control, signal),
                executor: new CliCommandExecutor(caller.subprocess, {
                    program: cli.program, executable: cli.executable, commandTimeoutMs,
                }),
                logger: caller.logger,
            });
            const operations = registration.operations(text);
            const copy = registration.copy(text);
            const present = (view) => {
                const display = registration.present(view, text);
                const failure = view.result?.failure;
                if (display.failure === undefined || failure === undefined) return display;
                return { ...display, failure: { ...display.failure, details: failureDetails(failure) } };
            };
            // Cordis unwinds yielded effects in reverse: page, operations/processes, then path context.
            const withdraw = caller.effect(function* () {
                yield registerCliPathContext(caller, name + ':cli', cli, contextOrder);
                yield () => runtime.dispose();
                const page = caller.inject(['connectorAccounts'], (scope) => {
                    const registry = scope.get('connectorAccounts');
                    scope.effect(
                        () => registry.register({ key: packageName, packageName, source: runtime, operations, copy, present }),
                        name + ': Plugins page account',
                    );
                });
                yield page.dispose;
            }, 'cliAccounts.register(' + name + ')');
            let withdrawn;
            return {
                snapshot: () => runtime.snapshot(),
                publish: (account) => { runtime.publish(account); },
                refresh: () => { runtime.refresh(); },
                dispose: () => withdrawn ??= Promise.resolve(withdraw()),
            };
        }
    }
    return await root.plugin(NativeCLIAccounts);
}
