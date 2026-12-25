package app

import (
	"strconv"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo/ui"
)

// ChatNodeKind is the keyed dispatch key of the official
// `conversation.chat.node` slot. The keys and their renderer files are the
// registrations in ui-chat/src/client/chat/register-node-renderers.ts:43-103
// (the slot itself is declared at ui-chat/src/client/apply.ts:246 and consumed
// by ChatNodeSeat.tsx:166). A package outside ui-chat contributes its own key,
// e.g. `tool-call` (ui-tool/src/client/apply.ts:37-43), `question-reply`
// (ui-user-questions/src/client/index.ts:396-400), `workflow-run`
// (ui-workflow-run/src/client/index.ts:33-40) and `command-input`
// (ui-goal/src/client/index.ts:81-85).
type ChatNodeKind string

const (
	ChatNodeUser             ChatNodeKind = "user"              // UserMessageNodeView, MessageItem.tsx:333-362
	ChatNodeSteering         ChatNodeKind = "steering"          // same view, register-node-renderers.ts:48-51
	ChatNodeContext          ChatNodeKind = "context"           // ContextMessageNodeView
	ChatNodeTurnTrigger      ChatNodeKind = "turn-trigger"      // TurnTriggerNodeView
	ChatNodeSystemPrompt     ChatNodeKind = "system-prompt"     // SystemPromptRow.tsx
	ChatNodeAssistantStep    ChatNodeKind = "assistant-step"    // AssistantNodeView.tsx
	ChatNodeCommand          ChatNodeKind = "command"           // CommandNodeView
	ChatNodeManualCompaction ChatNodeKind = "manual-compaction" // ManualCompactionNodeView
	ChatNodeCompaction       ChatNodeKind = "compaction"        // CompactionNodeView
	ChatNodeInheritedHistory ChatNodeKind = "inherited-history" // InheritedHistoryNodeView
	ChatNodeModelRetry       ChatNodeKind = "model-retry"       // RetryNodeView
	ChatNodeTurnError        ChatNodeKind = "turn-error"        // TurnErrorNodeView
	ChatNodeTurnMaxTokens    ChatNodeKind = "turn-max-tokens"   // TurnMaxTokensNodeView
	ChatNodeTurnProcess      ChatNodeKind = "turn-process"      // TurnProcessNodeView
	ChatNodeTurnTail         ChatNodeKind = "turn-tail"         // TurnTailNodeView
	ChatNodeUnknown          ChatNodeKind = "unknown"           // UnknownNodeView
	ChatNodeToolCall         ChatNodeKind = "tool-call"         // ui-tool ToolCallTree
	ChatNodeWorkflowRun      ChatNodeKind = "workflow-run"      // ui-workflow-run WorkflowRunPanel
)

// MyGo-only keys. The official slot only dispatches kinds it knows, so adding a
// key is an allowed extension (the plugin interface is a superset); each maps a
// real official render unit that this build keeps as its own row because the
// transcript projection is row-based:
//
//   - reasoning: a reasoning block inside AssistantMarkdown
//     (ui-chat/src/client/chat/AssistantMarkdown.tsx:88-120), split out so the
//     disclosure state of one block survives streaming updates.
//   - attachment: the image gallery block of an assistant message
//     (`conversation.chat.message.images` in AssistantMarkdown.tsx:107-120).
const (
	ChatNodeReasoning  ChatNodeKind = "mygo.reasoning"
	ChatNodeAttachment ChatNodeKind = "mygo.attachment"
)

// officialChatNodeSlot is the official keyed slot declaration in Go form: one
// session-scoped, keyed seat whose owner props are ChatNodeOwnerProps and whose
// per-key props are the ChatNodeDataMap payloads
// (ui-chat/src/client/contract/slots.ts:462-500). Native plugin contributions
// cannot express the key yet — internal/nativeplugin's SlotDecl has no key
// field and the compiler lowers only name/id/component
// (tools/native-plugin-compiler/src/compile.ts:939-946) — so this table is the
// shape the runtime and compiler must grow into; see chatNodeSeatGap.
var officialChatNodeSlot = slotsapi.SlotMap{
	"conversation.chat.node": {
		Kind:  slotsapi.KindKeyed,
		Scope: slotsapi.ScopeSession,
		Owner: "ChatNodeOwnerProps: { node: ChatConversationViewNode, sessionId, t, useAccess, useChat, ... } (ui-chat/src/client/contract/slots.ts:287-300)",
		KeyProps: map[string]any{
			string(ChatNodeUser):          "UserMessageNode { content, time, source, referenceLabels?, skillNames? } (ui-chat/src/client/contract/snapshot.ts)",
			string(ChatNodeAssistantStep): "AssistantChatData { status, turn, step, blocks, time, usage?, finalNode? } (ui-chat/src/client/contract/chat-nodes.ts:37-51)",
			string(ChatNodeToolCall):      "ToolChatData { root: ToolCallBlock } (ui-chat/src/client/contract/chat-nodes.ts:53-57)",
			string(ChatNodeWorkflowRun):   "WorkflowRunChatData { name, status, phases } (ui-workflow-run/workflow-definition.ts:31-35)",
			string(ChatNodeTurnProcess):   "TurnProcessChatData { turn, controlAnchorSeq, processStartSeq, answerAnchorSeq, answerStep, inlineReasoning, messageCount, toolCallCount, subagentCount } (chat-nodes.ts:106-117)",
			string(ChatNodeTurnTail):      "TurnTailChatData { turn, seq, time, closing, branchUnavailable, tokenUsage? } (chat-nodes.ts:93-104)",
		},
	},
}

