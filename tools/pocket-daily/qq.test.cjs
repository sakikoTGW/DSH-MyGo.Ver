'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');

// All values are synthetic. Do not import the provider SDK or access a network.
const secret = 'x'.repeat(43);
const key = 'qr.state+a/b=';
const cookie = 'sealed.mock-session';
const rotatedCookie = 'sealed.rotated-session';
const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=';
const ok = body => Response.json(body);

async function run(method, params, fake) {
  // A new module and a JSON boundary for every call: no process-local state.
  delete require.cache[require.resolve('./qq.cjs')];
  const input = JSON.parse(JSON.stringify({method, params:{sessionSecret:secret,...params}}));
  return JSON.parse(JSON.stringify(await require('./qq.cjs')(input, fake)));
}

test('mobile QQ flow carries only opaque state and returns daily metadata', async () => {
  const requests = [];
  const replies = [
    ok({code:200, data:{unikey:key, hidden:'ignore'}}),
    ok({code:200, data:{qrimg:'data:image/png;base64,' + png}}),
    ok({code:801, cookie:'ignore'}),
    ok({code:802, cookie:'ignore'}),
    Response.json({code:803, profile:'private'}, {headers:{'Set-Cookie':'qqmusic_session=' + cookie + '; HttpOnly; SameSite=Lax'}}),
    ok({code:200, data:{rotated:true, token:rotatedCookie, expiresAt:123}}),
    ok({code:200, songs:[
      {mid:'DemoTrack001',name:' 海岸 ',singer:[{name:'甲'},{name:'乙'}],url:'ignore'},
      {mid:'DemoTrack001',name:'重复'},
      {mid:'invalid',name:'无效'},
      {mid:'DemoTrack002',name:'给你',singerName:'丙'},
      {mid:'DemoTrack003',name:'\u0000无效'},
    ]}),
  ];
  async function handle(req, env, options) {
    const url = new URL(req.url);
    requests.push({
      method:req.method,origin:url.origin,path:url.pathname,
      query:Object.fromEntries(url.searchParams),headers:Object.fromEntries(req.headers),
      body:req.body,env,options,
    });
    return replies.shift();
  }
  const qr = await run('qq_qr_create', {}, handle);
  assert.deepEqual(qr,{code:200,key,png});
  for (const code of [801,802]) {
    assert.deepEqual(await run('qq_qr_check', {key:qr.key}, handle),{code});
  }
  const approved = await run('qq_qr_check', {key:qr.key}, handle);
  assert.deepEqual(approved,{code:803,cookie});
  const daily = await run('qq_daily',{cookie:approved.cookie},handle);
  assert.deepEqual(daily,{code:200,rotatedCookie,songs:[
    {mid:'DemoTrack001',name:'海岸',artist:'甲 / 乙'},
    {mid:'DemoTrack002',name:'给你',artist:'丙'},
  ]});
  assert.equal(requests.length,7);
  for (const [i,req] of requests.entries()) {
    assert.equal(req.origin,'https://pocket.invalid');
    assert.equal(req.method,i===5 ? 'POST':'GET');
    assert.equal(req.body,null);
    assert.equal(req.options,undefined);
    assert.deepEqual(req.env,{QQ_SESSION_SECRET:secret});
    assert.equal(req.path, ['/login/qr/key','/login/qr/create','/login/qr/check','/login/qr/check','/login/qr/check','/login/refresh','/user/daily-songs'][i]);
    assert.deepEqual(req.query, i===0 ? {channel:'qq'} : i>=5 ? {} : {key});
    assert.deepEqual(req.headers, i>=5 ? {'x-qq-session':i===5 ? cookie : rotatedCookie} : {});
  }
});

const sample = {code:200,songs:[{mid:'DemoTrack001',name:'海岸',artist:''}]};

async function metadata(method, params, path, reply) {
  const calls = [];
  const result = await run(method, {cookie,...params}, async (req, env) => {
    calls.push([req.method,req.url,req.redirect,req.body,Object.fromEntries(req.headers),env]);
    return ok(reply);
  });
  assert.deepEqual(calls,[['GET','https://pocket.invalid'+path,'error',null,{'x-qq-session':cookie},{QQ_SESSION_SECRET:secret}]]);
  return result;
}

