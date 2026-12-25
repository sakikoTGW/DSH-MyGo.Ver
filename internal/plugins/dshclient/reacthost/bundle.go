package reacthost

import (
	"encoding/json"
	"fmt"
	"github.com/dop251/goja"
)

// BrowserBundleOptions supplies only local sandbox session and locale data.
type BrowserBundleOptions struct {
	SessionID string
	Locale    map[string]string
}

// BrowserSlot describes a registration captured from the unmodified client.
type BrowserSlot struct {
	Name  string
	ID    string
	Key   string
	Order float64
}

// BrowserBundle retains real factory registrations. Methods run on the Runtime's
// goroutine. This is a limited service adapter, not a complete Cordis runtime.
type BrowserBundle struct {
	ID      string
	Slots   []BrowserSlot
	Inject  []string
	Pending []string
	runtime *Runtime
	state   *goja.Object
	closed  bool
}

// LoadBrowserBundle executes the original browser bundle and its factory/apply.
func (rt *Runtime) LoadBrowserBundle(source []byte, options BrowserBundleOptions) (*BrowserBundle, error) {
	factory, err := rt.vm.RunString(browserBundleAdapter)
	if err != nil {
		return nil, fmt.Errorf("browser bundle adapter: %w", err)
	}
	load, ok := goja.AssertFunction(factory)
	if !ok {
		return nil, fmt.Errorf("browser bundle adapter is not callable")
	}
	spec, err := json.Marshal(map[string]any{"sessionId": options.SessionID, "locale": options.Locale})
	if err != nil {
		return nil, err
	}
	record := func() {
		if rt.host.Actions != nil {
			// Never forward command text or arguments to the diagnostic recorder.
			rt.host.Actions("remote.commands.execute", `{"sandbox":true,"connected":false}`)
		}
	}
	value, err := load(goja.Undefined(), rt.vm.ToValue(string(source)), rt.vm.ToValue(string(spec)), rt.vm.ToValue(record))
	if err != nil {
		return nil, fmt.Errorf("load browser bundle: %w", err)
	}
	state := value.ToObject(rt.vm)
	bundle := &BrowserBundle{ID: state.Get("id").String(), runtime: rt, state: state}
	if err := rt.vm.ExportTo(state.Get("inject"), &bundle.Inject); err != nil {
		return nil, fmt.Errorf("bundle inject: %w", err)
	}
	if err := rt.vm.ExportTo(state.Get("slots"), &bundle.Slots); err != nil {
		return nil, fmt.Errorf("bundle slots: %w", err)
	}
	if err := rt.vm.ExportTo(state.Get("pending"), &bundle.Pending); err != nil {
		return nil, fmt.Errorf("bundle pending: %w", err)
	}
	return bundle, nil
}

// RenderSlot mounts the actual component registered at index.
func (b *BrowserBundle) RenderSlot(index int) error {
	if b.closed {
		return fmt.Errorf("browser bundle %q is closed", b.ID)
	}
	if index < 0 || index >= len(b.Slots) {
		return fmt.Errorf("browser bundle slot index %d out of range", index)
	}
	render, _ := goja.AssertFunction(b.state.Get("render"))
	_, err := render(b.state, b.runtime.vm.ToValue(index))
	return err
}

// Close unmounts this bundle and disposes registrations and effects once.
func (b *BrowserBundle) Close() error {
	if b.closed {
		return nil
	}
	b.closed = true
	closeBundle, _ := goja.AssertFunction(b.state.Get("close"))
	_, err := closeBundle(b.state)
	return err
}

