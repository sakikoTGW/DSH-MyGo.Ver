package app

import (
	uilocale "dsh-mygo/internal/ui/locale"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestActionCardFencesFollowOfficialFenceRules checks the fence reader against
// fence.ts:51-66: top-level fences, list-item fences, tilde fences, unclosed
// fences to the end of the text, and the four indents it refuses.
func TestActionCardFencesFollowOfficialFenceRules(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"top level", "前言\n```action-card\n{\"action\":\"a\"}\n```\n后记", []string{`{"action":"a"}`}},
		{"list item", "- 选项\n  ```action-card\n  {\"action\":\"a\"}\n  ```", []string{`{"action":"a"}`}},
		{"tilde fence", "~~~action-card\nx\n~~~", []string{"x"}},
		{"unclosed", "```action-card\nx\ny", []string{"x\ny"}},
		{"four spaces", "    ```action-card\n    x\n    ```", nil},
		{"block quote", "> ```action-card\n> x\n> ```", nil},
		{"other language", "```go\nx\n```", nil},
		{"backtick in info", "```action-card`x\nx\n```", nil},
		{"info suffix", "```action-card title\nx\n```", []string{"x"}},
		{"uppercase language", "```ACTION-CARD\nx\n```", []string{"x"}},
		{"two blocks", "```action-card\n1\n```\n```action-card\n2\n```", []string{"1", "2"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := actionCardFences(tc.text)
			if len(got) != len(tc.want) {
				t.Fatalf("fences = %#v; want %#v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("fence %d = %q; want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

// TestActionCardAdmitsFirstValidBlock checks projection.ts:14-19 + :74-83:
// blank titles and briefs, missing actions and non-object details create no
// card, and only the first qualifying block of an answer is admitted.
func TestActionCardAdmitsFirstValidBlock(t *testing.T) {
	answer := "```action-card\n{\"action\":\"x\",\"title\":\"  \",\"brief\":\"b\",\"details\":{}}\n```\n" +
		"```action-card\n{\"action\":\"enable_official_plugin\",\"title\":\"推荐插件\",\"brief\":\"说明\",\"details\":{\"name\":\"p\"}}\n```\n" +
		"```action-card\n{\"action\":\"later\",\"title\":\"后来的卡片\",\"brief\":\"b\",\"details\":{}}\n```"
	fields, ok := actionCardParse(answer)
	if !ok {
		t.Fatal("no card admitted; want the first valid block")
	}
	if fields.Action != "enable_official_plugin" || fields.Title != "推荐插件" || fields.Brief != "说明" {
		t.Fatalf("card fields = %+v; want the second block's fields", fields)
	}
	if _, ok := actionCardParse("```action-card\n{\"action\":\"a\",\"title\":\"t\",\"brief\":\"b\",\"details\":null}\n```"); ok {
		t.Fatal("null details admitted a card; the schema requires an object")
	}
}

// TestActionCardFoldCountsWideGraphemes checks Card.tsx:48-60: a CJK grapheme
// counts two Latin widths, the fold stops before the grapheme that would pass
// 260, and the preview keeps the text's words with single spaces.
func TestActionCardFoldCountsWideGraphemes(t *testing.T) {
	if _, folded := actionCardPreview(strings.Repeat("中", 130)); folded {
		t.Fatal("130 Han graphemes folded; they are exactly 260 widths")
	}
	preview, folded := actionCardPreview(strings.Repeat("中", 131))
	if !folded {
		t.Fatal("131 Han graphemes did not fold")
	}
	if preview != strings.Repeat("中", 130)+"…" {
		t.Fatalf("preview = %q; want 130 graphemes and an ellipsis", preview)
	}
	preview, folded = actionCardPreview("a  b\nc")
	if folded || preview != "" {
		t.Fatalf("short text folded: %q/%v", preview, folded)
	}
	long := strings.Repeat("ab ", 100)
	if preview, folded = actionCardPreview(long); !folded {
		t.Fatal("long Latin text did not fold")
	}
	if strings.Contains(preview, "\n") || strings.Contains(preview, "  ") {
		t.Fatalf("preview kept collapsed whitespace: %q", preview)
	}
	if !strings.HasSuffix(preview, "…") {
		t.Fatalf("preview %q does not end with the ellipsis", preview)
	}
}

// actionCardTurn builds a settled Turn whose closing answer holds the given
// fence block, the shape turn-tail and the action card require.
func actionCardTurn(t *testing.T, answer string) *desktop {
	t.Helper()
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "做一个页面"},
		{ID: "3", Role: "assistant", Kind: "text", Text: answer},
	}
	a.sessionMeta = sessionMeta{
		messageTurns: map[int64]int{1: 1, 3: 1},
		turnStarts:   map[int]int64{1: 1_000},
		turnEnds:     map[int]int64{1: 9_000},
	}
	return a
}

// TestActionCardRendersFrameAndFallback keeps the unknown action's summary
// visible offline, without offering dismiss before the Host admits its proposal.
func TestActionCardRendersFrameAndFallback(t *testing.T) {
	a := actionCardTurn(t, "好的。\n\n```action-card\n{\"action\":\"unknown_action\",\"title\":\"新建页面\",\"brief\":\"在右侧栏新建一个页面\",\"details\":{}}\n```")
	view := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.timelineView(c) }, 900, 700)
	view.Frame()
	for _, want := range []string{"新建页面", "在右侧栏新建一个页面"} {
		if !view.HasText(want) {
			t.Fatalf("card is missing %q: %v", want, view.Texts())
		}
	}
	if _, shown := view.AccessByRole(ui.RoleButton, "暂不需要"); shown {
		t.Fatalf("an offline proposal offered dismiss: %v", view.Texts())
	}
	actionCardDrafts = map[string]*actionCardDraft{}
}

// TestActionCardAdmitsFirstCardOfTurn checks projection.ts:111-118: the first
// assistant message of a Turn with a valid block becomes its card, a later
// block of the same Turn creates none, and the tail still shows that first card
// when the closing answer carries nothing.
func TestActionCardAdmitsFirstCardOfTurn(t *testing.T) {
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "开始"},
		{ID: "2", Role: "assistant", Kind: "text", Text: "先给一张。\n```action-card\n{\"action\":\"unknown_action\",\"title\":\"第一张\",\"brief\":\"先出现的卡片\",\"details\":{}}\n```"},
		{ID: "4", Role: "assistant", Kind: "text", Text: "收尾回答。\n```action-card\n{\"action\":\"unknown_action\",\"title\":\"第二张\",\"brief\":\"同一轮的第二张\",\"details\":{}}\n```"},
	}
	a.sessionMeta = sessionMeta{
		messageTurns: map[int64]int{1: 1, 2: 1, 4: 1},
		turnStarts:   map[int]int64{1: 1_000},
		turnEnds:     map[int]int64{1: 9_000},
	}
	view := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.timelineView(c) }, 900, 700)
	view.Frame()
	titles := 0
	for _, text := range view.Texts() {
		switch text {
		case "第一张":
			titles++
		case "第二张":
			t.Fatalf("a second card of the same Turn was admitted: %v", view.Texts())
		}
	}
	// The admitted card draws its title twice: as the section's label and as
	// the frame's title (Card.tsx:116, :124).
	if titles != 2 {
		t.Fatalf("first card title drawn %d times; want the frame and its label: %v", titles, view.Texts())
	}
	actionCardDrafts = map[string]*actionCardDraft{}
}

