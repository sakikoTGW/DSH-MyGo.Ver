package app

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// sessionMeta consumes the installed SDK's follow snapshot and control feed.
// Those whole-log projections, not the displayed transcript or current page,
// are the source of cumulative readings. Missing capabilities stay absent.
type sessionMeta struct {
	turnRevision     uint64
	Activity         *sessionActivity
	Usage            *sessionUsage
	Context          *sessionContext
	ContextBreakdown *sessionContextBreakdown
	AgentPreset      string // e.g. the Agent Preset registry's ID; not permissions
	PermissionPreset string
	ModelSelection   *sessionModelSelection
	Origin           string
	ParentSession    string
	Subagents        []sessionSubagent // direct children; nil if no catalog was served
	SubagentTiming   *sessionSubagentTiming
	Team             *sessionTeam // nil if no Agent Teams roster was served
	// Inbox is the `inbox` projection's pending queue: the official QueueDock
	// reads next-turn rows, edit/remove/steer go through session/updateQueue.
	Inbox *sessionInbox

	// PlanActive and PlanPending are the `plan` projection's wire view
	// (`{active, pending}`) for this Session (packages/plan/plan-mode/src/
	// index.ts:80-142; the client chip reads `pending ? !active : active`).
	// PlanLoaded distinguishes "the projection has not arrived" from "inactive".
	PlanActive  bool
	PlanPending bool
	PlanLoaded  bool
	// PlanLeaving disables the chip while a `/plan` command is in flight;
	// PlanError keeps the admitted failure line. PlanPreview is the open plan
	// document overlay (ui-plan PlanPreview).
	PlanLeaving bool
	PlanError   string
	PlanPreview *planPreviewState

	// Message feedback is a Session sidecar (`messageFeedback` Remote). The
	// conversation block keeps the one Session list read and the dialog draft
	// here so every per-message control and the Session-level `/feedback`
	// dialog share it (ui-message-feedback/src/client/controller.ts:19-29).
	FeedbackLoaded      bool
	FeedbackLoading     bool
	FeedbackUnsupported bool
	FeedbackError       string
	MessageFeedback     map[string]feedbackItem
	// FeedbackDialog is the open dialog's draft and its transient toast; nil
	// while no dialog has ever opened in this Session.
	FeedbackDialog *feedbackDialogState

	// Review is the changed-files review tab's per-Session selection: which
	// Turn, which file index, and the two diff presentation toggles.
	Review *reviewState

	// Presented is the Session's `deliverables/presented` declarations folded
	// from the durable log; a Host that serves no such events leaves it nil and
	// the Turn tail renders no delivery section (Deliverables.tsx:46-50).
	Presented []presentedDelivery

	// A child Session's breadcrumb: the direct parent's title and the parent's
	// subagent catalog (the switcher's sibling list). SubagentNavLoaded marks the
	// catalog read so the first frame does not repeat it.
	ParentTitle      string
	Siblings         []sessionSubagent
	SiblingsLoaded   bool
	SiblingsLoading  bool
	SubagentMenuOpen bool

	// messageTimes maps a durable message event seq to its envelope time in
	// milliseconds. The conversation block keeps the message clock here because
	// the transcriptMessage struct is owned by the preview block and carries no
	// time field. Only user/message and assistant/message events are recorded.
	messageTimes map[int64]int64

	// The conversation stream needs Turn identity and Turn-level facts that the
	// transcript rows do not carry. They are folded here from the same durable
	// events the transcript replays, so history and the live follow window agree.
	//
	// messageTurns maps an assistant/message seq to its Turn; toolTurns does the
	// same for a tool call id (rows are addressed by call id, not seq).
	messageTurns map[int64]int
	toolTurns    map[string]int
	messageSteps map[int64]int
	toolSteps    map[string]int
	// turnStartSeqs and turnEndSeqs locate a Turn in durable event order.
	// A context injection between its start and end belongs to that Turn.
	turnStartSeqs map[int]int64
	turnEndSeqs   map[int]int64
	// turnStarts and turnEnds keep the turn/start and turn/end envelope times in
	// milliseconds. The process header's "用时" is turn end - start
	// (ui-chat/src/client/chat/TurnProcessNodeView.tsx:22-25).
	turnStarts map[int]int64
	turnEnds   map[int]int64
	// Live status may arrive before the transcript for an unopened session.
	// These watermarks alone never authorize an acknowledgement.
	lastStartTurn int
	lastEndTurn   int
	lastEndReason string
	// Fork cuts are event positions. turnEnds holds wall-clock times only.
	turnForks map[int]turnForkEvents
	// turnStopped and turnFailed keep the turn/end reason: stopped is
	// aborted/interrupted, failed is error (TurnProcessNodeView.tsx:20-30).
	// turnMaxTokens records the output-token ceiling outcome, which owns the
	// turn-max-tokens node (MessageItem.tsx:149-162).
	turnStopped   map[int]bool
	turnFailed    map[int]bool
	turnMaxTokens map[int]bool
	// turnAttempts accumulates one normalized usage sample per assistant/message,
	// and turnUsageInvalid marks a Turn whose attempt accounting cannot be proven
	// complete (an assistant/attempt retried or streamed without a message, a
	// malformed usage sample). token-meter's deriveTurnTokenUsage returns
	// undefined in exactly that case (packages/llm/token-meter/src/turn-usage.ts:169-274).
	turnAttempts     map[int][]turnUsageAttempt
	turnUsageInvalid map[int]bool
	// seenEvents dedupes durable event seqs. A live event reaches apply twice:
	// once through cacheSessionMetadata and once through readDisplayMetadata.
	seenEvents map[int64]struct{}

	baseline *int64
	seqs     map[string]int64
}

