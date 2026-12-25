import { chromium } from '../../.tmp/genui-test/node_modules/playwright-core/index.mjs'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import path from 'node:path'
import { createHash } from 'node:crypto'

const origin='http://127.0.0.1:3093'
const out=path.resolve(process.env.GENUI_CONTROL_PROOF_DIR || '.tmp/genui-control-proof/current')
const sha=bytes=>createHash('sha256').update(bytes).digest('hex')
const planPath=path.join(out,'plan.json')
const plan=JSON.parse(await fs.readFile(planPath,'utf8'))
const imageAnchors=process.env.GENUI_CONTROL_SUITE==='image-anchors'
const interactions=process.env.GENUI_CONTROL_SUITE==='interactions'
if(interactions)assert.ok(plan.length>=10&&new Set(plan.map(scenario=>scenario.name)).size===plan.length,'at least ten distinct component workflows are required')
else assert.equal(plan.length,imageAnchors?12:4,imageAnchors?'all twelve source-ratio and width cases are required':'two real component workflows at two widths are required')
if(!interactions)assert.equal(new Set(plan.map(scenario=>scenario.name)).size,plan.length,'scenario names must be unique')
assert.deepEqual([...new Set(plan.map(scenario=>scenario.width))].sort((a,b)=>a-b),[390,648],'both real host widths are required')
if(imageAnchors){for(const type of ['image','compare'])assert.equal(plan.filter(scenario=>scenario.type===type).length,6,`${type}: all three ratios at both widths are required`)}
const wasm=await fs.readFile('.tmp/genui-catalog/native.wasm')
const response=await fetch(`${origin}/native.wasm`)
assert.ok(response.ok)
assert.equal(sha(Buffer.from(await response.arrayBuffer())),sha(wasm),'served canvas differs from current build')
const report={startedAt:new Date().toISOString(),artifacts:{wasm:sha(wasm),plan:sha(await fs.readFile(planPath)),catalog:sha(await fs.readFile('internal/features/genui/catalog.json')),verifier:sha(await fs.readFile(new URL(import.meta.url)))},cases:[],errors:[],warnings:[]}
const browser=await chromium.launch({executablePath:'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',headless:true,args:['--enable-webgl','--ignore-gpu-blocklist','--enable-unsafe-swiftshader']})
const settle=async page=>page.evaluate(async()=>{
 const canvas=document.querySelector('#control-proof canvas');let last='',stable=0;
 for(let i=0;i<180;i++){await new Promise(requestAnimationFrame);const value=canvas.toDataURL();stable=last===value?stable+1:0;last=value;if(stable>=6)return}
 throw Error('native control did not settle')
})
const sample=async(canvas,{points=[],regions=[]})=>canvas.evaluate((canvas,{points,regions})=>{
 const copy=document.createElement('canvas');copy.width=canvas.width;copy.height=canvas.height;const ctx=copy.getContext('2d');ctx.drawImage(canvas,0,0)
 const sx=canvas.width/canvas.clientWidth,sy=canvas.height/canvas.clientHeight,data=ctx.getImageData(0,0,copy.width,copy.height).data
 return {points:points.map(({x,y})=>{const i=(Math.floor(y*sy)*copy.width+Math.floor(x*sx))*4;return [...data.slice(i,i+4)]}),regions:regions.map(rect=>{let ink=0;for(let y=Math.ceil(rect.Y*sy);y<Math.floor((rect.Y+rect.H)*sy);y++)for(let x=Math.ceil(rect.X*sx);x<Math.floor((rect.X+rect.W)*sx);x++){const i=(y*copy.width+x)*4;if(data[i]<120&&data[i+1]<140&&data[i+2]<170)ink++}return {bounds:rect,darkInk:ink}})}
},{points,regions})
try{
 for(const scenario of plan){
  const context=await browser.newContext({viewport:{width:1440,height:1000},deviceScaleFactor:1,locale:'en-US',permissions:['clipboard-read','clipboard-write']})
  const page=await context.newPage()
  page.on('pageerror',e=>report.errors.push({scenario:scenario.name,error:e.stack||e.message}))
  page.on('console',m=>{if(m.type()==='error')report.errors.push({scenario:scenario.name,error:m.text()});if(m.type()==='warning')report.warnings.push({scenario:scenario.name,error:m.text()})})
  await page.goto(`${origin}/components.html`,{waitUntil:'load'})
  await page.waitForFunction(()=>window.genuiNative&&window.genuiCompare,null,{timeout:120000})
  await page.locator('#search').fill('does-not-match-any-component')
  await page.evaluate(scenario=>{
   const host=document.createElement('div');host.id='control-proof';host.style.cssText=`position:fixed;left:0;top:0;width:${scenario.width}px;height:${scenario.height}px;z-index:999;background:#f8fafc`;document.body.append(host)
   const output=document.createElement('output');output.id='action-native-control-proof';output.hidden=true;document.body.append(output)
   window.controlEvents=[];window.addEventListener('genui-native-action',e=>{const detail=JSON.parse(e.detail);if(detail.host==='control-proof')controlEvents.push(detail.action)})
   const status=genuiNative.mount(host.id,JSON.stringify(scenario.spec));if(status!=='mounted')throw Error(status)
  },scenario)
  await page.waitForFunction(()=>document.getElementById('control-proof').dataset.ready==='true')
  const canvas=page.locator('#control-proof canvas');await settle(page)
  if(scenario.type==='mermaid'){
   const anchor=scenario.steps[0]
   const probe={X:anchor.x-26,Y:anchor.y-13,W:52,H:26}
   let rendered=false
   for(let i=0;i<100&&!rendered;i++){
    await page.waitForTimeout(200)
    rendered=(await sample(canvas,{regions:[probe]})).regions[0].darkInk>2
   }
   assert.ok(rendered,'mermaid canvas never painted its zoom chip')
   await settle(page)
  }
  const record={name:scenario.name,type:scenario.type,width:scenario.width,height:scenario.height,steps:[]};report.cases.push(record)
  const defaultFile=path.join(out,`${scenario.name}-00-default.png`)
  record.default={screenshot:defaultFile,sha256:sha(await canvas.screenshot({path:defaultFile}))}
  record.previousSha=record.default.sha256
  if(scenario.tool){
    const geometry=await sample(canvas,{points:[{x:scenario.tool.X+scenario.tool.W/2,y:scenario.tool.Y+2}]})
    assert.ok(geometry.points[0].slice(0,3).every(value=>value>190),`${scenario.name}: expand tool missed actual source pixels`)
    record.anchorProbe=geometry
   }
   if(scenario.beforeLabel){
    const geometry=await sample(canvas,{regions:[scenario.beforeLabel,scenario.afterLabel,scenario.beforeCaption,scenario.afterCaption]})
    for(const region of geometry.regions)assert.ok(region.darkInk>4,`${scenario.name}: authored label/caption missing at the actual source edge`)
    record.anchorProbe=geometry
   }
   if(scenario.roundedSurface){
   record.roundedSurface=await canvas.evaluate((canvas,{rect,radius})=>{
    const copy=document.createElement('canvas');copy.width=canvas.width;copy.height=canvas.height;const ctx=copy.getContext('2d');ctx.drawImage(canvas,0,0)
    const sx=canvas.width/canvas.clientWidth,sy=canvas.height/canvas.clientHeight,data=ctx.getImageData(0,0,copy.width,copy.height).data
    let leaked=0,inside=0
    for(let y=Math.ceil(rect.Y*sy);y<Math.floor((rect.Y+rect.H)*sy);y++)for(let x=Math.ceil(rect.X*sx);x<Math.floor((rect.X+rect.W)*sx);x++){
     const i=(y*copy.width+x)*4;if(data[i+2]<=data[i]+35||data[i+2]<=data[i+1]+10)continue
     const dx=Math.min((x+.5)/sx-rect.X,rect.X+rect.W-(x+.5)/sx),dy=Math.min((y+.5)/sy-rect.Y,rect.Y+rect.H-(y+.5)/sy)
     if(dx<radius&&dy<radius&&(radius-dx)**2+(radius-dy)**2>(radius+1)**2)leaked++;else inside++
    }
    return {bounds:rect,radius,accentOutside:leaked,accentInside:inside}
   },{rect:scenario.roundedSurface,radius:scenario.radius})
   assert.equal(record.roundedSurface.accentOutside,0,`${scenario.name}: GPU trend escaped rounded surface`)
   assert.ok(record.roundedSurface.accentInside>50,`${scenario.name}: trend was hidden instead of clipped`)
  }
  for(const [index,step] of scenario.steps.entries()){
   if(step.kind==='click')await canvas.click({position:{x:step.x,y:step.y}})
   else if(step.kind==='move'){const box=await canvas.boundingBox();await page.mouse.move(box.x+step.x,box.y+step.y)}
   else if(step.kind==='key')await page.keyboard.press(step.value)
   else if(step.kind==='type')await page.keyboard.type(step.value)
   else if(step.kind!=='probe')throw Error(`unsupported operation ${step.kind}`)
   if(step.events>0)await page.waitForFunction(n=>window.controlEvents.length>=n,step.events)
   await settle(page)
   const events=await page.evaluate(()=>controlEvents)
   assert.equal(events.length,step.events,`${scenario.name}/${step.name}: host event count`)
   if(step.action)assert.deepEqual(events.at(-1),step.action,`${scenario.name}/${step.name}: actual host action and form`)
   let calendarProbe=null
   if(step.calendarProbe){
    calendarProbe=await canvas.evaluate((canvas,rect)=>{
     const copy=document.createElement('canvas');copy.width=canvas.width;copy.height=canvas.height;const ctx=copy.getContext('2d');ctx.drawImage(canvas,0,0)
     const sx=canvas.width/canvas.clientWidth,sy=canvas.height/canvas.clientHeight
     const data=ctx.getImageData(Math.ceil(rect.X*sx),Math.ceil(rect.Y*sy),Math.max(1,Math.floor(rect.W*sx)),Math.max(1,Math.floor(rect.H*sy))).data
     let dark=0;for(let i=0;i<data.length;i+=4)if(data[i]+data[i+1]+data[i+2]<570&&data[i+3]>200)dark++
     return {darkPixels:dark,visible:dark>4}
    },step.calendarProbe)
    assert.equal(calendarProbe.visible,step.calendarOpen,`${scenario.name}/${step.name}: real calendar visibility`)
   }
   let modalProbe=null,pixelProbe=null
    if(step.closeButton){
     modalProbe=(await sample(canvas,{regions:[step.closeButton]})).regions[0]
     assert.equal(modalProbe.darkInk>4,step.modalOpen,`${scenario.name}/${step.name}: actual lightbox close control visibility`)
    }
    if(step.pixelProbe){
     pixelProbe=(await sample(canvas,{points:[step.pixelProbe]})).points[0]
     step.pixelProbe.expected.forEach((value,i)=>assert.ok(Math.abs(pixelProbe[i]-value)<=2,`${scenario.name}/${step.name}: actual before/after source pixels ${pixelProbe}`))
    }
    let inkProbe=null,clipboard=null
   if(step.inkProbe){
    inkProbe=(await sample(canvas,{regions:[step.inkProbe]})).regions[0]
    assert.equal(inkProbe.darkInk>4,step.inkVisible,`${scenario.name}/${step.name}: rendered content visibility`)
   }
   if(step.clipboard!==undefined){
    clipboard=await page.evaluate(()=>navigator.clipboard.readText())
    assert.equal(clipboard.replace(/\r\n/g,'\n'),step.clipboard,`${scenario.name}/${step.name}: native clipboard`)
   }
   const file=path.join(out,`${scenario.name}-${String(index+1).padStart(2,'0')}-${step.name}.png`)
   const pixels=await canvas.screenshot({path:file})
   const digest=sha(pixels)
   if(step.changed!==undefined)assert.equal(digest!==record.previousSha,step.changed,`${scenario.name}/${step.name}: real canvas change`)
   record.previousSha=digest
   record.steps.push({name:step.name,input:{kind:step.kind,x:step.x,y:step.y,value:step.value},events:events.length,action:events.at(-1)||null,calendarProbe,modalProbe,pixelProbe,inkProbe,clipboard,changed:step.changed??null,screenshot:file,sha256:digest})
  }
  await page.evaluate(()=>genuiNative.unmount('control-proof'));await page.close();await context.close()
 }
 if(plan.some(scenario=>scenario.type==='choices')){
 const page=await browser.newPage({viewport:{width:1440,height:1000},locale:'en-US'})
 page.on('pageerror',e=>report.errors.push({scenario:'official-choices',error:e.message}))
 page.on('console',m=>{if(m.type()==='error')report.errors.push({scenario:'official-choices',error:m.text()})})
 await page.goto(`${origin}/components.html`,{waitUntil:'load'});await page.waitForFunction(()=>window.genuiReference&&window.genuiCompare,null,{timeout:120000})
 await page.locator('#search').fill('choices');await page.evaluate(()=>genuiCompare.mountType('choices'))
 const official=page.locator('#official-choices')
 await official.getByText('沿途浏览',{exact:true}).click()
 await official.getByRole('button',{name:'开始阅读',exact:true}).click()
 await page.waitForFunction(()=>document.getElementById('action-official-choices').textContent.includes('catalog_verification_choose'))
 const action=JSON.parse(await page.locator('#action-official-choices').textContent())
 assert.equal(action.action,'catalog_verification_choose')
 assert.ok(JSON.stringify(action.payload).includes('沿途浏览'),'official grouped choice must deliver the selected option')
 const screenshot=path.join(out,'choices-official-submitted.png');await page.locator('#row-choices').screenshot({path:screenshot});report.officialChoice={action,screenshot}
 await page.close()
 }
 assert.deepEqual(report.errors,[])
 assert.deepEqual(report.warnings,[])
 report.passed=true
}catch(e){report.failure=e.stack||String(e);report.passed=false;process.exitCode=1}finally{await browser.close();report.completedAt=new Date().toISOString();await fs.writeFile(path.join(out,'results.json'),JSON.stringify(report,null,2))}
console.log(JSON.stringify({passed:report.passed,scenarios:report.cases.length,operations:report.cases.reduce((sum,c)=>sum+c.steps.length,0),officialChoice:report.officialChoice,errors:report.errors,warnings:report.warnings,failure:report.failure,output:out},null,2))