// TestActionCardEnglishCopy renders the creation card in English and checks
// that the official English dictionary reaches every frame string.
func TestActionCardEnglishCopy(t *testing.T) {
	a := actionCardTurn(t, "```action-card\n{\"action\":\"create_personalized_page\",\"title\":\"New page\",\"brief\":\"Add a board to the right sidebar\",\"details\":{\"slot\":\"sidebar-right\"}}\n```")
	view := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.timelineView(c) }, 900, 900)
	view.SetLocale("en")
	view.Frame()
	for _, want := range []string{"Personalized pages", "How creation works and token usage",
		"Add to", "Right sidebar", "Create", "Not now"} {
		if !view.HasText(want) {
			t.Fatalf("English creation card is missing %q: %v", want, view.Texts())
		}
	}
	actionCardDrafts = map[string]*actionCardDraft{}
}

// TestActionCardSkipsSubagentAndInterruptedAnswers checks projection.ts:101,
// :113: a subagent Session offers no card, and an interrupted answer creates none.
func TestActionCardSkipsSubagentAndInterruptedAnswers(t *testing.T) {
	answer := "```action-card\n{\"action\":\"a\",\"title\":\"t\",\"brief\":\"b\",\"details\":{}}\n```"
	message := transcriptMessage{ID: "3", Role: "assistant", Kind: "text", Text: answer}

	subagent := &desktop{}
	subagent.sessionMeta = sessionMeta{Origin: "subagent", turnEnds: map[int]int64{1: 1}, messageTurns: map[int64]int{3: 1}}
	if _, ok := subagent.actionCardOf(message, 1); ok {
		t.Fatal("a subagent Session admitted a card")
	}
	stopped := &desktop{}
	message.Interrupted = true
	stopped.transcript.rows = []transcriptMessage{message}
	stopped.sessionMeta = sessionMeta{turnEnds: map[int]int64{1: 1}, messageTurns: map[int64]int{3: 1}, turnStopped: map[int]bool{1: true}}
	if _, ok := stopped.actionCardOf(message, 1); ok {
		t.Fatal("an interrupted answer admitted a card")
	}
	settled := &desktop{}
	message.Interrupted = false
	settled.transcript.rows = []transcriptMessage{message}
	settled.sessionMeta = sessionMeta{turnEnds: map[int]int64{1: 1}, messageTurns: map[int64]int{3: 1}}
	if card, ok := settled.actionCardOf(message, 1); !ok || card.ID != "3" || card.Turn != 1 {
		t.Fatalf("settled turn card = %+v/%v; want the closing reply's card", card, ok)
	}
}

