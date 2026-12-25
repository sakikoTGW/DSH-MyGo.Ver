package workflowui

import (
	"dsh-mygo/internal/plugins/shared/primitives"
	"github.com/egoist/mygo/ui"
)

// Surfaces resolves the three official tokens the two stylesheets read that
// primitives.Palette does not carry yet.
//
// The values are design-platform.css aliases: --dsw-alias-interactive-bg-hover-solid
// (:241 light, :393 dark), --dsw-alias-markdown-code-block (:267 light, :419
// dark) and --dsw-alias-markdown-code-block-banner (:266 light, :418 dark),
// resolved through the static palette (:65, :71-75).
type Surfaces struct {
	// InteractiveBgHoverSolid is the Inspect button's hover fill.
	InteractiveBgHoverSolid ui.Color
	// MarkdownCodeBlock fills the skill instructions card.
	MarkdownCodeBlock ui.Color
	// MarkdownCodeBlockBanner fills the instructions card header.
	MarkdownCodeBlockBanner ui.Color
}

// SurfacesFor resolves the three surfaces for one appearance.
func SurfacesFor(dark bool) Surfaces {
	if dark {
		return Surfaces{
			InteractiveBgHoverSolid: ui.Hex("#353638"), // --dsw-static-neutral-bluish-800
			MarkdownCodeBlock:       ui.Hex("#1b1b1c"), // --dsw-static-neutral-bluish-900
			MarkdownCodeBlockBanner: ui.Hex("#2c2c2e"), // --dsw-static-neutral-bluish-850
		}
	}
	return Surfaces{
		InteractiveBgHoverSolid: ui.Hex("#f1f3f5"), // --dsw-static-neutral-bluish-75
		MarkdownCodeBlock:       ui.Hex("#f9fafb"), // --dsw-static-neutral-bluish-50
		MarkdownCodeBlockBanner: ui.Hex("#f9fafb"), // --dsw-static-neutral-bluish-50
	}
}

// Env is the render environment: the resolved design tokens, the icon source,
// the localized copy, and the two font knobs the stylesheets expose. It is this
// package's whole dependency on the host besides *ui.Context, which is why the
// render functions import neither package main nor a service.
type Env struct {
	// Palette is the official `--dsw-*` token set primitives resolves.
	Palette primitives.Palette
	// Surfaces are the three tokens Palette does not carry.
	Surfaces Surfaces
	// Copy is the resolved dictionary; CopyZH or CopyEN.
	Copy Copy
	// Icons reads the official product glyphs (chevrons, the skill mark, the
	// inspect mark). nil draws the geometry without the mark.
	Icons *primitives.IconSet
	// CodeFamily is `--ds-font-family-code`, the instructions card's font.
	CodeFamily string
	// CodeSize is `--dsh-code-font-size`, the instructions card's font size.
	CodeSize float32
	// FontDelta is `--dsh-content-font-delta`: the user's content font scaling in
	// DIPs. 0 is the unscaled default.
	FontDelta float32
	// FontDeltaSecondary is `--dsh-content-font-delta-secondary`.
	FontDeltaSecondary float32
}

// NewEnv returns the render environment for one appearance with the official
// default code font. The host overrides CodeFamily, CodeSize and the font deltas
// from its chat preferences.
func NewEnv(dark bool, icons *primitives.IconSet, copy Copy) Env {
	return Env{
		Palette:    primitives.PaletteFor(dark),
		Surfaces:   SurfacesFor(dark),
		Copy:       copy,
		Icons:      icons,
		CodeFamily: "Consolas",
		CodeSize:   11,
	}
}

