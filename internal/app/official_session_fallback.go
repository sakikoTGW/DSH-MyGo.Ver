package app

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/importer"
	"dsh-mygo/internal/sessionlog"
)

// A log written by a newer DSH release can carry catalog facts the installed
// kernel does not know. The kernel then refuses the whole Session, even though
// every committed row is intact. The shell keeps the official kernel and shows
// the rows it can read, read-only, instead of an empty conversation.
const (
	// unreadableCatalogFact is the diagnostic the installed format reader emits
	// for a catalog fact from a newer release (dsh-session-format-v3-to-v4
	// catalogFact).
	unreadableCatalogFact = "requires a supported versioned catalog fact"
	// readOnlyHistoryNotice tells the user why the conversation cannot continue.
	readOnlyHistoryNotice = "这条会话由更新的 DSH 版本写入，当前内核读不了其中的子会话记录，已只读显示历史；继续对话需要更新的内核。"
	// migratedHistoryNotice reports the compatibility rewrite that let the
	// installed kernel open a log written by a newer release.
	migratedHistoryNotice = "已转换子会话记录，可以继续对话。原日志已备份在同一目录，文件名以 .before-mygo 结尾。"
	// normalizedMarker records that one converted copy already passed the
	// projection-schema normalisation, so it is not decoded again on each open.
	normalizedMarker = ".before-mygo.normalized"
	// maxFallbackRows bounds one read-only history. A Session this large is far
	// past anything the sidebar can scroll through comfortably.
	maxFallbackRows = 400_000
)

var rawLogInError = regexp.MustCompile(`raw log: ([^()]+?)\)?\s*$`)

// readOnlyCommandNotice states why one command line cannot run in a Session the
// shell decoded itself. The kernel never attached that Session, so every
// commands/execute call would repeat the format error instead.
func readOnlyCommandNotice(line string, english bool) string {
	if english {
		return "This Session is read-only history; " + line + " cannot run. Its log was written by a newer DSH release, so the installed kernel cannot attach it."
	}
	return "这条会话只能只读查看历史，无法执行 " + line + "：日志由更新的 DSH 版本写入，当前内核无法挂载它。"
}

