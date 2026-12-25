package app

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"dsh-mygo/internal/features/conversation/secretmask"

	"github.com/egoist/mygo/ui"
)

// fileMention is one file reference in a sent user message: `@path` or
// `@"path with spaces"`, the spelling the composer's mention grammar produces
// (context/file-reference/src/grammar.ts:35-45).
type fileMention struct {
	Start, End int
	// Label is the text shown in the bubble: the path's base name.
	Label string
	// Path is the recorded reference path, resolved against the workspace when
	// the chip opens.
	Path string
}

// userTextView is the user bubble's body. A masked message keeps the secret
// rendering untouched; otherwise the file references the composer wrote render
// as the official inline chips, so a sent `@src/app.go` reads as the file it
// names rather than a long absolute path (UserContent.tsx:47-52 renders the text
// through the user-text nodes, whose file node is an interactive chip).
func (a *desktop) userTextView(c *ui.Context, m transcriptMessage) {
	if len(secretmask.Scan(m.Text)) > 0 {
		a.secretTextView(c, m)
		return
	}
	if len(scanUserInlineRefs(m.Text)) == 0 {
		a.secretTextView(c, m)
		return
	}
	a.fileMentionParagraph(c, m)
}

// scanFileMentions finds the file references in a sent message. A reference
// starts at `@` on a text boundary and runs to the next whitespace, or is
// quoted when the path contains whitespace. `@[label](dsh-session:id)` session
// references and a lone `@` stay text: the official Session chip is not
// interactive either (UserText.tsx:62-64).
func scanFileMentions(text string) []fileMention {
	refs := make([]fileMention, 0, 2)
	for i := 0; i < len(text); {
		if text[i] != '@' || (i > 0 && !mentionBoundary(text[i-1])) {
			i++
			continue
		}
		start := i
		next := i + 1
		var path string
		if next < len(text) && text[i+1] == '"' {
			end := strings.IndexByte(text[next+1:], '"')
			if end < 0 {
				i = next
				continue
			}
			path = text[next+1 : next+1+end]
			next = next + 1 + end + 1
		} else {
			for next < len(text) {
				r, size := utf8.DecodeRuneInString(text[next:])
				if unicode.IsSpace(r) || mentionStop(r) {
					break
				}
				next += size
			}
			path = text[i+1 : next]
		}
		if path == "" || strings.HasPrefix(path, "[") || strings.HasPrefix(path, "(") {
			i = next
			continue
		}
		refs = append(refs, fileMention{Start: start, End: next, Label: fileMentionLabel(path), Path: path})
		i = next
	}
	return refs
}

// mentionBoundary reports whether b can precede a reference: whitespace or the
// control punctuation a sentence opens with, as "@x" at the start.
func mentionBoundary(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '(', '[', '{':
		return true
	}
	return false
}

// mentionStop ends an unquoted reference at the punctuation a sentence puts
// after it. The official grammar ends on whitespace alone; Chinese sentences
// run on to their punctuation, so a closing comma stays out of the path here.
func mentionStop(r rune) bool {
	switch r {
	case '，', '。', '；', '：', '！', '？', '、', '）', '】', '》', '」', '』', '”':
		return true
	}
	return false
}

// fileMentionLabel is the chip's text: the base name, so a long absolute path
// does not stretch the bubble.
func fileMentionLabel(path string) string {
	trimmed := strings.TrimRight(path, "/\\")
	if trimmed == "" {
		return path
	}
	if cut := strings.LastIndexAny(trimmed, "/\\"); cut >= 0 {
		return trimmed[cut+1:]
	}
	return trimmed
}

// sessionMention matches the composer's session reference spelling
// `@[title](dsh-session:id)` (composerReferenceMention).
var sessionMention = regexp.MustCompile(`@\[((?:\\.|[^\\\]])*)\]\(dsh-session:[^)]+\)`)
var sessionMentionEscape = regexp.MustCompile(`\\(.)`)

func sessionMentionLabel(raw string) string {
	return sessionMentionEscape.ReplaceAllString(raw, "$1")
}

// skillMention matches a `/name` skill token at a text boundary: the same
// grammar ScanReference reads, with the name closed by a boundary so a path
// like /usr/bin is not mistaken for a skill.
var skillMention = regexp.MustCompile(`(?:^|[\s(])/([a-z0-9][a-z0-9_-]*)(?:$|[\s)])`)

// referenceLabels lists what the message references, as the official
// `referenceLabels` does: session titles, file names and skill names, once each
// and in reading order (UserContent.tsx:53-57).
func referenceLabels(text string) []string {
	type placed struct {
		at    int
		label string
	}
	refs := make([]placed, 0, 4)
	for _, match := range sessionMention.FindAllStringSubmatchIndex(text, -1) {
		refs = append(refs, placed{match[0], sessionMentionLabel(text[match[2]:match[3]])})
	}
	for _, ref := range scanFileMentions(text) {
		refs = append(refs, placed{ref.Start, ref.Label})
	}
	for _, match := range skillMention.FindAllStringSubmatchIndex(text, -1) {
		refs = append(refs, placed{match[0], "/" + text[match[2]:match[3]]})
	}
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].at < refs[j].at })
	labels := make([]string, 0, len(refs))
	seen := map[string]bool{}
	for _, ref := range refs {
		if ref.label == "" || seen[ref.label] {
			continue
		}
		seen[ref.label] = true
		labels = append(labels, ref.label)
	}
	return labels
}

// referenceSummaryView is UserContent.tsx:53-57: the line under the bubble that
// names what the message references.
func (a *desktop) referenceSummaryView(c *ui.Context, m transcriptMessage) {
	labels := referenceLabels(m.Text)
	if len(labels) == 0 {
		return
	}
	text := fmt.Sprintf("%s %s", localizedText(c, "引用了", "Referenced"), strings.Join(labels, "、"))
	appText(c, text).FontSize(13).FixedLineHeight(18).TextColor(c.Theme().TextMuted).SingleLine()
}