type sessionSelectedModel struct {
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoningEffort"`
}
type sessionModelSelection struct {
	LastUsed *sessionSelectedModel `json:"lastUsed"`
	Next     *sessionSelectedModel `json:"next"`
}

type sessionActivity struct {
	Turns        int64   `json:"turns"`
	Steps        int64   `json:"steps"`
	LLMMs        float64 `json:"llmMs"`
	ToolMs       float64 `json:"toolMs"`
	TTFTMs       float64 `json:"ttftMs"`
	TTFTSteps    int64   `json:"ttftSteps"`
	DecodeMs     float64 `json:"decodeMs"`
	DecodeTokens float64 `json:"decodeTokens"`
}

func (a *sessionActivity) DecodeSpeed() (float64, bool) {
	if a == nil || a.DecodeMs <= 0 {
		return 0, false
	}
	return a.DecodeTokens / (a.DecodeMs / 1000), true
}

type sessionUsage struct {
	UncachedInputTokens int64 `json:"uncachedInputTokens"`
	OutputTokens        int64 `json:"outputTokens"`
	CacheReadTokens     int64 `json:"cacheReadTokens"`
	CacheWriteTokens    int64 `json:"cacheWriteTokens"`
}

func (u sessionUsage) inputTokens() int64 {
	return u.UncachedInputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// TotalTokens is billed prompt plus completion. Reasoning is already in output.
func (u sessionUsage) TotalTokens() int64 { return u.inputTokens() + u.OutputTokens }

// CacheHit matches the official footer: no ratio for zero prompt input, and
// extra decimal precision when rounding would call a partial hit 100%.
func (u *sessionUsage) CacheHit() (string, bool) {
	if u == nil || u.inputTokens() == 0 {
		return "", false
	}
	input := u.inputTokens()
	missed := input - u.CacheReadTokens
	if missed == 0 {
		return "100", true
	}
	if rounded := (200*u.CacheReadTokens + input) / (2 * input); rounded < 100 {
		return strconv.FormatInt(rounded, 10), true
	}
	gap, places := missed*200, 1
	for gap <= input/10 {
		gap *= 10
		places++
	}
	loss := int64(5)
	for n := int64(1); n < 5; n++ {
		factor := 2*n + 1
		if gap <= factor*(input/10)+factor*(input%10)/10 {
			loss = n
			break
		}
	}
	return "99." + strings.Repeat("9", places-1) + strconv.FormatInt(10-loss, 10), true
}

type sessionContext struct {
	ContextWindow   *int64 `json:"contextWindow"`
	PressureTokens  *int64 `json:"pressureTokens"`
	ProjectedTokens *int64 `json:"projectedTokens"`
}

// Occupancy prefers the SDK's next-request projection over the last request's
// pressure. The independent breakdown estimate must not be used as its total.
func (c *sessionContext) Occupancy() (used, capacity int64, percent int, known bool) {
	if c == nil || c.ContextWindow == nil || *c.ContextWindow <= 0 {
		return 0, 0, 0, false
	}
	tokens := c.ProjectedTokens
	if tokens == nil {
		tokens = c.PressureTokens
	}
	if tokens == nil || *tokens < 0 {
		return 0, 0, 0, false
	}
	capacity = *c.ContextWindow
	return *tokens, capacity, int(math.Min(100, math.Round(100*float64(*tokens)/float64(capacity)))), true
}

type sessionContextBreakdown struct {
	SystemTokens  int64 `json:"systemTokens"`
	ToolsTokens   int64 `json:"toolsTokens"`
	MessageTokens int64 `json:"messageTokens"`
}

// tokenUsageRecord is the provider-reported TokenUsage carried by an
// assistant/message (SessionEventMap['assistant/message'].usage,
// packages/core/session/src/types.ts:356-364).
type tokenUsageRecord struct {
	InputTokens      *int64 `json:"inputTokens"`
	OutputTokens     *int64 `json:"outputTokens"`
	TotalTokens      *int64 `json:"totalTokens"`
	CacheReadTokens  *int64 `json:"cacheReadTokens"`
	CacheWriteTokens *int64 `json:"cacheWriteTokens"`
	ReasoningTokens  *int64 `json:"reasoningTokens"`
}

// turnUsageAttempt is one normalized provider attempt, the Go twin of
// NormalizedAttempt (packages/llm/token-meter/src/turn-usage.ts:29-37,
// normalizeUsage at :81-124).
type turnUsageAttempt struct {
	uncachedInput, output, total int64
	cacheRead, cacheWrite        int64
	reasoning                    int64
	hasCacheRead, hasCacheWrite  bool
	hasReasoning                 bool
	route                        string
}

// turnTokenUsage is the aggregate TurnTokenUsage the tail pill shows
// (ui-chat/src/client/contract/chat-nodes.ts:70-91). Optional buckets are
// present only when every attempt reported them, as aggregateAttempts does
// (token-meter/src/turn-usage.ts:126-159).
type turnTokenUsage struct {
	UncachedInputTokens, OutputTokens, TotalTokens int64
	CacheReadTokens, CacheWriteTokens              int64
	ReasoningTokens                                int64
	HasCacheRead, HasCacheWrite, HasReasoning      bool
	Routes                                         []string
}

type sessionSubagent struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Name      string `json:"name"`
	Mode      string `json:"mode"`
	CreatedAt int64  `json:"createdAt"`
}

