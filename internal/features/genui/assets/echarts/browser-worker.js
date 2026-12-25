// The browser executes the unchanged Apache ECharts distribution in a worker.
// Only bounded JSON requests and SVG/event results cross back to the MyGo
// canvas; no DOM chart, screenshot or model-supplied JavaScript is installed.
function createRenderer() {
  // ECharts starts as SSR before the wordcloud-only canvas facade is installed.
  var window, document;
  var measure = new OffscreenCanvas(1, 1).getContext('2d');
  function __nativeMeasureText(text, font) {
    measure.font = String(font || '12px sans-serif').replace(/\binherit\b/g, 'sans-serif');
    return measure.measureText(String(text)).width;
  }
  /*__GENUI_CORE__*/

  window = globalThis;
  window.setImmediate = function (fn) { return setTimeout(fn, 0); };
  window.clearImmediate = clearTimeout;
  function CustomEvent(type, options) {
    this.type = type; this.detail = options && options.detail || {}; this.defaultPrevented = false;
  }
  CustomEvent.prototype.preventDefault = function () { this.defaultPrevented = true; };
  document = { createElement: function (tag) {
    if (tag !== 'canvas') throw new Error('Worker charts do not create DOM ' + tag);
    var canvas = new OffscreenCanvas(300, 150), listeners = Object.create(null);
    canvas.tagName = 'CANVAS'; canvas.style = {};
    canvas.addEventListener = function (type, fn) { (listeners[type] || (listeners[type] = [])).push(fn); };
    canvas.removeEventListener = function (type, fn) { listeners[type] = (listeners[type] || []).filter(function (item) { return item !== fn; }); };
    canvas.dispatchEvent = function (event) { (listeners[event.type] || []).slice().forEach(function (fn) { fn(event); }); return !event.defaultPrevented; };
    canvas.setAttribute = function (name, value) { this[name] = +value; };
    canvas.getBoundingClientRect = function () { return { left: 0, top: 0, width: this.width, height: this.height }; };
    return canvas;
  } };
  echarts.setPlatformAPI({ measureText: function (text, font) { return { width: __nativeMeasureText(text, font) }; } });
  /*__GENUI_WORDCLOUD__*/
  return __nativeEchartsRun;
}
var run;
self.onmessage = function (event) {
  var request = event.data;
  if (!request || typeof request.id !== 'number' || typeof request.raw !== 'string') return;
  try {
    if (!run) run = createRenderer();
    self.postMessage({ id: request.id, result: run(request.raw) });
  } catch (error) {
    self.postMessage({ id: request.id, error: String(error && (error.stack || error.message) || error).slice(0, 4000) });
  }
};