// Workflow panel geometry, in DIPs, from
// ui-workflow-run/src/client/WorkflowRunPanel.module.css.
const (
	// runHeaderHeight is `.runHeader`'s fixed 32px row (:16) and
	// `.phaseHeader`'s height (:81).
	runHeaderHeight float32 = 32
	// headerGap is the 6px gap both header kinds keep between their fields
	// (:14, :81) and `.headerContentLayout`'s 6px (:273-275).
	headerGap float32 = 6
	// runHeaderPaddingX is `.runHeader`'s `padding: 0 8px` (:17).
	runHeaderPaddingX float32 = 8
	// leadingBox is `.runLeading`/`.phaseLeading`'s leading box before the font
	// delta (:29, :93): 16px plus the delta.
	leadingBox float32 = 16
	// indentGap is `--workflow-indent`'s extra 6px over the leading box (:3).
	indentGap float32 = 6
	// titleMaxRatio is `.runTitle`/`.phaseTitle`'s `max-width: 42%` (:40, :105).
	titleMaxRatio float32 = 42
	// titleFontSize and titleLineHeight are the secondary 13px axis on a 24px
	// line (:42-44, :107-108).
	titleFontSize   float32 = 13
	titleLineHeight float32 = 24
	// runSummaryLineHeight is `.runSummary`'s 18px line (:55).
	runSummaryLineHeight float32 = 18
	// statusTail metrics are the 20px tail, its 4px gap, and its 11/16 text
	// (:60-72).
	statusTailHeight     float32 = 20
	statusTailGap        float32 = 4
	statusTailFontSize   float32 = 11
	statusTailLineHeight float32 = 16
	// separatorEdge is `.separator`'s 2x2 dot (:140-141).
	separatorEdge float32 = 2
	// phaseListGap and phaseListTopPadding are `.phaseList`'s `gap: 4px` and
	// `padding: 4px 0 0` (:150-152).
	phaseListGap        float32 = 4
	phaseListTopPadding float32 = 4
	// phaseListIndent is `.phaseList`'s `padding-left: 8px + indent` (:152).
	phaseListIndent float32 = 8
	// phaseCountLineHeight is `.phaseCount`'s 20px line (:119).
	phaseCountLineHeight float32 = 20
	// phaseStatusWidth is `.phaseStatus`'s 132px column (:129), which grows by
	// ten DIPs per secondary font DIP so the same status text stays visible.
	phaseStatusWidth float32 = 132
	// membersGap is `.members`' 2px gap (:162).
	membersGap float32 = 2
	// memberRowGap is `.memberRow`'s 12px gap (:171).
	memberRowGap float32 = 12
	// memberMinHeight is `.memberRow`'s `min-height: 24px + delta` (:174).
	memberMinHeight float32 = 24
	// memberLabelFontSize is `.memberLabel`'s 14px body size (:244).
	memberLabelFontSize float32 = 14
	// memberLabelPaddingX is `.memberLabelWrap`'s `padding: 0 2px` (:232).
	memberLabelPaddingX float32 = 2
	// memberStatusWidth is `.memberStatus`'s 64px column (:253).
	memberStatusWidth float32 = 64
	// emptyFontSize and emptyLineHeight are `.empty`'s 13/20 (:262-267).
	emptyFontSize   float32 = 13
	emptyLineHeight float32 = 20
	// titleWeight and statusTailWeight are the stylesheets' 510 weights
	// (:43, :68).
	titleWeight      = 510
	statusTailWeight = 510
	// memberLabelWeight is `.memberButton .memberLabel`'s 500 (:191).
	memberLabelWeight = 500
)

// Skill row geometry, in DIPs, from
// ui-skill/src/client/SkillRow.module.css.
const (
	// skillRowHeight is `.row`'s 24px row (:13).
	skillRowHeight float32 = 24
	// skillLeadingBox is `.leading`'s 16px box (:32-33), the glyph's 14px edge
	// (:42-43), and the 6px right margin (:37).
	skillLeadingBox float32 = 16
	skillLeadingGap float32 = 6
	skillGlyphSize  float32 = 14
	// skillTitleSize is `.title`'s 13px secondary size (:76).
	skillTitleSize float32 = 13
	// skillSeparator is `.separator`'s 2x2 dot (:82-86) with its 8px margins (:85).
	skillSeparator    float32 = 2
	skillSeparatorGap float32 = 8
	// skillInstructionsMaxHeight bounds the instructions card at 260px (:115).
	skillInstructionsMaxHeight float32 = 260
	// skillInstructionsMargin is the card's `margin: 4px 0 4px 4px` (:116).
	skillInstructionsMargin float32 = 4
	// skillInstructionsBorder is the card's 0.5px hairline (:118).
	skillInstructionsBorder float32 = 0.5
	// skillInstructionsHeaderPadY and X are `.instructionsHeader`'s
	// `padding: 8px 12px` (:125).
	skillInstructionsHeaderPadY float32 = 8
	skillInstructionsHeaderPadX float32 = 12
	// skillInstructionsHeaderFont is the header's 11/16 medium (:128-130).
	skillInstructionsHeaderFont   float32 = 11
	skillInstructionsHeaderLine   float32 = 16
	skillInstructionsHeaderWeight         = 500
	// skillInstructionsHeaderTracking is `letter-spacing: 0.04em` at 11px (:133).
	skillInstructionsHeaderTracking float32 = 0.44
	// skillInstructionsPadTop, padX and padBottom are `.instructions`'
	// `padding: 10px 12px 12px` (:139).
	skillInstructionsPadTop    float32 = 10
	skillInstructionsPadX      float32 = 12
	skillInstructionsPadBottom float32 = 12
	// skillCodeLineHeight is `--dsw-font-markdown-code-block-small`'s 16px line.
	skillCodeLineHeight float32 = 16
	// skillInspect metrics are `.inspectButton`'s pill (:161-178).
	skillInspectPadY   float32 = 2
	skillInspectPadX   float32 = 8
	skillInspectGap    float32 = 4
	skillInspectFont   float32 = 11
	skillInspectLine   float32 = 16
	skillInspectRadius float32 = 999
)