type sessionSubagentTiming struct {
	SettledMs         int64                      `json:"settledMs"`
	Active            *sessionSubagentActiveTurn `json:"active"`
	LastTurnCompleted bool                       `json:"lastTurnCompleted"`
}

type sessionSubagentActiveTurn struct {
	Since   int64 `json:"since"`
	Through int64 `json:"through"`
}

type sessionTeam struct {
	Enabled bool                `json:"enabled"`
	Members []sessionTeamMember `json:"members"`
	Tasks   []sessionTeamTask   `json:"tasks"`
	Failure string              `json:"failure"`
}

type sessionTeamTask struct {
	ID, Subject, Description, Status           string
	Revision                                   int64
	OwnerName, OwnerID                         string
	Ready                                      bool
	BlockedBy, WriteScopes, WriteScopeWarnings []string
}

type sessionTeamMember struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role"`
	Phase string `json:"phase"`
	Error string `json:"error"`
}

// TurnTailNodeView uses the last visible event to decide eligibility, and the
// turn/end event for the actual cut. Older pages can arrive after the end.
type turnForkEvents struct {
	lastContent int64
	end         int64
}

func (m *sessionMeta) recordForkEvent(turn int, seq *int64, end bool) {
	if seq == nil || *seq < 0 || turn <= 0 {
		return
	}
	if m.turnForks == nil {
		m.turnForks = make(map[int]turnForkEvents)
	}
	f := m.turnForks[turn]
	if end {
		f.end = *seq
	} else {
		f.lastContent = max(f.lastContent, *seq)
	}
	m.turnForks[turn] = f
}

func (m *sessionMeta) replyForkBoundary(turn int, message transcriptMessage) (int64, bool) {
	f := m.turnForks[turn]
	seq := messageBoundarySeq(message.ID)
	if seq <= 0 || f.end <= seq || f.lastContent != seq || m.messageTurns[seq] != turn || m.turnFailed[turn] || message.Live {
		return 0, false
	}
	return f.end, true
}

