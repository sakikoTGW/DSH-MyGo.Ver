package app

import (
	"encoding/json"
	"strings"
)

// Task management uses the installed SDK's Host-wide identities and read
// revisions. A target Session may be reserved, absent, or created per delivery.
func scheduleEntrySessionID(row scheduleCatalogEntry) string {
	switch row.Target.Kind {
	case "new":
		if row.LastDelivery != nil {
			return row.LastDelivery.TargetSessionID
		}
		return ""
	case "session", "new_once":
		return row.Target.SessionID
	default:
		return row.SessionID
	}
}

func scheduleSessionID(a *desktop, id string) string {
	if row := a.schedule.catalogRow(id); row != nil {
		return scheduleEntrySessionID(*row)
	}
	return ""
}

func scheduleTargetLabel(target scheduleTarget) string {
	switch target.Kind {
	case "session":
		return "指定会话"
	case "new_once":
		return "首次新建并复用会话"
	case "new":
		return "每次新建会话"
	default:
		return "—"
	}
}

func (a *desktop) scheduleSessionPath(id string, target scheduleTarget) string {
	if id != "" {
		if path, _, ok := a.knownSessionOwner(id); ok {
			return path
		}
	}
	if target.Create != nil && target.Create.CWD != "" {
		return target.Create.CWD
	}
	return a.project.Path
}

func scheduleTargetWorkspaceLabel(a *desktop, target scheduleTarget) string {
	path := a.scheduleSessionPath(scheduleSessionID(a, a.schedule.SelectedID), target)
	if path != a.project.Path {
		for _, project := range a.projects {
			if project.Path == path && project.Name != "" {
				return project.Name
			}
		}
		return path
	}
	return scheduleWorkspaceLabel(a)
}

