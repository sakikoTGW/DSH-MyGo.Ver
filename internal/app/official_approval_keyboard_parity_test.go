package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func approvalKeyboardParityView(p *interaction, decisions *[]string) *ui.Tester {
	var inside, outside string
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Gap(12).Children(func() {
			card := ui.Column(c).Label("审批区域").FillWidth().MinHeight(90).Padding(12).Focusable().
				TextCaret(ui.Rect{X: 12, Y: 12, W: 1, H: 18})
			approvalKeyboardScope(c, card, p, func(id string) { *decisions = append(*decisions, id) })
			card.Children(func() {
				ui.Text(c, "审批键盘测试区域")
				if ui.Button(c, "拒绝按钮").Clicked() {
					*decisions = append(*decisions, "rejected")
				}
				ui.TextInput(c, &inside).Label("卡内编辑器")
			})
			ui.TextInput(c, &outside).Label("卡外编辑器")
		})
	}, 700, 320)
}

func focusApprovalKeyboardParityCard(t *testing.T, view *ui.Tester) {
	t.Helper()
	r, ok := view.Find("审批区域")
	if !ok {
		t.Fatal("approval keyboard card not rendered")
	}
	view.ClickAt(r.X+4, r.Y+4)
	if !view.Focused("审批区域") {
		t.Fatal("native pointer did not focus approval card")
	}
}

func TestApprovalKeyboardParityModifiersRepeatAndNativeButtons(t *testing.T) {
	p := &interaction{ID: "approval", Choices: []interactionChoice{{"rejected", "拒绝"}, {"allowed-once", "允许一次"}}}
	var decisions []string
	view := approvalKeyboardParityView(p, &decisions)
	focusApprovalKeyboardParityCard(t, view)
	for _, mods := range []ui.Modifiers{ui.Ctrl, ui.Super, ui.Alt, ui.Shift, ui.Ctrl | ui.Shift} {
		for _, key := range []ui.Key{ui.KeyEnter, ui.KeyEscape} {
			view.Key(mods, key)
		}
	}
	view.KeyRepeat(0, ui.KeyEnter)
	view.KeyRepeat(0, ui.KeyEscape)
	if len(decisions) != 0 {
		t.Fatalf("modified/repeated keys answered approval: %v", decisions)
	}
	view.Key(0, ui.KeyEnter)
	view.Key(0, ui.KeyEscape)
	if len(decisions) != 2 || decisions[0] != "allowed-once" || decisions[1] != "rejected" {
		t.Fatalf("plain card keys: %v", decisions)
	}
	p.Submitting = true
	view.Frame()
	view.Key(0, ui.KeyEnter)
	if len(decisions) != 2 {
		t.Fatalf("submitting card answered again: %v", decisions)
	}
	p.Submitting = false
	view.Frame()
	if err := view.Click("拒绝按钮"); err != nil {
		t.Fatal(err)
	}
	view.Key(0, ui.KeyEnter)
	if len(decisions) != 4 || decisions[2] != "rejected" || decisions[3] != "rejected" {
		t.Fatalf("focused native button did not keep its Enter: %v", decisions)
	}
	for _, label := range []string{"卡内编辑器", "卡外编辑器"} {
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.TypeKey(0, ui.KeyA, "a")
		view.Key(0, ui.KeyEnter)
		view.Key(0, ui.KeyEscape)
	}
	if len(decisions) != 4 {
		t.Fatalf("editor key escaped into approval: %v", decisions)
	}
}

func TestApprovalKeyboardParityIMEEndKeyupAndFocusReset(t *testing.T) {
	p := &interaction{ID: "ime", Choices: []interactionChoice{{"rejected", "拒绝"}, {"allowed-once", "允许一次"}}}
	var decisions []string
	view := approvalKeyboardParityView(p, &decisions)
	focusApprovalKeyboardParityCard(t, view)
	view.Compose("正在输入", 4)
	view.KeyDown(ui.KeyEnter)
	view.Compose("", 0)
	view.KeyDown(ui.KeyEnter)
	if len(decisions) != 0 {
		t.Fatalf("IME confirmation answered approval: %v", decisions)
	}
	view.KeyUp(ui.KeyEnter)
	view.Key(0, ui.KeyEnter)
	if len(decisions) != 1 {
		t.Fatalf("composition-end guard stuck after keyup: %v", decisions)
	}
	view.Compose("未完成", 3)
	view.SetFocused(false)
	view.Frame()
	view.SetFocused(true)
	view.Frame()
	view.Key(0, ui.KeyEscape)
	if len(decisions) != 2 {
		t.Fatalf("composition guard stuck after window blur: %v", decisions)
	}
	view.Compose("再次输入", 4)
	if err := view.Click("卡外编辑器"); err != nil {
		t.Fatal(err)
	}
	focusApprovalKeyboardParityCard(t, view)
	view.Key(0, ui.KeyEnter)
	if len(decisions) != 3 {
		t.Fatalf("composition guard stuck after leaving card: %v", decisions)
	}
}

func saveInteractionParityImage(t *testing.T, name string, view *ui.Tester) {
	t.Helper()
	dir := os.Getenv("MYGO_INTERACTION_EVIDENCE_DIR")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestApprovalKeyboardParityNativeScreenshot(t *testing.T) {
	a := &desktop{sessionID: "approval"}
	p := &interaction{ID: "shot", Text: "命令需要你的授权", Choices: []interactionChoice{{"rejected", "拒绝"}, {"allowed-once", "允许一次"}}}
	view := interactionCardView(a, p, 900, 360)
	view.SetLocale("zh-CN")
	saveInteractionParityImage(t, "approval-keyboard.png", view)
}
