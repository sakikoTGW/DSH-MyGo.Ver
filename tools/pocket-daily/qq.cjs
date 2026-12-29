'use strict';

// Local prototype. The package root starts a server, so only use the public
// Request/Response adapter. The host supplies the same secret across calls.
const keyLimit = 256 * 1024;
const tokenLimit = 64 * 1024;
const pngLimit = 192 * 1024;
const refreshBudgetMs = 1500;

function opaque(value, limit) {
  return typeof value === 'string' && value.length > 0 && value.length <= limit &&
    /^[a-zA-Z0-9._~+/=-]+$/.test(value);
}

function qrPNG(uri) {
  const prefix = 'data:image/png;base64,';
  if (typeof uri !== 'string' || !uri.startsWith(prefix) || uri.length > prefix.length + pngLimit) return;
  const encoded = uri.slice(prefix.length);
  const image = Buffer.from(encoded, 'base64');
  if (image.length < 33 || image.toString('hex', 0, 16) !== '89504e470d0a1a0a0000000d49484452' ||
      image.toString('base64') !== encoded) return;
  const w = image.readUInt32BE(16), h = image.readUInt32BE(20);
  if (w > 0 && h > 0 && w <= 1024 && h <= 1024) return encoded;
}

function text(value) {
  if (typeof value !== 'string' || value.length > 512 || /[\x00-\x1f\x7f]/.test(value)) return '';
  return value.trim();
}

function dailySongs(rows, display = text) {
  const songs = [];
  const seen = new Set();
  if (Array.isArray(rows)) for (const row of rows) {
    const mid = text(row?.mid);
    const name = display(row?.name);
    if (!name || !/^[a-zA-Z0-9]{10,20}$/.test(mid) || seen.has(mid)) continue;
    const artist = Array.isArray(row.singer)
      ? row.singer.slice(0, 24).map(s => display(s?.name)).filter(Boolean).join(' / ')
      : display(row.singerName);
    seen.add(mid);
    songs.push({mid, name, artist});
    if (songs.length === 30) break;
  }
  return songs;
}

