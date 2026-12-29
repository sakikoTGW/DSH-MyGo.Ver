package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

type teamModeCall struct {
	target *dsh.Client
	wire   string
	done   func(json.RawMessage, error)
}

func teamModeFixture(t *testing.T) (*desktop, *[]teamModeCall) {
	t.Helper()
	a := &desktop{sessionID: "root", client: &dsh.Client{}, draft: "保留正在输入的内容"}
	a.readDisplayMetadata(json.RawMessage(`{"type":"projection-baseline","projections":{"asOfSeq":2,"values":{"agentTeam":{"enabled":false,"tasks":[]},"modelSelection":{"lastUsed":null}}}}`))
	var calls []teamModeCall
	a.optionalFeatures.call = func(client *dsh.Client, service, method string, args []any, done func(json.RawMessage, error)) {
		payload, err := json.Marshal(args)
		if err != nil || service != "remote" || method != "invoke" {
			t.Fatalf("unexpected request %s.%s: %v", service, method, err)
		}
		calls = append(calls, teamModeCall{client, string(payload), done})
	}
	return a, &calls
}

func TestTeamModeWriteOnlyForAvailableRoot(t *testing.T) {
	a, calls := teamModeFixture(t)
	if !a.teamModeAvailable() {
		t.Fatal("missing team projection")
	}
	a.requestTeamMode(true)
	a.requestTeamMode(true)
	if len(*calls) != 1 || (*calls)[0].target != a.client || (*calls)[0].wire != `[{"args":[true],"context":{"identity":"root","name":"agent"},"method":"setEnabled","namespace":"agentTeams"}]` || a.sessionMeta.Team.Enabled {
		t.Fatal("wrong target, duplicate request, or optimistic state", *calls)
	}
	(*calls)[0].done(nil, errors.New("拒绝写入"))
	if a.sessionMeta.Team.Enabled || !strings.Contains(a.notice, "拒绝写入") || a.teamModeLocked() {
		t.Fatal(a.notice)
	}
	a.requestTeamMode(true)
	(*calls)[1].done(json.RawMessage(`{"ok":false,"error":{"message":"主机拒绝"}}`), nil)
	if a.sessionMeta.Team.Enabled || !strings.Contains(a.notice, "主机拒绝") {
		t.Fatal(a.notice)
	}
	a.requestTeamMode(true)
	(*calls)[2].done(json.RawMessage("null"), nil)
	if !a.sessionMeta.Team.Enabled || !a.sessionState().Team.Enabled || a.notice != "" {
		t.Fatal("confirmed selection lost", a.notice)
	}
	a.requestTeamMode(false)
	a.readDisplayMetadata(json.RawMessage(`{"type":"projection","seq":3,"key":"agentTeam","value":{"enabled":true,"tasks":[{"id":"new"}]}}`))
	(*calls)[3].done(nil, nil)
	if !a.sessionMeta.Team.Enabled || len(a.sessionMeta.Team.Tasks) != 1 {
		t.Fatal("reply overwrote a more recent projection")
	}
	a.requestTeamMode(false)
	a.readDisplayMetadata(json.RawMessage(`{"type":"projection","seq":4,"key":"agentTeam","value":null}`))
	(*calls)[4].done(nil, nil)
	if a.teamModeAvailable() || a.modelPicker.teamChange != nil {
		t.Fatal("removed projection was recreated")
	}
	a.requestTeamMode(true)
	a.sessionMeta.Team = &sessionTeam{}
	a.sessionMeta.ParentSession = "parent"
	a.requestTeamMode(true)
	a.sessionMeta.ParentSession = ""
	a.sessions = []dsh.Session{{ID: "root", Origin: subagentOrigin}}
	a.requestTeamMode(true)
	a.sessions = nil
	a.readOnlySession = true
	a.requestTeamMode(true)
	a.readOnlySession = false
	a.sessionMeta.ModelSelection = nil
	a.requestTeamMode(true)
	if len(*calls) != 5 || a.draft != "保留正在输入的内容" {
		t.Fatal("unavailable picker wrote to host or changed draft")
	}
}

