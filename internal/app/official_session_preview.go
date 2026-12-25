package app

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/importer"
)

// workspacePreviews deduplicates the on-disk reads the sidebar asks for while it
// lists workspaces whose Host has not connected yet.
var workspacePreviews sync.Map

// scanWorkspaceSessions reads one workspace's sessions straight from its own
// home. It needs no Host: the log headers and titles are on disk, so the sidebar
// can list a workspace the shell has not opened yet.
func (a *desktop) scanWorkspaceSessions(path string) []dsh.Session {
	if path == "" || a.stateDir == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(a.appContext(), 5*time.Second)
	defer cancel()
	workspace, err := importer.ScanWorkspace(a.workspaceHome(path), path)
	if err != nil {
		return nil
	}
	logs := make([]string, 0, len(workspace.Sessions))
	for _, session := range workspace.Sessions {
		logs = append(logs, session.Log)
	}
	if len(logs) == 0 {
		return nil
	}
	infos, _ := importer.LogHeaders{SkipSubagentTitles: true}.ReadSessionInfos(ctx, logs)
	preview := make([]dsh.Session, 0, len(logs))
	children := make(map[string]int)
	for _, session := range workspace.Sessions {
		info, ok := infos[session.Log]
		// A timed-out or unreadable header is not proof of a top-level
		// session. Let the Host resolve it instead of creating a dead link.
		if !ok || info.Header.ID != session.ID || !strings.EqualFold(filepath.Clean(info.Header.CWD), filepath.Clean(path)) {
			continue
		}
		origin := info.Header.Origin
		if info.Header.IsSubagent() {
			origin = subagentOrigin
			children[info.Header.Parent]++
		}
		preview = append(preview, dsh.Session{
			ID:        session.ID,
			CWD:       path,
			Title:     info.Title,
			Origin:    origin,
			State:     "cold",
			UpdatedAt: session.Modified.UnixMilli(),
		})
	}
	for i := range preview {
		preview[i].SubagentCount = children[preview[i].ID]
	}
	return preview
}

// previewSessions fills the first screen from the workspace's own home before
// the kernel is ready. The kernel takes about ten seconds to mount its plugins;
// the session list on disk is available immediately, so the window shows the
// user's own sessions instead of an empty shell while it waits. A ready kernel's
// refreshSessionList replaces this preview with the authoritative list.
func (a *desktop) previewSessions(path string) {
	if path == "" || a.client != nil || a.window == nil {
		return
	}
	go func() {
		preview := a.scanWorkspaceSessions(path)
		if len(preview) == 0 {
			return
		}
		a.updateRuntimeUI(func() {
			// A connected kernel owns the list; never replace its result with a
			// preview that was read before the handshake.
			if a.client != nil || a.project.Path != path || len(a.sessions) > 0 {
				return
			}
			a.sessions = preview
			if a.workspaceSessions == nil {
				a.workspaceSessions = map[string][]dsh.Session{}
			}
			a.workspaceSessions[path] = preview
			a.refreshNativeSessionCatalog()
			if a.window != nil {
				a.window.Invalidate()
			}
		})
	}()
}

// withTitlesFromDisk fills the titles a listed Session leaves empty from the logs
// on disk. The kernel's list carries a title only once something has read the
// log, so an imported conversation would otherwise sit in the sidebar as an
// unnamed 新会话 row.
func (a *desktop) withTitlesFromDisk(sessions []dsh.Session, path string) []dsh.Session {
	if a.stateDir == "" || path == "" {
		return sessions
	}
	home := a.workspaceHome(path)
	var logs []string
	byID := map[string]string{}
	for _, row := range sessions {
		if row.Title != "" || row.Origin == subagentOrigin || row.Blank {
			continue
		}
		log := importer.SessionLogInWorkspace(home, importer.Item{CWD: path, Session: importer.Session{ID: row.ID}})
		if log != "" {
			byID[row.ID] = log
			logs = append(logs, log)
		}
	}
	if len(logs) == 0 {
		return sessions
	}
	ctx, cancel := context.WithTimeout(a.appContext(), 5*time.Second)
	defer cancel()
	infos, _ := (importer.LogHeaders{SkipSubagentTitles: true}).ReadSessionInfos(ctx, logs)
	for i := range sessions {
		info, ok := infos[byID[sessions[i].ID]]
		if !ok || info.Header.ID != sessions[i].ID {
			continue
		}
		if info.Header.IsSubagent() {
			sessions[i].Origin = subagentOrigin
		} else {
			sessions[i].Title = info.Title
		}
	}
	return sessions
}

// requestWorkspaceSessions lists a workspace the shell has not opened yet. The
// sidebar asks for it when that workspace has no rows; a Host connection later
// replaces the preview with its own list.
func (a *desktop) requestWorkspaceSessions(path string) {
	if path == "" || a.window == nil {
		return
	}
	if _, running := workspacePreviews.LoadOrStore(path, struct{}{}); running {
		return
	}
	go func() {
		defer workspacePreviews.Delete(path)
		preview := a.scanWorkspaceSessions(path)
		if preview == nil {
			// An empty workspace is an answer too: record it, or every frame
			// asks again, and the repaint it triggers keeps closing menus.
			preview = []dsh.Session{}
		}
		a.updateRuntimeUI(func() {
			if a.workspaceSessions == nil {
				a.workspaceSessions = map[string][]dsh.Session{}
			}
			// A real list from a connected Host always wins over the disk read.
			if _, loaded := a.workspaceSessions[path]; loaded {
				return
			}
			a.workspaceSessions[path] = preview
			a.refreshNativeSessionCatalog()
			if a.window != nil {
				a.window.Invalidate()
			}
		})
	}()
}
