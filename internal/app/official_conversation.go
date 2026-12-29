package app

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// Composer metrics from ui-conversation's InputBar.module.css and the shared
// ConversationRoot tokens (all CSS px = DIP):
//   - card: gap 12, padding-top 8, radius --dsw-radius-panel 28
//     (InputBar.module.css:54-86; ui-theme/src/styles/base.css:18-24);
//   - root: padding 0 var(--dsh-composer-side-clearance) 4px, clearance 16
//     (InputBar.module.css:2-11; ConversationRoot.module.css:519);
//   - draft: min-height 36, padding 4px 8px 0 14px, line-height 24, capped at
//     --dsh-composer-text-max-height 336px
//     (InputBar.module.css:186-202; ConversationRoot.module.css:437-443);
//   - controls: 4px 8px 8px around the row, 12px gaps, 32px round buttons
//     (InputBar.module.css:273-345, 392-424).
const (
	composerCardRadius     = float32(28)  // --dsw-radius-panel
	composerCardGap        = float32(12)  // .card gap
	composerCardTopPad     = float32(8)   // .card padding-top
	composerSideClearance  = float32(16)  // --dsh-composer-side-clearance
	composerRootBottomPad  = float32(4)   // .root padding-bottom
	composerDraftMinHeight = float32(36)  // .input min-height
	composerHeroDraftMin   = float32(52)  // .hero .input min-height
	composerDraftTopPad    = float32(4)   // .input padding-top
	composerDraftRightPad  = float32(8)   // .input padding-right
	composerDraftLeftPad   = float32(14)  // .input padding-left
	composerDraftMaxHeight = float32(336) // --dsh-composer-text-max-height
	composerRowTopPad      = float32(4)   // .row padding-top
	composerRowSidePad     = float32(8)   // .row padding-inline
	composerRowBottomPad   = float32(8)   // .row padding-bottom
	composerControlSize    = float32(32)  // .add / .primary diameter
	composerControlRadius  = float32(999) // .add / .primary border-radius
	composerAddGlyphSize   = float32(14)  // InputBar.tsx:519 IconPlusOutlineMedium
	composerSendGlyphSize  = float32(16)  // InputBar.tsx:558-591 16px svg
	// InputBar.module.css:288-330: the row keeps 12px gaps, tightens to 8px
	// below a 560px card, and the permission chip sheds its label at 460px
	// (PermissionSelect.module.css:93-97). The composer card is the row.
	composerRowGap               = float32(12)
	composerCompactCardWidth     = float32(560)
	composerCompactRowGap        = float32(8)
	composerPermissionLabelWidth = float32(460)
	composerDisabledOpacity      = float32(0.4) // .primary:disabled opacity
)

// composerInputSurface is the composer card fill, --dsw-specific-input-major:
// neutral-bluish-00 (#ffffff) in light and neutral-bluish-850 (#2c2c2e) in dark
// (ui-theme/src/styles/design-platform.css:314,465; InputBar.module.css:71).
func composerInputSurface(dark bool) ui.Color {
	if dark {
		return ui.Hex("#2c2c2e")
	}
	return ui.Hex("#ffffff")
}

// composerSendFill and composerSendHover are --dsw-alias-button-info-fill and
// its hover: deepseek-500 in light and deepseek-400 in dark, swapped while
// hovered (design-platform.css:26-28,212-213,364-365; InputBar.module.css:
// 392-419). composerSendInk is --dsw-alias-label-on-color, white in both
// palettes (design-platform.css:254,406).
func composerSendFill(dark bool) ui.Color {
	if dark {
		return ui.Hex("#7aaaff")
	}
	return ui.Hex("#4176e6")
}

func composerSendHover(dark bool) ui.Color {
	if dark {
		return ui.Hex("#4176e6")
	}
	return ui.Hex("#7aaaff")
}

var composerSendInk = ui.Hex("#ffffff")

