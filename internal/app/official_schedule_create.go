package app

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dsh-mygo/internal/core/workspace"
	"github.com/egoist/mygo/ui"
)

func (a *desktop) scheduleCanStartManual() bool {
	s := &a.schedule
	return !s.Saving && !s.Deleting && !s.CreateOpen && s.ConfirmID == "" &&
		s.Status == "ready" && s.ProjectPath == a.project.Path && (s.call != nil || a.client != nil)
}

func (a *desktop) scheduleCreateProjects() []workspace.Project {
	if len(a.projects) == 0 && a.project.Path != "" {
		return []workspace.Project{a.project}
	}
	return a.projects
}

// Match newTaskDraft and projectChoices. A new_once destination reserves an ID
// on the Host; opening the form must not create or select a conversation.
func (a *desktop) scheduleStartManual() {
	if !a.scheduleCanStartManual() {
		return
	}
	s := &a.schedule
	zone := scheduleHostZone()
	location, err := time.LoadLocation(zone)
	if err != nil {
		zone, location = "UTC", time.UTC
	}
	start := time.Now().In(location).Add(time.Hour).Truncate(time.Minute)
	f := scheduleForm{TargetKind: "new_once", Kind: "at", Date: start.Format("2006-01-02"),
		Time: scheduleClock(start), TimeZone: zone, EverySeconds: "60", Weekdays: strconv.Itoa((int(start.Weekday())+6)%7 + 1)}
	for _, project := range a.scheduleCreateProjects() {
		if project.Name == "default-workspace" || project.Name == "默认工作区" {
			f.CWD = project.Path
			break
		}
		if f.CWD == "" {
			f.CWD = project.Path
		}
	}
	s.Create, s.CreateOpen, s.CreateError = f, true, ""
	s.CreateScroll = ui.ScrollState{}
	s.LimitRevision++
	s.CreateLimit, s.LimitLoading = 0, false
}

func (a *desktop) scheduleCreateTarget() (map[string]any, error) {
	s := &a.schedule
	f := s.Create
	switch f.TargetKind {
	case "":
		// The older direct creation path explicitly used the open Session.
		// Never fall back to it for a manual draft with a missing destination.
		if !s.CreateOpen && a.sessionID != "" && !a.archivedSessions[a.sessionID] {
			return map[string]any{"kind": "session", "sessionId": a.sessionID}, nil
		}
	case "new_once", "new":
		if !s.CreateOpen {
			break
		}
		if f.TargetKind == "new" && (s.LimitLoading || s.CreateLimit <= 0) {
			return nil, fmt.Errorf("请先加载运行间隔限制")
		}
		projects := a.scheduleCreateProjects()
		create := map[string]any{}
		for _, p := range projects {
			if p.Path == f.CWD && p.Path != "" {
				create["cwd"] = p.Path
				break
			}
		}
		if len(create) == 0 && (f.CWD != "" || len(projects) != 0) {
			return nil, fmt.Errorf("请重新选择关联工作区")
		}
		return map[string]any{"kind": f.TargetKind, "create": create}, nil
	}
	return nil, fmt.Errorf("请选择执行位置")
}

func (a *desktop) scheduleLoadDeliveryLimit() {
	s := &a.schedule
	if !s.CreateOpen || s.Create.TargetKind != "new" || s.LimitLoading || s.Saving {
		return
	}
	s.LimitRevision++
	revision, project, path := s.LimitRevision, s.ProjectRevision, s.ProjectPath
	s.LimitLoading, s.CreateLimit, s.CreateError = true, 0, ""
	a.scheduleCall("schedule", "deliveryLimits", nil, func(raw json.RawMessage, err error) {
		if revision != s.LimitRevision || project != s.ProjectRevision || path != a.project.Path ||
			path != s.ProjectPath || !s.CreateOpen || s.Create.TargetKind != "new" {
			return
		}
		s.LimitLoading = false
		var result struct {
			Seconds int `json:"newSessionIntervalSeconds"`
		}
		if scheduleRawError(raw, err) == nil && json.Unmarshal(raw, &result) == nil && result.Seconds > 0 {
			s.CreateLimit = result.Seconds
		}
	})
}

