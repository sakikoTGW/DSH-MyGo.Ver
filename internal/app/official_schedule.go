package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/egoist/mygo/ui"
)

// scheduleEmptyArtwork is ScheduleEmptyIllustration.tsx's 170x170 decorative
// document-and-clock drawing (ui-schedule), with the dark theme's
// --dsw-alias-illustration-* token values baked in: background 850, backing 750,
// surface 700, detail 600, inset/shadow 750.
var scheduleEmptyArtwork = mustReadArtwork("schedule/schedule-empty.svg")

var scheduleEmptyIllustration = func() *ui.SVG {
	svg, err := ui.ParseSVG(scheduleEmptyArtwork)
	if err != nil {
		panic(fmt.Errorf("parse schedule empty illustration: %w", err))
	}
	return svg
}()

// scheduleState mirrors the retained state of the official schedule manager.
// Tasks belong to the project Host; a delivery target is presentation data,
// not the runtime or Session binding used to manage the task.
type scheduleState struct {
	Status          string
	Error           string
	Notice          string
	Query           string
	Filter          string
	SelectedID      string
	DetailTab       string
	Catalog         []scheduleCatalogEntry
	Detail          *scheduleRecord
	DetailStatus    string
	DetailLoading   bool
	Loading         bool
	Revision        uint64
	DetailRevision  uint64
	HistoryRevision uint64
	Scroll          ui.ScrollState

	CreateOpen    bool
	Create        scheduleForm
	CreateError   string
	CreateScroll  ui.ScrollState
	CreateLimit   int
	LimitLoading  bool
	LimitRevision uint64
	Form          scheduleForm
	Dirty         bool
	Saving        bool
	Deleting      bool
	ConfirmID     string

	History          []scheduleDelivery
	HistoryLoading   bool
	HistoryLoaded    bool
	HistoryError     string
	HistoryBefore    string
	HistoryMore      bool
	HistoryPruned    bool
	HistoryRetention scheduleRetention
	ProjectPath      string
	ProjectRevision  uint64

	call func(string, string, []any, func(json.RawMessage, error))
}

type scheduleCatalogEntry struct {
	scheduleRecord
	SessionID    string                   `json:"sessionId,omitempty"`
	Status       string                   `json:"status"`
	LastDelivery *scheduleDeliveryReceipt `json:"lastDelivery,omitempty"`
}

type scheduleTarget struct {
	Kind      string                     `json:"kind"`
	SessionID string                     `json:"sessionId,omitempty"`
	Create    *scheduleSessionCreateSpec `json:"create,omitempty"`
}

type scheduleSessionCreateSpec struct {
	CWD         string `json:"cwd,omitempty"`
	AgentPreset string `json:"agentPreset,omitempty"`
}

type scheduleRecord struct {
	ID           string         `json:"id"`
	Kind         string         `json:"kind"`
	Title        string         `json:"title"`
	Prompt       string         `json:"prompt"`
	AfterSeconds int            `json:"afterSeconds,omitempty"`
	EverySeconds int            `json:"everySeconds,omitempty"`
	Time         string         `json:"time,omitempty"`
	TimeZone     string         `json:"timeZone,omitempty"`
	Weekdays     []int          `json:"weekdays,omitempty"`
	Expression   string         `json:"expression,omitempty"`
	RRule        string         `json:"rrule,omitempty"`
	ScheduledAt  string         `json:"scheduledAt"`
	Target       scheduleTarget `json:"target"`
	UpdatedAt    string         `json:"updatedAt,omitempty"`
}

type scheduleDeliveryReceipt struct {
	ScheduledAt     string `json:"scheduledAt"`
	DeliveredAt     string `json:"deliveredAt"`
	MessageID       string `json:"messageId"`
	TargetSessionID string `json:"targetSessionId"`
}

type scheduleDelivery struct {
	scheduleDeliveryReceipt
	Prompt string `json:"prompt,omitempty"`
}

type scheduleRetention struct {
	Days    int `json:"days"`
	Records int `json:"records"`
}

type scheduleHistoryResult struct {
	ID                        string             `json:"id"`
	Records                   []scheduleDelivery `json:"records"`
	NextBefore                string             `json:"nextBefore"`
	EarlierRecordsUnavailable bool               `json:"earlierRecordsUnavailable"`
	EarlierRecordsPruned      bool               `json:"earlierRecordsPruned"`
	Retention                 scheduleRetention  `json:"retention"`
	Code                      string             `json:"code"`
}

type scheduleForm struct {
	ID            string
	SessionID     string
	TargetKind    string
	CWD           string
	Title         string
	Prompt        string
	Kind          string
	Date          string
	Time          string
	TimeZone      string
	EverySeconds  string
	Weekdays      string
	Expression    string
	OriginalKind  string
	OriginalDate  string
	OriginalTime  string
	OriginalZone  string
	OriginalEvery string
	OriginalDays  string
	OriginalCron  string
	UpdatedAt     string
}

func (a *desktop) scheduleCall(service, method string, args []any, done func(json.RawMessage, error)) {
	if a.schedule.call != nil {
		a.schedule.call(service, method, args, done)
		return
	}
	a.adminCall(service, method, args, done)
}

func (a *desktop) scheduleEnsureProject() {
	s := &a.schedule
	projectPath := a.project.Path
	if s.ProjectPath == projectPath {
		return
	}
	call := s.call
	revision := s.Revision + 1
	projectRevision := s.ProjectRevision + 1
	*s = scheduleState{ProjectPath: projectPath, ProjectRevision: projectRevision, Filter: "active", DetailTab: "rule", Revision: revision, call: call}
}

func (a *desktop) scheduleView(c *ui.Context) {
	a.scheduleEnsureProject()
	s := &a.schedule
	if s.Status == "" {
		s.Status = "loading"
		s.Loading = true
		s.Revision++
		a.scheduleLoadCatalog(s.Revision)
	}
	if s.Filter == "" {
		s.Filter = "active"
	}
	if s.DetailTab == "" {
		s.DetailTab = "rule"
	}

	viewportWidth := c.Root().Bounds().W
	if s.SelectedID != "" && viewportWidth <= 760 {
		a.scheduleDetailPane(c)
	} else {
		ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				a.scheduleListPane(c)
			})
			if s.SelectedID != "" {
				a.scheduleDetailPane(c)
			}
		})
	}
	if s.ConfirmID != "" {
		a.scheduleDeleteDialog(c)
	} else if s.CreateOpen {
		a.scheduleCreateDialog(c.Key("schedule-create"))
	}
}