// PanelOptions is one panel render's interaction state.
type PanelOptions struct {
	// ParentSessionID is the Session the panel renders in; a member target
	// records it as the child's parent (WorkflowRunPanel.tsx:277-285).
	ParentSessionID string
	// Focus reports where focus currently sits, which defers an automatic close
	// while focus stays inside the content (see Tree.Advance).
	Focus Focus
	// Navigable maps a member's child id to the child's mode: those rows open a
	// child Session. Build it with NavigableMembers.
	Navigable map[string]string
	// OpenSession opens one member's child Session.
	OpenSession func(SessionTarget)
}

// Panel renders one durable workflow run with status-driven run and phase
// disclosure (WorkflowRunPanel.tsx:350-489).
//
// The panel advances its tree with the current facts and focus first, then draws
// exactly the rows Tree.VisibleRows publishes. A click mutates the tree, which is
// how the disclosure choices stay owned here instead of in the data.
//
// Header rows carry no explicit accessible label: the official disclosure row is
// a role=button whose name comes from its content (title, count, status), and the
// derived name is what the host and tests read.
func Panel(c *ui.Context, env Env, tree *Tree, options PanelOptions) ui.Element {
	if tree == nil {
		return ui.Element{}
	}
	tree.Advance(options.Focus)
	rows := tree.VisibleRows(env.Copy)
	root := ui.Column(c).WidthPercent(100).MinWidth(0)
	root.Children(func() {
		phaseKey := ""
		previous := RowKind("")
		for _, row := range rows {
			// The flat row list carries the two nested containers' gaps as top
			// margins: `.phaseList`'s 4px between phases (:150) and `.members`'
			// 2px between members (:162).
			top := float32(0)
			if row.Kind == RowPhase {
				top = phaseListGap
			}
			if row.Kind == RowMember && (previous != RowPhase || phaseKey != row.Key) {
				top = membersGap
			}
			switch row.Kind {
			case RowRun:
				env.runHeader(c, row, tree)
			case RowPhase:
				env.phaseHeader(c, row, tree, top)
				phaseKey = row.Key
			case RowMember:
				env.memberRow(c, row, options, top)
			case RowEmpty:
				env.emptyLine(c)
			}
			previous = row.Kind
		}
	})
	return root
}