func TestTeamModePickerWritesFromSessionMenu(t *testing.T) {
	a, calls := teamModeFixture(t)
	a.settings.modelsClient = a.client
	a.settings.models, a.settings.modelsLoaded = settingsModelCatalog(t, 6), true
	a.sessionMeta.ModelSelection.Next = &sessionSelectedModel{
		Provider: "deepseek-official", Model: "deepseek-a", ReasoningEffort: "high",
	}
	v := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(c.Theme().Background)
		ui.Column(c).Fill().Justify(ui.End).AlignItems(ui.End).Padding(16).Children(func() {
			a.modelMenu(c)
		})
	}, 420, 520)
	v.SetLocale("zh-CN")
	v.Frame()
	trigger, ok := v.AccessByRole(ui.RoleButton, "选择模型，当前 DeepSeek-V4.1-Flash，推理等级 High")
	if !ok {
		t.Fatal(v.Texts())
	}
	v.ClickAt(trigger.Bounds.X+trigger.Bounds.W/2, trigger.Bounds.Y+trigger.Bounds.H/2)
	v.Frame()
	if err := v.Click("智能体团队协作"); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	const label = "开启智能体团队协作"
	sw, ok := v.AccessByRole(ui.RoleSwitch, label)
	if !ok || sw.Checked || sw.Disabled || sw.Bounds.X < 0 || sw.Bounds.X+sw.Bounds.W > 420 {
		t.Fatal(v.Texts(), sw)
	}
	saveInteractionParityImage(t, "team-mode-menu-420"+".png", v)
	settingsPagesToggle(t, v, label)
	v.Frame()
	if len(*calls) != 1 || a.sessionMeta.Team.Enabled {
		t.Fatal("expected exactly one pending team update", *calls)
	}
	(*calls)[0].done(json.RawMessage("null"), nil)
	v.Frame()
	if sw, ok := v.AccessByRole(ui.RoleSwitch, label); !ok || !sw.Checked || sw.Disabled {
		t.Fatal(v.Texts(), sw)
	}
}

func TestTeamModeDisableConfirmation(t *testing.T) {
	for _, w := range []int{520, 1280} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			a, calls := teamModeFixture(t)
			a.sessionMeta.Team.Enabled = true
			a.sessionMeta.ModelSelection.LastUsed = &sessionSelectedModel{Model: "used"}
			v := ui.NewTesterWith(func(c *ui.Context) {
				c.Root().Background(c.Theme().Background)
				ui.Column(c).Width(324).Padding(12).Children(func() { a.modelPickerTeamPane(c) })
				if a.modelPicker.teamConfirm != nil {
					a.teamDisableConfirmation(c)
				}
			}, w, 600, ui.TesterOptions{Dark: w == 520, Preferences: ui.Preferences{ReduceMotion: true}})
			v.SetLocale("zh-CN")
			v.Frame()
			change := func() {
				sw, ok := v.AccessByRole(ui.RoleSwitch, "开启智能体团队协作")
				if !ok || !sw.Checked || sw.Disabled {
					t.Fatal(v.Texts(), sw)
				}
				v.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
				v.Frame()
				if len(*calls) != 0 || !v.HasText("确认关闭") || !a.sessionMeta.Team.Enabled {
					t.Fatal(v.Texts(), *calls)
				}
			}
			change()
			saveInteractionParityImage(t, fmt.Sprintf("team-mode-confirm-%d", w)+".png", v)
			if err := v.Click("取消"); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			change()
			if err := v.Click("确认关闭"); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if len(*calls) != 1 || (*calls)[0].wire != `[{"args":[false],"context":{"identity":"root","name":"agent"},"method":"setEnabled","namespace":"agentTeams"}]` {
				t.Fatal(*calls)
			}
			if btn, ok := v.AccessByRole(ui.RoleButton, "确认关闭"); !ok || !btn.Disabled {
				t.Fatal("the pending request must not be submitted twice", btn)
			}
			if w == 520 {
				// The selection has reached the live session, but not yet the disk.
				a.readDisplayMetadata(json.RawMessage(`{"type":"projection","seq":3,"key":"agentTeam","value":{"enabled":false,"tasks":[]}}`))
				v.Frame()
				(*calls)[0].done(nil, errors.New("保存失败"))
				v.Frame()
				if a.sessionMeta.Team.Enabled || !v.HasText("切换智能体团队协作失败：保存失败") {
					t.Fatal("ignored current projection or hid write failure", v.Texts())
				}
				if err := v.Click("重试"); err != nil {
					t.Fatal(err)
				}
				v.Frame()
				if len(*calls) != 2 || (*calls)[1].wire != (*calls)[0].wire {
					t.Fatal("expected same selection on flush retry", *calls)
				}
				(*calls)[1].done(json.RawMessage("null"), nil)
				v.Frame()
				if a.modelPicker.teamConfirm != nil || a.sessionMeta.Team.Enabled || a.notice != "" {
					t.Fatal("retry failed to dismiss the dialog")
				}
				return
			}
			a.sessionID = "next"
			a.sessionMeta.Team = &sessionTeam{Enabled: true}
			(*calls)[0].done(nil, nil)
			if !a.sessionMeta.Team.Enabled || a.modelPicker.teamConfirm != nil || a.draft != "保留正在输入的内容" {
				t.Fatal("wrong session or draft changed")
			}
		})
	}
}