func (a *desktop) scheduleLoadCatalog(revision uint64) {
	projectPath := a.project.Path
	projectRevision := a.schedule.ProjectRevision
	a.scheduleCall("schedule", "catalog", nil, func(raw json.RawMessage, err error) {
		s := &a.schedule
		if revision != s.Revision || projectRevision != s.ProjectRevision || projectPath != a.project.Path || projectPath != s.ProjectPath {
			return
		}
		s.Loading = false
		if err != nil {
			s.Status = "error"
			s.Error = err.Error()
			return
		}
		var rows []scheduleCatalogEntry
		if err = scheduleDecodeArray(raw, &rows); err != nil {
			s.Status = "error"
			s.Error = err.Error()
			return
		}
		s.Catalog = rows
		s.Status = "ready"
		if !s.Dirty && !s.Saving && s.ConfirmID == "" {
			s.Error = ""
		}
		if s.SelectedID != "" {
			if row := s.catalogRow(s.SelectedID); row != nil {
				// A background catalog refresh must not move an unsaved form's
				// optimistic revision to a version the user has not edited.
				if !s.Dirty && !s.Saving && !s.DetailLoading && s.ConfirmID != s.SelectedID {
					s.Detail = &row.scheduleRecord
					s.DetailStatus = row.Status
					s.Form = scheduleFormFromRecord(row.scheduleRecord, scheduleEntrySessionID(*row))
				}
			} else {
				s.SelectedID = ""
				s.Detail = nil
				s.DetailLoading = false
				s.DetailRevision++
			}
		}
	})
}

func scheduleDecodeArray(raw json.RawMessage, out any) error {
	if len(raw) == 0 {
		return fmt.Errorf("Host 未返回任务数据")
	}
	if err := json.Unmarshal(raw, out); err == nil {
		return nil
	}
	var wrapper struct {
		Items   json.RawMessage `json:"items"`
		Records json.RawMessage `json:"records"`
		Value   json.RawMessage `json:"value"`
		Result  json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return fmt.Errorf("任务数据格式错误：%w", err)
	}
	for _, candidate := range []json.RawMessage{wrapper.Items, wrapper.Records, wrapper.Value, wrapper.Result} {
		if len(candidate) > 0 {
			if err := json.Unmarshal(candidate, out); err == nil {
				return nil
			}
		}
	}
	return fmt.Errorf("任务数据格式错误")
}

func scheduleRawError(raw json.RawMessage, err error) error {
	if err != nil {
		return err
	}
	var failure struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(raw, &failure) == nil && (failure.Code != "" || failure.Message != "" || failure.Error != "") {
		message := failure.Message
		if message == "" {
			message = failure.Error
		}
		if message == "" {
			switch failure.Code {
			case "schedule_conflict":
				message = "任务已在其他地方更新，请重新打开详情后再试"
			case "schedule_not_found":
				message = "任务已不可用"
			case "delivery_cursor_not_found":
				message = "任务运行记录已变化，请重新加载"
			default:
				message = failure.Code
			}
		}
		return fmt.Errorf("%s", message)
	}
	return nil
}

func (s *scheduleState) catalogRow(id string) *scheduleCatalogEntry {
	for i := range s.Catalog {
		if s.Catalog[i].ID == id {
			return &s.Catalog[i]
		}
	}
	return nil
}

func (a *desktop) scheduleStartNewConversation(c *ui.Context) {
	if a.opening {
		return
	}
	if a.client == nil || a.project.Path == "" {
		if a.sessionID != "" {
			a.schedule.Notice = officialText(c, "请先打开工作区，等待 DSH 连接完成")
			return
		}
		a.showConversationPage()
	}
	a.createComposerSessionDraft(localizedText(c, "请根据需求创建一个自动化任务。", "Please create an automation task based on the requirements."))
}

func (a *desktop) scheduleListPane(c *ui.Context) {
	s := &a.schedule
	viewportWidth, _ := c.Size()
	pad := max(float32(24), min(float32(48), viewportWidth*.04))
	ui.Scroll(c).TrackScroll(&s.Scroll).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(1056).AlignSelf(ui.Center).Padding(28, pad, 48, pad).Children(func() {
			// TaskManagerPage.module.css .pageHeading: 28px top inset, 24px below.
			ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Margin(0, 0, 24, 0).Children(func() {
				appText(c, officialText(c, "自动化任务")).FontSize(20).FontWeight(500).FixedLineHeight(28).Grow(1).MinWidth(0)
				a.scheduleNewSplitButton(c)
			})
			if s.Notice != "" {
				appText(c, s.Notice).FontSize(13).TextColor(c.Theme().Warning).FillWidth().Margin(0, 0, 14, 0)
			}
			// .filterTab: a 28px 14px-radius chip with no border; the selected chip
			// takes interactive-bg-hover and the primary ink (.filters margin 14px).
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Margin(0, 0, 14, 0).Children(func() {
				for _, filter := range []struct{ id, label string }{{"active", "已开启"}, {"paused", "已暂停"}, {"ended", "已结束"}, {"all", "全部"}} {
					button := ui.ButtonBase(c).Row().Height(28).Padding(0, 10).Radius(14).Border(0, ui.Color{}).
						Center().Label(filter.label).Cursor(ui.CursorPointer)
					if s.Filter == filter.id {
						button.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
					} else {
						button.TextColor(c.Theme().TextMuted)
					}
					if button.Hovered() && s.Filter != filter.id {
						button.Background(c.Theme().SurfaceHover)
					}
					button.Children(func() { appText(c, filter.label).FontSize(14).FixedLineHeight(22) })
					if button.Clicked() {
						s.Filter = filter.id
					}
				}
			})
			// .searchField: the 36px box owns the 0.5px hairline and the 10px
			// inset, with the search atom's 14px magnifier leading the input.
			ui.Row(c).FillWidth().Height(36).Padding(0, 10).Gap(6).Radius(12).
				Border(.5, ui.RGBA(255, 255, 255, 41.0/255.0)).AlignItems(ui.Center).
				Margin(0, 0, 16, 0).Children(func() {
				glyph(c, "search-outline-regular", 14).TextColor(c.Theme().TextMuted)
				ui.TextInputBase(c, &s.Query).Label(officialText(c, "搜索任务")).Placeholder(officialText(c, "搜索自动化任务")).
					Grow(1).MinWidth(0).Height(34).Padding(0).BorderWidth(0).Background(ui.Transparent).FontSize(14)
			})
			if s.Status == "loading" && len(s.Catalog) == 0 {
				ui.Column(c).FillWidth().MinHeight(180).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					small(c, officialText(c, "正在加载任务…"))
				})
				return
			}
			if s.Status == "error" && len(s.Catalog) == 0 {
				ui.Column(c).FillWidth().MinHeight(180).AlignItems(ui.Center).Justify(ui.Center).Gap(10).Children(func() {
					appText(c, officialText(c, "无法加载任务")).FontSize(14).TextColor(c.Theme().Danger)
					small(c, s.Error).FillWidth().TextAlign(ui.Center)
					if ui.Button(c, officialText(c, "重试")).Height(30).Clicked() {
						s.Revision++
						s.Status = "loading"
						a.scheduleLoadCatalog(s.Revision)
					}
				})
				return
			}
			rows := s.filteredRows()
			if len(rows) == 0 {
				// .empty: 48px/20px padding, the 110px illustration 12px above the
				// tertiary line, and the action 16px below it.
				ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(48, 20).Children(func() {
					ui.Image(c, scheduleEmptyIllustration).Width(110).Height(110).Fit(ui.Contain).Margin(0, 0, 12, 0)
					message := "还没有自动化任务"
					if strings.TrimSpace(s.Query) != "" {
						message = "没有匹配的自动化任务"
					} else {
						switch s.Filter {
						case "active":
							message = "没有已开启的自动化任务"
						case "paused":
							message = "没有已暂停的自动化任务"
						case "ended":
							message = "没有已结束的自动化任务"
						}
					}
					appText(c, message).FontSize(14).FixedLineHeight(22).TextColor(c.Theme().TextMuted).TextAlign(ui.Center)
					if strings.TrimSpace(s.Query) == "" {
						ui.Row(c).Margin(16, 0, 0, 0).Children(func() {
							if ui.Button(c, officialText(c, "新建自动化任务")).Height(32).Disabled(a.opening).Clicked() {
								a.scheduleStartNewConversation(c)
							}
						})
					}
				})
				return
			}
			for _, row := range rows {
				a.scheduleRow(c, row)
			}
		})
	})
}

