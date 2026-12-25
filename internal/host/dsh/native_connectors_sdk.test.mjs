import assert from 'node:assert/strict';
import test from 'node:test';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { setTimeout as delay } from 'node:timers/promises';
import { inspect } from 'node:util';
import { installNativeConnectors } from './native_connectors.mjs';
import { registerNativeCLIAccounts } from './native_connectors_cli.mjs';
import { CliCommandExecutor } from './native_connectors_cli_executor.mjs';
import { registerNativeMCPAccounts } from './native_connectors_mcp.mjs';
test('registerNativeCLIAccounts reuses an official cliAccounts service', async () => {
    const existing = { register() {} };
    const root = { get(name, strict) { assert.equal(strict, false); return name === 'cliAccounts' ? existing : undefined; } };
    assert.equal(await registerNativeCLIAccounts(root, {}), existing);
});


const RUNTIME = process.env.DSH_MYGO_RUNTIME_ROOT;
const sdkTest = (name, fn) => test(name, { skip: RUNTIME ? false : 'set DSH_MYGO_RUNTIME_ROOT to the installed SDK', timeout: 30_000 }, fn);
const official = (name) => import(pathToFileURL(join(RUNTIME, 'node_modules', '@deepseek-ai', name, 'lib', 'index.js')).href);

async function sdkHost(t, { page = true, commandTimeoutMs = 5_000 } = {}) {
    const [{ Context, Service }, { default: Subprocess }, { default: SystemPrompt }] = await Promise.all([
        official('cordis'), official('dsh-subprocess-local'), official('dsh-system-prompt'),
    ]);
    const root = new Context();
    root.logger.exporter({ export: message => t.diagnostic(inspect(message, { depth: 5 })) });
    t.after(async () => { await root.fiber.dispose(); });
    await root.plugin(Subprocess);
    await root.plugin(SystemPrompt, { includeRuntimeContext: false });
    if (page) await mountPage(root);
    await registerNativeCLIAccounts(root, { Service, commandTimeoutMs });
    return root;
}

async function mountPage(root) {
    return await root.plugin({
        name: 'local-account-page',
        apply(ctx) {
            ctx.effect(() => {
                const registry = installNativeConnectors(ctx);
                ctx.provide('connectorAccounts', registry);
                return () => registry.close();
            }, 'local account page');
        },
    });
}

async function until(read, predicate, message) {
    const end = Date.now() + 10_000;
    for (;;) {
        const value = read();
        if (predicate(value)) return value;
        if (Date.now() >= end) assert.fail(message + ': ' + JSON.stringify(value));
        await delay(10);
    }
}

function follow(t, registry) {
    const controller = new AbortController();
    let accounts = [];
    const work = (async () => {
        for await (const view of registry.watch(controller.signal)) accounts = view.accounts;
    })();
    t.after(async () => { controller.abort(); await work; });
    return () => accounts;
}

const DICTIONARIES = { en: {
    title: 'Local CLI account', hint: 'State read from the local test CLI.', connect: 'Connect',
    connected: 'Connected', disconnected: 'Not connected', failed: 'The local CLI failed.',
} };

// All account states below come from actual node subprocess output. The CLI is
// local test input; it never logs into an external account or reads credentials.
function registration(observed = {}) {
    return {
        name: 'local-cli', packageName: '@local/cli',
        cli: { product: 'Local', program: 'node', executable: process.execPath },
        account: { state: 'unchecked' }, check: 'check', cancellable: ['authorizing'], authorizationHosts: ['example.test'],
        dictionaries: DICTIONARIES,
        operations: text => [{ kind: 'check' }, { kind: 'connect', notice: text('connected') }, { kind: 'wait' }, { kind: 'fail' }],
        copy: text => ({ title: text('title'), hint: text('hint'), activation: { title: text('title'), body: text('hint'), connect: text('connect') } }),
        present(view, text) {
            return {
                phase: view.operation ? 'connecting' : view.account.state === 'signed-in' ? 'connected' : 'disconnected',
                status: text(view.account.state === 'signed-in' ? 'connected' : 'disconnected'),
                buttons: view.operation ? [{ label: 'Cancel', command: { kind: 'cancel' } }] : [], notes: [],
                ...view.result?.outcome === 'failed' ? { failure: { text: text('failed') } } : {},
            };
        },
        async perform(kind, control, signal) {
            if (kind !== 'check') control.stage('authorizing');
            const code = kind === 'wait'
                ? "console.log('pid:' + process.pid); console.error('https://auth.example.test/authorize?state=local'); console.error('http://auth.example.test/reject'); console.error('https://auth.example.test.invalid/reject'); setInterval(()=>{}, 1000)"
                : kind === 'fail'
                    ? "console.log('fixture-secret-stdout'); console.error('fixture-secret-stderr'); process.exitCode=3"
                    : 'console.log(' + JSON.stringify(JSON.stringify({ state: kind === 'connect' ? 'signed-in' : 'signed-out' })) + ')';
            const result = await control.run(kind === 'check' ? 'status' : 'login', ['-e', code], signal, {
                awaitsUser: kind === 'wait',
                onLine(stream, line) {
                    if (line.startsWith('pid:')) observed.pid = Number(line.slice(4));
                    if (/^https?:/.test(line)) (observed.offers ??= []).push(control.offer(line));
                },
            });
            if (result.exitCode !== 0) throw new Error('fixture-secret-exception');
            control.publish(JSON.parse(result.stdout));
        },
    };
}

