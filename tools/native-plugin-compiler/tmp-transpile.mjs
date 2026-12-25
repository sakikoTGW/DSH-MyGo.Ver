import { transformFileSync } from '@swc/core';
import fs from 'node:fs';
import path from 'node:path';

const roots = [
  'E:/mygo-debug-state/dsh-src/deepseek-harness-master/packages/client/ui-sidebar-right/src',
  'E:/mygo-debug-state/dsh-src/deepseek-harness-master/packages/client/ui-dockkit/src',
];
const out = 'E:/mygo-debug-state/react-probe/plugin';
let count = 0;
function walk(dir) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) { walk(full); continue; }
    if (!/\.(tsx?|jsx?)$/.test(entry.name)) continue;
    const rel = path.relative('E:/mygo-debug-state/dsh-src/deepseek-harness-master/packages/client', full);
    const target = path.join(out, rel.replace(/\.(tsx?|jsx?)$/, '.js'));
    fs.mkdirSync(path.dirname(target), { recursive: true });
    const result = transformFileSync(full, {
      jsc: {
        parser: { syntax: 'typescript', tsx: entry.name.endsWith('.tsx'), decorators: true },
        target: 'es2020',
        transform: { react: { runtime: 'automatic' } },
        keepClassNames: true,
      },
      module: { type: 'commonjs' },
      sourceMaps: false,
    });
    fs.writeFileSync(target, result.code);
    count += 1;
  }
}
for (const root of roots) walk(root);
console.log('transpiled ' + count + ' files to ' + out);
