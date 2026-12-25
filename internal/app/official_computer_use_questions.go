package app

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// dsh-cua/src/first-use.ts reserves the entire Host-supplied detail, not just
// the ID. Ordinary questions can reuse an ID and must keep the generic form.
const computerUseIntroduction = "DeepSeek Harness can now operate desktop apps for you. You will be asked to approve any app before the agent accesses it, actions run in the background whenever possible without taking over your mouse or keyboard unless you allow it, and pressing Stop in the conversation stops all operations. In Plugins → Computer use, you can turn this feature on or off and configure app permissions and preferences."

func computerUseQuestion(p *interaction) *questionForm {
	if len(p.Questions) != 1 || p.Questions[0].MultiSelect {
		return nil
	}
	q := &p.Questions[0]
	if q.ID == "cua-first-use" && q.Intent == nil && q.Question == "New feature: computer use" &&
		q.Detail == computerUseIntroduction && len(q.Options) == 1 && q.Options[0].Label == "Got it" {
		return q
	}
	i := q.Intent
	if (q.ID != "cua-app-access" && q.ID != "cua-system-input") || i == nil || i.Kind != "approval" {
		return nil
	}
	if q.ID == "cua-app-access" && (i.Subject == nil || strings.TrimSpace(i.Subject.Name) == "") {
		return nil
	}
	labels := []string{i.Approve, i.Reject}
	if i.Remember != nil {
		if q.ID != "cua-app-access" {
			return nil
		}
		labels = append(labels, i.Remember.Approve, i.Remember.Reject)
	}
	if len(labels) != len(q.Options) {
		return nil
	}
	expected := make(map[string]bool, len(labels))
	for _, label := range labels {
		if strings.TrimSpace(label) == "" || expected[label] {
			return nil
		}
		expected[label] = true
	}
	for _, option := range q.Options {
		if !expected[option.Label] {
			return nil
		}
		delete(expected, option.Label)
	}
	return q
}

func (a *desktop) holdComputerUseQuestion(p *interaction) {
	session, client := a.questionWaitSession(p), a.client
	if p.Holding || p.Held || !p.AutoReject || p.Submitting || session == "" || client == nil {
		return
	}
	p.Holding = true
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 10*time.Second)
		defer cancel()
		err := client.HoldQuestion(ctx, session, p.ID)
		a.onRuntimeUI(func() {
			if a.client != client || a.findInteraction(session, p.ID) != p {
				return
			}
			p.Holding = false
			if err != nil {
				p.Notice = err.Error()
				return
			}
			holdQuestionWait(p)
			a.scheduleQuestionCountdown(p)
		})
	}()
}

func (a *desktop) computerUseQuestionCard(c *ui.Context, p *interaction, q *questionForm, submit func()) {
	dark := c.Theme().Dark
	first := q.ID == "cua-first-use"
	title, detail := q.Question, q.Detail
	allowText := localizedText(c, "本会话允许", "Allow for this session")
	denyText := localizedText(c, "拒绝", "Deny")
	if first {
		title = localizedText(c, "首次使用自动电脑操作", "Using computer use for the first time")
		detail = localizedText(c, "每个应用都需要你单独授权。智能体会优先在后台操作，接管鼠标和键盘前会另行询问。随时点击对话中的停止按钮即可中断操作。", q.Detail)
	} else if d := q.Intent.Display; d != nil {
		lang := officialLanguageID(c.Locale())
		if lang == "" {
			lang = "zh"
		}
		if d.Question[lang] != "" {
			title = d.Question[lang]
		}
		if d.Detail[lang] != "" {
			detail = d.Detail[lang]
		}
		if d.Approve[lang] != "" {
			allowText = d.Approve[lang]
		}
	}
	card := ui.Column(c.Key(p)).FillWidth().Radius(16).Clip().Border(.5, officialBorderL2(dark)).Background(composerInputSurface(dark)).Padding(16, 20).Gap(10)
	remember := ui.Local(card, "remember", func() bool { return false })
	expired := p.AutoReject && !p.Held && !p.Deadline.IsZero() && !p.Deadline.After(c.Now())
	disabled := p.Submitting || expired
	answer := func(label string) {
		if disabled {
			return
		}
		q.Custom, q.Skipped = "", false
		for n := range q.Options {
			q.Options[n].Selected = q.Options[n].Label == label
		}
		submit()
	}
	card.Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			pluginConfigurationArtwork(c, "ui-cua")
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				appText(c, title).FontWeight(500).FontSize(15).FixedLineHeight(22).FillWidth()
				if !first && q.Intent.Subject != nil {
					appText(c, q.Intent.Subject.Name).FontWeight(600).FontSize(15).FixedLineHeight(22).FillWidth().Selectable()
				}
			})
		})
		if detail != "" {
			appText(c, detail).FontSize(13).FixedLineHeight(20).FillWidth()
		}
		if q.ID == "cua-app-access" {
			small(c, localizedText(c, "授权后可启动应用、截取窗口并在后台操作。请确认该应用允许自动化操作，违反规则可能导致账号被封禁。", "The agent can launch, capture and control this app in the background. Check its automation rules to avoid account suspension.")).FillWidth().FixedLineHeight(18)
		}
		if !first && q.Intent.Remember != nil {
			if ui.Checkbox(c, remember, localizedText(c, "记住对此应用的选择", "Remember my choice for this app")).Disabled(disabled).Changed() {
				a.holdComputerUseQuestion(p)
			}
		}
		if p.AutoReject && !p.Held {
			seconds := max(0, int(math.Ceil(p.Deadline.Sub(c.Now()).Seconds())))
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				small(c, fmt.Sprintf(localizedText(c, "%d 秒后请求失效", "Request expires in %d s"), seconds))
				if actionCardOutlineButton(c, localizedText(c, "暂停倒计时", "Pause countdown"), disabled || p.Holding).Clicked() {
					a.holdComputerUseQuestion(p)
				}
			})
		}
		if p.Notice != "" {
			appText(c, p.Notice).FontSize(13).TextColor(c.Theme().Danger).FillWidth()
		}
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			if first {
				if actionCardOutlineButton(c, localizedText(c, "插件设置", "Plugin settings"), disabled).Clicked() && !disabled {
					a.holdComputerUseQuestion(p)
					a.openPluginsList()
					a.openPluginSettings("ui-cua")
				}
				if actionCardPrimaryButton(c, localizedText(c, "知道了", "Got it"), disabled).Clicked() {
					answer(q.Options[0].Label)
				}
				return
			}
			approve, reject := q.Intent.Approve, q.Intent.Reject
			if *remember && q.Intent.Remember != nil {
				approve, reject = q.Intent.Remember.Approve, q.Intent.Remember.Reject
				allowText, denyText = localizedText(c, "始终允许", "Always allow"), localizedText(c, "始终拒绝", "Always deny")
			}
			if actionCardOutlineButton(c, denyText, disabled).Clicked() {
				answer(reject)
			}
			if actionCardPrimaryButton(c, allowText, disabled).Clicked() {
				answer(approve)
			}
		})
	})
}
