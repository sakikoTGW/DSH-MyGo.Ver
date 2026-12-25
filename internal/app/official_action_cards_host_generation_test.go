package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"

	"github.com/egoist/mygo/ui"
)

type actionCardGenerationReply func(json.RawMessage, error)

type actionCardGenerationHost struct {
	client *dsh.Client
	views  []actionCardGenerationReply
	acts   []actionCardGenerationReply
}

type actionCardGenerationFixture struct {
	a       *desktop
	view    *ui.Tester
	card    actionCard
	hostA   *actionCardGenerationHost
	hostB   *actionCardGenerationHost
	brief   string
	content string
}

// Only the callback transport is controlled here. The two Client identities,
// Session/card, native card renderer, disclosures and button dispatch are real;
// this does not exercise IPC or reconnect the runtime process.
func newActionCardGenerationFixture(t *testing.T) *actionCardGenerationFixture {
	t.Helper()
	previous := actionCardDrafts
	actionCardDrafts = map[string]*actionCardDraft{}
	t.Cleanup(func() { actionCardDrafts = previous })
	f := &actionCardGenerationFixture{
		hostA:   &actionCardGenerationHost{client: &dsh.Client{}},
		hostB:   &actionCardGenerationHost{client: &dsh.Client{}},
		brief:   strings.Repeat("切换连接后保留已经展开的说明。", 12) + "说明末尾。",
		content: strings.Repeat("预填内容仍由当前卡片展示。", 14) + "内容末尾。",
	}
	fields, err := json.Marshal(actionCardFields{
		Action: "create_personalized_page", Title: "当前连接的页面建议", Brief: f.brief,
		Details: mustActionCardGenerationJSON(t, map[string]any{"slot": "sidebar-right", "initialContent": f.content}),
	})
	if err != nil {
		t.Fatal(err)
	}
	f.a = actionCardTurn(t, "已整理好建议。\n\n```action-card\n"+string(fields)+"\n```")
	f.a.sessionID = "host-generation-" + t.Name()
	f.a.transcript.rows[1].MessageID = "same-session-card"
	f.a.transcript.set(f.a.transcript.rows)
	closing := f.a.transcript.rows[1]
	var ok bool
	f.card, ok = f.a.actionCardOf(closing, 1)
	if !ok {
		t.Fatal("fixture has no creation proposal")
	}
	f.a.client = f.hostA.client
	f.a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		var host *actionCardGenerationHost
		switch f.a.client {
		case f.hostA.client:
			host = f.hostA
		case f.hostB.client:
			host = f.hostB
		default:
			t.Fatalf("unexpected Client identity: %p", f.a.client)
		}
		if service != "actionCards" || len(args) == 0 || args[0] != f.a.sessionID {
			t.Fatalf("unexpected Host address: %s/%s %#v", service, method, args)
		}
		switch method {
		case "view":
			if len(args) != 1 {
				t.Fatalf("view args = %#v", args)
			}
			host.views = append(host.views, done)
		case "act":
			if len(args) != 4 || args[1] != f.card.ID || args[2] != "create" {
				t.Fatalf("act addressed a different proposal or verb: %#v", args)
			}
			payload, ok := args[3].(map[string]any)
			if !ok || len(payload) != 1 || payload["slot"] != "sidebar-right" {
				t.Fatalf("create payload = %#v", args[3])
			}
			host.acts = append(host.acts, done)
		default:
			t.Fatalf("unexpected Host method: %s", method)
		}
	}
	f.view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(20).Children(func() { f.a.actionCardView(c, closing, 1) })
	}, 1000, 1000)
	f.view.SetLocale("zh-CN")
	return f
}

func mustActionCardGenerationJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (f *actionCardGenerationFixture) projection(t *testing.T, phase string) json.RawMessage {
	t.Helper()
	var decision *actionCardDecision
	if phase != "" {
		decision = &actionCardDecision{
			CardID: f.card.ID, Action: f.card.Action, Phase: phase,
			Data: json.RawMessage(`{"slot":"sidebar-right","application":"applied"}`),
		}
	}
	return actionCardHostResponse(t, f.a, decision)
}

func (f *actionCardGenerationFixture) answerViews(t *testing.T, host *actionCardGenerationHost, phase string) {
	t.Helper()
	if len(host.views) == 0 {
		t.Fatal("expected a pending Host projection lookup")
	}
	replies := host.views
	host.views = nil
	for _, reply := range replies {
		reply(f.projection(t, phase), nil)
	}
	f.view.Frame()
}

func (f *actionCardGenerationFixture) expand(t *testing.T) {
	t.Helper()
	for _, label := range []string{"展开", "展开内容"} {
		if err := f.view.Click(label); err != nil {
			t.Fatal(err)
		}
		f.view.Frame()
	}
	f.checkDisclosures(t)
}

func (f *actionCardGenerationFixture) checkDisclosures(t *testing.T) {
	t.Helper()
	for _, label := range []string{"收起", "收起内容"} {
		if button, shown := f.view.AccessByRole(ui.RoleButton, label); !shown || button.Disabled {
			t.Errorf("Host replacement lost an open disclosure %q: shown=%v disabled=%v", label, shown, button.Disabled)
		}
	}
	if !f.view.HasText(f.brief) || !f.view.HasText(f.content) {
		t.Error("Host replacement removed the expanded brief or initial content")
	}
}

