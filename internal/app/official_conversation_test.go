package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/plugins/shared/slots"
	"github.com/egoist/mygo/ui"
)

func TestConversationReasoningDisplayTextStripsSignature(t *testing.T) {
	for _, tc := range []struct {
		name, raw, want string
		hidden          bool
	}{
		{"plain", "分析一下这个问题", "分析一下这个问题", false},
		{"signature only", "<signature>opaque</signature>", "", true},
		{"partial opening", "<signa", "", true},
		{"signature then text", "<signature>opaque</signature>\n\n真正的推理", "真正的推理", false},
		{"signature trailing blank lines", "<signature>x</signature>\r\n\r\n推理", "推理", false},
		{"other element", "<other>text", "<other>text", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, hidden := reasoningDisplayText(tc.raw)
			if got != tc.want || hidden != tc.hidden {
				t.Fatalf("reasoningDisplayText(%q) = %q, %v; want %q, %v", tc.raw, got, hidden, tc.want, tc.hidden)
			}
		})
	}
}

func TestConversationReasoningSummaryFollowsOfficialPreview(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		running    bool
		want       string
	}{
		{"settled first line", "第一行\n第二行", false, "第一行"},
		{"settled strips bold markers", "**重点**结论\n细节", false, "重点结论"},
		{"settled single line", "只有一行", false, "只有一行"},
		{"running waits for a completed line", "还没有换行", true, ""},
		{"running takes latest completed paragraph", "旧段落首行\n细节\n\n新段落首行\n更多\n\n未完成段落", true, "新段落首行"},
		{"running keeps earlier when later incomplete", "第一段\n细节\n\n未完成", true, "第一段"},
		{"running strips bold markers", "**第一段**\n细节", true, "第一段"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := reasoningSummary(tc.text, tc.running); got != tc.want {
				t.Fatalf("reasoningSummary(%q, %v) = %q; want %q", tc.text, tc.running, got, tc.want)
			}
		})
	}
}

func TestConversationProcessLabelReportsTurnOutcome(t *testing.T) {
	tool := func(status string) transcriptMessage {
		return transcriptMessage{Tool: &toolRecord{Name: "read", Status: status}}
	}
	for _, tc := range []struct {
		name string
		rows []transcriptMessage
		want string
	}{
		{"empty", nil, "已完成"},
		{"reasoning only", []transcriptMessage{{Kind: "reasoning", Text: "想"}}, "已完成"},
		{"running wins", []transcriptMessage{tool("error"), tool("running")}, "正在处理"},
		{"error", []transcriptMessage{tool("done"), tool("error")}, "处理失败"},
		{"stopped", []transcriptMessage{tool("stopped")}, "已停止"},
		{"done", []transcriptMessage{tool("done")}, "已完成"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := processLabel(tc.rows); got != tc.want {
				t.Fatalf("processLabel = %q; want %q", got, tc.want)
			}
		})
	}
}

func TestConversationRowGapMatchesOfficialFlowSpacing(t *testing.T) {
	plain := flowRow{key: "a"}
	process := flowRow{key: "b", process: true, turnHeader: true}
	step := flowRow{key: "step", process: true, stepGroup: true}
	// ChatView.module.css:89-98: an Assistant response row takes 12px; the Turn
	// header (turn-process) keeps 16px on both sides; other rows take the 4px
	// flow default (ChatView.module.css:82-87).
	response := flowRow{key: "c", response: true}
	rows := []flowRow{plain, process, response, plain, plain, response, step, step, response}
	for _, tc := range []struct {
		index int
		want  float32
	}{
		{0, 0},
		{1, 16},
		{2, 16},
		{3, 12},
		{4, 4},
		{5, 12},
		{6, 12},
		{7, 4},
		{8, 12},
	} {
		if got := conversationRowGap(rows, tc.index); got != tc.want {
			t.Fatalf("conversationRowGap(index %d) = %v; want %v", tc.index, got, tc.want)
		}
	}
}

