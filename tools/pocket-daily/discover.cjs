'use strict';

// Only the existing provider supplies a transport. The SDK modules select
// fixed, read-only metadata endpoints; caller input never selects a module.
const {cookieToJson} = require('@mf-creations/neteasecloudmusicapi/util');
const catalog = {
  playlist: {call:require('@mf-creations/neteasecloudmusicapi/module/recommend_resource'), field:'recommend', local:true},
  album: {call:require('@mf-creations/neteasecloudmusicapi/module/album_new'), field:'albums'},
  podcast: {call:require('@mf-creations/neteasecloudmusicapi/module/program_recommend'), field:'programs'},
  radio: {call:require('@mf-creations/neteasecloudmusicapi/module/dj_recommend'), field:'djRadios', local:true},
};
const getAlbum = require('@mf-creations/neteasecloudmusicapi/module/album');
const getFM = require('@mf-creations/neteasecloudmusicapi/module/personal_fm');
const getPrograms = require('@mf-creations/neteasecloudmusicapi/module/dj_program');
const page = 16;
const positiveID = /^[1-9][0-9]{0,17}$/;

function idOf(id) {
  if (Number.isSafeInteger(id)) id = String(id);
  return typeof id === 'string' && positiveID.test(id) ? id : '';
}

function text(value, limit = 512) {
  if (typeof value !== 'string' || value.length > limit ||
      /[\p{Cc}\u2028\u2029]|[a-z][a-z0-9+.-]*:\/\//iu.test(value)) return '';
  return value.trim();
}

// Match pocketCloudPictureURL. Keep only public image keys, never a query,
// fragment, credentials or a caller-supplied destination.
function cover(url) {
  if (typeof url !== 'string' || url.length > 2048) return '';
  const match = /^https?:\/\/(p[1-4]\.music\.126\.net)(\/[A-Za-z0-9_-]{22}(?:==)?\/[1-9][0-9]{0,18}\.(?:jpe?g|png))(?:[?#].*)?$/.exec(url);
  return match ? 'https://' + match[1] + match[2] : '';
}

function artists(row) {
  const list = Array.isArray(row.ar) && row.ar.length ? row.ar : row.artists;
  const names = Array.isArray(list) ? list.slice(0,12).map(a => text(a?.name,96)).filter(Boolean) : [];
  if (!names.length && text(row.artist?.name,96)) names.push(text(row.artist.name,96));
  return names;
}

// An ID is metadata, not permission to play. A restriction on the episode,
// its station or the recording keeps the card available as a program only.
function unrestricted(row, track = false) {
  if (row == null) return true;
  if (typeof row !== 'object' || Array.isArray(row)) return false;
  // The track may have a free standard-quality version (fee 8). Keep the
  // ID for the player's independent check, never apply this to show fees.
  if (row.fee != null && row.fee !== 0 && !(track && row.fee === 8)) return false;
  for (const field of ['price','programFeeType','radioFeeType']) {
    if (row[field] != null && row[field] !== 0) return false;
  }
  for (const field of ['paid','payed','buyed','isPaid','needPay','restricted','toast','trial','isTrial']) {
    if (row[field] != null && row[field] !== false && row[field] !== 0) return false;
  }
  for (const field of ['canPlay','canListen']) {
    if (row[field] != null && row[field] !== true) return false;
  }
  for (const field of ['status','st']) {
    if (row[field] != null && (!Number.isSafeInteger(row[field]) || row[field] < 0)) return false;
  }
  for (const trial of [row.freeTrialPrivilege,row.freeTimeTrialPrivilege]) {
    if (trial != null && (typeof trial !== 'object' || Array.isArray(trial) ||
        trial.resConsumable || trial.userConsumable || trial.cannotListenReason)) return false;
  }
  return row.freeTrialInfo == null && (row.pl == null || (Number.isSafeInteger(row.pl) && row.pl > 0));
}

function programAudioId(row) {
  const song = row.mainSong;
  // Either field can be omitted. Never resolve conflicting or malformed IDs
  // by silently preferring one of the two representations.
  const id = idOf(song?.id ?? row.mainTrackId);
  if (!id || (row.mainTrackId != null && id !== idOf(row.mainTrackId))) return '';
  if (!unrestricted(row) || !unrestricted(row.radio) || !unrestricted(row.privilege) ||
      !unrestricted(song,true) || !unrestricted(song?.privilege,true)) return '';
  return id;
}

function item(kind,row,id,title) {
  let byline, image, count;
  switch (kind) {
    case 'playlist':
      byline = text(row.creator?.nickname);
      image = row.picUrl || row.coverImgUrl;
      count = row.trackCount;
      break;
    case 'album':
      byline = artists(row).join(' / ');
      image = row.picUrl;
      count = row.size;
      break;
    case 'podcast':
      // The program id belongs to the outer row. mainSong.id and radio.id
      // refer to a track and a whole station respectively.
      byline = text(row.radio?.name) || text(row.dj?.nickname);
      image = row.coverUrl || row.radio?.picUrl;
      break;
    case 'radio':
      byline = text(row.dj?.nickname);
      image = row.picUrl;
      count = row.programCount;
      break;
  }
  const card = {id,title,byline,cover:cover(image)};
  if (kind === 'podcast') {
    const audioId = programAudioId(row);
    if (audioId) card.audioId = audioId;
  }
  if (Number.isSafeInteger(count) && count >= 0 && count <= 2147483647) card.count = count;
  return card;
}

function project(rows,kind,limit,offset = 0) {
  if (!Array.isArray(rows)) return {code:503};
  const seen = new Set(), items = [];
  for (const row of rows) {
    const id = idOf(row?.id), name = text(row?.name);
    if (!id || !name || seen.has(id)) continue;
    seen.add(id);
    items.push(kind ? item(kind,row,id,name) : {id,name,ar:artists(row).map(name => ({name}))});
    if (items.length >= offset + limit) break;
  }
  if (!items.length && (rows.length || !kind)) return {code:503};
  if (!kind) return {code:200, data:{dailySongs:items}};
  // recommend_resource and dj_recommend return their entire recommendation
  // batch and ignore offset. Only wrap when a real first page exists.
  if (offset > 0 && items.length && offset >= items.length) {
    return {code:200, items:items.slice(0,limit), wrapped:true};
  }
  return {code:200, items:items.slice(offset)};
}

module.exports = async function discover({method,params}, request) {
  if (!params || typeof params !== 'object' || Array.isArray(params)) return {code:503};
  const {cookie,kind,id,offset = 0} = params;
  if (typeof cookie !== 'string' || Buffer.byteLength(cookie) > 65536 || /\p{Cc}/u.test(cookie)) return {code:301};
  const session = cookieToJson(cookie);
  if (!Object.keys(session).some(k => k && session[k])) return {code:301};
  const opts = {cookie:session,ua:'pc',platform:'web',timeout:9000};
  const only = (...allowed) => Object.keys(params).every(k => k === 'cookie' || allowed.includes(k));
  let call, field, cards, limit = page, localOffset = 0;
  switch (method) {
    case 'discover':
      if (!only('kind','offset') || typeof kind !== 'string' || !Object.hasOwn(catalog,kind) ||
          !Number.isInteger(offset) || offset < 0 || offset > 10000) return {code:503};
      ({call,field} = catalog[kind]);
      cards = kind;
      if (catalog[kind].local) localOffset = offset;
      else Object.assign(opts,{offset,limit});
      break;
    case 'discover_programs':
      if (!only('id') || typeof id !== 'string' || !positiveID.test(id)) return {code:503};
      Object.assign(opts,{rid:id,limit,offset:0});
      call = getPrograms;
      field = 'programs';
      cards = 'podcast';
      break;
    case 'discover_album':
      if (!only('id') || typeof id !== 'string' || !positiveID.test(id)) return {code:503};
      opts.id = id;
      call = getAlbum;
      field = 'songs';
      limit = 256;
      break;
    case 'discover_fm':
      if (!only()) return {code:503};
      call = getFM;
      field = 'data';
      limit = 30;
      break;
    default: return {code:503};
  }
  try {
    const {body} = await call(opts,request);
    if (body?.code === 200) return project(body[field],cards,limit,localOffset);
    return {code:[301,401].includes(body?.code) ? 301 : 503};
  } catch (err) {
    return {code:[301,401].includes(err?.body?.code || err?.status) ? 301 : 503};
  }
};
