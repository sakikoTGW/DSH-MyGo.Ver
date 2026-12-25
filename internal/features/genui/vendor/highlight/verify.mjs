// Generate independent token fixtures with the unmodified official JS engine
// running in Node, including its automatically selected modern RegExp target.
import fs from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
const here = path.dirname(fileURLToPath(import.meta.url))
const upstream = path.resolve(here, '../../../../../.tmp/dsh-genui/node_modules')
const load = name => import(pathToFileURL(path.join(upstream, name)).href)
const {createHighlighterCoreSync,createCssVariablesTheme}=await load('@shikijs/core/dist/index.mjs')
const {createJavaScriptRegexEngine,defaultJavaScriptRegexConstructor}=await load('@shikijs/engine-javascript/dist/index.mjs')
const registry=JSON.parse(await fs.readFile(path.join(here,'registry.json'),'utf8'))
const samples=JSON.parse(await fs.readFile(path.join(here,'samples.json'),'utf8'))
if(Object.keys(samples).sort().join()!==Object.keys(registry.languages).sort().join())throw Error('Samples must cover every official language')
const target=process.argv[2]
// Node 24.12.0/V8's RegExp tier-up loses scoped ignore-case matches after the
// C++ grammar workload. The unchanged official engine is the oracle, with its
// regex interpreter selected explicitly so the fixture records regex semantics
// rather than that JIT defect. Cold SQL and --no-regexp-tier-up independently
// agree with this mode; do not hand-edit tokens to follow a broken JIT result.
if(!target&&!process.execArgv.includes('--regexp-interpret-all'))throw Error('Generate the official oracle with node --regexp-interpret-all verify.mjs (V8 scoped-modifier tier-up defect)')
const failures=[]
const constructions={}
let currentLanguage=''
const engine=createJavaScriptRegexEngine({forgiving:true,regexConstructor:pattern=>{try{const regex=defaultJavaScriptRegexConstructor(pattern,{...(target?{target}:{}),lazyCompileLength:Number.POSITIVE_INFINITY});constructions[pattern]={pattern:regex.source,flags:regex.flags,options:regex.rawOptions};const exec=regex.exec;regex.exec=function(text){try{return exec.call(this,text)}catch(error){failures.push({stage:'exec',lang:currentLanguage,pattern,error:String(error)});throw error}};return regex}catch(error){failures.push({stage:'construct',lang:currentLanguage,pattern,error:String(error)});throw error}}})
const highlighter=createHighlighterCoreSync({themes:[createCssVariablesTheme({name:'css-variables',variablePrefix:'--shiki-',fontStyle:true})],langs:[],engine})
const fixtures=[]
for(const [lang,names] of Object.entries(registry.languages)){
 currentLanguage=lang
 const grammars=await Promise.all(names.map(async name=>JSON.parse(await fs.readFile(path.join(here,'grammars',name+'.json'),'utf8'))))
 highlighter.loadLanguageSync(grammars)
 const code=samples[lang]
 const lines=highlighter.codeToTokensBase(code,{lang,theme:'css-variables',tokenizeMaxLineLength:1000,tokenizeTimeLimit:0}).map(tokens=>tokens.map(({content,color,fontStyle=0})=>({content,color,fontStyle})))
 fixtures.push({lang,code,lines})
 console.log(`${lang}: ${lines.reduce((count,line)=>count+line.length,0)} official tokens`)
}
if(target){
 const expected=JSON.parse(await fs.readFile(path.join(here,'fixtures.json'),'utf8'))
 for(let i=0;i<fixtures.length;i++)if(JSON.stringify(fixtures[i])!==JSON.stringify(expected[i]))console.error(`Target ${target} differs: ${fixtures[i].lang}`)
}else{
 await fs.writeFile(path.join(here,'fixtures.json'),JSON.stringify(fixtures,null,2)+'\n')
 const pkg=JSON.parse(await fs.readFile(path.join(upstream,'@shikijs/core/package.json'),'utf8'))
 await fs.writeFile(path.join(here,'fixtures-source.json'),JSON.stringify({engine:'unmodified official @shikijs/engine-javascript',shikiVersion:pkg.version,nodeVersion:process.version,v8Version:process.versions.v8,execArgv:process.execArgv,regexTarget:'automatically selected modern target',languages:fixtures.length,reason:'V8 RegExp tier-up incorrectly rejects scoped ignore-case SQL COUNT after preceding C++ grammar work; interpreter mode, disabled tier-up, and cold original SQL agree on the match. Grammar and official constructor are unchanged.'},null,2)+'\n')
}
if(target){await fs.writeFile(path.resolve(here,'../../../../../.tmp/shiki-'+target+'-conversion-errors.json'),JSON.stringify(failures,null,2));await fs.writeFile(path.resolve(here,'../../../../../.tmp/shiki-'+target+'-constructed.json'),JSON.stringify(constructions))}
console.log(JSON.stringify({languages:fixtures.length,tokens:fixtures.reduce((count,f)=>count+f.lines.reduce((n,line)=>n+line.length,0),0)}))