func (s *scheduleState) filteredRows() []scheduleCatalogEntry {
	q := strings.ToLower(strings.TrimSpace(s.Query))
	rows := make([]scheduleCatalogEntry, 0, len(s.Catalog))
	for _, row := range s.Catalog {
		status := row.Status
		if status == "inactive" {
			status = "ended"
		}
		switch s.Filter {
		case "active", "paused", "ended":
			if status != s.Filter {
				continue
			}
		}
		if q != "" {
			hay := strings.ToLower(row.Title + "\n" + row.Prompt + "\n" + scheduleEntrySessionID(row))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// scheduleNewSplitButton mirrors the official split control: one capsule whose
// primary face starts a conversation. Only the caret offers manual creation.
func (a *desktop) scheduleNewSplitButton(c *ui.Context) {
	ui.Row(c).Gap(0).Shrink(0).Children(func() {
		primary := ui.ButtonBase(c).Row().Height(32).Padding(0, 12).Gap(6).Radius(16, 0, 0, 16).
			AlignItems(ui.Center).Label(officialText(c, "新建")).Background(c.Theme().Text).TextColor(c.Theme().Background).Cursor(ui.CursorPointer).Disabled(a.opening)
		primary.Children(func() {
			glyph(c, "plus-outline-regular", 12).TextColor(c.Theme().Background)
			appText(c, officialText(c, "新建")).FontSize(13).TextColor(c.Theme().Background)
		})
		if primary.Clicked() {
			a.scheduleStartNewConversation(c)
		}
		caret := ui.ButtonBase(c.Key("schedule-new-menu")).Center().Width(32).Height(32).Radius(0, 16, 16, 0).
			BorderWidth(.5, 0, .5, 0).BorderColor(ui.RGBA(15, 17, 21, 76.0/255.0)).
			Background(c.Theme().Text).TextColor(c.Theme().Background).Label(officialText(c, "新建选项")).Cursor(ui.CursorPointer)
		caret.Children(func() { glyph(c, "chevron-down-outline-regular", 12).TextColor(c.Theme().Background) })
		caret.Menu(func(m *ui.Menu) {
			if m.Item(localizedText(c, "在会话中创建", "Create in a session")).ID("schedule/new").Disabled(a.opening).Chosen() {
				a.scheduleStartNewConversation(c)
			}
			if m.Item(localizedText(c, "手动创建", "Create manually")).ID("schedule/manual").Disabled(!a.scheduleCanStartManual()).Chosen() {
				a.scheduleStartManual()
			}
		})
	})
}

func (a *desktop) scheduleRow(c *ui.Context, row scheduleCatalogEntry) {
	s := &a.schedule
	selected := s.SelectedID == row.ID
	button := ui.ButtonBase(c).Column().FillWidth().Padding(12, 14).Gap(5).Radius(10).
		AlignItems(ui.Stretch).Label("打开任务详情：" + row.Title).Cursor(ui.CursorPointer)
	if selected {
		button.Background(c.Theme().SurfacePressed)
	} else if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			glyph(c, "clock-outline-regular", 16)
			appText(c, row.Title).FontSize(14).FontWeight(500).SingleLine().Grow(1).MinWidth(0)
		})
		next := "下次计划时间：" + scheduleShortDate(row.ScheduledAt) + " (" + scheduleRelativeShort(row.ScheduledAt) + ")"
		small(c, scheduleFrequency(row.scheduleRecord)+" · "+next).SingleLine().FillWidth()
	})
	if button.Clicked() {
		a.scheduleSelect(row)
	}
}

func scheduleStatusColor(c *ui.Context, status string) ui.Color {
	if status == "active" {
		return c.Theme().Accent
	}
	return c.Theme().TextMuted
}

func scheduleFormFromRecord(r scheduleRecord, sessionID string) scheduleForm {
	f := scheduleForm{ID: r.ID, SessionID: sessionID, UpdatedAt: r.UpdatedAt, Title: r.Title, Prompt: r.Prompt, Kind: r.Kind, Time: r.Time, TimeZone: r.TimeZone, Expression: r.Expression}
	if r.EverySeconds > 0 {
		f.EverySeconds = strconv.Itoa(r.EverySeconds)
	}
	if len(r.Weekdays) > 0 {
		parts := make([]string, len(r.Weekdays))
		for i, day := range r.Weekdays {
			parts[i] = strconv.Itoa(day)
		}
		f.Weekdays = strings.Join(parts, ",")
	}
	if r.Kind == "at" || r.Kind == "after" {
		f.Kind = "at"
		f.TimeZone = "UTC"
		if t, err := time.Parse(time.RFC3339Nano, r.ScheduledAt); err == nil {
			t = t.UTC()
			f.Date = t.Format("2006-01-02")
			f.Time = scheduleClock(t)
		}
	}
	f.OriginalKind = f.Kind
	f.OriginalDate = f.Date
	f.OriginalTime = f.Time
	f.OriginalZone = f.TimeZone
	f.OriginalEvery = f.EverySeconds
	f.OriginalDays = f.Weekdays
	f.OriginalCron = f.Expression
	return f
}