// conversationHeader follows ConversationSessionHeader's resident structure:
// title cluster, slot-backed actions/utilities/corner, then the view tabs.
// The title cluster carries Session ancestry (a subagent child's parent
// breadcrumb); the selected workspace path stays out of it because the official
// session header receives session ancestry, not the project directory.
func (a *desktop) conversationHeader(c *ui.Context) {
	if a.sessionID == "" || !a.hasChatHistory() {
		// Keep the blank header's 40px height and the workspace control.
		// The title, Session actions and tabs need conversation history.
		ui.Row(c).FillWidth().Shrink(0).MinHeight(40).Padding(10, 12, 0, 20).
			Justify(ui.End).AlignItems(ui.Center).Children(func() {
			a.forkProgress(c)
			a.conversationRightbarExpand(c)
		})
		return
	}

	// ConversationRoot.module.css: the right corner extends 16px into
	// the 28px inset. The current crumb and tabs share an 8px indent.
	// ConversationHeader.tsx: the header grid is `auto minmax(0, 1fr)` — the
	// leading slot holds navigation, and the session-header slot holds the title
	// row (title, mode, utilities) above the view tabs.
	width, _ := c.Size()
	titleWidth := width - a.sidebarWidth(c) - a.rightbarColumnWidth(c) - 20 - 28
	rightInset := float32(28)
	if a.nativeWorkspacePaneAvailable() && !a.rightbarPaneOpen() {
		rightInset = 12
	}
	header := ui.Row(c).MinHeight(76).FillWidth().Shrink(0).
		Padding(10, rightInset, 0, 20).AlignItems(ui.Stretch)
	header.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).Height(30).FillWidth().Gap(8).Justify(ui.Start).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Grow(1).MinWidth(0).Padding(0, 12, 0, 8).Gap(10).Justify(ui.Start).AlignItems(ui.Center).Children(func() {
					title := a.sessionDisplayTitle(a.sessionID, a.sessionTitle)
					appText(c, title).FontSize(14).FontWeight(500).FixedLineHeight(20).
						SingleLine().Shrink(1).MinWidth(0).MaxWidth(420).Tooltip(title)
					if titleWidth > 540 {
						a.agentPresetLabel(c)
					}
				})
				a.forkProgress(c)

				// conversation.session.header.utilities: the session-panel toggle is
				// the header's first utility button (ui-session-panel/README.zh.md:28).
				a.sessionPanelToggle(c)
				// conversation.session.header.utilities: the more-actions menu is
				// composed from the contextMenus registry, not a built-in list.
				a.conversationMoreActions(c)
				// conversation.session.header.corner: the way into a collapsed
				// right sidebar, past the utilities' edge (ui-sidebar-right
				// ExpandButton.tsx:1-55). It disappears while the panel is open.
				a.conversationRightbarExpand(c)
			})

			// .tabs: margin-top 10, left padding 8, 20px column gap
			// (ConversationRoot.module.css:225-236).
			ui.Row(c).FillWidth().Margin(10, 0, 0, 0).Padding(0, 0, 0, 8).
				Gap(20).Justify(ui.Start).AlignItems(ui.Start).Children(func() {
				a.conversationTab(c, "", "对话")
				if a.trajectoryVisible() {
					a.conversationTab(c, "trajectory", "轨迹")
				}
				// ui-deliverables ReviewTab: a Changes view joins the conversation
				// tabs while the Session has recorded file edits.
				a.sessionPanel.latestChange = 0
				if turns := a.sessionChangedTurns(); len(turns) > 0 {
					// Share the header's result so the panel never rescans long transcripts.
					a.sessionPanel.latestChange = turns[len(turns)-1]
					a.conversationTab(c, "changes", officialStreamText(c, "改动", "Changes"))
				}
			})
		})
	})
	header.BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border)
}

func (a *desktop) forkProgress(c *ui.Context) {
	if a.forkingInWorkspace() {
		small(c, officialStreamText(c, "正在创建分支…", "Creating branch…")).SingleLine().Shrink(0).Margin(0, 8)
	}
}

func (a *desktop) conversationRightbarExpand(c *ui.Context) {
	if !a.nativeWorkspacePaneAvailable() || a.rightbarPaneOpen() {
		return
	}
	expand := iconButtonWithSize(c, "panel-left-outline-regular", "展开右侧边栏", 15, true)
	expand.Size(28, 28)
	if expand.Clicked() {
		a.toggleNativeWorkspacePane(c)
	}
}

func (a *desktop) conversationTab(c *ui.Context, id, label string) {
	active := a.activeTab == id
	// .tab (ConversationRoot.module.css:260-288): 13/16 500 tertiary label, a
	// 35px box with 10/9px vertical padding whose -10px top margin cancels the
	// row's 10px lead, 10px inline hit padding, and a 2px underline inset to the
	// padding edges and sitting on the -1px bottom edge.
	button := ui.ButtonBase(c.Key("conversation-tab/"+id)).Column().Height(35).Padding(10, 10, 9).Margin(-10, -10, 0, -10).
		Gap(0).Shrink(0).Justify(ui.Start).AlignItems(ui.Stretch).Label(label).Cursor(ui.CursorPointer)
	selected := chatTransition(c, button, "selected", active)
	button.Children(func() {
		color := c.Theme().TextMuted.Mix(c.Theme().Accent, selected)
		appText(c, label).FontSize(13).FontWeight(500).FixedLineHeight(16).
			TextColor(color).Shrink(0)
		if selected > 0 {
			line := ui.Box(c).Height(2).Absolute().Left(10).Right(10).Bottom(-1).
				Radius(2).Background(c.Theme().Accent)
			if selected < 1 {
				line.Scale(.45+.55*selected, 1).Opacity(selected)
			}
		}
	})
	if button.Clicked() {
		a.activeTab = id
		a.panel = ""
	}
}

