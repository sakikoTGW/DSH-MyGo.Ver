package app

import (
	"errors"
	"strings"

	"dsh-mygo/internal/host/dsh"
)

// withChatSelectionSession keeps preflight failures on the same conversation
// notice channel as a rejected selection. Session creation reports its own
// failures there; the shared opener still owns creation and its stale guards.
func (a *desktop) withChatSelectionSession(operation string, action func(string, *dsh.Client)) {
	if a.readOnlySession {
		a.notice = readOnlyHistoryNotice
		return
	}
	if a.client == nil {
		a.showSelectionFailure(operation, errors.New("DSH 尚未连接，请先连接项目后重试。"))
		return
	}
	if a.sessionID == "" {
		if a.opening {
			a.showSelectionFailure(operation, errors.New("正在打开会话，请稍候再试。"))
			return
		}
		if a.project.Path == "" {
			a.showSelectionFailure(operation, errors.New("当前没有打开项目，请先连接一个项目。"))
			return
		}
	}
	a.clearSelectionFailure(operation)
	a.withSelectionSession(action)
}

// A host projection may be delivered before its RPC response. Track each
// picker independently so another pick, or leaving and reopening this same
// session, retires the old callback without suppressing an unrelated pick.
func (a *desktop) beginChatSelection(id string, client *dsh.Client, key string, revision *uint64) func() (active, projected bool) {
	*revision++
	request := *revision
	meta := a.sessionState()
	before, had := meta.seqs[key]
	return func() (bool, bool) {
		if *revision != request || a.client != client || a.sessionID != id || a.sessionMetas[id] != meta {
			return false, false
		}
		after, has := meta.seqs[key]
		return true, had != has || before != after
	}
}

func selectionFailureNotice(operation string, err error) string {
	if err == nil {
		return ""
	}
	detail := err.Error()
	var request *dsh.RequestError
	if errors.As(err, &request) && request != nil && request.Code == "session/writer-held" {
		detail = "当前会话正由另一个窗口或进程使用，请先结束另一端对该会话的操作后重试。（" + detail + "）"
	}
	return operation + "失败：" + detail
}

func (a *desktop) showSelectionFailure(operation string, err error) {
	if err != nil {
		a.notice = selectionFailureNotice(operation, err)
	}
}

// Do not dismiss an unrelated conversation notice when a selection succeeds.
func (a *desktop) clearSelectionFailure(operation string) {
	if strings.HasPrefix(a.notice, operation+"失败：") {
		a.notice = ""
	}
}
