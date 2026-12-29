package app

// The Session panel's "background jobs" section (official
// @deepseek-ai/dsh-client-ui-jobs). It lists this Session's background jobs:
// running rows on top and the ended ones folded under a count, with an
// expandable output panel for the row that has retained output.
//
// Official sources:
//   - packages/client/ui-jobs/README.zh.md:12 — running rows above, ended rows
//     folded under 「已结束 {count}」, an output panel per observable row.
//   - .../README.zh.md:28 — the section registers at order 300 with the title
//     「后台任务」, renders nothing until the Session has at least one job, and the
//     panel then hides it with its title.
//   - .../README.zh.md:30 — running rows newest first; ended rows newest-ended
//     first under the toggle; five rows per group, then the fold control;
//     "clear" only hides the ended rows in this client.
//   - .../README.zh.md:32,38 — one row is 28px; the click target is the whole
//     row; the stop control is two-step and says 「停止任务」 / 「确认停止」.
//   - .../README.zh.md:42 — the expanded panel repeats the command (not the
//     output), wraps it, scrolls the output inside a fixed height and draws no
//     status dot of its own.
//   - .../src/client/locales.ts (the zh block) — the section's copy: 已结束
//     {count}, 清空, 显示其余 {count} 个已结束/运行中, 收起, 运行中/正在停止/
//     已完成/已取消/已失败, {minutes}分{seconds}秒, the output-gap and stream-break
//     notices, and 退出码 {code}.
//
// MyGo gap: the official roster is the `job.list` stream of the Host's
// `ctx.jobs` service (README.zh.md:36: "ctx.jobs 镜像的 job.list 流是唯一名册").
// The native adapter mounts the same `@deepseek-ai/dsh-api-job-controller`
// Remote the Web bundle composes and exposes its `job/list`, `job/kill`, and
// `job/follow` methods over the bridge; this section mirrors the first roster
// frame as a snapshot, so rows, stop control and the output panel read real
// Host state. A runtime that ships no job controller keeps the explicit gap
// line instead of drawing an empty pane or inventing rows.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// rightbarJob is one row of the official JobView roster
// (ui-jobs/src/client/JobsSection.tsx): lifecycle, duration, live progress and
// the terminal detail of one background job.
type rightbarJob struct {
	// ID keys the row's expansion and its stop request.
	ID string
	// Command is the command line the row shows and the output panel repeats
	// (README.zh.md:42).
	Command string
	// Type is the official job type, shown in the row's hover card.
	Type string
	// Status is one of running, stopping, completed, killed, failed
	// (locales.ts status.*).
	Status string
	// Started and Ended bound the duration; Ended is zero while running.
	Started time.Time
	Ended   time.Time
	// ExitCode is the process exit code once it ended.
	ExitCode int
	// Progress is the live progress line while running; Detail the terminal
	// reason the hover card shows (`exit code: 3`).
	Progress string
	Detail   string
	// OutputTotal is the retained output ring's byte coordinate: the panel is
	// observable for every live job and a settled one with retained output
	// (JobsSection.tsx:79-81).
	OutputTotal int64
}

// rightbarJobRunning reports whether the row belongs to the running group.
func (job rightbarJob) rightbarJobRunning() bool {
	return job.Status == "running" || job.Status == "stopping"
}

// rightbarJobSource is the Host roster: every job of this Session and whether the
// runtime has a roster at all. A nil source means "this build has no job.list
// stream", which the section reports as a gap; an available but empty roster
// renders nothing, as the official section does.
var rightbarJobSource func(a *desktop) (jobs []rightbarJob, available bool)