// runHeader draws the run header: a 32px platform-fill row with a persistent
// chevron, the run title, the member count and the status tail
// (WorkflowRunPanel.tsx:206-243).
func (e Env) runHeader(c *ui.Context, row Row, tree *Tree) {
	pal := e.Palette
	delta := e.FontDelta
	header := ui.ButtonBase(c).Height(runHeaderHeight).WidthPercent(100).
		Padding(0, runHeaderPaddingX).Gap(headerGap).Radius(primitives.RadiusMD).
		Background(pal.BgModulePlatform).Expanded(row.Open).Cursor(ui.CursorPointer)
	color := pal.LabelTertiary
	if header.Hovered() {
		color = pal.LabelSecondary
	}
	header.Children(func() {
		e.leadingBox(c, row.Open, color)
		ui.Text(c, row.Title).FontSize(titleFontSize).
			FixedLineHeight(titleLineHeight + delta).FontWeight(titleWeight).
			MaxWidthPercent(titleMaxRatio).TextColor(color).SingleLine()
		block := ui.Row(c).Grow(1).MinWidth(0).Gap(headerGap).AlignItems(ui.Center)
		block.Children(func() {
			e.separator(c)
			ui.Text(c, row.Count).FontSize(titleFontSize).
				FixedLineHeight(runSummaryLineHeight + e.FontDeltaSecondary).
				TextColor(color).SingleLine().Grow(1).MinWidth(0)
			tail := ui.Row(c).Shrink(0).Height(statusTailHeight).Gap(statusTailGap).AlignItems(ui.Center)
			tail.Children(func() {
				primitives.StateDot(c, pal, primitives.StateDotProps{State: dotState(row.Status)})
				ui.Text(c, row.Tail).FontSize(statusTailFontSize).
					FixedLineHeight(statusTailLineHeight).FontWeight(statusTailWeight).
					TextColor(color).SingleLine()
			})
		})
	})
	if header.Clicked() {
		tree.ToggleRun()
	}
}

// phaseHeader draws one phase header: the same 32px row without the platform
// fill, indented under the run title, ending in the fixed aggregate-status
// column (WorkflowRunPanel.tsx:292-348, module.css:74-136).
func (e Env) phaseHeader(c *ui.Context, row Row, tree *Tree, top float32) {
	pal := e.Palette
	delta := e.FontDelta
	indent := leadingBox + indentGap + delta
	left := phaseListIndent + indent
	header := ui.ButtonBase(c).Height(runHeaderHeight).WidthPercent(100).
		Margin(top, 0, 0, 0).Padding(0, 0, 0, left).Gap(headerGap).
		Expanded(row.Open).Cursor(ui.CursorPointer)
	color := pal.LabelTertiary
	if header.Hovered() {
		color = pal.LabelSecondary
	}
	header.Children(func() {
		e.leadingBox(c, row.Open, color)
		ui.Text(c, row.Title).FontSize(titleFontSize).
			FixedLineHeight(titleLineHeight + delta).
			MaxWidthPercent(titleMaxRatio).TextColor(color).SingleLine()
		block := ui.Row(c).Grow(1).MinWidth(0).Gap(headerGap).AlignItems(ui.Center)
		block.Children(func() {
			e.separator(c)
			ui.Text(c, row.Count).FontSize(titleFontSize).
				FixedLineHeight(phaseCountLineHeight + e.FontDeltaSecondary).
				TextColor(color).SingleLine().Grow(1).MinWidth(0)
			ui.Text(c, row.Tail).FontSize(titleFontSize).
				FixedLineHeight(phaseCountLineHeight + e.FontDeltaSecondary).
				TextAlign(ui.End).TextColor(color).SingleLine().
				Width(phaseStatusWidth + 10*e.FontDeltaSecondary).Shrink(0)
		})
	})
	if header.Clicked() {
		tree.TogglePhase(row.Key)
	}
}