func scheduleDeviceZone() string {
	zone := time.Local.String()
	if zone != "" && zone != "Local" {
		if _, err := time.LoadLocation(zone); err == nil {
			return zone
		}
	}
	return "Asia/Shanghai"
}

func scheduleClock(t time.Time) string {
	if t.Nanosecond() != 0 {
		return t.Format("15:04:05.999")
	}
	return t.Format("15:04:05")
}

func (a *desktop) scheduleDetailPane(c *ui.Context) {
	s := &a.schedule
	row := s.catalogRow(s.SelectedID)
	if row == nil && s.Detail == nil {
		return
	}
	record := s.Detail
	if record == nil {
		record = &row.scheduleRecord
	}
	status := s.DetailStatus
	if status == "" && row != nil {
		status = row.Status
	}
	viewportWidth := c.Root().Bounds().W
	workspaceWidth := max(float32(0), viewportWidth-a.sidebarWidth(c))
	width := min(float32(720), workspaceWidth*.47)
	if viewportWidth <= 760 {
		width = workspaceWidth
	}
	ui.Column(c).Width(width).Shrink(0).AlignItems(ui.Stretch).BorderWidth(0, 0, 0, .5).BorderColor(c.Theme().Border).Children(func() {
		ui.Row(c).FillWidth().Height(44).Shrink(0).Gap(20).Padding(0, 24).AlignItems(ui.Center).BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
			for _, tab := range []struct{ id, label string }{{"rule", "规则"}, {"records", "任务运行记录"}} {
				active := s.DetailTab == tab.id
				button := ui.ButtonBase(c.Key("schedule-detail-tab-"+tab.id)).Row().Height(44).Padding(0, 2).Radius(0).BorderWidth(0).Background(c.Theme().Background).TextColor(c.Theme().TextMuted).Label(tab.label).Cursor(ui.CursorPointer)
				button.Children(func() {
					appText(c, officialText(c, tab.label)).FontSize(13).FixedLineHeight(20)
				})
				if active {
					button.BorderWidth(0, 0, 2, 0).BorderColor(c.Theme().Accent).TextColor(c.Theme().Text)
				}
				if button.Clicked() {
					s.DetailTab = tab.id
					if tab.id == "records" && !s.HistoryLoaded {
						a.scheduleLoadHistory(record, "")
					}
				}
			}
			ui.Spacer(c)
			// The official detail header toggles a task's active state through
			// the same edit action (TaskDetail.tsx:286-292).
			if status == "active" {
				if ui.Button(c, officialText(c, "暂停任务")).Height(32).Disabled(s.Saving || s.Deleting || s.DetailLoading).Clicked() {
					a.scheduleSetActive(*record, false)
				}
			} else if status == "paused" {
				if ui.Button(c, officialText(c, "恢复任务")).Height(32).Disabled(s.Saving || s.Deleting || s.DetailLoading).Clicked() {
					a.scheduleSetActive(*record, true)
				}
			}
			iconButton(c, "question-outline-regular", officialText(c, "自动化任务说明"))
			more := iconButton(c, "ellipsis-outline-regular", officialText(c, "自动化任务操作"))
			more.Menu(func(m *ui.Menu) {
				if m.Item(officialText(c, "删除任务")).ID("schedule/delete").Disabled(s.Deleting || s.Saving || s.DetailLoading).Chosen() {
					s.ConfirmID = record.ID
				}
			})
			close := iconButton(c, "close-outline-regular", officialText(c, "关闭详情"))
			if close.Clicked() {
				s.SelectedID = ""
				s.Detail = nil
				s.DetailLoading = false
				s.DetailRevision++
			}
		})
		if s.DetailTab == "records" {
			a.scheduleHistoryView(c, record)
			return
		}
		a.scheduleRuleView(c, *record, status)
	})
}