// jobsFromRuntime is the runtime-backed roster behind rightbarJobSource. The
// official client keeps one `job.list` stream per watched Session and replaces
// its mirror with every whole-set frame; the bridge's one-request protocol
// cannot hold that stream, so this reads a fresh snapshot while the section
// renders, throttled to jobsRefreshInterval. A nil client, an unopened Session,
// or a failed read reports the capability as unavailable so the section states
// the gap instead of an empty pane.
func jobsFromRuntime(a *desktop) ([]rightbarJob, bool) {
	if a == nil || a.sessionID == "" {
		return nil, false
	}
	if a.client == nil {
		// While the runtime is still starting, render nothing rather than a
		// gap the user would read as a permanent missing capability.
		return nil, a.connecting
	}
	state := jobsPanelFor(a)
	state.refresh(a)
	if !state.probed {
		return nil, true
	}
	return state.rows, state.available
}

// jobsRefreshInterval bounds how often one rendered section re-reads the
// roster: the official control stream pushes whole-set frames after each
// coalesced burst, and a one-second snapshot is the closest safe mirror.
const jobsRefreshInterval = 900 * time.Millisecond

// jobsFromHost maps the Host's JobView rows to the section's rows.
func jobsFromHost(jobs []dsh.Job) []rightbarJob {
	rows := make([]rightbarJob, 0, len(jobs))
	for _, job := range jobs {
		row := rightbarJob{
			ID: job.ID, Command: job.Label, Type: job.Kind, Status: job.Status,
			Progress: job.Progress, Detail: job.Detail, OutputTotal: job.OutputTotal,
			ExitCode: jobsExitCode(job.Detail),
		}
		if job.StartedAt > 0 {
			row.Started = time.UnixMilli(job.StartedAt)
		}
		if job.FinishedAt > 0 {
			row.Ended = time.UnixMilli(job.FinishedAt)
		}
		rows = append(rows, row)
	}
	return rows
}

// jobsExitCode reads the exit code the Host puts in a job's terminal detail
// (`exit code: 3`); a detail without one leaves the zero that means a clean
// end.
func jobsExitCode(detail string) int {
	const marker = "exit code: "
	at := strings.LastIndex(detail, marker)
	if at < 0 {
		return 0
	}
	code, err := strconv.Atoi(strings.TrimSpace(detail[at+len(marker):]))
	if err != nil {
		return 0
	}
	return code
}

// rightbarJobs reads the roster for this Session.
func rightbarJobs(a *desktop) ([]rightbarJob, bool) {
	if rightbarJobSource == nil {
		return nil, false
	}
	return rightbarJobSource(a)
}

// jobsFoldLimit is the official per-group limit before the fold control appears
// (README.zh.md:30: "两个分组各自只显示五行").
const jobsFoldLimit = 5

// jobsPanelKey scopes client-side viewing state to one Workspace Session. The
// root desktop owns the map so retained and detached rightbars share the same
// Session view without sharing it with another application window.
type jobsPanelKey struct {
	workspace string
	session   string
}

// jobsPanelState is the section's own viewing state: which groups the user
// unfolded and which row's output is open. The official component keeps it in the
// Session's store so it survives hiding the panel (README.zh.md:30,32).
//
// The Host-backed roster, its read state, the two-press stop, and each opened
// row's output snapshot are also kept here: the section is the only reader, and
// this record is reset when the observed Session changes.
type jobsPanelState struct {
	key         jobsPanelKey
	ownerClient *dsh.Client
	runningOpen bool
	endedOpen   bool
	endedChosen bool
	expanded    string
	cleared     map[string]bool

	// rows is the last whole roster the Host served; probed distinguishes "no
	// read yet" from "the read reported the capability missing".
	rows      []rightbarJob
	probed    bool
	available bool
	readCode  string
	showIssue bool
	fetching  bool
	fetched   time.Time

	// killArmed holds the row whose stop control is waiting for its confirming
	// second press; killPending the row whose kill request is in flight.
	killArmed   string
	killPending string

	// output caches one opened row's bounded `job/follow` snapshot.
	output map[string]*jobsOutputSnapshot
}

