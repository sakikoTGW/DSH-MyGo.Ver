// Render a self-contained comparison in a headless browser. Only the two
// numeric CSV exports next to this file are used, no remote assets.
import { readFileSync, writeFileSync, mkdtempSync } from 'node:fs'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { join } from 'node:path'
import { tmpdir } from 'node:os'
import { execFileSync } from 'node:child_process'
const read = name => {
  const [fields, ...rows] = readFileSync(new URL(name, import.meta.url), 'utf8').trim().split(/\r?\n/)
  const keys = fields.split(',')
  return rows.map(row => {
    const values = row.split(',')
    if (values.length !== keys.length) throw Error('Unexpected data in ' + name)
    return Object.fromEntries(keys.map((key,i) => [key,values[i]]))
  })
}
const phases = read('phases.csv'), runs = read('runs.csv')
const median = (app, field, phase) => {
  const rows = (phase ? phases.filter(row=>row.phase===phase) : runs).filter(row=>row.app===app)
  if (rows.map(r=>r.pair).sort().join('') !== 'abc') throw Error('Expected three matched runs')
  const values = rows.map(row=>Number(row[field])).sort((a,b)=>a-b)
  if (!values.every(Number.isFinite)) throw Error('Missing value for '+field)
  return values[1]
}
const groups = [
 ['独占驻留内存', 'MiB', 800, [['停下阅读','private','reading'],['上下滚动','private','scroll'],['流式输出','private','all_stream']]],
 ['发送耗时', 'ms', 250, [['首条消息','send1_ms'],['后续追问','followup_ms']]],
 ['常驻进程 CPU', '%', 6, [['流式输出','cpu_pct','all_stream']]]
]
const html = `<!doctype html><meta charset="utf-8"><style>
*{box-sizing:border-box}body{margin:0;background:#f5f9ff;color:#0b2754;font:25px "Segoe UI","Microsoft YaHei";padding:50px 62px}
header{display:flex;align-items:center}h1{font-size:41px;letter-spacing:-1px;margin:0 auto 0 0}aside{font-size:23px;margin-top:12px;color:#4e6482}
label{display:flex;align-items:center;margin-left:32px;font-weight:600}label:before{content:"";width:18px;height:18px;border-radius:50%;background:#7890aa;margin-right:12px}
label:last-child:before{background:#1258cc}section{margin-top:42px;display:grid;grid-template-columns:1fr 1fr 1fr;gap:62px}
h2{font-size:30px;font-weight:600;margin:0 0 17px;padding-bottom:14px;border-bottom:2px solid #d8e2ef}em{float:right;font-size:23px;font-weight:500;font-style:normal;color:#526685}
h3{font-size:23px;font-weight:500;margin:24px 0 9px}div{display:flex;align-items:center;height:36px;gap:12px}b{font-size:24px;font-weight:600;font-variant-numeric:tabular-nums;width:90px;text-align:right;color:#435d7c}
i{height:16px;background:#7890aa;border-radius:0 5px 5px 0}div+div i{background:#1258cc}div+div b{color:#1258cc}
span{flex:1;border-left:2px solid #bdcde2;display:flex;align-items:center;height:100%;background:linear-gradient(to right, #e0e9f4,#e0e9f4) center / 100% 2px no-repeat}
small{display:block;color:#48617f;margin-top:44px;font-size:22px;line-height:1.7}footer{margin-top:36px;border-top:2px solid #d8e2ef;padding-top:18px;color:#4e6482;font-size:22px}
</style><header><h1>同一台电脑，两个桌面端</h1><label>DeepSeek Harness</label><label>DSH-MyGo</label></header>
<aside>Windows 11　 /　 DSH 0.3.0-rc.3　 /　 本地模拟模型　 /　 每端 3 次运行的中位数</aside>
<section>${groups.map(([heading,unit,limit,series],index)=>`<article><h2>${heading}<em>${unit}</em></h2>
${series.map(([label,key,phase])=>`<h3>${label}</h3>${['official','mygo'].map(app=>{
 const value=median(app,key,phase)
 if(value<0||value>limit)throw Error('Out of chart range')
 return '<div><span><i style="width:'+value/limit*100+'%"></i></span><b>'+value.toFixed(2)+'</b></div>'
}).join('')}`).join('')}
${['','<small>从按下回车到本机服务收齐请求。<br>不计模型推理时间。</small>','<small>这组测试中，MyGo 的独占驻留内存较低。流式输出时，常驻进程占用的 CPU 较高。</small>'][index]}</article>`).join('')}</section>
<footer>2026-12-22　 ·　 桌面进程树包含 DSH Host　 ·　 各列均从零起算，单位与刻度独立</footer>`
const dir=mkdtempSync(join(tmpdir(),'mygo-chart-'))
const page=join(dir,'chart.html')
writeFileSync(page,html)
const edge = process.argv[2] || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
execFileSync(edge, ['--headless=new','--no-first-run','--disable-gpu','--disable-background-networking','--disable-extensions','--hide-scrollbars','--user-data-dir='+join(dir,'profile'),'--window-size=1560,786','--force-device-scale-factor=1','--screenshot='+fileURLToPath(new URL('desktop-results.png',import.meta.url)),pathToFileURL(page).href],{windowsHide:true,stdio:'ignore'})