func (a *desktop) hasScrollableDecision() bool {
	p := a.pending[a.sessionID]
	return p != nil && !p.Hidden && !p.Minimized &&
		(len(p.Questions) == 0 || computerUseQuestion(p) == nil && planReviewQuestion(p) == nil)
}

func (a *desktop) composer(c *ui.Context) {
	// InputBar.module.css:2-11 pads the root 0 var(--dsh-composer-side-clearance)
	// 4px: 16px beside the card (ConversationRoot.module.css:519) and 4px below
	// it. No top pad: the composer stack's 6px gap owns the space above
	// (ConversationRoot.module.css:421-429).
	root := ui.Column(c).FillWidth().Shrink(0).Padding(0, composerSideClearance, composerRootBottomPad).
		AlignItems(ui.Center)
	// Pass the actual space left by the header, notices and footer down to
	// the decision's scroll area. The draft and its Stop button stay intact.
	if a.hasScrollableDecision() {
		root.Shrink(1).MinHeight(0).Padding(8, composerSideClearance, composerRootBottomPad)
	}
	root.Children(func() {
		stack := ui.Column(c).Width(a.composerCardWidth(c)).MaxWidthPercent(100).
			AlignItems(ui.Stretch).MinHeight(0).Gap(6)
		stack.Children(func() {
			ui.Column(c).FillWidth().MinHeight(0).Padding(0, 16).Gap(6).Children(func() {
				if pending := a.pending[a.sessionID]; pending != nil && !pending.Hidden {
					a.pendingView(c, pending)
					// Queued requests stay visible: the user answers them in turn
					// rather than having them silently replaced.
					if queued := a.visibleQueuedInteractions(a.sessionID); queued > 0 {
						appText(c, strconv.Itoa(queued)+" 个请求在等待回答").FontSize(12).
							FixedLineHeight(17).TextColor(c.Theme().TextMuted)
					}
				}
				a.taskDock(c)
				a.goalDock(c)
			})
			// Chat shows the pending messages and their actions inline.
			if a.activeTab == "trajectory" || a.activeTab == "changes" && a.sessionHasChangedFiles() {
				a.queueDock(c)
			}
			a.composerCard(c)
		})
	})
	a.footer(c)
	// conversation.input.overlay: the Session's feedback dialog/toast and the
	// plan document preview ride the composer entry, as the official overlay
	// seats do (FeedbackDialog.tsx:1-8).
	a.feedbackOverlay(c)
	a.planPreviewDialog(c)
}

// composerModelCompact follows control-row-layout.ts:13-21: measure the
// expanded leading and trailing groups against the row's content width, and
// collapse only when the real demand does not fit. The model trigger caps at
// the official 360px; every other width is the same padding, glyph and gap the
// controls use below.
func (a *desktop) composerModelCompact(c *ui.Context, modelLabel, effortLabel string) bool {
	card := a.composerCardWidth(c)
	row := card - 2*composerRowSidePad
	if row <= 0 {
		return true
	}
	gap := composerRowGap
	if card <= composerCompactCardWidth {
		gap = composerCompactRowGap
	}
	text := func(value string, size float32, weight int) float32 {
		if value == "" {
			return 0
		}
		width, _ := c.MeasureText(0, ui.Span{Text: value, Size: size, Weight: weight})
		return width
	}
	icon, showLabel := a.permissionTriggerParts(row)
	permission := float32(12 + 4 + 14)
	if icon != "" {
		permission += 16 + 4
	}
	if showLabel {
		permission += 4 + text(a.permissionLabel(c), 13, 500)
	}
	leading := composerControlSize + gap + min(permission, 220)
	if a.sessionMeta.planModeTarget() {
		plan := 2*planChipPadX + 14 + planChipGap + text(officialText(c, "计划"), planChipFont, 500)
		leading += gap + max(planChipMinW, plan)
		if a.sessionMeta.PlanError != "" {
			leading += gap + text(a.sessionMeta.PlanError, 12, 400)
		}
	}
	model := float32(12+14+4) + text(modelLabel, 13, 400)
	if effortLabel != "" {
		model += 4 + text(effortLabel, 13, 400)
	}
	model = min(model, float32(360))
	trailing := model + gap + composerControlSize
	if a.isRunning() && !a.composerEmpty() {
		// A draft keeps Stop beside Send; account for both the extra control
		// and the explicit queue/steer label when deciding whether the model
		// trigger can stay expanded.
		label := "排队发送"
		if a.inputDeliveryMode(false) == "steer" {
			label = "插话发送"
		}
		trailing += gap + 20 + composerSendGlyphSize + 4 + text(officialText(c, label), 12, 500)
	}
	return leading+gap+trailing > row
}

