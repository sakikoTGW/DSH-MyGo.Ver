package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"dsh-mygo/internal/host/dsh"

	"github.com/egoist/mygo/ui"
)

const (
	subagentPanelSectionOrder = 200
	subagentPanelIndent       = float32(14)
	subagentPanelDisclosure   = float32(20)
)

// The panel reads catalog membership from Session projections, never from tool
// output. Discovery is non-activating; only an explicit row action opens a child.
// Specification: pinned alpha.2 ui-subagent/{SubagentsSection,SubagentCatalog}.tsx.
type subagentPanelKey struct {
	workspace string
	session   string
}

type subagentPanelState struct {
	key         subagentPanelKey
	ownerClient *dsh.Client
	expanded    map[string]bool
	unfolded    bool
	levels      map[string]*subagentPanelLevel
	focusID     string
}

type subagentPanelLevel struct {
	state      string // idle, loading, ready, migration-required, error
	entries    []sessionSubagent
	title      string
	err        string
	generation uint64
	observed   bool
	projection subagentPanelProjection
}

type subagentPanelProjection struct {
	entries     []sessionSubagent
	seq         int64
	sequenced   bool
	baseline    int64
	hasBaseline bool
}

func (p subagentPanelProjection) equal(other subagentPanelProjection) bool {
	return p.seq == other.seq && p.sequenced == other.sequenced &&
		p.baseline == other.baseline && p.hasBaseline == other.hasBaseline &&
		(p.entries == nil) == (other.entries == nil) && slices.Equal(p.entries, other.entries)
}

func subagentPanelFor(a *desktop) *subagentPanelState {
	return subagentPanelForSession(a, a.sessionID)
}

func subagentPanelForSession(a *desktop, id string) *subagentPanelState {
	root := a.rightbarWindowRoot()
	key := subagentPanelKey{workspace: a.project.Path, session: id}
	if root.subagentPanels == nil {
		root.subagentPanels = make(map[subagentPanelKey]*subagentPanelState)
	}
	state := root.subagentPanels[key]
	if state == nil {
		state = &subagentPanelState{key: key, expanded: map[string]bool{}, levels: map[string]*subagentPanelLevel{}}
		root.subagentPanels[key] = state
	}
	if state.ownerClient != a.client {
		state.ownerClient = a.client
		state.levels = map[string]*subagentPanelLevel{}
		state.expanded = map[string]bool{}
		state.focusID = ""
	}
	return state
}

func subagentPanelLevelFor(a *desktop, state *subagentPanelState, id string) *subagentPanelLevel {
	level := state.levels[id]
	if level == nil {
		level = &subagentPanelLevel{state: "idle"}
		state.levels[id] = level
	}
	meta := a.sessionMetas[id]
	if id == a.sessionID {
		meta = &a.sessionMeta
	}
	projection := subagentPanelProjection{}
	if meta != nil {
		projection.entries = meta.Subagents
		projection.seq, projection.sequenced = meta.seqs["subagentCatalog"]
		if meta.baseline != nil {
			projection.baseline, projection.hasBaseline = *meta.baseline, true
		}
	}
	if !level.observed || !level.projection.equal(projection) {
		level.observed = true
		level.projection = projection
		level.projection.entries = slices.Clone(projection.entries)
		// A newer projection supersedes pending discovery without resetting the
		// user's expanded branches. Keep the observation separate from RPC data
		// so an unchanged older metadata snapshot cannot undo a completed read.
		level.generation++
		level.entries, level.err = slices.Clone(projection.entries), ""
		level.state = "idle"
		if projection.entries != nil {
			level.state = "ready"
		}
	}
	return level
}

func subagentPanelVisible(a *desktop) bool {
	if a.sessionID == "" {
		return false
	}
	level := subagentPanelLevelFor(a, subagentPanelFor(a), a.sessionID)
	return len(level.entries) != 0 || level.state == "error"
}

