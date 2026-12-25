package app

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

func pauseQuestionDeadline(p *interaction, now time.Time) {
	if !p.Deadline.IsZero() {
		p.Remaining = max(0, p.Deadline.Sub(now))
		p.Deadline = time.Time{}
	}
}

// setQuestionFocus preserves the unspent wait across the whole answer surface,
// including window blur; editing and explicit Take time have separate lifetimes.
func setQuestionFocus(p *interaction, focused bool, now time.Time) bool {
	if focused {
		if p.Focused || p.Held || p.Engaged || p.Continued {
			return false
		}
		if p.Deadline.IsZero() && p.Remaining == 0 {
			// No attachWait has supplied a duration yet. Keep absence distinct
			// from an actual deadline paused at exactly zero.
			p.Remaining = -1
		}
		pauseQuestionDeadline(p, now)
		p.Focused = true
		return true
	}
	if !p.Focused {
		return false
	}
	p.Focused = false
	if p.Timed && !p.Continued && !p.Held && !p.Engaged && p.Remaining >= 0 {
		p.Deadline = now.Add(p.Remaining)
	}
	p.Remaining = 0
	return true
}

func engageQuestionWait(p *interaction, now time.Time) {
	if p.Held || p.Engaged {
		return
	}
	pauseQuestionDeadline(p, now)
	p.Engaged, p.Focused = true, false
}

func holdQuestionWait(p *interaction) {
	p.Held, p.Focused = true, false
	p.Deadline, p.Remaining = time.Time{}, 0
}

func (a *desktop) questionWaitFocus(c *ui.Context, surface ui.Element, p *interaction) {
	focus := ui.Local(surface, "question-focus:"+p.ID, func() bool { return false })
	surface.FocusBind(focus, true)
	if setQuestionFocus(p, ui.FocusedValue(c, focus), c.Now()) {
		a.scheduleQuestionCountdown(p)
		c.Invalidate()
	}
}

func questionWaitStatus(p *interaction) string {
	return questionWaitStatusAt(p, time.Now())
}

func questionWaitStatusAt(p *interaction, now time.Time) string {
	if p.Continued {
		return "已继续工作，仍可回答"
	}
	if p.Held || p.Engaged {
		return "会一直等你回答"
	}
	if p.Timed && (p.Focused && p.Remaining >= 0 || !p.Deadline.IsZero()) {
		remaining := p.Remaining
		if !p.Focused {
			remaining = p.Deadline.Sub(now)
		}
		seconds := max(0, int(math.Ceil(remaining.Seconds())))
		if p.Focused {
			return fmt.Sprintf("已暂停 · 剩余 %d 秒", seconds)
		}
		return fmt.Sprintf("%d 秒后继续工作", seconds)
	}
	return ""
}

// questionWaitSession finds the owner of this exact request, including a hidden
// or queued question whose Session is not currently selected.
func (a *desktop) questionWaitSession(p *interaction) string {
	for session, current := range a.pending {
		if current == p {
			return session
		}
	}
	for session, queue := range a.pendingQueue {
		for _, queued := range queue {
			if queued == p {
				return session
			}
		}
	}
	return ""
}

// scheduleQuestionCountdown ticks only a running wait. A late attachWait frame
// may supply a deadline after focus or editing already paused the card.
func (a *desktop) scheduleQuestionCountdown(p *interaction) {
	if p.countdown != nil {
		p.countdown.Stop()
		p.countdown = nil
	}
	if p.Held {
		p.Deadline, p.Remaining = time.Time{}, 0
	} else if p.Focused || p.Engaged {
		pauseQuestionDeadline(p, time.Now())
	}
	if a.window == nil || !p.Timed || p.Continued || p.Held || p.Engaged || p.Focused || p.Submitting || p.Deadline.IsZero() {
		return
	}
	session := a.questionWaitSession(p)
	if session == "" {
		return
	}
	remaining := time.Until(p.Deadline)
	if remaining <= 0 {
		a.questionCountdownExpired(p)
		return
	}
	p.countdown = time.AfterFunc(min(remaining, time.Second), func() {
		if a.ctx.Err() != nil {
			return
		}
		a.window.Update(func() {
			if a.findInteraction(session, p.ID) != p {
				return
			}
			// A canceled timer may already be queued; read the current pause
			// state and deadline again rather than settling its old deadline.
			a.scheduleQuestionCountdown(p)
		})
	})
}

func (a *desktop) questionCountdownExpired(p *interaction) {
	a.questionCountdownExpiredAt(p, time.Now())
}

// questionCountdownExpiredAt also guards callbacks queued before a pause.
func (a *desktop) questionCountdownExpiredAt(p *interaction, now time.Time) {
	// Blocking approvals have a Host-owned deadline. Only its resolution
	// event may close the card. They cannot become late-answer questions.
	if p.AutoReject {
		return
	}
	if !p.Timed || p.Continued || p.Submitting || p.Held || p.Engaged || p.Focused || p.Deadline.IsZero() || now.Before(p.Deadline) {
		return
	}
	session := a.questionWaitSession(p)
	if a.client != nil && session == "" {
		return
	}
	p.Continued = true
	p.Deadline, p.Remaining = time.Time{}, 0
	if p.countdown != nil {
		p.countdown.Stop()
		p.countdown = nil
	}
	client := a.client
	if client == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		defer cancel()
		if err := client.TimeoutQuestion(ctx, session, p.ID); err != nil {
			a.window.Update(func() {
				if a.findInteraction(session, p.ID) == p {
					p.Continued = false
					p.Notice = "无法结束计时：" + err.Error()
				}
			})
		}
	}()
}
