package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Use the production window view, settings registry and Host dispatcher. Only
// the other end of the transport is simulated for the signed-in export flow.
func chatImportTestHost(t *testing.T, a *desktop) *dsh.Client {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node unavailable")
	}
	boot := filepath.Join(a.runtimeDir, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js")
	if err := os.MkdirAll(filepath.Dir(boot), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boot, []byte("// transport fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := a.workspaceHostConfig(a.project.Path, false)
	cfg.BridgePath, cfg.NodePath = filepath.Join(a.runtimeDir, "import.mjs"), node
	const script = `import {createInterface} from "node:readline";
console.log(JSON.stringify({kind:"ready",clientModules:["@deepseek-ai/dsh-deepseek-chat-import"]}));
for await(const line of createInterface({input:process.stdin})) {
 const q=JSON.parse(line);
 const req=q.args?.[0];
 let value={};
 switch(q.service+"/"+q.method){
 case "account/getState": value={status:"credential-stored"};break;
 case "account/getProfile": value={status:"ready",value:{name:"Test"}};break;
 case "settings/describe":value={namespaces:[],writable:true};break;
 case "nativeOptional/refresh":value={refreshed:true};break;
 case "remote/invoke":
   if(req.namespace==="deepseekChatImport" && req.method==="limits")value={maxUploadBytes:10485760,account:true};
   if(req.namespace==="workspace" && req.method==="create")value={workspace:{workspaceId:"test-workspace"}};
   break;
 case "nativeOptional/importStart":
   if(req.account && req.client && !req.filePath && req.workspaceId==="test-workspace")value={importId:"test-import"};
   break;
 case "nativeOptional/importNext":
   if(req.importId==="test-import")value={frames:[{type:"export",state:"waiting"}]};
   break;
 case "nativeOptional/importCancel":
   value={ok:req.importId==="test-import"};break;
 }
 console.log(JSON.stringify({kind:"response",id:q.requestId,ok:true,value}));
}`
	if err := os.WriteFile(cfg.BridgePath, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	client, err := dsh.New(a.ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestOptionalFeaturesChatImportWindow(t *testing.T) {
	runChatImportWindow(t, "")
}

// With an installed official profile use a fresh signed-out home and exercise
// only the declared module and its limits. Never initiate a real export.
func TestOptionalFeaturesChatImportWindowInstalledSDK(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT for installed SDK")
	}
	profile, err := os.ReadFile(filepath.Join(root, "node_modules", "@deepseek-ai", "dsh-web-app", "cordis.patch.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(profile), "id: deepseek-chat-import") {
		t.Skip("profile predates default chat import")
	}
	runChatImportWindow(t, root)
}

func runChatImportWindow(t *testing.T, installedRoot string) {
	t.Helper()
	a := nativeViewFixture()
	a.stateDir, a.project.Path = t.TempDir(), t.TempDir()
	a.settings.locale = "zh-CN"
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	t.Cleanup(cancel)
	a.ctx = ctx
	updates := make(chan func(), 128)
	a.runtimeUI = func(fn func()) { updates <- fn }
	startPage := "account"
	if installedRoot != "" {
		startPage = "general"
		a.node, a.runtimeDir = os.Getenv("DSH_MYGO_TEST_NODE"), installedRoot
		client, err := dsh.New(ctx, a.workspaceHostConfig(a.project.Path, false))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		a.client = client
	} else {
		a.runtimeDir = t.TempDir()
		a.client = chatImportTestHost(t, a)
	}
	a.bindAdministration(a.client)
	a.refreshAccount()
	view := ui.NewTester(a.view, 1024, 768)
	view.SetLocale("zh-CN")
	wait := func(label string, ready func() bool) {
		t.Helper()
		timeout := time.After(12 * time.Second)
		for !ready() {
			select {
			case fn := <-updates:
				fn()
				view.Frame()
			case <-timeout:
				t.Fatalf("waiting for %s: %s / %s, %v", label, a.account.error, a.optionalFeatures.error, view.Texts())
			}
		}
	}
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatalf("click %s: %v; %v", label, err, view.Texts())
		}
		view.Frame()
	}
	button := func(label string, disabled bool) {
		t.Helper()
		n, ok := view.AccessByRole(ui.RoleButton, label)
		b, found := view.Find(label)
		if !ok || n.Disabled != disabled || !found || b.X < 0 || b.Y < 0 || b.X+b.W > 1024 || b.Y+b.H > 768 {
			t.Fatalf("button %s inaccessible: %v, %+v, %v", label, n, b, view.Texts())
		}
	}
	open := func() {
		t.Helper()
		click("账号菜单")
		click("设置")
		if a.settings.active != startPage || !view.HasText("导入 DeepSeek 会话") {
			t.Fatalf("missing default entry: %s %v", a.settings.active, view.Texts())
		}
		button("导入", false)
	}
	expand := func() {
		t.Helper()
		click("导入")
		wait("import limits", func() bool { return view.HasText("服务允许的归档上限：") })
		if a.settings.active != "general" {
			t.Fatalf("wrong page %s", a.settings.active)
		}
		button("选择 ZIP 归档", false)
		button("开始导入", true)
		if installedRoot == "" {
			if !view.HasText("10.0 MiB") {
				t.Fatalf("wrong limits: %v", view.Texts())
			}
			button("从账号导入", false)
		} else if view.HasText("从账号导入") {
			t.Fatal("signed-out account import exposed")
		}
	}
	wait("account", func() bool { return a.account.loaded })
	if installedRoot != "" {
		if a.accountSignedIn() || a.account.error != "" {
			t.Fatal("expected fresh signed-out home")
		}
		open()
		expand()
		t.Logf("official limits: %d bytes", a.optionalFeatures.chatImport.maxBytes)
		optionalScreenshot(t, view, "chat-import-sdk")
		click("收起")
		expand()
		return
	}
	open()
	optionalScreenshot(t, view, "chat-import-entry")
	expand()
	optionalScreenshot(t, view, "chat-import-general")
	click("从账号导入")
	if !view.HasText("向当前 DeepSeek 账号请求导出") || !view.HasText(a.project.Path) {
		t.Fatalf("confirmation: %v", view.Texts())
	}
	click("确认导入")
	wait("progress", func() bool { return view.HasText("正在等待 DeepSeek 完成导出") })
	if view.HasText("尚未选择归档") {
		t.Fatal("account export still prompts for a ZIP")
	}
	optionalScreenshot(t, view, "chat-import-progress")
	button("取消导入", false)
	click("取消导入")
	wait("cancelled", func() bool { return view.HasText("导入已取消") })
	click("账号与余额")
	click("通用设置")
	if view.HasText("导入已取消") || view.HasText("选择 ZIP 归档") {
		t.Fatal("stale import state after navigation")
	}
	expand()
	click("关闭")
	open()
	expand()
}
