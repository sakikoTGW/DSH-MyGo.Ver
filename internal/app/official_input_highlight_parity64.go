package app

// composerBuiltinTriggerSources assigns source-relative positions before the
// native registry merges sources; section headings do not define source identity.
func composerBuiltinTriggerSources(items []triggerItem, trigger byte) []triggerItem {
	indexes := make(map[string]int)
	for i := range items {
		source := "builtin:command"
		if trigger == '@' {
			source = "builtin:reference"
		} else if items[i].command == "" && !items[i].disabled {
			source = "builtin:shortcuts"
		}
		items[i].source, items[i].sourceIndex = source, indexes[source]
		indexes[source]++
	}
	return items
}

// settleTriggerItems mirrors menu.ts:96-120: refinements retain (source,index),
// not candidate identity or the flattened row number; settled invalid positions
// fall back to the first selectable ready row. A fresh trigger resets it.
func (m *composerTriggerMenu) settleTriggerItems(hit inputTriggerHit, items []triggerItem) {
	source, index, retain := "", 0, false
	if m.open && m.trigger == hit.trigger && m.highlight >= 0 && m.highlight < len(m.items) {
		old := m.items[m.highlight]
		source, index, retain = old.source, old.sourceIndex, true
	}
	m.open = len(items) > 0
	m.trigger, m.start, m.end, m.query, m.quoted = hit.trigger, hit.start, hit.end, hit.query, hit.quoted
	m.items, m.highlight = items, -1
	if retain {
		for i, item := range items {
			if item.source == source && item.sourceIndex == index && !item.disabled {
				m.highlight = i
				return
			}
		}
	}
	for i, item := range items {
		if !item.disabled && !item.pending {
			m.highlight = i
			return
		}
	}
}
