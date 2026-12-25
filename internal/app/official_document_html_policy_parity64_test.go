package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func documentHTMLNodes64(t *testing.T, source string) []*html.Node {
	t.Helper()
	root, err := html.Parse(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	var nodes []*html.Node
	var visit func(*html.Node)
	visit = func(node *html.Node) {
		if node.Type == html.ElementNode {
			nodes = append(nodes, node)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)
	return nodes
}

func TestHTMLStaticPolicyParity64(t *testing.T) {
	input := `<!doctype html><html><head><meta http-equiv="refresh" content="0;url=https://refuse.invalid"><base href="https://refuse.invalid"><link rel="stylesheet" href="style.css"><style>p{color:red;background:url(https://refuse.invalid/x)}</style></head><body onload="attack()"><h1>静态文档</h1><p class="kept" style="color:blue">内容</p><script>attack()</script><noscript><img src="https://refuse.invalid"></noscript><a href="javascript:attack()" ping="https://refuse.invalid">link</a><form action="https://refuse.invalid"><input name="private"></form><iframe srcdoc="<script>attack()</script>"></iframe><object data="file:///private"></object><embed src="file:///private"><template shadowrootmode="open"><script>attack()</script></template><svg viewBox="0 0 10 10"><a xlink:href="https://refuse.invalid"><path d="M0 0L10 10"/></a><set attributeName="href" to="https://refuse.invalid"/><foreignObject><iframe src="https://refuse.invalid"></iframe></foreignObject></svg><img src="data:image/png;base64,AA==" alt="kept"><img src="https://refuse.invalid/image" srcset="https://refuse.invalid/second 2x"></body></html>`
	output, err := documentHTMLStatic([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	nodes := documentHTMLNodes64(t, output)
	policy, images, style, path := 0, 0, false, false
	for _, node := range nodes {
		switch node.Data {
		case "script", "noscript", "base", "link", "iframe", "frame", "object", "embed", "form", "input", "template", "set", "animate", "foreignObject":
			t.Fatalf("static content retained executable/resource element %s", node.Data)
		case "meta":
			policy++
			value, _ := documentHTMLAttribute(node, "content")
			if value != "default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; media-src data:; connect-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'none'" || node.Parent.Data != "head" || node.Parent.FirstChild != node {
				t.Fatalf("static CSP is not the first head instruction: %q", value)
			}
		case "img":
			if src, _ := documentHTMLAttribute(node, "src"); src != "" {
				images++
				if src != "data:image/png;base64,AA==" {
					t.Fatalf("static hosted/local image survived: %q", src)
				}
			}
		case "style":
			style = true
		case "path":
			path = true
		}
		for _, attr := range node.Attr {
			key := strings.ToLower(attr.Key)
			if key == "href" || key == "srcset" || key == "action" || key == "ping" || strings.HasPrefix(key, "on") || strings.HasPrefix(key, "shadowroot") {
				t.Fatalf("unsafe static attribute %s on %s", attr.Key, node.Data)
			}
		}
	}
	if policy != 1 || images != 1 || !style || !path || !strings.Contains(output, "静态文档") || !strings.Contains(output, `class="kept"`) {
		t.Fatalf("static safe presentation missing: policies=%d images=%d style=%v path=%v", policy, images, style, path)
	}
	if _, err := documentHTMLStatic([]byte{255}); err == nil {
		t.Fatal("static preview accepted malformed UTF-8")
	}
}

func TestHTMLDependencySelectionParity64(t *testing.T) {
	input := `<link rel="STYLESHEET alternate" href="main.css?v=1&amp;x=2"><script src="./app.js"></script><script defer src="./app.js"></script><script type="application/javascript" src="./other.JS#part"></script><script src="https://refuse.invalid/a.js"></script><script src="//refuse.invalid/a.js"></script><script type="module" src="module.js"></script><script type="application/ld+json" src="data.js"></script><script src="file:///private.js"></script><script src="/absolute.js"></script><script src="data:text/javascript,1"></script><script>fetch('./dynamic.js')</script><link rel="icon" href="icon.css"><template><script src="nested.js"></script></template><!-- <script src="comment.js"></script> -->`
	var read []string
	bundle, err := documentHTMLPack(t.Context(), []byte(input), func(ctx context.Context, reference string) (documentHTMLFile, error) {
		read = append(read, reference)
		return documentHTMLFile{Data: []byte(`@import './nested.css';body{background:url(./image.png)}`)}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"main.css?v=1&x=2", "./app.js", "./other.JS#part"}
	if !reflect.DeepEqual(read, want) || len(bundle.Assets) != 3 || bundle.Assets[0].Kind != "stylesheet" || bundle.Assets[1].Kind != "script" {
		t.Fatalf("direct dependency selection: reads=%q assets=%+v", read, bundle.Assets)
	}
	for _, base := range []string{"https://refuse.invalid/assets/", "./assets/", "file:///private/"} {
		if _, err := documentHTMLPack(t.Context(), []byte(`<base href="`+base+`">`+input), func(context.Context, string) (documentHTMLFile, error) {
			t.Fatal("a base href caused a native local dependency read")
			return documentHTMLFile{}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHTMLDependencyPathRefusalsParity64(t *testing.T) {
	for _, input := range []string{"%2fprivate.js", "%5Cprivate.js", "C%3A/private.js", "%00.js", "bad%zz.js", "a\\b.js", "/absolute.js", "https://refuse.invalid/a.js", ""} {
		if _, err := documentHTMLRelativePath(input); err == nil {
			t.Errorf("accepted non-relative or malformed dependency %q", input)
		}
	}
	for input, want := range map[string]string{"./a%20b.js?version=1#part": "./a b.js", "../shared.css": "../shared.css", "a%2520b.js": "a%20b.js", "a+b.js": "a+b.js"} {
		if path, err := documentHTMLRelativePath(input); err != nil || path != want {
			t.Errorf("relative decode %q = %q, %v; want %q", input, path, err, want)
		}
	}
}

func TestHTMLDependencyBudgetsAndAtomicFailureParity64(t *testing.T) {
	root := []byte(`<script src="a.js"></script>`)
	t.Run("four MiB inclusive", func(t *testing.T) {
		if bundle, err := documentHTMLPack(t.Context(), root, func(context.Context, string) (documentHTMLFile, error) {
			return documentHTMLFile{Data: bytes.Repeat([]byte(" "), 4*1024*1024)}, nil
		}); err != nil || len(bundle.Assets) != 1 {
			t.Fatalf("4MiB asset rejected: %v", err)
		}
	})
	for name, input := range map[string][]byte{"root exceeds 32MiB": bytes.Repeat([]byte(" "), 32*1024*1024+1), "asset exceeds 4MiB": root, "aggregate exceeds 32MiB": []byte(strings.Repeat(`<script src="a.js"></script>`, 1) + `<script src="b.js"></script><script src="c.js"></script><script src="d.js"></script><script src="e.js"></script><script src="f.js"></script><script src="g.js"></script><script src="h.js"></script>`)} {
		t.Run(name, func(t *testing.T) {
			assetBytes := 4 * 1024 * 1024
			if name == "asset exceeds 4MiB" {
				assetBytes++
			}
			bundle, err := documentHTMLPack(t.Context(), input, func(context.Context, string) (documentHTMLFile, error) {
				return documentHTMLFile{Data: bytes.Repeat([]byte(" "), assetBytes)}, nil
			})
			if err == nil || bundle.HTML != "" || len(bundle.Assets) != 0 {
				t.Fatalf("oversize published a partial package: assets=%d err=%v", len(bundle.Assets), err)
			}
		})
	}
	t.Run("32MiB inclusive", func(t *testing.T) {
		input := append(append([]byte{}, root...), bytes.Repeat([]byte(" "), 28*1024*1024-len(root))...)
		if _, err := documentHTMLPack(t.Context(), input, func(context.Context, string) (documentHTMLFile, error) {
			return documentHTMLFile{Data: bytes.Repeat([]byte(" "), 4*1024*1024)}, nil
		}); err != nil {
			t.Fatalf("exact aggregate limit rejected: %v", err)
		}
	})
	for _, count := range []int{64, 65} {
		t.Run(fmt.Sprintf("distinct assets %d", count), func(t *testing.T) {
			var input strings.Builder
			for index := range count {
				fmt.Fprintf(&input, `<script src="%d.js"></script>`, index)
			}
			calls := 0
			bundle, err := documentHTMLPack(t.Context(), []byte(input.String()), func(context.Context, string) (documentHTMLFile, error) { calls++; return documentHTMLFile{}, nil })
			if count == 64 && (err != nil || len(bundle.Assets) != 64) || count == 65 && (err == nil || len(bundle.Assets) != 0 || calls != 64) {
				t.Fatalf("asset count %d: published=%d calls=%d err=%v", count, len(bundle.Assets), calls, err)
			}
		})
	}
	for _, bad := range []struct {
		name string
		data []byte
		err  error
	}{{"refused", nil, errors.New("file permission refused")}, {"invalid UTF8", []byte{255}, nil}} {
		t.Run(bad.name, func(t *testing.T) {
			bundle, err := documentHTMLPack(t.Context(), root, func(context.Context, string) (documentHTMLFile, error) {
				return documentHTMLFile{Data: bad.data}, bad.err
			})
			if err == nil || bundle.HTML != "" || len(bundle.Assets) != 0 {
				t.Fatal("refused/malformed dependency published a partial package")
			}
		})
	}
}

func TestHTMLPackingCancellationParity64(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	calls := 0
	bundle, err := documentHTMLPack(ctx, []byte(`<script src="one.js"></script><script src="two.js"></script>`), func(context.Context, string) (documentHTMLFile, error) {
		calls++
		cancel()
		return documentHTMLFile{Data: []byte("late")}, nil
	})
	if !errors.Is(err, context.Canceled) || bundle.HTML != "" || calls != 1 {
		t.Fatalf("late read survived cancellation: calls=%d err=%v", calls, err)
	}
	_, err = documentHTMLPack(ctx, []byte(`<script src="one.js"></script>`), func(context.Context, string) (documentHTMLFile, error) {
		t.Fatal("read after abort")
		return documentHTMLFile{}, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func documentHTMLPayload64(t *testing.T, source string) string {
	t.Helper()
	_, tail, found := strings.Cut(source, `atob("`)
	if !found {
		t.Fatal("fixed bootstrap has no encoded payload")
	}
	encoded, _, found := strings.Cut(tail, `")`)
	if !found {
		t.Fatal("invalid fixed bootstrap payload")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestHTMLCarrierOpaqueSandboxParity64(t *testing.T) {
	for _, interactive := range []bool{false, true} {
		document := `<h1>private content</h1><script>parent.document.body.innerHTML='escape'</script>`
		carrier := documentHTMLCarrier(document, `tab-\"</script>`, interactive)
		frames := 0
		for _, node := range documentHTMLNodes64(t, carrier) {
			if node.Data == "iframe" {
				frames++
				grant, found := documentHTMLAttribute(node, "sandbox")
				want := ""
				if interactive {
					want = "allow-scripts"
				}
				if !found || grant != want {
					t.Fatalf("sandbox grants=%q want=%q", grant, want)
				}
			}
		}
		if frames != 1 || documentHTMLPayload64(t, carrier) != document || strings.Contains(carrier, "parent.document") || strings.Contains(carrier, "private content") || strings.Contains(carrier, "allow-same-origin") || strings.Contains(carrier, "file://") || strings.Contains(carrier, "postMessage") {
			t.Fatal("carrier exposed authored HTML, an origin grant or a parent bridge")
		}
	}
	bundle := documentHTMLBundle{HTML: `<script src="a.js"></script>`, Assets: []documentHTMLAsset{{Kind: "script", Reference: "a.js", Text: "console.log('</script>你好')"}}}
	bootstrap, err := documentHTMLInteractive(bundle)
	if err != nil {
		t.Fatal(err)
	}
	var decoded documentHTMLBundle
	if err := json.Unmarshal([]byte(documentHTMLPayload64(t, bootstrap)), &decoded); err != nil || !reflect.DeepEqual(bundle, decoded) {
		t.Fatalf("interactive payload changed or escaped the fixed script: %v", err)
	}
}
