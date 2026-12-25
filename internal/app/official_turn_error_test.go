package app

import (
	"encoding/json"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// TestTurnErrorKeepsCode proves a failed turn keeps the runtime code beside its
// message.
func TestTurnErrorKeepsCode(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":9,"type":"turn/end","data":{"reason":{"kind":"error","error":{"code":"AUTH_EXPIRED","message":"登录已过期"}}}}`))
	if len(tr.rows) != 1 || tr.rows[0].Kind != "error" {
		t.Fatalf("rows = %+v", tr.rows)
	}
	if tr.rows[0].ErrorCode != "AUTH_EXPIRED" || tr.rows[0].Text != "登录已过期" {
		t.Fatalf("row = %+v", tr.rows[0])
	}
}

func TestTurnErrorBalanceOnce(t *testing.T) {
	const msg = "Insufficient Balance (request_id: one)"
	live := dsh.Event{SessionID: "s", Type: "error", Error: &dsh.RuntimeError{Code: "ACCOUNT_QUOTA", Message: msg}}
	end := json.RawMessage(`{"seq":9,"type":"turn/end","data":{"reason":{"kind":"error","error":{"code":"ACCOUNT_QUOTA","message":"Insufficient Balance (request_id: one)"}}}}`)
	for _, first := range []bool{true, false} {
		a := &desktop{sessionID: "s"}
		if first {
			a.applyEvent(live)
		}
		a.transcript.applyDurable(end)
		if !first {
			a.applyEvent(live)
		}
		if a.notice != "" || len(a.transcript.rows) != 1 || a.transcript.rows[0].ErrorCode != "ACCOUNT_QUOTA" || a.transcript.rows[0].Text != msg {
			t.Fatalf("duplicate or missing failure: %q %+v", a.notice, a.transcript.rows)
		}
		v := ui.NewTester(func(c *ui.Context) { a.turnErrorView(c, a.transcript.rows[0]) }, 320, 180)
		if v.HasText(msg) || !v.HasText("当前请求的额度已用尽") || !v.HasText("ACCOUNT_QUOTA") {
			t.Fatal("expected the official quota message and code", v.Texts())
		}
		a.transcript.applyEvent(dsh.Event{Type: "error", Text: "Insufficient Balance (request_id: two)"})
		if len(a.transcript.rows) != 2 {
			t.Fatal("swallowed another request")
		}
	}
}

func TestTurnErrorQuotaAccount(t *testing.T) {
	const raw = `{"seq":3,"type":"turn/end","data":{"reason":{"kind":"error","error":{"code":"ACCOUNT_QUOTA","message":"quota request 123"}}}}`
	end := dsh.Event{Type: "turn/end", SessionID: "s", Raw: json.RawMessage(raw)}
	for _, action := range []string{"取消", "去充值", "关闭"} {
		a := &desktop{sessionID: "s"}
		a.account.view = &accountView{Status: "credential-stored"}
		a.admin.client = &dsh.Client{}
		a.applyEvent(dsh.Event{Type: "error", SessionID: "s", Error: &dsh.RuntimeError{Code: "agent/error", Message: "quota request 123"}})
		if a.account.quotaCode != "" {
			t.Fatal("bridge raised billing")
		}
		a.applyEvent(end)
		if len(a.transcript.rows) != 1 || a.notice != "" {
			t.Fatal("duplicate error")
		}
		var page string
		v := ui.NewTester(func(c *ui.Context) { a.quotaNotice(c, func(dest string) { page = dest }) }, 550, 450)
		v.Frame()
		if !v.HasText("当前无可用余额") || !v.HasText("去充值") || page != "" {
			t.Fatal(v.Texts())
		}
		if err := v.Click(action); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if a.account.quotaCode != "" || (page == "top-up") != (action == "去充值") {
			t.Fatal(action, page, a.account.quotaCode)
		}
		a.applyEvent(end)
		if a.account.quotaCode != "" {
			t.Fatal("overlapping history reopened billing")
		}
	}
}

func TestTurnErrorQuotaFallback(t *testing.T) {
	for _, tc := range []struct {
		code, status string
		host         bool
	}{
		{"QUOTA", "credential-stored", true},
		{"ACCOUNT_QUOTA", "signed-out", true},
		{"ACCOUNT_QUOTA", "credential-stored", false},
	} {
		a := &desktop{}
		a.account.view = &accountView{Status: tc.status}
		a.account.quotaCode = tc.code
		if tc.host {
			a.admin.client = &dsh.Client{}
		}
		v := ui.NewTester(func(c *ui.Context) { a.accountDialogs(c) }, 550, 450)
		v.Frame()
		if a.account.quotaCode != "" || v.HasText("去充值") || !v.HasText("当前请求的额度已用尽") {
			t.Fatal(tc, v.Texts())
		}
	}
}

// TestTurnErrorRenders builds the row with its code.
func TestTurnErrorRenders(t *testing.T) {
	a := &desktop{}
	img := ui.Render(func(c *ui.Context) {
		a.turnErrorView(c, transcriptMessage{
			ID: "9", Role: "assistant", Kind: "error", Label: "运行失败",
			Text: "登录已过期", ErrorCode: "AUTH_EXPIRED",
		})
	}, 520, 60, 1)
	if img == nil {
		t.Fatal("turnErrorView rendered nothing")
	}
}
