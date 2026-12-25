package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// ui-input-trigger/src/client/controller.ts:321-334 adjudicates a space typed
// after a leading token: only sources implementing matchSpace participate, and
// the first answer wins. The platform still delivers the space character after
// a consumed key, so the claimed case must leave no trailing space.
func TestComposerLeadingSpaceAdjudicationParity65(t *testing.T) {
	source := func(body string) string {
		return `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Space source',order:-10,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 ` + body + `
 });
}}`
	}
	for _, tc := range []struct {
		name       string
		logic      string
		wantDraft  string
		wantLog    string
		wantNotice string
	}{
		{
			name:      "text outcome replaces the token",
			logic:     source(`matchSpace:function(session,token){ctx.log('space:'+session.sessionId+':'+token);return {text:'claimed '}}`),
			wantDraft: "claimed ",
			wantLog:   "space:input-trigger-64:/cmd",
		},
		{
			name:      "handled consumes the space",
			logic:     source(`matchSpace:function(){return 'handled'}`),
			wantDraft: "/cmd",
		},
		{
			name:      "claim enters command mode",
			logic:     source(`matchSpace:function(){return {claim:{name:'plan',token:'/plan ',submit:function(){return Promise.resolve({kind:'success'})}}}}`),
			wantDraft: "/plan ",
		},
		{
			name:      "no claim keeps the space",
			logic:     source(`matchSpace:function(){return undefined}`),
			wantDraft: "/cmd ",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, view := inputTriggerComposer64(t)
			runtime := inputTriggerRuntime64(t, a, tc.logic)
			view.Type("/cmd")
			view.Frame()
			view.TypeKey(0, ui.KeySpace, " ")
			view.Frame()
			if a.draft != tc.wantDraft {
				t.Fatalf("draft after space = %q, want %q; texts=%q", a.draft, tc.wantDraft, view.Texts())
			}
			if tc.wantLog != "" {
				found := false
				for _, problem := range runtime.Problems() {
					if strings.Contains(problem.Message, tc.wantLog) {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("matchSpace did not receive session and token: %+v", runtime.Problems())
				}
			}
			if tc.wantNotice != "" && !strings.Contains(a.notice, tc.wantNotice) {
				t.Fatalf("notice = %q, want %q", a.notice, tc.wantNotice)
			}
		})
	}
}
