package app

import (
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"

	"github.com/egoist/mygo/ui"
)

type optionalFixtureCall struct {
	owner           *dsh.Client
	service, method string
	args            []any
	done            func(json.RawMessage, error)
}

func optionalFixture(t *testing.T, bundle string) (*desktop, *[]optionalFixtureCall) {
	t.Helper()
	a := &desktop{panel: "plugins", sessionID: "source-session", client: &dsh.Client{}}
	a.plugins.Detail = bundle
	a.plugins.Bundles = []pluginBundle{{Name: bundle, Enabled: true}}
	a.optionalFeatures.bundle = bundle
	a.optionalFeatures.owner = a.client
	a.optionalFeatures.ready = true
	a.project.Path = "C:\\fixture\\project"
	calls := []optionalFixtureCall{}
	a.optionalFeatures.call = func(owner *dsh.Client, service, method string, args []any, done func(json.RawMessage, error)) {
		calls = append(calls, optionalFixtureCall{owner, service, method, args, done})
	}
	return a, &calls
}
func optionalReply(call optionalFixtureCall, value string) { call.done(json.RawMessage(value), nil) }
func optionalAssertRemote(t *testing.T, call optionalFixtureCall, namespace, method string, arguments []any) {
	t.Helper()
	if call.service != "remote" || call.method != "invoke" {
		t.Fatalf("route: %s/%s", call.service, call.method)
	}
	if arguments == nil {
		arguments = []any{}
	}
	// Assert the production positionalRemote contract literally; do not compare
	// the helper to itself, which previously concealed an arguments/args typo.
	want := []any{map[string]any{"namespace": namespace, "method": method, "args": arguments}}
	if !reflect.DeepEqual(call.args, want) {
		t.Fatalf("envelope: %#v, want %#v", call.args, want)
	}
}
func optionalFixtureView(a *desktop, width, height int, draw func(*ui.Context)) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(c.Theme().Background).Padding(24).Children(func() {
			ui.Scroll(c).Fill().Children(func() { ui.Column(c).FillWidth().Gap(16).Children(func() { draw(c) }) })
		})
	}, width, height)
}
func optionalScreenshot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("OPTIONAL_UI_EVIDENCE")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, view.Image()); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOptionalFeaturesGatedByEnabledBundle(t *testing.T) {
	a, calls := optionalFixture(t, optionalLiveShareBundle)
	a.plugins.Bundles[0].Enabled = false
	view := optionalFixtureView(a, 780, 550, func(c *ui.Context) { a.optionalBundleSection(c, a.plugins.Bundles[0]) })
	if !view.HasText("启用此插件后") || view.HasText("创建分享") {
		t.Fatalf("disabled view: %v", view.Texts())
	}
	a.optionalReadRelay()
	if len(*calls) != 0 {
		t.Fatal("disabled optional operation dispatched")
	}
	a.closeOptionalFeatures()
	a.closeOptionalFeatures()
}

