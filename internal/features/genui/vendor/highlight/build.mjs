// Reproduce from the checked-out official GenUI dependency tree. Dev-only;
// no Node/Bun process, network request or browser participates at runtime.
import fs from 'node:fs/promises'
import path from 'node:path'
import {createHash} from 'node:crypto'
import { pathToFileURL, fileURLToPath } from 'node:url'
const here = path.dirname(fileURLToPath(import.meta.url))
const root = path.resolve(here, '../../../../..')
const upstream = path.join(root, '.tmp/dsh-genui/node_modules')
const officialFile = path.join(upstream, '@deepseek-ai/dsh-client-ui-primitives/lib/index.js')
const official = await fs.readFile(officialFile, 'utf8')
const aliasLiteral = official.match(/const LANG_ALIASES = new Map\((\[[\s\S]*?\])\);/)[1]
const aliases = Object.fromEntries(JSON.parse(aliasLiteral.replace(/,\s*\]/g, ']')))
const lazy = official.match(/const LAZY_GRAMMARS = new Map\((\[[\s\S]*?\])\);/)[1]
const modules = new Map([['typescript', 'typescript'], ['shellscript', 'bash'], ['json', 'json']])
for (const match of lazy.matchAll(/\["([^"]+)", \(\) => import\("@shikijs\/langs\/([^"]+)"\)\]/g)) modules.set(match[1], match[2])
if (modules.size < 58 || new Set(Object.values(aliases)).size !== modules.size) throw Error('Incomplete official highlight registry')
const languages = {}, grammars = new Map(), grammarSources = new Map()
for (const [id, module] of modules) {
  const { default: registrations } = await import(pathToFileURL(path.join(upstream, `@shikijs/langs/dist/${module}.mjs`)).href)
  languages[id] = registrations.map(grammar => grammar.name)
  for (const grammar of registrations) {
    const json = JSON.stringify(grammar)
    if (grammars.has(grammar.name) && grammars.get(grammar.name) !== json) throw Error(`Conflicting grammar ${grammar.name}`)
    grammars.set(grammar.name, json)
    const sources=grammarSources.get(grammar.name)||new Set()
    sources.add(`@shikijs/langs/${module}`)
    grammarSources.set(grammar.name,sources)
  }
}
const util = await import(pathToFileURL(path.join(upstream, '@deepseek-ai/dsh-util-code-language/lib/index.js')).href)
const extensions = Object.fromEntries(util.CODE_HIGHLIGHT_EXTENSIONS.map(ext => [ext, aliases[util.languageForPath(`example.${ext}`)]]))
await fs.mkdir(path.join(here, 'grammars'), { recursive: true })
for (const [name, json] of grammars) await fs.writeFile(path.join(here, 'grammars', `${name}.json`), json)
await fs.writeFile(path.join(here, 'registry.json'), JSON.stringify({ source: '@deepseek-ai/dsh-client-ui-primitives', languages, aliases, extensions }, null, 2) + '\n')
// Ahead-of-time conversion uses precisely the official modern engine options.
// regexpu only lowers Unicode sets and modifier groups to equivalent /u syntax;
// original TextMate registrations and capture numbering are preserved.
const {toRegExpDetails}=await import(pathToFileURL(path.join(upstream,'oniguruma-to-es/dist/esm/index.js')).href)
const {default:rewrite}=await import(pathToFileURL(path.join(root,'.tmp/genui-regex-tools/node_modules/regexpu-core/rewrite-pattern.js')).href)
const regexOptions={global:true,hasIndices:true,lazyCompileLength:Infinity,rules:{allowOrphanBackrefs:true,asciiWordBoundaries:true,captureGroup:true,recursionLimit:5,singleline:true}}
const compiled=new Map()
function variants(source){
 let normalized=''
 for(let i=0;i<source.length;i++){if(source[i]==='\\'&&i+1<source.length){const next=source[++i];normalized+=next==='z'?'$(?!\\n)(?<!\\n)':'\\'+next}else normalized+=source[i]}
 const result=new Set([normalized])
 for(const allowA of [true,false])for(const allowG of [true,false]){
  let next=''
  for(let i=0;i<normalized.length;i++){if(normalized[i]==='\\'&&i+1<normalized.length){const escape=normalized[++i];next+='\\'+((escape==='A'&&!allowA)||(escape==='G'&&!allowG)?'\uFFFF':escape)}else next+=normalized[i]}
  result.add(next)
 }
 return result
}
function punctuationEscapes(pattern){
 let result=''
 for(let i=0;i<pattern.length;i++){
  if(pattern[i]!=='\\'||i+1===pattern.length){result+=pattern[i];continue}
  const c=pattern[++i],n=c.charCodeAt(0)
  result+='\\'+(n>=33&&n<=126&&!/[A-Za-z0-9_]/.test(c)&&c!=='\\'?'x'+n.toString(16).padStart(2,'0'):c)
 }
 return result
}
function compile(pattern){
 if(compiled.has(pattern))return compiled.get(pattern)
 let value,details
 try{
  details=toRegExpDetails(pattern,regexOptions)
  // Match the official forgiving policy: retain patterns rejected by the
  // modern native engine as rejected, even if downleveling could fix them.
  new RegExp(details.pattern,details.flags)
 }catch(error){value={error:String(error)}}
 if(!value){
  let flags=details.flags
  // Hex spelling also avoids regjsparser's escaped-punctuation range bug.
  const lowered=rewrite(punctuationEscapes(details.pattern),flags,{unicodeSetsFlag:'transform',modifiers:'transform',onNewFlags:next=>{flags=next}})
  const output=punctuationEscapes(lowered)
  new RegExp(output,flags)
  value={...details,pattern:output,flags}
 }
 compiled.set(pattern,value)
 return value
}
function collect(value,result){
 if(!value||typeof value!=='object')return
 for(const [key,item]of Object.entries(value)){
  if(['match','begin','end','while'].includes(key)&&typeof item==='string')for(const pattern of variants(item))result[pattern]=compile(pattern)
  else collect(item,result)
 }
}
await fs.mkdir(path.join(here,'compiled'),{recursive:true})
if(!process.argv.includes('--metadata-only'))for(const [name,json]of grammars){const patterns={};collect(JSON.parse(json),patterns);await fs.writeFile(path.join(here,'compiled',name+'.json'),JSON.stringify(patterns));console.log('compiled',name,Object.keys(patterns).length)}
const esbuild = await import(pathToFileURL(path.join(upstream, 'esbuild/lib/main.js')).href)
// regexpu's Unicode-property loader uses a computed CommonJS require. Browser
// bundles must retain the complete official data behind lazy static loaders;
// otherwise dynamic TextMate end rules are silently rejected by forgiving mode.
const unicodeRoot=path.join(root,'.tmp/genui-regex-tools/node_modules/regenerate-unicode-properties')
const unicodeLoaders=[]
for(const directory of ['Binary_Property','General_Category','Property_of_Strings','Script','Script_Extensions']){
 for(const file of (await fs.readdir(path.join(unicodeRoot,directory))).sort()){
  if(file.endsWith('.js'))unicodeLoaders.push(`${JSON.stringify(directory+'/'+file.slice(0,-3))}:()=>require(${JSON.stringify('regenerate-unicode-properties/'+directory+'/'+file)})`)
 }
}
const unicodePropertyPlugin={name:'regexpu-unicode-properties',setup(build){build.onLoad({filter:/regexpu-core[\\/]rewrite-pattern\.js$/},async args=>{
 const source=await fs.readFile(args.path,'utf8')
 const dynamic='require(`regenerate-unicode-properties/${ path }.js`)'
 if(source.split(dynamic).length!==2)throw Error('regexpu Unicode loader source changed')
 return {contents:`const __genuiUnicodeProperties={${unicodeLoaders.join(',')}};\n`+source.replace(dynamic,'__genuiUnicodeProperties[path]()'),loader:'js',resolveDir:path.dirname(args.path)}
})}}
const result = await esbuild.build({ entryPoints: [path.join(here, 'entry.mjs')], outfile: path.join(here, 'shiki.bundle.js'), bundle: true, format: 'iife', platform: 'browser', target: 'es2015', define: { 'process.env.VSCODE_TEXTMATE_DEBUG': '""' }, minify: true, legalComments: 'eof', nodePaths: [upstream,path.join(root,'.tmp/genui-regex-tools/node_modules')], plugins:[unicodePropertyPlugin], metafile: true })
const packages = new Map()
for (const input of Object.keys(result.metafile.inputs)) {
  if (!input.replaceAll('\\', '/').includes('/node_modules/')) continue
  const parts = input.replaceAll('\\', '/').split('/node_modules/').pop().split('/')
  const name = parts[0].startsWith('@') ? parts.slice(0, 2).join('/') : parts[0]
  const absolute=path.resolve(input).replaceAll('\\','/')
  packages.set(name,absolute.slice(0,absolute.lastIndexOf('/node_modules/')+14)+name)
}
packages.set('@shikijs/langs', path.join(upstream, '@shikijs/langs'))
const toolsModules=path.join(root,'.tmp/genui-regex-tools/node_modules')
async function addBuildDependency(name){
 if(packages.has(name))return
 const dir=path.join(toolsModules,name)
 const pkg=JSON.parse(await fs.readFile(path.join(dir,'package.json'),'utf8'))
 packages.set(name,dir)
 for(const dependency of Object.keys(pkg.dependencies||{}))await addBuildDependency(dependency)
}
await addBuildDependency('regexpu-core')
const packageSources=[]
let notices = 'Vendored official Shiki JavaScript engine and TextMate grammars.\nGenerated by build.mjs; original code is distributed under the notices below.\n'
for (const [name, dir] of [...packages].sort()) {
  const pkg = JSON.parse(await fs.readFile(path.join(dir, 'package.json'), 'utf8'))
  const files = await fs.readdir(dir)
  const license = files.find(file => /^licen[sc]e(?:[-.].*)?$/i.test(file))
  if (!license) throw Error(`Missing license for bundled ${name}`)
  const licenseText=await fs.readFile(path.join(dir,license),'utf8')
  packageSources.push({name,version:pkg.version,license:pkg.license,licenseFile:license,licenseSHA256:createHash('sha256').update(licenseText).digest('hex'),repository:pkg.repository||null})
  notices += `\n========== ${name}@${pkg.version} ==========\n${licenseText}\n`
}
await fs.writeFile(path.join(here, 'LICENSES.txt'), notices)
const hash=data=>createHash('sha256').update(data).digest('hex')
const grammarProvenance=[]
for(const [name,json]of grammars)grammarProvenance.push({name,sourceModules:[...grammarSources.get(name)].sort(),grammarSHA256:hash(json),compiledSHA256:hash(await fs.readFile(path.join(here,'compiled',name+'.json')))})
await fs.writeFile(path.join(here,'SOURCES.json'),JSON.stringify({source:'official npm dependencies installed with @deepseek-ai/dsh-client-ui-primitives',officialRendererSHA256:hash(official),packages:packageSources,grammars:grammarProvenance,notes:['Original grammar registration JSON including metadata is retained unchanged.','Package notices are preserved; this is not an independent audit of every grammar upstream repository.','Compiled regex data is generated by official oniguruma-to-es modern target and regexpu-core Unicode-set/modifier lowering.']},null,2)+'\n')
console.log(JSON.stringify({ languages: modules.size, aliases: Object.keys(aliases).length, extensions: Object.keys(extensions).length, grammars: grammars.size, packages: packages.size }))