func (a *desktop) scheduleRuleView(c *ui.Context, record scheduleRecord, status string) {
	s := &a.schedule
	editable := status == "active" && !s.DetailLoading && !s.Saving && !s.Deleting
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Padding(24, 24, 28).Children(func() {
		ui.Column(c).FillWidth().Gap(16).Children(func() {
			appText(c, record.Title).FontSize(20).FixedLineHeight(28).FontWeight(500).FillWidth()
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Margin(0, 0, 4).Children(func() {
				if status == "active" {
					appText(c, officialText(c, "下次运行")+" "+scheduleShortDate(record.ScheduledAt)+"（"+scheduleRelativeShort(record.ScheduledAt)+"）").FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).FillWidth()
				} else {
					appText(c, scheduleStatusLabel(status)).FontSize(13).FixedLineHeight(20).TextColor(scheduleStatusColor(c, status)).FillWidth()
				}
			})
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				small(c, officialText(c, "自动化任务名称"))
				if status == "active" {
					in := ui.TextInput(c, &s.Form.Title).Label(officialText(c, "自动化任务名称")).Placeholder(officialText(c, "请输入任务名称")).Height(36).FillWidth().Disabled(!editable)
					if in.Changed() {
						s.Dirty = true
						s.Error = ""
					}
				} else {
					appText(c, record.Title).FontSize(14).FillWidth().Padding(10, 0)
				}
			})
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				small(c, officialText(c, "自动化任务内容"))
				if status == "active" {
					in := ui.TextAreaBase(c, &s.Form.Prompt).FillWidth().MinHeight(112).MaxHeight(160).Padding(12).Radius(16).Border(.5, c.Theme().Border).Background(c.Theme().Background).Label(officialText(c, "自动化任务内容")).Placeholder(officialText(c, "请输入任务内容")).Disabled(!editable)
					if in.Changed() {
						s.Dirty = true
						s.Error = ""
					}
				} else {
					appText(c, record.Prompt).FontSize(14).LineHeight(1.5).FillWidth().Padding(12).Radius(16).Border(.5, c.Theme().Border).Selectable()
				}
			})
			ui.Column(c).FillWidth().Padding(0, 12).Radius(16).Border(.5, c.Theme().Border).Children(func() {
				scheduleInfoRow(c, "执行位置", scheduleTargetLabel(record.Target), false)
				scheduleInfoRow(c, "关联工作区", scheduleTargetWorkspaceLabel(a, record.Target), true)
			})
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				appText(c, officialText(c, "运行时间")).FontSize(13).TextColor(c.Theme().TextMuted)
				ui.Column(c).FillWidth().Padding(0, 12).Radius(16).Border(.5, c.Theme().Border).Children(func() {
					a.scheduleRuleEditor(c, &s.Form, editable)
				})
			})
		})
	})
	if sessionID := scheduleSessionID(a, record.ID); sessionID != "" {
		label := scheduleSessionLabel(a, sessionID)
		ui.Row(c).FillWidth().Shrink(0).Gap(12).AlignItems(ui.Center).Padding(14, 24).BorderWidth(.5, 0, 0, 0).BorderColor(c.Theme().Border).Children(func() {
			small(c, officialText(c, "关联会话"))
			ui.Spacer(c)
			if ui.ButtonBase(c.Key("schedule-linked-session")).Row().Height(28).MaxWidth(320).Padding(0, 10).Gap(4).Radius(8).Border(.5, c.Theme().Border).Background(ui.Transparent).TextColor(c.Theme().Text).Label(officialText(c, "关联会话：打开原会话") + ": " + label).Tooltip(label).Cursor(ui.CursorPointer).Disabled(sessionID == "").Children(func() {
				appText(c, label).FontSize(13).SingleLine().MinWidth(0).TextAlign(ui.End)
				glyph(c, "chevron-right-outline-regular", 12)
			}).Clicked() {
				path := a.scheduleSessionPath(sessionID, record.Target)
				switch {
				case a.archivedSessions[sessionID]:
					s.Error = "关联会话已归档，请先在侧栏取消归档。"
				case path != a.project.Path && s.Dirty:
					s.Error = "切换工作区前，请先保存或放弃任务修改。"
				default:
					a.navigateSessionTarget(path, sessionID, nil)
				}
			}
		})
	}
	ui.Row(c).FillWidth().Shrink(0).Gap(8).AlignItems(ui.Center).Padding(20, 24).BorderWidth(.5, 0, 0, 0).BorderColor(c.Theme().Border).Children(func() {
		if s.Error != "" {
			appText(c, s.Error).FontSize(12).TextColor(c.Theme().Danger).Grow(1)
		} else if s.Dirty {
			appText(c, officialText(c, "有未保存的修改")).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1)
		} else {
			ui.Spacer(c)
		}
		if ui.Button(c, officialText(c, "放弃")).Height(32).Disabled(!s.Dirty || !editable).Clicked() {
			if row := s.catalogRow(record.ID); row != nil {
				s.Detail = &row.scheduleRecord
				s.DetailStatus = row.Status
				s.Form = scheduleFormFromRecord(row.scheduleRecord, scheduleEntrySessionID(*row))
			} else {
				s.Form = scheduleFormFromRecord(record, scheduleSessionID(a, record.ID))
			}
			s.Dirty = false
			s.Error = ""
		}
		label := officialText(c, "保存修改")
		if s.Saving {
			label = officialText(c, "保存中…")
		}
		if ui.Button(c, label).Height(32).Disabled(!s.Dirty || !editable).Background(c.Theme().Accent).TextColor(c.Theme().Background).Clicked() {
			a.scheduleSave(record)
		}
	})
}

func scheduleSessionLabel(a *desktop, id string) string {
	if _, row, ok := a.knownSessionOwner(id); ok {
		return a.sessionDisplayTitle(id, row.Title)
	}
	return id
}

func scheduleRuleRow(c *ui.Context, label string, last bool, child func()) {
	row := ui.Row(c).FillWidth().Height(48).Gap(12).AlignItems(ui.Center)
	// The official rule card draws a divider between rows only.
	if !last {
		row.BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border)
	}
	row.Children(func() {
		appText(c, officialText(c, label)).FontSize(14).FixedLineHeight(22).TextColor(c.Theme().Text).Shrink(0)
		ui.Spacer(c)
		child()
	})
}

func (s *scheduleState) ruleChanged(f *scheduleForm) {
	if f == &s.Create {
		s.CreateError = ""
		return
	}
	s.Dirty, s.Error = true, ""
}

func (a *desktop) scheduleRuleEditor(c *ui.Context, f *scheduleForm, editable bool) {
	s := &a.schedule
	kinds := []struct{ id, label string }{{"at", "仅一次"}, {"every", "每 N 秒"}, {"daily", "每天"}, {"weekdays", "周一至周五"}, {"weekly", "每周"}, {"cron", "自定义"}}
	selectedID := f.Kind
	if selectedID == "weekly" && f.Weekdays == "1,2,3,4,5" {
		selectedID = "weekdays"
	}
	selected := kinds[0].label
	for _, kind := range kinds {
		if kind.id == selectedID {
			selected = kind.label
			break
		}
	}
	scheduleRuleRow(c, "重复", f.Kind == "every", func() {
		button := ui.ButtonBase(c.Key("schedule-repeat-selector")).Row().Height(32).MinWidth(148).Padding(0, 8).Gap(6).Radius(16).AlignItems(ui.Center).Border(.5, c.Theme().Border).Background(c.Theme().Background).TextColor(c.Theme().Text).Label(officialText(c, selected)).Tooltip(officialText(c, "重复")).Cursor(ui.CursorPointer).Disabled(!editable)
		button.Children(func() {
			appText(c, officialText(c, selected)).FontSize(13).SingleLine().Grow(1).TextAlign(ui.End)
			glyph(c, "chevron-down-outline-regular", 12)
		})
		button.Menu(func(m *ui.Menu) {
			for _, kind := range kinds {
				choice := kind
				if !m.Item(officialText(c, choice.label)).ID(choice.id).Radio(selectedID == choice.id).Disabled(!editable).Chosen() {
					continue
				}
				f.Kind = choice.id
				if choice.id == "weekdays" {
					f.Weekdays = "1,2,3,4,5"
				}
				s.ruleChanged(f)
			}
		})
	})
	input := func(label string, value *string, placeholder string) {
		field := ui.TextInput(c, value).Label(officialText(c, label)).Placeholder(placeholder).Width(180).Height(32).Padding(0, 8).Radius(16).Border(.5, c.Theme().Border).Background(c.Theme().Background).FontSize(14).TextAlign(ui.End).Disabled(!editable)
		if field.Changed() {
			s.ruleChanged(f)
		}
	}
	switch f.Kind {
	case "at":
		scheduleRuleRow(c, "日期", false, func() { input("日期", &f.Date, "YYYY-MM-DD") })
		scheduleRuleRow(c, "时间", false, func() { input("时间", &f.Time, "HH:MM:SS") })
		scheduleZoneRow(a, c, f, editable, true)
	case "every":
		scheduleRuleRow(c, "重复间隔", true, func() { input("重复间隔", &f.EverySeconds, "至少 60 秒") })
		small(c, officialText(c, "运行间隔至少 1 分钟")).Padding(8, 10)
	case "daily":
		scheduleRuleRow(c, "时间", false, func() { input("时间", &f.Time, "HH:MM:SS") })
		scheduleZoneRow(a, c, f, editable, true)
	case "weekly", "weekdays":
		scheduleRuleRow(c, "时间", false, func() { input("时间", &f.Time, "HH:MM:SS") })
		scheduleZoneRow(a, c, f, editable, false)
		scheduleWeekdayRow(a, c, f, editable, true)
	case "cron":
		scheduleRuleRow(c, "Cron 表达式", false, func() { input("Cron 表达式", &f.Expression, "0 9 * * 1-5") })
		scheduleZoneRow(a, c, f, editable, true)
	}
}