// recordStreamEvent folds the durable facts the message stream renders beyond
// the transcript rows themselves: Turn boundaries, Turn identity of messages
// and tool calls, and Turn token accounting. It consumes only event types that
// carry those facts, and dedupes by durable seq because one live event reaches
// apply twice (cacheSessionMetadata and readDisplayMetadata).
//
// Official sources: SessionEventMap (packages/core/session/src/types.ts:300-400),
// TurnProcessNodeView.tsx:20-25 (reason and elapsed time), and
// token-meter/src/turn-usage.ts:178-274 (per-Turn usage folding).
func (m *sessionMeta) recordStreamEvent(eventType string, seq *int64, timestamp int64, data, surfaceOp json.RawMessage) {
	switch eventType {
	case "turn/start", "turn/end", "assistant/message", "assistant/attempt", "tool/call", "tool/result", "llm/retry", "deliverables/presented":
	default:
		return
	}
	if seq != nil {
		if _, seen := m.seenEvents[*seq]; seen {
			return
		}
		if m.seenEvents == nil {
			m.seenEvents = make(map[int64]struct{})
		}
		m.seenEvents[*seq] = struct{}{}
	}
	m.turnRevision++
	switch eventType {
	case "turn/start":
		var event struct {
			Turn int `json:"turn"`
		}
		if json.Unmarshal(data, &event) != nil || event.Turn <= 0 {
			return
		}
		m.lastStartTurn = max(m.lastStartTurn, event.Turn)
		if seq != nil && *seq >= 0 {
			if m.turnStartSeqs == nil {
				m.turnStartSeqs = make(map[int]int64)
			}
			m.turnStartSeqs[event.Turn] = *seq
		}
		if m.turnStarts == nil {
			m.turnStarts = make(map[int]int64)
		}
		if timestamp > 0 {
			m.turnStarts[event.Turn] = timestamp
		} else if _, ok := m.turnStarts[event.Turn]; !ok {
			m.turnStarts[event.Turn] = 0
		}
	case "turn/end":
		var event struct {
			Turn   int `json:"turn"`
			Reason struct {
				Kind string `json:"kind"`
			} `json:"reason"`
		}
		if json.Unmarshal(data, &event) != nil || event.Turn <= 0 {
			return
		}
		m.recordForkEvent(event.Turn, seq, true)
		if event.Turn >= m.lastEndTurn {
			m.lastEndTurn, m.lastEndReason = event.Turn, event.Reason.Kind
		}
		if seq != nil && *seq >= 0 {
			if m.turnEndSeqs == nil {
				m.turnEndSeqs = make(map[int]int64)
			}
			m.turnEndSeqs[event.Turn] = *seq
		}
		if m.turnEnds == nil {
			m.turnEnds = make(map[int]int64)
			m.turnStopped = make(map[int]bool)
			m.turnFailed = make(map[int]bool)
			m.turnMaxTokens = make(map[int]bool)
		}
		if timestamp > 0 {
			m.turnEnds[event.Turn] = timestamp
		} else if _, ok := m.turnEnds[event.Turn]; !ok {
			m.turnEnds[event.Turn] = 0
		}
		switch event.Reason.Kind {
		case "aborted", "interrupted":
			m.turnStopped[event.Turn] = true
		case "error":
			m.turnFailed[event.Turn] = true
		case "max-tokens":
			m.turnMaxTokens[event.Turn] = true
		}
	case "assistant/message":
		var event struct {
			Turn    int               `json:"turn"`
			Step    int               `json:"step"`
			Usage   *tokenUsageRecord `json:"usage"`
			Message struct {
				Source struct {
					Provider string `json:"provider"`
					Model    string `json:"model"`
				} `json:"source"`
			} `json:"message"`
		}
		if json.Unmarshal(data, &event) != nil || event.Turn <= 0 {
			return
		}
		if seq != nil {
			m.recordForkEvent(event.Turn, seq, false)
			if m.messageTurns == nil {
				m.messageTurns = make(map[int64]int)
			}
			m.messageTurns[*seq] = event.Turn
			if event.Step > 0 {
				if m.messageSteps == nil {
					m.messageSteps = make(map[int64]int)
				}
				m.messageSteps[*seq] = event.Step
			}
		}
		attempt, ok := normalizeTokenUsage(event.Usage)
		if !ok {
			m.invalidateTurnUsage(event.Turn)
			return
		}
		if event.Message.Source.Provider != "" && event.Message.Source.Model != "" {
			attempt.route = event.Message.Source.Provider + "/" + event.Message.Source.Model
		}
		if m.turnAttempts == nil {
			m.turnAttempts = make(map[int][]turnUsageAttempt)
		}
		m.turnAttempts[event.Turn] = append(m.turnAttempts[event.Turn], attempt)
	case "assistant/attempt":
		// A retried/failed attempt commits no surface message. Its accounting
		// lives in the stream records, which this block does not fold, so the
		// Turn's disclosure would be incomplete: token-meter/src/turn-usage.ts
		// returns undefined rather than an inferred number.
		var event struct {
			Turn int `json:"turn"`
			Step int `json:"step"`
		}
		if json.Unmarshal(data, &event) == nil && event.Turn > 0 {
			if seq != nil && event.Step > 0 {
				if m.messageSteps == nil {
					m.messageSteps = make(map[int64]int)
				}
				m.messageSteps[*seq] = event.Step
			}
			m.invalidateTurnUsage(event.Turn)
		}
	case "tool/call":
		var event struct {
			CallID string `json:"callId"`
			Turn   int    `json:"turn"`
			Step   int    `json:"step"`
		}
		if json.Unmarshal(data, &event) != nil || event.CallID == "" || event.Turn <= 0 {
			return
		}
		m.recordForkEvent(event.Turn, seq, false)
		if m.toolTurns == nil {
			m.toolTurns = make(map[string]int)
		}
		m.toolTurns[event.CallID] = event.Turn
		if event.Step > 0 {
			if m.toolSteps == nil {
				m.toolSteps = make(map[string]int)
			}
			m.toolSteps[event.CallID] = event.Step
		}
	case "tool/result":
		var event struct {
			Turn    int `json:"turn"`
			Message struct {
				Source struct {
					CallID string `json:"callId"`
				} `json:"source"`
				ToolCallID string `json:"toolCallId"`
			} `json:"message"`
		}
		if json.Unmarshal(data, &event) != nil || event.Turn <= 0 {
			return
		}
		if (sessionEvent{SurfaceOp: surfaceOp}).appendsSurface() {
			m.recordForkEvent(event.Turn, seq, false)
		}
		callID := event.Message.Source.CallID
		if callID == "" {
			callID = event.Message.ToolCallID
		}
		if callID == "" {
			return
		}
		if m.toolTurns == nil {
			m.toolTurns = make(map[string]int)
		}
		m.toolTurns[callID] = event.Turn
	case "llm/retry":
		var event struct{ Turn int }
		if json.Unmarshal(data, &event) == nil {
			m.recordForkEvent(event.Turn, seq, false)
		}
	case "deliverables/presented":
		m.recordPresentedEvent(data)
	}
}

