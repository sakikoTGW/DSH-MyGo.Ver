package sessiontext

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
)

func (s *Snapshot) header(row []byte) error {
	var h struct {
		Type    string `json:"type"`
		Version int    `json:"version"`
		ID      string `json:"id"`
		CWD     string `json:"cwd"`
		Origin  string `json:"origin"`
	}
	if json.Unmarshal(row, &h) != nil || h.Type != "session" || h.Version != 4 || strings.TrimSpace(h.ID) == "" {
		return errors.New("invalid or unsupported session header")
	}
	switch h.Origin {
	case "", "rewind", "subagent", "side":
	default:
		return errors.New("unsupported session origin")
	}
	s.ID, s.CWD, s.Origin = h.ID, h.CWD, h.Origin
	return nil
}

type event struct {
	Type      string         `json:"type"`
	Seq       *int           `json:"seq"`
	Time      *int64         `json:"time"`
	SurfaceOp jsontext.Value `json:"surfaceOp"`
	Data      payload        `json:"data"`
}

type payload struct {
	eventType *string
	seen      bool
	deferred  span
	msg       content
}

type content struct {
	Role   string `json:"role"`
	Source struct {
		Kind string `json:"kind"`
	} `json:"source"`
	Content span `json:"content"`
}

// Record offsets instead of copying a field before knowing its role or type.
// Offsets are relative to the slice passed to the enclosing JSON decoder.
type span struct{ start, end int64 }

func (s *span) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	raw, err := d.ReadValue()
	s.end = d.InputOffset()
	s.start = s.end - int64(len(raw))
	return err
}

func (s span) value(doc []byte) jsontext.Value { return doc[s.start:s.end] }

func (s span) writeString(out *[]byte, doc []byte) error {
	raw := s.value(doc)
	if raw.Kind() != '"' {
		return errEvent
	}
	n := len(*out)
	buf := *out
	if n > 0 {
		buf = append(buf, '\n')
	}
	start := len(buf)
	buf, err := jsontext.AppendUnquote(buf, raw)
	if err != nil {
		return errEvent
	}
	part := bytes.TrimSpace(buf[start:])
	if len(part) == 0 {
		*out = buf[:n]
	} else {
		*out = buf[:start+copy(buf[start:], part)]
	}
	return nil
}

// Borrow the row only until the next Scan. Only the final, trimmed strings
// escape. Reuse the two work buffers even for multi-part tool arguments.
type blockReader struct {
	envelope      event
	src           bytes.Buffer
	dec           *jsontext.Decoder
	text, actions []byte
}

// Only decode direct text blocks and the model's explicit tool calls. Neither
// nested tool results nor reasoning, images or stream payloads are searched.
func (b *blockReader) read(raw jsontext.Value, assistant bool) (string, string, error) {
	if raw.Kind() != '[' {
		return "", "", errEvent
	}
	b.src = *bytes.NewBuffer(raw)
	if b.dec == nil {
		b.dec = jsontext.NewDecoder(&b.src)
	} else {
		b.dec.Reset(&b.src)
	}
	d := b.dec
	if _, err := d.ReadToken(); err != nil {
		return "", "", errEvent
	}
	b.text, b.actions = b.text[:0], b.actions[:0]
	for d.PeekKind() != ']' {
		var block struct {
			Type string `json:"type"`
			Text span   `json:"text"`
			Name span   `json:"name"`
			Args span   `json:"arguments"`
		}
		if err := json.UnmarshalDecode(d, &block); err != nil {
			return "", "", errEvent
		}
		switch block.Type {
		case "text":
			if block.Text.writeString(&b.text, raw) != nil {
				return "", "", errEvent
			}
		case "tool-call":
			if assistant && (block.Name.writeString(&b.actions, raw) != nil ||
				(block.Args.end != 0 && block.Args.writeString(&b.actions, raw) != nil)) {
				return "", "", errEvent
			}
		}
	}
	return string(b.text), string(b.actions), nil
}