// scheduleZoneRow renders the official time-zone picker: the row shows the
// localized "UTC+08:00 · name" label and the menu offers the host zone, UTC,
// common zones, and the stored value (mirroring zoneChoices/zoneLabel).
func scheduleZoneRow(a *desktop, c *ui.Context, f *scheduleForm, editable, last bool) {
	s := &a.schedule
	scheduleRuleRow(c, "时区", last, func() {
		label := scheduleZoneName(f.TimeZone, time.Now())
		button := ui.ButtonBase(c.Key("schedule-zone-selector")).Row().Height(32).MinWidth(220).Padding(0, 10).Gap(6).Radius(16).
			AlignItems(ui.Center).Border(.5, c.Theme().Border).Background(c.Theme().Background).TextColor(c.Theme().Text).
			Label(officialText(c, "时区") + ": " + label).Cursor(ui.CursorPointer).Disabled(!editable)
		button.Children(func() {
			small(c, label).FontSize(13).SingleLine().Grow(1).TextAlign(ui.End)
			glyph(c, "chevron-down-outline-regular", 12)
		})
		button.Menu(func(m *ui.Menu) {
			now := time.Now()
			for _, zone := range scheduleZoneChoices(f.TimeZone, now) {
				choice := zone
				item := m.Item(scheduleZoneName(choice, now)).ID(choice).Radio(choice == f.TimeZone).Disabled(!editable)
				if item.Chosen() {
					f.TimeZone = choice
					s.ruleChanged(f)
				}
			}
		})
	})
}

// scheduleHostZone is a best-effort host zone: TZ when set, else the locale's
// canonical zone. The official client reads its host's IANA id directly; the
// native window has no such API yet.
func scheduleHostZone() string {
	if zone := strings.TrimSpace(os.Getenv("TZ")); zone != "" {
		if _, err := time.LoadLocation(zone); err == nil {
			return zone
		}
	}
	return "Asia/Shanghai"
}

var scheduleZoneNames = map[string]string{
	"Asia/Shanghai":       "中国标准时间",
	"Asia/Tokyo":          "日本标准时间",
	"Asia/Seoul":          "韩国标准时间",
	"Asia/Singapore":      "新加坡标准时间",
	"Asia/Hong_Kong":      "香港时间",
	"Asia/Taipei":         "台北标准时间",
	"UTC":                 "协调世界时",
	"Europe/London":       "英国时间",
	"Europe/Berlin":       "中欧时间",
	"Europe/Moscow":       "莫斯科时间",
	"America/New_York":    "美国东部时间",
	"America/Los_Angeles": "美国太平洋时间",
	"Australia/Sydney":    "澳大利亚东部时间",
}

func scheduleZoneLabel(zone string, at time.Time) string {
	location, err := time.LoadLocation(zone)
	if err != nil {
		return zone
	}
	_, offset := at.In(location).Zone()
	sign := "+"
	if offset < 0 {
		offset, sign = -offset, "-"
	}
	label := fmt.Sprintf("UTC%s%02d:%02d", sign, offset/3600, (offset%3600)/60)
	name := scheduleZoneNames[zone]
	if name == "" {
		name = zone
	}
	return label + " · " + name
}

func scheduleZoneName(zone string, at time.Time) string {
	name := scheduleZoneLabel(zone, at)
	if zone == scheduleHostZone() {
		name += "（系统）"
	}
	return name
}

func scheduleZoneChoices(stored string, at time.Time) []string {
	host := scheduleHostZone()
	zones := []string{host, "UTC", stored, "Asia/Tokyo", "Asia/Singapore", "Europe/London",
		"Europe/Berlin", "America/New_York", "America/Los_Angeles", "Australia/Sydney", "Asia/Dubai", "Asia/Kolkata"}
	seen := map[string]bool{}
	result := make([]string, 0, len(zones))
	for _, zone := range zones {
		if zone == "" || seen[zone] {
			continue
		}
		if _, err := time.LoadLocation(zone); err != nil {
			continue
		}
		seen[zone] = true
		result = append(result, zone)
	}
	return result
}

func scheduleInfoRow(c *ui.Context, label, value string, last bool) {
	row := ui.Row(c).FillWidth().Height(48).Gap(12).AlignItems(ui.Center)
	if !last {
		row.BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border)
	}
	row.Children(func() {
		appText(c, officialText(c, label)).FontSize(14).Grow(1).MinWidth(0)
		small(c, value).FontSize(14).SingleLine()
		glyph(c, "chevron-down-outline-regular", 12).TextColor(c.Theme().TextMuted)
	})
}

func scheduleWorkspaceLabel(a *desktop) string {
	if a.project.Name != "" {
		return a.project.Name
	}
	return "默认工作区"
}

func scheduleWeekdayRow(a *desktop, c *ui.Context, f *scheduleForm, editable, last bool) {
	s := &a.schedule
	weekdays := map[int]bool{}
	for _, part := range strings.Split(f.Weekdays, ",") {
		if value, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && value >= 1 && value <= 7 {
			weekdays[value] = true
		}
	}
	labels := []string{"一", "二", "三", "四", "五", "六", "日"}
	row := ui.Row(c).FillWidth().Height(48).Gap(8).AlignItems(ui.Center)
	if !last {
		row.BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border)
	}
	row.Children(func() {
		appText(c, officialText(c, "星期")).FontSize(14).FixedLineHeight(22).Shrink(0)
		ui.Spacer(c)
		for index, label := range labels {
			day := index + 1
			button := ui.Button(c, label).Size(28, 28).Padding(0).Radius(14).Label(officialText(c, "星期") + label).Disabled(!editable)
			if weekdays[day] {
				button.Background(c.Theme().Accent).TextColor(c.Theme().Background)
			}
			if button.Clicked() {
				if weekdays[day] {
					delete(weekdays, day)
				} else {
					weekdays[day] = true
				}
				values := make([]string, 0, len(weekdays))
				for value := 1; value <= 7; value++ {
					if weekdays[value] {
						values = append(values, strconv.Itoa(value))
					}
				}
				f.Weekdays = strings.Join(values, ",")
				s.ruleChanged(f)
			}
		}
	})
}