// invalidateTurnUsage marks one Turn's accounting as unprovable, matching
// deriveTurnTokenUsage's invalid flag.
func (m *sessionMeta) invalidateTurnUsage(turn int) {
	if m.turnUsageInvalid == nil {
		m.turnUsageInvalid = make(map[int]bool)
	}
	m.turnUsageInvalid[turn] = true
}

// normalizeTokenUsage validates and normalizes one provider sample exactly as
// token-meter/src/turn-usage.ts:81-124 does: counts are non-negative safe
// integers, reasoning is a subset of output, and an exact total must agree with
// the prompt buckets it can see.
func normalizeTokenUsage(usage *tokenUsageRecord) (turnUsageAttempt, bool) {
	if usage == nil || !isTokenCount(usage.InputTokens) || !isTokenCount(usage.OutputTokens) {
		return turnUsageAttempt{}, false
	}
	attempt := turnUsageAttempt{uncachedInput: *usage.InputTokens, output: *usage.OutputTokens}
	if usage.CacheReadTokens != nil {
		if !isTokenCountValue(*usage.CacheReadTokens) {
			return turnUsageAttempt{}, false
		}
		attempt.cacheRead, attempt.hasCacheRead = *usage.CacheReadTokens, true
	}
	if usage.CacheWriteTokens != nil {
		if !isTokenCountValue(*usage.CacheWriteTokens) {
			return turnUsageAttempt{}, false
		}
		attempt.cacheWrite, attempt.hasCacheWrite = *usage.CacheWriteTokens, true
	}
	if usage.ReasoningTokens != nil {
		if !isTokenCountValue(*usage.ReasoningTokens) || *usage.ReasoningTokens > attempt.output {
			return turnUsageAttempt{}, false
		}
		attempt.reasoning, attempt.hasReasoning = *usage.ReasoningTokens, true
	}
	knownPrompt, ok := safeTokenSum(attempt.uncachedInput)
	if !ok {
		return turnUsageAttempt{}, false
	}
	if attempt.hasCacheRead {
		if knownPrompt, ok = safeTokenSum(knownPrompt, attempt.cacheRead); !ok {
			return turnUsageAttempt{}, false
		}
	}
	if attempt.hasCacheWrite {
		if knownPrompt, ok = safeTokenSum(knownPrompt, attempt.cacheWrite); !ok {
			return turnUsageAttempt{}, false
		}
	}
	if usage.TotalTokens != nil {
		if !isTokenCountValue(*usage.TotalTokens) {
			return turnUsageAttempt{}, false
		}
		exactPrompt := *usage.TotalTokens - attempt.output
		if exactPrompt < 0 || exactPrompt < knownPrompt {
			return turnUsageAttempt{}, false
		}
		if attempt.hasCacheRead && attempt.hasCacheWrite && exactPrompt != knownPrompt {
			return turnUsageAttempt{}, false
		}
		attempt.total = *usage.TotalTokens
		return attempt, true
	}
	if !attempt.hasCacheRead || !attempt.hasCacheWrite {
		return turnUsageAttempt{}, false
	}
	total, ok := safeTokenSum(knownPrompt, attempt.output)
	if !ok {
		return turnUsageAttempt{}, false
	}
	attempt.total = total
	return attempt, true
}

func isTokenCount(value *int64) bool {
	return value != nil && isTokenCountValue(*value)
}

func isTokenCountValue(value int64) bool {
	return value >= 0 && value <= 1<<53-1
}

