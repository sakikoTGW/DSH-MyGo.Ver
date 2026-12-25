package app

import (
	"strings"

	"github.com/egoist/mygo/ui/richtext"
)

type composerMentionCrumb struct {
	label   string
	query   string
	current bool
	// value and source carry a native source's own crumb: the value goes back
	// through its onPick with the drill action (types.ts:79-101,180).
	value  string
	source *nativeInputTriggerSource
}

// composerMentionBreadcrumbs exposes the workspace root and every ancestor of
// a directory reached by drilling from the menu.
func composerMentionBreadcrumbs(query string, drilled bool) []composerMentionCrumb {
	if !drilled {
		return nil
	}
	slash := strings.LastIndexByte(query, '/')
	if slash < 0 {
		return nil
	}
	segments := strings.Split(strings.Trim(query[:slash], "/"), "/")
	if len(segments) == 1 && segments[0] == "" {
		segments = nil
	}
	crumbs := make([]composerMentionCrumb, 0, len(segments)+1)
	crumbs = append(crumbs, composerMentionCrumb{label: "工作区"})
	var path strings.Builder
	for i, segment := range segments {
		if segment == "" {
			continue
		}
		if path.Len() > 0 {
			path.WriteByte('/')
		}
		path.WriteString(segment)
		crumbs = append(crumbs, composerMentionCrumb{
			label: segment, query: path.String() + "/", current: i == len(segments)-1,
		})
	}
	return crumbs
}

func (crumb composerMentionCrumb) mention(quoted bool) string {
	if quoted {
		return "@\"" + crumb.query
	}
	return "@" + crumb.query
}

func (menu *composerTriggerMenu) mentionBreadcrumbs() []composerMentionCrumb {
	// A source's own header wins over the workspace-derived breadcrumbs.
	if native := menu.nativeHeaderCrumbs(); len(native) > 0 {
		return native
	}
	if menu.trigger != '@' {
		return nil
	}
	return composerMentionBreadcrumbs(menu.query, menu.drilled)
}

// nativeHeaderCrumbs maps the crumbs of the source whose rows the menu is
// showing (the highlighted row, else its first native row).
func (menu *composerTriggerMenu) nativeHeaderCrumbs() []composerMentionCrumb {
	controller := menu.nativeController
	if controller == nil || !menu.open {
		return nil
	}
	var source *nativeInputTriggerSource
	for index := max(0, menu.highlight); index < len(menu.items); index++ {
		if pick := menu.items[index].nativePick; pick != nil {
			source = pick.source
			break
		}
	}
	if source == nil {
		return nil
	}
	controller.mu.Lock()
	defer controller.mu.Unlock()
	for _, group := range controller.groups {
		if group.source != source || len(group.crumbs) == 0 {
			continue
		}
		crumbs := make([]composerMentionCrumb, len(group.crumbs))
		for index, crumb := range group.crumbs {
			crumbs[index] = composerMentionCrumb{
				label: crumb.label, value: crumb.value, current: crumb.current, source: source,
			}
		}
		return crumbs
	}
	return nil
}

func (menu *composerTriggerMenu) queueMentionCrumb(index int) bool {
	crumbs := menu.mentionBreadcrumbs()
	if index < 0 || index >= len(crumbs) || crumbs[index].current || !menu.open {
		return false
	}
	menu.crumbPick = index + 1
	menu.pick = -1
	return true
}

// applyRichComposerMentionCrumb returns to an ancestor by replacing only the
// active trigger token, keeping the editor focused and the suggestion menu open.
func (a *desktop) applyRichComposerMentionCrumb(doc *richtext.Document, menu *composerTriggerMenu) bool {
	index := menu.crumbPick - 1
	menu.crumbPick = 0
	crumbs := menu.mentionBreadcrumbs()
	if index < 0 || index >= len(crumbs) || crumbs[index].current {
		return false
	}
	crumb := crumbs[index]
	if crumb.source != nil {
		return a.applyNativeHeaderCrumb(doc, menu, crumb)
	}
	text := crumb.mention(menu.quoted)
	start, end := menu.start, menu.end
	doc.Edit(func(edit *richtext.Edit) {
		edit.Replace(start, end, richtext.NewText(text))
		caret := start + len([]rune(text))
		edit.Select(caret, caret)
	})
	menu.drilled = true
	menu.open = true
	menu.dismissed = ""
	a.syncComposerDraftFromDocument()
	a.composerDraftChanged()
	return true
}

func (menu *composerTriggerMenu) clearMentionNavigation() {
	menu.drilled = false
	menu.quoted = false
	menu.crumbPick = 0
}