func TestOptionalFeaturesChatImportGeneralUsesActiveClient(t *testing.T) {
	a, calls := optionalFixture(t, optionalChatImportBundle)
	a.closeOptionalFeatures()
	a.panel, a.settings.active, a.plugins = "settings", "general", pluginState{}
	a.client, _ = genuiGateClient(t, []string{optionalChatImportBundle})
	a.account.view = &accountView{Status: "credential-stored"}
	metadata := map[string]any{"version": "fixture", "locale": "zh-CN", "timezoneOffsetSeconds": 28800}
	a.account.metadata = func() map[string]any { return metadata }
	refreshed := 0
	a.optionalFeatures.refreshSessions = func() { refreshed++ }
	view := optionalFixtureView(a, 860, 1200, a.settingsChatImportRow)
	view.SetLocale("zh-CN")
	view.Frame()
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatalf("click %s: %v, page %v", label, err, view.Texts())
		}
		a.syncOptionalFeaturesPage()
		view.Frame()
	}
	if !view.HasText("导入 DeepSeek 会话") || len(*calls) != 0 {
		t.Fatalf("expected an idle General row without a legacy bundle: %v", view.Texts())
	}
	click("导入")
	if len(*calls) != 1 || (*calls)[0].owner != a.client || (*calls)[0].method != "refresh" {
		t.Fatal("opening the import did not refresh the active project")
	}
	optionalReply((*calls)[0], `{"refreshed":true}`)
	if len(*calls) != 2 {
		t.Fatal("opening the import did not request official limits")
	}
	optionalAssertRemote(t, (*calls)[1], "deepseekChatImport", "limits", nil)
	view.Frame()
	if view.HasText("从账号导入") {
		t.Fatal("an account without Host capability was offered an export")
	}
	optionalReply((*calls)[1], `{"maxUploadBytes":4096,"account":true}`)
	a.optionalFeatures.chatImport.filePath = "unrelated.zip"
	view.Frame()
	click("从账号导入")
	if !view.HasText("向当前 DeepSeek 账号请求导出") || !view.HasText(a.project.Path) || len(*calls) != 2 {
		t.Fatalf("missing confirmation or premature request: %v", view.Texts())
	}
	click("取消")
	if len(*calls) != 2 || view.HasText("确认导入") {
		t.Fatal("cancelled confirmation dispatched an import")
	}
	click("从账号导入")
	click("确认导入")
	if len(*calls) != 3 {
		t.Fatalf("expected one workspace lookup, got %d calls", len(*calls))
	}
	optionalAssertRemote(t, (*calls)[2], "workspace", "create", []any{map[string]any{"path": a.project.Path}})
	optionalReply((*calls)[2], `{"workspace":{"workspaceId":"target"}}`)
	want := []any{map[string]any{"workspaceId": "target", "account": true, "client": metadata}}
	if len(*calls) != 4 || (*calls)[3].owner != a.client || (*calls)[3].service != "nativeOptional" ||
		(*calls)[3].method != "importStart" || !reflect.DeepEqual((*calls)[3].args, want) {
		t.Fatalf("unexpected account import request: %+v", *calls)
	}
	optionalReply((*calls)[3], `{"importId":"from-account"}`)
	now := time.Unix(2000, 0)
	i := &a.optionalFeatures.chatImport
	a.optionalPollImport(now)
	optionalReply((*calls)[4], `{"frames":[{"type":"export","state":"waiting"}]}`)
	if !strings.Contains(i.progress, "等待") {
		t.Fatal(i.progress)
	}
	a.optionalPollImport(now.Add(time.Second))
	optionalReply((*calls)[5], `{"frames":[{"type":"download","received":2048,"total":null}]}`)
	if !strings.Contains(i.progress, "2 KB") {
		t.Fatal(i.progress)
	}
	a.optionalPollImport(now.Add(2 * time.Second))
	optionalReply((*calls)[6], `{"frames":[{"type":"progress","done":1,"total":2}]}`)
	if i.progress != "" || i.done != 1 || i.total != 2 {
		t.Fatalf("unexpected session progress: %+v", *i)
	}
	a.optionalPollImport(now.Add(3 * time.Second))
	optionalReply((*calls)[7], `{"frames":[{"type":"outcome","outcome":{"ok":true,"value":{"sessionIds":["a","b"]},"reusedExportAt":1700000000000}}],"closed":true}`)
	if refreshed != 1 || i.id != "" || !strings.Contains(i.outcome, "2 个会话") || !strings.Contains(i.outcome, "已有导出") {
		t.Fatalf("account export outcome: %+v", *i)
	}
}

func TestOptionalFeaturesChatImportRequiresActiveOwner(t *testing.T) {
	a, calls := optionalFixture(t, optionalChatImportBundle)
	a.closeOptionalFeatures()
	a.panel, a.settings.active = "settings", "general"
	a.plugins.Bundles = nil
	entry := pluginEntry{ModuleName: optionalChatImportBundle, Enabled: true, FiberPhase: "pending"}
	a.plugins.Inventory.Entries = []pluginEntry{entry}
	if a.optionalFeaturesEnabled(optionalChatImportBundle) {
		t.Fatal("pending inventory entry activated the import")
	}
	a.plugins.Inventory.Entries[0].FiberPhase = "active"
	if !a.optionalFeaturesEnabled(optionalChatImportBundle) {
		t.Fatal("an active inventory row was ignored on a Host with no client graph")
	}
	a.plugins.Inventory.Entries[0].Enabled = false
	if a.optionalFeaturesEnabled(optionalChatImportBundle) {
		t.Fatal("disabled inventory entry activated the import")
	}
	a.plugins.Inventory.Entries[0].Enabled = true
	a.client, _ = genuiGateClient(t, []string{"@deepseek-ai/other-client"})
	view := optionalFixtureView(a, 780, 500, a.settingsChatImportRow)
	if len(view.Texts()) != 0 || len(*calls) != 0 {
		t.Fatal("stale inventory overrode the active graph")
	}
	a.client = nil
	if a.optionalFeaturesEnabled(optionalChatImportBundle) {
		t.Fatal("disconnected import enabled")
	}
}