// jobsOutputSnapshot is one row's output panel state: the loading flag, the
// bounded snapshot, the job status it was read at, and the failure the adapter
// reported. A settled row re-reads once so a snapshot taken while it ran does
// not stay partial.
type jobsOutputSnapshot struct {
	loading   bool
	loaded    bool
	status    string
	fetched   time.Time
	text      string
	gap       bool
	truncated bool
	err       string
}

// jobsPanelFor returns one root-owned viewing state for the selected Workspace
// Session. Separate root desktops never share this map.
func jobsPanelFor(a *desktop) *jobsPanelState {
	root := a.rightbarWindowRoot()
	key := jobsPanelKey{workspace: a.project.Path, session: a.sessionID}
	if root.jobsPanels == nil {
		root.jobsPanels = make(map[jobsPanelKey]*jobsPanelState)
	}
	state := root.jobsPanels[key]
	if state == nil {
		state = &jobsPanelState{key: key}
		root.jobsPanels[key] = state
	}
	if state.cleared == nil {
		state.cleared = map[string]bool{}
	}
	if state.ownerClient != a.client {
		// A reconnect of the same Workspace Session owns a new Host request
		// stream. Drop in-flight flags and output snapshots from the old client.
		state.ownerClient = a.client
		state.fetching = false
		state.fetched = time.Time{}
		state.probed = false
		state.available = false
		state.readCode = ""
		state.showIssue = false
		state.rows = nil
		state.output = map[string]*jobsOutputSnapshot{}
	}
	if state.output == nil {
		state.output = map[string]*jobsOutputSnapshot{}
	}
	return state
}

// jobsOwnerCurrent rejects a reply after the Session state or its Host owner
// has changed. Client pointer identity distinguishes a reconnection of the same
// Workspace Session from the connection that started the request.
func jobsOwnerCurrent(root *desktop, key jobsPanelKey, client *dsh.Client, state *jobsPanelState) bool {
	if root == nil || client == nil || state == nil || state.key != key || root.jobsPanels[key] != state {
		return false
	}
	if runtime := root.runtimes[key.workspace]; runtime != nil {
		return runtime.client == client
	}
	return root.project.Path == key.workspace && root.client == client
}

// refresh re-reads the Host roster when the section renders and the last read
// is older than jobsRefreshInterval. The read runs off the main thread; the
// update publishes only when the same Session is still on screen.
func (state *jobsPanelState) refresh(a *desktop) {
	if state.fetching || time.Since(state.fetched) < jobsRefreshInterval {
		return
	}
	client, sessionID := a.client, a.sessionID
	if client == nil || sessionID == "" {
		return
	}
	root := a.rightbarWindowRoot()
	key := state.key
	state.fetching = true
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		jobs, err := client.ListJobs(ctx, sessionID)
		a.onRuntimeUI(func() {
			if !jobsOwnerCurrent(root, key, client, state) {
				return
			}
			state.fetching = false
			state.fetched = time.Now()
			state.probed = true
			state.readCode = ""
			if err != nil {
				state.available = false
				state.rows = nil
				var request *dsh.RequestError
				if errors.As(err, &request) {
					state.readCode = request.Code
				}
			} else {
				state.available = true
				state.showIssue = false
				state.rows = jobsFromHost(jobs)
			}
			if root.window != nil {
				root.window.Invalidate()
			}
		})
	}()
}

// jobsVisible: the official section renders nothing until the Session has at
// least one job (README.zh.md:28). Without a roster it still renders, so the gap
// is visible rather than a silently missing feature.
func jobsVisible(a *desktop) bool {
	jobs, available := rightbarJobs(a)
	if !available {
		return true
	}
	state := jobsPanelFor(a)
	for _, job := range jobs {
		if !job.rightbarJobRunning() && state.cleared[job.ID] {
			continue
		}
		return true
	}
	return false
}