const browserBundleAdapter = `(function(source, specJSON, recordCommand){
 'use strict';
 var spec=JSON.parse(specJSON), registrations=[], cleanups=[], scopes=[], pending=[], definition, closed=false;
 function unsupported(path){ throw new Error('browser bundle sandbox: unsupported API '+path); }
 function strict(object,path){ return new Proxy(object,{get:function(target,key){
  if(typeof key!=='string'||Object.prototype.hasOwnProperty.call(target,key)) return target[key];
  return unsupported(path+'.'+key);
 }}); }
 function callable(value,path){ if(typeof value!=='function') throw new TypeError(path+' must be a function'); return value; }
 function once(fn){ var done=false; return function(){if(!done){done=true;return fn();}}; }
 function keep(fn){var dispose=once(fn);cleanups.push(dispose);return dispose;}
 function missingServices(inject){
  if(!Array.isArray(inject)||inject.some(function(id){return typeof id!=='string';}))throw new TypeError('browser bundle inject must be a string array');
  return inject.filter(function(id){return ['slots','sessions','remote','remote.commands'].indexOf(id)<0;});
 }
 var slots=strict({
  inject:function(name,fn){
   if(closed) throw new Error('browser bundle is closed');
   if(typeof name!=='string'||!name) throw new TypeError('slot inject name required');
   scopes.push(name);
   try{
    var result=callable(fn,'slots.inject callback')();
    if(!result||typeof result.next!=='function')return result;
    // Generator callbacks yield disposers. register() already tracks each one.
    for(var i=0;i<=1024;i++){
     var step=result.next();
     if(step.done)return;
     if(cleanups.indexOf(step.value)<0)unsupported('slots.inject yield');
    }
    throw new Error('too many slot registrations');
   }finally{scopes.pop();}
  },
  register:function(options,component){
   if(closed) throw new Error('browser bundle is closed');
   options=options||{};var name=options.name||scopes[scopes.length-1];
   var id=options.id===undefined?'':options.id,key=options.key===undefined?'':options.key;
   if(!name||typeof name!=='string'||typeof id!=='string'||typeof key!=='string'||(!id&&!key)) throw new TypeError('slot name and id or key required');
   if(scopes.length&&scopes.indexOf(name)<0) throw new Error('slot registration differs from inject scope');
   if(typeof component!=='function'&&(typeof component!=='object'||component===null)) throw new TypeError('slot component required');
   var order=options.order===undefined?0:options.order;
   if(typeof order!=='number'||!Number.isFinite(order)) throw new TypeError('slot order must be finite');
   var row={name:name,id:id,key:key,order:order,component:component,active:true};registrations.push(row);
   return keep(function(){row.active=false;});
  }
 },'ctx.slots');
 var commands=strict({execute:function(){
  if(closed)return Promise.reject(new Error('browser bundle is closed'));
  recordCommand();return Promise.reject(new Error('沙盒未连接 DSH Host，未执行命令'));
 }},'ctx.remote.commands');
 var ctx=strict({
  slots:slots,
  plugin:function(plugin){
   if(closed)throw new Error('browser bundle is closed');
   if(!plugin||typeof plugin!=='object')throw new TypeError('plugin definition required');
   callable(plugin.apply,'plugin.apply');
   var missing=missingServices(plugin.inject||[]);
   if(missing.length){pending.push((plugin.name||'plugin')+' ('+missing.join(', ')+')');return;}
   var cleanup=plugin.apply(ctx);
   if(cleanup!==undefined)keep(callable(cleanup,'plugin cleanup'));
  },
  sessions:strict({scopeOf:function(){return spec.sessionId||'';}},'ctx.sessions'),
  remote:strict({commands:commands},'ctx.remote'),
  effect:function(fn){
   if(closed)throw new Error('browser bundle is closed');
   var cleanup=callable(fn,'ctx.effect callback')();
   if(cleanup===undefined)return;
   return keep(callable(cleanup,'ctx.effect cleanup'));
  }
 },'ctx');
 function closeAll(){
  if(closed)return;closed=true;var first;
  if(globalThis.__browserBundleCurrent===api){
   try{__render(function(){return null;},{});}catch(error){first=error;}
   globalThis.__browserBundleCurrent=undefined;
  }
  for(var i=cleanups.length-1;i>=0;i--){try{cleanups[i]();}catch(error){if(!first)first=error;}}
  if(first)throw first;
 }
 var api={
  render:function(index){
   if(closed)throw new Error('browser bundle is closed');
   var row=registrations[index];if(!row||!row.active)throw new Error('browser bundle slot is not registered');
   globalThis.__browserBundleCurrent=api;__renderSeat(row.component,spec);
  },
  close:closeAll
 };
 var loader=strict({load:function(value){
  if(definition)throw new Error('browser bundle sandbox: one module per bundle is supported');
  if(!value||typeof value.id!=='string'||!value.id)throw new TypeError('browser bundle module id required');
  callable(value.factory,'browser bundle factory');definition=value;
 }},'window.__ModuleLoader__');
 var window=strict({__ModuleLoader__:loader},'window');
 try{
  new Function('window',source)(window);
  if(!definition)throw new Error('browser bundle did not register a module factory');
  var exports=definition.factory(function(id){return require(id);});
  if(!exports||typeof exports.apply!=='function')throw new TypeError('browser bundle must export apply(ctx)');
  var inject=exports.inject||[];
  missingServices(inject).forEach(function(id){unsupported('inject '+id);});
  var cleanup=exports.apply(ctx);if(cleanup!==undefined)keep(callable(cleanup,'bundle apply cleanup'));
  api.id=definition.id;api.inject=inject.slice();
  api.pending=pending.slice();
  api.slots=registrations.map(function(row){return {Name:row.name,ID:row.id,Key:row.key,Order:row.order};});
  return api;
 }catch(error){
  try{closeAll();}catch(cleanupError){throw new Error(String(error)+'; cleanup: '+String(cleanupError));}
  throw error;
 }
})`