func TestConversationTailOwnership(t *testing.T) {
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "u1", Role: "user", Kind: "text", Text: "第一条"},
		{ID: "a1", Role: "assistant", Kind: "text", Text: "回复一"},
		{ID: "u2", Role: "user", Kind: "text", Text: "第二条"},
		{ID: "a2", Role: "assistant", Kind: "text", Text: "回复二"},
	}
	if a.isLastUserMessage(a.transcript.rows[0]) {
		t.Fatal("the earlier user message reported itself as the latest")
	}
	if !a.isLastUserMessage(a.transcript.rows[2]) {
		t.Fatal("the latest user message did not own the actions row")
	}
	if a.isConversationTail(a.transcript.rows[1]) {
		t.Fatal("a mid-transcript reply claimed the turn tail")
	}
	if !a.isConversationTail(a.transcript.rows[3]) {
		t.Fatal("the settled final reply did not own the turn tail actions")
	}

	a.transcript.rows[3].Live = true
	if a.isConversationTail(a.transcript.rows[3]) {
		t.Fatal("a streaming reply claimed the settled turn tail")
	}
	a.transcript.rows[3].Live = false
	a.running = map[string]bool{"": true}
	if a.isConversationTail(a.transcript.rows[3]) {
		t.Fatal("a running session claimed the settled turn tail")
	}
}

func TestConversationTimelineRendersOfficialDisclosureRows(t *testing.T) {
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "u1", Role: "user", Kind: "text", Text: "看一下这个文件"},
		{ID: "r1", Role: "assistant", Kind: "reasoning", Text: "**先看代码**\n细节推理"},
		{ID: "t1", Role: "tool", Kind: "tool", Tool: &toolRecord{Name: "read", Status: "done", Path: "main.go"}},
		{ID: "a1", Role: "assistant", Kind: "text", Text: "读取完成"},
	}
	view := ui.NewTester(func(c *ui.Context) { a.timelineView(c) }, 900, 700)
	view.Frame()
	if !view.HasText("已完成") {
		t.Fatalf("the folded Turn control is missing: %v", view.Texts())
	}
	if box, ok := view.Find("已完成"); !ok {
		t.Fatalf("the Turn control has no box: %v", view.Texts())
	} else if box.H < 32 || box.H > 34 {
		t.Fatalf("the Turn control is %v high, want the official 33px", box.H)
	}
	if view.HasText("思考") {
		t.Fatal("reasoning rendered although the Turn is folded")
	}
	if err := view.Click("已完成"); err != nil {
		t.Fatalf("click the Turn control: %v", err)
	}
	view.Frame()
	if !view.HasText("思考") {
		t.Fatalf("expanding the Turn did not reveal the reasoning row: %v", view.Texts())
	}
	if !view.HasText("先看代码") {
		t.Fatalf("the reasoning row lost its collapsed preview: %v", view.Texts())
	}
	if !view.HasText("读取") {
		t.Fatalf("expanding the Turn did not reveal the tool row: %v", view.Texts())
	}
	if box, ok := view.Find("思考"); !ok {
		t.Fatalf("the reasoning row has no box: %v", view.Texts())
	} else if box.H < 23 || box.H > 25 {
		t.Fatalf("the reasoning row is %v high, want the official 24px", box.H)
	}
	if box, ok := view.Find("读取"); !ok {
		t.Fatalf("the tool row has no box: %v", view.Texts())
	} else if box.H < 23 || box.H > 25 {
		t.Fatalf("the tool row is %v high, want the official 24px", box.H)
	}
	if box, ok := view.Find("复制"); !ok {
		t.Fatalf("the message actions row has no copy control: %v", view.Texts())
	} else if box.W != 28 || box.H != 28 {
		t.Fatalf("copy control is %vx%v, want 28x28", box.W, box.H)
	}
}

func TestConversationDetectInputTrigger(t *testing.T) {
	for _, tc := range []struct {
		name       string
		draft      string
		caret      int
		ok         bool
		trigger    byte
		start, end int
		query      string
	}{
		{"at start", "@", 1, true, '@', 0, 1, ""},
		{"at after space", "hi @rea", 7, true, '@', 3, 7, "rea"},
		{"at inside word", "hi@", 3, false, 0, 0, 0, ""},
		{"at with path", "@src/main.go", 12, true, '@', 0, 12, "src/main.go"},
		{"quoted open", "@\"a b", 5, true, '@', 0, 5, "a b"},
		{"quoted closed", "@\"a b\"", 6, false, 0, 0, 0, ""},
		{"slash at start", "/", 1, true, '/', 0, 1, ""},
		{"slash after space", "hi /设置", 6, true, '/', 3, 6, "设置"},
		{"slash inside word", "and/or", 6, false, 0, 0, 0, ""},
		{"slash in url", "https://example.com", 19, false, 0, 0, 0, ""},
		{"double slash keeps leading slash", "//x", 3, true, '/', 0, 3, "/x"},
		{"scheme colon slash", ":/x", 3, true, '/', 1, 3, "x"},
		{"colon after text kills slash", "x:/y", 4, false, 0, 0, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hit, ok := detectInputTrigger(tc.draft, tc.caret)
			if ok != tc.ok {
				t.Fatalf("detectInputTrigger(%q, %d) ok = %v; want %v", tc.draft, tc.caret, ok, tc.ok)
			}
			if !ok {
				return
			}
			if hit.trigger != tc.trigger || hit.start != tc.start || hit.end != tc.end || hit.query != tc.query {
				t.Fatalf("detectInputTrigger(%q, %d) = %+v; want {%c %d %d %q}",
					tc.draft, tc.caret, hit, tc.trigger, tc.start, tc.end, tc.query)
			}
		})
	}
}

