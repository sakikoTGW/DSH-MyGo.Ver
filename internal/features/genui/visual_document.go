package genui

import (
	"fmt"
	"html"
	"strings"

	"github.com/egoist/mygo/ui"
)

// VisualDocument follows dsh-genui's visual-document boundary: the model only
// controls an opaque child. Its parent owns the persistent navigation policy
// and records bounded layout/error reports; neither document receives host IPC.
// Adapted from dsh-genui 0.17.0 (MIT), including its attributed live-html bridge.
func VisualDocument(fragment, title string, theme *ui.Theme) string {
	const policy = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; media-src data:; connect-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"
	if theme == nil {
		theme = ui.LightTheme()
	}
	if strings.TrimSpace(title) == "" {
		title = "HTML prototype"
	}
	color := func(value ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", value.R, value.G, value.B) }
	vars := fmt.Sprintf(":root{color-scheme:%s;--foreground:%s;--background:%s;--primary:%s;--muted-foreground:%s;--border:%s;--font-size-base:14px;--viz-series-1:var(--primary)}", visualColorScheme(theme), color(theme.Text), color(theme.Background), color(theme.Accent), color(theme.TextMuted), color(theme.Border))
	head := func(frames string) string {
		return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="` + policy + `; frame-src ` + frames + `"><meta name="referrer" content="no-referrer"><meta name="viewport" content="width=device-width,initial-scale=1">`
	}
	const contentBridge = `<script>(()=>{
const bridge='dsh-genui:visual',send=(type,value)=>parent.postMessage({bridge,type,value},'*');
addEventListener('error',event=>send('error',String(event.message||'Error').slice(0,800)));
addEventListener('unhandledrejection',event=>send('error',String(event.reason).slice(0,800)));
addEventListener('message',event=>{const data=event.data;if(event.source!==parent||data?.bridge!==bridge||data.type!=='theme'||!data.value)return;for(const [key,value] of Object.entries(data.value)){if(key==='color-scheme'||key.startsWith('--'))document.documentElement.style.setProperty(key,String(value));}});
addEventListener('DOMContentLoaded',()=>{let lastHeight;const resize=()=>{const height=Math.ceil(Math.max(document.body.scrollHeight,document.body.getBoundingClientRect().height));if(height!==lastHeight){lastHeight=height;send('height',height);}};new ResizeObserver(resize).observe(document.body);addEventListener('load',resize);send('ready');resize();});
})();</script>`
	inner := head("'none'") + `<style>` + vars + `*{box-sizing:border-box}body{display:flow-root;margin:0;background:transparent;color:var(--foreground);font:var(--font-size-base)/1.5 system-ui,sans-serif;overflow-wrap:anywhere}img,svg,canvas,video{max-width:100%}button,input,select,textarea{font:inherit;accent-color:var(--primary)}</style>` + contentBridge + `</head><body>` + fragment + `</body></html>`
	const relay = `<script>(()=>{
const child=document.querySelector('iframe'),bridge='dsh-genui:visual';
const state=window.__genuiVisual={ready:false,height:150,error:''};
addEventListener('message',event=>{const data=event.data;if(data?.bridge!==bridge)return;
if(event.source===child.contentWindow&&event.origin==='null'){
if(data.type==='ready')state.ready=true;
else if(data.type==='height'&&typeof data.value==='number'&&Number.isFinite(data.value)&&data.value>=0)state.height=Math.min(4096,Math.ceil(data.value));
else if(data.type==='error'&&typeof data.value==='string')state.error=data.value.slice(0,800);
else return;
if(parent!==window)parent.postMessage({bridge,type:'state',value:{ready:state.ready,height:state.height,error:state.error}},'*');
}else if(event.source===parent&&data.type==='theme')child.contentWindow.postMessage(data,'*');
});
})();</script>`
	return head("about:") + `<style>html,body,iframe{margin:0;width:100%;height:100%;border:0;display:block}</style></head><body><iframe sandbox="allow-scripts" referrerpolicy="no-referrer" title="` + html.EscapeString(title) + `" srcdoc="` + html.EscapeString(inner) + `"></iframe>` + relay + `</body></html>`
}

func visualColorScheme(theme *ui.Theme) string {
	if int(theme.Background.R)+int(theme.Background.G)+int(theme.Background.B) < 3*128 {
		return "dark"
	}
	return "light"
}