func subagentPanelOwnerCurrent(root *desktop, key subagentPanelKey, client *dsh.Client, state *subagentPanelState) bool {
	if root == nil || client == nil || state == nil || root.subagentPanels[key] != state || state.key != key || state.ownerClient != client {
		return false
	}
	if runtime := root.runtimes[key.workspace]; runtime != nil {
		return runtime.client == client
	}
	return root.project.Path == key.workspace && root.client == client
}

func readSubagentPanelLevel(ctx context.Context, client *dsh.Client, id string) (subagentPanelLevel, error) {
	raw, err := client.Call(ctx, "remote", "invoke", map[string]any{
		"namespace": "session", "method": "projections",
		"args": []any{map[string]any{"sessionId": id}},
	})
	if err != nil {
		return subagentPanelLevel{}, err
	}
	if err := optionalRemoteFailure(raw); err != nil {
		return subagentPanelLevel{}, err
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return subagentPanelLevel{state: "ready"}, nil
	}
	var snapshot struct {
		Kind   string                     `json:"kind"`
		Values map[string]json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return subagentPanelLevel{}, fmt.Errorf("decode session/projections: %w", err)
	}
	state := "ready"
	switch snapshot.Kind {
	case "sequenced":
	case "migration-required":
		state = "migration-required"
	default:
		return subagentPanelLevel{}, errors.New("session/projections returned an unrecognized result")
	}
	if snapshot.Values == nil {
		return subagentPanelLevel{}, errors.New("session/projections returned no values")
	}
	level := subagentPanelLevel{state: state}
	if catalog, ok := snapshot.Values["subagentCatalog"]; ok {
		if err := json.Unmarshal(catalog, &level.entries); err != nil {
			return subagentPanelLevel{}, fmt.Errorf("decode subagentCatalog: %w", err)
		}
		seen := map[string]bool{}
		for _, entry := range level.entries {
			if entry.ID == "" || entry.ID == id || seen[entry.ID] {
				return subagentPanelLevel{}, errors.New("subagentCatalog returned an invalid child identity")
			}
			seen[entry.ID] = true
			switch entry.Mode {
			case "one-shot", "continuable", "unknown", "external":
			default:
				return subagentPanelLevel{}, errors.New("subagentCatalog returned an unrecognized child mode")
			}
		}
	}
	if title := snapshot.Values["title"]; title != nil {
		if err := json.Unmarshal(title, &level.title); err != nil {
			return subagentPanelLevel{}, fmt.Errorf("decode session title: %w", err)
		}
	}
	return level, nil
}

// prepareSubagentPanelLevel refreshes the requested level. Explicit expansion
// also prepares its direct local children, matching catalogActions.prepareCatalog.
func (a *desktop) prepareSubagentPanelLevel(state *subagentPanelState, id string, children bool) {
	level := subagentPanelLevelFor(a, state, id)
	if level.state == "loading" || a.client == nil || a.window == nil && a.runtimeUI == nil {
		return
	}
	client, root, key := a.client, a.rightbarWindowRoot(), state.key
	level.generation++
	generation := level.generation
	level.state, level.err = "loading", ""
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		result, err := readSubagentPanelLevel(ctx, client, id)
		a.onRuntimeUI(func() {
			if !subagentPanelOwnerCurrent(root, key, client, state) || subagentPanelLevelFor(a, state, id) != level || level.generation != generation {
				return
			}
			if err != nil {
				level.state, level.err = "error", err.Error()
			} else {
				level.state, level.err = result.state, ""
				level.entries, level.title = result.entries, result.title
				if children && result.state == "ready" {
					for _, entry := range result.entries {
						if entry.Mode == "external" {
							continue
						}
						child := subagentPanelLevelFor(a, state, entry.ID)
						if child.state != "error" && child.state != "migration-required" {
							a.prepareSubagentPanelLevel(state, entry.ID, false)
						}
					}
				}
			}
			if root.window != nil {
				root.window.Update(func() {})
			}
		})
	}()
}

func subagentPanelCanExpand(entry sessionSubagent, level *subagentPanelLevel) bool {
	return entry.Mode != "external" && level != nil && level.state != "migration-required" && len(level.entries) > 0
}

