(function(){
  var React = require('react');
  var Reconciler = require('react-reconciler');
  var Constants = require('react-reconciler/constants');
  var currentPriority = 2;
  var noop = function(){};
  var hostConfig = {
    supportsMutation: true, supportsPersistence: false, supportsHydration: false, isPrimaryRenderer: true,
    supportsResources: false, supportsSingletons: false, noTimeout: -1,
    getCurrentUpdatePriority: function(){ return currentPriority; },
    setCurrentUpdatePriority: function(p){ currentPriority = p; },
    resolveUpdatePriority: function(){ return Constants.DefaultEventPriority; },
    getCurrentEventPriority: function(){ return Constants.DefaultEventPriority; },
    scheduleTimeout: function(fn, delay){ return setTimeout(fn, delay); },
    cancelTimeout: function(id){ return clearTimeout(id); },
    getRootHostContext: function(){ return {}; },
    getChildHostContext: function(parent){ return parent; },
    getPublicInstance: publicInstance,
    prepareForCommit: function(){ return null; },
    resetAfterCommit: noop,
    createInstance: function(type, props){ var token = ++handlerSeq; var id = __host.createInstance(type, JSON.stringify(collectProps(token, props))); instanceTokens[id] = token; return id; },
    createTextInstance: function(text){ return __host.createTextInstance(String(text)); },
    appendInitialChild: function(parent, child){ __host.appendChild(parent, child); },
    finalizeInitialChildren: function(){ return false; },
    prepareUpdate: function(){ return true; },
    shouldSetTextContent: function(){ return false; },
    appendChild: function(parent, child){ __host.appendChild(parent, child); },
    appendChildToContainer: function(parent, child){ __host.appendChild(parent, child); },
    insertBefore: function(parent, child, before){ __host.insertBefore(parent, child, before); },
    insertInContainerBefore: function(parent, child, before){ __host.insertBefore(parent, child, before); },
    removeChild: function(parent, child){ __host.removeChild(parent, child); },
    removeChildFromContainer: function(parent, child){ __host.removeChild(parent, child); },
    detachDeletedInstance: function(id){ delete handlers[instanceTokens[id]]; delete instanceTokens[id]; delete publicInstances[id]; __host.detachDeletedInstance(id); },
    commitUpdate: function(instance, type, prevProps, nextProps){ var token = instanceTokens[instance] || (++handlerSeq); instanceTokens[instance] = token; __host.commitUpdate(instance, JSON.stringify(collectProps(token, nextProps))); },
    commitTextUpdate: function(instance, oldText, newText){ __host.commitTextUpdate(instance, String(newText)); },
    resetTextContent: function(instance){ __host.resetTextContent(instance); },
    clearContainer: function(container){ __host.clearContainer(container); },
    hideInstance: noop, unhideInstance: noop, hideTextInstance: noop, unhideTextInstance: noop,
    maySuspendCommit: function(){ return false; },
    preloadInstance: function(){ return true; },
    startSuspendingCommit: noop,
    suspendInstance: noop,
    waitForCommitToBeReady: function(){ return null; }
  };
  // A ref reaches the component as a native control, not a DOM node: the
  // methods a component actually calls on the primitives' refs are the ones the
  // native widget has. The host binds the handle to the element each frame
  // builds, so focus and select apply in the frame after the call.
  var publicInstances = Object.create(null);
  function publicInstance(id){
    var object = publicInstances[id];
    if (object) return object;
    __host.trackRef(id);
    object = publicInstances[id] = {
      focus: function(){ __host.focusRef(id); },
      select: function(){ __host.selectRef(id); }
    };
    return object;
  }
  // Event handlers stay in JS (props functions cannot cross to Go): the host
  // config registers them under a token and the control dispatches by token.
  var handlers = Object.create(null);
  var handlerSeq = 0;
  var instanceTokens = Object.create(null);
  function collectProps(token, props){
    var data = {};
    var events = [];
    if (props) {
      for (var key in props) {
        var value = props[key];
        if (key === 'children') continue;
        if (typeof value === 'function') {
          if (/^on[A-Z]/.test(key)) {
            if (!handlers[token]) handlers[token] = {};
            handlers[token][key] = value;
            events.push(key);
          }
          continue;
        }
        if (value !== null && typeof value === 'object') {
          if (value.$$typeof) continue;
          try { JSON.stringify(value); } catch (error) { continue; }
        }
        data[key] = value;
      }
    }
    if (events.length > 0) { data.__events = events; data.__eventKey = token; }
    return data;
  }
  globalThis.__dispatch = function(token, type, eventJSON){
    var bag = handlers[token];
    if (!bag || typeof bag[type] !== 'function') return;
    var event = {};
    try { event = JSON.parse(eventJSON || '{}'); } catch (error) { event = {}; }
    event.type = type.substring(2).toLowerCase();
    event.preventDefault = function(){};
    event.stopPropagation = function(){};
    bag[type](event);
  };
  var reconciler = Reconciler(hostConfig);
  function report(kind){ return function(error){ console.log(kind + ': ' + String(error)); }; }
  var container = reconciler.createContainer(__host.root, 0, null, false, null, 'mygo', report('uncaught'), report('caught'), report('recoverable'), null);
  globalThis.__render = function(Component, props){
    reconciler.updateContainerSync(React.createElement(Component, props || {}), container, null, null);
    reconciler.flushSyncWork();
    reconciler.flushPassiveEffects();
  };
  // The seat: the props the framework hands a slot registration (official
  // PropsRuntime/PropsStore/PropsLocale/InjectFace). Values are data from Go;
  // actions dispatch back through __hostAction.
  globalThis.__seat = function(spec){
    var locale = spec.locale || {};
    var props = {
      sessionId: spec.sessionId || '',
      t: function(key, params){
        var text = locale[key];
        if (text === undefined) return key;
        if (params) { for (var name in params) { text = text.split('{' + name + '}').join(String(params[name])); } }
        return text;
      },
      useStore: function(selector){ return selector(spec.store); },
      renderSlot: function(){ return undefined; }
    };
    props.actions = new Proxy({}, { get: function(t, name){
      if (typeof name !== 'string') return undefined;
      return function(){ var args = []; for (var i = 0; i < arguments.length; i++) args.push(arguments[i]);
        __hostAction(name, JSON.stringify(args)); };
    } });
    var hooks = spec.hooks || {};
    for (var hook in hooks) {
      props[hook] = (function(value){
        return function(selector){ return typeof selector === 'function' ? selector(value) : value; };
      })(hooks[hook]);
    }
    return props;
  };
  globalThis.__renderSeat = function(Component, spec){ __render(Component, __seat(spec)); };
  globalThis.__React = React;
})()
// The tool client uses one-shot UTF-8 conversions, including sliced typed arrays.
globalThis.TextEncoder = class TextEncoder {
  get encoding() { return 'utf-8'; }
  encode(text = '') { return new Uint8Array(__encodeUTF8(String(text))); }
};
globalThis.TextDecoder = class TextDecoder {
  constructor(label = 'utf-8', options = {}) {
    if (!/^utf-?8$/i.test(label) || options.fatal || options.ignoreBOM) {
      throw new TypeError('Only default UTF-8 decoding is supported');
    }
  }
  get encoding() { return 'utf-8'; }
  decode(data = new Uint8Array(), options = {}) {
    if (options.stream) throw new TypeError('Streaming decoding is unsupported');
    if (data instanceof ArrayBuffer) data = new Uint8Array(data);
    if (!ArrayBuffer.isView(data)) throw new TypeError('Expected binary data');
    return __decodeUTF8(new Uint8Array(data.buffer, data.byteOffset, data.byteLength));
  }
};