// composerCardWidth mirrors --dsh-composer-card-max-width,
// calc(var(--dsh-chat-content-width) + 32px): the card is the transcript column
// plus the 16px clearances the InputBar root pads on each side
// (ConversationRoot.module.css:518-519). The root's padding shrinks it on a
// narrow window, as max-width does in CSS.
func (a *desktop) composerCardWidth(c *ui.Context) float32 {
	width := a.conversationWidth(c) + 2*composerSideClearance
	if root := c.Root().Bounds().W; root > 0 {
		if available := root - a.sidebarWidth(c) - a.rightbarColumnWidth(c) - 2*composerSideClearance; available > 0 {
			width = min(width, available)
		}
	}
	return width
}

// composerCard mirrors InputBar's card/editor/row tree. The add control is
// the official command-menu plus control; file uploads are not represented
// until the backend exposes the corresponding attachment state.
func (a *desktop) composerCard(c *ui.Context) { a.composerCardVariant(c, false) }

// composerCardHero is the empty-state variant of the same tree: InputBar's
// hero keeps a 52px two-line draft floor (InputBar.module.css:255-259), while
// the docked composer collapses to its 36px one-line floor.
func (a *desktop) composerCardHero(c *ui.Context) { a.composerCardVariant(c, true) }

func (a *desktop) composerCardVariant(c *ui.Context, hero bool) {
	if a.readOnlySession {
		// The opening notice can be dismissed. Keep the reason beside the
		// disabled send control and keep any existing draft available to copy.
		if a.composerDrag != nil {
			a.composerDrag.Reset()
		}
		a.composerFocused, a.composerComposing = false, false
		ui.Row(c.Key("history-read-only")).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center).
			Radius(20).Background(composerInputSurface(c.Theme().Dark)).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
				appText(c, officialStreamText(c, "只读历史 · 更新 DSH 内核后可继续对话", "Read-only history · Update DSH to continue this conversation")).FontSize(13).TextColor(c.Theme().Text)
				if draft := a.draft; draft != "" {
					ui.Scroll(c).FillWidth().MaxHeight(96).Children(func() {
						appText(c, draft).FontSize(14).FillWidth().Selectable()
					})
				}
			})
			updateLabel := officialText(c, "检查更新")
			update := ui.ButtonBase(c).Row().Height(32).Padding(0, 10).Gap(4).Shrink(0).
				Radius(16).Background(surfaceSelector(c.Theme().Dark)).Label(updateLabel).Tooltip(updateLabel).
				Cursor(ui.CursorPointer).TextColor(c.Theme().Text)
			if update.Hovered() {
				update.Background(surfaceSelectorHover(c.Theme().Dark))
			}
			update.Children(func() {
				appText(c, updateLabel).FontSize(12).FontWeight(500).FixedLineHeight(20).
					TextColor(c.Theme().Text).SingleLine()
			})
			if update.Clicked() {
				if a.appUpdateURL() != "" {
					a.checkAppUpdate(true)
				} else {
					a.openSettings("updates")
					a.checkForUpdate()
				}
			}
			primaryComposerButton(c, "arrow-up", officialText(c, "发送消息 · Ctrl+Enter"), false)
		})
		return
	}
	// MyGo's native file entry points come first: the drag-over state the
	// overlay and the rail read is current in this frame, and the root is the
	// window-wide drop target the official document-level listeners stand for.
	drag, over := a.composerAttachmentIntake(c, c.Root())
	fonts := a.chatFonts()
	_, viewportHeight := c.Size()
	draftMinHeight := composerDraftMinHeight
	if hero {
		draftMinHeight = composerHeroDraftMin
	}
	// InputBar.module.css:54-86: gap 12, top pad 8, the 28px panel radius, the
	// --dsw-specific-input-major fill, and the soft elevation: a 0.5px hairline
	// (--dsw-alias-border-l2) plus two faint glows, drawn as shadows so it costs
	// no layout (ui-theme/src/styles/gradient-shadow-text.css:25-34).
	card := ui.Column(c).FillWidth().Shrink(0).Gap(composerCardGap).Padding(composerCardTopPad, 0, 0, 0).
		Radius(composerCardRadius).Background(composerInputSurface(c.Theme().Dark)).
		Shadow(0, 0, 0, 0.5, c.Theme().Border).
		Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, 0.03)).
		Shadow(0, 0, 24, 0, ui.RGBA(0, 0, 0, 0.03))
	if direct, onCard := a.shelfComposerTarget(c, card); onCard {
		drag, over = direct, true
	}
	if over {
		a.composerDropHint(c, card, drag)
	} else if a.composerDrag.Active() {
		a.composerDropOverlay(c, card)
	}
	card.Children(func() {
		a.composerAttachmentRail(c)
		placeholderText := officialTextFrom(c, "dsh-client-ui-conversation", "发消息或创建任务, / 调用指令, @ 文件或对话")
		if !a.hasChatHistory() {
			placeholderText = officialTextFrom(c, "dsh-client-ui-conversation", "描述你想要构建的内容, / 调用指令, @ 文件或对话")
		}
		// Plan mode swaps the composer placeholder
		// (ui-conversation InputBar.tsx:83-85, locale placeholder.plan).
		if a.sessionMeta.planModeTarget() {
			placeholderText = officialStreamText(c, "描述你的任务以生成计划", "describe your task to generate plan")
		}
		// InputBar.module.css:186-202: min-height 36 (52 in the hero), padding
		// 4px 8px 0 14px, the card's 24px line-height. .scroll caps the draft at
		// 336px and scrolls past it (ConversationRoot.module.css:437-443); a short
		// window additionally keeps the draft under 45% of the viewport so the
		// transcript never disappears behind the capsule.
		maxHeight := min(composerDraftMaxHeight, max(composerDraftMinHeight, viewportHeight*.45))
		if !hero && a.hasScrollableDecision() {
			// Show up to three lines while answering a request. The same
			// scrollable editor keeps the rest of the draft and its selection.
			maxHeight = min(maxHeight, 3*(fonts.textSize+10))
		}
		// The draft is a richtext document so the next step can put inline
		// reference chips in it; desktop.draft stays the last-synced plain text
		// for the draft store, the send path and the existing tests
		// (official_composer_draft.go). The editor font's LineHeight is the
		// text area's old FixedLineHeight: the card's 24px line box at the
		// default 14px size (InputBar.module.css:186-202).
		font := ui.Font{Family: fonts.textFamily, Size: fonts.textSize, LineHeight: (fonts.textSize + 10) / fonts.textSize}
		doc := a.composerDraftDocument()
		draftText := a.composerDraftText()
		draftWidth := a.composerCardWidth(c) - composerDraftLeftPad - composerDraftRightPad
		draftHeight := a.composerDraftAreaHeight(c, doc, draftText, font, draftWidth, draftMinHeight, maxHeight)
		var input ui.Element
		var menu *composerTriggerMenu
		var keyState *composerGestureState
		// The draft and its placeholder share one box. The rich text editor's
		// own placeholder is not used: InputBar's stays a single ellipsized
		// line in the docked bar and clamps at two lines in the hero, inset
		// 4px 8px auto 14px with label-caption ink
		// (InputBar.module.css:235-269). The overlay ignores input, so presses
		// still reach the draft beneath it.
		// EditorBase's text starts at its own box origin: its Theme.Padding note
		// says the room around the text is the app's, so the official insets
		// (InputBar.module.css .input padding 4px 8px 0 14px) come from the
		// editor's margin. Stretch subtracts both margins from the available
		// width so wrapping and composerDraftAreaHeight use the same measure.
		// The draft and the control row are keyed: the rail above them comes and
		// goes with the staged files, and an element's identity is its parent
		// and slot otherwise (ui/context.go:269-289), so an unkeyed editor would
		// lose its state and the focus each time the rail appeared.
		ui.Column(c.Key("composer-draft")).FillWidth().Clip().Children(func() {
			editor := richtext.EditorBase(c, doc, richtext.EditorOptions{
				Label:      officialText(c, "消息"),
				Font:       font,
				NoMarkdown: true,
				ReadOnly:   a.composerLocked() || a.sending[a.sessionID],
				Menu:       a.shelfDraftMenu(c, doc),
				OnLink: func(link string) {
					// A typed mention the lexicon colored opens through the
					// source that published its name.
					if a.openComposerTypedReference(link) {
						return
					}
					if a.openComposerTypedPath(c, link) {
						return
					}
					// A source-owned reference belongs to the source that
					// inserted it; only unmatched links reach file preview.
					if a.openComposerSourceReference(link) {
						return
					}
					a.openComposerFileReference(c, link)
				},
				// OnKey sees a key before the editor takes it, as OnTextKey
				// does for a text area: Enter sends, Shift+Enter keeps its
				// newline, and the inline menu takes its arrows, Tab, Enter and
				// Escape.
				OnKey: func(key ui.Key, mods ui.Modifiers) bool {
					return a.composerRichKey(menu, keyState, key, mods)
				},
				// A menu's Paste (a Mac menu bar's ⌘V, the context menu's)
				// sends an edit command instead of a key: files win there too.
				OnCommand: func(name string) bool {
					return name == "paste" && a.pasteComposerFiles(nil)
				},
				// The editor owns its input method; its preedit is drawn at the
				// caret, so the placeholder must leave while it shows.
				OnCompose: func(preedit string) {
					a.composerComposing = preedit != ""
					c.Invalidate()
				},
			}).AlignSelf(ui.Stretch).MinWidth(0).Height(draftHeight).MinHeight(draftMinHeight).MaxHeight(maxHeight).
				Margin(composerDraftTopPad, composerDraftRightPad, 0, composerDraftLeftPad).
				// InputBar.module.css keeps the prompt transparent and moves the
				// focus affordance to the card (`.card:focus-within`), so the
				// editor's own ring would draw a second, inner text box.
				FocusRing(false).
				// Like appText, smooth on a transparent layer. Only the clipped
				// editor viewport is cached, regardless of the draft length.
				Cache()
			keyState = ui.Local(editor, "composer-submit-gesture", func() composerGestureState { return composerGestureState{} })
			menu = ui.Local(editor, "composer-trigger-menu", newComposerTriggerMenu)
			input = editor
			a.composerFocused = input.Focused()
			if a.focusInput {
				input.Focus()
				a.focusInput = false
			}
			// The menu's chosen row is applied before detection so a directory
			// pick re-opens on the deeper token in this same frame.
			if a.applyRichComposerMenuPick(doc, menu) {
				c.Invalidate()
			}
			// Link decoration changes only attributes. Keep Enter and a
			// directory descent bound across that exact revision only.
			before := a.richComposerMenuOwner(doc)
			a.decorateComposerTypedReferences(doc)
			if version := doc.Version(); version != before.revision {
				if keyState.pending && keyState.submitted == before {
					keyState.submitted.revision = version
				}
				if menu.owner == before {
					menu.owner.revision = version
				}
				if pos := keyState.recall; pos != nil && pos.owner == before {
					pos.owner.revision = version
				}
			}
			if a.trackRichComposerTrigger(doc, input, menu) {
				c.Invalidate()
			}
			if input.Changed() {
				a.syncComposerDraftFromDocument()
				a.composerDraftChanged()
				a.prepareDraftSession()
			}
			if submit, accelerated := composerRichGesture(keyState); submit && keyState.submitted == a.richComposerMenuOwner(doc) {
				a.syncComposerDraftFromDocument()
				a.sendWithGesture(accelerated)
			}
			draftText = a.composerDraftText()
			// An input method's composition is painted by the editor before it
			// commits to the document; the empty-draft placeholder must not sit
			// under it (the official composer hides its placeholder while the
			// editor is composing).
			if draftText == "" && !a.composerComposing {
				// Drop the optional slash and mention hints as a pair rather
				// than cutting a hint in half. Keep plan copy and hero intact.
				if !hero {
					if lead, _, ok := strings.Cut(placeholderText, ", /"); ok {
						w, _ := c.MeasureText(0, ui.Span{Text: placeholderText, Font: fonts.textFamily, Size: fonts.textSize})
						if w > draftWidth {
							placeholderText = lead
						}
					}
				}
				// The overlay shares the draft column, whose origin already sits
				// below the card's top padding: adding that padding again dropped
				// the placeholder below the line the caret occupies.
				ui.Column(c).Absolute().Left(composerDraftLeftPad).Top(composerDraftTopPad).
					Right(composerDraftRightPad).IgnoreInput(true).Children(func() {
					placeholder := appText(c, placeholderText).Font(fonts.textFamily).FontSize(fonts.textSize).
						FixedLineHeight(fonts.textSize + 10).TextColor(labelCaption).MinWidth(0).Shrink(0)
					if hero {
						placeholder.MaxLines(2)
					} else {
						placeholder.SingleLine()
					}
				})
			}
		})

		// InputBar.module.css:273-286: 4px 8px 8px around the control row.
		// The row is space-between with the trailing group growing to the end
		// edge — an expanding spacer would eat the line and force the wrap the
		// official layout only takes when the card really runs out of width
		// (`.trailing { margin-left: auto }`, InputBar.module.css:312-321).
		cardWidth := a.composerCardWidth(c)
		rowGap := composerRowGap
		if cardWidth <= composerCompactCardWidth {
			// InputBar.module.css:324-330: 8px gaps in a narrow card.
			rowGap = composerCompactRowGap
		}
		ui.Row(c.Key("composer-row")).Wrap().FillWidth().Gap(rowGap).Justify(ui.SpaceBetween).
			Padding(composerRowTopPad, composerRowSidePad, composerRowBottomPad).
			AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(rowGap).AlignItems(ui.Center).Children(func() {
				// .add is a 32px round selector chip (InputBar.module.css:333-345):
				// --dsw-specific-selector fill, --dsw-alias-interactive-bg-hover-solid
				// on hover, and the 14px plus outline glyph of InputBar.tsx:519.
				add := ui.ButtonBase(c).Size(composerControlSize, composerControlSize).Center().Shrink(0).
					Radius(composerControlRadius).Background(surfaceSelector(c.Theme().Dark)).
					Label(officialText(c, "打开命令菜单")).Tooltip(officialText(c, "打开命令菜单")).
					Cursor(ui.CursorPointer).TextColor(c.Theme().Text)
				if add.Hovered() {
					add.Background(surfaceSelectorHover(c.Theme().Dark))
				}
				add.Children(func() { glyph(c, "plus-outline-medium", composerAddGlyphSize) })
				if add.Clicked() {
					// The "+" toggles the composer's command menu, as the
					// official input bar does — not the global command palette,
					// which lives on the Plugins page.
					a.toggleRichCommandList(doc, input, menu)
				}

				// InputBar.module.css:271-272 orders the left group attach + Plan + Read-only.
				a.planChip(c)
				a.permissionMenu(c)
			})

			ui.Row(c).Gap(rowGap).AlignItems(ui.Center).Grow(1).MinWidth(0).Justify(ui.End).Children(func() {
				a.modelMenu(c)

				if a.isRunning() {
					if a.composerEmpty() {
						stop := primaryComposerButton(c, "stop", "中断当前会话", !a.stopping)
						if stop.Clicked() {
							a.stop()
						}
						return
					}
					// A draft must not replace the only way to stop the running
					// task. Keep Stop as a secondary control and Send as the
					// primary action, with its delivery behaviour on the button.
					stop := secondaryComposerButton(c, "stop", "中断当前会话", !a.stopping)
					if stop.Clicked() {
						a.stop()
					}
					sendable := a.composerSendable()
					label := "排队发送"
					if a.inputDeliveryMode(false) == "steer" {
						label = "插话发送"
					}
					send := busyComposerSendButton(c, officialText(c, label), sendable)
					if send.Clicked() && sendable && !a.composerCommandHandled(menu, false) {
						a.send()
					}
					return
				}
				// InputBar.tsx:381-382: an attachment-only draft is a draft, and
				// a pending upload keeps the control off until every receipt is
				// staged.
				sendable := a.composerSendable()
				send := primaryComposerButton(c, "arrow-up", officialText(c, "发送消息 · Ctrl+Enter"), sendable)
				if send.Clicked() && sendable && !a.composerCommandHandled(menu, false) {
					a.send()
				}
			})
		})
		// The trigger menu is a window overlay attached to the input so it can
		// sit above the card's box (MenuView.module.css:1-8).
		a.composerTriggerMenuView(c, input, card, menu)
	})
}