test('playlist batches use a bounded SDK listing and only public display fields', async () => {
  const playlists = [
    null, {tid:0,title:'bad'}, {tid:1.1,title:'bad'}, {tid:1,title:' '},
    {tid:1,title:' 风景 ',desc:' 路上 ',creator:{uin:123,nick:'hidden'},songnum:0,play_cnt:93,
      picurl:'http://p.qpic.cn/music_cover/Ab_-c/600?token=private#x',url:'hidden'},
    {tid:1,title:'duplicate'},
    {tid:2,title:'微光',desc:'https://invalid.example',picurl:'https://qpic.y.qq.com/music_cover/Ab_C/180'},
    ...Array.from({length:15},(_,i)=>({tid:i+3,title:'歌单'+(i+3),songnum:10})),
  ];
  const list = offset=>metadata('qq_discover',{kind:'playlist',offset},'/recommend/playlists?limit=60',{code:200,playlists,more:true});
  const first = await list(0);
  assert.equal(first.items.length,16);
  assert.deepEqual(first.items.slice(0,2),[
    {id:'1',title:'风景',byline:'路上',cover:'https://p.qpic.cn/music_cover/Ab_-c/300',count:0},
    {id:'2',title:'微光',byline:'',cover:'https://qpic.y.qq.com/music_cover/Ab_C/180'},
  ]);
  assert.deepEqual(await list(16),{code:200,items:[{id:'17',title:'歌单17',byline:'',cover:'',count:10}]});
  assert.deepEqual(await list(17),{...first,wrapped:true});
});

test('radio groups keep order and titles, omit listener counts and reject unsafe pictures',async () => {
  const bad = [
    'data:image/png;base64,AAAA','https://y.gtimg.cn.evil.example/music/a.jpg',
    'https://y.gtimg.cn/music/a.mp3','https://p.qpic.cn/other/abc/300',
    'https://u:p@y.gtimg.cn/music/a.png','https://y.gtimg.cn/music/../a.png',
    'https://y.gtimg.cn:9000/music/a.png','https://qpic.y.qq.com/qqmusic_alt/x/0',
  ];
  const groups = [
    {radios:[]},null,
    {title:' 放松 ',radios:[
      {id:99,title:'探索',listenNum:512,picurl:'http://y.gtimg.cn/music/photo/radio/demo.jpg?q=x'},
      {id:1,title:'安静',picurl:'https://p.qpic.cn/qqmusic_demo/abc/0'},
    ]},
    {title:'其他',radios:[{id:99,title:'duplicate'},{id:1e15,title:'bad'},
      ...bad.map((picurl,i)=>({id:100+i,title:'电台'+i,picurl}))]},
  ];
  const result = await metadata('qq_discover',{kind:'radio',offset:0},'/radio/list',{code:200,groups});
  assert.deepEqual(result.items.slice(0,2),[
    {id:'99',title:'探索',byline:'放松',cover:'https://y.gtimg.cn/music/photo/radio/demo.jpg'},
    {id:'1',title:'安静',byline:'放松',cover:'https://p.qpic.cn/qqmusic_demo/abc/300'},
  ]);
  assert.equal(result.items.length,bad.length+2);
  for (const item of result.items.slice(2)) assert.equal(item.cover,'');
});

test('radio and personal FM return only song metadata with a finite next batch',async () => {
  const body = {code:200,extras:[{profile:'private'}],songs:[
    {mid:'DemoTrack001',name:'海岸',singer:[{name:'春日',id:42},{name:'https://invalid.example/'}],url:'hidden',album:{id:1}},
    {mid:'DemoTrack002',name:'https://invalid.example/'},
    {mid:'DemoTrack001',name:'duplicate'}, {mid:'bad',name:'bad'},
  ]};
  const tracks = {code:200,songs:[{mid:'DemoTrack001',name:'海岸',artist:'春日'}]};
  assert.deepEqual(await metadata('qq_radio',{id:'99'},'/radio/tracks?id=99',body),tracks);
  const fm = (page,extra)=>metadata('qq_fm',{page},'/user/personal-fm?page='+page,
    {...body,station:'personal-fm',page,...extra});
  assert.deepEqual(await fm(1,{more:true,nextPage:2}),{...tracks,more:true});
  assert.deepEqual(await fm(2,{more:false}),{...tracks,more:false});
  assert.deepEqual(await fm(100,{more:true,paginationLimitReached:true}),{...tracks,more:false});
  assert.deepEqual(await fm(3,{page:1}),{code:503});
});

test('metadata failures expose no partial replies and do not auto-retry',async () => {
  for (const [method,params] of [
    ['qq_fm',{page:1}],['qq_radio',{id:'5'}],['qq_discover',{kind:'radio',offset:0}],
    ['qq_discover',{kind:'playlist',offset:0}],
  ]) {
    for (const [response,code] of [
      [new Response('',{status:401}),401], [ok({code:401,profile:'private'}),401],
      [ok({code:200,playlists:[],groups:[null],songs:[]}),503], [new Response('private'),503],
    ]) {
      let calls=0;
      assert.deepEqual(await run(method,{cookie,...params},async()=>{ calls++; return response; }),{code});
      assert.equal(calls,1);
    }
  }
});

