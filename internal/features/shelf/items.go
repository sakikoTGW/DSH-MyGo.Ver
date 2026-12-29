// Package shelf models user-selected material and reusable prompts. It has no
// dependency on a running Host, the UI toolkit or the Windows clipboard.
package shelf

import (
	"crypto/rand"
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

type Kind string

const (
	Text    Kind = "text"
	Message Kind = "message"
	Session Kind = "session"
	Code    Kind = "code"
	Link    Kind = "link"
	File    Kind = "file"
	Image   Kind = "image"
	Folder  Kind = "folder"
	Prompt  Kind = "prompt"
)

// Origin stays on the device. Quoting a message uses its human-readable
// conversation title and role, never its private storage path or IDs.
type Origin struct {
	Project      string `json:"project,omitempty"`
	Session      string `json:"session,omitempty"`
	Conversation string `json:"conversation,omitempty"`
	Message      string `json:"message,omitempty"`
	Job          string `json:"job,omitempty"`
	Role         string `json:"role,omitempty"`
	Turn         int    `json:"turn,omitempty"`
}

// An item is a value. Paths point to originals and are never deleted by the
// shelf. Asset is a private, opaque file name for a captured binary attachment.
// It is resolved by the desktop, never accepted as an external file path.
type Item struct {
	ID       string `json:"id"`
	Kind     Kind   `json:"kind"`
	Name     string `json:"name,omitempty"`
	Text     string `json:"text,omitempty"`
	Path     string `json:"path,omitempty"`
	Asset    string `json:"asset,omitempty"`
	Language string `json:"language,omitempty"`
	Origin   Origin `json:"origin,omitzero"`
	Pinned   bool   `json:"pinned,omitempty"`
	// Prompts keep snapshots of their sources. Ordinary notes can keep
	// local file references. Neither may contain nested materials.
	Materials *Collection `json:"materials,omitempty"`
}

const (
	MaxItems         = 240
	MaxBatch         = 32
	MaxMetadataBytes = 4 << 20
	MaxPrompt        = 32 << 10
	MaxName          = 512
	MaxHistory       = 12
	Placeholder      = "{{内容}}"
)

var (
	ErrText    = errors.New("内容为空或包含无效字符")
	ErrPath    = errors.New("文件路径无效")
	ErrName    = errors.New("名称不能为空或超过 512 字节")
	ErrItem    = errors.New("暂存项格式无效")
	ErrBatch   = errors.New("一次最多处理 32 项")
	ErrFull    = errors.New("暂存板已满，请先移除一些内容")
	ErrMissing = errors.New("暂存项已移除")
	ErrPrompt  = errors.New("提示词最多 32 KB，只能使用一个 {{内容}} 占位符")
)

func (v Item) IsFile() bool      { return v.Kind == File || v.Kind == Folder || v.Kind == Image }
func (v Item) IsReference() bool { return v.IsFile() || v.Kind == Session }
func (v Item) Saved() bool       { return v.Pinned || v.Kind == Prompt }

// Sources is a read-only view, like Book.Items. Use WithSources to edit.
func (v Item) Sources() Collection {
	if v.Materials == nil {
		return nil
	}
	return *v.Materials
}

func (v Item) WithSources(items Collection) Item {
	v.Materials = nil
	if len(items) > 0 {
		snapshot := slices.Clone(items)
		for i := range snapshot {
			snapshot[i].Pinned = true
		}
		v.Materials = &snapshot
	}
	return v
}

func (v Item) Title() string {
	if v.Name != "" {
		return v.Name
	}
	if v.Path != "" {
		return filepath.Base(v.Path)
	}
	return Preview(v.Text, 80)
}

func Preview(s string, limit int) string {
	if limit < 1 {
		return ""
	}
	s = strings.TrimSpace(s)
	var b strings.Builder
	space := false
	n := 0
	for _, r := range s {
		if n == limit {
			b.WriteRune('…')
			break
		}
		switch r {
		case '\n', '\t', '\r', ' ':
			space = n > 0
		default:
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteRune(r)
			n++
		}
	}
	return b.String()
}

func (v Item) Matches(query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	for _, s := range []string{v.Name, v.Path, v.Origin.Conversation, v.Language, string(v.Kind), v.Text} {
		if containsShelfText(s, query) {
			return true
		}
	}
	for _, part := range v.Sources() {
		if part.Matches(query) {
			return true
		}
	}
	return false
}

// Search the full item, including matches across a window boundary. Folding
// one window at a time avoids allocating a second copy of a large note.
func containsShelfText(s, query string) bool {
	if strings.Contains(s, query) {
		return true
	}
	overlap := utf8.UTFMax * utf8.RuneCountInString(query)
	step := max(32<<10, overlap)
	for len(s) > step+overlap {
		end := step + overlap
		for end > step && !utf8.RuneStart(s[end]) {
			end--
		}
		if strings.Contains(strings.ToLower(s[:end]), query) {
			return true
		}
		start := step
		for start > step-utf8.UTFMax && !utf8.RuneStart(s[start]) {
			start--
		}
		s = s[start:]
	}
	return strings.Contains(strings.ToLower(s), query)
}

func Plain(text string) Item {
	kind := Text
	trimmed := strings.TrimSpace(text)
	if len(trimmed) >= 7 && strings.EqualFold(trimmed[:4], "http") && !strings.ContainsAny(trimmed, " \r\n\t") {
		if u, err := url.Parse(trimmed); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
			kind = Link
		}
	}
	return Item{Kind: kind, Text: text}
}