// composerDraftAreaHeight is the draft editor's height for this frame: the
// draft text's, clamped to the official 36px floor (52 in the hero) and the
// 336px cap of --dsh-composer-text-max-height (InputBar.module.css:186-202;
// ConversationRoot.module.css:437-443). It uses the editor's last layout when
// the width has not changed since, and otherwise shapes the same text with the
// same font, so a restored draft gets its full height on the first frame. A
// content or width change asks for one more frame: the editor measures the
// text as it paints it, and the box settles on that measurement.
func (a *desktop) composerDraftAreaHeight(c *ui.Context, doc *richtext.Document, text string, font ui.Font, textWidth, minHeight, maxHeight float32) float32 {
	state := a.composerDraftState()
	textWidth = max(textWidth, 1)
	measured, ok := doc.ContentHeight()
	if !ok || state.textWidth != textWidth || state.font != font {
		// No layout yet, or one at another width or font: shape the same text
		// with the composer's font, as the editor will lay it out.
		_, measured = ui.ShapeText(text, font, textWidth).Size()
	}
	// CSS's min-height wins over max-height, so a short window cannot pull the
	// hero's 52px floor below the two lines it stands for.
	height := max(minHeight, min(maxHeight, measured+composerDraftTopPad))
	rootWidth := c.Root().Bounds().W
	if height != state.height || state.textWidth != textWidth || state.rootWidth != rootWidth ||
		state.font != font || state.version != doc.Version() {
		state.height, state.textWidth, state.rootWidth = height, textWidth, rootWidth
		state.font, state.version = font, doc.Version()
		c.Invalidate()
	}
	return height
}