func safeTokenSum(values ...int64) (int64, bool) {
	var total int64
	for _, value := range values {
		total += value
		if !isTokenCountValue(total) {
			return 0, false
		}
	}
	return total, true
}

// turnUsage aggregates one Turn's normalized attempts. ok is false when the
// Turn did not start inside the loaded window, has no attempt, or has an
// unprovable attempt.
func (m *sessionMeta) turnUsage(turn int) (turnTokenUsage, bool) {
	if m == nil || m.turnUsageInvalid[turn] {
		return turnTokenUsage{}, false
	}
	if _, started := m.turnStarts[turn]; !started {
		return turnTokenUsage{}, false
	}
	attempts := m.turnAttempts[turn]
	if len(attempts) == 0 {
		return turnTokenUsage{}, false
	}
	var out turnTokenUsage
	haveCacheRead, haveCacheWrite, haveReasoning, haveRoute := true, true, true, true
	var routes []string
	for _, attempt := range attempts {
		out.UncachedInputTokens += attempt.uncachedInput
		out.OutputTokens += attempt.output
		out.TotalTokens += attempt.total
		if attempt.hasCacheRead {
			out.CacheReadTokens += attempt.cacheRead
		} else {
			haveCacheRead = false
		}
		if attempt.hasCacheWrite {
			out.CacheWriteTokens += attempt.cacheWrite
		} else {
			haveCacheWrite = false
		}
		if attempt.hasReasoning {
			out.ReasoningTokens += attempt.reasoning
		} else {
			haveReasoning = false
		}
		if attempt.route == "" {
			haveRoute = false
		} else if !containsString(routes, attempt.route) {
			routes = append(routes, attempt.route)
		}
	}
	out.HasCacheRead, out.HasCacheWrite, out.HasReasoning = haveCacheRead, haveCacheWrite, haveReasoning
	if haveRoute {
		out.Routes = routes
	}
	return out, true
}

func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

// turnElapsedMs is the settled Turn duration the process header shows:
// max(1000, end - start), and absent while the Turn is open or either boundary
// time is unknown (TurnProcessNodeView.tsx:22-25).
func (m *sessionMeta) turnElapsedMs(turn int) (int64, bool) {
	if m == nil {
		return 0, false
	}
	start, hasStart := m.turnStarts[turn]
	end, hasEnd := m.turnEnds[turn]
	if !hasStart || !hasEnd || start <= 0 || end <= 0 {
		return 0, false
	}
	elapsed := end - start
	if elapsed < 1000 {
		elapsed = 1000
	}
	return elapsed, true
}

func (m *sessionMeta) reset() { *m = sessionMeta{} }

// turnOfMessage resolves the Turn of one transcript row: tool rows carry a call
// id, every other durable row carries its assistant/message seq as the row id
// (block rows append ":<block index>").
func (m *sessionMeta) turnOfMessage(message transcriptMessage) (int, bool) {
	if m == nil {
		return 0, false
	}
	if message.Role == "tool" && message.Tool != nil {
		if turn, ok := m.toolTurns[message.Tool.CallID]; ok {
			return turn, true
		}
	}
	if message.Context != nil {
		if seq, err := strconv.ParseInt(strings.TrimPrefix(message.ID, "context:"), 10, 64); err == nil {
			return m.turnContainingSeq(seq)
		}
	}
	id := message.ID
	for i := 0; i < len(id); i++ {
		if id[i] == ':' {
			id = id[:i]
			break
		}
	}
	seq, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0, false
	}
	if turn, ok := m.messageTurns[seq]; ok {
		return turn, true
	}
	return 0, false
}

// turnContainingSeq finds the durable Turn whose start and end bracket seq.
// The largest matching start wins if a partially loaded log lacks an end.
func (m *sessionMeta) turnContainingSeq(seq int64) (int, bool) {
	bestTurn := 0
	bestStart := int64(-1)
	for turn, start := range m.turnStartSeqs {
		if start >= seq || start < bestStart {
			continue
		}
		if end, closed := m.turnEndSeqs[turn]; closed && seq >= end {
			continue
		}
		bestTurn, bestStart = turn, start
	}
	return bestTurn, bestTurn > 0
}

// stepOfMessage resolves one transcript row's Step from the assistant/message
// or tool/call event that recorded it. A row without a step keeps 0.
func (m *sessionMeta) stepOfMessage(message transcriptMessage) int {
	if m == nil {
		return 0
	}
	if message.Role == "tool" && message.Tool != nil {
		return m.toolSteps[message.Tool.CallID]
	}
	id := message.ID
	for i := 0; i < len(id); i++ {
		if id[i] == ':' {
			id = id[:i]
			break
		}
	}
	seq, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0
	}
	return m.messageSteps[seq]
}

