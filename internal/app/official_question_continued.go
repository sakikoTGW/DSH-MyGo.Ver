package app

import "time"

// continueQuestionInteraction preserves drafts when the Host ends a foreground
// wait and keeps the call answerable through the late-reply channel.
func (a *desktop) continueQuestionInteraction(p *interaction) {
	if p == nil || len(p.Questions) == 0 {
		return
	}
	if !p.Continued && p.Submitting {
		p.Submitting = false
		p.Notice = "回答未送达，工作已继续，请再提交一次。"
	}
	p.Continued = true
	p.Deadline, p.Remaining = time.Time{}, 0
	a.scheduleQuestionCountdown(p)
}

// finishTurnInteractions releases foreground requests while retaining calls the
// Host explicitly marked continued. A resolved event ends each retained call.
func (a *desktop) finishTurnInteractions(sessionID string) {
	requests := append([]*interaction{a.pending[sessionID]}, a.pendingQueue[sessionID]...)
	a.clearInteractions(sessionID)
	for _, p := range requests {
		if p == nil {
			continue
		}
		if len(p.Questions) > 0 && p.Continued {
			a.enqueueInteraction(sessionID, p)
			continue
		}
		if p.countdown != nil {
			p.countdown.Stop()
			p.countdown = nil
		}
	}
}