// readOnlyHistory rebuilds one Session's history from its own log when the
// installed kernel rejects the log for a newer catalog fact. ok is false for
// every other failure, so real corruption keeps its original error.
func (a *desktop) readOnlyHistory(id string, cause error) (dsh.Session, bool) {
	if id == "" || cause == nil || !newerCatalogFact(cause) {
		return dsh.Session{}, false
	}
	logPath := a.sessionLogPath(id, cause)
	if logPath == "" {
		return dsh.Session{}, false
	}
	log, err := sessionlog.Read(logPath)
	if err != nil || len(log.Rows) > maxFallbackRows {
		return dsh.Session{}, false
	}
	header := sessionHeader(log.Header)
	if header.ID != id || header.Origin == subagentOrigin || header.ParentSession != "" {
		return dsh.Session{}, false
	}
	session := dsh.Session{
		ID:       id,
		CWD:      header.CWD,
		Title:    a.knownSessionTitle(id),
		State:    "cold",
		ReadOnly: true,
	}
	for _, row := range log.Rows {
		var event struct {
			Seq  *int64          `json:"seq"`
			Type string          `json:"type"`
			Time int64           `json:"time"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(row, &event) != nil || event.Seq == nil || event.Type == "" || len(event.Data) == 0 {
			continue
		}
		session.Messages = append(session.Messages, dsh.Message{
			ID:        strconv.FormatInt(*event.Seq, 10),
			Role:      fallbackRole(event.Type),
			Text:      fallbackText(event.Data),
			CreatedAt: event.Time,
			Type:      event.Type,
			Raw:       row,
		})
		if event.Time > session.UpdatedAt {
			session.UpdatedAt = event.Time
		}
	}
	if len(session.Messages) == 0 {
		return dsh.Session{}, false
	}
	return session, true
}

// migrateImportedLog lowers a copied Session's catalog facts so the installed
// kernel can restore it. Import owns that conversion; the desktop only decides
// when it is worth trying, and the source DSH home a Session came from is
// refused by the importer itself.
func (a *desktop) migrateImportedLog(id string, cause error) bool {
	if a.stateDir == "" || id == "" || !newerCatalogFact(cause) {
		return false
	}
	logPath := a.sessionLogPath(id, cause)
	if logPath == "" {
		return false
	}
	lowered, err := importer.LowerCatalogFacts(a.workspaceHome(a.project.Path), logPath)
	return err == nil && lowered
}

// prepareMainSessionLog rejects a stale direct link to a child before any
// migration or Host request. On this worker we also normalize previously
// converted copies once. The Host reports any remaining format errors.
func (a *desktop) prepareMainSessionLog(id string) bool {
	if a.stateDir == "" {
		return true
	}
	home := a.workspaceHome(a.project.Path)
	logPath := a.sessionLogPath(id, nil)
	if logPath == "" {
		return true
	}
	if h, err := (importer.LogHeaders{}).ReadHeader(a.appContext(), logPath); err == nil && h.ID == id && h.IsSubagent() {
		return false
	}
	// The marker avoids decoding the full file again on subsequent opens.
	if _, err := os.Stat(logPath + ".before-mygo"); err != nil {
		return true
	}
	if _, err := os.Stat(logPath + normalizedMarker); err == nil {
		return true
	}
	if _, err := importer.LowerCatalogFacts(home, logPath); err != nil && !strings.Contains(err.Error(), "carries no newer catalog fact") {
		return true
	}
	_ = os.WriteFile(logPath+normalizedMarker, []byte("1\n"), 0o600)
	return true
}

// newerCatalogFact reports whether the kernel refused the log only because a
// catalog fact came from a newer release.
func newerCatalogFact(cause error) bool {
	var request *dsh.RequestError
	if !errors.As(cause, &request) {
		return false
	}
	if request.Code != "" && request.Code != "SESSION_QUERY_CORRUPT_SESSION" {
		return false
	}
	return strings.Contains(request.Message, unreadableCatalogFact)
}

// The workspace selected for navigation owns the log. A diagnostic can
// contain a different workspace's path when two imports reused an ID.
func (a *desktop) sessionLogPath(id string, cause error) string {
	if a.stateDir == "" || id == "" {
		return ""
	}
	home := a.workspaceHome(a.project.Path)
	path := ""
	if a.project.Path != "" {
		path = importer.SessionLogInWorkspace(home, importer.Item{CWD: a.project.Path, Session: importer.Session{ID: id}})
	} else {
		path = importer.SessionLogIn(home, id)
	}
	if cause != nil {
		if match := rawLogInError.FindStringSubmatch(cause.Error()); match != nil && !strings.EqualFold(strings.TrimSpace(match[1]), path) {
			return ""
		}
	}
	return path
}

func (a *desktop) knownSessionTitle(id string) string {
	if name := a.sessionNames[id]; name != "" {
		return name
	}
	for _, session := range a.sessions {
		if session.ID == id && strings.TrimSpace(session.Title) != "" {
			return session.Title
		}
	}
	for _, workspaceSessions := range a.workspaceSessions {
		for _, session := range workspaceSessions {
			if session.ID == id && strings.TrimSpace(session.Title) != "" {
				return session.Title
			}
		}
	}
	return ""
}

type fallbackSessionHeader struct {
	CWD           string `json:"cwd"`
	ID            string `json:"id"`
	Type          string `json:"type"`
	Origin        string `json:"origin"`
	ParentSession string `json:"parentSession"`
}

func sessionHeader(raw json.RawMessage) fallbackSessionHeader {
	var header fallbackSessionHeader
	_ = json.Unmarshal(raw, &header)
	return header
}

// fallbackRole and fallbackText only feed the flat fallback; the durable
// envelope in Raw is what the transcript actually renders.
func fallbackRole(eventType string) string {
	switch eventType {
	case "user/message":
		return "user"
	case "assistant/message":
		return "assistant"
	case "tool/result":
		return "tool"
	default:
		return ""
	}
}

func fallbackText(data json.RawMessage) string {
	var payload struct {
		Text    string `json:"text"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Message struct {
			Text    string `json:"text"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return ""
	}
	for _, candidate := range [][]struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{payload.Content, payload.Message.Content} {
		var texts []string
		for _, part := range candidate {
			if part.Type == "text" && part.Text != "" {
				texts = append(texts, part.Text)
			}
		}
		if len(texts) > 0 {
			return strings.Join(texts, "\n")
		}
	}
	if payload.Text != "" {
		return payload.Text
	}
	return payload.Message.Text
}
