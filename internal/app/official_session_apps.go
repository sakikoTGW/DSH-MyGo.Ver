package app

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// dsh-cua/src/client/mount.ts registers this activity only for an enabled
// Computer Use plugin. Its sessionApps stream is a sequence of full snapshots.
const sessionAppsModule = "@deepseek-ai/dsh-cua"

type sessionApp struct {
	ID         string `json:"appId"`
	Name       string `json:"appName"`
	LastUsedAt int64  `json:"lastUsedAt"`
	Status     string `json:"status"`
}

type sessionAppsWatch struct {
	client     *dsh.Client
	session    string
	generation uint64
	cancel     context.CancelFunc
	rows       []sessionApp
}

func (a *desktop) stopSessionApps() {
	if w := a.sessionApps; w != nil {
		a.sessionApps = nil
		w.cancel()
	}
}

// Attach to the panel itself: an initially empty stream must stay alive even
// while its section has no title or rows. Both dock and overlay unmount here.
func (a *desktop) mountSessionApps(panel ui.Element) {
	if a.sessionID == "" || a.readOnlySession || !a.client.HasClientModule(sessionAppsModule) {
		a.stopSessionApps()
		return
	}
	if !a.settings.loaded {
		a.ensureSettingsLoaded(false)
	}
	entry, ok := a.settingsNamespace("ui-cua")
	var config struct{ Enabled bool }
	if !ok || json.Unmarshal(entry.Value, &config) != nil || !config.Enabled {
		a.stopSessionApps()
		return
	}
	owner := ui.Local(panel, "session-apps", func() *sessionAppsWatch { return nil })
	if w := a.sessionApps; w != nil && w == *owner && w.client == a.client && w.session == a.sessionID && w.generation == a.workspaceGeneration {
		return
	}
	a.stopSessionApps()
	ctx, cancel := context.WithCancel(a.appContext())
	w := &sessionAppsWatch{client: a.client, session: a.sessionID, generation: a.workspaceGeneration, cancel: cancel}
	a.sessionApps, *owner = w, w
	panel.OnUnmount(func() {
		if a.sessionApps == w {
			a.stopSessionApps()
		}
	})
	go w.run(ctx, func(rows []sessionApp) {
		a.updateRuntimeUI(func() {
			if ctx.Err() == nil && a.sessionApps == w && a.client == w.client && a.sessionID == w.session && a.workspaceGeneration == w.generation {
				w.rows = rows
			}
		})
	})
}

func (w *sessionAppsWatch) run(ctx context.Context, publish func([]sessionApp)) {
	stream, err := w.client.Stream(ctx, map[string]any{"namespace": "cuaAccess", "method": "sessionApps", "args": []any{w.session}})
	if err != nil {
		return
	}
	defer stream.Close()
	for {
		frame, done, err := stream.Next(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil || done {
			publish(nil)
			return
		}
		data, err := json.Marshal(frame)
		var rows []sessionApp
		if err != nil || json.Unmarshal(data, &rows) != nil {
			publish(nil)
			return
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].LastUsedAt > rows[j].LastUsedAt })
		publish(rows)
	}
}

func renderSessionApps(a *desktop, c *ui.Context) {
	for _, app := range a.sessionApps.rows {
		name := strings.TrimSpace(app.Name)
		status, trailing, color := "", "", c.Theme().TextMuted
		switch app.Status {
		case "running":
			status = localizedText(c, "操作中", "Active")
			color = c.Theme().Accent
		case "done":
			status = localizedText(c, "空闲", "Idle")
			trailing = time.UnixMilli(app.LastUsedAt).Format("15:04")
		case "inactive":
			status = localizedText(c, "已结束", "Finished")
		default:
			continue
		}
		if trailing == "" {
			trailing = status
		}
		title := name + " · " + status
		ui.Row(c.Key("session-app-"+app.ID)).FillWidth().Height(sessionPanelRowHeight).Shrink(0).
			Padding(0, sessionPanelRowInset).Gap(sessionPanelRowGap).AlignItems(ui.Center).
			Label(title).Tooltip(title).Children(func() {
			ui.Box(c).Size(6, 6).Shrink(0).Radius(999).Background(color)
			appText(c, name).FontSize(13).FixedLineHeight(20).SingleLine().Grow(1).MinWidth(0)
			appText(c, trailing).FontSize(12).FixedLineHeight(17).Shrink(0).TextColor(color)
		})
	}
}

func init() {
	registerSessionPanelSection(sessionPanelSection{
		ID: "computer-use-apps", Label: "自动电脑操作", English: "Computer use", Order: 400, Owner: sessionAppsModule,
		Visible: func(a *desktop) bool { return a.sessionApps != nil && len(a.sessionApps.rows) > 0 },
		Render:  renderSessionApps,
	})
}