async function app(root, options = registration()) {
    let handle;
    const fiber = await root.plugin({
        name: 'local-cli-connector', inject: ['cliAccounts'],
        apply(ctx) { handle = ctx.cliAccounts.register(options); },
    });
    assert.ok(handle, 'the official calling plugin received its account handle');
    return { fiber, handle };
}

sdkTest('installed SDK accepts CLI plugin registration and publishes real local CLI state, then withdraws on unload', async (t) => {
    const root = await sdkHost(t);
    const { fiber, handle } = await app(root);
    const registry = root.get('connectorAccounts');
    const page = follow(t, registry);
    await until(page, accounts => accounts[0]?.display.phase === 'disconnected' && accounts[0]?.result !== undefined, 'check did not reach page');
    assert.deepEqual(handle.snapshot().account, { state: 'signed-out' });
    const prompt = await root.get('systemPrompt').assemble();
    assert.equal(prompt.contexts.length, 1, 'required CLI context remains when optional context is disabled');
    assert.equal(prompt.contexts[0].name, 'local-cli:cli');
    assert.ok(prompt.contexts[0].text.includes(process.execPath));
    assert.equal(prompt.contexts[0].interpolate, false);
    const id = await registry.start('@local/cli', 'connect');
    await until(page, accounts => accounts[0]?.result?.id === id, 'connection did not finish');
    assert.equal(page()[0].display.phase, 'connected');
    assert.deepEqual(page()[0].result.notice, { en: 'Connected' });
    assert.deepEqual(handle.snapshot().account, { state: 'signed-in' });
    await fiber.dispose();
    await until(page, accounts => accounts.length === 0, 'unloaded plugin retained page account');
    assert.deepEqual((await root.get('systemPrompt').assemble()).contexts, []);
    await handle.dispose();
    // HMR can register the same runtime-context name and package again.
    const reloaded = await app(root);
    await until(page, accounts => accounts.length === 1 && accounts[0]?.result !== undefined, 'reloaded plugin did not recheck');
    const withdrawing = reloaded.handle.dispose();
    assert.equal(reloaded.handle.dispose(), withdrawing);
    await withdrawing;
    await until(page, accounts => accounts.length === 0, 'explicit handle disposal retained account');
});

sdkTest('installed subprocess cancellation drains the CLI and failed command diagnostics exclude native output', async (t) => {
    const root = await sdkHost(t);
    const observed = {};
    const { handle } = await app(root, registration(observed));
    const registry = root.get('connectorAccounts');
    const page = follow(t, registry);
    await until(() => handle.snapshot(), view => view.result !== undefined, 'initial check did not settle');
    const id = await registry.start('@local/cli', 'wait');
    await until(page, accounts => accounts[0]?.operation?.authorizationUrl !== undefined && observed.offers?.length === 3, 'CLI authorization output did not reach source');
    assert.deepEqual(observed.offers, [true, false, false]);
    assert.equal(page()[0].operation.authorizationUrl, 'https://auth.example.test/authorize?state=local');
    await assert.rejects(() => registry.start('@local/cli', 'connect'), { code: 'connector-accounts/operation-in-progress' });
    await registry.cancel('@local/cli', 'foreign-id');
    assert.equal(handle.snapshot().operation.id, id);
    await registry.cancel('@local/cli', id);
    assert.deepEqual(handle.snapshot().result, { id, kind: 'wait', outcome: 'cancelled' });
    assert.throws(() => process.kill(observed.pid, 0), { code: 'ESRCH' }, 'cancel waits for the actual child to disappear');
    const failure = await registry.start('@local/cli', 'fail');
    await until(page, accounts => accounts[0]?.result?.id === failure, 'failed CLI command did not settle');
    assert.deepEqual(page()[0].display.failure.details, ['login', 'exit 3']);
    assert.equal(JSON.stringify(page()).includes('fixture-secret'), false);
    assert.deepEqual(handle.snapshot().result.failure, { command: 'login', exitCode: 3 });
    await handle.dispose();
});

