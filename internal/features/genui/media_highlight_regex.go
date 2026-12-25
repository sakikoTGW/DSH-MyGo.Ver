package genui

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/dlclark/regexp2/v2"
	"github.com/dop251/goja"
)

// Goja's RegExp lacks only the /d result here: use the same regexp2 ECMA
// engine Goja already uses, returning real capture positions (not substring
// searches, which are wrong for repeated/lookaround/nested captures). The JS
// shim preserves native RegExp slots and subclass/exec semantics required by
// oniguruma-to-es's EmulatedRegExp.
const genuiIndicesShim = `(function(){
 const Native=RegExp, exec=Native.prototype.exec;
 const flagsGetter=Object.getOwnPropertyDescriptor(Native.prototype,'flags').get;
 function IndexedRegExp(pattern, flags) {
   if (flags===undefined && pattern instanceof Native) flags=pattern.flags;
   const indexed=String(flags||'').includes('d');
   let result;
   try {
     result=Reflect.construct(Native,[pattern,String(flags||'').replace(/d/g,'')],new.target||Native);
   } catch(error) { __genuiRegexError(String(error)); throw error; }
   if(indexed) Object.defineProperty(result,'hasIndices',{value:true});
   return result;
 }
 Object.setPrototypeOf(IndexedRegExp,Native);
 IndexedRegExp.prototype=Native.prototype;
 Object.defineProperty(Native.prototype,'flags',{configurable:true,get(){
   const flags=flagsGetter.call(this); return this.hasIndices?'d'+flags:flags;
 }});
 Native.prototype.exec=function(input){
   if(!this.hasIndices) return exec.call(this,input);
   input=String(input);
   const useIndex=this.global||this.sticky;
   const start=useIndex?Math.max(0,Number(this.lastIndex)||0):0;
   const result=__genuiRegexMatch(this.source,this.flags,input,start);
   if(!result){ if(useIndex)this.lastIndex=0; return null; }
   const indices=result.indices.map(pair=>pair===null?undefined:pair);
   const match=indices.map(pair=>pair===undefined?undefined:input.slice(pair[0],pair[1]));
   match.index=indices[0][0]; match.input=input; match.indices=indices;
   match.groups=undefined; indices.groups=undefined;
   const names=Object.keys(result.names);
   if(names.length){
     match.groups=Object.create(null); indices.groups=Object.create(null);
     for(const name of names){const pair=result.names[name];
       match.groups[name]=pair===null?undefined:input.slice(pair[0],pair[1]);
       indices.groups[name]=pair===null?undefined:pair;
     }
   }
   if(useIndex)this.lastIndex=indices[0][1];
   return match;
 };
 globalThis.RegExp=IndexedRegExp;
})();`

type genuiRegexResult struct {
	Indices [][]int          `json:"indices"`
	Names   map[string][]int `json:"names"`
}

func (e *genuiHighlightRuntime) installIndices() error {
	if err := e.vm.Set("__genuiRegexError", func(message string) {
		// Expected feature probes (/v, modifier groups) deliberately fail.
		if !strings.Contains(message, "'v'") && !strings.Contains(message, "(?i:") {
			e.regexErrors = append(e.regexErrors, message)
		}
	}); err != nil {
		return err
	}
	if err := e.vm.Set("__genuiRegexMatch", func(pattern, flags, input string, start int) goja.Value {
		result, err := e.matchIndices(pattern, flags, input, start)
		if err != nil {
			e.regexErrors = append(e.regexErrors, err.Error())
			panic(e.vm.NewGoError(err))
		}
		if result == nil {
			return goja.Null()
		}
		// A typed nil []int exports as an empty JS array, whereas /d needs
		// undefined for an unmatched group. Use untyped nil (JS null), then
		// the shim changes it to undefined, preserving JSON serialization.
		indices := make([]any, len(result.Indices))
		for i, pair := range result.Indices {
			if pair != nil {
				indices[i] = pair
			}
		}
		names := make(map[string]any, len(result.Names))
		for name, pair := range result.Names {
			if pair != nil {
				names[name] = pair
			} else {
				names[name] = nil
			}
		}
		return e.vm.ToValue(map[string]any{"indices": indices, "names": names})
	}); err != nil {
		return err
	}
	_, err := e.vm.RunString(genuiIndicesShim)
	return err
}

func (e *genuiHighlightRuntime) matchIndices(pattern, flags, input string, start int) (*genuiRegexResult, error) {
	key := flags + "\x00" + pattern
	re := e.regex[key]
	if re == nil {
		options := regexp2.ECMAScript
		for _, flag := range flags {
			switch flag {
			case 'i':
				options |= regexp2.IgnoreCase
			case 'm':
				options |= regexp2.Multiline
			case 's':
				options |= regexp2.Singleline
			case 'u':
				options |= regexp2.Unicode
			}
		}
		var err error
		re, err = regexp2.Compile(pattern, options)
		if err != nil {
			return nil, fmt.Errorf("Shiki indexed RegExp /%s/%s: %w", pattern, flags, err)
		}
		re.MatchTimeout = 250 * time.Millisecond
		e.regex[key] = re
	}
	var runes []rune
	var units []int
	if strings.Contains(flags, "u") {
		runes = []rune(input)
		units = make([]int, len(runes)+1)
		for i, char := range runes {
			width := 1
			if char > 0xffff {
				width = 2
			}
			units[i+1] = units[i] + width
		}
	} else {
		encoded := utf16.Encode([]rune(input))
		runes = make([]rune, len(encoded))
		units = make([]int, len(encoded)+1)
		for i, char := range encoded {
			runes[i], units[i+1] = rune(char), i+1
		}
	}
	if start > units[len(units)-1] {
		return nil, nil
	}
	startRune := 0
	for startRune < len(runes) && units[startRune+1] <= start {
		startRune++
	}
	match, err := re.FindRunesMatchStartingAt(runes, startRune)
	if err != nil {
		return nil, err
	}
	if match == nil || (strings.Contains(flags, "y") && units[match.RuneIndex] != start) {
		return nil, nil
	}
	result := &genuiRegexResult{Indices: make([][]int, len(match.Groups())), Names: map[string][]int{}}
	for i, group := range match.Groups() {
		if len(group.Captures) != 0 {
			result.Indices[i] = []int{units[group.RuneIndex], units[group.RuneIndex+group.RuneLength]}
		}
	}
	for _, name := range re.GetGroupNames() {
		if name == "" {
			continue
		}
		if _, err := strconv.Atoi(name); err == nil {
			continue
		}
		group := match.GroupByName(name)
		result.Names[name] = nil
		if group != nil && len(group.Captures) != 0 {
			result.Names[name] = []int{units[group.RuneIndex], units[group.RuneIndex+group.RuneLength]}
		}
	}
	return result, nil
}
