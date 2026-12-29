'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const discover = require('./discover.cjs');

// Exercise the pinned SDK's public modules but never load its HTTP transport.
const cookie = 'fixture=offline-only';
const pic = 'p2.music.126.net/abcdefghijklmnopqrstuv==/1234.jpg';
const cover = 'https://' + pic;
const rows = count => Array.from({length:count}, (_,i) => ({id:i+1,name:'样例 ' + (i+1)}));
async function run(method,params,fields) {
  const calls = [];
  const reply = await discover({method,params:{cookie,...params}}, async (path,data,opts) => {
    calls.push({path,data,opts});
    return {body:{code:200,...fields,cookie,user:{id:77},private:'ignore'}};
  });
  assert.equal(calls.length,1);
  const {path,data,opts} = calls[0];
  assert.deepEqual(opts.cookie,{fixture:'offline-only'});
  assert.equal(opts.timeout,9000);
  assert.equal(opts.ua,'pc');
  assert.ok(!opts.proxy && !opts.domain);
  return {path,data,reply};
}

test('playlist and radio paginate the returned batch, not repeated requests for page one',async () => {
  for (const [kind,field,endpoint] of [
    ['playlist','recommend','/api/v1/discovery/recommend/resource'],
    ['radio','djRadios','/api/djradio/recommend/v1'],
  ]) {
    const fields = {[field]:rows(19)};
    const first = await run('discover',{kind,offset:0},fields);
    assert.equal(first.path,endpoint);
    assert.deepEqual(first.data,{});
    assert.equal(first.reply.items.length,16);
    const next = await run('discover',{kind,offset:16},fields);
    assert.deepEqual(next.reply.items.map(item => item.id),['17','18','19']);
    const wrap = await run('discover',{kind,offset:32},fields);
    assert.deepEqual(wrap.reply,{...first.reply,wrapped:true});
    assert.deepEqual((await run('discover',{kind,offset:16},{[field]:[]})).reply,{code:200,items:[]});
  }
});

test('retain only public card metadata, canonical image keys and valid IDs',async () => {
  const result = await run('discover',{kind:'playlist'}, {recommend:[
    null,{id:0,name:'无效'},{id:'01',name:'无效'},{id:1.5,name:'无效'},
    {id:9007199254740992,name:'精度丢失'},{id:'1'.repeat(19),name:'超长'},
    {id:1,name:' \n'},{id:2,name:'https://invalid.example/path'},
    {id:'900719925474099312',name:' 合集 ',creator:{nickname:'编辑部',userId:93},
      trackCount:17,picUrl:'http://'+pic+'?token=hidden#private',tracks:rows(3),link:'ignored'},
    {id:'900719925474099312',name:'重复'},
    {id:23,name:'无封面',coverImgUrl:'https://p2.music.126.net.invalid/a.jpg',trackCount:-2},
  ]});
  assert.deepEqual(result.reply,{code:200,items:[
    {id:'900719925474099312',title:'合集',byline:'编辑部',cover,count:17},
    {id:'23',title:'无封面',byline:'',cover:''},
  ]});
  for (const bad of ['https://me@'+pic, 'https://'+pic.replace('net/', 'net:443/'),
    'https://'+pic+'.exe','file://'+pic,'https://'+pic.replace('==/', '==%2F')]) {
    const {reply} = await run('discover',{kind:'radio'}, {djRadios:[{id:4,name:'电台',picUrl:bad}]});
    assert.equal(reply.items[0].cover,'');
  }
});

test('album list and recommended episodes forward offset once; empty pages stay empty',async () => {
  const album = await run('discover',{kind:'album',offset:32},{
    albums:[{id:7,name:' 专辑 ',artists:[{name:'甲'},{name:'乙'}],size:9,picUrl:cover}],
  });
  assert.equal(album.path,'/api/album/new');
  assert.deepEqual(album.data,{offset:32,limit:16,total:true,area:'ALL'});
  assert.deepEqual(album.reply,{code:200,items:[{id:'7',title:'专辑',byline:'甲 / 乙',cover,count:9}]});
  const empty = await run('discover',{kind:'podcast',offset:48},{programs:[]});
  assert.equal(empty.path,'/api/program/recommend/v1');
  assert.equal(empty.data.offset,48);
  assert.equal(empty.data.limit,16);
  assert.deepEqual(empty.reply,{code:200,items:[]});
});