// jobsSection renders the section: the running group, then the ended group.
func jobsSection(a *desktop, c *ui.Context) {
	jobs, available := rightbarJobs(a)
	if !available {
		// A failed list request says nothing about job/kill or job/follow.
		state := jobsPanelFor(a)
		disconnected := !state.probed && a.client == nil
		status := rightbarCopy(c, "暂时无法读取后台任务。", "Could not load background jobs.")
		if disconnected {
			status = rightbarCopy(c, "未连接到 DSH，暂时无法查看后台任务。", "Connect to DSH to view background jobs.")
		} else if !state.probed || state.readCode == "native/method-not-allowed" || state.readCode == "native/wrong-runtime" {
			status = rightbarCopy(c, "当前连接未提供后台任务列表。", "This connection does not provide a background job list.")
		}
		appText(c, status).FillWidth().Wrap().FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted)
		jobsFoldRow(c, rightbarCopy(c, "技术详情", "Technical details"), state.showIssue, func() {
			state.showIssue = !state.showIssue
			c.Invalidate()
		})
		if state.showIssue {
			detail := rightbarCopy(c, "DSH 任务列表服务不可用（job/list）。", "The DSH job list service (job/list) is unavailable.")
			if state.probed {
				detail = rightbarCopy(c, "DSH 读取任务列表失败（job/list）。", "DSH could not read the job list (job/list).")
				if state.readCode != "" {
					detail += " " + state.readCode
				}
			}
			appText(c, detail).FillWidth().Wrap().FontSize(12).FixedLineHeight(18).Selectable()
		}
		return
	}
	state := jobsPanelFor(a)
	var running, ended []rightbarJob
	for _, job := range jobs {
		switch {
		case job.rightbarJobRunning():
			running = append(running, job)
		case state.cleared[job.ID]:
			// The client-side clear hides the row until the panel is shown again;
			// the registry keeps the record (README.zh.md:30).
		default:
			ended = append(ended, job)
		}
	}
	sort.SliceStable(running, func(i, j int) bool { return running[i].Started.After(running[j].Started) })
	sort.SliceStable(ended, func(i, j int) bool { return ended[i].Ended.After(ended[j].Ended) })

	shown := running
	if !state.runningOpen && len(shown) > jobsFoldLimit {
		shown = shown[:jobsFoldLimit]
	}
	for _, job := range shown {
		jobsRow(a, c, job, state)
	}
	if len(running) > jobsFoldLimit {
		label := fmt.Sprintf(jobsMoreLabel(c, "running"), len(running)-jobsFoldLimit)
		if state.runningOpen {
			label = officialText(c, "收起")
		}
		jobsFoldRow(c, label, state.runningOpen, func() {
			state.runningOpen = !state.runningOpen
			c.Invalidate()
		})
	}
	if len(ended) == 0 {
		return
	}
	// The ended group is folded while jobs are running and unfolded once only
	// ended jobs remain, unless the user chose otherwise (README.zh.md:30).
	open := state.endedChosen && state.endedOpen || !state.endedChosen && len(running) == 0
	jobsEndedHead(a, c, len(ended), open)
	if !open {
		return
	}
	shownEnded := ended
	if !state.endedOpen && len(ended) > jobsFoldLimit {
		shownEnded = ended[:jobsFoldLimit]
	}
	for _, job := range shownEnded {
		jobsRow(a, c, job, state)
	}
	if len(ended) > jobsFoldLimit {
		label := fmt.Sprintf(jobsMoreLabel(c, "settled"), len(ended)-jobsFoldLimit)
		if state.endedOpen {
			label = officialText(c, "收起")
		}
		jobsFoldRow(c, label, state.endedOpen, func() {
			state.endedOpen = !state.endedOpen
			c.Invalidate()
		})
	}
}

// jobsMoreLabel is the fold control's text: 「显示其余 {count} 个运行中」 or
// 「显示其余 {count} 个已结束」 (locales.ts live.more / settled.more).
func jobsMoreLabel(c *ui.Context, group string) string {
	if officialLanguageID(c.Locale()) == "en" {
		if group == "running" {
			return "Show %d more running"
		}
		return "Show %d more closed"
	}
	if group == "running" {
		return "显示其余 %d 个运行中"
	}
	return "显示其余 %d 个已结束"
}

