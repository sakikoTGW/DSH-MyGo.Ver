'use strict';
// Embedded in MyGo, loaded by the Pocket worker. Only an explicit user action
// can enter this module. Never mix SDK log output with the private reply pipe.
const result = process.stdout.write.bind(process.stdout);
for (const method of ['log', 'info', 'debug', 'warn', 'error']) console[method] = () => {};
function finish(value) {
  result(JSON.stringify(value), () => process.exit(0));
}

async function execute({method, params = {}}) {
  if (method.startsWith('qq_')) return require('./qq.cjs')({method,params});
  const {writeFileSync} = require('node:fs');
  const {join} = require('node:path');
  const {tmpdir} = require('node:os');
  // The SDK entry point normally creates this empty file in its temp folder.
  writeFileSync(join(tmpdir(), 'anonymous_token'), '', {flag:'wx', mode:0o600});
  const axios = require('axios').default;
  axios.interceptors.request.use(config => {
    const url = new URL(config.url);
    if (url.protocol !== 'https:' || !['music.163.com','interface.music.163.com','interfacepc.music.163.com','interface3.music.163.com'].includes(url.host)) {
      throw new Error('Unexpected service');
    }
    return {...config, maxRedirects:0, proxy:false, timeout:9000, maxContentLength:2*1024*1024};
  });
  const request = require('@mf-creations/neteasecloudmusicapi/util/request');
  if (['discover', 'discover_album', 'discover_fm', 'discover_programs'].includes(method)) {
    return require('./discover.cjs')({method, params}, request);
  }
  const {cookieToJson} = require('@mf-creations/neteasecloudmusicapi/util');
  const methods = {
    login_qr_key: require('@mf-creations/neteasecloudmusicapi/module/login_qr_key'),
    login_qr_create: require('@mf-creations/neteasecloudmusicapi/module/login_qr_create'),
    login_qr_check: require('@mf-creations/neteasecloudmusicapi/module/login_qr_check'),
    recommend_songs: require('@mf-creations/neteasecloudmusicapi/module/recommend_songs')
  };
  if (!Object.hasOwn(methods, method)) throw new Error('Invalid action');
  const {key, cookie, afresh} = params;
  const opts = {ua:'pc', platform:'web',timeout:9000};
  if (method === 'login_qr_create' || method === 'login_qr_check') opts.key = key;
  if (method === 'login_qr_create') opts.qrimg = true;
  if (method === 'recommend_songs') {
    if (!cookie) return {code:301};
    opts.cookie = cookieToJson(cookie);
    if (afresh) opts.afresh = true;
  }
  const answer = await methods[method](opts, request);
  const body = answer.body;
  if (method === 'login_qr_create') return {code:body.code,data:{qrimg:body.data?.qrimg}};
  if (method === 'login_qr_key') return {code:body.code,data:{unikey:body.data?.unikey}};
  if (method === 'login_qr_check') return {code:body.code,cookie:body.code===803? body.cookie : undefined};
  const songs=body.data?.dailySongs;
  return {code:body.code, data:{dailySongs:songs?.slice(0,64).map(({id,name,ar,artists})=>({
    id,name,ar:(ar||artists||[]).map(({name})=>({name}))
  }))}};
}
execute(globalThis.mygoRequest).then(finish, e => {
  const code = e?.body?.code || e?.status;
  finish({code:[301,401].includes(code)?301:503});
});