func (a *desktop) scheduleChooseTarget(kind string) {
	s := &a.schedule
	if s.Saving || !s.CreateOpen || kind == s.Create.TargetKind || (kind != "new" && kind != "new_once") {
		return
	}
	s.LimitRevision++
	s.Create.TargetKind, s.CreateError, s.CreateLimit, s.LimitLoading = kind, "", 0, false
	if kind == "new" {
		a.scheduleLoadDeliveryLimit()
	}
}

func (a *desktop) scheduleCreateDestinations(c *ui.Context) {
	s := &a.schedule
	selector := func(key, label, value string, disabled bool, menu func(*ui.Menu)) {
		scheduleRuleRow(c, label, false, func() {
			button := ui.ButtonBase(c.Key(key)).Row().Height(32).MinWidth(0).MaxWidth(220).Padding(0, 10).Gap(6).Radius(16).
				AlignItems(ui.Center).Border(.5, c.Theme().Border).Background(c.Theme().Background).
				Label(officialText(c, label) + ": " + value).Tooltip(value).Cursor(ui.CursorPointer).Disabled(s.Saving || disabled)
			button.Children(func() {
				appText(c, value).FontSize(13).MinWidth(0).SingleLine().TextAlign(ui.End)
				glyph(c, "chevron-down-outline-regular", 12).Shrink(0)
			})
			button.Menu(menu)
		})
	}
	reuse := localizedText(c, "新建会话并复用", "Create a session and reuse it")
	each := localizedText(c, "每次新建会话", "New session for every run")
	label := reuse
	if s.Create.TargetKind == "new" {
		label = each
	}
	selector("schedule-target", "执行位置", label, false, func(m *ui.Menu) {
		for _, item := range []struct{ id, title string }{{"new_once", reuse}, {"new", each}} {
			if m.Item(item.title).ID(item.id).Radio(s.Create.TargetKind == item.id).Chosen() {
				a.scheduleChooseTarget(item.id)
			}
		}
	})
	projects := a.scheduleCreateProjects()
	name := func(p workspace.Project) string {
		if p.Name == "default-workspace" || p.Name == "默认工作区" {
			return officialText(c, "默认工作区")
		}
		if strings.TrimSpace(p.Name) == "" {
			return p.Path
		}
		return p.Name
	}
	title := s.Create.CWD
	if title == "" {
		title = localizedText(c, "未分组", "Ungrouped")
	}
	for _, p := range projects {
		if p.Path == s.Create.CWD {
			title = name(p)
			break
		}
	}
	selector("schedule-workspace", "关联工作区", title, len(projects) == 0, func(m *ui.Menu) {
		for _, p := range projects {
			if m.Item(name(p)).ID(p.Path).Radio(s.Create.CWD == p.Path).Disabled(p.Path == "" || s.Saving).Chosen() {
				s.Create.CWD, s.CreateError = p.Path, ""
			}
		}
	})
}

func (a *desktop) scheduleDeliveryLimitView(c *ui.Context) {
	s := &a.schedule
	if s.Create.TargetKind != "new" {
		return
	}
	switch {
	case s.LimitLoading:
		small(c, localizedText(c, "正在加载运行间隔限制", "Loading the run interval limit"))
	case s.CreateLimit <= 0:
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			small(c, localizedText(c, "无法加载运行间隔限制，请重试", "Could not load the run interval limit.")).TextColor(c.Theme().Danger).Grow(1).MinWidth(0)
			if ui.Button(c, officialText(c, "重试")).Height(28).Clicked() {
				a.scheduleLoadDeliveryLimit()
			}
		})
	default:
		small(c, fmt.Sprintf(localizedText(c, "每次新建会话的运行间隔至少为 %d 秒", "Minimum run interval for new sessions: %d seconds"), s.CreateLimit))
	}
}
