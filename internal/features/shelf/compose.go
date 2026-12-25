package shelf

import (
	"errors"
	"fmt"
	"strings"

	"dsh-mygo/internal/features/conversation/secretmask"
)

// Part keeps a reference typed until the desktop turns it into an actual
// composer chip. The user can inspect and edit the entire draft before sending.
type Part struct {
	Text string
	Ref  *Item
}

type Request struct {
	Items       Collection
	Instruction string
	Quote       bool
	English     bool
}

var ErrSelect = errors.New("先选取或拖入一项内容")

// A title is metadata, not the text the user chose to share. Mask it
// before truncating to avoid splitting an otherwise recognizable secret.
func SourceTitle(raw string) string {
	return Preview(secretmask.Mask(raw), 120)
}

func (o Origin) Label(english bool) string {
	role := ""
	switch o.Role {
	case "user":
		role = "我"
		if english {
			role = "Me"
		}
	case "assistant":
		role = "助手"
		if english {
			role = "Assistant"
		}
	case "tool":
		role = "工具"
		if english {
			role = "Tool"
		}
	}
	var bits []string
	if title := Preview(secretmask.Mask(o.Conversation), 60); title != "" {
		bits = append(bits, title)
	}
	if o.Turn > 0 {
		label := "第 %d 轮"
		if english {
			label = "Turn %d"
		}
		bits = append(bits, fmt.Sprintf(label, o.Turn))
	}
	if role != "" {
		bits = append(bits, role)
	}
	return strings.Join(bits, " · ")
}

func codeBlock(v Item) string {
	// Select a delimiter longer than any run in the source, including a
	// quoted Markdown example that contains its own triple-backtick fence.
	width, run := 3, 0
	for _, r := range v.Text {
		if r == 96 {
			run++
			width = max(width, run+1)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat(string(rune(96)), width)
	lang := strings.ReplaceAll(v.Language, string(rune(96)), "")
	return fence + lang + "\n" + strings.TrimSuffix(v.Text, "\n") + "\n" + fence
}

// Compose substitutes the prompt's one optional slot exactly once. Material
// containing the literal placeholder is data, not another template.
func Compose(r Request) ([]Part, error) {
	if len(r.Items) > MaxBatch {
		return nil, ErrBatch
	}
	prompt := strings.TrimSpace(r.Instruction)
	if len(prompt) > MaxPrompt || strings.Count(prompt, Placeholder) > 1 || !cleanString(prompt) {
		return nil, ErrPrompt
	}
	prefix, suffix, slot := strings.Cut(prompt, Placeholder)
	if len(r.Items) == 0 && (slot || prompt == "") {
		return nil, ErrSelect
	}
	if len(r.Items) > 0 && !slot && prefix != "" {
		prefix += "\n\n"
	}
	var parts []Part
	var pending strings.Builder
	flush := func() {
		if pending.Len() > 0 {
			parts = append(parts, Part{Text: pending.String()})
			pending.Reset()
		}
	}
	pending.WriteString(prefix)
	for i, v := range r.Items {
		if !v.IsFile() && strings.TrimSpace(v.Text) == "" {
			return nil, ErrText
		}
		if i > 0 {
			pending.WriteString("\n\n")
		}
		if r.Quote {
			origin := v.Origin.Label(r.English)
			if v.Kind == Session {
				origin = "" // the native reference already displays the title
			}
			what := "材料"
			if r.English {
				what = "Source"
			}
			if len(r.Items) > 1 {
				what += fmt.Sprintf(" %d", i+1)
			}
			if origin != "" {
				what += " · " + origin
			}
			pending.WriteString("【" + what + "】\n")
		}
		if v.IsReference() {
			flush()
			parts = append(parts, Part{Ref: &v})
		} else {
			text := v.Text
			if v.Kind == Code {
				text = codeBlock(v)
			}
			if r.Quote {
				text = "> " + strings.ReplaceAll(text, "\n", "\n> ")
			}
			pending.WriteString(text)
		}
	}
	pending.WriteString(suffix)
	flush()
	return parts, nil
}
