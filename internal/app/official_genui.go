package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"dsh-mygo/internal/features/genui"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// A surface belongs to the message that authored it, not whichever conversation
// happens to be selected when an asynchronous callback completes.
type genuiSurfaceKey struct {
	Project, Session, Message string
	Block                     int
}

type genuiSurface struct {
	state *genui.State
	code  string
	spec  genui.Spec
}

// genuiPackage is the DSH plugin whose dsh-ui fence this desktop draws. The
// native renderer is that plugin's client half, not a MyGo built-in: it runs
// only while the connected Host reports the package in its active
// client-module graph. Without a Host connection (offline transcript view,
// tests) the desktop keeps showing content it already has.
const genuiPackage = "@changfenhuang/dsh-genui"

func (a *desktop) genuiPluginActive() bool {
	if a.client == nil {
		return true
	}
	return a.client.HasClientModule(genuiPackage)
}

func (a *desktop) assistantMarkdownCodeBlock(message transcriptMessage, hasSurface *bool) func(c *ui.Context, block *markdown.CodeBlockView) {
	owner := genuiSurfaceKey{Project: a.project.Path, Session: a.sessionID, Message: message.ID}
	client := a.client
	canSend := !message.Live && !message.Interrupted && !a.readOnlySession
	return func(c *ui.Context, block *markdown.CodeBlockView) {
		if !strings.EqualFold(block.Language, "dsh-ui") || !a.genuiPluginActive() {
			a.messageCodeBlock(c, block, message)
			return
		}
		key := owner
		key.Block = block.Index
		surface := a.genuiSurfaceFor(key, block.Code())
		if surface == nil {
			a.messageCodeBlock(c, block, message)
			return
		}
		*hasSurface = true
		if a.renderGenuiPanelFence(c, message, key, block.Code(), surface.spec) {
			return
		}
		root := ui.Column(c).Key(key).FillWidth().Role(ui.RoleGroup).Label("GenUI surface")
		root.Children(func() {
			options := genui.Options{
				State:   surface.state,
				HTML:    a.genuiHTML,
				Mermaid: a.genuiMermaid,
				MediaURL: func(source string) string {
					return resolveGenuiMedia(owner.Project, source)
				},
			}
			options.OnAction = func(action genui.Action) {
				if action.Kind == "open-file" || canSend && client != nil && owner.Session != "" {
					a.sendGenuiAction(owner, client, action)
				}
			}
			genui.Render(c, surface.spec, options)
		})
	}
}

// renderAssistantMarkdown keeps Markdown's normal block ordering and streaming
// renderer. Only a complete, valid dsh-ui fence replaces its own code block,
// and only while the GenUI plugin is active in the connected Host. The shared
// Options keeps its image cache across frames; per-message callbacks are
// installed only while the Markdown view is built.
func (a *desktop) renderAssistantMarkdown(c *ui.Context, message transcriptMessage, source string, live bool) {
	if a.genuiMermaid == nil && a.window != nil {
		a.genuiMermaid = genui.NewMermaidEngine(a.window).Render
	}
	options := a.markdownStyle()
	// At small widths give the space to table values before requiring a
	// horizontal scroll. Keep the user's preferred font size throughout.
	columnWidth := a.chatReadingWidth(c)
	if columnWidth < 400 {
		padding := max(float32(6), (columnWidth-240)/10)
		options.Theme.TableCellPadding[0] = padding / options.Theme.FontSize
	}
	hasSurface := false
	previousBlock, previousCodeBlock := options.Block, options.CodeBlock
	options.Block = a.assistantImageStackBlock
	options.CodeBlock = a.assistantMarkdownCodeBlock(message, &hasSurface)
	defer func() {
		options.Block, options.CodeBlock = previousBlock, previousCodeBlock
	}()
	var root ui.Element
	if live {
		root = markdown.Stream(c, source, options)
	} else {
		root = markdown.View(c, source, options)
	}
	// Match the grayscale text used by the question and draft, even for a
	// reply with a table or code. Never flatten native GenUI surfaces. Keep
	// large documents and images out of the per-message bitmap cache.
	if !hasSurface && len(source) <= 4096 && !strings.Contains(source, "![") && chatTextLayerFits(root.Bounds(), source) {
		root.Cache()
	}
	a.shelfSelection(c, root, message)
}