func cleanString(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// Old captures are stored as id.ext. New captures have an opaque directory
// and exactly one safe leaf, so a native file drop keeps its original name.
func ValidAsset(s string) bool {
	base, leaf, named := strings.Cut(s, "/")
	if named {
		if len(leaf) == 0 || len(leaf) > 255 || !cleanString(leaf) || !filepath.IsLocal(leaf) ||
			strings.Trim(leaf, ". ") != leaf || strings.ContainsAny(leaf, "/\\:\"<>|?*") ||
			strings.IndexFunc(leaf, func(r rune) bool { return r < 0x20 }) >= 0 {
			return false
		}
	} else {
		var ext string
		base, ext, _ = strings.Cut(s, ".")
		if len(ext) < 1 || len(ext) > 12 {
			return false
		}
		for _, r := range ext {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
				return false
			}
		}
	}
	if len(base) != 32 {
		return false
	}
	for _, r := range base {
		if !(r >= 'a' && r <= 'f' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func (v Item) validate() error {
	if v.ID == "" || len(v.ID) > 80 || !cleanString(v.ID) || strings.ContainsAny(v.ID, "\n\r/\\") {
		return ErrItem
	}
	if !cleanString(v.Text) || !cleanString(v.Name) || !cleanString(v.Language) {
		return ErrText
	}
	if len(v.Name) > MaxName || strings.ContainsAny(v.Name, "\r\n") {
		return ErrName
	}
	if len(v.Language) > 128 || strings.ContainsAny(v.Language, "\r\n") {
		return ErrItem
	}
	o := v.Origin
	for _, s := range []string{o.Project, o.Session, o.Conversation, o.Message, o.Job, o.Role} {
		if len(s) > 32768 || !cleanString(s) {
			return ErrItem
		}
	}
	if o.Job != "" && (v.Kind != Text || o.Role != "tool" || o.Session == "" || o.Project == "" || o.Message != "" || strings.ContainsAny(o.Job, "\r\n")) {
		return ErrItem
	}
	if v.Materials != nil {
		note := v.Kind == Text && o.Job == ""
		if (!note && v.Kind != Prompt) || len(v.Sources()) == 0 {
			return ErrItem
		}
		limit := MaxBatch
		if note {
			limit-- // The note's own text also becomes one source.
		}
		if len(v.Sources()) > limit {
			return ErrBatch
		}
		seen := make(map[string]bool, len(v.Sources()))
		for _, part := range v.Sources() {
			if part.Materials != nil || part.Kind == Prompt || !part.Pinned || seen[part.ID] {
				return ErrItem
			}
			if note {
				if part.ID == v.ID || (part.Kind != File && part.Kind != Image) || part.Asset != "" {
					return ErrItem
				}
				// The regular file validator checks absolute paths. Notes
				// additionally exclude network shares, devices and streams.
				volume := filepath.VolumeName(part.Path)
				if (volume != "" && (len(volume) != 2 || volume[1] != ':')) || strings.Contains(part.Path[len(volume):], ":") {
					return ErrPath
				}
			}
			if err := part.validate(); err != nil {
				return err
			}
			seen[part.ID] = true
		}
	}
	if v.IsFile() {
		if v.Text != "" {
			return ErrItem
		}
		if v.Asset != "" {
			if !ValidAsset(v.Asset) || v.Path != "" || v.Kind == Folder || v.Name == "" {
				return ErrPath
			}
		} else if !filepath.IsAbs(v.Path) || !cleanString(v.Path) || strings.ContainsAny(v.Path, "\r\n") || len(v.Path) > 32768 {
			return ErrPath
		}
		return nil
	}
	if v.Path != "" || v.Asset != "" {
		return ErrItem
	}
	if strings.TrimSpace(v.Text) == "" {
		return ErrText
	}
	switch v.Kind {
	case Prompt:
		if strings.TrimSpace(v.Name) == "" {
			return ErrName
		}
		if len(v.Text) > MaxPrompt || strings.Count(v.Text, Placeholder) > 1 {
			return ErrPrompt
		}
	case Session:
		if o.Session == "" || o.Project == "" || o.Message != "" || o.Turn != 0 || o.Role != "" ||
			strings.ContainsAny(o.Session+o.Project+v.Text, "\r\n") || v.Text != o.Conversation || len(v.Text) > MaxName {
			return ErrItem
		}
	case Text, Code, Message, Link:
	default:
		return ErrItem
	}
	return nil
}

type Collection []Item

func notePathKey(path string) string {
	path = filepath.Clean(path)
	if filepath.VolumeName(path) != "" {
		return strings.ToLower(path)
	}
	return path
}

// ExpandNotes makes note bodies and their local attachments peers for
// composition or inclusion in a prompt. Keep the first occurrence of each
// attached path, including files selected separately. The result is read-only
// and may exceed MaxBatch when multiple notes are combined.
func (items Collection) ExpandNotes() Collection {
	var attached map[string]bool
	for _, v := range items {
		if v.Kind == Text && len(v.Sources()) != 0 {
			if attached == nil {
				attached = make(map[string]bool)
			}
			for _, part := range v.Sources() {
				attached[notePathKey(part.Path)] = false
			}
		}
	}
	if attached == nil {
		return items
	}
	out := make(Collection, 0, len(items)+len(attached))
	add := func(v Item) {
		if (v.Kind == File || v.Kind == Image) && v.Path != "" {
			key := notePathKey(v.Path)
			if seen, ok := attached[key]; ok {
				if seen {
					return
				}
				attached[key] = true
			}
		}
		out = append(out, v)
	}
	for _, v := range items {
		if v.Kind != Text || len(v.Sources()) == 0 {
			add(v)
			continue
		}
		out = append(out, v.WithSources(nil))
		for _, part := range v.Sources() {
			add(part)
		}
	}
	return out
}

func (items Collection) Get(id string) (Item, bool) {
	for _, v := range items {
		if v.ID == id {
			return v, true
		}
	}
	return Item{}, false
}

// Pick keeps selection order (important when comparing two versions).
func (items Collection) Pick(ids []string) (Collection, error) {
	if len(ids) > MaxBatch {
		return nil, ErrBatch
	}
	var out Collection
	for _, id := range ids {
		v, ok := items.Get(id)
		if !ok {
			return nil, ErrMissing
		}
		out = append(out, v)
	}
	return out, nil
}

func (v Item) metadataSize() int {
	o := v.Origin
	return len(v.Name) + len(v.Path) + len(v.Language) + len(o.Project) + len(o.Session) + len(o.Conversation) + len(o.Message) + len(o.Job) + len(o.Role)
}

func (items Collection) Validate() error {
	if len(items) > MaxItems {
		return ErrFull
	}
	seen := make(map[string]bool, len(items))
	size := 0
	for _, v := range items {
		if err := v.validate(); err != nil {
			return err
		}
		if seen[v.ID] {
			return ErrItem
		}
		seen[v.ID] = true
		size += v.metadataSize()
		for _, part := range v.Sources() {
			size += part.metadataSize()
		}
		if size > MaxMetadataBytes {
			return ErrFull
		}
	}
	return nil
}

func sameMaterial(a, b Item) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == Session {
		return a.Origin.Project == b.Origin.Project && a.Origin.Session == b.Origin.Session
	}
	if a.IsFile() {
		if a.Asset != "" || b.Asset != "" {
			return a.Asset != "" && a.Asset == b.Asset
		}
		return a.Path == b.Path && a.Origin == b.Origin
	}
	if a.Text != b.Text || a.Origin != b.Origin || a.Language != b.Language {
		return false
	}
	switch a.Kind {
	case Prompt:
		return a.Name == b.Name && slices.Equal(a.Sources(), b.Sources())
	case Text:
		return slices.EqualFunc(a.Sources(), b.Sources(), func(x, y Item) bool {
			return x.Kind == y.Kind && x.Origin == y.Origin && notePathKey(x.Path) == notePathKey(y.Path)
		})
	}
	return true
}

// Add returns a new collection. Reject the whole transfer when any item
// fails. Duplicates move to the front without losing names or pins.
func (items Collection) Add(batch Collection) (Collection, []string, error) {
	if len(batch) == 0 {
		return nil, nil, ErrText
	}
	if len(batch) > MaxBatch {
		return nil, nil, ErrBatch
	}
	rest := slices.Clone(items)
	var added Collection
	var ids []string
	for _, v := range batch {
		v.ID = rand.Text()
		v.Name = strings.TrimSpace(v.Name)
		if err := v.validate(); err != nil {
			return nil, nil, err
		}
		if v.Path != "" {
			v.Path = filepath.Clean(v.Path)
		}
		if slices.ContainsFunc(added, func(a Item) bool { return sameMaterial(a, v) }) {
			continue
		}
		if idx := slices.IndexFunc(rest, func(a Item) bool { return sameMaterial(a, v) }); idx >= 0 {
			if v.Kind == Session {
				// Refresh a renamed conversation without losing its pin or selection.
				v.ID, v.Pinned = rest[idx].ID, rest[idx].Pinned
			} else {
				v = rest[idx]
			}
			rest = slices.Delete(rest, idx, idx+1)
		}
		added = append(added, v)
		ids = append(ids, v.ID)
	}
	out := append(added, rest...)
	if err := out.Validate(); err != nil {
		return nil, nil, err
	}
	return out, ids, nil
}

func (items Collection) Replace(v Item) (Collection, error) {
	idx := slices.IndexFunc(items, func(a Item) bool { return a.ID == v.ID })
	if idx < 0 {
		return nil, ErrMissing
	}
	out := slices.Clone(items)
	out[idx] = v
	if err := out.Validate(); err != nil {
		return nil, err
	}
	return out, nil
}

func (items Collection) Remove(ids []string) Collection {
	return slices.DeleteFunc(slices.Clone(items), func(v Item) bool { return slices.Contains(ids, v.ID) })
}

func (items Collection) Saved(keepAll bool) Collection {
	return slices.DeleteFunc(slices.Clone(items), func(v Item) bool { return !keepAll && !v.Saved() })
}
