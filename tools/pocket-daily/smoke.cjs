'use strict';
// Execute the built asset with the same CommonJS wrapper as the desktop worker.
// This is an offline check. All I/O to providers is replaced with fixtures.
const fs = require('node:fs');
const zlib = require('node:zlib');
const path = require('node:path');
const {wrap} = require('node:module');
const script = zlib.gunzipSync(fs.readFileSync(process.argv[2] || 'out/provider.cjs.gz')).toString();
const dir = fs.mkdtempSync(path.join(require('node:os').tmpdir(), 'pocket-test-'));
const cwd = process.cwd();
process.chdir(dir);
for(const key of ['TEMP','TMP','TMPDIR','HOME','USERPROFILE','LOCALAPPDATA','APPDATA']) process.env[key] = dir;
const deny = () => { throw Error('Network disabled') };
require('node:net').Socket.prototype.connect = deny;
require('node:https').request = require('node:http').request = deny;
let calls = 0;
// The QQ SDK requests platform initialization before returning a new QR.
// Simulate an offline provider. The success path uses an injected handler in qq.test.cjs.
global.fetch = async () => {
  calls++;
  return new Response('', {status:503});
};
process.on('exit', () => {
  process.chdir(cwd);
  fs.rmSync(dir, {recursive:true,force:true});
});
const filename = path.join(dir, 'provider.cjs');
const wrapper = require('node:vm').runInThisContext(wrap(script),{filename});
const write = process.stdout.write.bind(process.stdout);
async function request(method,params) {
  return new Promise((resolve,reject)=>{
    globalThis.mygoRequest = {method,params};
    process.stdout.write = data => {
      try { resolve(JSON.parse(data)); } catch (err) { reject(err); }
      return true; // omit the command-line worker's exit callback
    };
    const builtin = require('node:module').createRequire(filename);
    const isolatedRequire = id => {
      if(!require('node:module').isBuiltin(id)) throw Error('Unexpected external module '+id);
      return builtin(id);
    };
    wrapper.call(module.exports,module.exports,isolatedRequire,module,filename,dir);
  });
}
(async()=>{
  const ncm = await request('login_qr_create', {key:'invalid-test-key-only'});
  if(ncm.code!==200 || !ncm.data?.qrimg?.startsWith('data:image/png;base64,') || calls!==0) throw Error('NetEase QR fixture failed');
  const sessionSecret = 'a'.repeat(43);
  const qq = await request('qq_qr_create',{sessionSecret});
  if(qq.code!==503 || qq.png || qq.key || calls===0) throw Error('QQ offline failure was not handled');
  const before = calls;
  const expired = await request('qq_qr_check',{key:'out-of-date',sessionSecret});
  if(expired.code!==800 || calls!==before) throw Error('Expired QR fixture failed');
  write('NetEase QR, QQ offline and expired QR tests passed.\n');
})().catch(e=>{process.stderr.write(e.message+'\n');process.exitCode=1});