// These are display URLs only. Never pass through arbitrary links, query
// strings, account avatars or the SDK's complete playlist objects.
function coverURL(raw) {
  if (typeof raw !== 'string' || raw.length > 2048 || /[\x00-\x20\x7f\\]/.test(raw)) return '';
  const match = /^https?:\/\/(y\.gtimg\.cn|p\.qpic\.cn|qpic\.y\.qq\.com)(\/[a-zA-Z0-9_~.!*/-]+)(?:[?#].*)?$/i.exec(raw);
  if (!match) return '';
  const host = match[1].toLowerCase(), path = match[2];
  if (path.split('/').slice(1).some(part => !part || part === '..' || part === '.')) return '';
  if (host === 'y.gtimg.cn') {
    if (!path.startsWith('/music/') || !/[^/]\.(?:jpe?g|png|webp)$/i.test(path)) return '';
    return 'https://' + host + path;
  }
  if (host === 'qpic.y.qq.com' && !path.startsWith('/music_cover/')) return '';
  const cover = /^(\/(?:music_cover|qqmusic_[a-zA-Z0-9_-]+)\/.+\/)(\d{1,4})$/.exec(path);
  if (!cover) return '';
  const size = ['180','200','240','256','300'].includes(cover[2]) ? cover[2] : '300';
  return 'https://' + host + cover[1] + size;
}

function caption(value) {
  const label = text(value);
  return /(?:\/\/|www\.|data:|mailto:|javascript:|[\x80-\x9f])/i.test(label) ? '' : label;
}

// The SDK's playlist endpoint supports only a limit (up to 60), and
// /radio/list returns all groups. Offset indexes this response after dedup.
function discoverItems(body, kind, offset) {
  const items = [], seen = new Set();
  function add(rawID, row, byline, count) {
    if (!Number.isSafeInteger(rawID) || rawID <= 0 || seen.has(rawID)) return;
    const id = String(rawID), title = caption(row.title);
    if (!title || (kind === 'radio' && id.length > 15)) return;
    seen.add(rawID);
    const item = {id, title, byline:caption(byline), cover:coverURL(row.picurl)};
    if (Number.isSafeInteger(count) && count >= 0) item.count = count;
    items.push(item);
  }
  if (kind === 'playlist' && Array.isArray(body.playlists)) {
    for (const row of body.playlists) add(row?.tid, row, row?.desc, row?.songnum);
  } else if (kind === 'radio' && Array.isArray(body.groups)) {
    for (const group of body.groups) {
      if (!Array.isArray(group?.radios)) continue;
      for (const row of group.radios) add(row?.id, row, group.title);
    }
  }
  if (!items.length) return {code:503};
  const wrapped = offset >= items.length;
  const start = wrapped ? 0 : offset;
  return {code:200, items:items.slice(start, start+16), ...(wrapped ? {wrapped:true} : {})};
}

async function readRecommendations(call, method, params) {
  const {kind, offset, id, page, cookie} = params;
  let path;
  if (method === 'qq_discover') {
    if (!['playlist','radio'].includes(kind) || !Number.isSafeInteger(offset) || offset < 0) return {code:400};
    path = kind === 'playlist' ? '/recommend/playlists?limit=60' : '/radio/list';
  } else if (method === 'qq_radio') {
    if (typeof id !== 'string' || !/^[1-9]\d{0,14}$/.test(id)) return {code:400};
    path = '/radio/tracks?id=' + id;
  } else {
    if (!Number.isInteger(page) || page < 1 || page > 100) return {code:400};
    path = '/user/personal-fm?page=' + page;
  }
  const {body} = await call(path, cookie);
  if (body?.code === 401) return {code:401};
  if (body?.code !== 200) return {code:503};
  if (method === 'qq_discover') return discoverItems(body, kind, offset);
  const songs = dailySongs(body.songs, caption);
  if (!songs.length) return {code:503};
  if (method === 'qq_radio') return {code:200, songs};
  if (body.page !== page || body.station !== 'personal-fm') return {code:503};
  return {code:200, songs, more:body.more === true && page < 100};
}

// Refresh is opportunistic. Bound the wait even for an adapter that ignores
// cancellation. Only the daily request can invalidate the current session.
async function refreshSession(call, token) {
  const controller = new AbortController();
  let timer;
  try {
    const timeout = new Promise(resolve => {
      timer = setTimeout(() => {
        controller.abort();
        resolve(null);
      }, refreshBudgetMs);
    });
    const reply = await Promise.race([call('/login/refresh', token, 'POST', controller.signal), timeout]);
    const data = reply?.body?.data;
    if (reply?.body?.code === 200 && data?.rotated === true &&
        opaque(data.token, tokenLimit) && data.token !== token) return data.token;
  } catch {
    // The original token may still be valid.
  } finally {
    clearTimeout(timer);
  }
}

module.exports = async function qq({method, params = {}} = {}, injectedHandler) {
  const recommendations = ['qq_discover', 'qq_radio', 'qq_fm'].includes(method);
  if (!recommendations && !['qq_qr_create', 'qq_qr_check', 'qq_daily'].includes(method)) return {code:400};
  if ((recommendations || method === 'qq_daily') && !opaque(params?.cookie, tokenLimit)) return {code:401};
  if (method === 'qq_qr_check' && !opaque(params?.key, keyLimit)) return {code:800};
  if (!opaque(params?.sessionSecret, 128) || params.sessionSecret.length < 32) return {code:503};
  try {
    const handle = injectedHandler ?? require('@yakult-green-tea/qq-music-api/serverless').handleRequest;
    const env = {QQ_SESSION_SECRET:params.sessionSecret};
    async function call(path, token, verb = 'GET', signal) {
      // This URL is only a routing key for the in-memory handler.
      const request = new Request('https://pocket.invalid' + path, {
        method:verb, signal,
        headers:token ? {'X-QQ-Session':token} : {},
        redirect:'error',
      });
      const response = await handle(request, env);
      if (response.status === 401) return {body:{code:401}};
      if (response.status !== 200) throw new Error('Unavailable');
      return {body:await response.json(), headers:response.headers};
    }

    if (method === 'qq_qr_create') {
      // The no-relay serverless QQ channel uses the mobile QQ app.
      const issued = await call('/login/qr/key?channel=qq');
      const key = issued.body?.data?.unikey;
      if (issued.body?.code !== 200 || !opaque(key, keyLimit)) return {code:503};
      const {body} = await call('/login/qr/create?key=' + encodeURIComponent(key));
      const png = qrPNG(body?.data?.qrimg);
      return body?.code === 200 && png ? {code:200, key, png} : {code:503};
    }

    if (method === 'qq_qr_check') {
      const {body, headers} = await call('/login/qr/check?key=' + encodeURIComponent(params.key));
      if ([800,801,802].includes(body?.code)) return {code:body.code};
      if (body?.code !== 803) return {code:503};
      // Copy only the library's sealed session, never any account profile.
      const field = headers.get('set-cookie') || body.cookie;
      const token = typeof field === 'string' && /(?:^|;\s*)qqmusic_session=([^;]+)/.exec(field)?.[1];
      return opaque(token, tokenLimit) ? {code:803,cookie:token} : {code:503};
    }

    if (recommendations) return await readRecommendations(call, method, params);
    const rotatedCookie = await refreshSession(call, params.cookie);
    const {body} = await call('/user/daily-songs', rotatedCookie ?? params.cookie);
    if (body?.code === 401) return {code:401};
    const songs = body?.code === 200 ? dailySongs(body.songs) : [];
    if (!songs.length) return {code:503};
    return rotatedCookie ? {code:200, songs, rotatedCookie} : {code:200, songs};
  } catch {
    return {code:503};
  }
};
