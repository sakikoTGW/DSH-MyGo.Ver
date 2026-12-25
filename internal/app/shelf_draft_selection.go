package app

import (
	"path/filepath"
	"strings"
	"unicode/utf8"

	"dsh-mygo/internal/features/conversation/secretmask"
	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui/richtext"
)

// A draft's object glyph is not the file or the session it represents.
// Split only on actual attachment runs, in document order. Mask the whole
// document before slicing so selecting part of a credential cannot reveal it.
// Returning nil,true disables the lossy shortcut for proprietary/unknown atoms.
func (a *desktop) shelfRichSelection(text richtext.Text, start, end int) (shelf.Collection, bool) {
	selected := text.Slice(start, end)
	if !strings.ContainsRune(selected.String(), richtext.ObjectReplacement) {
		return nil, false
	}
	safe := []rune(secretmask.Mask(text.String()))
	if start < 0 || end > len(safe) || start >= end {
		return nil, true
	}
	var items shelf.Collection
	cursor, from := start, start
	origin := a.shelfOrigin()
	origin.Role = "user"
	flush := func(to int) {
		content := strings.TrimSuffix(string(safe[from:to]), "\u2060")
		if strings.TrimSpace(content) != "" {
			items = append(items, shelf.Item{Kind: shelf.Text, Origin: origin, Text: content})
		}
	}
	for i, p := range selected.Paragraphs() {
		if i > 0 {
			cursor++
		}
		for _, run := range p.Runs {
			n := utf8.RuneCountInString(run.Text)
			if cursor+n > end {
				return nil, true
			}
			if run.Attributes.Attachment == nil {
				if strings.ContainsRune(run.Text, richtext.ObjectReplacement) {
					return nil, true
				}
				cursor += n
				continue
			}
			ref, ok := attachmentReference(run.Attributes.Attachment)
			if !ok || ref.Source != "" || ref.ID == "" || n != 1 || run.Text != string(richtext.ObjectReplacement) || safe[cursor] != richtext.ObjectReplacement {
				return nil, true
			}
			flush(cursor)
			switch ref.Kind {
			case composerReferenceSession:
				path, _, known := a.knownSessionOwner(ref.ID)
				if !known || a.archivedSessions[ref.ID] {
					return nil, true
				}
				items = append(items, shelfSessionDrag(path, ref.ID, ref.Title).items...)
			case composerReferenceFile, composerReferenceFolder:
				// An explicit @file chip stays an @file even if it points to a PNG.
				path := filepath.FromSlash(ref.ID)
				if !filepath.IsAbs(path) || hasMentionControlRune(path) || strings.HasPrefix(filepath.ToSlash(path), "//") {
					return nil, true
				}
				kind := shelf.File
				if ref.Kind == composerReferenceFolder {
					kind = shelf.Folder
				}
				items = append(items, shelf.Item{Kind: kind, Path: filepath.Clean(path), Origin: origin})
			default:
				return nil, true
			}
			cursor++
			from = cursor
		}
	}
	if cursor != end {
		return nil, true
	}
	flush(end)
	return items, true
}
