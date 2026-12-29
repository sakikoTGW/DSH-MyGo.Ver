package app

import (
	"fmt"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// backgroundJobsView renders the Session panel's sections with one injected job
// roster, the seam the real runtime-backed roster plugs into.
func backgroundJobsView(a *desktop, jobs []rightbarJob) *ui.Tester {
	rightbarJobSource = func(*desktop) ([]rightbarJob, bool) { return jobs, true }
	return ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.sessionPanelSections(c, 1200) })
	}, 360, 1200)
}

func TestBackgroundJobsFailureDisclosesOnlyObservedDetails(t *testing.T) {
	old := rightbarJobSource
	t.Cleanup(func() { rightbarJobSource = old })
	for _, locale := range []string{"zh-CN", "en"} {
		a := rightbarFixture(t)
		s := jobsPanelFor(a)
		s.probed, s.readCode = true, "native/method-not-allowed"
		v := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() { jobsSection(a, c) })
		}, 320, 400)
		v.SetLocale(locale)
		v.Frame()
		if !v.HasText(localizedTextForLanguage(locale, "当前连接未提供后台任务列表。", "This connection does not provide a background job list.")) {
			t.Fatalf("missing capability must be distinguished from a disconnected host: %v", v.Texts())
		}
		if v.HasText("job/list") || v.HasText(s.readCode) {
			t.Fatalf("technical details exposed before expansion: %v", v.Texts())
		}
		if err := v.Click(localizedTextForLanguage(locale, "技术详情", "Technical details")); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if !v.HasText("job/list") || !v.HasText(s.readCode) || v.HasText("job/kill") || v.HasText("job/follow") {
			t.Fatalf("technical details do not match the failure: %v", v.Texts())
		}
	}
}

func TestBackgroundJobsViewingStateIsPerSessionAndDesktop(t *testing.T) {
	a := rightbarFixture(t)
	first := jobsPanelFor(a)
	first.cleared["done-a"] = true
	first.runningOpen = true

	a.sessionID = "session-b"
	second := jobsPanelFor(a)
	if second == first || second.cleared["done-a"] || second.runningOpen {
		t.Fatalf("session B inherited session A viewing state: first=%+v second=%+v", first, second)
	}
	second.cleared["done-b"] = true

	a.sessionID = "rightbar-check"
	if got := jobsPanelFor(a); !got.cleared["done-a"] || got.cleared["done-b"] {
		t.Fatalf("switching back did not restore only session A state: %+v", got.cleared)
	}

	other := &desktop{project: a.project, sessionID: "rightbar-check"}
	otherState := jobsPanelFor(other)
	if otherState == first || otherState.cleared["done-a"] {
		t.Fatalf("separate desktop instances shared session viewing state: first=%p other=%p", first, otherState)
	}
}

func TestBackgroundJobsReconnectResetsStaleHostReads(t *testing.T) {
	a := rightbarFixture(t)
	clientA, clientB := &dsh.Client{}, &dsh.Client{}
	a.client = clientA
	state := jobsPanelFor(a)
	state.fetching = true
	state.fetched = time.Now()
	state.probed = true
	state.available = true
	state.rows = []rightbarJob{{ID: "old-host-job", Status: "running"}}
	state.output["old-host-job"] = &jobsOutputSnapshot{loaded: true, status: "running", text: "old host output"}
	state.cleared["old-settled-job"] = true
	a.client = clientB
	if got := jobsPanelFor(a); got != state {
		t.Fatal("reconnect should preserve this Session's local viewing state")
	}
	if state.fetching || !state.fetched.IsZero() || state.probed || state.available || len(state.rows) != 0 || len(state.output) != 0 {
		t.Fatalf("reconnect retained stale Host read state: %+v", state)
	}
	if !state.cleared["old-settled-job"] {
		t.Fatal("reconnect discarded client-local cleared-row state")
	}
}

func TestBackgroundJobsOutputRefreshesLiveRowsButNotSettledRows(t *testing.T) {
	now := time.Now()
	live := rightbarJob{ID: "live", Status: "running", Started: now.Add(-time.Second)}
	settled := rightbarJob{ID: "done", Status: "completed", Ended: now}
	fresh := &jobsOutputSnapshot{loaded: true, status: "running", fetched: now.Add(-100 * time.Millisecond)}
	stale := &jobsOutputSnapshot{loaded: true, status: "running", fetched: now.Add(-jobsRefreshInterval - time.Millisecond)}
	settledSnapshot := &jobsOutputSnapshot{loaded: true, status: "completed", fetched: now.Add(-time.Hour)}
	if jobsOutputNeedsRefresh(live, fresh, now) {
		t.Fatal("a fresh live output snapshot was scheduled again too soon")
	}
	if !jobsOutputNeedsRefresh(live, stale, now) {
		t.Fatal("a stale live output snapshot did not schedule a refresh")
	}
	if jobsOutputNeedsRefresh(settled, settledSnapshot, now) {
		t.Fatal("a settled output snapshot should not poll forever")
	}
}