// memberRow draws one member: a 16px dot slot, the truncating label area, and the
// fixed status column. A navigable member is a button whose target is its child
// Session (WorkflowRunPanel.tsx:245-290).
func (e Env) memberRow(c *ui.Context, row Row, options PanelOptions, top float32) {
	pal := e.Palette
	delta := e.FontDelta
	indent := leadingBox + indentGap + delta
	left := phaseListIndent + indent + indent
	mode, navigable := options.Navigable[row.ChildID]
	height := memberMinHeight + delta
	labelColor := pal.LabelSecondary
	if navigable {
		labelColor = pal.Accent
	}
	writeRow := func(target ui.Element) {
		target.Children(func() {
			slot := ui.Box(c).Shrink(0).Width(leadingBox).Height(height).Center().Clip()
			slot.Children(func() {
				primitives.StateDot(c, pal, primitives.StateDotProps{State: dotState(row.Status)})
			})
			wrap := ui.Row(c).Grow(1).MinWidth(0).Height(height).AlignItems(ui.Center).
				Padding(0, memberLabelPaddingX).Radius(primitives.RadiusSM).Clip()
			wrap.Children(func() {
				label := ui.Text(c, row.Title).FontSize(memberLabelFontSize).
					FixedLineHeight(height).TextColor(labelColor).SingleLine().
					Grow(1).MinWidth(0)
				if navigable {
					label.FontWeight(memberLabelWeight)
				}
			})
			ui.Text(c, row.Tail).Shrink(0).Width(memberStatusWidth).
				FontSize(titleFontSize).FixedLineHeight(phaseCountLineHeight + e.FontDeltaSecondary).
				TextAlign(ui.End).TextColor(pal.LabelSecondary).SingleLine()
		})
	}
	if navigable {
		button := ui.ButtonBase(c).WidthPercent(100).Gap(memberRowGap).
			Margin(top, 0, 0, 0).Padding(0, 0, 0, left).
			Label(e.Copy.MemberOpenLabel(row.Title)).Cursor(ui.CursorPointer)
		writeRow(button)
		if button.Clicked() && options.OpenSession != nil {
			options.OpenSession(SessionTarget{
				ParentSessionID: options.ParentSessionID,
				ChildSessionID:  row.ChildID,
				Mode:            mode,
			})
		}
		return
	}
	plain := ui.Row(c).WidthPercent(100).Gap(memberRowGap).AlignItems(ui.Center).
		Margin(top, 0, 0, 0).Padding(0, 0, 0, left)
	writeRow(plain)
}

// emptyLine draws the open run's "没有启动成员" line
// (WorkflowRunPanel.tsx:461-462, module.css:262-267).
func (e Env) emptyLine(c *ui.Context) {
	delta := e.FontDelta
	indent := leadingBox + indentGap + delta
	line := ui.Row(c).WidthPercent(100).
		Margin(phaseListTopPadding, 0, 0, 0).
		Padding(0, 0, 0, phaseListIndent+indent)
	line.Children(func() {
		ui.Text(c, e.Copy.RunEmpty).FontSize(emptyFontSize).
			FixedLineHeight(emptyLineHeight + e.FontDeltaSecondary).
			TextColor(e.Palette.LabelTertiary).SingleLine()
	})
}

// leadingBox draws the 16 DIP leading slot: the up chevron while the row is
// open, the right chevron while it is closed (DisclosureRow.tsx:74-84 with
// WorkflowRunPanel.tsx:217/313 passing IconChevronRightOutlineRegular).
func (e Env) leadingBox(c *ui.Context, open bool, color ui.Color) {
	box := ui.Box(c).Shrink(0).Size(leadingBox+e.FontDelta, leadingBox+e.FontDelta).Center()
	box.Children(func() {
		glyph := "chevron-right-outline"
		if open {
			glyph = "chevron-up-outline"
		}
		e.glyph(c, glyph, skillGlyphSize+e.FontDelta, color)
	})
}

// separator draws the 2x2 dot between a header's title and its summary
// (module.css:138-145).
func (e Env) separator(c *ui.Context) {
	ui.Box(c).Shrink(0).Size(separatorEdge, separatorEdge).Radius(1).
		Background(e.Palette.LabelTertiary)
}

// glyph draws one official product glyph at the given edge. A glyph the icon
// source cannot resolve leaves its geometry without the mark, so a missing
// export never hides the row.
func (e Env) glyph(c *ui.Context, name string, edge float32, color ui.Color) {
	if e.Icons != nil && e.Icons.Valid() {
		if _, err := primitives.Icon(c, e.Icons, primitives.IconProps{
			Glyph: name, Size: edge, Color: color,
		}); err == nil {
			return
		}
	}
	ui.Box(c).Shrink(0).Size(edge, edge)
}

// dotState maps a status to the state dot it shows
// (WorkflowRunPanel.tsx:39-49).
func dotState(status Status) primitives.StateDotState {
	switch status {
	case StatusRunning:
		return primitives.StateDotOngoing
	case StatusCompleted:
		return primitives.StateDotDone
	case StatusFailed:
		return primitives.StateDotError
	case StatusCancelled, StatusInterrupted:
		return primitives.StateDotWarning
	}
	return primitives.StateDotIdle
}

