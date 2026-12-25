package app

import (
	"dsh-mygo/internal/host/dsh"
	"os"
	"strconv"
	"testing"
)

func TestCachedChatProjectionTracksChanges(t *testing.T) {
	a := readingDesktop(t, readingReport(t))
	first := a.chatRows()
	second := a.chatRows()
	if len(first) == 0 || &first[0] != &second[0] {
		t.Fatal("stationary chat was rebuilt")
	}
	a.setExpanded("process:turn:1", true)
	if len(a.chatRows()) <= len(first) {
		t.Fatal("turn disclosure did not refresh")
	}
	a.transcript.set(nil)
	a.transcript.chunk("draft", 0, "a")
	a.chatRows()
	a.transcript.chunk("draft", 1, "b")
	if got := a.chatRows()[0].messages[0].Text; got != "ab" {
		t.Fatalf("stale live text: %q", got)
	}
	a.transcript.clearAttempt()
	if len(a.chatRows()) != 0 {
		t.Fatal("cleared stream stayed visible")
	}
	a.showSession(dsh.Session{ID: "replacement", Messages: readingMessages(2)})
	if len(a.chatRows()) != 4 || len(a.transcript.chat.marks) != 2 {
		t.Fatal("wrong replacement session")
	}
}

func TestLongChatReleasesConsumedHistory(t *testing.T) {
	messages := readingMessages(160)
	a := readingDesktop(t, messages)
	backlog := a.historyBacklog
	a.chatRows()
	if !a.loadOlderHistory() || a.transcript.chat != nil || backlog[len(backlog)-1].ID != "" {
		t.Fatal("page still retained by backlog or old projection")
	}
	for a.loadOlderHistory() {
	}
	if a.historyBacklog != nil || len(a.chatRows()) != len(messages) || messages[0].ID == "" {
		t.Fatal("lost history or modified caller's slice")
	}
}

func TestTurnMarkWindowBounds(t *testing.T) {
	for _, pos := range []int{0, 40, 2304, 4999} {
		first, end := turnMarkWindow(5000, float32(pos*turnMarkPitch), 420)
		if first > pos || end <= pos || end-first > 33 || first < 0 || end > 5000 {
			t.Fatalf("mark %d not in a bounded window [%d,%d)", pos, first, end)
		}
	}
}

func TestSharedHostReusesPendingStartup(t *testing.T) {
	starting := &projectRuntime{ready: make(chan struct{})}
	a := &desktop{runtimes: map[string]*projectRuntime{"one": starting}}
	got, err := a.startProjectRuntime("two")
	if err != nil || got != starting || a.runtimes["two"] != starting {
		t.Fatalf("did not share pending Host: %v", err)
	}
}

func TestForkProgressStaysInWorkspace(t *testing.T) {
	a := readingDesktop(t, readingMessages(1))
	key := sessionForkKey{a.client, a.project.Path, a.sessionID}
	a.pendingForks = map[sessionForkKey]bool{key: true}
	v := readingView(a, 1080, 720)
	if !a.forkingSession(a.sessionID) || !v.HasText("正在创建分支") {
		t.Fatal("missing progress feedback")
	}
	a.project.Path = "another"
	v.Frame()
	if a.forkingSession(a.sessionID) || v.HasText("正在创建分支") {
		t.Fatal("fork feedback leaked into another workspace")
	}
}

func BenchmarkStationaryChat(b *testing.B) {
	for _, size := range []int{120, 10000} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			a := &desktop{}
			a.transcript.set(nil)
			a.sessionMeta.messageTurns = make(map[int64]int)
			a.sessionMeta.turnEnds = make(map[int]int64)
			for i := 1; i <= size; i++ {
				turn := (i + 1) / 2
				role := "user"
				if i%2 == 0 {
					role = "assistant"
					a.sessionMeta.turnEnds[turn] = int64(i)
				}
				a.sessionMeta.messageTurns[int64(i)] = turn
				a.transcript.upsert(transcriptMessage{ID: strconv.Itoa(i), Role: role, Kind: "text", Text: "Hello"})
			}
			a.chatRows()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if len(a.chatRows()) != size {
					b.Fatal("unexpected row count")
				}
			}
		})
	}
}

func BenchmarkRuntimeDependencyScan(b *testing.B) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		b.Skip("set DSH_MYGO_RUNTIME_ROOT to an installed SDK")
	}
	for i := 0; i < b.N; i++ {
		if !checkRuntimeDependencies(root) {
			b.Fatal("incomplete SDK")
		}
	}
}
