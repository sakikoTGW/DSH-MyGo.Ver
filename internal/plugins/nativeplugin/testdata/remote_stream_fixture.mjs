const { Service: NativeStreamService } = await import(officialModule(runtimeRoot, "cordis"));
const { bindTypertRemote } = await import(officialModule(runtimeRoot, "dsh-typert-protocol"));
const { createTypertRemoteInfo } = await import(officialModule(runtimeRoot, "dsh-typert-protocol", "lib/types/remote-info.js"));
const { scopeOf: nativeStreamScopeOf } = await import(officialModule(runtimeRoot, "dsh-scope"));
const { pathToFileURL: nativeStreamFileURL } = await import("node:url");
const { createRequire: nativeStreamRequire } = await import("node:module");
const { z: nativeStreamZ } = await import(nativeStreamFileURL(nativeStreamRequire(officialModule(runtimeRoot, "dsh-typert-protocol")).resolve("zod")).href);
const nativeStreamRecords = new Map();
function nativeStreamRecord(key) {
 let record = nativeStreamRecords.get(key);
 if (!record) { record={opened:0,pulls:0,returned:0,aborted:0,abortReason:undefined,abortReasonName:undefined};nativeStreamRecords.set(key,record); }
 return record;
}
class NativeStreamFixture extends NativeStreamService {
 constructor(ctx) { super(ctx,"nativeStreamFixture");this.typertRemote=bindTypertRemote(this,"nativeStreamFixture",{namespace:"streamFixture"}); }
 sequence(request,signal) {
  const record=nativeStreamRecord(request.key);record.opened++;
  let index=0,abort;
  signal.addEventListener("abort",()=>{record.aborted++;record.abortReason=signal.reason;record.abortReasonName=signal.reason?.name;abort?.();},{once:true});
  return {[Symbol.asyncIterator](){return {
   next(){record.pulls++;if(signal.aborted)return Promise.reject(signal.reason);if(request.block)return new Promise((resolve,reject)=>{abort=()=>reject(signal.reason)});if(index >= (request.count??4))return Promise.resolve({done:true});return Promise.resolve({done:false,value:{sequence:index++,key:request.key,hasExtra:Object.hasOwn(request,"extra")}})},
   return(){record.returned++;return Promise.resolve({done:true})}
  }}};
 }
 contextSequence(request,signal) { nativeStreamRecord(request.key).scope=nativeStreamScopeOf(this.ctx)?.id;return this.sequence(request,signal); }
 wait(request,signal) { const record=nativeStreamRecord(request.key);record.opened++;return new Promise((resolve,reject)=>{if(signal.aborted){record.aborted++;reject(signal.reason);return}signal.addEventListener("abort",()=>{record.aborted++;record.abortReason=signal.reason;record.abortReasonName=signal.reason?.name;reject(signal.reason)},{once:true})}); }
 business(request) { return {ok:false,error:{code:"business/declined"},nested:request}; }
 stats(key) { return {...nativeStreamRecord(key)}; }
 presence(kind) {
  if(kind === "undefined") return undefined;
  if(kind === "null") return null;
  return {absent:undefined,present:null,items:[undefined,null],ordinary:{type:"undefined",undefined:[{path:["value"]}],binary:[{path:["value"],type:"Uint8Array",encoding:"base64",byteLength:0}]},bytes:Uint8Array.of(0,127,255)};
 }
 async *presenceStream(signal) { signal.throwIfAborted();yield undefined;yield null;yield this.presence("nested"); }
 duplex(request,signal) {
  const uplink=this.ctx.invocation.uplink();
  return (async function*(){for await(const item of uplink){yield {echo:item}}})();
 }
}
await root.plugin(NativeStreamFixture);
await root.agents.create({sessionId:"native-remote-stream-scope"});
const nativeStreamInput=nativeStreamZ.object({key:nativeStreamZ.string(),count:nativeStreamZ.number().optional(),block:nativeStreamZ.boolean().optional()});
const nativeStreamCodec=(schema)=>({mode:"strict",typeSymbol:"@fixture/native-remote-stream#Wire",create:()=>schema});
const nativeStreamMethods={};
for(const method of ["sequence","contextSequence","wait","business","duplex"]){
 nativeStreamMethods["streamFixture/"+method]={service:"nativeStreamFixture",invocation:method==="contextSequence"?{kind:"context",context:"agent",wire:"agentId",codec:{mode:"src-json"}}:{kind:"direct"},parameters:[{name:"request",source:"json",codec:nativeStreamCodec(nativeStreamInput)}],result:{mode:"src-json"},...(method==="wait"||method==="business"?{}:{mode:"stream"}),...(method==="business"?{}:{cancellation:{parameter:"signal"}}),...(method==="duplex"?{uplink:{codec:nativeStreamCodec(nativeStreamZ.string())}}:{})};
}
nativeStreamMethods["streamFixture/stats"]={service:"nativeStreamFixture",invocation:{kind:"direct"},parameters:[{name:"key",source:"json",codec:nativeStreamCodec(nativeStreamZ.string())}],result:{mode:"src-json"}};
const nativePresenceResult=nativeStreamZ.union([nativeStreamZ.undefined(),nativeStreamZ.null(),nativeStreamZ.object({}).passthrough()]);
nativeStreamMethods["streamFixture/presence"]={service:"nativeStreamFixture",invocation:{kind:"direct"},parameters:[{name:"kind",source:"json",codec:nativeStreamCodec(nativeStreamZ.string())}],result:nativeStreamCodec(nativePresenceResult)};
nativeStreamMethods["streamFixture/presenceStream"]={service:"nativeStreamFixture",invocation:{kind:"direct"},parameters:[],result:nativeStreamCodec(nativePresenceResult),mode:"stream",cancellation:{parameter:"signal"}};
const nativeStreamInfo=createTypertRemoteInfo({package:"@fixture/native-remote-stream",methods:nativeStreamMethods},nativeStreamZ);
root.typert.register({package:nativeStreamInfo.package,face:"host",schemas:[],model:{services:[],events:[],objects:[]},invocations:nativeStreamInfo.descriptors});
