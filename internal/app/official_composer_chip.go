package app

import (
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// References retain their domain identity separately from the chip label.
// Desktop file intake retains absolute paths, including a folder's trailing
// slash (ui-conversation/src/client/apply.ts:498-533).
type composerReference struct {
	Kind          string
	ID            string // Session id, or absolute local file/directory path.
	Title         string // Display label; never used to reconstruct a file's path.
	Source        string // Registered input-trigger source for plugin-owned references.
	ClipboardText string // Plain-text projection for plugin-owned references.
}

const (
	composerReferenceSession = "session"
	composerReferenceFile    = "file"
	composerReferenceFolder  = "folder"
	// composerReferenceCommand is a claimed command chip: its clipboard text is
	// the token without the argument separator (CommandChip.tsx:1-28).
	composerReferenceCommand = "command"
	composerChipFont         = 14
)

// ECMAScript's \s / String.trim whitespace includes BOM but excludes NEL.
// Use the upstream grammar's set for both path quoting and prompt boundaries.
func composerWhitespace(r rune) bool {
	return (unicode.IsSpace(r) && r != '\u0085') || r == '\ufeff'
}

// composerFileMention follows context/file-reference/src/grammar.ts:35-45.
// Intake folders are complete references (kind=file upstream), not the open
// quote used by directory completion: the added slash belongs inside the quote.
func composerFileMention(path string, directory bool) (string, bool) {
	if path == "" || hasMentionControlRune(path) {
		return "", false
	}
	if directory && !strings.HasSuffix(path, "/") {
		path += "/"
	}
	if strings.IndexFunc(path, composerWhitespace) >= 0 {
		return "@\"" + path + "\"", true
	}
	return "@" + path, true
}

func composerReferenceMention(ref composerReference) string {
	if ref.Source != "" {
		return ref.ClipboardText
	}
	if ref.Kind == composerReferenceFile || ref.Kind == composerReferenceFolder {
		mention, _ := composerFileMention(ref.ID, ref.Kind == composerReferenceFolder)
		return mention
	}
	title := strings.TrimSpace(ref.Title)
	if title == "" {
		title = ref.ID
	}
	title = strings.NewReplacer(`\`, `\\`, `]`, `\]`).Replace(title)
	return "@[" + title + "](" + composerSessionReferenceURI(ref.ID) + ")"
}

// composerSessionReferenceURI matches session-reference/src/uri.ts:16-18.
// JSON.stringify leaves HTML characters and U+2028/U+2029 literal; Go's JSON
// encoder escapes them. Decode only those escapes, preserving escaped backslashes.
func composerSessionReferenceURI(id string) string {
	quoted, _ := json.Marshal(id) // A string is always JSON-serializable.
	canonical := make([]byte, 0, len(quoted))
	for i := 0; i < len(quoted); {
		if quoted[i] != '\\' {
			canonical = append(canonical, quoted[i])
			i++
			continue
		}
		if i+6 <= len(quoted) {
			literal := ""
			switch string(quoted[i : i+6]) {
			case `\u003c`:
				literal = "<"
			case `\u003e`:
				literal = ">"
			case `\u0026`:
				literal = "&"
			case `\u2028`:
				literal = "\u2028"
			case `\u2029`:
				literal = "\u2029"
			}
			if literal != "" {
				canonical = append(canonical, literal...)
				i += 6
				continue
			}
		}
		canonical = append(canonical, quoted[i:i+2]...)
		i += 2
	}
	return "dsh-session:" + base64.RawURLEncoding.EncodeToString(canonical)
}

func composerReferenceAttachment(ref composerReference) *richtext.Attachment {
	return composerReferenceAttachmentWithFont(ref, ui.Font{
		Family: "Segoe UI, Microsoft YaHei", Size: composerChipFont,
		LineHeight: 24.0 / composerChipFont,
	})
}

func (a *desktop) composerReferenceAttachment(ref composerReference) *richtext.Attachment {
	fonts := a.chatFonts()
	return composerReferenceAttachmentWithFont(ref, ui.Font{
		Family: fonts.textFamily, Size: fonts.textSize,
		LineHeight: (fonts.textSize + 10) / fonts.textSize,
	})
}

// composerCommandAttachment draws the claimed command chip: the token alone in
// the reference chip's business-primary ink (CommandChip.tsx:12-28,
// ReferenceChip.module.css `.chip`).
func composerCommandAttachment(ref composerReference, font ui.Font) *richtext.Attachment {
	name := strings.TrimSpace(ref.Title)
	if name == "" {
		name = strings.TrimSpace(ref.ClipboardText)
	}
	if name == "" {
		name = ref.ID
	}
	const adornment = float32(8)
	label := name
	layout := ui.ShapeText(label, font, 0)
	textWidth, _ := layout.Size()
	if textWidth > 240-adornment {
		runes := []rune(name)
		lo, hi := 0, len(runes)
		for lo < hi {
			mid := (lo + hi + 1) / 2
			trial := ui.ShapeText(string(runes[:mid])+"…", font, 0)
			width, _ := trial.Size()
			if width <= 240-adornment {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		label = string(runes[:lo]) + "…"
		layout = ui.ShapeText(label, font, 0)
		textWidth, _ = layout.Size()
	}
	return &richtext.Attachment{
		Name: name, Width: textWidth + adornment, Height: font.Size + 10, Data: ref,
		Draw: func(p *ui.Painter, r ui.Rect) {
			_, lineHeight := layout.Size()
			p.TextLayout(layout, r.X+4, r.Y+(r.H-lineHeight)/2, p.Theme().Accent)
		},
	}
}

// ReferenceChip.module.css:3-25 / composer-editor.module.css:2-16:
// transparent resting background, 4px horizontal padding, regular 14px domain
// icon, 3px gap, inherited text size and a truncating label capped at 240px.
// The old permanently tinted pill and invented circular dot were not upstream.
func composerReferenceAttachmentWithFont(ref composerReference, font ui.Font) *richtext.Attachment {
	if ref.Kind == composerReferenceCommand {
		return composerCommandAttachment(ref, font)
	}
	name := ref.Title
	if ref.Kind == composerReferenceSession {
		name = strings.TrimSpace(name)
	}
	if name == "" {
		name = ref.ID
	}
	icon := "queue-outline-regular" // ReferenceIcon.tsx uses this shared geometry.
	url := ""
	if ref.Source == "" {
		url = composerSessionReferenceURI(ref.ID)
	}
	if ref.Kind == composerReferenceFile {
		icon = "browse-outline-regular"
		if ref.Source == "" {
			url = composerReferenceMention(ref)
		}
	} else if ref.Kind == composerReferenceFolder {
		icon = "folder-close-regular"
		if ref.Source == "" {
			url = composerReferenceMention(ref)
		}
	}
	const adornment = float32(4 + 14 + 3 + 4)
	label := name
	layout := ui.ShapeText(label, font, 0)
	textWidth, _ := layout.Size()
	if textWidth > 240-adornment {
		runes := []rune(name)
		lo, hi := 0, len(runes)
		for lo < hi {
			mid := (lo + hi + 1) / 2
			trial := ui.ShapeText(string(runes[:mid])+"…", font, 0)
			width, _ := trial.Size()
			if width <= 240-adornment {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		label = string(runes[:lo]) + "…"
		layout = ui.ShapeText(label, font, 0)
		textWidth, _ = layout.Size()
	}
	return &richtext.Attachment{
		Name: name, URL: url, Width: textWidth + adornment,
		Height: font.Size + 10, Data: ref,
		Draw: func(p *ui.Painter, r ui.Rect) {
			ink := p.Theme().Accent
			p.Icon(officialIcon(icon), ui.Rect{X: r.X + 4, Y: r.Y + (r.H-14)/2, W: 14, H: 14}, ink)
			_, lineHeight := layout.Size()
			p.TextLayout(layout, r.X+21, r.Y+(r.H-lineHeight)/2, ink)
		},
	}
}

func (a *desktop) composerReferenceAttributes(ref composerReference) richtext.Attributes {
	attachment := a.composerReferenceAttachment(ref)
	attributes := richtext.Attributes{Attachment: attachment}
	if ref.Kind == composerReferenceFile && ref.Source == "" {
		attributes.Link = attachment.URL
	}
	return attributes
}

// insertComposerReference puts a menu pick at the caret as one undo step.
func (a *desktop) insertComposerReference(ref composerReference) {
	if ref.ID == "" {
		return
	}
	doc := a.composerDraftDocument()
	doc.Edit(func(e *richtext.Edit) {
		anchor, caret := e.Selection()
		start, end := min(anchor, caret), max(anchor, caret)
		text := richtext.NewText("").Append(string(richtext.ObjectReplacement), a.composerReferenceAttributes(ref))
		e.Replace(start, end, text)
		e.Select(start+1, start+1)
	})
	a.syncComposerDraftFromDocument()
}

func (a *desktop) replaceComposerDraftRangeWithReference(start, end int, ref composerReference) bool {
	if ref.ID == "" || ref.Source == "" || ref.ClipboardText == "" {
		return false
	}
	doc := a.composerDraftDocument()
	runes := []rune(doc.Text().String())
	if start < 0 || end < start || end > len(runes) {
		return false
	}
	insertSpace := end == len(runes) || runes[end] != ' '
	replacement := richtext.NewText("").Append(string(richtext.ObjectReplacement), a.composerReferenceAttributes(ref))
	caret := start + 1
	if insertSpace {
		replacement = replacement.Append(" ", richtext.Attributes{})
		caret++
	}
	doc.Edit(func(e *richtext.Edit) {
		e.Replace(start, end, replacement)
		e.Select(caret, caret)
	})
	a.syncComposerDraftFromDocument()
	return true
}

// insertComposerCommandChip inserts a claimed command chip followed by the
// claim token's own separator (editor/runtime.ts:334-342 inserts claim.token's
// suffix), keeping one existing separator when the draft already has it.
func (a *desktop) insertComposerCommandChip(start, end int, ref composerReference, separator string) bool {
	if ref.ID == "" || ref.Source == "" || ref.ClipboardText == "" {
		return false
	}
	if separator == "" {
		separator = " "
	}
	doc := a.composerDraftDocument()
	runes := []rune(doc.Text().String())
	if start < 0 || end < start || end > len(runes) {
		return false
	}
	separatorRunes := []rune(separator)
	insertSeparator := end+len(separatorRunes) > len(runes) ||
		string(runes[end:end+len(separatorRunes)]) != separator
	replacement := richtext.NewText("").Append(string(richtext.ObjectReplacement), a.composerReferenceAttributes(ref))
	caret := start + 1
	if insertSeparator {
		replacement = replacement.Append(separator, richtext.Attributes{})
		caret += len(separatorRunes)
	}
	doc.Edit(func(e *richtext.Edit) {
		e.Replace(start, end, replacement)
		e.Select(caret, caret)
	})
	a.syncComposerDraftFromDocument()
	return true
}

// Desktop paste/drop preserves selected text and inserts after the selection,
// retaining file order and a single undo step (editor/runtime.ts:353-363).
func (a *desktop) insertComposerFileReferences(refs []composerReference) {
	if len(refs) == 0 {
		return
	}
	doc := a.composerDraftDocument()
	doc.Edit(func(e *richtext.Edit) {
		anchor, caret := e.Selection()
		at := max(anchor, caret)
		var inserted richtext.Text
		if at > 0 {
			before := []rune(e.Text().String())[at-1]
			if !composerWhitespace(before) {
				inserted = inserted.Append(" ", richtext.Attributes{})
			}
		}
		for _, ref := range refs {
			inserted = inserted.Append(string(richtext.ObjectReplacement), a.composerReferenceAttributes(ref))
			inserted = inserted.Append(" ", richtext.Attributes{})
		}
		e.Replace(at, at, inserted)
		e.Select(at+inserted.Len(), at+inserted.Len())
	})
	a.syncComposerDraftFromDocument()
}

func composerLocalFileReference(path string, directory bool) composerReference {
	kind := composerReferenceFile
	label := filepath.Base(path)
	if directory {
		kind = composerReferenceFolder
		label += "/"
	}
	return composerReference{Kind: kind, ID: path, Title: label}
}

// composerPromptText is the prompt a send carries: text runs verbatim and each
// reference atom as its canonical mention. It must not use PlainText, which
// drops attachments from the draft (clipboard.go:181-184).
func (a *desktop) composerPromptText() string {
	doc := a.composerDraftDocument()
	var out strings.Builder
	first := true
	for _, paragraph := range doc.Text().Paragraphs() {
		if !first {
			out.WriteByte('\n')
		}
		first = false
		for _, run := range paragraph.Runs {
			if ref, ok := attachmentReference(run.Attributes.Attachment); ok && run.Text == string(richtext.ObjectReplacement) {
				out.WriteString(composerReferenceMention(ref))
				continue
			}
			out.WriteString(run.Text)
		}
	}
	return out.String()
}

// dataReference reads the composer reference an attachment carries.
func attachmentReference(attachment *richtext.Attachment) (composerReference, bool) {
	if attachment == nil {
		return composerReference{}, false
	}
	ref, ok := attachment.Data.(composerReference)
	return ref, ok
}

// composerDraftPlainText projects atoms for draft storage and trigger detection.
// File/folder atoms keep canonical absolute @paths; session atoms retain the
// existing @title display projection. Separators are inserted by the intake.
func composerDraftPlainText(text richtext.Text) string {
	var out strings.Builder
	first := true
	for _, paragraph := range text.Paragraphs() {
		if !first {
			out.WriteByte('\n')
		}
		first = false
		for _, run := range paragraph.Runs {
			if ref, ok := attachmentReference(run.Attributes.Attachment); ok && run.Text == string(richtext.ObjectReplacement) {
				// A pick inserts the trailing space itself, as every menu row
				// settles its token; the plain view must not add a second one.
				if ref.Source != "" {
					out.WriteString(ref.ClipboardText)
				} else if ref.Kind == composerReferenceFile || ref.Kind == composerReferenceFolder {
					out.WriteString(composerReferenceMention(ref))
				} else {
					out.WriteString("@" + ref.Title)
				}
				continue
			}
			out.WriteString(run.Text)
		}
	}
	return out.String()
}

// composerDraftReferences lists the references in the draft in order, so a
// later step can persist and restore them next to the draft text.
func (a *desktop) composerDraftReferences() []composerReference {
	doc := a.composerDraftDocument()
	var refs []composerReference
	for _, paragraph := range doc.Text().Paragraphs() {
		for _, run := range paragraph.Runs {
			if ref, ok := attachmentReference(run.Attributes.Attachment); ok {
				refs = append(refs, ref)
			}
		}
	}
	return refs
}