test('optional refresh failures and unrotated replies keep the original session', async () => {
  for (const refresh of [
    () => new Response('',{status:401}),
    () => ok({code:401,data:{rotated:true,token:rotatedCookie}}),
    () => ok({code:200,data:{rotated:false,token:rotatedCookie}}),
    () => ok({code:200,data:{rotated:true,token:'bad\r\ntoken'}}),
    () => ok({code:200,data:{rotated:true,token:'x'.repeat(64*1024+1)}}),
    () => new Response('malformed'),
    () => {throw new Error('unavailable')},
  ]) {
    const requests=[];
    const daily=await run('qq_daily',{cookie}, async req => {
      const path=new URL(req.url).pathname;
      requests.push([path,req.headers.get('x-qq-session')]);
      return path==='/login/refresh' ? refresh() : ok(sample);
    });
    assert.deepEqual(requests,[['/login/refresh',cookie],['/user/daily-songs',cookie]]);
    assert.deepEqual(daily,sample);
  }
});

test('a stalled refresh cannot block the daily list or replace its session later',async t=>{
  t.mock.timers.enable({apis:['setTimeout']});
  let signal, complete, used;
  const daily=run('qq_daily',{cookie}, async req=>{
    if (req.method==='POST') {
      signal=req.signal;
      return new Promise(resolve=>{complete=resolve});
    }
    used=req.headers.get('x-qq-session');
    return ok(sample);
  });
  t.mock.timers.tick(2000);
  assert.equal(signal.aborted,true);
  assert.deepEqual(await daily,sample);
  assert.equal(used,cookie);
  complete(ok({code:200,data:{rotated:true,token:rotatedCookie}}));
});

test('failed daily requests never return a rotated session',async ()=>{
  for (const code of [401,503]) {
    const daily=await run('qq_daily',{cookie},async req=>req.method==='POST'
      ? ok({code:200,data:{rotated:true,token:rotatedCookie}})
      : new Response('',{status:code}));
    assert.deepEqual(daily,{code});
  }
});

test('rejects unknown operations, missing host secret and malformed state before dispatch',async () => {
  let calls=0;
  const never=async ()=>{calls++;throw new Error('unexpected dispatch')};
  for (const [method,params,code] of [
    ['/user/daily-songs',{},400],
    ['qq_qr_create',{sessionSecret:''},503],
    ['qq_qr_create',{sessionSecret:'short'},503],
    ['qq_qr_check',{key:'x&path=/other'},800],
    ['qq_qr_check',{key:'x'.repeat(256*1024+1)},800],
    ['qq_daily',{},401],
    ['qq_daily',{cookie:'x\r\ninjected'},401],
    ['qq_daily',{cookie:'x'.repeat(64*1024+1)},401],
    ['qq_discover',{kind:'radio',offset:0},401],
    ['qq_radio',{id:'9'},401],
    ['qq_fm',{page:1},401],
    ['qq_discover',{cookie,kind:'unknown',offset:0},400],
    ['qq_discover',{cookie,kind:'radio',offset:-1},400],
    ['qq_discover',{cookie,kind:'playlist',offset:'16'},400],
    ...['0','01','-3','1&other=1','1234567890123456',99].map(id=>['qq_radio',{cookie,id},400]),
    ...[0,101,1.5,'1',null].map(page=>['qq_fm',{cookie,page},400]),
  ]) assert.deepEqual(await run(method,params,never),{code});
  assert.equal(calls,0);
});

test('expired, invalid images, corrupt replies and unauthorized sessions fail closed',async ()=>{
  const check = body=>run('qq_qr_check',{key}, async()=>ok(body));
  assert.deepEqual(await check({code:800,cookie}),{code:800});
  assert.deepEqual(await check({code:803,cookie:'other=private'}),{code:503});
  assert.deepEqual(await check({code:803,cookie:'qqmusic_session='+cookie}),{code:803,cookie});
  for (const qrimg of ['data:image/png;base64,Zm9v','data:image/jpeg;base64,'+png,'https://invalid.example/']) {
    const handler=async req=>ok({code:200,data:req.url.includes('/qr/key?')?{unikey:key}:{qrimg}});
    assert.deepEqual(await run('qq_qr_create',{},handler),{code:503});
  }
  for (const [handler,code] of [
    [async()=>new Response('',{status:401}),401],
    [async()=>ok({code:401,profile:'private'}),401],
    [async()=>ok({code:200,songs:[]}),503],
    [async()=>new Response('private',{status:503}),503],
    [async()=>{throw new Error('mock-private-detail')},503],
  ]) assert.deepEqual(await run('qq_daily',{cookie},handler),{code});
});