// officialChatNodeChildren is the declaration a parent renders with; the keyed
// seat carries no children of its own.
var officialChatNodeChildren = officialChatNodeSlot.Children()

// chatNode is one render unit handed to a ChatNodeKind renderer. It carries the
// row projection, the Turn facts derived from session_meta, and the interaction
// state the official owner props supply at render time.
type chatNode struct {
	Kind        ChatNodeKind
	Message     transcriptMessage
	WorkflowRun *workflowRunData
	Turn        int
	Trajectory  bool
	// Hovered is the pointer state of the row wrapper; the official renderer
	// reads the framework's hover instead.
	Hovered bool
	// Row is set for the grouped process node.
	Row flowRow
	// Open is the explicit/derived disclosure state the owner passes to
	// disclosure rows and the process node (context.turnProcess.open).
	Open bool
	// Extra renders plugin nodes this build cannot place (see chatNodeSeatGap).
	Extra string
}

// chatNodeRenderer is one host registration on the keyed seat.
type chatNodeRenderer struct {
	Kind ChatNodeKind
	// Source is the official renderer this implementation mirrors.
	Source string
	Render func(a *desktop, c *ui.Context, node chatNode)
}

// officialChatNodeRenderers is the host's contribution to the seat, installed in
// init because the assistant renderer dispatches the Turn footer back through
// this same seat (a package-level literal would form an initialization cycle).
// A native plugin contribution of the same key would shadow/replace it in the
// official registry; the Go seat is intentionally a map so later plugin
// registration can install over a built-in entry once the key reaches the
// runtime.
var officialChatNodeRenderers = map[ChatNodeKind]chatNodeRenderer{}

func init() {
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeUser,
		Source: "ui-chat/src/client/chat/MessageItem.tsx:333-362",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.userNodeView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeAssistantStep,
		Source: "ui-chat/src/client/chat/AssistantNodeView.tsx + AssistantMarkdown.tsx",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.assistantNodeView(c, node.Message, node.Trajectory) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeReasoning,
		Source: "ui-chat/src/client/chat/AssistantMarkdown.tsx:88-120 (block split)",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.reasoningView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeToolCall,
		Source: "ui-tool/src/client/tool/ToolCallTree.tsx (root tool row)",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.toolView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeWorkflowRun,
		Source: "ui-workflow-run/src/client/WorkflowRunPanel.tsx",
		Render: func(a *desktop, c *ui.Context, node chatNode) {
			if node.WorkflowRun != nil {
				a.workflowRunPanel(c, *node.WorkflowRun)
			}
		},
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeTurnError,
		Source: "ui-chat/src/client/chat/MessageItem.tsx:132-147",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.turnErrorView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeCompaction,
		Source: "ui-chat/src/client/chat/CompactionItem.tsx",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.compactionView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeModelRetry,
		Source: "ui-chat/src/client/chat/MessageItem.tsx RetryNodeView (63-127)",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.modelRetryView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeSystemPrompt,
		Source: "ui-chat/src/client/chat/SystemPromptRow.tsx",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.systemPromptView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeContext,
		Source: "ui-chat/src/client/chat/ContextInjectionRow.tsx",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.contextInjectionView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeCommand,
		Source: "ui-chat/src/client/chat/CommandNodeView.tsx + GenericCommandCard.tsx",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.commandView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeManualCompaction,
		Source: "ui-chat/src/client/chat/CompactionCommandCard.tsx",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.compactionView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeInheritedHistory,
		Source: "ui-chat/src/client/chat/MessageItem.tsx:394-405",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.inheritedHistoryView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeTurnTrigger,
		Source: "ui-chat/src/client/chat/TurnTriggerNodeView.tsx:29-55",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.turnTriggerView(c, node.Message) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeTurnMaxTokens,
		Source: "ui-chat/src/client/chat/MessageItem.tsx:149-162",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.turnMaxTokensView(c) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeTurnProcess,
		Source: "ui-chat/src/client/chat/TurnProcessNodeView.tsx",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.processHeader(c, node.Row, node.Open) },
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeTurnTail,
		Source: "ui-chat/src/client/chat/TurnTailNodeView.tsx",
		Render: func(a *desktop, c *ui.Context, node chatNode) {
			a.turnTailView(c, node.Message, node.Turn, node.Open)
		},
	})
	registerOfficialChatNode(chatNodeRenderer{
		Kind:   ChatNodeUnknown,
		Source: "ui-chat/src/client/chat/MessageItem.tsx:424-436",
		Render: func(a *desktop, c *ui.Context, node chatNode) { a.unknownNodeView(c, node.Extra) },
	})
}