func composerPermissionLabel(mode string) string {
	switch mode {
	case "read-only":
		return "只读"
	case "workspace-write":
		return "工作区内修改"
	case "danger-full-access":
		return "完全访问"
	default:
		return mode
	}
}

func primaryComposerButton(c *ui.Context, icon, label string, enabled bool) ui.Element {
	// .primary is a 32px round button on --dsw-alias-button-info-fill with
	// --dsw-alias-label-on-color ink; hover swaps to button-info-hover, and the
	// disabled state keeps the fill but drops the whole control to 40% opacity
	// (InputBar.module.css:392-424). The token is not the palette accent: it is
	// deepseek-500 in light and deepseek-400 in dark (design-platform.css:212,364).
	dark := c.Theme().Dark
	button := ui.ButtonBase(c).Size(composerControlSize, composerControlSize).Center().Shrink(0).
		Radius(composerControlRadius).Background(composerSendFill(dark)).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer).
		TextColor(composerSendInk).Disabled(!enabled).DimDisabled(false)
	if !enabled {
		button.Opacity(composerDisabledOpacity)
	}
	if button.Hovered() && enabled {
		button.Background(composerSendHover(dark))
	}
	button.Children(func() {
		composerButtonGlyph(c, button, icon, composerSendGlyphSize, composerSendInk, enabled)
	})
	return button
}