func closeSubagentPanelBranch(state *subagentPanelState, id string) {
	seen := map[string]bool{}
	var visit func(string)
	visit = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		delete(state.expanded, id)
		if level := state.levels[id]; level != nil {
			for _, entry := range level.entries {
				visit(entry.ID)
			}
		}
	}
	visit(id)
}

func subagentPanelLabel(a *desktop, state *subagentPanelState, entry sessionSubagent) string {
	if entry.Label != "" {
		return entry.Label
	}
	if level := state.levels[entry.ID]; level != nil && level.title != "" {
		return level.title
	}
	for _, session := range a.sessions {
		if session.ID == entry.ID && session.Title != "" {
			return session.Title
		}
	}
	if (entry.Mode == "continuable" || entry.Mode == "external") && entry.Name != "" {
		return entry.Name
	}
	return entry.ID
}

func subagentPanelRootEntries(a *desktop, state *subagentPanelState) ([]sessionSubagent, bool) {
	entries := append([]sessionSubagent(nil), subagentPanelLevelFor(a, state, a.sessionID).entries...)
	at := func(entry sessionSubagent) int64 {
		if a.running[entry.ID] {
			if child := a.sessionMetas[entry.ID]; child != nil && child.SubagentTiming != nil && child.SubagentTiming.Active != nil {
				return child.SubagentTiming.Active.Since
			}
			return entry.CreatedAt
		}
		updated := entry.CreatedAt
		for _, session := range a.sessions {
			if session.ID == entry.ID {
				updated = max(updated, session.UpdatedAt)
			}
		}
		return updated
	}
	sort.SliceStable(entries, func(i, j int) bool {
		left := entries[i].Mode != "external" && a.running[entries[i].ID]
		right := entries[j].Mode != "external" && a.running[entries[j].ID]
		if left != right {
			return left
		}
		return at(entries[i]) > at(entries[j])
	})
	foldable := len(entries) > 6
	if foldable && !state.unfolded {
		return entries[:5], true
	}
	return entries, foldable
}

type subagentPanelRow struct {
	parentID string
	entry    sessionSubagent
	depth    int
}

func subagentPanelRows(a *desktop, state *subagentPanelState) []subagentPanelRow {
	roots, _ := subagentPanelRootEntries(a, state)
	rows := []subagentPanelRow{}
	seen := map[string]bool{a.sessionID: true}
	var visit func(string, []sessionSubagent, int)
	visit = func(parent string, entries []sessionSubagent, depth int) {
		for _, entry := range entries {
			if entry.ID == "" || seen[entry.ID] {
				continue
			}
			seen[entry.ID] = true
			rows = append(rows, subagentPanelRow{parent, entry, depth})
			level := subagentPanelLevelFor(a, state, entry.ID)
			if state.expanded[entry.ID] && subagentPanelCanExpand(entry, level) {
				visit(entry.ID, level.entries, depth+1)
			}
		}
	}
	visit(a.sessionID, roots, 0)
	return rows
}

func (a *desktop) sessionPanelSubagents(c *ui.Context) {
	state := subagentPanelFor(a)
	level := subagentPanelLevelFor(a, state, a.sessionID)
	entries, foldable := subagentPanelRootEntries(a, state)
	if level.state == "error" {
		ui.Row(c).FillWidth().Height(sessionPanelRowHeight).Padding(0, sessionPanelRowInset).Gap(6).AlignItems(ui.Center).Children(func() {
			appText(c, "读取子智能体失败").FontSize(12).FixedLineHeight(18).Grow(1).MinWidth(0).
				SingleLine().TextColor(c.Theme().TextMuted)
			retry := ui.ButtonBase(c.Key("subagent-retry-root")).Height(24).Padding(0, 6).
				Radius(6).Label("重试读取子智能体").Tooltip("重试读取子智能体").Cursor(ui.CursorPointer)
			retry.Children(func() { appText(c, "重试").FontSize(11).FixedLineHeight(16) })
			if retry.Clicked() {
				a.prepareSubagentPanelLevel(state, a.sessionID, false)
			}
		})
	}
	if len(entries) != 0 {
		tree := ui.TreeBase(c)
		tree.Root.FillWidth().Children(func() {
			a.renderSubagentPanelTree(c, tree, state, a.sessionID, entries, 0)
		})
	}
	if foldable {
		label := "查看更多"
		if state.unfolded {
			label = "收起"
		}
		button := ui.ButtonBase(c.Key("subagent-fold")).Height(sessionPanelRowHeight).
			Padding(0, sessionPanelRowInset).Radius(sessionPanelRowRadius).
			Label(label + "子智能体").Cursor(ui.CursorPointer)
		if button.Hovered() {
			button = button.Background(c.Theme().SurfaceHover)
		}
		button.Children(func() { appText(c, label).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted) })
		if button.Clicked() {
			state.unfolded = !state.unfolded
		}
	}
}