sdkTest('unloading the calling plugin cancels an active real CLI process and removes its account and context', async (t) => {
    const root = await sdkHost(t);
    const observed = {};
    const { fiber, handle } = await app(root, registration(observed));
    const registry = root.get('connectorAccounts');
    const page = follow(t, registry);
    await until(() => handle.snapshot(), view => view.result !== undefined, 'initial check did not settle');
    const id = await registry.start('@local/cli', 'wait');
    await until(page, accounts => accounts[0]?.operation?.authorizationUrl !== undefined && observed.pid !== undefined, 'active process did not become observable');
    await fiber.dispose();
    assert.throws(() => process.kill(observed.pid, 0), { code: 'ESRCH' });
    assert.deepEqual(handle.snapshot().result, { id, kind: 'wait', outcome: 'cancelled' });
    await until(page, accounts => accounts.length === 0, 'unloaded plugin retained its account');
    assert.deepEqual((await root.get('systemPrompt').assemble()).contexts, []);
    await handle.dispose();
});

sdkTest('CLI path context registers before the page registry and adds a real source when the registry appears', async (t) => {
    const root = await sdkHost(t, { page: false });
    const { handle } = await app(root);
    assert.equal((await root.get('systemPrompt').assemble()).contexts[0].name, 'local-cli:cli');
    assert.deepEqual(handle.snapshot(), { account: { state: 'unchecked' } });
    await mountPage(root);
    const page = follow(t, root.get('connectorAccounts'));
    await until(page, accounts => accounts[0]?.result !== undefined, 'late account page never acquired the registered CLI source');
    assert.equal(page()[0].display.phase, 'disconnected');
    await handle.dispose();
});

sdkTest('real SDK executor bounds UTF-8 output, splits progress lines, kills on deadlines and contains observers', async (t) => {
    const root = await sdkHost(t);
    const executor = new CliCommandExecutor(root.get('subprocess'), { program: 'node', executable: process.execPath, commandTimeoutMs: 5_000 });
    t.after(async () => { await executor.dispose(); });
    const lines = [];
    const signal = new AbortController().signal;
    const output = await executor.run(['-e', "process.stdout.write('first\\r\\n二\\rthird'); process.stderr.write('x'.repeat(5000)+'尾')"], signal, {
        onLine(stream, line) { lines.push([stream, line]); },
    });
    assert.equal(output.stdout, 'first\r\n二\rthird');
    assert.ok(Buffer.byteLength(output.stderr) <= 4096);
    assert.ok(output.stderr.endsWith('尾'));
    assert.equal(output.stderr.includes('\uFFFD'), false);
    assert.deepEqual(lines.filter(([stream]) => stream === 'stdout'), [['stdout', 'first'], ['stdout', '二'], ['stdout', 'third']]);
    assert.equal(lines.some(([stream]) => stream === 'stderr'), false, 'an oversized stderr line is skipped whole');
    await assert.rejects(() => executor.run(['-e', 'process.stdout.write(Buffer.alloc(1048577, 65))'], signal), /output exceeded 1048576 bytes/);
    const short = new CliCommandExecutor(root.get('subprocess'), { program: 'node', executable: process.execPath, commandTimeoutMs: 250 });
    try {
        await assert.rejects(() => short.run(['-e', 'setInterval(()=>{},1000)'], signal), /timed out after 250ms/);
    } finally {
        await short.dispose();
    }
    let calls = 0;
    await assert.rejects(() => executor.run(['-e', "console.log('one');setInterval(()=>console.log('later'),20)"], signal, {
        onLine() { calls += 1; throw new Error('observer-stopped'); },
    }), /observer-stopped/);
    const settledCalls = calls;
    await delay(50);
    assert.equal(calls, settledCalls, 'no observer runs after executor settlement');
});

sdkTest('rc5 MCP namespace plugin does not masquerade as the missing OAuth manager service', async (t) => {
    const [{ Context, Service }, client] = await Promise.all([official('cordis'), official('dsh-mcp-client')]);
    const root = new Context();
    t.after(async () => { await root.fiber.dispose(); });
    assert.equal(typeof client.apply, 'function');
    assert.equal(client.McpClientHost, undefined, 'this test records the installed rc5 capability gap');
    await assert.rejects(() => registerNativeMCPAccounts(root, { Service }), (error) => {
        assert.equal(error.code, 'connector-accounts/missing-mcp-manager');
        assert.ok(error.required.includes('mcp-manager/status'));
        return true;
    });
});