func TestConversationMentionCandidatesFollowWorkspaceListing(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"README.md", "notes.txt", ".hidden.txt", "node_modules/index.js"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"src/main.go", "src/deep/util.go", "src/notes.md"} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	names := func(items []triggerItem) []string {
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, item.name)
		}
		return out
	}
	equal := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("candidates = %v; want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("candidates = %v; want %v", got, want)
			}
		}
	}

	// A bare query with no index ready lists the workspace root fallback:
	// directories first, hidden entries and excluded dependency stores omitted
	// (search.ts:201-254).
	root := mentionCandidates(dir, "", nil)
	equal(names(root), "src/", "README.md", "notes.txt")

	// A path query lists that directory live and repeats the parent as the
	// row description (ui-reference/src/client/index.ts:141-145, 269-297).
	src := mentionCandidates(dir, "src/", nil)
	equal(names(src), "deep/", "main.go", "notes.md")
	for _, item := range src {
		if item.description != "src" {
			t.Fatalf("row %q description = %q; want src", item.name, item.description)
		}
	}
	deep := mentionCandidates(dir, "src/deep/", nil)
	equal(names(deep), "util.go")
	if deep[0].path != "src/deep/util.go" || deep[0].description != "src/deep" {
		t.Fatalf("nested row = %+v", deep[0])
	}

	// Excluded stores and traversal above the workspace root yield nothing.
	if got := mentionCandidates(dir, "node_modules/", nil); len(got) != 0 {
		t.Fatalf("excluded directory was listed: %v", names(got))
	}
	if got := mentionCandidates(dir, "../", nil); len(got) != 0 {
		t.Fatalf("parent traversal was listed: %v", names(got))
	}

	// The background index covers the whole workspace and keeps hidden paths out
	// of a global query (search.ts:159-232, 307-310).
	indexed := scanMentionWorkspace(dir)
	if len(indexed) == 0 {
		t.Fatal("the workspace index is empty")
	}
	indexPaths := make(map[string]mentionEntry, len(indexed))
	for _, entry := range indexed {
		indexPaths[entry.path] = entry
	}
	for _, path := range []string{"src/main.go", "src/deep/util.go", ".hidden.txt"} {
		if _, ok := indexPaths[path]; !ok {
			t.Fatalf("workspace index is missing %q: %+v", path, indexPaths)
		}
	}
	if _, ok := indexPaths["node_modules/index.js"]; ok {
		t.Fatal("workspace index traversed node_modules")
	}
	ranked := mentionCandidates(dir, "notes", indexed)
	rankNames := names(ranked)
	if len(rankNames) != 2 || rankNames[0] != "notes.txt" || rankNames[1] != "notes.md" {
		t.Fatalf("indexed ranking = %v; want the shorter path first and the nested file found", rankNames)
	}
	if ranked[1].description != "src" {
		t.Fatalf("indexed row description = %q; want src", ranked[1].description)
	}
	if got := names(mentionCandidates(dir, "hidden", indexed)); len(got) != 0 {
		t.Fatalf("a global query surfaced a hidden path: %v", got)
	}
}

