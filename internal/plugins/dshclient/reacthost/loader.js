(function(){
  var cache = Object.create(null);
  var cssCache = Object.create(null);
  function dirname(p){ var i = p.lastIndexOf('/'); return i < 0 ? '.' : p.substring(0, i); }
  function cssStub(id){
    if (cssCache[id]) return cssCache[id];
    var base = id.split('/').pop();
    var table = Object.create(null);
    var proxy = table;
    if (typeof Proxy === 'function') {
      proxy = new Proxy(table, { get: function (t, k) {
        if (typeof k !== 'string') return undefined;
        // SWC's default-interop probes __esModule first; answering it would stop
        // the CSS module from being wrapped, so a class read would miss.
        if (k === '__esModule') return undefined;
        if (k === 'default') return proxy;
        return base + '#' + k;
      } });
    }
    cssCache[id] = proxy; return proxy;
  }
  function load(id, fromDir){
    if (globalThis.__stubs && Object.prototype.hasOwnProperty.call(globalThis.__stubs, id)) return globalThis.__stubs[id];
    if (id === '@deepseek-ai/dsh-client-ui-primitives' || id === '@deepseek-ai/dsh-client-ui-primitives/client') {
      var builtin = 'native:ui-primitives';
      if (cache[builtin]) return cache[builtin].exports;
      var nativeModule = { exports: {} };
      cache[builtin] = nativeModule;
      try {
        var factory = new Function('module', 'exports', 'require', __primitivesSource);
        factory(nativeModule, nativeModule.exports, function(next) { return load(next, __rootDir); });
      } catch (error) { delete cache[builtin]; throw error; }
      return nativeModule.exports;
    }
    if (/\.module\.css$/.test(id)) return cssStub(id);
    var file = __resolve(id, fromDir);
    if (cache[file]) return cache[file].exports;
    var module = { exports: {} };
    cache[file] = module;
    var code = __readFile(file);
    if (/\.json$/.test(file)) { module.exports = JSON.parse(code); return module.exports; }
    var fn = new Function('module','exports','require','process','console', code + '\n//# sourceURL=' + file);
    fn(module, module.exports, function(next){ return load(next, dirname(file)); }, process, console);
    return module.exports;
  }
  return function(id){ return load(id, __rootDir); };
})()