func (a *desktop) renderSubagentPanelTree(
	c *ui.Context, tree ui.TreeParts, state *subagentPanelState,
	parentID string, entries []sessionSubagent, depth int,
) {
	for index, entry := range entries {
		entry := entry
		level := subagentPanelLevelFor(a, state, entry.ID)
		canExpand := subagentPanelCanExpand(entry, level)
		open := state.expanded[entry.ID]
		wasOpen := open
		c.Key("subagent:" + parentID + ":" + entry.ID)
		var branch *bool
		if canExpand {
			branch = &open
		}
		item := tree.Item(branch)
		row := item.Row.FillWidth().Height(sessionPanelRowHeight).Padding(0, sessionPanelRowInset).
			Gap(sessionPanelRowGap).Label(subagentPanelLabel(a, state, entry)).
			PositionInSet(index+1, len(entries))
		if entry.Mode == "external" {
			row = row.Disabled(true).TextColor(c.Theme().TextMuted)
		} else if entry.ID == a.sessionID {
			row = row.Background(sessionPanelInteractiveActive(c)).TextColor(c.Theme().Text)
		}
		row.Children(func() {
			if canExpand {
				action := "展开"
				if open {
					action = "收起"
				}
				name := subagentPanelLabel(a, state, entry)
				label := action + " " + name
				disclosure := ui.Box(c.Key("subagent-expand:"+entry.ID)).
					Size(subagentPanelDisclosure, sessionPanelRowHeight).Shrink(0).
					Label(label).Tooltip(label).Cursor(ui.CursorPointer)
				if disclosure.Hovered() {
					disclosure = disclosure.Background(c.Theme().SurfaceHover)
				}
				disclosure.Children(func() {
					icon := "chevron-right-outline-regular"
					if open {
						icon = "chevron-down-outline-regular"
					}
					glyph(c, icon, 14).TextColor(c.Theme().TextMuted)
				})
				if disclosure.Clicked() {
					open = !open
				}
			} else {
				ui.Box(c).Size(subagentPanelDisclosure, sessionPanelRowHeight).Shrink(0)
			}
			if icon := subagentPanelActivityGlyph(a, entry); icon != "" {
				glyph(c, icon, sessionPanelIconSize).
					TextColor(subagentPanelActivityColor(c, a, entry))
			} else {
				ui.Box(c).Size(6, 6).Radius(3).Background(subagentPanelActivityColor(c, a, entry))
			}
			appText(c, subagentPanelLabel(a, state, entry)).FontSize(13).FixedLineHeight(20).
				Grow(1).MinWidth(0).SingleLine().TextColor(c.Theme().Text)
			if entry.Mode == "external" {
				appText(c, "外部").FontSize(11).FixedLineHeight(16).Shrink(0).TextColor(c.Theme().TextMuted)
			} else if a.running[entry.ID] {
				appText(c, "运行中").FontSize(11).FixedLineHeight(16).Shrink(0).TextColor(c.Theme().TextMuted)
			}
		})
		if row.Clicked() && entry.Mode != "external" {
			a.closeSessionPanel(c)
			a.openSubagentSession(parentID, entry.ID, entry.Mode)
		}
		children := item.Group(func() {
			childLevel := subagentPanelLevelFor(a, state, entry.ID)
			if childLevel.state == "loading" && len(childLevel.entries) == 0 {
				appText(c, "正在读取子会话…").FontSize(12).FixedLineHeight(20).
					Padding(0, 0, 0, subagentPanelDisclosure+sessionPanelRowGap).
					SingleLine().TextColor(c.Theme().TextMuted)
			}
			if childLevel.state == "error" {
				a.subagentPanelReadError(c, state, entry.ID)
			}
			if childLevel.state == "migration-required" {
				appText(c, "此子会话需要迁移后才能读取").FontSize(11).FixedLineHeight(18).
					Padding(0, 0, 0, subagentPanelDisclosure+sessionPanelRowGap).
					SingleLine().TextColor(c.Theme().TextMuted)
			}
			if childLevel.state == "ready" && len(childLevel.entries) == 0 {
				appText(c, "暂无子会话").FontSize(12).FixedLineHeight(20).
					Padding(0, 0, 0, subagentPanelDisclosure+sessionPanelRowGap).
					SingleLine().TextColor(c.Theme().TextMuted)
			}
			a.renderSubagentPanelTree(c, tree, state, entry.ID, childLevel.entries, depth+1)
		})
		if children.ID() != 0 {
			children.Margin(0, 0, 0, subagentPanelIndent)
		}
		if (!canExpand || !open) && entry.Mode != "external" && level.state == "error" {
			a.subagentPanelReadError(c, state, entry.ID)
		}
		state.expanded[entry.ID] = open
		if !wasOpen && open && canExpand {
			a.prepareSubagentPanelLevel(state, entry.ID, true)
		} else if wasOpen && !open {
			closeSubagentPanelBranch(state, entry.ID)
		}
	}
}

