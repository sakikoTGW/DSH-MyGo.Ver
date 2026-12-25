import { createHighlighterCoreSync, createCssVariablesTheme } from '@shikijs/core'
import { createJavaScriptRegexEngine, defaultJavaScriptRegexConstructor } from '@shikijs/engine-javascript'
import { EmulatedRegExp, toRegExpDetails } from 'oniguruma-to-es'
import { lowerModernDetails, officialRegexOptions } from './lower.mjs'

// Preserve the official modern conversion, including its rejected patterns.
// Build-time regexpu lowers /v sets and modifier groups without changing capture
// numbers. Dynamic end rules still use the official converter in the runtime.
const precompiled=Object.create(null)
const modern=globalThis.__genuiUseModernRegex===true
const uncompiled=new Set()
globalThis.__genuiUncompiledPatterns=uncompiled
const constructionErrors=globalThis.__genuiHighlightConstructionErrors=new Map()
const engine = createJavaScriptRegexEngine({
  forgiving: true,
  regexConstructor: pattern => {
   try{
    if(modern)return defaultJavaScriptRegexConstructor(pattern,{lazyCompileLength:Number.POSITIVE_INFINITY})
    const details=precompiled[pattern]
    if(details){
      if(details.error)throw new Error(details.error)
      return details.options?new EmulatedRegExp(details.pattern,details.flags,details.options):new RegExp(details.pattern,details.flags)
    }
    uncompiled.add(pattern)
    const dynamic=lowerModernDetails(toRegExpDetails(pattern,{...officialRegexOptions,target:'ES2025'}))
    return dynamic.options?new EmulatedRegExp(dynamic.pattern,dynamic.flags,dynamic.options):new RegExp(dynamic.pattern,dynamic.flags)
   }catch(error){constructionErrors.set(pattern,String(error));throw error}
  },
})
const highlighter = createHighlighterCoreSync({
  themes: [createCssVariablesTheme({ name: 'css-variables', variablePrefix: '--shiki-', fontStyle: true })],
  langs: [], engine,
})
const loaded = new Set()
const clock=()=>globalThis.performance?performance.now():Date.now()
const metrics=globalThis.__genuiHighlightMetrics={engine:modern?'official-shiki-javascript':'official-shiki-goja',initializedAt:clock(),lines:0,language:'',lastFinishedAt:0,lastDurationMs:0,totalDurationMs:0}
globalThis.__genuiHighlightLine = (lang, code, previous) => {
  const started=clock()
  if (!loaded.has(lang)) {
    if(!modern)for(const patterns of JSON.parse(__genuiLoadCompiled(lang)))Object.assign(precompiled,patterns)
    highlighter.loadLanguageSync(JSON.parse(__genuiLoadGrammar(lang)))
    loaded.add(lang)
  }
  const tokens = highlighter.codeToTokensBase(code, {
    lang, theme: 'css-variables', grammarState: previous || undefined,
    // Same official cutoff; no time-based partial stream in a slow interpreter.
    tokenizeMaxLineLength: 1000, tokenizeTimeLimit: 0,
  })
  const state = highlighter.getLastGrammarState(tokens)
  const frames = []
  for (let stack = state.getInternalStack('css-variables'); stack; stack = stack.parent)
    frames.push(stack.toStateStackFrame())
  metrics.lines++;metrics.language=lang;metrics.lastFinishedAt=clock();metrics.lastDurationMs=metrics.lastFinishedAt-started;metrics.totalDurationMs+=metrics.lastDurationMs
  return { tokens: tokens[0], state, key: JSON.stringify(frames) }
}
