// Native adapter for the unmodified, vendored Mermaid 11.16.0 engine.
// The browser only computes the official diagram's SVG. MyGo draws that SVG.
(function () {
  let sequence = 0;
  const properties = ['fill','fill-opacity','fill-rule','stroke','stroke-width','stroke-opacity','stroke-linecap','stroke-linejoin','stroke-miterlimit','stroke-dasharray','stroke-dashoffset','opacity','color','display','visibility','paint-order','clip-path','clip-rule','mask','mask-type','stop-color','stop-opacity','font-family','font-size','font-weight','font-style','letter-spacing','text-anchor','dominant-baseline','alignment-baseline','white-space','marker-start','marker-mid','marker-end','overflow'];
  const localURL = value => value.replace(/url\(["']?[^)#]*#([^)'"\s]+)["']?\)/g, 'url(#$1)');
  let queue = Promise.resolve();
  const render = async function (request) {
    const engine = globalThis.__mygoMermaidAPI;
    if (!engine || typeof engine.render !== 'function') throw new Error('Official Mermaid engine is unavailable');
    const font = request.fontFamily || 'Segoe UI, sans-serif';
    const size = request.fontSize || 13;
    const width = Math.max(240, Math.min(2400, request.width || 960));
    const text = request.text || '#172033', muted = request.muted || '#475569';
    const surface = request.surface || '#f1f5f9', border = request.border || '#94a3b8';
    const host = document.createElement('div');
    host.style.cssText = 'position:fixed;left:-100000px;top:0;margin:0;padding:0;width:' + width + 'px;';
    host.style.fontFamily = font;
    host.style.fontSize = size + 'px';
    document.body.appendChild(host);
    try {
      if (document.fonts && document.fonts.ready) await document.fonts.ready;
      engine.initialize({
        startOnLoad:false, securityLevel:'strict', suppressErrorRendering:true,
        htmlLabels:false, flowchart:{htmlLabels:false}, maxTextSize:65536, maxEdges:1000,
        secure:['secure','securityLevel','startOnLoad','suppressErrorRendering','maxTextSize','maxEdges','htmlLabels'],
        theme:'base', themeVariables:{
          darkMode:!!request.dark, background:'transparent', fontFamily:font, fontSize:size+'px',
          primaryColor:surface, primaryTextColor:text, primaryBorderColor:border,
          secondaryColor:surface, secondaryTextColor:text, secondaryBorderColor:border,
          tertiaryColor:surface, tertiaryTextColor:text, tertiaryBorderColor:border,
          mainBkg:surface, nodeBorder:border, nodeTextColor:text, lineColor:muted,
          textColor:text, edgeLabelBackground:'transparent', noteBkgColor:surface,
          noteTextColor:text, noteBorderColor:border, actorTextColor:text,
          signalTextColor:text, clusterBkg:'transparent', clusterBorder:border, titleColor:text
        }
      });
      const rendered = await engine.render('mygo-mermaid-' + (++sequence), request.code, host);
      host.innerHTML = rendered.svg;
      const root = host.querySelector('svg');
      if (!root) throw new Error('Mermaid did not return an SVG diagram');
      if (root.querySelector('script,foreignObject,iframe,object,embed')) throw new Error('Mermaid output contains unsupported HTML labels or active content; use SVG text labels');
      const warnings = new Set();
      const links = [...root.querySelectorAll('a')].map(a => ({href:a.getAttribute('href') || a.getAttribute('xlink:href') || '', title:a.textContent || a.getAttribute('aria-label') || 'Open link'})).filter(a => /^(https?:|mailto:)/i.test(a.href));
      const frozen = [root,...root.querySelectorAll('*')].filter(e => e.localName !== 'style').map(e => {
        const style = getComputedStyle(e);
        const attributes = Object.fromEntries(properties.map(p => [p,style.getPropertyValue(p)]));
        let transform = style.transform;
        if (transform !== 'none') {
          const origin = style.transformOrigin.split(' ').map(parseFloat);
          let matrix = new DOMMatrix(transform);
          if (!matrix.is2D) throw new Error('Mermaid output requires a 3D CSS transform');
          if (origin[0] || origin[1]) matrix = new DOMMatrix().translate(origin[0] || 0,origin[1] || 0).multiply(matrix).translate(-(origin[0] || 0),-(origin[1] || 0));
          transform = `matrix(${matrix.a} ${matrix.b} ${matrix.c} ${matrix.d} ${matrix.e} ${matrix.f})`;
        }
        if (style.filter && style.filter !== 'none') { attributes.filter = style.filter; warnings.add('SVG filter effects are not supported by the native SVG renderer'); }
        if (style.animationName && style.animationName !== 'none') warnings.add('SVG animation is shown as a static diagram by the native renderer');
        return {element:e,attributes,transform};
      });
      for (const item of frozen) {
        item.element.removeAttribute('style');
        for (const [name,value] of Object.entries(item.attributes)) if (value) item.element.setAttribute(name,localURL(value));
        if (item.transform !== 'none') item.element.setAttribute('transform',item.transform);
        for (const attr of [...item.element.attributes]) if (/^on/i.test(attr.name)) item.element.removeAttribute(attr.name);
      }
      root.querySelectorAll('style').forEach(e => e.remove());
      const viewBox = root.viewBox.baseVal;
      if (!(viewBox.width > 0 && viewBox.height > 0)) throw new Error('Mermaid output has an invalid viewBox');
      root.setAttribute('width',String(viewBox.width));
      root.setAttribute('height',String(viewBox.height));
      root.setAttribute('xmlns','http://www.w3.org/2000/svg');
      return {svg:root.outerHTML,warnings:[...warnings],links};
    } finally { host.remove(); }
  };
  // A cancelled Go wait cannot cancel Mermaid's in-progress Promise. Keep its
  // configuration/DOM calculations serialized until the Promise itself settles.
  globalThis.__mygoMermaidRender = function (request) {
    const task = queue.then(() => render(request));
    queue = task.catch(() => {});
    return task;
  };
})();