// recordHistoryEvent restores durable facts shared by reconnect snapshots and
// older pages. Only the live session feed may replace current projections.
func (m *sessionMeta) recordHistoryEvent(raw json.RawMessage) {
	var event struct {
		SurfaceOp json.RawMessage `json:"surfaceOp"`
		Type      string          `json:"type"`
		Seq       *int64          `json:"seq"`
		Time      int64           `json:"time"`
		Data      json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &event) == nil {
		m.recordMessageTime(event.Type, event.Seq, event.Time)
		m.recordStreamEvent(event.Type, event.Seq, event.Time, event.Data, event.SurfaceOp)
	}
}

func (m *sessionMeta) apply(raw json.RawMessage) {
	var frame struct {
		SurfaceOp json.RawMessage `json:"surfaceOp"`
		Type      string          `json:"type"`
		Seq       *int64          `json:"seq"`
		Time      int64           `json:"time"`
		Key       string          `json:"key"`
		Value     json.RawMessage `json:"value"`
		Data      json.RawMessage `json:"data"`
		Header    *struct {
			Origin        string  `json:"origin"`
			ParentSession string  `json:"parentSession"`
			AgentPreset   *string `json:"agentPreset"`
		} `json:"header"`
		Projections *struct {
			AsOfSeq *int64                     `json:"asOfSeq"`
			Values  map[string]json.RawMessage `json:"values"`
		} `json:"projections"`
		Records []struct {
			Event json.RawMessage `json:"event"`
		} `json:"records"`
	}
	if json.Unmarshal(raw, &frame) != nil {
		return
	}
	m.recordMessageTime(frame.Type, frame.Seq, frame.Time)
	m.recordStreamEvent(frame.Type, frame.Seq, frame.Time, frame.Data, frame.SurfaceOp)
	// A reconnect snapshot carries the durable records the transcript replays,
	// so their message clocks must come from the same frame.
	if frame.Type == "snapshot" {
		for _, record := range frame.Records {
			m.recordHistoryEvent(record.Event)
		}
	}
	switch frame.Type {
	case "user/message":
		m.retireDeliveredQueueItem(frame.Data)
	case "snapshot", "projection-baseline":
		if frame.Type == "snapshot" && frame.Header != nil {
			m.Origin = frame.Header.Origin
			m.ParentSession = frame.Header.ParentSession
		}
		p := frame.Projections
		if p != nil && p.AsOfSeq != nil && *p.AsOfSeq >= -1 && p.Values != nil &&
			(m.baseline == nil || *p.AsOfSeq > *m.baseline) {
			m.seed(*p.AsOfSeq, p.Values)
		}
		if frame.Type == "snapshot" && frame.Header != nil && frame.Header.AgentPreset != nil {
			if _, projected := m.seqs["agentPreset"]; !projected {
				m.AgentPreset = *frame.Header.AgentPreset
			}
		}
	case "projection":
		if frame.Seq != nil && *frame.Seq >= 0 && (m.baseline == nil || *frame.Seq > *m.baseline) {
			m.replace(frame.Key, frame.Value, *frame.Seq)
		}
	}
}

// recordMessageTime keeps one durable message's envelope time for the message
// clock. Only the two message event kinds carry a rendered message; other
// events may be plentiful and are ignored.
func (m *sessionMeta) recordMessageTime(eventType string, seq *int64, timestamp int64) {
	if seq == nil || timestamp <= 0 || (eventType != "user/message" && eventType != "assistant/message") {
		return
	}
	if m.messageTimes == nil {
		m.messageTimes = make(map[int64]int64)
	}
	m.messageTimes[*seq] = timestamp
}

func (m *sessionMeta) seed(seq int64, values map[string]json.RawMessage) {
	// A key omitted by a complete baseline is unavailable at its cut. An
	// earlier snapshot can still fill other keys but cannot clear a newer one.
	for key, previous := range m.seqs {
		if _, present := values[key]; !present && previous <= seq {
			m.setProjection(key, nil)
			delete(m.seqs, key)
		}
	}
	for key, value := range values {
		m.replace(key, value, seq)
	}
	m.baseline = &seq
}

func (m *sessionMeta) replace(key string, raw json.RawMessage, seq int64) {
	if prior, ok := m.seqs[key]; ok && prior >= seq {
		return
	}
	if m.setProjection(key, raw) {
		if m.seqs == nil {
			m.seqs = make(map[string]int64)
		}
		m.seqs[key] = seq
	}
}