func secondaryComposerButton(c *ui.Context, icon, label string, enabled bool) ui.Element {
	dark := c.Theme().Dark
	button := ui.ButtonBase(c).Size(composerControlSize, composerControlSize).Center().Shrink(0).
		Radius(composerControlRadius).Background(surfaceSelector(dark)).Border(.5, officialBorderL2(dark)).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer).TextColor(c.Theme().Text).
		Disabled(!enabled).DimDisabled(false)
	if !enabled {
		button.Opacity(composerDisabledOpacity)
	}
	if button.Hovered() && enabled {
		button.Background(surfaceSelectorHover(dark))
	}
	button.Children(func() {
		composerButtonGlyph(c, button, icon, composerAddGlyphSize, c.Theme().Text, enabled)
	})
	return button
}

// busyComposerSendButton names the busy-enter behaviour on the control itself.
// When a draft keeps both Stop and Send visible, an icon alone would not tell
// whether the new message queues or steers the current task.
func busyComposerSendButton(c *ui.Context, label string, enabled bool) ui.Element {
	dark := c.Theme().Dark
	button := ui.ButtonBase(c).Row().Height(composerControlSize).Padding(0, 10).Gap(4).
		Shrink(0).Justify(ui.Center).Radius(composerControlRadius).
		Background(composerSendFill(dark)).Label(label).Tooltip(label).Cursor(ui.CursorPointer).
		TextColor(composerSendInk).Disabled(!enabled).DimDisabled(false)
	if !enabled {
		button.Opacity(composerDisabledOpacity)
	}
	if button.Hovered() && enabled {
		button.Background(composerSendHover(dark))
	}
	button.Children(func() {
		composerButtonGlyph(c, button, "arrow-up", composerSendGlyphSize, composerSendInk, enabled)
		appText(c, label).FontSize(12).FontWeight(500).FixedLineHeight(20).
			TextColor(composerSendInk).SingleLine()
	})
	return button
}

func (a *desktop) footer(c *ui.Context) { a.metadataFooter(c) }

// openWorkspacePath opens the session workspace the way ui-open-in-app's
// workspace control does (ui-open-in-app/src/client/OpenPathAction.tsx): the
// host's open-in-app route owns the association, and the shell opener is the
// fallback for a bridge-less build. A missing directory fails before either,
// so the header reports the real cause instead of the shell's error 5.
func (a *desktop) openWorkspacePath() error {
	path := a.project.Path
	if path == "" {
		return errNoWorkspacePath
	}
	if _, err := os.Stat(path); err != nil {
		return err
	}
	if a.bridge != nil && a.bridge.OpenIn != nil {
		if err := a.bridge.OpenIn.Open(context.Background(), "", path); err == nil {
			return nil
		} else if !errors.Is(err, ErrBridgeNotConnected) {
			return err
		}
	}
	return mygo.Shell.OpenPath(path)
}

// errNoWorkspacePath is reported when the session has no working directory.
var errNoWorkspacePath = errors.New("尚未选择工作区")