func scheduleTimingChanged(f scheduleForm) bool {
	if f.OriginalKind == "" {
		return true
	}
	if f.Date != f.OriginalDate || f.Time != f.OriginalTime || f.TimeZone != f.OriginalZone || f.EverySeconds != f.OriginalEvery || f.Expression != f.OriginalCron || scheduleDaysCanonical(f.Weekdays) != scheduleDaysCanonical(f.OriginalDays) {
		return true
	}
	if f.Kind == "weekdays" && f.OriginalKind == "weekly" && scheduleDaysCanonical(f.Weekdays) == "1,2,3,4,5" {
		return false
	}
	if f.Kind == "at" && (f.OriginalKind == "at" || f.OriginalKind == "after") {
		return false
	}
	return f.Kind != f.OriginalKind
}

func scheduleDaysCanonical(value string) string {
	days, err := scheduleWeekdays(value)
	if err != nil {
		return strings.TrimSpace(value)
	}
	parts := make([]string, len(days))
	for i, day := range days {
		parts[i] = strconv.Itoa(day)
	}
	return strings.Join(parts, ",")
}
func scheduleTimingChange(f scheduleForm) (map[string]any, error) {
	switch f.Kind {
	case "at":
		if strings.TrimSpace(f.Date) == "" || strings.TrimSpace(f.Time) == "" {
			return nil, fmt.Errorf("请输入有效的日期和时间")
		}
		return map[string]any{"kind": "at", "at": map[string]any{"date": strings.TrimSpace(f.Date), "time": strings.TrimSpace(f.Time), "time_zone": strings.TrimSpace(f.TimeZone)}}, nil
	case "every":
		seconds, err := strconv.Atoi(strings.TrimSpace(f.EverySeconds))
		if err != nil || seconds < 60 {
			return nil, fmt.Errorf("请输入至少 60 秒的间隔")
		}
		return map[string]any{"kind": "every", "every_seconds": seconds}, nil
	case "daily":
		if f.Time == "" || f.TimeZone == "" {
			return nil, fmt.Errorf("请输入有效的时间和 IANA 时区")
		}
		return map[string]any{"kind": "daily", "daily": map[string]any{"time": strings.TrimSpace(f.Time), "time_zone": strings.TrimSpace(f.TimeZone)}}, nil
	case "weekdays", "weekly":
		days, err := scheduleWeekdays(f.Weekdays)
		if err != nil {
			return nil, err
		}
		return map[string]any{"kind": "weekly", "weekly": map[string]any{"time": strings.TrimSpace(f.Time), "time_zone": strings.TrimSpace(f.TimeZone), "weekdays": days}}, nil
	case "cron":
		if len(strings.Fields(f.Expression)) != 5 {
			return nil, fmt.Errorf("请输入 5 字段的 cron 表达式，例如 0 9 * * 1-5")
		}
		return map[string]any{"kind": "cron", "cron": map[string]any{"expression": strings.TrimSpace(f.Expression), "time_zone": strings.TrimSpace(f.TimeZone)}}, nil
	default:
		return nil, fmt.Errorf("请选择重复规则")
	}
}

func scheduleWeekdays(value string) ([]int, error) {
	var days []int
	for _, part := range strings.Split(value, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 || n > 7 {
			return nil, fmt.Errorf("星期必须是 1 到 7")
		}
		days = append(days, n)
	}
	if len(days) == 0 {
		return nil, fmt.Errorf("请选择至少一个星期")
	}
	return days, nil
}

func (a *desktop) scheduleCreateDialog(c *ui.Context) {
	s := &a.schedule
	viewportWidth, viewportHeight := c.Size()
	open := s.CreateOpen
	pageDialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .43))
		pad := float32(24)
		if viewportWidth < 460 || viewportHeight < 600 {
			pad = 16
		}
		panel.Column().Width(min(float32(560), viewportWidth-32)).Height(min(float32(624), viewportHeight-32)).
			Padding(pad).Gap(16).Radius(16).Background(c.Theme().Background).Label(officialText(c, "新建自动化任务"))
		panel.Children(func() {
			appText(c, officialText(c, "新建自动化任务")).FontSize(18).FontWeight(500).Shrink(0)
			ui.Scroll(c).TrackScroll(&s.CreateScroll).Grow(1).MinHeight(0).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(12).Padding(2, 6, 2, 2).Children(func() {
					title := ui.TextInput(c, &s.Create.Title).Label(officialText(c, "自动化任务名称")).
						Placeholder(officialText(c, "请输入任务名称")).Height(36).FillWidth().Disabled(s.Saving)
					prompt := ui.TextAreaBase(c, &s.Create.Prompt).FillWidth().Height(96).Padding(10, 12).
						Radius(12).Border(.5, c.Theme().Border).Background(c.Theme().Background).
						Label(officialText(c, "自动化任务内容")).Placeholder(officialText(c, "请输入任务内容")).Disabled(s.Saving)
					if title.Changed() || prompt.Changed() {
						s.CreateError = ""
					}
					ui.Column(c).FillWidth().Children(func() {
						a.scheduleCreateDestinations(c)
						a.scheduleRuleEditor(c, &s.Create, !s.Saving)
					})
					a.scheduleDeliveryLimitView(c)
				})
			})
			if s.CreateError != "" {
				appText(c, s.CreateError).FontSize(13).TextColor(c.Theme().Danger).FillWidth().MaxLines(2).Tooltip(s.CreateError)
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Shrink(0).Children(func() {
				if ui.Button(c, officialText(c, "取消")).Height(32).Disabled(s.Saving).Clicked() {
					open = false
				}
				label := officialText(c, "创建任务")
				if s.Saving {
					label = localizedText(c, "创建中…", "Creating…")
				}
				disabled := s.Saving || strings.TrimSpace(s.Create.Title) == "" || strings.TrimSpace(s.Create.Prompt) == "" ||
					s.Create.TargetKind == "new" && (s.LimitLoading || s.CreateLimit <= 0)
				if ui.Button(c, label).Height(32).Background(c.Theme().Text).TextColor(c.Theme().Background).Disabled(disabled).Clicked() {
					a.scheduleCreate()
				}
			})
		})
	})
	if !open && !s.Saving {
		s.CreateOpen = false
	}
}