// Bounds describe the previous layout. On the first frame allow only short
// messages. Once measured, cap a layer at about 2 MiB at 1x (8 MiB at 2x).
func chatTextLayerFits(bounds ui.Rect, source string) bool {
	if bounds.W <= 0 || bounds.H <= 0 {
		return len(source) <= 256 && strings.Count(source, "\n") <= 4
	}
	return bounds.H <= 960 && bounds.W*bounds.H <= 512*1024
}

func (a *desktop) genuiSurfaceFor(key genuiSurfaceKey, code string) *genuiSurface {
	if surface := a.genuiSurfaces[key]; surface != nil && surface.code == code {
		return surface
	}
	specs := genui.Specs("```dsh-ui\n" + code + "\n```")
	if len(specs) != 1 {
		return nil
	}
	if a.genuiSurfaces == nil {
		a.genuiSurfaces = make(map[genuiSurfaceKey]*genuiSurface)
	}
	surface := a.genuiSurfaces[key]
	if surface == nil {
		surface = &genuiSurface{state: genui.NewState()}
		a.genuiSurfaces[key] = surface
	}
	surface.code, surface.spec = code, specs[0]
	return surface
}

// genuiActionPrompt preserves the official plugin's conversation contract:
// [genui-action] <action name> <JSON payload>. The renderer already supplies the
// official payload (including submit.answers); wrapping it changes that protocol.
func genuiActionPrompt(action genui.Action) (string, error) {
	name := strings.TrimSpace(action.ID)
	if name == "" {
		return "", fmt.Errorf("GenUI 动作缺少名称")
	}
	payload := action.Value
	if payload == nil {
		payload = map[string]any{"type": action.Kind}
		if len(action.Form) != 0 {
			payload.(map[string]any)["answers"] = action.Form
		}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return "[genui-action] " + name + " " + string(raw), nil
}

func (a *desktop) sendGenuiAction(owner genuiSurfaceKey, client *dsh.Client, action genui.Action) {
	// A disabled or uninstalled plugin leaves no live surface; a stale callback
	// from a control rendered before the change must not dispatch.
	if client != nil && !client.HasClientModule(genuiPackage) {
		return
	}
	// A stale UI callback must never target the newly selected conversation.
	if a.client != client || a.project.Path != owner.Project || a.sessionID != owner.Session || a.opening {
		return
	}
	if action.Kind == "open-file" {
		path := resolveGenuiMedia(owner.Project, action.ID)
		if a.openRightbarFileNoContext(path) {
			var line int64
			switch value := action.Form["line"].(type) {
			case int:
				line = int64(value)
			case int64:
				line = value
			}
			if line > 0 {
				a.documentPreviewRevealLine(path, int(min(line, int64(^uint(0)>>1))))
			}
		} else {
			a.openFilePreview(path)
		}
		return
	}
	if client == nil || a.readOnlySession {
		return
	}
	prompt, err := genuiActionPrompt(action)
	if err != nil {
		a.notice = "发送 GenUI 动作失败：" + err.Error()
		return
	}
	// Each explicit control event uses DSH's own queue/steer admission. A
	// simultaneous field blur must not swallow the button action following it.
	// Composer admission state and draft ownership remain with the composer.
	a.notice = ""
	mode := a.inputDeliveryMode(false)
	echoID := a.transcript.submissionEcho(prompt, nil, a.isRunning() && mode == "queue")
	promptID := a.transcript.echoRPCID(echoID)
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
		defer cancel()
		// Use the same DSH input admission as the composer, with no composer
		// attachments. Acceptance does not consume or clear the user's draft.
		err := client.SendPromptWithID(ctx, owner.Session, prompt, mode, nil, promptID)
		a.updateRuntimeUI(func() {
			if a.client != client {
				return
			}
			if err != nil && a.project.Path == owner.Project && a.sessionID == owner.Session {
				a.transcript.dropEcho(echoID)
				a.notice = "发送 GenUI 动作失败：" + err.Error()
			}
		})
	}()
}
