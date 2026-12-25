// Native host for the unmodified official ECharts UMD bundle. No browser DOM is
// used to show charts: the result is SVG, drawn and hit-tested natively.
var __nativeTimers=[], __nativeTimerID=0, __nativeCharts=Object.create(null), __nativeMessages=[];
function setTimeout(fn,delay){var id=++__nativeTimerID;__nativeTimers.push({id:id,fn:fn,delay:+delay||0,args:Array.prototype.slice.call(arguments,2)});return id;}
function clearTimeout(id){__nativeTimers=__nativeTimers.filter(function(t){return t.id!==id;});}
var console={log:function(){},warn:function(){__nativeMessages.push(Array.prototype.join.call(arguments,' '));},error:function(){__nativeMessages.push(Array.prototype.join.call(arguments,' '));}};
function __nativeFinish(chart){
  // Finish all zero-delay layout tasks; the Go render budget guards runaway work.
  for(;;){
    var ready=__nativeTimers.filter(function(t){return t.delay<=0;});
    __nativeTimers=__nativeTimers.filter(function(t){return t.delay>0;});
    if(!ready.length)break;
    ready.forEach(function(t){t.fn.apply(null,t.args);});
  }
  // Emphasis/blur is applied on ZRender's frame event even in ssr:true mode.
  chart.getZr().animation.update();
  chart.getZr().animation.stop();
  __nativeTimers=[];
}
function __nativeEvent(payload){
  var out={type:payload.type};
  ['componentType','componentSubType','componentIndex','seriesType','seriesIndex','seriesId','seriesName','name','dataIndex','dataType','value','color','selected','start','end','batch','dataZoomId'].forEach(function(k){if(payload[k]!==undefined)out[k]=payload[k];});
  return out;
}
function __nativeState(chart){
  var option=chart.getOption();
  var state={legend:(option.legend||[]).map(function(x){return {selected:x.selected||{}};}),dataZoom:(option.dataZoom||[]).map(function(x){return {id:x.id,start:x.start,end:x.end,startValue:x.startValue,endValue:x.endValue};}),yExtents:[]};
  chart.getModel().eachComponent('yAxis',function(axis){if(axis.axis)state.yExtents.push(axis.axis.scale.getExtent());});
  return state;
}
function __nativePrepare(node,theme){
  __nativeTheme=theme;
  if(node.option===undefined && !node.data && node.series && node.series.length)node.data=node.series[0].data;
  var option=themeAwareOption(node,null);
  option.animation=false;
  if(option.dataZoom){var zooms=Array.isArray(option.dataZoom)?option.dataZoom:[option.dataZoom];zooms.forEach(function(zoom){zoom.throttle=0;});}
  if(option.series){
    var series=Array.isArray(option.series)?option.series:[option.series];
    series.forEach(function(s){
      if(s.type==='graph' && s.layout==='force'){s.force=s.force||{};s.force.layoutAnimation=false;}
      if(s.type==='wordCloud')s.layoutAnimation=false;
    });
  }
  return option;
}
function __nativeEchartsRun(raw){
  var req=JSON.parse(raw), entry=__nativeCharts[req.id];
  __nativeMessages=[];
  if(req.close){if(entry){entry.chart.dispose();delete __nativeCharts[req.id];}__nativeTimers=[];return '{}';}
  if(!entry){
    var chart=echarts.init(null,null,{renderer:'svg',ssr:true,width:req.width,height:req.height});
    entry=__nativeCharts[req.id]={chart:chart,key:'',events:[],tip:null};
    // In SVG SSR, ECharts also writes a dataIndex on each legend glyph for
    // static exports. Its live pointer handlers interpret that index as a
    // series point, so a legend click can select an unrelated bar. Remove only
    // this export metadata whenever the retained legend is rebuilt.
    chart.on('updated',function(){
      chart.getModel().eachComponent('legend',function(model){
        var view=chart.getViewOfComponentModel(model);
        if(!view)return;
        view.group.traverse(function(el){
          var meta=echarts.helper.getECData(el);
          if(meta.ssrType==='legend')delete meta.dataIndex;
        });
      });
    });
    // Highlight/downplay are visual hover effects, never conversation actions.
    ['click','legendselectchanged','datazoom','selectchanged','mouseover','mousemove','mouseout'].forEach(function(name){
      chart.on(name,function(p){
        var event=__nativeEvent(p);
        if(name==='mousemove'||name==='mouseover'){entry.tip=event;return;}
        if(name==='mouseout'){entry.tip=null;return;}
        entry.events.push(event);
      });
    });
  }
  var chart=entry.chart;
  if(entry.key!==req.key){chart.setOption(__nativePrepare(req.node,req.theme),true);entry.key=req.key;}
  if(chart.getWidth()!==req.width||chart.getHeight()!==req.height)chart.resize({width:req.width,height:req.height,animation:{duration:0}});
  __nativeFinish(chart);
  (req.commands||[]).forEach(function(command){
    if(command.action){chart.dispatchAction(command.action);return;}
    var ev={zrX:command.x,zrY:command.y,zrDelta:command.delta||0,which:command.which||1,button:command.button||0,preventDefault:function(){},stopPropagation:function(){}};
    chart.getZr().handler.dispatch(command.type,ev);
    if(command.type==='mouseout')entry.tip=null;
  });
  __nativeFinish(chart);
  var svg=chart.renderToSVGString({useViewBox:true});
  var events=entry.events;entry.events=[];
  var state=__nativeState(chart);
  return JSON.stringify({svg:svg,width:chart.getWidth(),height:chart.getHeight(),state:state,events:events,tip:entry.tip,warnings:__nativeMessages});
}
