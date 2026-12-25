package app

import (
	"strings"

	"dsh-mygo/internal/features/conversation/secretmask"
	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

// Only reuse text the jobs panel already loaded. A collected snapshot must
// never follow the job or copy additional output in the background.
type shelfJobCache struct {
	command, status, text, masked, title string
	partial                              bool
}

func (a *desktop) shelfJobSnapshot(c *ui.Context, b ui.Element, job rightbarJob, snap *jobsOutputSnapshot) shelf.Item {
	status := officialText(c, jobsStatusLabel(job.Status))
	text, partial := "", false
	if snap != nil && !snap.loading && snap.loaded {
		text, partial = snap.text, snap.truncated || snap.gap || snap.err != ""
	}
	cache := ui.Local(b, "shelf-job", func() shelfJobCache { return shelfJobCache{} })
	if cache.command != job.Command || cache.status != status || cache.text != text || cache.partial != partial {
		raw := status + "\n" + job.Command
		if text != "" {
			if partial {
				raw += "\n" + localizedText(c, "（部分输出）", "(Partial output)")
			}
			raw += "\n\n" + text
		}
		*cache = shelfJobCache{command: job.Command, status: status, text: text, partial: partial, masked: secretmask.Mask(raw), title: shelf.Preview(secretmask.Mask(job.Command), 68)}
	}
	o := a.shelfOrigin()
	o.Job, o.Role = job.ID, "tool"
	return shelf.Item{Kind: shelf.Text, Name: localizedText(c, "任务快照 · ", "Job snapshot · ") + cache.title, Text: cache.masked, Origin: o}
}

func (a *desktop) shelfJobRow(c *ui.Context, body ui.Element, job rightbarJob) {
	if !a.shelfEnabled() || a.sessionID == "" || job.ID == "" {
		return
	}
	item := a.shelfJobSnapshot(c, body, job, nil)
	batch := shelf.Collection{item}
	a.shelfSource(body, batch)
	body.ContextMenu(func(m *ui.Menu) {
		if m.Item(localizedText(c, "暂存任务进度", "Collect job status")).Chosen() {
			a.localShelf().gather(shelfDrag{items: batch})
		}
	})
}

func (a *desktop) shelfJobOutput(c *ui.Context, job rightbarJob, snap *jobsOutputSnapshot) {
	if !a.shelfEnabled() || a.sessionID == "" || job.ID == "" {
		return
	}
	label := localizedText(c, "暂存任务进度", "Collect job status")
	if snap != nil && snap.loaded && !snap.loading && strings.TrimSpace(snap.text) != "" {
		label = localizedText(c, "暂存任务和当前输出", "Collect job and visible output")
	}
	b := shelfIcon(c, "layers-outline-regular", label, false).Size(24, 24).KeepFocus()
	a.shelfContentButton(c, b, a.shelfJobSnapshot(c, b, job, snap))
}

func (a *desktop) revealShelfJob(id string) {
	state := jobsPanelFor(a)
	state.expanded = id
	state.runningOpen, state.endedOpen, state.endedChosen = true, true, true
	delete(state.cleared, id)
	if a.sessionPanel.session != a.sessionID {
		a.sessionPanel = sessionPanelState{session: a.sessionID, pinned: a.sessionPanel.pinned}
	}
	a.sessionPanel.revealJob = true
}