func TestConversationMentionTextQuotesPathsWithSpaces(t *testing.T) {
	for _, tc := range []struct {
		name string
		item triggerItem
		want string
		ok   bool
	}{
		{"file", triggerItem{path: "a.txt"}, "@a.txt ", true},
		{"directory keeps slash", triggerItem{path: "src", dir: true}, "@src/", true},
		{"quoted file", triggerItem{path: "a b.txt"}, "@\"a b.txt\" ", true},
		{"quoted open directory", triggerItem{path: "a b", dir: true}, "@\"a b/", true},
		{"quote character rejected", triggerItem{path: "a\"b"}, "", false},
		{"empty path", triggerItem{}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tc.item.mentionText()
			if got != tc.want || ok != tc.ok {
				t.Fatalf("mentionText = %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestConversationSlashCandidatesUseNativeCommandList(t *testing.T) {
	var ran string
	commands := []slots.Command{
		{ID: "open", Label: "打开项目文件夹", Shortcut: "Ctrl+O", Run: func() { ran = "open" }},
		{ID: "settings", Label: "设置", Run: func() { ran = "settings" }},
		{ID: "quit", Label: "退出", Shortcut: "Ctrl+Q", Run: func() { ran = "quit" }},
	}
	items := slashCandidates(commands, "设")
	if len(items) != 1 || items[0].name != "设置" {
		t.Fatalf("slashCandidates(设) = %+v", items)
	}
	items[0].run()
	if ran != "settings" {
		t.Fatalf("the command row did not run its palette action: %q", ran)
	}
	all := slashCandidates(commands, "")
	if len(all) != len(commands) {
		t.Fatalf("empty query returned %d rows; want %d", len(all), len(commands))
	}
	if all[1].description != "" {
		t.Fatalf("a command without a shortcut reported %q", all[1].description)
	}
}

func TestConversationMessageClockFormat(t *testing.T) {
	for _, tc := range []struct {
		name    string
		at, now time.Time
		english bool
		want    string
	}{
		{"today", time.Date(2026, 11, 23, 9, 5, 0, 0, time.Local), time.Date(2026, 11, 23, 18, 0, 0, 0, time.Local), false, "09:05"},
		{"earlier this year zh", time.Date(2026, 3, 2, 7, 8, 0, 0, time.Local), time.Date(2026, 11, 23, 18, 0, 0, 0, time.Local), false, "3月2日 07:08"},
		{"earlier this year en", time.Date(2026, 3, 2, 7, 8, 0, 0, time.Local), time.Date(2026, 11, 23, 18, 0, 0, 0, time.Local), true, "3/2 07:08"},
		{"other year zh", time.Date(2025, 12, 31, 23, 59, 0, 0, time.Local), time.Date(2026, 11, 23, 18, 0, 0, 0, time.Local), false, "2025年12月31日 23:59"},
		{"other year en", time.Date(2025, 12, 31, 23, 59, 0, 0, time.Local), time.Date(2026, 11, 23, 18, 0, 0, 0, time.Local), true, "2025-12-31 23:59"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := messageClockText(tc.at.UnixMilli(), tc.now, tc.english); got != tc.want {
				t.Fatalf("messageClockText = %q; want %q", got, tc.want)
			}
		})
	}
}

func TestConversationMessageTimesRecordEventEnvelope(t *testing.T) {
	var meta sessionMeta
	meta.apply([]byte(`{"type":"user/message","seq":7,"time":1700000000000,"data":{"source":{"kind":"user"},"content":[{"type":"text","text":"你好"}]}}`))
	meta.apply([]byte(`{"type":"assistant/message","seq":9,"time":1700000005000,"data":{"turn":1,"step":1,"message":{"role":"assistant","content":[{"type":"text","text":"收到"}]}}}`))
	meta.apply([]byte(`{"type":"tool/call","seq":10,"time":1700000006000,"data":{"callId":"c","name":"read","arguments":"{}"}}`))
	if got := meta.messageTimes[7]; got != 1700000000000 {
		t.Fatalf("user message time = %d", got)
	}
	if got := meta.messageTimes[9]; got != 1700000005000 {
		t.Fatalf("assistant message time = %d", got)
	}
	if _, ok := meta.messageTimes[10]; ok {
		t.Fatal("a non-message event was recorded as a message time")
	}

	// A reconnect snapshot replays durable records the transcript consumes
	// without passing each one through cacheSessionMetadata.
	var snapshot sessionMeta
	snapshot.apply([]byte(`{"type":"snapshot","records":[{"event":{"type":"user/message","seq":3,"time":1700000001000,"data":{"source":{"kind":"user"},"content":[{"type":"text","text":"快照"}]}}},{"event":{"type":"assistant/message","seq":4,"time":1700000002000,"data":{"turn":1,"step":1,"message":{"role":"assistant","content":[]}}}}]}`))
	if got := snapshot.messageTimes[3]; got != 1700000001000 {
		t.Fatalf("snapshot user time = %d", got)
	}
	if got := snapshot.messageTimes[4]; got != 1700000002000 {
		t.Fatalf("snapshot assistant time = %d", got)
	}

	a := &desktop{sessionMeta: meta}
	if ms, ok := a.messageTimestamp(transcriptMessage{ID: "9:1"}); !ok || ms != 1700000005000 {
		t.Fatalf("block row timestamp = %d, %v", ms, ok)
	}
	if _, ok := a.messageTimestamp(transcriptMessage{ID: "9", Live: true}); ok {
		t.Fatal("a live row reported a durable clock")
	}
	if _, ok := a.messageTimestamp(transcriptMessage{ID: "live:a"}); ok {
		t.Fatal("a synthetic row id reported a clock")
	}
}

func TestConversationTriggerMenuRendersOfficialRows(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"alpha.txt", "beta.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := &desktop{}
	a.project.Path = dir
	a.focusInput = true
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Spacer(c)
			a.composerCard(c)
		})
	}, 900, 700)
	view.Frame()
	view.Type("@")
	view.Frame()
	if !view.HasText("文件") {
		t.Fatalf("the section title is missing: %v", view.Texts())
	}
	section, ok := view.Find("文件")
	if !ok || section.H != 16 {
		t.Fatalf("section title box = %+v (found %v); want the official 11/16 line", section, ok)
	}
	alpha, ok := view.Find("alpha.txt")
	if !ok {
		t.Fatalf("the first file row is missing: %v", view.Texts())
	}
	beta, ok := view.Find("beta.txt")
	if !ok {
		t.Fatalf("the second file row is missing: %v", view.Texts())
	}
	if pitch := beta.Y - alpha.Y; pitch < 33 || pitch > 35 {
		t.Fatalf("row pitch = %v; want the official 34px row", pitch)
	}
	send, ok := view.Find("发送消息 · Ctrl+Enter")
	if !ok {
		t.Fatalf("the composer send control is missing: %v", view.Texts())
	}
	if alpha.Y >= send.Y {
		t.Fatalf("the menu row (y=%v) is not above the composer (y=%v)", alpha.Y, send.Y)
	}
}

