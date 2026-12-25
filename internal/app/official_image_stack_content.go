package app

import (
	"mime"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// assistantStackRow belongs only to the chat view. Its key keeps the first
// projected block stable while message.ID remains the final block's identity,
// which turnTailTurn compares with the unmodified transcript.
type assistantStackRow struct {
	key     string
	message transcriptMessage
}

// assistantStackContent joins adjacent image-only blocks from one durable
// assistant message. It never changes the transcript or its attachment slices.
func assistantStackContent(messages []transcriptMessage) []assistantStackRow {
	rows := make([]assistantStackRow, 0, len(messages))
	for i := 0; i < len(messages); {
		first := messages[i]
		end, count := i+1, len(first.Attachments)
		seq, eligible := assistantStackContentSeq(first)
		if eligible {
			for end < len(messages) {
				next := messages[end]
				nextSeq, ok := assistantStackContentSeq(next)
				if !ok || nextSeq != seq || next.MessageID != first.MessageID {
					break
				}
				count += len(next.Attachments)
				end++
			}
		}
		message := messages[end-1]
		if end > i+1 {
			message.Attachments = make([]attachmentRecord, 0, count)
			for _, member := range messages[i:end] {
				message.Attachments = append(message.Attachments, member.Attachments...)
			}
		}
		rows = append(rows, assistantStackRow{key: first.ID, message: message})
		i = end
	}
	return rows
}

func assistantStackContentSeq(message transcriptMessage) (int64, bool) {
	if message.Role != "assistant" || message.Kind != "text" || message.Text != "" ||
		message.Tool != nil || message.WorkflowRun != nil || message.Live ||
		message.MessageID == "" || len(message.Attachments) == 0 {
		return 0, false
	}
	for _, attachment := range message.Attachments {
		if !isImageAttachment(attachment) {
			return 0, false
		}
	}
	id, _, _ := strings.Cut(message.ID, ":")
	seq, err := strconv.ParseInt(id, 10, 64)
	return seq, err == nil && seq >= 0
}

type assistantStackMarkdownCache struct {
	input, output string
}

// assistantStackMarkdown removes only blank separators between adjacent,
// complete top-level image paragraphs. The rest of the document, including
// reference definitions, remains in the same Markdown view and source context.
// This is rendering text; callers keep the original transcript text for actions.
func assistantStackMarkdown(src string) string {
	if !strings.Contains(src, "![") {
		return src
	}
	document := parser.Parse(src)
	var result strings.Builder
	written, previousEnd := 0, -1
	for i := range document.Children(0) {
		block := document.Block(i)
		images, eligible := assistantStackParagraphImages(document, i)
		for _, image := range images {
			if _, local := assistantStackImagePath("", image.inline.Dest); !local {
				eligible = false
				break
			}
		}
		if !eligible {
			previousEnd = -1
			continue
		}
		if previousEnd >= 0 && previousEnd <= block.Start {
			gap := src[previousEnd:block.Start]
			if assistantStackBlank(gap) && strings.Count(gap, "\n") > 1 {
				result.WriteString(src[written:previousEnd])
				if strings.Contains(gap, "\r\n") {
					result.WriteString("\r\n")
				} else {
					result.WriteByte('\n')
				}
				written = block.Start
			}
		}
		previousEnd = block.End
	}
	if written == 0 {
		return src
	}
	result.WriteString(src[written:])
	return result.String()
}

type assistantStackMarkdownImage struct {
	inline parser.Inline
	name   string
}

// assistantStackParagraphImages follows Markdown's image-only paragraph rule,
// but declines destinations still being streamed. Its raw-source check also
// prevents reference definitions omitted by the AST from being folded away.
func assistantStackParagraphImages(document *parser.Document, i int) ([]assistantStackMarkdownImage, bool) {
	if document == nil || i <= 0 || i >= document.Len() || document.Block(i).Kind != parser.Paragraph {
		return nil, false
	}
	inlines := document.Inlines(i)
	var images []assistantStackMarkdownImage
	for k := 0; k < len(inlines); {
		node := inlines[k]
		if node.Next <= k || node.Next > len(inlines) {
			return nil, false
		}
		switch node.Kind {
		case parser.Image:
			if node.Pending || node.Dest == "" {
				return nil, false
			}
			images = append(images, assistantStackMarkdownImage{inline: node, name: parser.PlainText(inlines[k+1 : node.Next])})
		case parser.Text:
			if strings.TrimSpace(node.Text) != "" {
				return nil, false
			}
		case parser.SoftBreak, parser.LineBreak:
		default:
			return nil, false
		}
		k = node.Next
	}
	if len(images) == 0 {
		return nil, false
	}
	block, src := document.Block(i), document.Source()
	position := block.Start
	for _, image := range images {
		node := image.inline
		if node.Start < position || node.End < node.Start || node.End > block.End ||
			!assistantStackBlank(src[position:node.Start]) {
			return nil, false
		}
		position = node.End
	}
	if block.End > len(src) || !assistantStackBlank(src[position:block.End]) {
		return nil, false
	}
	return images, true
}

func assistantStackBlank(text string) bool {
	for _, character := range text {
		switch character {
		case ' ', '\t', '\r', '\n':
		default:
			return false
		}
	}
	return true
}

// assistantImageStackBlock is an application-owned Markdown block renderer.
// Returning false leaves the whole paragraph to Markdown's normal renderer.
func (a *desktop) assistantImageStackBlock(c *ui.Context, document *parser.Document, i int) bool {
	images, ok := assistantStackParagraphImages(document, i)
	if !ok || len(images) < 2 {
		return false
	}
	attachments := make([]attachmentRecord, 0, len(images))
	for _, image := range images {
		path, local := assistantStackImagePath(a.project.Path, image.inline.Dest)
		if !local {
			return false
		}
		mediaType := mime.TypeByExtension(strings.ToLower(filepath.Ext(path)))
		if !strings.HasPrefix(mediaType, "image/") {
			// Markdown supplies the image semantics even for extensionless files;
			// the shared decoder still validates the actual bytes.
			mediaType = "image/unknown"
		}
		name := image.name
		if name == "" {
			name = filepath.Base(path)
		}
		attachments = append(attachments, attachmentRecord{Type: "image", Name: name, MediaType: mediaType, Path: path})
	}
	a.imageGalleryView(c, attachments, ui.Start)
	return true
}

func assistantStackImagePath(project, destination string) (string, bool) {
	if destination == "" || strings.IndexByte(destination, 0) >= 0 {
		return "", false
	}
	path := destination
	if !filepath.IsAbs(path) {
		parsed, err := url.Parse(destination)
		if err != nil || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", false
		}
		switch strings.ToLower(parsed.Scheme) {
		case "":
			path = parsed.Path
		case "file":
			path = parsed.Path
			if parsed.Opaque != "" {
				path, err = url.PathUnescape(parsed.Opaque)
				if err != nil {
					return "", false
				}
			}
			if parsed.Host != "" && !strings.EqualFold(parsed.Host, "localhost") {
				if len(parsed.Host) == 2 && parsed.Host[1] == ':' {
					path = parsed.Host + path
				} else {
					path = "//" + parsed.Host + path
				}
			}
			if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
				path = path[1:]
			}
		default:
			return "", false
		}
	}
	if path == "" || strings.IndexByte(path, 0) >= 0 {
		return "", false
	}
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(project, path)
	}
	return filepath.Clean(path), true
}
