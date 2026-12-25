// Canvas2D text masks for the official echarts-wordcloud layout only. The
// collision pixels come from MyGo's real text rasterizer. Display is SVG.
var window=globalThis,self=globalThis;
window.setImmediate=function(fn){return setTimeout(fn,0);};
window.clearImmediate=clearTimeout;
function CustomEvent(type,options){this.type=type;this.detail=options&&options.detail||{};this.defaultPrevented=false;}
CustomEvent.prototype.preventDefault=function(){this.defaultPrevented=true;};
function __nativeEscape(value){return String(value).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');}
function __nativeMatrix(a,b){return [a[0]*b[0]+a[2]*b[1],a[1]*b[0]+a[3]*b[1],a[0]*b[2]+a[2]*b[3],a[1]*b[2]+a[3]*b[3],a[0]*b[4]+a[2]*b[5]+a[4],a[1]*b[4]+a[3]*b[5]+a[5]];}
function __nativeCanvas(){
 var canvas={tagName:'CANVAS',width:300,height:150,style:{},listeners:{}};
 canvas.addEventListener=function(name,fn){(this.listeners[name]||(this.listeners[name]=[])).push(fn);};
 canvas.removeEventListener=function(name,fn){this.listeners[name]=(this.listeners[name]||[]).filter(function(x){return x!==fn;});};
 canvas.dispatchEvent=function(event){(this.listeners[event.type]||[]).slice().forEach(function(fn){fn(event);});return !event.defaultPrevented;};
 canvas.getBoundingClientRect=function(){return {left:0,top:0,width:this.width,height:this.height};};
 var ctx={canvas:canvas,font:'12px sans-serif',fillStyle:'#000',textBaseline:'alphabetic',textAlign:'start',matrix:[1,0,0,1,0,0],ops:[],stack:[]};
 ctx.save=function(){this.stack.push({font:this.font,fillStyle:this.fillStyle,textBaseline:this.textBaseline,textAlign:this.textAlign,matrix:this.matrix.slice()});};
 ctx.restore=function(){var s=this.stack.pop();if(s)Object.assign(this,s);};
 ctx.scale=function(x,y){this.matrix=__nativeMatrix(this.matrix,[x,0,0,y,0,0]);};
 ctx.translate=function(x,y){this.matrix=__nativeMatrix(this.matrix,[1,0,0,1,x,y]);};
 ctx.rotate=function(a){this.matrix=__nativeMatrix(this.matrix,[Math.cos(a),Math.sin(a),-Math.sin(a),Math.cos(a),0,0]);};
 ctx.measureText=function(text){return {width:__nativeMeasureText(String(text),this.font)};};
 ctx.clearRect=function(){this.ops=[];};
 ctx.fillRect=function(x,y,w,h){this.ops.push('<rect x="'+x+'" y="'+y+'" width="'+w+'" height="'+h+'" fill="'+__nativeEscape(this.fillStyle)+'" transform="matrix('+this.matrix.join(' ')+')"/>');};
 ctx.fillText=function(text,x,y){
  var match=/([0-9]+(?:\.[0-9]+)?)px\s*(.*)/.exec(this.font),size=match?+match[1]:12,family=match?match[2]:'sans-serif';
  var baseline=this.textBaseline==='middle'?'central':this.textBaseline==='top'?'hanging':'alphabetic';
  this.ops.push('<text x="'+x+'" y="'+y+'" font-size="'+size+'" font-family="'+__nativeEscape(family)+'" font-weight="'+(this.font.indexOf('bold')>=0?'700':'400')+'" dominant-baseline="'+baseline+'" text-anchor="'+(this.textAlign==='center'?'middle':this.textAlign==='right'?'end':'start')+'" fill="'+__nativeEscape(this.fillStyle)+'" transform="matrix('+this.matrix.join(' ')+')">'+__nativeEscape(text)+'</text>');
 };
 ctx.getImageData=function(x,y,w,h){
  w=Math.max(1,Math.ceil(w));h=Math.max(1,Math.ceil(h));
  var svg='<svg xmlns="http://www.w3.org/2000/svg" width="'+w+'" height="'+h+'" viewBox="'+[x,y,w,h].join(' ')+'">'+this.ops.join('')+'</svg>';
  return {width:w,height:h,data:new Uint8ClampedArray(__nativeRasterMask(svg,w,h))};
 };
 canvas.getContext=function(kind){if(kind!=='2d')throw new Error('wordcloud requires Canvas2D');return ctx;};
 canvas.setAttribute=function(name,value){this[name]=+value;if(name==='width'||name==='height'){ctx.ops=[];ctx.matrix=[1,0,0,1,0,0];}};
 return canvas;
}
var document={createElement:function(tag){if(tag!=='canvas')throw new Error('Native charts do not create DOM '+tag);return __nativeCanvas();}};
echarts.setPlatformAPI({measureText:function(text,font){return {width:__nativeMeasureText(String(text),font||'12px sans-serif')};}});