// jobsEndedHead is the 「已结束 {count}」 toggle with its 清空 action
// (README.zh.md:30). The clear control is a sibling of the toggle, not a button
// inside it, so pressing 清空 cannot also fold the group.
func jobsEndedHead(a *desktop, c *ui.Context, count int, open bool) {
	state := jobsPanelFor(a)
	label := fmt.Sprintf("%s %d", officialText(c, "已结束"), count)
	ui.Row(c).FillWidth().Height(sessionPanelRowHeight).Shrink(0).
		AlignItems(ui.Center).Children(func() {
		toggle := ui.ButtonBase(c).Row().Grow(1).MinWidth(0).Height(sessionPanelRowHeight).
			Padding(0, sessionPanelRowInset).Gap(sessionPanelRowGap).Radius(sessionPanelRowRadius).
			AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer)
		if toggle.Hovered() {
			toggle = toggle.Background(c.Theme().SurfaceHover)
		}
		toggle.Children(func() {
			appText(c, officialText(c, "已结束")).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted)
			appText(c, fmt.Sprintf("%d", count)).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted)
			glyph(c, jobsChevron(open), 14).TextColor(c.Theme().TextMuted)
		})
		if toggle.Clicked() {
			state.endedChosen = true
			state.endedOpen = !open
			c.Invalidate()
		}
		clear := ui.ButtonBase(c).Height(24).Padding(0, 6).Shrink(0).Radius(sessionPanelRowRadius).
			Label(officialText(c, "清空")).Tooltip(officialText(c, "清空")).
			TextColor(c.Theme().TextMuted).Cursor(ui.CursorPointer)
		if clear.Hovered() {
			clear = clear.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
		}
		clear.Children(func() { appText(c, officialText(c, "清空")).FontSize(12).FixedLineHeight(17) })
		if clear.Clicked() {
			for _, job := range jobsClearable(a) {
				state.cleared[job.ID] = true
			}
			c.Invalidate()
		}
	})
}

// jobsClearable lists the ended rows 清空 hides.
func jobsClearable(a *desktop) []rightbarJob {
	jobs, available := rightbarJobs(a)
	if !available {
		return nil
	}
	var ended []rightbarJob
	for _, job := range jobs {
		if !job.rightbarJobRunning() {
			ended = append(ended, job)
		}
	}
	return ended
}

// jobsChevron is the disclosure arrow: down when folded, up when unfolded
// (README.zh.md:30: 「箭头紧跟文字」).
func jobsChevron(open bool) string {
	if open {
		return "chevron-up"
	}
	return "chevron-down"
}

// jobsFoldRow is a group's fold control: 12px tertiary text and a 14px arrow in
// the icon column (SessionPanel.module.css:511-526).
func jobsFoldRow(c *ui.Context, label string, open bool, toggle func()) {
	row := ui.ButtonBase(c).Row().FillWidth().Height(sessionPanelRowHeight).
		Padding(0, sessionPanelRowInset).Gap(sessionPanelRowGap).Radius(sessionPanelRowRadius).
		AlignItems(ui.Center).Label(label).Expanded(open).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row = row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		glyph(c, jobsChevron(open), 14).TextColor(c.Theme().TextMuted)
		appText(c, label).FontSize(12).FixedLineHeight(17).TextColor(c.Theme().TextMuted)
	})
	if row.Clicked() {
		toggle()
	}
}