// registerOfficialChatNode installs one host renderer on the keyed seat. It is
// the Go counterpart of ctx.slots.register({ name: 'conversation.chat.node',
// key }) (ui-chat/src/client/chat/register-node-renderers.ts:43-103); plugin
// registrations from internal/nativeplugin will call it once SlotDecl carries
// the key.
func registerOfficialChatNode(renderer chatNodeRenderer) {
	officialChatNodeRenderers[renderer.Kind] = renderer
}

// renderChatNode dispatches one node through the seat. ok=false means the kind
// has no renderer; the caller then falls back to the unknown node, the official
// keyed-slot fallback (UnknownNodeView in register-node-renderers.ts:102-103).
func (a *desktop) renderChatNode(c *ui.Context, node chatNode) bool {
	renderer, ok := officialChatNodeRenderers[node.Kind]
	if !ok || renderer.Render == nil {
		return false
	}
	renderer.Render(a, c, node)
	return true
}

// nodeForMessage maps a transcript row onto its official chat node kind. The
// row kinds are the projection this build's transcript keeps (presentation.go);
// the mapping is the same split AssistantMarkdown and ChatView make when they
// group blocks into nodes.
func (a *desktop) nodeForMessage(message transcriptMessage, trajectory bool, hovered bool) chatNode {
	node := chatNode{Message: message, WorkflowRun: message.WorkflowRun, Trajectory: trajectory, Hovered: hovered}
	switch {
	case message.WorkflowRun != nil:
		node.Kind = ChatNodeWorkflowRun
	case message.TurnTrigger != nil:
		node.Kind = ChatNodeTurnTrigger
	case message.Command != nil && message.Kind == "manual-compaction":
		// A merged manual compaction owns its command row, ahead of the plain
		// compaction marker it carries.
		node.Kind = ChatNodeManualCompaction
	case message.Compaction != nil:
		node.Kind = ChatNodeCompaction
	case message.Retry != nil:
		node.Kind = ChatNodeModelRetry
	case message.System != nil:
		node.Kind = ChatNodeSystemPrompt
	case message.Context != nil:
		node.Kind = ChatNodeContext
	case message.Command != nil:
		if message.Kind == "manual-compaction" {
			node.Kind = ChatNodeManualCompaction
		} else {
			node.Kind = ChatNodeCommand
		}
	case message.Inherited != nil:
		node.Kind = ChatNodeInheritedHistory
	case message.Kind == "reasoning":
		node.Kind = ChatNodeReasoning
	case message.Tool != nil || message.Role == "tool":
		node.Kind = ChatNodeToolCall
	case message.Kind == "error":
		node.Kind = ChatNodeTurnError
	case message.Role == "user":
		node.Kind = ChatNodeUser
	default:
		node.Kind = ChatNodeAssistantStep
	}
	if turn, ok := a.sessionMeta.turnOfMessage(message); ok {
		node.Turn = turn
	}
	return node
}

// chatNodeSeatGap reports the installed plugin contributions that target
// `conversation.chat.node` but cannot carry a key through the native plugin IR.
// The superset rule forbids silently ignoring them: the caller renders one
// explicit unknown-node row per contribution instead. Returns the diagnostic
// label (plugin/component) for each.
func chatNodeSeatGap() []string {
	var gaps []string
	for _, contribution := range nativeSlots.Conversation() {
		if contribution.Name != "conversation.chat.node" {
			continue
		}
		name := contribution.Plugin + " / " + contribution.Component
		if contribution.ID != "" {
			name += " (" + contribution.ID + ")"
		}
		gaps = append(gaps, name)
	}
	return gaps
}

// unknownNodeView is UnknownNodeView's explicit fallback: a neutral row that
// names what could not be rendered instead of dropping it.
func (a *desktop) unknownNodeView(c *ui.Context, label string) {
	text := label
	if text == "" {
		text = "未知内容节点"
	}
	ui.Row(c).FillWidth().Padding(2, 0).Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Size(10, 10).Shrink(0).Radius(5).Margin(5, 0, 0, 0).Background(labelCaption)
		appText(c, text).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).Selectable().Grow(1).MinWidth(0)
	})
}

// chatNodeSeatDiagnostics draws the plugin-node gap once per flow, as the
// official fallback would at the node's position. The position is unknown
// because the key is missing, so it precedes the flow and names the plugin.
func (a *desktop) chatNodeSeatDiagnostics(c *ui.Context, gaps []string) {
	for _, gap := range gaps {
		label := officialStreamText(c, "插件消息节点未注册键：", "Plugin chat node without a dispatch key: ") + gap
		ui.Column(c).FillWidth().Padding(0, 32).Children(func() {
			a.unknownNodeView(c, label)
		})
	}
}

// chatNodeTurnProp formats a Turn number for plugin owner props, which cross the
// JS boundary as JSON numbers.
func chatNodeTurnProp(turn int) float64 { return float64(turn) }

// chatNodeSeqProp formats a durable seq for plugin owner props.
func chatNodeSeqProp(seq string) any {
	if value, err := strconv.ParseInt(seq, 10, 64); err == nil {
		return float64(value)
	}
	return seq
}
