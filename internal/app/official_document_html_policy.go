package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// Pinned ui-sidebar-documentpreview/html/pack.ts:14-16. These are security
// budgets, not tunables; the root HTML counts toward the complete package.
const (
	documentHTMLAssetLimit = 4 * 1024 * 1024
	documentHTMLTotalLimit = 32 * 1024 * 1024
	documentHTMLAssetCount = 64
)

const documentHTMLStaticPolicy = "default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; media-src data:; connect-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'none'"

type documentHTMLFile struct {
	Data                  []byte
	AbsolutePath, Version string
}

type documentHTMLAsset struct {
	Kind      string `json:"kind"`
	Reference string `json:"reference"`
	Text      string `json:"text"`
}

type documentHTMLBundle struct {
	HTML   string              `json:"html"`
	Assets []documentHTMLAsset `json:"assets"`
}

type documentHTMLReadRelative func(context.Context, string) (documentHTMLFile, error)

func documentHTMLText(data []byte) (string, error) {
	if !utf8.Valid(data) {
		return "", errors.New("HTML preview requires valid UTF-8")
	}
	return strings.TrimPrefix(string(data), "\ufeff"), nil
}

func documentHTMLAttribute(node *html.Node, name string) (string, bool) {
	for _, attr := range node.Attr {
		if attr.Namespace == "" && attr.Key == name {
			return attr.Val, true
		}
	}
	return "", false
}

// documentHTMLRelativePath performs only URL syntax handling. The Host resolves
// the decoded path relative to baseFile, with the root's Session authority.
// Pinned html/read-relative.ts:31-48 decodes exactly once.
func documentHTMLRelativePath(reference string) (string, error) {
	if suffix := strings.IndexAny(reference, "?#"); suffix >= 0 {
		reference = reference[:suffix]
	}
	path, err := url.PathUnescape(reference)
	if err != nil || path == "" || strings.ContainsAny(path, "\\\x00") || strings.HasPrefix(path, "/") || documentHTMLScheme(path) {
		return "", errors.New("HTML dependency must use a relative file path")
	}
	return path, nil
}

