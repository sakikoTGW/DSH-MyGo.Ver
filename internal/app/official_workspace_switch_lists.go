package app

import "dsh-mygo/internal/host/dsh"

// A switch may use one in-flight list read both to keep native consumers warm
// and to refresh the selected workspace after its Session opens. All fields are
// owned by the UI thread; transport workers only capture the immutable client
// and path and return their result through updateRuntimeUI.
type workspaceSessionListRefresh struct {
	client       *dsh.Client
	path         string
	revision     uint64
	finished     bool
	err          error
	openFinished bool
	retried      bool
}

func copyWorkspaceSessionRows(rows []dsh.Session) []dsh.Session {
	if rows == nil {
		return nil
	}
	cloned := make([]dsh.Session, len(rows))
	copy(cloned, rows)
	return cloned
}

func (a *desktop) finishWorkspaceOpenList(refresh *workspaceSessionListRefresh) {
	if refresh == nil {
		a.refreshSessionList()
		return
	}
	refresh.openFinished = true
	a.retryFailedWorkspaceOpenList(refresh)
}

func (a *desktop) retryFailedWorkspaceOpenList(refresh *workspaceSessionListRefresh) {
	if refresh == nil || !refresh.openFinished || !refresh.finished || refresh.err == nil || refresh.retried {
		return
	}
	if a.client != refresh.client || a.project.Path != refresh.path || a.selectRevision != refresh.revision {
		return
	}
	refresh.retried = true
	a.refreshSessionList()
}
