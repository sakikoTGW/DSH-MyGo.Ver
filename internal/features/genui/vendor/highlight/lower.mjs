// Preserve Unicode-set and scoped-modifier semantics on runtimes without /v.
// Hex spelling avoids regjsparser's escaped-punctuation range limitation and
// prevents valid /v punctuation escapes from becoming invalid /u escapes.
import rewrite from 'regexpu-core'
export function punctuationEscapes(pattern) {
  let result=''
  for(let i=0;i<pattern.length;i++) {
    if(pattern[i]!=='\\'||i+1===pattern.length){result+=pattern[i];continue}
    const c=pattern[++i],n=c.charCodeAt(0)
    result+='\\'+(n>=33&&n<=126&&!/[A-Za-z0-9_]/.test(c)&&c!=='\\'?'x'+n.toString(16).padStart(2,'0'):c)
  }
  return result
}
export function lowerModernDetails(details) {
  let flags=details.flags
  const pattern=rewrite(punctuationEscapes(details.pattern),flags,{unicodeSetsFlag:'transform',modifiers:'transform',onNewFlags:next=>{flags=next}})
  return {...details,pattern:punctuationEscapes(pattern),flags}
}
export const officialRegexOptions={global:true,hasIndices:true,lazyCompileLength:Infinity,rules:{allowOrphanBackrefs:true,asciiWordBoundaries:true,captureGroup:true,recursionLimit:5,singleline:true}}