func (a *desktop) scheduleDeleteDialog(c *ui.Context) {
	s := &a.schedule
	viewportWidth, _ := c.Size()
	open := s.ConfirmID != ""
	row := s.catalogRow(s.ConfirmID)
	title := s.ConfirmID
	if row != nil {
		title = row.Title
	}
	pageDialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .43))
		panel.Column().Width(min(float32(480), viewportWidth-32)).Padding(24).Gap(16).Radius(16).Background(railBackground).Label(officialText(c, "删除此任务？"))
		panel.Children(func() {
			appText(c, officialText(c, "删除此任务？")).FontSize(18).FontWeight(500)
			appText(c, "确定删除“"+title+"”？").FontSize(14).FillWidth()
			small(c, officialText(c, "任务将停止触发，并连同其已保存的任务运行记录一并删除。原会话及其消息仍然保留；已排队的消息不会被撤回。")).FillWidth()
			if s.Error != "" {
				appText(c, s.Error).FontSize(13).TextColor(c.Theme().Danger).FillWidth()
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if ui.Button(c, officialText(c, "取消")).Height(30).Clicked() {
					s.ConfirmID = ""
					s.Error = ""
				}
				if ui.Button(c, officialText(c, "确认删除")).Height(30).TextColor(c.Theme().Danger).Disabled(s.Deleting).Clicked() {
					a.scheduleDelete(s.ConfirmID)
				}
			})
		})
	})
}

func (a *desktop) scheduleHistoryView(c *ui.Context, record *scheduleRecord) {
	s := &a.schedule
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Gap(12).Children(func() {
		if s.HistoryLoading && !s.HistoryLoaded {
			small(c, officialText(c, "正在加载任务运行记录…"))
		}
		if s.HistoryError != "" {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				appText(c, s.HistoryError).FontSize(13).TextColor(c.Theme().Danger).Grow(1)
				if ui.Button(c, officialText(c, "重试")).Height(28).Clicked() {
					a.scheduleLoadHistory(record, "")
				}
			})
		}
		if s.HistoryLoaded && len(s.History) == 0 && s.HistoryError == "" {
			ui.Column(c).Grow(1).MinHeight(150).AlignItems(ui.Center).Justify(ui.Center).Children(func() { small(c, officialText(c, "暂无任务运行记录")) })
		}
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(12).Children(func() {
				for _, item := range s.History {
					a.scheduleHistoryRow(c, item)
				}
				if s.HistoryMore {
					if ui.Button(c, officialText(c, "加载更多")).Height(30).Disabled(s.HistoryLoading).Clicked() {
						a.scheduleLoadHistory(record, s.HistoryBefore)
					}
				}
				if s.HistoryPruned {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(8, 0).Children(func() {
						glyph(c, "info-outline-regular", 15)
						small(c, officialText(c, "更早的运行记录已清理"))
						if s.HistoryRetention.Days > 0 {
							small(c, fmt.Sprintf("每个任务最多保留近 %d 天内的 %d 条运行记录。", s.HistoryRetention.Days, s.HistoryRetention.Records))
						}
					})
				}
			})
		})
	})
}

func (a *desktop) scheduleHistoryRow(c *ui.Context, item scheduleDelivery) {
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Padding(10, 0).BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		glyph(c, "clock-outline-regular", 16)
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			appText(c, scheduleDate(item.ScheduledAt)).FontSize(13).FontWeight(500)
			if item.Prompt != "" {
				appText(c, item.Prompt).FontSize(13).LineHeight(1.45).MaxLines(2).FillWidth().Selectable()
			}
			if item.DeliveredAt != "" {
				small(c, "已投递："+scheduleDate(item.DeliveredAt))
			}
		})
	})
}

func scheduleStatusLabel(status string) string {
	switch status {
	case "active":
		return "已开启"
	case "paused":
		return "已暂停"
	default:
		return "已结束"
	}
}

func scheduleFrequency(row scheduleRecord) string {
	switch row.Kind {
	case "after", "at":
		return "仅一次"
	case "every":
		return fmt.Sprintf("每 %d 秒", row.EverySeconds)
	case "daily":
		return "每天 " + row.Time
	case "weekly":
		return "每周 " + row.Time
	case "cron":
		return "自定义 · " + row.Expression
	default:
		return row.Kind
	}
}

// scheduleShortDate and scheduleRelativeShort render the official next-run
// line, e.g. "11月22日 14:43（60分钟后）".
func scheduleShortDate(value string) string {
	if value == "" {
		return "—"
	}
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed.Local().Format("1月2日 15:04")
	}
	return value
}

func scheduleRelativeShort(value string) string {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return ""
	}
	left := time.Until(parsed)
	switch {
	case left < time.Minute:
		return "不到1分钟"
	case left < time.Hour:
		return fmt.Sprintf("%d分钟后", int(left.Minutes()))
	case left < 24*time.Hour:
		return fmt.Sprintf("%d小时后", int(left.Hours()))
	default:
		return fmt.Sprintf("%d天后", int(left.Hours()/24))
	}
}

func scheduleDate(value string) string {
	if value == "" {
		return "—"
	}
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed.Local().Format("2006/01/02 15:04:05")
	}
	return value
}

// scheduleRelative renders the countdown the official detail shows beside the
// absolute next-run instant.
func scheduleRelative(value string) string {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return ""
	}
	left := time.Until(parsed)
	if left <= 0 {
		return "已到计划时间"
	}
	switch {
	case left < time.Minute:
		return fmt.Sprintf("还有 %d 秒", int(left.Seconds()))
	case left < time.Hour:
		return fmt.Sprintf("还有 %d 分钟", int(left.Minutes()))
	case left < 24*time.Hour:
		return fmt.Sprintf("还有 %d 小时", int(left.Hours()))
	default:
		return fmt.Sprintf("还有 %d 天", int(left.Hours()/24))
	}
}

// scheduleChanged is the event-stream hook for Host schedule/changed events.
// The payload is not treated as a complete catalog; authoritative rows are
// fetched again so external tool mutations and deletions are reflected.
func (a *desktop) scheduleChanged(_ json.RawMessage) {
	s := &a.schedule
	if s.Status == "" {
		return
	}
	s.Revision++
	s.Status = "loading"
	s.Loading = true
	a.scheduleLoadCatalog(s.Revision)
}