test('station ID and program ID remain distinct from embedded song and DJ IDs',async () => {
  const radio = {id:88,name:'样例电台',dj:{userId:123,nickname:'测试主播'},picUrl:cover,programCount:8};
  const {reply} = await run('discover',{kind:'radio'},{djRadios:[radio]});
  assert.deepEqual(reply,{code:200,items:[{id:'88',title:'样例电台',byline:'测试主播',cover,count:8}]});
  const programs = [{name:'缺少单集 ID',radio,mainSong:{id:4}}, {id:89,name:'单集',radio,mainSong:{id:91},playUrl:'ignored'}];
  const recs = await run('discover',{kind:'podcast',offset:16},{programs});
  const list = await run('discover_programs',{id:'88'},{programs});
  assert.equal(list.path,'/api/dj/program/byradio');
  assert.deepEqual(list.data,{radioId:'88',limit:16,offset:0,asc:false});
  assert.deepEqual(list.reply,{code:200,items:[{id:'89',title:'单集',byline:'样例电台',cover,audioId:'91'}]});
  assert.deepEqual(recs.reply,list.reply);
  assert.equal((await run('discover_programs',{id:'88'},{programs:rows(25)})).reply.items.length,16);
});

test('recommended and station episodes retain one confirmed recording ID and no media URLs',async () => {
  const radio = {id:87,name:'样例电台',radioFeeType:0};
  const programs = [
    {id:1,name:'独立字段',mainTrackId:'900719925474099312'},
    {id:2,name:'嵌套字段',mainSong:{id:92,url:'ignored'}},
    {id:3,name:'两者一致',mainTrackId:93,programFeeType:0,mainSong:{
      id:'93',fee:0,status:0,privilege:{st:0,pl:128000},freeTrialInfo:null,
      freeTrialPrivilege:{resConsumable:false,userConsumable:false,cannotListenReason:null},
    }},
    {id:4,name:'缺少音轨',audioId:'123'},
    {id:5,name:'字段冲突',mainTrackId:95,mainSong:{id:96}},
    {id:6,name:'无效的嵌套字段',mainTrackId:96,mainSong:{id:'01'}},
    {id:7,name:'无效的独立字段',mainTrackId:'7/8',mainSong:{id:97}},
    {id:8,name:'超出精度',mainTrackId:9007199254740992},
    {id:8,name:'保留首项',mainTrackId:98},
  ].map(row => ({...row,radio,playUrl:'ignored',mp3Url:'ignored'}));
  const expected = programs.slice(0,8).map(({id,name}) => ({id:String(id),title:name,byline:radio.name,cover:''}));
  expected[0].audioId = '900719925474099312';
  expected[1].audioId = '92';
  expected[2].audioId = '93';
  for (const [method,params] of [['discover',{kind:'podcast',offset:32}],['discover_programs',{id:'87'}]]) {
    const {reply,data} = await run(method,params,{programs});
    assert.deepEqual(reply,{code:200,items:expected});
    assert.equal(data.offset,params.offset ?? 0);
    assert.equal(data.limit,16);
  }
  const {reply} = await run('discover',{kind:'radio'},{djRadios:[{...radio,mainTrackId:'99'}]});
  assert.deepEqual(reply.items,[{id:'87',title:radio.name,byline:'',cover:''}]);
});

test('a standard-quality track can be checked for playback without overriding program or trial restrictions',async () => {
  const mainSong = {id:911,fee:8,privilege:{fee:8,st:0,pl:128000}};
  const programs = [
    {},{programFeeType:1},{radio:{radioFeeType:1}},{fee:8},{radio:{fee:8}},
    {mainSong:{...mainSong,freeTrialInfo:{}}},{mainSong:{...mainSong,privilege:{fee:8,pl:0}}},
    {mainSong:{...mainSong,privilege:{fee:1}}},{mainSong:{...mainSong,price:8}},
  ].map((row,i) => ({id:611+i,name:'节目 '+i,mainTrackId:911,mainSong,...row}));
  for (const [method,params] of [['discover',{kind:'podcast'}],['discover_programs',{id:'87'}]]) {
    const {reply} = await run(method,params,{programs});
    assert.equal(reply.items.length,programs.length);
    assert.equal(reply.items[0].audioId,'911');
    assert.ok(reply.items.slice(1).every(item => !Object.hasOwn(item,'audioId')));
  }
});

