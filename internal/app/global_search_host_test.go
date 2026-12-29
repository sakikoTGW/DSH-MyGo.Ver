package app

import (
	"strings"
	"testing"
)

func TestGlobalSearchSharesOneBodyRequestPerHost(t *testing.T) {
	const parse = "const q=JSON.parse(line);"
	carrier := strings.Replace(workspaceListsCarrier56, parse, parse+`
 if(q.op==='call'&&q.service==='session'&&q.method==='search'){
  const {query}=q.args[0];
  requests.push({op:query});
  respond(q,{items:[{sessionId:'lists-b',snippet:query+' B'},{sessionId:'lists-a',snippet:query+' A'}],hasMore:true});
  continue;
 }`, 1)
	f := newWorkspaceListsFixtureWithCarrier56(t, carrier)
	a := f.a
	a.window = nil // Run requests synchronously without a native window.
	s := &a.globalSearch.history
	defer a.globalSearch.close()
	a.syncSessionSearch(s, "one")
	a.syncSessionSearch(s, "one")
	rows, more := a.sessionSearchRows(s, "one", true)
	if !more || len(rows) != 2 || rows[0].path != a.projects[0].Path || rows[1].path != a.projects[1].Path {
		t.Fatalf("shared Host lost project order or pagination: %+v, more=%v", rows, more)
	}
	for _, row := range rows {
		if row.path == f.first.Path && row.snippet != "one A" || row.path == f.second.Path && row.snippet != "one B" {
			t.Fatalf("hit assigned to the wrong workspace: %+v", row)
		}
	}
	a.isolateWorkspaces = true
	a.syncSessionSearch(s, "one")
	if rows, _ := a.sessionSearchRows(s, "one", true); len(rows) != 1 || rows[0].path != f.first.Path {
		t.Fatalf("disconnected workspace retained a hit: %+v", rows)
	}
	a.isolateWorkspaces = false
	a.syncSessionSearch(s, "one")
	old := s.ctx
	a.syncSessionSearch(s, "two")
	page := s.projects[f.second.Path]
	if old == nil || old.Err() == nil || page == nil || len(page.items) != 2 || page.items[0].Snippet != "two B" {
		t.Fatal("superseded search retained its context or results")
	}
	if calls := f.requests(t); len(calls) != 2 || calls[0].Op != "one" || calls[1].Op != "two" {
		t.Fatalf("expected one Host call per query, got %+v", calls)
	}
}