func documentHTMLScheme(value string) bool {
	colon := strings.IndexByte(value, ':')
	if colon < 1 || !((value[0] >= 'a' && value[0] <= 'z') || (value[0] >= 'A' && value[0] <= 'Z')) {
		return false
	}
	for _, c := range value[1:colon] {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}

// Only direct, non-template classic JS and stylesheet declarations are packed.
// A base[href] leaves resolution to the browser. No module/CSS/dynamic traversal
// or network request is performed by the native reader (pack.ts:43-70).
func documentHTMLPack(ctx context.Context, data []byte, read documentHTMLReadRelative) (documentHTMLBundle, error) {
	fail := func(err error) (documentHTMLBundle, error) { return documentHTMLBundle{}, err }
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if len(data) > documentHTMLTotalLimit {
		return fail(errors.New("HTML package exceeds its total byte limit"))
	}
	text, err := documentHTMLText(data)
	if err != nil {
		return fail(err)
	}
	document, err := html.Parse(strings.NewReader(text))
	if err != nil {
		return fail(err)
	}
	var declarations []*html.Node
	base := false
	var collect func(*html.Node)
	collect = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Namespace == "" {
			if node.Data == "template" {
				return
			}
			if node.Data == "base" {
				_, present := documentHTMLAttribute(node, "href")
				base = base || present
			}
			if node.Data == "script" || node.Data == "link" {
				declarations = append(declarations, node)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			collect(child)
		}
	}
	collect(document)
	bundle := documentHTMLBundle{HTML: text, Assets: []documentHTMLAsset{}}
	if base {
		return bundle, ctx.Err()
	}
	total := len(data)
	seen := map[string]bool{}
	for _, element := range declarations {
		attribute, extension, kind := "src", ".js", "script"
		if element.Data == "script" {
			typeValue, _ := documentHTMLAttribute(element, "type")
			switch strings.ToLower(strings.TrimSpace(typeValue)) {
			case "", "text/javascript", "application/javascript":
			default:
				continue
			}
		} else {
			rel, _ := documentHTMLAttribute(element, "rel")
			stylesheet := false
			for _, token := range strings.Fields(strings.ToLower(rel)) {
				stylesheet = stylesheet || token == "stylesheet"
			}
			if !stylesheet {
				continue
			}
			attribute, extension, kind = "href", ".css", "stylesheet"
		}
		reference, _ := documentHTMLAttribute(element, attribute)
		if reference == "" || strings.ContainsRune("/\\#?", rune(reference[0])) || strings.ContainsRune(reference, 0) || documentHTMLScheme(reference) {
			continue
		}
		path := reference
		if suffix := strings.IndexAny(path, "?#"); suffix >= 0 {
			path = path[:suffix]
		}
		if !strings.HasSuffix(strings.ToLower(path), extension) {
			continue
		}
		key := kind + ":" + reference
		if seen[key] {
			continue
		}
		if len(bundle.Assets) >= documentHTMLAssetCount {
			return fail(errors.New("HTML package exceeds its asset count limit"))
		}
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		if _, err := documentHTMLRelativePath(reference); err != nil {
			return fail(err)
		}
		if read == nil {
			return fail(errors.New("HTML related-file reader is unavailable"))
		}
		asset, err := read(ctx, reference)
		if err != nil {
			return fail(err)
		}
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		if len(asset.Data) > documentHTMLAssetLimit {
			return fail(errors.New("HTML asset exceeds its byte limit"))
		}
		total += len(asset.Data)
		if total > documentHTMLTotalLimit {
			return fail(errors.New("HTML package exceeds its total byte limit"))
		}
		assetText, err := documentHTMLText(asset.Data)
		if err != nil {
			return fail(err)
		}
		bundle.Assets = append(bundle.Assets, documentHTMLAsset{Kind: kind, Reference: reference, Text: assetText})
		seen[key] = true
	}
	return bundle, ctx.Err()
}

// Static markup is serialized from a parsed allow-list, then confined by the
// same first-in-head CSP as pinned basic-document.ts:10-21. Dropped attributes
// include every URL/navigation surface, event handler and declarative shadow
// root. Foreign markup is limited to passive SVG geometry and MathML.
func documentHTMLStatic(data []byte) (string, error) {
	text, err := documentHTMLText(data)
	if err != nil {
		return "", err
	}
	document, err := html.Parse(strings.NewReader(text))
	if err != nil {
		return "", err
	}
	allowed := strings.Fields("html head body title style address article aside footer header h1 h2 h3 h4 h5 h6 hgroup main nav section blockquote div dl dt dd figcaption figure hr li menu ol p pre ul a abbr b bdi bdo br cite code data del dfn em i ins kbd mark q rp rt ruby s samp small span strong sub sup time u var wbr area audio img map picture source track video caption col colgroup table tbody td tfoot th thead tr details summary dialog progress meter label output")
	foreign := strings.Fields("svg a g path rect circle ellipse line polyline polygon text tspan defs linearGradient radialGradient stop clipPath mask pattern marker title desc math mi mn mo ms mtext mrow mfrac msqrt mroot msub msup msubsup munder mover munderover mtable mtr mtd mfenced mspace menclose mstyle mpadded mphantom semantics")
	tags := map[string]bool{}
	for _, name := range allowed {
		tags[":"+name] = true
	}
	for _, name := range foreign {
		tags["foreign:"+name] = true
	}
	passiveAttrs := map[string]bool{}
	for _, name := range strings.Fields("id class style title lang dir hidden role tabindex width height alt align valign bgcolor border cellpadding cellspacing colspan rowspan scope headers start reversed value type open datetime cite color face size controls loop muted autoplay preload poster kind srclang label span min max low high optimum viewBox preserveAspectRatio d x y x1 x2 y1 y2 cx cy r rx ry points transform fill fill-opacity fill-rule stroke stroke-width stroke-opacity stroke-linecap stroke-linejoin opacity offset stop-color stop-opacity gradientUnits gradientTransform patternUnits patternContentUnits patternTransform clip-path clip-rule mask marker-start marker-mid marker-end text-anchor dominant-baseline font-size font-family font-weight xmlns display mathvariant stretchy columnalign rowalign") {
		passiveAttrs[name] = true
	}
	var clean func(*html.Node)
	clean = func(parent *html.Node) {
		for node := parent.FirstChild; node != nil; {
			next := node.NextSibling
			if node.Type == html.CommentNode || node.Type == html.DoctypeNode {
				parent.RemoveChild(node)
			} else if node.Type == html.ElementNode {
				key := ":" + node.Data
				if node.Namespace != "" {
					key = "foreign:" + node.Data
				}
				if !tags[key] {
					// Form controls, scripts, templates, resource hints, refresh,
					// embedded documents and foreign integration points never enter
					// the static document, even when a browser ignores its CSP.
					parent.RemoveChild(node)
				} else {
					attrs := node.Attr[:0]
					for _, attr := range node.Attr {
						name := strings.ToLower(attr.Key)
						if attr.Namespace != "" || name == "href" || strings.HasPrefix(name, "on") || strings.HasPrefix(name, "shadowroot") {
							continue
						}
						if name == "src" {
							if (node.Data == "img" || node.Data == "audio" || node.Data == "video" || node.Data == "source" || node.Data == "track") && strings.HasPrefix(strings.ToLower(strings.TrimSpace(attr.Val)), "data:") {
								attrs = append(attrs, attr)
							}
							continue
						}
						if name == "cite" || name == "poster" {
							continue
						}
						if passiveAttrs[attr.Key] || strings.HasPrefix(name, "aria-") || strings.HasPrefix(name, "data-") {
							attrs = append(attrs, attr)
						}
					}
					node.Attr = attrs
					clean(node)
				}
			}
			node = next
		}
	}
	clean(document)
	var head *html.Node
	var findHead func(*html.Node)
	findHead = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "head" && node.Namespace == "" {
			head = node
			return
		}
		for child := node.FirstChild; child != nil && head == nil; child = child.NextSibling {
			findHead(child)
		}
	}
	findHead(document)
	if head == nil {
		return "", errors.New("HTML document has no head")
	}
	policy := &html.Node{Type: html.ElementNode, Data: "meta", Attr: []html.Attribute{{Key: "http-equiv", Val: "Content-Security-Policy"}, {Key: "content", Val: documentHTMLStaticPolicy}}}
	head.InsertBefore(policy, head.FirstChild)
	var result bytes.Buffer
	result.WriteString("<!doctype html>")
	if err := html.Render(&result, document); err != nil {
		return "", err
	}
	return result.String(), nil
}