// ReadValue validates the opaque data in place. Avoid materializing tool
// results, attachments, system prompts and the assistant's provider stream.
func (p *payload) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	p.seen = true
	switch *p.eventType {
	case "user/message":
		return json.UnmarshalDecode(d, &p.msg)
	case "assistant/message":
		var data struct {
			Message content `json:"message"`
			Stream  span    `json:"stream"`
		}
		err := json.UnmarshalDecode(d, &data)
		p.msg = data.Message
		return err
	case "":
		// Noncanonical key order: the type comes after the data.
		return p.deferred.UnmarshalJSONFrom(d)
	default:
		_, err := d.ReadValue()
		return err
	}
}

var errEvent = errors.New("bad event envelope or payload")

func (s *Snapshot) apply(row []byte, blocks *blockReader) (int, error) {
	e := &blocks.envelope
	*e = event{}
	e.Data.eventType = &e.Type
	if json.Unmarshal(row, e) != nil || e.Seq == nil || *e.Seq != s.NextSeq || e.Time == nil ||
		e.Type == "" || e.Type == "session" || !e.Data.seen {
		return 0, errEvent
	}
	switch e.Type {
	case "assistant/message", "user/message", "system/message", "developer/message", "tool/result":
		if string(e.SurfaceOp) != `"append"` {
			return s.replace(e.SurfaceOp)
		}
		s.Surface = append(s.Surface, s.NextSeq)
	default:
		return 0, nil
	}
	if e.Type != "user/message" && e.Type != "assistant/message" {
		return 0, nil
	}
	if e.Data.deferred.end > 0 {
		row = e.Data.deferred.value(row)
		if json.Unmarshal(row, &e.Data) != nil {
			return 0, errEvent
		}
	}
	m := e.Data.msg
	if m.Role+"/message" != e.Type || m.Source.Kind == "" || m.Content.end == 0 {
		return 0, errEvent
	}
	if (e.Type == "user/message" && m.Source.Kind != "user") ||
		(e.Type == "assistant/message" && m.Source.Kind != "model") {
		return 0, nil
	}
	text, actions, err := blocks.read(m.Content.value(row), e.Type == "assistant/message")
	if err != nil {
		return 0, err
	}
	if text != "" {
		s.Messages = append(s.Messages, Message{Seq: s.NextSeq, Time: *e.Time, Type: e.Type, Text: text})
	}
	if actions != "" {
		s.Actions = append(s.Actions, Message{Seq: s.NextSeq, Time: *e.Time, Type: e.Type, Text: actions})
	}
	return len(text) + len(actions), nil
}

// Compaction replaces an inclusive range in current surface order. Endpoints
// may be earlier replacements, so sequence-number comparisons are insufficient.
// Keep the human transcript intact but retire the shadowed model tool calls.
func (s *Snapshot) replace(raw jsontext.Value) (int, error) {
	var op struct {
		Op    string `json:"op"`
		Start *int   `json:"startSeq"`
		End   *int   `json:"endSeq"`
	}
	if json.Unmarshal(raw, &op) != nil || op.Op != "replace" || op.Start == nil || op.End == nil {
		return 0, errEvent
	}
	start, end := slices.Index(s.Surface, *op.Start), slices.Index(s.Surface, *op.End)
	if start < 0 || end < start {
		return 0, errEvent
	}
	// A single-node rewrite is common for tool results. Look up just that
	// event in the append-ordered actions without walking the full history.
	if start == end {
		s.Surface[start] = s.NextSeq
		i, found := slices.BinarySearchFunc(s.Actions, *op.Start, func(a Message, seq int) int {
			return a.Seq - seq
		})
		if !found {
			return 0, nil
		}
		size := len(s.Actions[i].Text)
		s.Actions = slices.Delete(s.Actions, i, i+1)
		return -size, nil
	}
	shadowed := make(map[int]bool, end-start+1)
	for _, seq := range s.Surface[start : end+1] {
		shadowed[seq] = true
	}
	delta := 0
	s.Actions = slices.DeleteFunc(s.Actions, func(m Message) bool {
		if !shadowed[m.Seq] {
			return false
		}
		delta -= len(m.Text)
		return true
	})
	s.Surface = slices.Replace(s.Surface, start, end+1, s.NextSeq)
	return delta, nil
}