// TestCreationCardBodyRendersOffer draws the create_personalized_page body and
// checks the official header, cost notice, location row and both controls.
func TestCreationCardBodyRendersOffer(t *testing.T) {
	a := actionCardTurn(t, "```action-card\n{\"action\":\"create_personalized_page\",\"title\":\"新增个性化页面\",\"brief\":\"把任务看板加到右侧栏\",\"details\":{\"slot\":\"sidebar-right\",\"initialContent\":\"# 看板\"}}\n```")
	view := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.timelineView(c) }, 900, 900)
	view.Frame()
	for _, want := range []string{"个性化页面", "新增个性化页面", "用创造模式制作新页面，可随时移除",
		"创建可能耗时较长，并消耗大量 token", "点击「创建」后在后台运行，你可以继续聊天",
		"预填内容", "添加到", "右侧栏", "创建", "暂不需要"} {
		if !view.HasText(want) {
			t.Fatalf("creation card is missing %q: %v", want, view.Texts())
		}
	}
	actionCardDrafts = map[string]*actionCardDraft{}
}

// TestPluginCardBodyReportsDisconnectedDirectory keeps the proposal visible
// and reports a retryable directory failure when no Host is connected.
func TestPluginCardBodyReportsDisconnectedDirectory(t *testing.T) {
	a := actionCardTurn(t, "```action-card\n{\"action\":\"enable_official_plugin\",\"title\":\"网页搜索\",\"brief\":\"需要联网查资料\",\"details\":{\"name\":\"dsh-tool-web-search\"}}\n```")
	view := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.timelineView(c) }, 900, 700)
	view.Frame()
	for _, want := range []string{"推荐插件", "官方", "网页搜索", "启用后可在所有会话中使用", "启用", "暂不需要", "无法读取插件信息，请重试。", "重试"} {
		if !view.HasText(want) {
			t.Fatalf("plugin card is missing %q: %v", want, view.Texts())
		}
	}
	actionCardDrafts = map[string]*actionCardDraft{}
}

