package shelf

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"slices"
)

// Snapshot contains only local preferences and explicitly saved items. No
// current selection, search or in-progress question survives an app restart.
type Snapshot struct {
	Version int        `json:"version"`
	KeepAll bool       `json:"keepAll,omitempty"`
	Topmost bool       `json:"topmost"`
	Hotkey  bool       `json:"hotkey,omitempty"`
	Items   Collection `json:"items"`
}

func Default() Snapshot { return Snapshot{Version: 1, Topmost: true} }

// StartupHotkey only probes our own bounded header. In Snapshot the
// preferences precede Items so startup never has to decode a library just
// to learn that the optional shortcut is off. A true hint must still be
// verified with Read before registering any shortcut.
func StartupHotkey(r io.Reader) bool {
	d := json.NewDecoder(io.LimitReader(r, 4096))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	for d.More() {
		key, err := d.Token()
		if err != nil || key == "items" {
			return false
		}
		if key == "hotkey" {
			var enabled bool
			return d.Decode(&enabled) == nil && enabled
		}
		var field json.RawMessage
		if d.Decode(&field) != nil {
			return false
		}
	}
	return false
}

var ErrStorage = errors.New("暂存板文件损坏或版本过高，已保留原文件")

func Read(r io.Reader) (Snapshot, error) {
	var s Snapshot
	// Stream one complete document. Escaped text can be much larger than
	// the original material, so validate the records, not the byte count.
	if err := jsonv2.UnmarshalRead(r, &s, jsonv2.RejectUnknownMembers(true)); err != nil || s.Version != 1 || s.Items.Validate() != nil {
		return Snapshot{}, ErrStorage
	}
	for _, v := range s.Items {
		if !s.KeepAll && !v.Saved() {
			return Snapshot{}, ErrStorage
		}
	}
	return s, nil
}

// Book lives on the UI thread. Mutations are copy-on-write. A failed write
// leaves selection, history, pinned objects and the previous snapshot intact.
type Book struct {
	Snapshot
	Write func([]byte) error
	undo  []Collection
	redo  []Collection
}

func (s Snapshot) permanent() Snapshot {
	s.Items = s.Items.Saved(s.KeepAll)
	return s
}

func (b *Book) commit(next Snapshot) error {
	if err := next.Items.Validate(); err != nil {
		return err
	}
	if next.Version != 1 {
		return ErrStorage
	}
	old, save := b.permanent(), next.permanent()
	if !slices.Equal(old.Items, save.Items) || old.KeepAll != save.KeepAll || old.Topmost != save.Topmost || old.Hotkey != save.Hotkey {
		if b.Write == nil {
			return ErrStorage
		}
		data, err := jsonv2.Marshal(save)
		if err != nil {
			return err
		}
		if err = b.Write(data); err != nil {
			return err
		}
	}
	b.Snapshot = next
	return nil
}

func (b *Book) Preferences(keepAll, topmost, hotkey bool) error {
	next := b.Snapshot
	next.KeepAll, next.Topmost, next.Hotkey = keepAll, topmost, hotkey
	return b.commit(next)
}

func (b *Book) Change(items Collection) error {
	if slices.Equal(b.Items, items) {
		return nil
	}
	before := b.Items
	next := b.Snapshot
	next.Items = slices.Clone(items)
	if err := b.commit(next); err != nil {
		return err
	}
	if len(b.undo) >= MaxHistory {
		b.undo = slices.Delete(b.undo, 0, 1)
	}
	b.undo = append(b.undo, before)
	b.redo = nil
	return nil
}

func (b *Book) CanUndo() bool { return len(b.undo) > 0 }
func (b *Book) CanRedo() bool { return len(b.redo) > 0 }
func (b *Book) Undo() error   { return b.step(&b.undo, &b.redo) }
func (b *Book) Redo() error   { return b.step(&b.redo, &b.undo) }

func (b *Book) step(from, to *[]Collection) error {
	n := len(*from)
	if n == 0 {
		return ErrMissing
	}
	before := b.Items
	next := b.Snapshot
	next.Items = (*from)[n-1]
	if err := b.commit(next); err != nil {
		return err
	}
	*to = append(*to, before)
	*from = slices.Delete(*from, n-1, n)
	return nil
}

// Assets returns only IDs held by the book, never paths borrowed from the
// user. While the app is open, undo and redo still own their attachments.
func (b *Book) Assets(closing bool) map[string]bool {
	out := map[string]bool{}
	collect := func(items Collection) {
		for _, v := range items {
			if v.Asset != "" {
				out[v.Asset] = true
			}
			for _, part := range v.Sources() {
				if part.Asset != "" {
					out[part.Asset] = true
				}
			}
		}
	}
	if closing {
		collect(b.permanent().Items)
	} else {
		collect(b.Items)
		for _, p := range b.undo {
			collect(p)
		}
		for _, p := range b.redo {
			collect(p)
		}
	}
	return out
}