// jobsRow is one job row: status dot and command in the row's press area, then
// the duration, the stop control and the disclosure arrow. The whole press area
// and the arrow toggle the output panel (README.zh.md:32).
func jobsRow(a *desktop, c *ui.Context, job rightbarJob, state *jobsPanelState) {
	open := state.expanded == job.ID
	toggle := func() {
		if open {
			state.expanded = ""
		} else {
			state.expanded = job.ID
		}
		c.Invalidate()
	}
	ui.Row(c).FillWidth().Height(sessionPanelRowHeight).Shrink(0).
		AlignItems(ui.Center).Children(func() {
		body := ui.ButtonBase(c).Row().Grow(1).MinWidth(0).Height(sessionPanelRowHeight).
			Padding(0, sessionPanelRowInset).Gap(sessionPanelRowGap).Radius(sessionPanelRowRadius).
			AlignItems(ui.Center).Label(job.Command).Tooltip(jobDescribe(c, job)).
			Cursor(ui.CursorPointer)
		if body.Hovered() {
			body = body.Background(c.Theme().SurfaceHover)
		}
		a.shelfJobRow(c, body, job)
		body.Children(func() {
			ui.Box(c).Size(6, 6).Shrink(0).Radius(999).Background(jobsStatusColor(c, job))
			appText(c, job.Command).FontSize(13).FixedLineHeight(20).SingleLine().
				Grow(1).MinWidth(0).TextColor(c.Theme().Text)
		})
		if body.Clicked() {
			toggle()
		}
		appText(c, jobsDuration(c, job.elapsed(time.Now()))).FontSize(12).FixedLineHeight(17).
			Shrink(0).TextColor(c.Theme().TextMuted)
		if job.rightbarJobRunning() {
			// The two-step stop control: the first press arms it and widens it to
			// 「确认停止」 (README.zh.md:38). The kill rides the official
			// `job/kill`; the authoritative roster frame removes the button when
			// the row turns into `stopping`.
			stopLabel := rightbarCopy(c, "停止任务", "Stop job")
			if state.killArmed == job.ID {
				stopLabel = rightbarCopy(c, "确认停止", "Confirm stop")
			}
			if state.killPending == job.ID {
				stopLabel = rightbarCopy(c, "正在停止…", "Stopping…")
			}
			stop := ui.ButtonBase(c).Height(24).Padding(0, 6).Shrink(0).Radius(sessionPanelRowRadius).
				Label(stopLabel).Tooltip(stopLabel).
				TextColor(c.Theme().TextMuted).Cursor(ui.CursorPointer)
			if stop.Hovered() {
				stop = stop.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
			}
			if state.killPending == job.ID {
				stop.Disabled(true).Opacity(.5)
			}
			stop.Children(func() {
				appText(c, stopLabel).FontSize(12).FixedLineHeight(17)
			})
			if stop.Clicked() && state.killPending != job.ID {
				if state.killArmed != job.ID {
					state.killArmed = job.ID
					a.repaintAfter(3 * time.Second)
				} else {
					a.stopBackgroundJob(job, rightbarCopy(c, "停止任务失败。", "Stopping the job failed."))
				}
			}
		}
		arrow := ui.ButtonBase(c).Size(24, 24).Center().Shrink(0).Radius(sessionPanelRowRadius).
			Label(job.Command + " 输出").Tooltip(jobDescribe(c, job)).Cursor(ui.CursorPointer).
			TextColor(c.Theme().TextMuted)
		if arrow.Hovered() {
			arrow = arrow.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
		}
		arrow.Children(func() { glyph(c, jobsChevron(open), 14) })
		if arrow.Clicked() {
			toggle()
		}
	})
	if open {
		state.ensureOutput(a, job)
		jobsOutputPanel(a, c, job, state)
	}
}

// jobsStatusColor is the row's status dot color: running in the accent, a
// stopping job, a failed job, and a killed or non-zero exit in the warning or
// error color (README.zh.md:30; JobsSection.tsx:100-110).
func jobsStatusColor(c *ui.Context, job rightbarJob) ui.Color {
	switch {
	case job.Status == "running":
		return c.Theme().Accent
	case job.Status == "stopping":
		return c.Theme().Warning
	case job.Status == "failed":
		return c.Theme().Danger
	case job.Status == "killed" || job.ExitCode != 0:
		return c.Theme().Warning
	}
	return c.Theme().Success
}