// TestAnswerCardCopyHasEnglish guards the official English dictionaries: every
// card, skill, workflow and file-action string this block renders has an
// officialEnglishByPackage mapping, so an English locale never falls back to
// Chinese.
func TestAnswerCardCopyHasEnglish(t *testing.T) {
	lists := map[string]struct {
		owner string
		keys  []string
	}{
		"cards":    {"dsh-client-ui-action-cards", answerCardCopyKeys},
		"creation": {"dsh-client-ui-creation-recommendations", creationCardCopyKeys},
		"plugin":   {"dsh-client-ui-plugin-recommendations", pluginCardCopyKeys},
		"skill":    {"dsh-client-ui-skill", skillRowCopyKeys},
		"workflow": {"dsh-client-ui-workflow-run", workflowRunCopyKeys},
		"file":     {"dsh-client-ui-file-actions", fileActionCopyKeys},
	}
	for group, list := range lists {
		for _, text := range list.keys {
			if translation, ok := uilocale.LookupEnglish(list.owner, text); !ok || translation == "" {
				t.Errorf("%s: no English mapping for %q in %s", group, text, list.owner)
			}
		}
	}
}

// answerCardCopyKeys are the exact copy strings the card frame draws.
var answerCardCopyKeys = []string{
	"展开", "收起", "暂不需要", "已忽略",
	"暂时无法执行，请到插件页面查看", "暂时无法确认结果，请重新连接并查看卡片状态后再重试",
}

// creationCardCopyKeys are the exact copy strings the creation body draws.
var creationCardCopyKeys = []string{
	"个性化页面", "创建方式与 token 消耗",
	"用创造模式制作新页面，可随时移除", "创建可能耗时较长，并消耗大量 token",
	"点击「创建」后在后台运行，你可以继续聊天", "预填内容", "展开内容", "收起内容",
	"添加到", "右侧栏", "会话 Tab", "全局页面", "自行撰写",
	"在当前会话旁查看", "与「对话」「轨迹」并列", "从左侧入口打开", "描述你希望放在哪里",
	"你希望放在哪里？", "例如：在左侧加一个入口，打开全屏日历", "创建", "开始创建…", "暂不需要",
}

// pluginCardCopyKeys are the exact copy strings the plugin body draws.
var pluginCardCopyKeys = []string{
	"推荐插件", "官方", "启用", "暂不需要", "启用后可在所有会话中使用",
	"查看详情：{title}", "无法读取插件信息，请重试。", "重试",
	"这个插件当前无法启用，请在插件页检查。", "已在插件页开启，可查看详情了解运行状态",
}

// workflowRunCopyKeys are the exact copy strings the run panel draws.
var workflowRunCopyKeys = []string{
	"运行中", "已完成", "失败", "已取消", "已中断",
	"运行中 {count}", "已完成 {count}", "失败 {count}", "已取消 {count}", "已中断 {count}",
	"未分阶段", "空阶段名", "空成员名", "没有启动成员",
}

// skillRowCopyKeys are the exact copy strings the skill row draws.
var skillRowCopyKeys = []string{
	"加载技能", "正在加载 skill", "skill 加载失败", "skill 加载已中止", "说明",
}

// fileActionCopyKeys are the exact copy strings the file actions draw.
var fileActionCopyKeys = []string{
	"复制图片", "下载", "另存为…", "已复制", "已保存", "下载完成",
	"无法保存文件，请检查源文件和目标位置后重试", "无法复制，请检查内容是否可用后重试",
}