func (m *sessionMeta) setProjection(key string, raw json.RawMessage) bool {
	if len(raw) == 0 {
		raw = json.RawMessage("null")
	}
	switch key {
	case "sessionStats":
		var value *sessionActivity
		if json.Unmarshal(raw, &value) != nil || (value != nil && !value.valid()) {
			return false
		}
		m.Activity = value
	case "tokenUsage":
		var value *sessionUsage
		if json.Unmarshal(raw, &value) != nil || (value != nil && !value.valid()) {
			return false
		}
		m.Usage = value
	case "contextPressure":
		return decodeMetaField(raw, &m.Context)
	case "contextBreakdown":
		return decodeMetaField(raw, &m.ContextBreakdown)
	case "modelSelection":
		return decodeMetaField(raw, &m.ModelSelection)
	case "agentPreset":
		return decodeMetaField(raw, &m.AgentPreset)
	case "permissions":
		var value struct {
			CurrentValue string `json:"currentValue"`
		}
		if json.Unmarshal(raw, &value) != nil {
			return false
		}
		m.PermissionPreset = value.CurrentValue
	case "subagentCatalog":
		return decodeMetaField(raw, &m.Subagents)
	case "subagentTiming":
		return decodeMetaField(raw, &m.SubagentTiming)
	case "agentTeam":
		return decodeMetaField(raw, &m.Team)
	case "inbox":
		value, ok := decodeSessionInbox(raw)
		if !ok {
			return false
		}
		m.Inbox = value
	case "plan":
		var value struct {
			Active  bool `json:"active"`
			Pending bool `json:"pending"`
		}
		if json.Unmarshal(raw, &value) != nil {
			return false
		}
		m.PlanActive, m.PlanPending, m.PlanLoaded = value.Active, value.Pending, true
	default:
		return false
	}
	return true
}

// Decode a whole replacement. A malformed value must not partially mutate
// what the last valid SDK observation showed.
func decodeMetaField[T any](raw json.RawMessage, dst *T) bool {
	var value T
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	*dst = value
	return true
}

func (a sessionActivity) valid() bool {
	return a.Turns >= 0 && a.Steps >= 0 && a.TTFTSteps >= 0 && a.LLMMs >= 0 && a.ToolMs >= 0 && a.TTFTMs >= 0 && a.DecodeMs >= 0 && a.DecodeTokens >= 0
}

func (u sessionUsage) valid() bool {
	// The SDK's integer schema uses the JavaScript safe-integer range.
	for _, n := range [...]int64{u.UncachedInputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens} {
		if n < 0 || n > (1<<53)-1 {
			return false
		}
	}
	return true
}

// sessionState returns the mutable metadata record of the Session on screen.
// The view renders from the value copy in a.sessionMeta, so callers mutate this
// record and then call syncSessionState to publish the same change to the copy.
func (a *desktop) sessionState() *sessionMeta {
	if a.sessionMetas == nil {
		a.sessionMetas = map[string]*sessionMeta{}
	}
	m := a.sessionMetas[a.sessionID]
	if m == nil {
		m = &sessionMeta{}
		a.sessionMetas[a.sessionID] = m
	}
	return m
}

// syncSessionState publishes mutations of the Session record to the rendered
// copy. A Session without the record yet (the hero composer) has nothing to
// publish.
func (a *desktop) syncSessionState(m *sessionMeta) {
	if m == nil {
		return
	}
	a.sessionMeta = *m
}

// planModeTarget is the effective plan mode the composer chip reports:
// `pending ? !active : active`, the official folded Host value rather than
// client optimism (ui-plan/src/client/PlanModeControl.tsx:32-34).
func (m *sessionMeta) planModeTarget() bool {
	if !m.PlanLoaded {
		return false
	}
	if m.PlanPending {
		return !m.PlanActive
	}
	return m.PlanActive
}

// feedbackFor returns one message's recorded item, if the list has loaded.
func (m *sessionMeta) feedbackFor(messageID string) (feedbackItem, bool) {
	if m == nil || m.MessageFeedback == nil {
		return feedbackItem{}, false
	}
	item, ok := m.MessageFeedback[messageID]
	return item, ok
}

// rememberFeedback replaces one message's entry; a nil item removes it.
func (m *sessionMeta) rememberFeedback(messageID string, item *feedbackItem) {
	if item == nil {
		delete(m.MessageFeedback, messageID)
		return
	}
	if m.MessageFeedback == nil {
		m.MessageFeedback = map[string]feedbackItem{}
	}
	m.MessageFeedback[messageID] = *item
}

// feedbackDialog returns the draft record, creating it on first use. Only the
// mutable Session record owns one: a dialog draft outlives a re-render.
func (m *sessionMeta) feedbackDialog() *feedbackDialogState {
	if m.FeedbackDialog == nil {
		m.FeedbackDialog = &feedbackDialogState{}
	}
	return m.FeedbackDialog
}

// reviewTab returns the review tab's selection record, creating it on first
// use. Like the feedback draft it belongs to the mutable Session record.
func (m *sessionMeta) reviewTab() *reviewState {
	if m.Review == nil {
		m.Review = &reviewState{}
	}
	return m.Review
}
