package app

import (
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// typedReferenceLinkPrefix marks the editor links the lexicon scan adds to
// plain-text mentions; a click routes them to the publishing source.
const typedReferenceLinkPrefix = "dsh-typed-ref:"

// typedPathLinkPrefix marks the links the @path scan adds; a click previews the
// file the token names.
const typedPathLinkPrefix = "dsh-typed-path:"

// composerTypedReference is one plain-text mention the lexicon scan matched
// (ui-conversation/src/client/input/decorations.ts scanTextRefs).
type composerTypedReference struct {
	start, end int
	name       string
	source     string
	link       string
}

// decorateComposerTypedReferences colors plain-text trigger mentions whose
// name is on a source's lexicon. SilentEdit keeps the decoration out of the
// undo history, as the official editor's text-ref transform does.
func (a *desktop) decorateComposerTypedReferences(doc *richtext.Document) {
	if doc == nil {
		return
	}
	var owners map[byte]map[string]*nativeInputTriggerSource
	var catalog string
	var revision uint64
	service := a.nativePlugins.InputTriggers
	if service != nil {
		revision = service.catalogRevision()
	}
	if a.typedRefDoc == doc && a.typedRefVersion == doc.Version() && a.typedRefRevision == revision && a.typedRefSession == a.sessionID {
		return
	}
	draft := doc.Text().String()
	if service != nil {
		owners, catalog = service.typedReferenceOwners(a.sessionID)
	}
	key := catalog
	spans := scanComposerTypedReferences(draft, owners)
	if a.typedRefDoc == doc {
		for _, old := range a.typedRefs {
			link := old.link
			doc.SilentEdit(func(edit *richtext.Edit) {
				edit.Format(old.start, old.end, func(attrs *richtext.Attributes) {
					if attrs.Link == link {
						attrs.Link = ""
					}
				})
			})
		}
	}
	for _, span := range spans {
		link := span.link
		doc.SilentEdit(func(edit *richtext.Edit) {
			edit.Format(span.start, span.end, func(attrs *richtext.Attributes) {
				attrs.Link = link
			})
		})
	}
	a.typedRefDoc, a.typedRefDraft, a.typedRefRevision = doc, draft, revision
	a.typedRefVersion, a.typedRefSession = doc.Version(), a.sessionID
	a.typedRefKey, a.typedRefs = key, spans
}

// scanComposerTypedReferences matches the official rules: a trigger at the
// draft start or after whitespace, then a word-ish name that is an exact
// lexicon member; a '/' token must end at whitespace or the draft end.
func scanComposerTypedReferences(draft string, owners map[byte]map[string]*nativeInputTriggerSource) []composerTypedReference {
	if draft == "" {
		return nil
	}
	runes := []rune(draft)
	var out []composerTypedReference
	for index := 0; index < len(runes); {
		trigger := byte(runes[index])
		if trigger != '/' && trigger != '@' || index > 0 && !composerWhitespace(runes[index-1]) {
			index++
			continue
		}
		end := index + 1
		for end < len(runes) && composerReferenceNameRune(runes[end]) {
			end++
		}
		name := string(runes[index+1 : end])
		if name != "" && (trigger != '/' || end == len(runes) || composerWhitespace(runes[end])) {
			if source := owners[trigger][name]; source != nil {
				out = append(out, composerTypedReference{
					start: index, end: end, name: name, source: source.name,
					link: typedReferenceLink(source.name, name),
				})
			}
		}
		index = end
	}
	// '@path' tokens: quoted through their closing quote, or an unquoted run
	// with a separator or extension after trailing punctuation is trimmed
	// (decorations.ts pathEnd). A named token above wins an overlap.
	for index := 0; index < len(runes); index++ {
		if runes[index] != '@' || index > 0 && !composerWhitespace(runes[index-1]) {
			continue
		}
		if index+1 >= len(runes) {
			continue
		}
		end := 0
		if runes[index+1] == '"' {
			end = composerQuotedPathEnd(runes, index)
		} else {
			end = composerUnquotedPathEnd(runes, index)
		}
		if end <= index+1 {
			continue
		}
		overlapped := false
		for _, ref := range out {
			if index < ref.end && end > ref.start {
				overlapped = true
				break
			}
		}
		if overlapped {
			continue
		}
		path := strings.Trim(strings.TrimPrefix(string(runes[index:end]), "@"), `"`)
		if path == "" {
			continue
		}
		out = append(out, composerTypedReference{start: index, end: end, name: path, link: typedPathLink(path)})
	}
	sort.SliceStable(out, func(left, right int) bool { return out[left].start < out[right].start })
	return out
}

// composerUnquotedPathEnd returns the end of an unquoted @path token, or 0 when
// it names no path: trailing prose punctuation is trimmed and a separator or
// extension must remain (decorations.ts PATH_LIKE_RE, TRAILING_PUNCTUATION).
func composerUnquotedPathEnd(runes []rune, start int) int {
	end := start + 1
	for end < len(runes) && !composerWhitespace(runes[end]) {
		end++
	}
	for end > start+2 && composerTrailingPunctuation(runes[end-1]) {
		end--
	}
	if end <= start+1 {
		return 0
	}
	if !strings.ContainsAny(string(runes[start+1:end]), `/\\.`) {
		return 0
	}
	return end
}

// composerQuotedPathEnd returns the end of a @"..." token: a closing quote ends
// it; an open quote names a folder drill up to its last slash when only
// punctuation and whitespace follow (decorations.ts pathEnd).
func composerQuotedPathEnd(runes []rune, start int) int {
	closed := -1
	for index := start + 2; index < len(runes); index++ {
		if runes[index] == '\n' {
			break
		}
		if runes[index] == '"' {
			closed = index
			break
		}
	}
	if closed > start+2 {
		return closed + 1
	}
	lastSlash := -1
	for index := start + 2; index < len(runes) && runes[index] != '\n'; index++ {
		if runes[index] == '/' {
			lastSlash = index
		}
	}
	if lastSlash < 0 {
		return 0
	}
	next := lastSlash + 1
	for next < len(runes) && composerTrailingPunctuation(runes[next]) {
		next++
	}
	if next == len(runes) || composerWhitespace(runes[next]) {
		return lastSlash + 1
	}
	return 0
}

func composerTrailingPunctuation(r rune) bool {
	return strings.ContainsRune(".,;:!?，。；：！？", r)
}

// composerReferenceNameRune is the official matcher's name class: \w plus '-'
// (decorations.ts TEXT_REF_RE).
func composerReferenceNameRune(r rune) bool {
	return r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

func typedReferenceLink(source, name string) string {
	return typedReferenceLinkPrefix + url.QueryEscape(source) + ":" + url.QueryEscape(name)
}

func typedPathLink(path string) string {
	return typedPathLinkPrefix + url.QueryEscape(path)
}

// openComposerTypedPath previews the file a clicked @path token names; a
// directory token stays a drill while the person keeps typing.
func (a *desktop) openComposerTypedPath(c *ui.Context, link string) bool {
	if !strings.HasPrefix(link, typedPathLinkPrefix) {
		return false
	}
	path, err := url.QueryUnescape(strings.TrimPrefix(link, typedPathLinkPrefix))
	if err != nil || c == nil || !a.nativeWorkspaceAvailable() {
		return true
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(a.project.Path, path)
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return true
	}
	a.rightbarOpenTab(c, "text")
	pane := a.nativeWorkspace.sessions[a.sessionID]
	if pane == nil {
		return true
	}
	pane.file, pane.text, pane.fileErr, pane.loading = path, "", nil, false
	a.documentPreviewSync(path)
	c.Invalidate()
	return true
}

// openComposerTypedReference routes a clicked typed mention to its source's
// openReference, with the session appearance the official decorations use.
func (a *desktop) openComposerTypedReference(link string) bool {
	if !strings.HasPrefix(link, typedReferenceLinkPrefix) {
		return false
	}
	parts := strings.SplitN(strings.TrimPrefix(link, typedReferenceLinkPrefix), ":", 2)
	if len(parts) != 2 {
		return true
	}
	sourceName, err := url.QueryUnescape(parts[0])
	if err != nil {
		return true
	}
	name, err := url.QueryUnescape(parts[1])
	if err != nil {
		return true
	}
	service := a.nativePlugins.InputTriggers
	if service == nil {
		return true
	}
	source := service.referenceOwner(sourceName)
	if source == nil || source.openReference == nil {
		return true
	}
	var callbackErr error
	callErr := source.binding.Call(func() {
		vm := source.binding.VM()
		_, err := source.openReference(source.object,
			vm.ToValue(map[string]any{"sessionId": a.sessionID}),
			vm.ToValue(map[string]any{"ref": name, "appearance": "session"}))
		if err != nil {
			callbackErr = err
		}
	})
	if callErr != nil {
		callbackErr = callErr
	}
	if callbackErr != nil {
		a.notice = callbackErr.Error()
	}
	return true
}