test('paid, unavailable and trial episodes remain in order without recording IDs',async () => {
  const blocked = [
    {programFeeType:1},{price:99},{needPay:true},{radio:{radioFeeType:1}},
    {mainSong:{id:42,fee:1}},{mainSong:{id:42,status:-1}},{mainSong:{id:42,privilege:{st:-200}}},
    {canPlay:false},{restricted:true},{privilege:{toast:true}},{mainSong:{id:42,privilege:{pl:0}}},
    {freeTrialInfo:{start:0,end:30}},{mainSong:{id:42,freeTrialPrivilege:{resConsumable:true}}},
    {freeTimeTrialPrivilege:{userConsumable:true}},{mainSong:{id:42,freeTrialInfo:{}}},{isTrial:true},
  ];
  const programs = blocked.map((fields,i) => ({id:i+1,name:'单集 '+i,mainTrackId:42,...fields}));
  programs.push({id:17,name:'下一页',mainTrackId:42});
  for (const [method,params] of [['discover',{kind:'podcast'}],['discover_programs',{id:'87'}]]) {
    const {reply} = await run(method,params,{programs});
    assert.deepEqual(reply,{code:200,items:programs.slice(0,16).map(row => ({
      id:String(row.id),title:row.name,byline:'',cover:'',
    }))});
  }
});

test('album and personal FM only return ordered, deduplicated daily song metadata',async () => {
  for (const [method,params,field,endpoint,limit] of [
    ['discover_album',{id:'900719925474099333'},'songs','/api/v1/album/900719925474099333',256],
    ['discover_fm',{},'data','/api/v1/radio/get',30],
  ]) {
    const song = {id:7,name:' 样例 ',artists:[{name:'甲',id:1},null,{name:'乙'}],url:'ignored',album:{id:99}};
    const r = await run(method,params,{[field]:[{},song,song,{id:8,name:'样例二',ar:[{name:'丙'}]}]});
    assert.equal(r.path,endpoint);
    assert.deepEqual(r.data,{});
    assert.deepEqual(r.reply,{code:200,data:{dailySongs:[
      {id:'7',name:'样例',ar:[{name:'甲'},{name:'乙'}]},{id:'8',name:'样例二',ar:[{name:'丙'}]},
    ]}});
    assert.equal((await run(method,params,{[field]:rows(270)})).reply.data.dailySongs.length,limit);
  }
});

test('invalid parameters never reach the SDK transport; errors are reduced to a status',async () => {
  let calls = 0;
  const reject = async () => {calls++;throw Error('must not execute');};
  for (const params of [{kind:'constructor'},{kind:'__proto__'},{kind:'radio',proxy:'invalid'},
    {kind:'album',offset:-1},{kind:'album',offset:10001},{kind:'podcast',offset:1.1},{kind:'podcast',offset:'0'}]) {
    assert.deepEqual(await discover({method:'discover',params:{cookie,...params}},reject),{code:503});
  }
  for (const method of ['discover_album','discover_programs']) {
    for (const id of ['-4','1?x','001',0,1,'1'.repeat(19),['1'],null]) {
      assert.deepEqual(await discover({method,params:{cookie,id}},reject),{code:503});
    }
  }
  for (const raw of ['',null,'a=b\n','a='+'x'.repeat(65536)]) {
    assert.deepEqual(await discover({method:'discover_fm',params:{cookie:raw}},reject),{code:301});
  }
  assert.equal(calls,0);
  const input = {method:'discover_fm',params:{cookie}};
  assert.deepEqual(await discover(input,async () => ({body:{code:200,data:null,cookie}})),{code:503});
  assert.deepEqual(await discover(input,async () => ({body:{code:401,cookie}})),{code:301});
  assert.deepEqual(await discover(input,async () => {throw {body:{code:301,cookie}};}),{code:301});
  assert.deepEqual(await discover(input,async () => {throw Error(cookie);}),{code:503});
});