// SkillCardProps is one skill call's presentation state.
type SkillCardProps struct {
	// Preparing renders the preparing stage, which shows only the glyph and the
	// title, without the requested name, the instructions, or a disclosure
	// (SkillRow.tsx:104-110).
	Preparing bool
	// Model is the durable row model (DeriveRow).
	Model RowModel
	// Expanded is the disclosure state the host owns (ui-tool's
	// `useDisclosure`). A nil pointer renders an expandable model collapsed and
	// non-interactive.
	Expanded *bool
	// Inspect is the trajectory affordance; nil draws no button
	// (SkillRow.tsx:164-169).
	Inspect func()
}

// SkillCard renders one `skill` tool call as a compact summary and a bounded
// instructions disclosure (SkillRow.tsx:103-174).
func SkillCard(c *ui.Context, env Env, props SkillCardProps) ui.Element {
	if props.Preparing {
		return env.preparingCard(c)
	}
	return env.startedCard(c, props)
}

// preparingCard draws the preparing stage (SkillRow.tsx:104-110).
func (e Env) preparingCard(c *ui.Context) ui.Element {
	pal := e.Palette
	card := ui.Column(c).WidthPercent(100)
	card.Children(func() {
		row := ui.Row(c).Height(skillRowHeight + e.FontDelta).AlignItems(ui.Center).Clip()
		row.Children(func() {
			e.skillLeading(c, false, false, pal.LabelTertiary)
			hiddenText(c, e.Copy.SkillPreparing)
			ui.Text(c, e.Copy.SkillTitle).FontSize(skillTitleSize).
				FixedLineHeight(skillRowHeight + e.FontDelta).
				TextColor(pal.LabelTertiary).SingleLine()
		})
	})
	return card
}

// startedCard draws the started stage: the compact summary row and, while open,
// the instructions card (SkillRow.tsx:114-174).
func (e Env) startedCard(c *ui.Context, props SkillCardProps) ui.Element {
	pal := e.Palette
	model := props.Model
	expandable := model.Output != nil && props.Expanded != nil
	open := expandable && *props.Expanded
	status, hasStatus := RowStateText(model.State, e.Copy)
	summary := RowSummary(model, e.Copy)
	card := ui.Column(c).WidthPercent(100)
	var row ui.Element
	if expandable {
		row = ui.ButtonBase(c).WidthPercent(100).Height(skillRowHeight + e.FontDelta).
			AlignItems(ui.Center).Clip().Expanded(open).Cursor(ui.CursorPointer)
	} else {
		row = ui.Row(c).WidthPercent(100).Height(skillRowHeight + e.FontDelta).
			AlignItems(ui.Center).Clip()
	}
	row.Children(func() {
		color := pal.LabelTertiary
		if row.Hovered() {
			color = pal.LabelSecondary
		}
		e.skillLeading(c, open, expandable, color)
		if hasStatus {
			hiddenText(c, status)
		}
		ui.Text(c, e.Copy.SkillTitle).Shrink(0).FontSize(skillTitleSize).
			FixedLineHeight(skillRowHeight + e.FontDelta).TextColor(color).SingleLine()
		ui.Box(c).Shrink(0).Size(skillSeparator, skillSeparator).Radius(1).
			Margin(0, skillSeparatorGap, 0, skillSeparatorGap).Background(pal.LabelCaption)
		summaryColor := color
		switch model.State {
		case RowStateError:
			summaryColor = pal.StateErrorPrimary
		case RowStateStopped:
			summaryColor = pal.StateWarnLabel
		}
		ui.Text(c, summary).Grow(1).MinWidth(0).FontSize(skillTitleSize).
			FixedLineHeight(skillRowHeight + e.FontDelta).TextColor(summaryColor).SingleLine()
	})
	if expandable && row.Clicked() {
		*props.Expanded = !*props.Expanded
		open = *props.Expanded
	}
	if open {
		card.Children(func() {
			e.instructionsCard(c, model, props.Inspect)
		})
	}
	return card
}