func scheduleExpectedUpdatedAt(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func (s *scheduleState) setCatalogEntry(entry scheduleCatalogEntry) {
	if row := s.catalogRow(entry.ID); row != nil {
		*row = entry
		return
	}
	s.Catalog = append(s.Catalog, entry)
}

func (a *desktop) scheduleRefreshCatalog() {
	s := &a.schedule
	s.Revision++
	s.Status = "loading"
	s.Loading = true
	a.scheduleLoadCatalog(s.Revision)
}

func (a *desktop) scheduleSelect(row scheduleCatalogEntry) {
	s := &a.schedule
	projectPath, projectRevision := a.project.Path, s.ProjectRevision
	s.DetailRevision++
	detailRevision := s.DetailRevision
	s.SelectedID = row.ID
	s.Detail = &row.scheduleRecord
	s.DetailStatus = row.Status
	s.DetailLoading = true
	s.DetailTab = "rule"
	s.History = nil
	s.HistoryRevision++
	s.HistoryLoading, s.HistoryLoaded = false, false
	s.HistoryError, s.HistoryBefore = "", ""
	s.HistoryMore, s.Dirty = false, false
	s.Error, s.Notice = "", ""
	s.Form = scheduleFormFromRecord(row.scheduleRecord, scheduleEntrySessionID(row))
	a.scheduleCall("schedule", "view", []any{map[string]any{"id": row.ID}}, func(raw json.RawMessage, callErr error) {
		if s.SelectedID != row.ID || detailRevision != s.DetailRevision || projectRevision != s.ProjectRevision || projectPath != a.project.Path || projectPath != s.ProjectPath {
			return
		}
		s.DetailLoading = false
		if problem := scheduleRawError(raw, callErr); problem != nil {
			s.Notice = "无法刷新任务详情：" + problem.Error()
			if callErr == nil {
				a.scheduleRefreshCatalog()
			}
			return
		}
		var entry scheduleCatalogEntry
		if json.Unmarshal(raw, &entry) != nil || entry.ID != row.ID || entry.Kind == "" {
			s.Notice = "无法刷新任务详情：任务数据格式错误"
			return
		}
		s.setCatalogEntry(entry)
		if s.Dirty || s.Saving || s.Deleting || s.ConfirmID == row.ID {
			return
		}
		s.Detail = &entry.scheduleRecord
		s.DetailStatus = entry.Status
		s.Form = scheduleFormFromRecord(entry.scheduleRecord, scheduleEntrySessionID(entry))
	})
}

// scheduleSetActive pauses or resumes one task through the same `edit` action
// and partial patch the official detail toggle sends (TaskDetail.tsx:286-292).
func (a *desktop) scheduleSetActive(record scheduleRecord, active bool) {
	s := &a.schedule
	if s.Saving || s.Deleting || s.DetailLoading {
		return
	}
	projectPath, projectRevision := a.project.Path, s.ProjectRevision
	request := map[string]any{
		"id": record.ID, "action": "update",
		"patch":             map[string]any{"active": active},
		"expectedUpdatedAt": scheduleExpectedUpdatedAt(record.UpdatedAt),
	}
	s.Saving, s.Error = true, ""
	a.scheduleCall("schedule", "edit", []any{request}, func(raw json.RawMessage, callErr error) {
		if projectRevision != s.ProjectRevision || projectPath != a.project.Path || projectPath != s.ProjectPath {
			return
		}
		s.Saving = false
		if problem := scheduleRawError(raw, callErr); problem != nil {
			s.Error = problem.Error()
			if callErr == nil {
				a.scheduleRefreshCatalog()
			}
			return
		}
		var entry scheduleCatalogEntry
		if json.Unmarshal(raw, &entry) != nil || entry.ID != record.ID || entry.Kind == "" {
			s.Error = "Host 未返回已更新的任务"
			return
		}
		s.setCatalogEntry(entry)
		if s.SelectedID == record.ID {
			s.Detail = &entry.scheduleRecord
			s.DetailStatus = entry.Status
			s.Form = scheduleFormFromRecord(entry.scheduleRecord, scheduleEntrySessionID(entry))
		}
		if active {
			s.Notice = "任务已恢复"
		} else {
			s.Notice = "任务已暂停"
		}
	})
}

func (a *desktop) scheduleSave(record scheduleRecord) {
	s := &a.schedule
	projectPath, projectRevision := a.project.Path, s.ProjectRevision
	if s.Saving || s.Deleting || s.DetailLoading {
		return
	}
	submitted := s.Form
	if submitted.ID != "" && submitted.ID != record.ID {
		return
	}
	patch := map[string]any{"title": strings.TrimSpace(submitted.Title), "prompt": strings.TrimSpace(submitted.Prompt)}
	if scheduleTimingChanged(submitted) {
		timing, err := scheduleTimingChange(submitted)
		if err != nil {
			s.Error = err.Error()
			return
		}
		patch["timing"] = timing
	}
	updatedAt := record.UpdatedAt
	if submitted.ID == record.ID {
		updatedAt = submitted.UpdatedAt
	}
	request := map[string]any{"id": record.ID, "action": "update", "patch": patch, "expectedUpdatedAt": scheduleExpectedUpdatedAt(updatedAt)}
	detailRevision := s.DetailRevision
	s.Saving, s.Error = true, ""
	a.scheduleCall("schedule", "edit", []any{request}, func(raw json.RawMessage, callErr error) {
		if projectRevision != s.ProjectRevision || projectPath != a.project.Path || projectPath != s.ProjectPath {
			return
		}
		s.Saving = false
		if problem := scheduleRawError(raw, callErr); problem != nil {
			s.Error = problem.Error()
			if s.SelectedID == record.ID {
				s.Dirty = true
			}
			if callErr == nil {
				a.scheduleRefreshCatalog()
			}
			return
		}
		var entry scheduleCatalogEntry
		if json.Unmarshal(raw, &entry) != nil || entry.ID != record.ID || entry.Kind == "" {
			s.Error = "Host 未返回已更新的任务"
			return
		}
		s.setCatalogEntry(entry)
		if s.SelectedID == record.ID && detailRevision == s.DetailRevision && s.Form == submitted {
			s.Dirty = false
			s.Detail = &entry.scheduleRecord
			s.DetailStatus = entry.Status
			s.Form = scheduleFormFromRecord(entry.scheduleRecord, scheduleEntrySessionID(entry))
		}
		s.Notice = "任务已更新"
		a.scheduleRefreshCatalog()
	})
}

func (a *desktop) scheduleCreate() {
	s := &a.schedule
	projectPath, projectRevision := a.project.Path, s.ProjectRevision
	if s.Saving || s.Deleting || projectPath != s.ProjectPath {
		return
	}
	target, err := a.scheduleCreateTarget()
	if err != nil {
		s.CreateError = err.Error()
		return
	}
	f := s.Create
	if strings.TrimSpace(f.Title) == "" || len([]rune(strings.TrimSpace(f.Title))) > 120 {
		s.CreateError = "请输入不超过 120 个字符的任务名称"
		return
	}
	if strings.TrimSpace(f.Prompt) == "" {
		s.CreateError = "请输入任务内容"
		return
	}
	timing, err := scheduleTimingChange(f)
	if err != nil {
		s.CreateError = err.Error()
		return
	}
	request := map[string]any{"title": strings.TrimSpace(f.Title), "prompt": strings.TrimSpace(f.Prompt), "timing": timing, "target": target}
	s.Saving, s.CreateError = true, ""
	a.scheduleCall("schedule", "create", []any{request}, func(raw json.RawMessage, callErr error) {
		if projectRevision != s.ProjectRevision || projectPath != a.project.Path || projectPath != s.ProjectPath {
			return
		}
		s.Saving = false
		if problem := scheduleRawError(raw, callErr); problem != nil {
			s.CreateError = problem.Error()
			return
		}
		var entry scheduleCatalogEntry
		if json.Unmarshal(raw, &entry) != nil || entry.ID == "" || entry.Kind == "" {
			s.CreateError = "Host 未返回已创建的任务"
			return
		}
		s.setCatalogEntry(entry)
		s.CreateOpen = false
		s.Create = scheduleForm{}
		s.Notice = "任务已创建"
		a.scheduleRefreshCatalog()
	})
}

func (a *desktop) scheduleDelete(id string) {
	s := &a.schedule
	projectPath, projectRevision := a.project.Path, s.ProjectRevision
	if s.Deleting || s.Saving || s.DetailLoading {
		return
	}
	row := s.catalogRow(id)
	if row == nil {
		s.Error = "任务已不可用"
		return
	}
	updatedAt := row.UpdatedAt
	if s.SelectedID == id && s.Detail != nil && s.Detail.ID == id {
		updatedAt = s.Detail.UpdatedAt
	}
	s.Deleting, s.Error = true, ""
	request := map[string]any{"id": id, "action": "delete", "expectedUpdatedAt": scheduleExpectedUpdatedAt(updatedAt)}
	a.scheduleCall("schedule", "edit", []any{request}, func(raw json.RawMessage, callErr error) {
		if projectRevision != s.ProjectRevision || projectPath != a.project.Path || projectPath != s.ProjectPath {
			return
		}
		s.Deleting = false
		if problem := scheduleRawError(raw, callErr); problem != nil {
			s.Error = problem.Error()
			if callErr == nil {
				a.scheduleRefreshCatalog()
			}
			return
		}
		var result struct {
			ID      string `json:"id"`
			Deleted bool   `json:"deleted"`
		}
		if json.Unmarshal(raw, &result) != nil || result.ID != id || !result.Deleted {
			s.Error = "无法删除任务"
			return
		}
		kept := s.Catalog[:0]
		for _, entry := range s.Catalog {
			if entry.ID != id {
				kept = append(kept, entry)
			}
		}
		s.Catalog = kept
		if s.ConfirmID == id {
			s.ConfirmID = ""
		}
		if s.SelectedID == id {
			s.SelectedID, s.Detail = "", nil
			s.DetailLoading = false
			s.DetailRevision++
			s.History = nil
			s.HistoryLoading, s.HistoryLoaded = false, false
			s.HistoryRevision++
		}
		s.Notice = "任务已删除"
		a.scheduleRefreshCatalog()
	})
}

func (a *desktop) scheduleLoadHistory(record *scheduleRecord, before string) {
	s := &a.schedule
	if record == nil || record.ID == "" || s.HistoryLoading {
		return
	}
	id := record.ID
	projectPath, projectRevision := a.project.Path, s.ProjectRevision
	s.HistoryRevision++
	historyRevision := s.HistoryRevision
	s.HistoryLoading, s.HistoryError = true, ""
	request := map[string]any{"id": id, "limit": 20}
	if before != "" {
		request["before"] = before
	}
	a.scheduleCall("schedule", "history", []any{request}, func(raw json.RawMessage, callErr error) {
		if projectRevision != s.ProjectRevision || projectPath != a.project.Path || projectPath != s.ProjectPath || historyRevision != s.HistoryRevision || s.SelectedID != id {
			return
		}
		s.HistoryLoading = false
		if problem := scheduleRawError(raw, callErr); problem != nil {
			s.HistoryError = problem.Error()
			return
		}
		var result scheduleHistoryResult
		if json.Unmarshal(raw, &result) != nil || result.ID != id {
			s.HistoryError = "任务运行记录格式错误"
			return
		}
		if before == "" {
			s.History = result.Records
		} else {
			s.History = append(s.History, result.Records...)
		}
		s.HistoryBefore = result.NextBefore
		s.HistoryMore = result.NextBefore != ""
		s.HistoryLoaded = true
		s.HistoryPruned = result.EarlierRecordsPruned
		s.HistoryRetention = result.Retention
	})
}
