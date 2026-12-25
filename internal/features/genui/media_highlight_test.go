package genui

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/dlclark/regexp2/v2"
	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui/editor"
)

func TestGenuiShikiCaptureIndices(t *testing.T) {
	e := &genuiHighlightRuntime{vm: goja.New(), regex: map[string]*regexp2.Regexp{}}
	if err := e.installIndices(); err != nil {
		t.Fatal(err)
	}
	value, err := e.vm.RunString(`JSON.stringify((()=>{
 const r=new RegExp('(?<prefix>a)(a)(?=(a))','dg');
 const m=r.exec('aaaa');
 const u=new RegExp('(😀)(x)','du').exec('a😀x');
 class Child extends RegExp {exec(s){return super.exec(s)}}
 const c=new Child('(a)(a)','d').exec('aa');
 const optional=new RegExp('(a)?(b)','d').exec('b');
 return {indices:m.indices,names:m.indices.groups,index:m.index,lastIndex:r.lastIndex,
 unicode:u.indices,child:c.indices,optional:optional.indices};
 })())`)
	if err != nil {
		t.Fatal(err)
	}
	const expected = `{"indices":[[0,2],[0,1],[1,2],[2,3]],"names":{"prefix":[0,1]},"index":0,"lastIndex":2,"unicode":[[1,4],[1,3],[3,4]],"child":[[0,2],[0,1],[1,2]],"optional":[[0,1],null,[0,1]]}`
	if value.String() != expected {
		t.Fatalf("capture indices\n got %s\nwant %s", value.String(), expected)
	}
}

func TestGenuiShikiFullOfficialRegistry(t *testing.T) {
	data, err := os.ReadFile("vendor/highlight/fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct {
		Lang  string              `json:"lang"`
		Code  string              `json:"code"`
		Lines [][]genuiShikiToken `json:"lines"`
	}
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	registry := genuiHighlightRegistryData()
	if len(fixtures) != len(registry.Languages) || len(fixtures) != 60 {
		t.Fatalf("full registry coverage %d/%d", len(fixtures), len(registry.Languages))
	}
	genuiHighlightEngine.Lock()
	defer genuiHighlightEngine.Unlock()
	genuiHighlightEngine.once.Do(func() { genuiHighlightEngine.runtime, genuiHighlightEngine.err = newGenuiHighlightRuntime() })
	if genuiHighlightEngine.err != nil {
		t.Fatal(genuiHighlightEngine.err)
	}
	e := genuiHighlightEngine.runtime
	count := 0
	for _, fixture := range fixtures {
		t.Run(fixture.Lang, func(t *testing.T) {
			previous := goja.Undefined()
			lines := strings.Split(fixture.Code, "\n")
			if len(lines) != len(fixture.Lines) {
				t.Fatalf("fixture line count %d/%d", len(lines), len(fixture.Lines))
			}
			for i, line := range lines {
				value, err := e.line(goja.Undefined(), e.vm.ToValue(fixture.Lang), e.vm.ToValue(line), previous)
				if err != nil {
					t.Fatalf("line %d: %v", i, err)
				}
				object := value.ToObject(e.vm)
				previous = object.Get("state")
				var got []genuiShikiToken
				if err := e.vm.ExportTo(object.Get("tokens"), &got); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, fixture.Lines[i]) {
					t.Errorf("official Node/Goja tokens differ on line %d %q\n got: %+v\nwant: %+v", i, line, got, fixture.Lines[i])
				}
				count += len(got)
			}
		})
	}
	dynamic, err := e.vm.RunString(`JSON.stringify({count:__genuiUncompiledPatterns.size,errors:[...__genuiHighlightConstructionErrors].filter(([pattern])=>__genuiUncompiledPatterns.has(pattern))})`)
	if err != nil {
		t.Fatal(err)
	}
	var dynamicRules struct {
		Count  int        `json:"count"`
		Errors [][]string `json:"errors"`
	}
	if err := json.Unmarshal([]byte(dynamic.String()), &dynamicRules); err != nil {
		t.Fatal(err)
	}
	if dynamicRules.Count == 0 || len(dynamicRules.Errors) != 0 {
		t.Errorf("dynamic Unicode end rules: %s", dynamic.String())
	}
	if len(e.regexErrors) > 0 {
		unique := map[string]bool{}
		for _, err := range e.regexErrors {
			unique[err] = true
		}
		messages := make([]string, 0, len(unique))
		for err := range unique {
			messages = append(messages, err)
		}
		sort.Strings(messages)
		for _, err := range messages {
			t.Log(err)
		}
		t.Errorf("unexpected regex compatibility errors: %d unique", len(messages))
	}
	t.Logf("compared all %d official grammars and %d tokens against official modern Node regex engine", len(fixtures), count)
}

func TestGenuiShikiActualOfficialTokens(t *testing.T) {
	samples := map[string]string{
		"typescript": "// official TypeScript\ninterface User { name: string }\nconst count: number = 42;\nfunction greet(user: User) { return `Hello ${user.name}`; }",
		"powershell": "# official PowerShell\nfunction Get-Greeting {\n param([string]$Name)\n $count = 42\n Write-Host \"Hello $Name\"\n}",
		"python":     "# official Python\ndef greet(name: str):\n    message = f\"Hello {name}\"\n    return message\n",
		"html":       "<!-- embedded languages -->\n<style>\n.demo { color: red; }\n</style>\n<script>\nconst answer = 42;\nfunction greet(name) { return `Hi ${name}`; }\n</script>\n<div class=\"demo\">Hello</div>",
	}
	for lang, code := range samples {
		t.Run(lang, func(t *testing.T) {
			tokenizer := newGenuiHighlightTokenizer(lang)
			state := uint64(0)
			colored := 0
			kinds := map[editor.TokenKind]int{}
			for _, line := range strings.Split(code, "\n") {
				tokens, next := tokenizer.Tokenize(line, state, nil)
				state = next
				if tokenizer.err != nil {
					t.Fatal(tokenizer.err)
				}
				start := 0
				for _, token := range tokens {
					if token.End < start || token.End > len(line) {
						t.Fatalf("invalid byte offset %v for %q", token, line)
					}
					if token.Kind != editor.TokenText {
						colored += token.End - start
					}
					kinds[token.Kind]++
					start = token.End
				}
				if start != len(line) {
					t.Fatalf("incomplete coverage %d/%d", start, len(line))
				}
			}
			if colored == 0 || len(kinds) < 3 {
				t.Fatalf("official tokens missing: colored=%d kinds=%v", colored, kinds)
			}
			t.Logf("official native tokens: colored bytes=%d kinds=%v states=%d", colored, kinds, len(tokenizer.states))
		})
	}
	genuiHighlightEngine.Lock()
	defer genuiHighlightEngine.Unlock()
	if errors := genuiHighlightEngine.runtime.regexErrors; len(errors) > 0 {
		for _, err := range errors {
			t.Log(err)
		}
		t.Fatalf("unexpected RegExp errors: %d", len(errors))
	}
}
