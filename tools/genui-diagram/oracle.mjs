// Generate expected layouts by executing the ORIGINAL checkout in Node/V8,
// independently of the shipped bundle and Go native bridge.
import { createRequire } from 'node:module'
import { readFile, writeFile } from 'node:fs/promises'
import { createHash } from 'node:crypto'
import { fileURLToPath } from 'node:url'
import path from 'node:path'
import vm from 'node:vm'
const root = fileURLToPath(new URL('../../', import.meta.url))
const require = createRequire(import.meta.url)
const esbuild = require(path.join(root, '.tmp/dsh-genui/node_modules/esbuild'))
const upstream = path.join(root, '.tmp/dsh-genui/src/client')
const result = await esbuild.build({ stdin: { contents: `export {resolveLayout} from './blocks/diagram/layout.ts'; export {wrapNodeText} from './blocks/diagram/geometry.ts'; export {DIAGRAM_KINDS} from './spec.ts';`, resolveDir: upstream }, bundle: true, write: false, platform: 'node', format: 'cjs', target: 'node22' })
const module = { exports: {} }
vm.runInNewContext(result.outputFiles[0].text, { module, exports: module.exports, Intl })
const { resolveLayout, wrapNodeText, DIAGRAM_KINDS } = module.exports
const nodes = Array.from({length:7}, (_,i)=>({id:`n${i}`,label:`节点 ${i+1}`,sub:`service-${i+1}`,type:i===0?'focal':i===3?'store':'backend'}))
const chain = Array.from({length:6}, (_,i)=>({from:`n${i}`,to:`n${i+1}`,label:i%2===0?'NEXT':undefined}))
const branches = [[0,1],[0,2],[0,3],[1,4],[1,5],[3,6]].map(([a,b],i)=>({from:`n${a}`,to:`n${b}`,label:i%2?'YES':'NO'}))
const patterns = [
  ['chain-shuffled', {nodes:[nodes[3],nodes[0],nodes[6],nodes[2],nodes[1],nodes[5],nodes[4]],edges:chain}],
  ['branch-tree', {nodes,edges:branches}],
  ['cycle-self-loop', {nodes,edges:[...chain,{from:'n6',to:'n0',label:'BACK'},{from:'n3',to:'n3',label:'SELF'}]}],
  ['disconnected-noedges', {nodes:nodes.slice(0,5),edges:[]}],
  ['zones-authored-partial', {nodes:nodes.map((n,i)=>({...n,...(i===0?{x:40,y:52}:i===2?{x:376,y:52,w:160,h:80}:i===5?{y:260}: {})})),edges:[{from:'n0',to:'n2',label:'绕过中间节点'},{from:'n2',to:'n5',label:'数据'}],zones:[{label:'SYSTEM',x:16,y:16,w:600,h:336},{label:'WORKER',x:328,y:228,w:260,h:100}]}],
  ['long-labels-duplicates', {nodes:nodes.slice(0,4),edges:[{from:'n0',to:'n1',label:'AUTHENTICATION'},{from:'n0',to:'n1',label:'数据库同步'},{from:'n1',to:'n2',label:'👩‍💻 family 👨‍👩‍👧‍👦'},{from:'n0',to:'n3',label:'LONG RETURN PATH'},{from:'n3',to:'n0',label:'RETURN'}]}],
  ['unicode-graphemes', {nodes:nodes.slice(0,3).map((n,i)=>({...n,label:['Café 👩‍💻 中文组合标签延伸到第二行','🇺🇳 #️⃣ 👨🏽‍💻','क्‍ष 각 👨‍👩‍👧‍👦'][i],sub:'超长技术子标签012345678901234567890',tag:'TRANSACTION'})),edges:[{from:'n0',to:'n1',label:'é 👩‍💻 中文'},{from:'n1',to:'n2',label:'🇨🇳 क्‍ष'}]}],
  ['budget-and-missing-endpoint', {nodes:Array.from({length:12},(_,i)=>({id:`n${i}`,label:`N${i}`})),edges:Array.from({length:16},(_,i)=>({from:`n${i%12}`,to:`n${(i+1)%12}`,label:`E${i}`})),zones:Array.from({length:5},(_,i)=>({label:`Z${i}`,x:i*20,y:i*20,w:100,h:100}))}],
  ['empty', {nodes:[],edges:[]}],
]
const cases=[]
for(const kind of DIAGRAM_KINDS) for(const [name,body] of patterns) {
 const spec={type:'diagram',kind,...body}
 const parents=new Map()
 for(const e of spec.edges??[]) if(!parents.has(e.to))parents.set(e.to,e.from)
 const expected=resolveLayout(spec,id=>parents.get(id))
 const text=expected.nodes.map(({node,box})=>({name:wrapNodeText(node.label,box.w-12,12,2),...(node.sub?{sub:wrapNodeText(node.sub,box.w-12,9,1)[0]}:{}),...(node.tag?{tag:wrapNodeText(node.tag,box.w-18,7,1)[0]}:{})}))
 cases.push({name:`${kind}/${name}`,spec,expected,text})
}
const sourceHashes={}
for(const source of ['blocks/diagram/layout.ts','blocks/diagram/geometry.ts','genui-runtime/limits.ts'])sourceHashes[source]=createHash('sha256').update(await readFile(path.join(upstream,source))).digest('hex')
const target=path.join(root,'internal/features/genui/testdata/advanced_diagram_official_v1.json')
await writeFile(target,JSON.stringify({provenance:{engine:'Node '+process.version,source:'unmodified original .tmp/dsh-genui/src/client',sourceHashes,kinds:DIAGRAM_KINDS},cases},null,2)+'\n')
console.log(JSON.stringify({target,cases:cases.length,kinds:DIAGRAM_KINDS.length,sourceHashes}))