// jobDescribe is the row's description for assistive technology and its tooltip:
// the job type and its live progress or terminal reason, falling back to the
// lifecycle label (JobsSection.tsx:216-217).
func jobDescribe(c *ui.Context, job rightbarJob) string {
	state := job.Progress
	if state == "" {
		state = job.Detail
	}
	if state == "" {
		state = officialText(c, jobsStatusLabel(job.Status))
	}
	if job.Type != "" {
		return job.Type + " · " + state
	}
	return state
}

// jobsStatusLabel is the official status copy key (locales.ts status.*).
func jobsStatusLabel(status string) string {
	switch status {
	case "running":
		return "运行中"
	case "stopping":
		return "正在停止"
	case "completed":
		return "已完成"
	case "killed":
		return "已取消"
	case "failed":
		return "已失败"
	}
	return "已完成"
}

// jobsDuration formats a job's duration with the official units
// (locales.ts duration.seconds/minutes/hours).
func jobsDuration(c *ui.Context, d time.Duration) string {
	if d < 0 {
		d = 0
	}
	seconds := int(d.Seconds())
	minutes := seconds / 60
	hours := minutes / 60
	english := officialLanguageID(c.Locale()) == "en"
	switch {
	case hours > 0:
		if english {
			return fmt.Sprintf("%dh %dm", hours, minutes%60)
		}
		return fmt.Sprintf("%d小时%d分", hours, minutes%60)
	case minutes > 0:
		if english {
			return fmt.Sprintf("%dm %ds", minutes, seconds%60)
		}
		return fmt.Sprintf("%d分%d秒", minutes, seconds%60)
	}
	if english {
		return fmt.Sprintf("%ds", seconds)
	}
	return fmt.Sprintf("%d秒", seconds)
}

// elapsed is the job's duration: now for a running job, its own finished span
// otherwise.
func (job rightbarJob) elapsed(now time.Time) time.Duration {
	if job.rightbarJobRunning() || job.Ended.IsZero() {
		if job.Started.IsZero() {
			return 0
		}
		return now.Sub(job.Started)
	}
	return job.Ended.Sub(job.Started)
}

func jobsOutputNeedsRefresh(job rightbarJob, snap *jobsOutputSnapshot, now time.Time) bool {
	if snap == nil || snap.loading {
		return snap == nil
	}
	if !snap.loaded || snap.status != job.Status {
		return true
	}
	return job.rightbarJobRunning() && now.Sub(snap.fetched) >= jobsRefreshInterval
}

// ensureOutput starts the bounded `job/follow` snapshot for one observable row
// the first time its panel opens. The official panel keeps a live observation
// stream open while the row is expanded; the bridge's line protocol cannot hold
// one, so the panel reads the retained output once and reports any truncation.
func (state *jobsPanelState) ensureOutput(a *desktop, job rightbarJob) {
	if !job.rightbarJobRunning() && job.OutputTotal == 0 {
		return
	}
	if !jobsOutputNeedsRefresh(job, state.output[job.ID], time.Now()) {
		return
	}
	client, sessionID := a.client, a.sessionID
	if client == nil || sessionID == "" {
		return
	}
	root := a.rightbarWindowRoot()
	key := state.key
	snap := &jobsOutputSnapshot{loading: true, status: job.Status}
	state.output[job.ID] = snap
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 12*time.Second)
		defer cancel()
		output, err := client.JobOutput(ctx, sessionID, job.ID)
		a.onRuntimeUI(func() {
			if !jobsOwnerCurrent(root, key, client, state) {
				return
			}
			snap.loading = false
			snap.loaded = true
			snap.fetched = time.Now()
			if err != nil {
				snap.err = err.Error()
			} else {
				snap.text = output.Text
				snap.gap = output.Gap
				snap.truncated = output.Truncated
				snap.err = output.Error
			}
			if root.window != nil {
				root.window.Invalidate()
			}
		})
	}()
}

