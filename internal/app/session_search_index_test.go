package app

import (
	"slices"
	"testing"

	"dsh-mygo/internal/host/dsh"
)

func TestGlobalSearchIndexFollowsCatalogueAndLiveHits(t *testing.T) {
	a := sidebarSearchFixture()
	a.openGlobalSearch()
	s := &a.globalSearch
	s.history = a.nativeWorkspace.sidebar.search
	check := func(q string, body bool, want ...string) {
		t.Helper()
		hits, _ := s.chats.find(a, &s.history, q, body, false)
		var got []string
		for _, m := range hits {
			got = append(got, s.chats.docs[m.index].id+"/"+m.snippet)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%q body=%t got %q want %q", q, body, got, want)
		}
	}
	check("needle", false, "title-match/needle title and body", "body-match/needle inside the conversation", "other-body/needle in another workspace")
	s.history.projects["project-b"].items = nil
	check("needle", true, "body-match/needle inside the conversation", "title-match/needle title and body")
	check("needle", false, "title-match/needle title and body", "body-match/needle inside the conversation")
	a.sessions[0].Title = "Ｃａｆé"
	check("cafe", false, "title-match/")
	a.sessionNames = map[string]string{"body-match": "Café"}
	check("cafe", false, "body-match/", "title-match/")
	a.sessions[0].UpdatedAt = a.sessions[1].UpdatedAt
	check("cafe", false, "title-match/", "body-match/")
	a.archivedSessions["title-match"] = true
	check("cafe", false, "body-match/")
	a.projects[0].Name = "研发"
	check("研发 Cafe", false, "body-match/")
	a.sessions = nil
	check("研发 Cafe", false)
	s.close()
	if s.chats.docs != nil || s.chats.known != nil || s.chats.folded != nil {
		t.Fatal("closing the palette retained the session index")
	}
}

func TestGlobalSearchRecentOrderAndDeduplication(t *testing.T) {
	a := sidebarSearchFixture()
	a.sessions = nil
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		a.sessions = append(a.sessions, dsh.Session{ID: id, UpdatedAt: int64(len(a.sessions))})
	}
	a.workspaceSessions["project-b"] = []dsh.Session{{ID: "a", UpdatedAt: 999}, {ID: "h", UpdatedAt: 6}}
	var idx sessionSearchIndex
	for _, recent := range []bool{true, false, true} {
		rows, _ := idx.find(a, &sidebarSearch{}, "", false, recent)
		want := "ghfedcba"
		if recent {
			want = want[:5]
		}
		got := ""
		for _, row := range rows {
			got += idx.docs[row.index].id
		}
		if got != want {
			t.Fatalf("recent=%v got %s want %s", recent, got, want)
		}
	}
}