func (a *desktop) subagentPanelReadError(c *ui.Context, state *subagentPanelState, id string) {
	ui.Row(c.Key("subagent-error-"+id)).FillWidth().Height(sessionPanelRowHeight).
		Padding(0, 0, 0, subagentPanelDisclosure+sessionPanelRowGap).Gap(6).AlignItems(ui.Center).Children(func() {
		appText(c, "读取失败").FontSize(11).FixedLineHeight(16).Grow(1).MinWidth(0).
			SingleLine().TextColor(c.Theme().TextMuted)
		retry := ui.ButtonBase(c.Key("subagent-retry-"+id)).Height(24).Padding(0, 6).
			Radius(6).Label("重试").Tooltip("重试读取子会话").Cursor(ui.CursorPointer)
		retry.Children(func() { appText(c, "重试").FontSize(11).FixedLineHeight(16) })
		if retry.Clicked() {
			a.prepareSubagentPanelLevel(state, id, true)
		}
	})
}

func subagentPanelActivityGlyph(a *desktop, entry sessionSubagent) string {
	if entry.Mode == "external" {
		return "globe-outline-regular"
	}
	if a.running[entry.ID] {
		return "loading-outline-regular"
	}
	if child := a.sessionMetas[entry.ID]; child != nil && child.SubagentTiming != nil && child.SubagentTiming.LastTurnCompleted {
		return "check-circle-outline-regular"
	}
	return ""
}

func subagentPanelActivityColor(c *ui.Context, a *desktop, entry sessionSubagent) ui.Color {
	if entry.Mode == "external" {
		return c.Theme().TextMuted
	}
	if a.running[entry.ID] {
		return c.Theme().Accent
	}
	return c.Theme().TextMuted
}

func init() {
	registerSessionPanelSection(sessionPanelSection{
		ID:      "subagents",
		Label:   "子智能体",
		Order:   subagentPanelSectionOrder,
		Owner:   "@deepseek-ai/dsh-client-ui-subagent",
		Visible: subagentPanelVisible,
		Render: func(a *desktop, c *ui.Context) {
			a.sessionPanelSubagents(c)
		},
	})
}