// stopBackgroundJob sends the official `job/kill` for one armed row. Success is
// only the registry's admission; the next roster read shows the row's real
// state, exactly as the official client waits for the control frame.
func (a *desktop) stopBackgroundJob(job rightbarJob, failure string) {
	client, sessionID := a.client, a.sessionID
	if client == nil || sessionID == "" {
		return
	}
	root := a.rightbarWindowRoot()
	state := jobsPanelFor(a)
	key := state.key
	if state.killPending != "" {
		return
	}
	state.killPending = job.ID
	state.killArmed = ""
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		_, err := client.KillJob(ctx, sessionID, job.ID)
		a.onRuntimeUI(func() {
			if !jobsOwnerCurrent(root, key, client, state) {
				return
			}
			state.killPending = ""
			if err != nil {
				a.notice = fmt.Sprintf("%s %v", failure, err)
			}
			// Re-read rather than patching the row: the roster frame is the
			// authoritative lifecycle (JobsSection.tsx:411-428).
			state.fetched = time.Time{}
			if root.window != nil {
				root.window.Invalidate()
			}
		})
	}()
}

// jobsOutputPanel is the expanded output panel: the command repeated in full,
// then the retained output lines in a fixed-height scrollport (README.zh.md:42).
func jobsOutputPanel(a *desktop, c *ui.Context, job rightbarJob, state *jobsPanelState) {
	fonts := a.chatFonts()
	snap := state.output[job.ID]
	ui.Column(c).FillWidth().Margin(0, 0, 6, 0).Radius(sessionPanelRowRadius).
		Background(ui.Hex(sessionPanelLayer1(c.Theme().Dark))).Border(0.5, c.Theme().Border).
		Padding(8).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			appText(c, job.Command).Font(fonts.codeFamily).FontSize(fonts.codeSize).
				FixedLineHeight(18).Grow(1).MinWidth(0).Wrap().TextColor(c.Theme().TextMuted)
			a.shelfJobOutput(c, job, snap)
		})
		if snap != nil && snap.gap {
			appText(c, officialText(c, "……较早的输出已丢弃……")).FontSize(12).FixedLineHeight(17).
				TextColor(c.Theme().TextMuted)
		}
		if snap != nil && snap.truncated {
			appText(c, officialText(c, "……更早的输出未包含在本次快照中……")).FontSize(12).FixedLineHeight(17).
				TextColor(c.Theme().TextMuted)
		}
		if snap != nil && snap.err != "" {
			appText(c, "实时输出流中断："+snap.err).FontSize(12).FixedLineHeight(17).
				TextColor(c.Theme().Danger).Wrap()
		}
		var output ui.ScrollState
		ui.Scroll(c).FillWidth().Height(160).TrackScroll(&output).Children(func() {
			text := officialText(c, "（无输出）")
			switch {
			case snap != nil && snap.loading:
				text = rightbarCopy(c, "正在读取输出…", "Reading output…")
			case snap != nil && snap.text != "":
				text = snap.text
			case snap != nil && snap.err != "":
				text = rightbarCopy(c, "（输出不可用）", "(output unavailable)")
			}
			appText(c, text).Font(fonts.codeFamily).FontSize(fonts.codeSize).
				FillWidth().Padding(8).LineHeight(1.5).Wrap()
		})
	})
}

// init registers the section at the official order 300 with its official title
// (ui-session-panel/README.zh.md:53, ui-jobs/README.zh.md:28) and plugs the
// runtime-backed roster into the one seam the section reads.
func init() {
	rightbarJobSource = jobsFromRuntime
	registerSessionPanelSection(sessionPanelSection{
		ID:      "background-jobs",
		Label:   "后台任务",
		Order:   300,
		Owner:   "@deepseek-ai/dsh-client-ui-jobs",
		Visible: jobsVisible,
		Render:  jobsSection,
	})
}
