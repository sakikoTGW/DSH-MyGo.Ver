package genui

import (
	"strings"
	"time"

	"github.com/dlclark/regexp2/v2"
	"github.com/dop251/goja"
)

// twitter-text's original regexes intentionally match UTF-16 surrogate pairs.
// Execute them with ECMAScript UTF-16 semantics, including unmatched captures,
// rather than Goja's fast Go regexp path (whose Unicode rune model differs).
func advancedInstallTwitterRegex(vm *goja.Runtime) error {
	cache := map[string]*regexp2.Regexp{}
	if err := vm.Set("__mygoTwitterExec", func(source, flags, input string, start int) goja.Value {
		key := source + "\x00" + flags
		re := cache[key]
		if re == nil {
			options := regexp2.ECMAScript
			if strings.Contains(flags, "i") {
				options |= regexp2.IgnoreCase
			}
			if strings.Contains(flags, "m") {
				options |= regexp2.Multiline
			}
			if strings.Contains(flags, "s") {
				options |= regexp2.Singleline
			}
			var err error
			re, err = regexp2.Compile(advancedTwitterRegexSource(source), options)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			re.MatchTimeout = 250 * time.Millisecond
			cache[key] = re
		}
		units := advancedTwitterUnits(input)
		if start > len(units) {
			return goja.Null()
		}
		match, err := re.FindRunesMatchStartingAt(units, start)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if match == nil || strings.Contains(flags, "y") && match.RuneIndex != start {
			return goja.Null()
		}
		indices := make([]any, len(match.Groups()))
		for i, group := range match.Groups() {
			if len(group.Captures) > 0 {
				indices[i] = []int{group.RuneIndex, group.RuneIndex + group.RuneLength}
			}
		}
		return vm.ToValue(indices)
	}); err != nil {
		return err
	}
	_, err := vm.RunString(`(function(){
  let last=null;
  for(let i=1;i<=9;i++) Object.defineProperty(RegExp,'$'+i,{configurable:true,get:function(){return last&&last[i]!==undefined?last[i]:'';}});
  for(const key of ['lastMatch','$&','lastParen','$+','leftContext','$'+String.fromCharCode(96),'rightContext',"$'",'input','$_']) {
   Object.defineProperty(RegExp,key,{configurable:true,get:function(){
    if(!last)return '';
    if(key==='lastMatch'||key==='$&')return last[0];
    if(key==='lastParen'||key==='$+')return last[last.length-1]||'';
    if(key==='leftContext'||key==='$'+String.fromCharCode(96))return last.input.slice(0,last.index);
    if(key==='rightContext'||key==="$'")return last.input.slice(last.index+last[0].length);
    return last.input;
   }});
  }
  RegExp.prototype.exec=function(value){
   const input=String(value), indexed=this.global||this.sticky;
   const from=indexed?Math.max(0,Number(this.lastIndex)||0):0;
   const pairs=__mygoTwitterExec(this.source,this.flags,input,from);
   if(pairs===null){if(indexed)this.lastIndex=0;return null;}
   const result=pairs.map(pair=>pair===null?undefined:input.slice(pair[0],pair[1]));
   result.index=pairs[0][0];result.input=input;result.groups=undefined;
   if(indexed)this.lastIndex=pairs[0][1];last=result;return result;
  };
 })();`)
	return err
}