func TestOptionalFeaturesAccountImportRechecksConsent(t *testing.T) {
	a, calls := optionalFixture(t, optionalChatImportBundle)
	i := &a.optionalFeatures.chatImport
	a.account.view = &accountView{Status: "signed-out"}
	i.accountSupported = true
	view := optionalFixtureView(a, 780, 550, a.optionalChatImportSection)
	if view.HasText("从账号导入") || !view.HasText("选择 ZIP 归档") {
		t.Fatal("signed-out users should only have the ZIP source")
	}
	a.account.view = &accountView{Status: "credential-stored"}
	i.confirm = &chatImportConfirmation{project: a.project.Path}
	a.account.detailsGeneration++
	a.optionalConfirmAccountImport()
	if len(*calls) != 0 {
		t.Fatal("a replacement account reused the old confirmation")
	}
	i.confirm = &chatImportConfirmation{project: a.project.Path, accountGeneration: a.account.detailsGeneration}
	a.optionalConfirmAccountImport()
	a.project.Path = "another-project"
	optionalReply((*calls)[0], `{"workspace":{"workspaceId":"old"}}`)
	if len(*calls) != 1 || a.optionalFeatures.busy != "" {
		t.Fatal("an export was requested after leaving the confirmed workspace")
	}
	i.confirm = &chatImportConfirmation{project: a.project.Path, accountGeneration: a.account.detailsGeneration}
	a.optionalConfirmAccountImport()
	optionalReply((*calls)[1], `{"workspace":{"workspaceId":"second"}}`)
	a.account.view = &accountView{Status: "signed-out"}
	optionalReply((*calls)[2], `{"importId":"late"}`)
	if len(*calls) != 4 || (*calls)[3].method != "importCancel" || i.id != "" {
		t.Fatal("late account import was not cancelled after sign-out")
	}
}
func TestOptionalFeaturesAllThirteenLiveShareOperations(t *testing.T) {
	a, calls := optionalFixture(t, optionalLiveShareBundle)
	l := &a.optionalFeatures.live
	tests := []struct {
		method string
		run    func()
		args   []any
		reply  string
	}{
		{"relay", a.optionalReadRelay, nil, `{"effective":"https://relay.example","override":"https://relay.example"}`},
		{"setRelay", func() { l.relay = "https://relay.example"; a.optionalSaveRelay(false) }, []any{map[string]any{"relayUrl": "https://relay.example"}}, `{}`},
		{"identity", a.optionalReadIdentity, []any{map[string]any{}}, `{"state":"verified","displayName":"Fixture Owner"}`},
		{"testRelay", func() { a.optionalTestLive("testRelay") }, nil, `{"ok":true}`},
		{"testPublish", func() { a.optionalTestLive("testPublish") }, []any{map[string]any{"sessionId": "source-session"}}, `{"ok":true}`},
		{"create", func() { l.title = "Fixture title"; l.ttl = "60"; l.accessMode = "open"; a.optionalCreateShare() }, []any{map[string]any{"sessionId": "source-session", "sessionTitle": "Fixture title", "accessMode": "open", "ttlMinutes": float64(60), "allowsFork": false, "sessionMode": "view"}}, `{"shareId":"share-1","link":"https://relay.example/s/share-1"}`},
		{"list", a.optionalListShares, nil, `{"shares":[]}`},
		{"addSessions", func() {
			a.optionalShareAction("addSessions", map[string]any{"shareId": "share-1", "sessionIds": []string{"source-session"}})
		}, []any{map[string]any{"shareId": "share-1", "sessionIds": []string{"source-session"}}}, `{"shareId":"share-1","sessionIds":["source-session"]}`},
		{"capabilities", a.optionalReadCapabilities, nil, `{"capabilities":[]}`},
		{"setCapabilities", func() { l.selected = "share-1"; a.optionalSaveCapabilities() }, []any{map[string]any{"shareId": "share-1", "viewerPluginAccess": "none", "viewerPlugins": []optionalPluginPolicy{}}}, `{"shareId":"share-1","viewerPluginAccess":"none","viewerPlugins":[]}`},
		{"updatePermissions", func() { l.selected = "share-1"; l.editExpiry = true; l.editNever = true; a.optionalUpdatePermissions() }, []any{map[string]any{"shareId": "share-1", "sessionMode": "view", "allowsFork": false, "ttlMinutes": nil}}, `{"shareId":"share-1","sessionMode":"view","allowsFork":false}`},
		{"audit", func() { l.selected = "share-1"; a.optionalReadAudit() }, []any{map[string]any{"shareId": "share-1"}}, `{"events":[]}`},
		{"stop", func() { a.optionalShareAction("stop", map[string]any{"shareId": "share-1"}) }, []any{map[string]any{"shareId": "share-1"}}, `{"ok":true}`},
	}
	seen := map[string]bool{}
	for _, test := range tests {
		t.Run(test.method, func(t *testing.T) {
			before := len(*calls)
			test.run()
			if len(*calls) != before+1 {
				t.Fatalf("expected one call, got %d", len(*calls)-before)
			}
			call := (*calls)[before]
			optionalAssertRemote(t, call, "liveshareShares", test.method, test.args)
			seen[test.method] = true
			optionalReply(call, test.reply)
			for a.optionalFeatures.busy != "" {
				last := (*calls)[len(*calls)-1]
				optionalReply(last, `{"shares":[]}`)
			}
		})
	}
	if len(seen) != 13 {
		t.Fatal(seen)
	}
}
func TestOptionalFeaturesCreateRequiresExplicitAccessAndSafePermissions(t *testing.T) {
	a, calls := optionalFixture(t, optionalLiveShareBundle)
	l := &a.optionalFeatures.live
	l.ttl = "60"
	a.optionalCreateShare()
	if len(*calls) != 0 || a.optionalFeatures.error == "" {
		t.Fatal("implicit access mode was accepted")
	}
	l.accessMode = "selected"
	a.optionalCreateShare()
	if len(*calls) != 0 {
		t.Fatal("selected share without identities")
	}
	l.subjects = "alpha, beta,alpha"
	a.optionalCreateShare()
	request := (*calls)[0].args[0].(map[string]any)["args"].([]any)[0].(map[string]any)
	if request["sessionMode"] != "view" || request["allowsFork"] != false {
		t.Fatal(request)
	}
	if !reflect.DeepEqual(request["allowedSubjectIds"], []string{"alpha", "beta"}) {
		t.Fatal(request)
	}
	for _, text := range []string{"0", "-1", "NaN", "+Inf", "no"} {
		if _, err := optionalTTL(text); err == nil {
			t.Fatalf("accepted ttl %q", text)
		}
	}
}
func TestOptionalFeaturesCapabilitySelectionDoesNotBroaden(t *testing.T) {
	a, calls := optionalFixture(t, optionalLiveShareBundle)
	l := &a.optionalFeatures.live
	l.selected = "s"
	l.capabilities = []optionalCapability{{Plugin: "files", Endpoints: []string{"read", "write"}}, {Plugin: "terminal", Endpoints: []string{"run"}}}
	l.selectedEndpoints = map[string]bool{"files/read": true}
	a.optionalSaveCapabilities()
	optionalAssertRemote(t, (*calls)[0], "liveshareShares", "setCapabilities", []any{map[string]any{"shareId": "s", "viewerPluginAccess": "custom", "viewerPlugins": []optionalPluginPolicy{{Plugin: "files", Mode: "selected", Endpoints: []string{"read"}}}}})
}
func TestOptionalFeaturesOwnerLoginExternalAndEpochGuard(t *testing.T) {
	a, calls := optionalFixture(t, optionalLiveShareBundle)
	var opened []string
	a.optionalFeatures.openURL = func(url string) error { opened = append(opened, url); return nil }
	a.optionalOwnerLogin()
	if (*calls)[0].service != "nativeOptional" || (*calls)[0].method != "ownerLoginPage" {
		t.Fatal((*calls)[0])
	}
	optionalReply((*calls)[0], `{"url":"http://127.0.0.1:4111/official-owner-login"}`)
	if len(opened) != 1 {
		t.Fatal(opened)
	}
	a.optionalReadIdentity()
	call := (*calls)[len(*calls)-1]
	a.plugins.Detail = ""
	a.syncOptionalFeaturesPage()
	optionalReply(call, `{"state":"verified","displayName":"Late Owner"}`)
	if strings.Contains(a.optionalFeatures.live.identity, "Late") {
		t.Fatal("late identity applied")
	}
}
func TestOptionalFeaturesImportWorkspaceCarrierAndSinglePoll(t *testing.T) {
	a, calls := optionalFixture(t, optionalChatImportBundle)
	i := &a.optionalFeatures.chatImport
	i.filePath = "C:\\fixtures\\chat.zip"
	refresh := 0
	a.optionalFeatures.refreshSessions = func() { refresh++ }
	a.optionalStartImport()
	optionalAssertRemote(t, (*calls)[0], "workspace", "create", []any{map[string]any{"path": a.project.Path}})
	optionalReply((*calls)[0], `{"workspace":{"workspaceId":"workspace-official"},"created":true}`)
	if call := (*calls)[1]; call.service != "nativeOptional" || call.method != "importStart" || !reflect.DeepEqual(call.args, []any{map[string]any{"filePath": i.filePath, "workspaceId": "workspace-official"}}) {
		t.Fatal(call)
	}
	optionalReply((*calls)[1], `{"importId":"import-1","bytes":1024,"maxUploadBytes":4096}`)
	now := time.Unix(1000, 0)
	a.optionalPollImport(now)
	a.optionalPollImport(now)
	if len(*calls) != 3 {
		t.Fatal("multiple pending readers")
	}
	optionalReply((*calls)[2], `{"frames":[{"type":"progress","done":2,"total":3}],"closed":false,"cancelled":false}`)
	if i.done != 2 || i.total != 3 {
		t.Fatal(*i)
	}
	a.optionalPollImport(now)
	if len(*calls) != 3 {
		t.Fatal("no poll pacing")
	}
	a.optionalPollImport(now.Add(time.Second))
	optionalReply((*calls)[3], `{"frames":[{"type":"outcome","outcome":{"ok":true,"value":{"imported":3}}}],"closed":true,"cancelled":false}`)
	if refresh != 1 || i.id != "" || !strings.Contains(i.outcome, "导入完成") {
		t.Fatalf("refresh=%d import=%+v", refresh, *i)
	}
}
func TestOptionalFeaturesLateImportStartCancelledAfterPageLeave(t *testing.T) {
	a, calls := optionalFixture(t, optionalChatImportBundle)
	a.optionalFeatures.chatImport.filePath = "chat.zip"
	a.optionalStartImport()
	optionalReply((*calls)[0], `{"workspace":{"workspaceId":"workspace-1"}}`)
	start := (*calls)[1]
	a.plugins.Detail = ""
	a.syncOptionalFeaturesPage()
	optionalReply(start, `{"importId":"late-import","bytes":1,"maxUploadBytes":9}`)
	if len(*calls) != 3 || (*calls)[2].method != "importCancel" || !reflect.DeepEqual((*calls)[2].args, []any{map[string]any{"importId": "late-import"}}) {
		t.Fatalf("late start not cancelled: %#v", *calls)
	}
	if a.optionalFeatures.chatImport.id != "" {
		t.Fatal("late start installed")
	}
}
func TestOptionalFeaturesCloseCancelsAndIgnoresLatePoll(t *testing.T) {
	a, calls := optionalFixture(t, optionalChatImportBundle)
	a.optionalFeatures.chatImport.id = "running"
	refresh := 0
	a.optionalFeatures.refreshSessions = func() { refresh++ }
	a.optionalPollImport(time.Unix(1, 0))
	poll := (*calls)[0]
	a.closeOptionalFeatures()
	a.closeOptionalFeatures()
	if len(*calls) != 2 || (*calls)[1].method != "importCancel" {
		t.Fatal(*calls)
	}
	optionalReply(poll, `{"frames":[{"type":"outcome","outcome":{"ok":true,"value":{}}}],"closed":true}`)
	if refresh != 0 || a.optionalFeatures.chatImport.outcome != "" {
		t.Fatal("late outcome applied")
	}
}
func TestOptionalFeaturesPickerLimitsErrorsAndCancel(t *testing.T) {
	a, calls := optionalFixture(t, optionalChatImportBundle)
	a.optionalFeatures.pickZip = func(done func(string, error)) { done("archive.zip", nil) }
	a.optionalPickImport()
	if a.optionalFeatures.chatImport.filePath != "archive.zip" {
		t.Fatal("picker result")
	}
	a.optionalImportLimits()
	optionalAssertRemote(t, (*calls)[0], "deepseekChatImport", "limits", nil)
	optionalReply((*calls)[0], `{"maxUploadBytes":1234567}`)
	if a.optionalFeatures.chatImport.maxBytes != 1234567 {
		t.Fatal("fake limit")
	}
	a.optionalFeatures.chatImport.id = "running"
	a.optionalCancelImport()
	a.optionalCancelImport()
	if len(*calls) != 2 {
		t.Fatal("duplicate cancel")
	}
	optionalReply((*calls)[1], `{"cancelled":true}`)
	if a.optionalFeatures.chatImport.id != "" {
		t.Fatal("cancel still running")
	}
	a.optionalImportLimits()
	(*calls)[2].done(nil, errors.New("owner required"))
	if a.optionalFeatures.error != "owner required" {
		t.Fatal("error not surfaced")
	}
}
func TestOptionalFeaturesProjectOwnerRefreshGate(t *testing.T) {
	a, calls := optionalFixture(t, optionalLiveShareBundle)
	a.admin.client = &dsh.Client{}
	a.optionalFeatures.bundle, a.optionalFeatures.owner, a.optionalFeatures.ready = "", nil, false
	view := optionalFixtureView(a, 780, 550, func(c *ui.Context) { a.optionalBundleSection(c, a.plugins.Bundles[0]) })
	if len(*calls) != 1 || (*calls)[0].owner != a.client || (*calls)[0].owner == a.admin.client || (*calls)[0].service != "nativeOptional" || (*calls)[0].method != "refresh" || len((*calls)[0].args) != 0 {
		t.Fatalf("refresh must use current project owner: %#v", *calls)
	}
	a.optionalReadRelay()
	if len(*calls) != 1 || a.optionalFeatures.ready || view.HasText("创建分享") {
		t.Fatal("business operation available before project refresh")
	}
	(*calls)[0].done(nil, errors.New("native/restart-required: fixture restart reason"))
	if a.optionalFeatures.ready || !strings.Contains(a.optionalFeatures.error, "fixture restart reason") {
		t.Fatal("refresh failure did not remain visible")
	}
	a.optionalRefresh()
	optionalReply((*calls)[1], `{"refreshed":true,"warnings":[]}`)
	a.optionalReadRelay()
	if !a.optionalFeatures.ready || len(*calls) != 3 || (*calls)[2].owner != a.client || (*calls)[2].owner == a.admin.client {
		t.Fatalf("project owner was not retained: %#v", *calls)
	}
	optionalAssertRemote(t, (*calls)[2], "liveshareShares", "relay", nil)
}
func TestOptionalFeaturesRemoteFailureCannotReportMutationSuccess(t *testing.T) {
	failure := `{"__dshRemoteFailure":true,"error":{"code":"liveshare/owner-required","message":"请先登录所有者"}}`
	for _, method := range []string{"stop", "updatePermissions", "setCapabilities"} {
		t.Run(method, func(t *testing.T) {
			a, calls := optionalFixture(t, optionalLiveShareBundle)
			a.optionalFeatures.live.selected = "share-fixture"
			a.optionalShareAction(method, map[string]any{"shareId": "share-fixture"})
			optionalReply((*calls)[0], failure)
			if len(*calls) != 1 || a.optionalFeatures.notice != "" || a.optionalFeatures.live.selected != "share-fixture" || !strings.Contains(a.optionalFeatures.error, "liveshare/owner-required") || !strings.Contains(a.optionalFeatures.error, "请先登录所有者") {
				t.Fatalf("failed mutation treated as success: %+v", a.optionalFeatures)
			}
		})
	}
	a, calls := optionalFixture(t, optionalChatImportBundle)
	a.optionalFeatures.chatImport.filePath = "chat.zip"
	a.optionalStartImport()
	optionalReply((*calls)[0], failure)
	if len(*calls) != 1 || a.optionalFeatures.busy != "" || !strings.Contains(a.optionalFeatures.error, "liveshare/owner-required") {
		t.Fatal("workspace failure started an import or hid official error")
	}
}
func TestOptionalFeaturesPermissionEditsPreserveExpiryAndExistingPolicies(t *testing.T) {
	a, calls := optionalFixture(t, optionalLiveShareBundle)
	l := &a.optionalFeatures.live
	l.selected, l.editTTL, l.editWrite = "s", "60", true
	a.optionalUpdatePermissions()
	optionalAssertRemote(t, (*calls)[0], "liveshareShares", "updatePermissions", []any{map[string]any{"shareId": "s", "sessionMode": "write", "allowsFork": false}})
	optionalReply((*calls)[0], `{}`)
	optionalReply((*calls)[1], `{"shares":[]}`)
	a.optionalSelectShare(optionalShare{ID: "s", ViewerPluginAccess: "custom", ViewerPlugins: []optionalPluginPolicy{{Plugin: "files", Mode: "all"}, {Plugin: "temporarily-offline", Mode: "selected", Endpoints: []string{"read"}}}})
	optionalReply((*calls)[2], `{"capabilities":[{"plugin":"files","endpoints":["read","write"]}]}`)
	a.optionalSaveCapabilities()
	optionalAssertRemote(t, (*calls)[3], "liveshareShares", "setCapabilities", []any{map[string]any{"shareId": "s", "viewerPluginAccess": "custom", "viewerPlugins": []optionalPluginPolicy{{Plugin: "files", Mode: "all"}, {Plugin: "temporarily-offline", Mode: "selected", Endpoints: []string{"read"}}}}})
	// Dormant policies under an explicit none policy must not become enabled.
	b, second := optionalFixture(t, optionalLiveShareBundle)
	b.optionalSelectShare(optionalShare{ID: "s", ViewerPluginAccess: "none", ViewerPlugins: []optionalPluginPolicy{{Plugin: "files", Mode: "all"}}})
	optionalReply((*second)[0], `{"capabilities":[{"plugin":"files","endpoints":["read","write"]}]}`)
	b.optionalSaveCapabilities()
	optionalAssertRemote(t, (*second)[1], "liveshareShares", "setCapabilities", []any{map[string]any{"shareId": "s", "viewerPluginAccess": "none", "viewerPlugins": []optionalPluginPolicy{}}})
}
func TestOptionalFeaturesLateImportCancelStaysWithOriginalProjectOwner(t *testing.T) {
	a, calls := optionalFixture(t, optionalChatImportBundle)
	original := a.client
	a.admin.client = &dsh.Client{}
	a.optionalFeatures.chatImport.filePath = "chat.zip"
	a.optionalStartImport()
	optionalReply((*calls)[0], `{"workspace":{"workspaceId":"project-workspace"}}`)
	start := (*calls)[1]
	if (*calls)[0].owner != original || start.owner != original || start.owner == a.admin.client {
		t.Fatal("import was dispatched to an administration owner")
	}
	a.client = &dsh.Client{}
	a.syncOptionalFeaturesPage()
	// A new feature page may already own a different project when start returns.
	a.optionalFeatures.bundle, a.optionalFeatures.owner, a.optionalFeatures.ready = optionalChatImportBundle, a.client, true
	optionalReply(start, `{"importId":"late-original-import","bytes":1,"maxUploadBytes":100}`)
	cancel := (*calls)[2]
	if cancel.owner != original || cancel.owner == a.client || cancel.method != "importCancel" || a.optionalFeatures.chatImport.id != "" {
		t.Fatalf("late task cancelled on wrong owner: %#v", cancel)
	}
	// Closing an already running task also targets its original owner.
	a.optionalFeatures.owner = original
	a.optionalFeatures.chatImport.id = "active-original-import"
	a.closeOptionalFeatures()
	if (*calls)[3].owner != original || (*calls)[3].method != "importCancel" {
		t.Fatal("close used later project owner")
	}
}
func TestOptionalFeaturesExplicitCancelSuppressesPendingImportOutcome(t *testing.T) {
	a, calls := optionalFixture(t, optionalChatImportBundle)
	i := &a.optionalFeatures.chatImport
	i.id = "running"
	refresh := 0
	a.optionalFeatures.refreshSessions = func() { refresh++ }
	a.optionalPollImport(time.Unix(1, 0))
	a.optionalCancelImport()
	optionalReply((*calls)[0], `{"frames":[{"type":"outcome","outcome":{"ok":true,"value":{}}}],"closed":true}`)
	if refresh != 0 || i.outcome != "" || i.id != "running" || !i.cancelling {
		t.Fatal("pending outcome raced explicit cancel")
	}
	optionalReply((*calls)[1], `{"cancelled":true}`)
	if i.id != "" || !strings.Contains(i.outcome, "已取消") {
		t.Fatal("cancel did not finish")
	}
}
func TestOptionalFeaturesUIEvidence(t *testing.T) {
	a, _ := optionalFixture(t, optionalLiveShareBundle)
	l := &a.optionalFeatures.live
	l.relay = "https://relay.example"
	l.effectiveRelay = l.relay
	l.identity = "已验证 · Fixture Owner"
	l.title = "项目交接"
	l.ttl = "60"
	l.accessMode = "selected"
	l.subjects = "fixture-viewer"
	a.optionalFeatures.loaded = true
	l.shares = []optionalShare{{ID: "share-fixture", Title: "项目交接", Link: "https://relay.example/s/fixture", SessionMode: "view", ExpiresAt: "2026-12-06T16:00:00Z"}}
	view := optionalFixtureView(a, 860, 1180, func(c *ui.Context) { a.optionalBundleSection(c, a.plugins.Bundles[0]) })
	for _, label := range []string{"创建分享", "允许写入会话", "允许分叉会话", "刷新分享列表", "项目交接"} {
		if !view.HasText(label) {
			t.Fatalf("missing %s", label)
		}
	}
	optionalScreenshot(t, view, "liveshare-native")
	l.selected = "share-fixture"
	l.editTTL = "60"
	l.capabilities = []optionalCapability{{Plugin: "workspaceFiles", Package: "@deepseek-ai/dsh-api-workspace-files", Endpoints: []string{"read", "search"}, Descriptions: map[string]string{"read": "只读访问工作区文件"}}}
	l.selectedEndpoints = map[string]bool{"workspaceFiles/read": true}
	l.audit = []optionalAuditEvent{{ID: "audit-1", Action: "share.created", CreatedAt: "2026-12-06 15:00", Actor: "Fixture Owner", Detail: json.RawMessage(`{"mode":"view"}`)}}
	manage := optionalFixtureView(a, 860, 1050, a.optionalSelectedShare)
	optionalScreenshot(t, manage, "liveshare-permissions-native")
	imp, _ := optionalFixture(t, optionalChatImportBundle)
	imp.optionalFeatures.chatImport.filePath = "C:\\fixtures\\deepseek-export.zip"
	imp.optionalFeatures.chatImport.maxBytes = 67108864
	imp.optionalFeatures.chatImport.id = "fixture-import"
	imp.optionalFeatures.chatImport.pending = true
	imp.optionalFeatures.chatImport.done = 7
	imp.optionalFeatures.chatImport.total = 12
	iv := optionalFixtureView(imp, 760, 480, func(c *ui.Context) { imp.optionalBundleSection(c, imp.plugins.Bundles[0]) })
	if !iv.HasText("7 / 12") || !iv.HasText("取消导入") {
		t.Fatal(iv.Texts())
	}
	optionalScreenshot(t, iv, "deepseek-import-native")
}
