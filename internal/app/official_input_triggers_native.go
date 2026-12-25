package app

import (
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// nativeInputTriggerController owns one editor's in-flight candidate generation.
// A source registration and a source name are different identities: replacing a
// disposed registration can never settle or pick the old registration's rows.
type nativeInputTriggerController struct {
	mu         sync.Mutex
	service    *nativeInputTriggersService
	session    string
	draftOwner composerDraftKey
	document   *richtext.Document
	owner      composerTriggerOwner
	plainDraft string
	hit        inputTriggerHit
	leading    bool
	drilled    bool
	generation uint64
	groups     []*nativeInputTriggerGroup
	roster     []*nativeInputTriggerSource
	signal     *nativeplugin.LifetimeSignal
	stopped    bool
	warmed     map[*nativeInputTriggerSource]bool
	wake       func()
}

type nativeInputTriggerGroup struct {
	source  *nativeInputTriggerSource
	items   []nativeInputTriggerCandidate
	crumbs  []nativeInputTriggerCrumb
	pending bool
}

type nativeInputTriggerPick struct {
	controller *nativeInputTriggerController
	source     *nativeInputTriggerSource
	generation uint64
	index      int
	owner      composerTriggerOwner
	plainDraft string
	hit        inputTriggerHit
}

func (m *composerTriggerMenu) stopNativeTrigger() {
	if m == nil || m.nativeController == nil {
		return
	}
	controller := m.nativeController
	m.nativeController = nil
	controller.stop()
}

func (a *desktop) stopNativeTrigger(menu *composerTriggerMenu) { menu.stopNativeTrigger() }

func (c *nativeInputTriggerController) stop() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.stopped = true
	c.generation++
	signal := c.signal
	c.signal, c.groups = nil, nil
	c.mu.Unlock()
	if signal != nil {
		signal.Abort(nil)
	}
	c.service.mu.Lock()
	delete(c.service.controllers, c)
	c.service.mu.Unlock()
}

func (c *nativeInputTriggerController) sourceAdded(source *nativeInputTriggerSource) {
	c.mu.Lock()
	if c.stopped || c.warmed[source] {
		c.mu.Unlock()
		return
	}
	c.warmed[source] = true
	session := c.session
	c.mu.Unlock()
	source.prewarm(session)
	c.wake()
}

func (c *nativeInputTriggerController) sourceRemoved(source *nativeInputTriggerSource) {
	c.mu.Lock()
	for index, group := range c.groups {
		if group.source == source {
			c.groups = append(c.groups[:index], c.groups[index+1:]...)
			break
		}
	}
	delete(c.warmed, source)
	c.mu.Unlock()
	c.wake()
}

func (a *desktop) newNativeTriggerController(menu *composerTriggerMenu, service *nativeInputTriggersService) *nativeInputTriggerController {
	controller := &nativeInputTriggerController{
		service: service, session: a.sessionID, draftOwner: composerDraftKey{a.project.Path, a.sessionID},
		document: menu.owner.doc, warmed: map[*nativeInputTriggerSource]bool{},
		wake: func() {
			if a.window != nil {
				a.window.Invalidate()
			}
		},
	}
	service.mu.Lock()
	if service.controllers == nil {
		service.controllers = map[*nativeInputTriggerController]struct{}{}
	}
	service.controllers[controller] = struct{}{}
	sources := append([]*nativeInputTriggerSource(nil), service.sources...)
	service.mu.Unlock()
	for _, source := range sources {
		controller.sourceAdded(source)
	}
	return controller
}

// nativeTriggerItems joins the actual composer menu with registered sources.
// Groups preserve their rows while a refinement is pending, but each row keeps
// the generation and registration identity needed to fence a later pick.
func (a *desktop) nativeTriggerItems(menu *composerTriggerMenu, hit inputTriggerHit, leading bool, builtin []triggerItem) []triggerItem {
	service := a.nativePlugins.InputTriggers
	if service == nil {
		return builtin
	}
	owner := composerDraftKey{a.project.Path, a.sessionID}
	controller := menu.nativeController
	if controller != nil && (controller.draftOwner != owner || controller.document != menu.owner.doc) {
		menu.stopNativeTrigger()
		controller = nil
	}
	roster := service.roster(hit.trigger)
	if controller == nil {
		if len(roster) == 0 {
			return builtin
		}
		controller = a.newNativeTriggerController(menu, service)
		menu.nativeController = controller
	}
	controller.track(menu, hit, leading, a.draft, roster)
	return controller.items(builtin, menu.owner, a.draft, menuLanguage(a))
}