func TestConversationMessageActionsDrawClocks(t *testing.T) {
	now := time.Now()
	previousClockNow := messageClockNow
	messageClockNow = func() time.Time { return now }
	t.Cleanup(func() { messageClockNow = previousClockNow })
	userAt := time.Date(now.Year(), now.Month(), now.Day(), 9, 5, 0, 0, time.Local)
	assistantAt := time.Date(now.Year(), now.Month(), now.Day(), 9, 6, 0, 0, time.Local)
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "你好"},
		{ID: "2", Role: "assistant", Kind: "text", Text: "收到"},
	}
	a.sessionMeta.messageTimes = map[int64]int64{1: userAt.UnixMilli(), 2: assistantAt.UnixMilli()}
	view := ui.NewTester(func(c *ui.Context) { a.timelineView(c) }, 900, 700)
	view.Frame()
	userClock, ok := view.Find("09:05")
	if !ok {
		t.Fatalf("the user clock is missing: %v", view.Texts())
	}
	if userClock.H != messageClockLineHeight {
		t.Fatalf("user clock height = %v; want %v", userClock.H, messageClockLineHeight)
	}
	assistantClock, ok := view.Find("09:06")
	if !ok {
		t.Fatalf("the assistant clock is missing: %v", view.Texts())
	}
	if assistantClock.H != messageClockLineHeight {
		t.Fatalf("assistant clock height = %v; want %v", assistantClock.H, messageClockLineHeight)
	}
}

// The composer's add control toggles its own command menu, the official input
// bar behavior, instead of the command palette that now lives on Plugins.
func TestComposerAddControlOpensCommandMenuNotPalette(t *testing.T) {
	a := &desktop{}
	view := newComposerTester(a, 900, 700)
	view.Frame()
	if err := view.Click("打开命令菜单"); err != nil {
		t.Fatalf("composer add control: %v; visible: %q", err, view.Texts())
	}
	if a.paletteOpen {
		t.Fatal("the composer add control opened the global command palette")
	}
	if !view.HasText("显示轨迹") {
		t.Fatalf("the composer add control did not open the command menu: %q", view.Texts())
	}
	if !view.Focused("消息") {
		t.Fatalf("the composer lost focus after the add control: %q", view.Texts())
	}
	view.Key(0, ui.KeyEscape)
	if view.HasText("显示轨迹") {
		t.Fatal("Escape did not dismiss the composer command menu")
	}
}