// The official Session slot remounts for a new binding.ctx generation
// (scoped-slots.tsx:387-396,1068-1100), and Card.tsx:97-101,151-154 renders the
// current projection. A previous Host's act callback cannot own the replacement
// Host's busy state, error or decision, even with the same Session/card identity.
func TestActionCardHostReplacementRestoresControlsAndIgnoresOldAct(t *testing.T) {
	for _, stage := range []string{"pending-b", "decided-b"} {
		for _, oldReply := range []string{"transport", "settled"} {
			t.Run(stage+"/"+oldReply, func(t *testing.T) {
				f := newActionCardGenerationFixture(t)
				f.view.Frame()
				f.answerViews(t, f.hostA, "")
				f.expand(t)
				if err := f.view.Click("创建"); err != nil {
					t.Fatal(err)
				}
				f.view.Frame()
				if len(f.hostA.acts) != 1 {
					t.Fatalf("Host A did not receive the native create click: %d", len(f.hostA.acts))
				}
				if button, shown := f.view.AccessByRole(ui.RoleButton, "开始创建…"); !shown || !button.Disabled {
					t.Fatalf("Host A action is not visibly pending: shown=%v disabled=%v", shown, button.Disabled)
				}

				// Keep A's act and any A lookup unresolved while the same card is
				// rendered against a replacement Client and its own projection.
				f.a.client = f.hostB.client
				f.view.Frame()
				phase := ""
				if stage == "decided-b" {
					phase = "installed"
				}
				f.answerViews(t, f.hostB, phase)
				f.checkDisclosures(t)
				label := "创建"
				if stage == "decided-b" {
					label = "撤销"
				}
				if button, shown := f.view.AccessByRole(ui.RoleButton, label); !shown || button.Disabled {
					t.Errorf("Host A pending request blocked Host B's established projection: label=%q shown=%v disabled=%v texts=%v", label, shown, button.Disabled, f.view.Texts())
				}
				actionCardParityEvidence(t, f.view, "host-generation-"+stage+"-"+oldReply+"-b-ready")

				if stage == "pending-b" {
					if err := f.view.Click("创建"); err != nil {
						t.Errorf("Host B create is not clickable: %v", err)
					}
					f.view.Frame()
					if len(f.hostB.views) > 0 {
						f.answerViews(t, f.hostB, "")
					}
					if len(f.hostB.acts) != 1 {
						t.Errorf("Host B did not receive exactly one create click: %d", len(f.hostB.acts))
					}
				}

				if oldReply == "transport" {
					f.hostA.acts[0](nil, errors.New("Host A disconnected"))
				} else {
					f.hostA.acts[0](mustActionCardGenerationJSON(t, map[string]any{
						"status": "settled", "decision": actionCardDecision{CardID: f.card.ID, Action: f.card.Action, Phase: "dismissed"},
					}), nil)
				}
				f.view.Frame()
				actionCardParityEvidence(t, f.view, "host-generation-"+stage+"-"+oldReply+"-late-a")
				f.checkDisclosures(t)
				if f.view.HasText("暂时无法确认结果") || f.view.HasText("已忽略") {
					t.Errorf("Host A late reply leaked an error or decision into Host B: %v", f.view.Texts())
				}
				if len(f.hostB.views) != 0 {
					t.Errorf("Host A late reply replaced Host B's established projection with %d extra lookup(s)", len(f.hostB.views))
				}
				if stage == "pending-b" {
					if button, shown := f.view.AccessByRole(ui.RoleButton, "开始创建…"); !shown || !button.Disabled {
						t.Errorf("Host A late reply cleared Host B's pending action: shown=%v disabled=%v texts=%v", shown, button.Disabled, f.view.Texts())
					}
					if len(f.hostB.acts) == 1 {
						f.hostB.acts[0](json.RawMessage(`{"status":"accepted"}`), nil)
						f.answerViews(t, f.hostB, "installed")
						if !f.view.HasText("已安装") {
							t.Errorf("Host B's own completion did not render: %v", f.view.Texts())
						}
						actionCardParityEvidence(t, f.view, "host-generation-"+stage+"-"+oldReply+"-b-complete")
					}
				} else if button, shown := f.view.AccessByRole(ui.RoleButton, "撤销"); !f.view.HasText("已安装") || !shown || button.Disabled {
					t.Errorf("Host A replaced Host B's installed projection: shown=%v disabled=%v texts=%v", shown, button.Disabled, f.view.Texts())
				}
			})
		}
	}
}

func TestActionCardHostReplacementKeepsCurrentLookup(t *testing.T) {
	for _, oldReply := range []string{"transport", "dismissed"} {
		t.Run(oldReply, func(t *testing.T) {
			f := newActionCardGenerationFixture(t)
			f.view.Frame()
			if len(f.hostA.views) != 1 {
				t.Fatalf("Host A lookup count = %d", len(f.hostA.views))
			}
			f.expand(t)
			f.a.client = f.hostB.client
			f.view.Frame()
			f.answerViews(t, f.hostB, "installed")
			if oldReply == "transport" {
				f.hostA.views[0](nil, errors.New("Host A lookup disconnected"))
			} else {
				f.hostA.views[0](f.projection(t, "dismissed"), nil)
			}
			f.view.Frame()
			f.checkDisclosures(t)
			actionCardParityEvidence(t, f.view, "host-generation-lookup-"+oldReply)
			if button, shown := f.view.AccessByRole(ui.RoleButton, "撤销"); !f.view.HasText("已安装") || !shown || button.Disabled {
				t.Errorf("old lookup replaced the current Host projection: shown=%v disabled=%v texts=%v", shown, button.Disabled, f.view.Texts())
			}
			if f.view.HasText("已忽略") || f.view.HasText("暂时无法确认结果") || f.view.HasText("重试") {
				t.Errorf("old lookup leaked status into the current Host: %v", f.view.Texts())
			}
		})
	}
}