func (c *nativeInputTriggerController) track(menu *composerTriggerMenu, hit inputTriggerHit, leading bool, plainDraft string, roster []*nativeInputTriggerSource) {
	c.mu.Lock()
	sameRoster := len(c.roster) == len(roster)
	if sameRoster {
		for index, source := range roster {
			if c.roster[index] != source {
				sameRoster = false
				break
			}
		}
	}
	same := !c.stopped && c.signal != nil && c.hit == hit && c.leading == leading &&
		c.owner == menu.owner && (c.document != nil || c.plainDraft == plainDraft) && sameRoster
	c.owner, c.plainDraft = menu.owner, plainDraft
	if same {
		c.mu.Unlock()
		return
	}
	previous := c.signal
	c.generation++
	generation := c.generation
	signal := nativeplugin.NewLifetimeSignal()
	c.signal, c.hit, c.leading, c.drilled = signal, hit, leading, menu.drilled
	c.stopped = false
	// Preserve rows only from this exact registration and trigger.
	groups := make([]*nativeInputTriggerGroup, 0, len(roster))
	for _, source := range roster {
		var items []nativeInputTriggerCandidate
		if c.hit.trigger == source.trigger {
			for _, group := range c.groups {
				if group.source == source {
					items = group.items
					break
				}
			}
		}
		groups = append(groups, &nativeInputTriggerGroup{source: source, items: items, pending: true})
	}
	c.groups = groups
	c.roster = append([]*nativeInputTriggerSource(nil), roster...)
	session, drilled := c.session, c.drilled
	c.mu.Unlock()
	if previous != nil {
		previous.Abort(nil)
	}
	for _, source := range roster {
		if source.header == nil {
			continue
		}
		crumbs := source.headerCrumbs(session, hit, leading, drilled)
		c.mu.Lock()
		if c.generation == generation && !c.stopped {
			for _, group := range c.groups {
				if group.source == source {
					group.crumbs = crumbs
				}
			}
		}
		c.mu.Unlock()
	}
	for _, source := range roster {
		source := source
		source.fetch(session, hit, leading, drilled, signal, func(items []nativeInputTriggerCandidate, err error) {
			c.settle(generation, source, items, err)
		})
	}
}

func (c *nativeInputTriggerController) settle(generation uint64, source *nativeInputTriggerSource, items []nativeInputTriggerCandidate, failure error) {
	c.mu.Lock()
	if c.stopped || c.generation != generation {
		c.mu.Unlock()
		return
	}
	found := false
	for index, group := range c.groups {
		if group.source != source {
			continue
		}
		found = true
		if failure != nil {
			c.groups = append(c.groups[:index], c.groups[index+1:]...)
		} else {
			group.items, group.pending = items, false
		}
		break
	}
	c.mu.Unlock()
	if failure != nil && found {
		log.Printf("[ui-input-trigger] source %q candidates failed: %v", source.name, failure)
	}
	if found {
		c.wake()
	}
}

func (c *nativeInputTriggerController) items(builtin []triggerItem, owner composerTriggerOwner, draft string, english bool) []triggerItem {
	type orderedGroup struct {
		order float64
		rows  []triggerItem
	}
	groups := []orderedGroup{}
	// Built-in source order is zero. Sources with the same order retain the
	// desktop's built-in registration before later plugin registrations.
	if len(builtin) != 0 {
		groups = append(groups, orderedGroup{rows: builtin})
	}
	c.mu.Lock()
	for _, group := range c.groups {
		source := group.source
		rows := make([]triggerItem, 0, len(group.items))
		sectioned := false
		for _, candidate := range group.items {
			sectioned = sectioned || candidate.section != ""
		}
		for index, candidate := range group.items {
			label := candidate.label
			if label == "" {
				label = candidate.name
			}
			alias := ""
			if !strings.EqualFold(label, candidate.name) {
				alias = candidate.name
			}
			icon := candidate.icon
			switch icon {
			case "file":
				icon = "browse-outline-regular"
			case "folder":
				icon = "folder-close-regular"
			case "session":
				icon = "queue-outline-regular"
			}
			item := triggerItem{
				name: label, alias: alias, description: candidate.description, icon: icon,
				source: fmt.Sprintf("native-input:%d:%s", source.sequence, source.name), sourceIndex: index, sectionTitle: candidate.section,
				pending: group.pending, dir: candidate.drill,
				nativePick: &nativeInputTriggerPick{
					controller: c, source: source, generation: c.generation, index: index,
					owner: owner, plainDraft: draft, hit: c.hit,
				},
			}
			if source.showGroupTitle && !sectioned {
				item.sourceTitle = source.name
			}
			rows = append(rows, item)
		}
		if group.pending && len(rows) == 0 {
			title := "加载中…"
			if english {
				title = "Loading…"
			}
			rows = append(rows, triggerItem{
				name: title, source: fmt.Sprintf("native-input:%d:%s", source.sequence, source.name), sourceIndex: -1, pending: true, disabled: true,
				sourceTitle: source.name,
			})
		}
		groups = append(groups, orderedGroup{order: source.order, rows: rows})
	}
	c.mu.Unlock()
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].order < groups[j].order })
	var rows []triggerItem
	for _, group := range groups {
		rows = append(rows, group.rows...)
	}
	return rows
}