func TestBackgroundJobsLateReplyRequiresCurrentClientOwner(t *testing.T) {
	a := rightbarFixture(t)
	clientA := &dsh.Client{}
	clientB := &dsh.Client{}
	a.client = clientA
	state := jobsPanelFor(a)
	if !jobsOwnerCurrent(a, state.key, clientA, state) {
		t.Fatal("current client owner was rejected")
	}
	a.client = clientB
	if jobsOwnerCurrent(a, state.key, clientA, state) {
		t.Fatal("late reply from replaced client was accepted")
	}
}

// acceptance fixture never produced: a Host-shaped job snapshot renders its
// running row, the ended group stays folded under its count until unfolded, and
// the expanded row draws the output snapshot (ui-jobs/README.zh.md:12,30,42).
func TestBackgroundJobsSnapshotRowsFoldAndOutput(t *testing.T) {
	a := rightbarFixture(t)
	now := time.Now()
	running := rightbarJob{
		ID: "bash-r1", Command: "echo qa-running && sleep 30", Type: "bash", Status: "running",
		Started: now.Add(-2 * time.Second), OutputTotal: 18,
	}
	endedCommands := []string{"go test ./...", "npm run build", "go vet ./...", "gofmt -l .", "go build ./...", "node --check fixture.mjs"}
	jobs := []rightbarJob{running}
	for index, command := range endedCommands {
		jobs = append(jobs, rightbarJob{
			ID: fmt.Sprintf("bash-e%d", index), Command: command, Type: "bash", Status: "completed",
			Started: now.Add(-time.Minute), Ended: now.Add(-time.Duration(index+1) * time.Second),
		})
	}
	// The expanded row's one bounded `job/follow` snapshot is already in the
	// panel state, so the assertion covers the rendered output rather than the
	// bridge request that would produce it.
	state := jobsPanelFor(a)
	state.output[running.ID] = &jobsOutputSnapshot{loaded: true, status: "running", text: "qa-job-output-line\n"}

	view := backgroundJobsView(a, jobs)
	if !view.HasText(running.Command) {
		t.Fatalf("running row missing: %v", view.Texts())
	}
	if !view.HasText("已结束 6") {
		t.Fatalf("ended count missing: %v", view.Texts())
	}
	if view.HasText(endedCommands[0]) {
		t.Fatal("ended rows must stay folded under their count while a job runs")
	}

	// The whole press area of a row toggles its output panel; the panel repeats
	// the command and shows the retained output (README.zh.md:32,42).
	if err := view.Click(running.Command); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("qa-job-output-line") {
		t.Fatalf("expanded row did not draw its output snapshot: %v", view.Texts())
	}
	if view.HasText("（无输出）") || view.HasText("正在读取输出…") {
		t.Fatalf("seeded output snapshot was not used: %v", view.Texts())
	}
	if err := view.Click(running.Command); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if view.HasText("qa-job-output-line") {
		t.Fatal("a second press on the row did not collapse its output panel")
	}

	// Unfolding the ended group shows all six settled rows; only a group that
	// can fold two or more rows offers 收起 (README.zh.md:30).
	if err := view.Click("已结束 6"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	for _, command := range endedCommands {
		if !view.HasText(command) {
			t.Fatalf("unfolded ended row %q missing: %v", command, view.Texts())
		}
	}
	if err := view.Click("收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if view.HasText(endedCommands[0]) {
		t.Fatal("收起 did not fold the ended group again")
	}
}

// TestBackgroundJobsRunningGroupFoldsAtFive pins the official per-group limit:
// five running rows, then 显示其余 {count} 个运行中; the control becomes 收起 and
// shows the rest, and folds them again (ui-jobs/README.zh.md:30).
func TestBackgroundJobsRunningGroupFoldsAtFive(t *testing.T) {
	a := rightbarFixture(t)
	base := time.Now()
	var jobs []rightbarJob
	for index := 0; index < 7; index++ {
		jobs = append(jobs, rightbarJob{
			ID: fmt.Sprintf("bash-%d", index), Command: fmt.Sprintf("job-%d", index),
			Status: "running", Started: base.Add(time.Duration(index) * time.Second),
		})
	}
	view := backgroundJobsView(a, jobs)
	// Running rows are newest first, so the newest five stay and job-1 / job-0
	// fold under the control.
	for _, command := range []string{"job-6", "job-5", "job-4", "job-3", "job-2"} {
		if !view.HasText(command) {
			t.Fatalf("running row %q missing from the first five: %v", command, view.Texts())
		}
	}
	if view.HasText("job-1") || view.HasText("job-0") {
		t.Fatalf("rows past the five-row limit rendered folded: %v", view.Texts())
	}
	if !view.HasText("显示其余 2 个运行中") {
		t.Fatalf("running fold control missing: %v", view.Texts())
	}
	if err := view.Click("显示其余 2 个运行中"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("job-1") || !view.HasText("job-0") {
		t.Fatalf("unfolded running rows missing: %v", view.Texts())
	}
	if !view.HasText("收起") {
		t.Fatalf("expanded running group has no 收起 control: %v", view.Texts())
	}
	if err := view.Click("收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if view.HasText("job-1") || view.HasText("job-0") {
		t.Fatal("收起 did not fold the running group again")
	}
}

// TestBackgroundJobsEmptyRosterHidesSection pins the official empty state: an
// available roster with no job renders nothing at all, so the panel hides the
// section with its title (ui-jobs/README.zh.md:28).
func TestBackgroundJobsEmptyRosterHidesSection(t *testing.T) {
	a := rightbarFixture(t)
	view := backgroundJobsView(a, nil)
	if view.HasText("后台任务") {
		t.Fatalf("an empty roster still drew the section title: %v", view.Texts())
	}
	if view.HasText("未连接到 DSH") || view.HasText("当前连接未提供后台任务列表") || view.HasText("技术详情") {
		t.Fatalf("an available empty roster was reported as an unwired capability: %v", view.Texts())
	}
}

// TestBackgroundJobsFromHostSnapshot maps a Host JobView roster to the section's
// rows: lifecycle, timestamps, live progress, terminal detail and exit code,
// and the retained output byte coordinate that makes a settled row observable
// (ui-jobs/README.zh.md:36; JobsSection.tsx:79-81).
func TestBackgroundJobsFromHostSnapshot(t *testing.T) {
	started := time.UnixMilli(1_700_000_000_000)
	ended := time.UnixMilli(1_700_000_012_500)
	rows := jobsFromHost([]dsh.Job{
		{ID: "bash-live", Kind: "bash", Label: "echo hi && sleep 30", Status: "running", Progress: "sleeping", StartedAt: started.UnixMilli(), OutputTotal: 18},
		{ID: "bash-done", Kind: "bash", Label: "go vet ./...", Status: "killed", Detail: "exit code: 3", StartedAt: started.UnixMilli(), FinishedAt: ended.UnixMilli()},
	})
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	live := rows[0]
	if live.ID != "bash-live" || live.Command != "echo hi && sleep 30" || live.Type != "bash" ||
		live.Status != "running" || live.Progress != "sleeping" || live.OutputTotal != 18 {
		t.Fatalf("live row = %+v", live)
	}
	if !live.Started.Equal(started) || !live.Ended.IsZero() {
		t.Fatalf("live times = %v..%v, want start %v and no end", live.Started, live.Ended, started)
	}
	done := rows[1]
	if done.Status != "killed" || done.Detail != "exit code: 3" || done.ExitCode != 3 {
		t.Fatalf("settled row = %+v, want the Host detail and its exit code", done)
	}
	if !done.Started.Equal(started) || !done.Ended.Equal(ended) {
		t.Fatalf("settled times = %v..%v, want %v..%v", done.Started, done.Ended, started, ended)
	}
}

// TestBackgroundJobsExitCodeReadsHostDetail pins the detail convention the Host
// uses for a process outcome (`exit code: 3`), including a missing marker.
func TestBackgroundJobsExitCodeReadsHostDetail(t *testing.T) {
	for _, tc := range []struct {
		detail string
		want   int
	}{
		{"exit code: 3", 3},
		{"command failed; exit code: 127", 127},
		{"cancelled by the user", 0},
		{"", 0},
	} {
		if got := jobsExitCode(tc.detail); got != tc.want {
			t.Fatalf("jobsExitCode(%q) = %d, want %d", tc.detail, got, tc.want)
		}
	}
}