// skillLeading draws the leading disclosure slot: the down chevron while open,
// the skill mark at rest (SkillRow.tsx:76-87). The hover cross-fade between the
// mark and a chevron is not reproduced.
func (e Env) skillLeading(c *ui.Context, open, expandable bool, color ui.Color) {
	box := ui.Box(c).Shrink(0).Size(skillLeadingBox+e.FontDelta, skillLeadingBox+e.FontDelta).
		Center().Margin(0, skillLeadingGap, 0, 0)
	box.Children(func() {
		glyph := "skill-outline"
		if open && expandable {
			glyph = "chevron-down-outline"
		}
		e.glyph(c, glyph, skillGlyphSize+e.FontDelta, color)
	})
}

// instructionsCard draws the bounded instructions disclosure: the header, the
// exact durable output under the code font, and the optional inspect action
// (SkillRow.tsx:158-171, module.css:112-193).
func (e Env) instructionsCard(c *ui.Context, model RowModel, inspect func()) {
	pal := e.Palette
	card := ui.Column(c).MaxHeight(skillInstructionsMaxHeight).Clip().
		Margin(skillInstructionsMargin, 0, skillInstructionsMargin, skillInstructionsMargin).
		Border(skillInstructionsBorder, pal.BorderL1).Radius(primitives.RadiusLG).
		Background(e.Surfaces.MarkdownCodeBlock)
	card.Children(func() {
		header := ui.Column(c).Shrink(0).Background(e.Surfaces.MarkdownCodeBlockBanner)
		header.Children(func() {
			line := ui.Row(c).Padding(skillInstructionsHeaderPadY, skillInstructionsHeaderPadX)
			line.Children(func() {
				ui.Text(c, e.Copy.SkillInstructions).FontSize(skillInstructionsHeaderFont).
					FixedLineHeight(skillInstructionsHeaderLine).
					FontWeight(skillInstructionsHeaderWeight).
					LetterSpacing(skillInstructionsHeaderTracking).
					TextColor(pal.LabelCaption).SingleLine()
			})
			ui.Box(c).Shrink(0).Height(skillInstructionsBorder).Background(pal.BorderL2)
		})
		e.instructionsBody(c, model)
	})
	if inspect != nil {
		action := ui.ButtonBase(c).Shrink(0).AlignSelf(ui.Start).Gap(skillInspectGap).
			Margin(skillInstructionsMargin, 0, skillInspectPadY, skillInstructionsMargin).
			Padding(skillInspectPadY, skillInspectPadX).
			Border(0.5, pal.BorderL4).Radius(skillInspectRadius).
			Background(pal.BgBase).Cursor(ui.CursorPointer)
		actionColor := pal.LabelSecondary
		if action.Hovered() {
			actionColor = pal.LabelPrimary
			action.Background(e.Surfaces.InteractiveBgHoverSolid)
		}
		action.Children(func() {
			e.glyph(c, "inspect-outline-regular", skillInstructionsHeaderFont, actionColor)
			ui.Text(c, e.Copy.SkillInspect).FontSize(skillInspectFont).
				FixedLineHeight(skillInspectLine).TextColor(actionColor).SingleLine()
		})
		if action.Clicked() {
			inspect()
		}
		// The stylesheet reveals the action on hover or focus (module.css:176-193).
		if !action.Hovered() && !action.Focused() {
			action.Opacity(0)
		}
	}
}

// instructionsBody draws the instructions text inside its bounded scroller.
func (e Env) instructionsBody(c *ui.Context, model RowModel) {
	pal := e.Palette
	if model.Output == nil {
		return
	}
	color := pal.LabelSecondary
	if model.State == RowStateError {
		color = pal.StateErrorPrimary
	}
	scroll := ui.Scroll(c).Grow(1).MinHeight(0)
	scroll.Children(func() {
		ui.Text(c, *model.Output).
			Padding(skillInstructionsPadTop, skillInstructionsPadX,
				skillInstructionsPadBottom, skillInstructionsPadX).
			Font(e.CodeFamily).FontSize(e.CodeSize).
			FixedLineHeight(skillCodeLineHeight).TextColor(color)
	})
}

// hiddenText is `.visuallyHidden` (SkillRow.module.css:195-202): the copy
// assistive technology reads for a color-only state, clipped to a 1 DIP box so
// it takes no visible space.
func hiddenText(c *ui.Context, value string) {
	box := ui.Box(c).Shrink(0).Size(1, 1).Clip()
	box.Children(func() {
		ui.Text(c, value).FontSize(1).SingleLine()
	})
}