func (p *nativeInputTriggerPick) current(a *desktop, menu *composerTriggerMenu) bool {
	if p == nil || menu == nil || menu.nativeController != p.controller || !p.source.current() {
		return false
	}
	c := p.controller
	if c.draftOwner != (composerDraftKey{a.project.Path, a.sessionID}) {
		return false
	}
	if p.owner.doc != nil {
		if a.richComposerMenuOwner(a.composerDraftDocument()) != p.owner {
			return false
		}
	} else if a.draft != p.plainDraft {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped || c.generation != p.generation || c.hit != p.hit {
		return false
	}
	for _, group := range c.groups {
		if group.source == p.source {
			return !group.pending && p.index >= 0 && p.index < len(group.items)
		}
	}
	return false
}

// pickNativeTrigger returns ownership even when an obsolete row is refused,
// preventing a native row from falling into the built-in file/command picker.
func (a *desktop) pickNativeTrigger(item triggerItem, menu *composerTriggerMenu, drill bool, input ...ui.Element) bool {
	pick := item.nativePick
	if pick == nil {
		return false
	}
	if item.pending || !pick.current(a, menu) {
		return true
	}
	controller := pick.controller
	controller.mu.Lock()
	var candidate nativeInputTriggerCandidate
	for _, group := range controller.groups {
		if group.source == pick.source {
			candidate = group.items[pick.index]
			break
		}
	}
	leading := controller.leading
	controller.mu.Unlock()
	position, action := "inline", "pick"
	if leading {
		position = "leading"
	}
	if drill && candidate.drill {
		action = "drill"
	}
	source := pick.source
	var outcome goja.Value
	var callbackError error
	err := source.binding.Call(func() {
		vm := source.binding.VM()
		text := a.draft
		if pick.owner.doc != nil {
			text = pick.owner.doc.Text().String()
		}
		runes := []rune(text)
		start, end := pick.hit.start, pick.hit.end
		if start < 0 || end < start || end > len(runes) {
			callbackError = fmt.Errorf("input trigger span is outside the current editor")
			return
		}
		span := map[string]any{
			"start": len(utf16.Encode(runes[:start])), "end": len(utf16.Encode(runes[:end])),
			"draftRev": int64(pick.owner.revision),
		}
		outcome, callbackError = source.onPick(source.object, vm.ToValue(map[string]any{
			"candidate": candidate.original, "session": map[string]any{"sessionId": controller.session},
			"position": position, "via": "menu", "action": action, "span": span,
		}))
	})
	if err != nil {
		callbackError = err
	}
	if callbackError != nil {
		a.notice = callbackError.Error()
		return true
	}
	// A callback may dispose itself or change the editor through another host
	// service. Check the exact registration and editor again before mutation.
	if !pick.current(a, menu) {
		return true
	}
	var replacement string
	var insertedReference *composerReference
	var hasText, continueMenu bool
	err = source.binding.Call(func() {
		if !nativeTriggerPresent(outcome) {
			return
		}
		if text, ok := outcome.Export().(string); ok {
			if text == "handled" {
				return // the source owns its side effect and performs no editor edit.
			}
			callbackError = fmt.Errorf("input trigger source %q returned unsupported string outcome %q", source.name, text)
			return
		}
		object, ok := outcome.(*goja.Object)
		if !ok {
			callbackError = fmt.Errorf("input trigger source %q returned an invalid pick outcome", source.name)
			return
		}
		textValue, insertValue, claimValue := object.Get("text"), object.Get("insert"), object.Get("claim")
		if nativeTriggerPresent(textValue) && (nativeTriggerPresent(insertValue) || nativeTriggerPresent(claimValue)) || nativeTriggerPresent(insertValue) && nativeTriggerPresent(claimValue) {
			callbackError = fmt.Errorf("input trigger source %q returned conflicting pick outcomes", source.name)
			return
		}
		if nativeTriggerPresent(textValue) {
			replacement, hasText = textValue.String(), true
			continueMenu = nativeTriggerPresent(object.Get("continue")) && object.Get("continue").ToBoolean()
			return
		}
		if nativeTriggerPresent(insertValue) {
			reference, err := nativeTriggerReference(insertValue)
			if err != nil {
				callbackError = fmt.Errorf("input trigger source %q: %w", source.name, err)
				return
			}
			insertedReference = &reference
			return
		}
		if nativeTriggerPresent(claimValue) {
			callbackError = fmt.Errorf("input trigger source %q returned an unsupported claim outcome", source.name)
		}
	})
	if err != nil {
		callbackError = err
	}
	if callbackError != nil {
		a.notice = callbackError.Error()
		return true
	}
	start, end := pick.hit.start, pick.hit.end
	if action == "pick" {
		menu.dismiss()
	} else {
		menu.stopNativeTrigger()
		menu.open, menu.items, menu.pick, menu.highlight = false, nil, -1, 0
		menu.dismissed = ""
	}
	if hasText {
		if pick.owner.doc != nil {
			a.replaceComposerDraftRange(start, end, replacement)
			a.composerDraftChanged()
		} else if len(input) > 0 {
			input[0].ReplaceText(start, end, replacement)
			a.composerDraftChanged()
		}
	} else if insertedReference != nil {
		if pick.owner.doc == nil || !a.replaceComposerDraftRangeWithReference(start, end, *insertedReference) {
			a.notice = "input trigger reference could not be inserted into the current composer"
			return true
		}
		a.composerDraftChanged()
	}
	if (action == "drill" || continueMenu) && hasText {
		menu.drilled = action == "drill"
		menu.dismissed = ""
	}
	a.focusInput = true
	return true
}

// applyNativeHeaderCrumb routes one of a source's own header crumbs back
// through its onPick with the drill action, as the official pipeline does
// (controller.ts:617-637; types.ts:79-101).
func (a *desktop) applyNativeHeaderCrumb(doc *richtext.Document, menu *composerTriggerMenu, crumb composerMentionCrumb) bool {
	source := crumb.source
	if source == nil || !source.current() {
		return false
	}
	draft := doc.Text().String()
	runes := []rune(draft)
	start, end := menu.start, menu.end
	if start < 0 || end < start || end > len(runes) {
		return false
	}
	position := "inline"
	if tokenAtLeading(draft, start) {
		position = "leading"
	}
	span := map[string]any{
		"start": len(utf16.Encode(runes[:start])), "end": len(utf16.Encode(runes[:end])),
		"draftRev": int64(menu.owner.revision),
	}
	var outcome goja.Value
	var callbackErr error
	err := source.binding.Call(func() {
		vm := source.binding.VM()
		value, callErr := source.onPick(source.object, vm.ToValue(map[string]any{
			"candidate": map[string]any{"name": crumb.label, "value": crumb.value},
			"session":   map[string]any{"sessionId": a.sessionID},
			"position":  position, "via": "menu", "action": "drill", "span": span,
		}))
		if callErr != nil {
			callbackErr = callErr
			return
		}
		outcome = value
	})
	if err != nil {
		callbackErr = err
	}
	if callbackErr != nil {
		a.notice = callbackErr.Error()
		return true
	}
	replacement := ""
	if nativeTriggerPresent(outcome) {
		if value, ok := outcome.Export().(string); ok {
			if value == "handled" {
				return true
			}
			a.notice = fmt.Sprintf("input trigger source %q returned unsupported crumb outcome %q", source.name, value)
			return true
		}
		object, ok := outcome.(*goja.Object)
		if !ok {
			a.notice = fmt.Sprintf("input trigger source %q returned an invalid crumb outcome", source.name)
			return true
		}
		if value := object.Get("text"); nativeTriggerPresent(value) {
			replacement = value.String()
		} else if nativeTriggerPresent(object.Get("insert")) || nativeTriggerPresent(object.Get("claim")) {
			a.notice = fmt.Sprintf("input trigger source %q returned an unsupported crumb outcome", source.name)
			return true
		}
	}
	if replacement == "" {
		return true
	}
	doc.Edit(func(edit *richtext.Edit) {
		edit.Replace(start, end, richtext.NewText(replacement))
		caret := start + len([]rune(replacement))
		edit.Select(caret, caret)
	})
	menu.drilled = true
	menu.open = true
	menu.dismissed = ""
	menu.crumbPick = 0
	a.syncComposerDraftFromDocument()
	a.composerDraftChanged()
	return true
}