// The fixed bootstrap executes inside the opaque child, not in the native
// application's origin. Blob dependencies are created there (bootstrap.ts:24-47).
func documentHTMLInteractive(bundle documentHTMLBundle) (string, error) {
	data, err := json.Marshal(bundle)
	if err != nil {
		return "", err
	}
	payload := base64.StdEncoding.EncodeToString(data)
	return `<!doctype html><meta charset="utf-8"><script>(()=>{
const bundle=JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(Uint8Array.from(atob("` + payload + `"),c=>c.charCodeAt(0))));
let html=bundle.html;
if(bundle.assets.length){
 const parsed=new DOMParser().parseFromString(html,'text/html');
 for(const asset of bundle.assets){
  const script=asset.kind==='script',attribute=script?'src':'href';
  const url=URL.createObjectURL(new Blob([asset.text],{type:script?'application/javascript':'text/css'}));
  for(const element of parsed.querySelectorAll(script?'script[src]':'link[rel~="stylesheet" i][href]')){
   if(element.getAttribute(attribute)===asset.reference)element.setAttribute(attribute,url);
  }
 }
 html='<!doctype html>'+parsed.documentElement.outerHTML;
}
document.open();document.write(html);document.close();
})()</script>`, nil
}

// The native carrier owns only this fixed, untrusted data page. Authored HTML
// goes exclusively into a sandboxed child. No file URL, preload, IPC binding or
// parent-document callback is provided to the child.
func documentHTMLCarrier(document, tabID string, interactive bool) string {
	name, _ := json.Marshal("dsh-sidebar-html-" + tabID)
	payload := base64.StdEncoding.EncodeToString([]byte(document))
	sandbox := ""
	if interactive {
		sandbox = "allow-scripts"
	}
	return fmt.Sprintf(`<!doctype html><meta charset="utf-8"><style>html,body{margin:0;width:100%%;height:100%%;overflow:hidden}iframe{display:block;border:0;width:100%%;height:100%%}</style><iframe sandbox="%s" title="HTML preview" referrerpolicy="no-referrer"></iframe><script>(()=>{const frame=document.querySelector('iframe');frame.name=%s;const data=Uint8Array.from(atob("%s"),c=>c.charCodeAt(0));const url=URL.createObjectURL(new Blob([data],{type:'text/html'}));frame.src=url;addEventListener('pagehide',()=>URL.revokeObjectURL(url),{once:true});})()</script>`, sandbox, name, payload)
}
