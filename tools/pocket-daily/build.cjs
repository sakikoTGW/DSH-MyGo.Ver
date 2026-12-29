'use strict';
const esbuild = require('esbuild');
const fs=require('node:fs');
const path=require('node:path');
const zlib=require('node:zlib');
const target=process.argv[2] || './out';
fs.mkdirSync(target,{recursive:true});
esbuild.build({
 entryPoints:['provider.cjs'],bundle:true,write:false,minify:true,
 format:'cjs',platform:'node',target:'node22',legalComments:'inline',metafile:true,
 plugins:[{name:'no-pac',setup(build){
    // Optional browser-only SDK features are unavailable in the native worker.
    // Login and recommendation metadata must work without a DOM. Fail if that changes.
    build.onResolve({filter:/^jsdom$/},()=>({path:'no-dom',namespace:'no-dom'}));
    build.onLoad({filter:/.*/,namespace:'no-dom'},()=>({contents:'class Unavailable { constructor(){ throw new Error("Browser API unavailable") } } module.exports={JSDOM:Unavailable, VirtualConsole:Unavailable}'}));
    // The adapter never accepts proxy configuration. Omit the PAC evaluator.
    build.onResolve({filter:/^pac-proxy-agent$/},()=>({path:'no-pac',namespace:'no-pac'}));
    build.onLoad({filter:/.*/,namespace:'no-pac'},()=>({contents:'module.exports={PacProxyAgent:class{constructor(){throw new Error("PAC unsupported")}}}'}));
 }}]
}).then(build=>{
 const packages=new Set();
 for(const [file,meta] of Object.entries(build.metafile.outputs['provider.js']?.inputs||Object.values(build.metafile.outputs)[0].inputs)){
   if(!meta.bytesInOutput || !file.includes('node_modules/'))continue;
   let dir=path.dirname(file);
   while(dir!=='.' && !fs.existsSync(path.join(dir,'package.json'))) dir=path.dirname(dir);
   if (dir.endsWith('qq-music-api/dist')) dir=path.dirname(dir);
   if(dir!=='.')packages.add(dir);
 }
 const notices = [];
 for(const dir of [...packages].sort()) {
   const {name,version,license} = JSON.parse(fs.readFileSync(path.join(dir,'package.json')));
   if (!['MIT','(BSD-3-Clause OR GPL-2.0)'].includes(license)) throw Error('Review license: '+name);
   const read = file => fs.readFileSync(path.join(dir,file),'utf8').replace(/\r\n/g,'\n').trim();
   const files = fs.readdirSync(dir).filter(n=>/^(licen[cs]e|attribution|notice)(\..*)?$/i.test(n));
   let body = files.map(read).join('\n\n');
   if (!body && ['agent-base','https-proxy-agent'].includes(name)) {
     body = read('README.md').match(/\(The MIT License\)[\s\S]*?SOFTWARE\./)?.[0];
   }
   if (!body || body.length < 220) throw Error('No license: '+name);
   notices.push(name+' '+version+' ('+(name==='node-forge'?'BSD-3-Clause':license)+')\n\n'+body);
 }
 console.log('Embedded packages:', notices.length);
 fs.writeFileSync(path.join(target,'THIRD-PARTY-NOTICES.txt'),notices.join('\n\n==================================================\n\n')+'\n');
 const buf=zlib.gzipSync(build.outputFiles[0].contents,{level:9});
 console.log('unpacked',build.outputFiles[0].contents.length,'gzip',buf.length);
 fs.writeFileSync(path.join(target,'provider.cjs.gz'),buf);

}).catch(e=>{console.error(e);process.exitCode=1});
