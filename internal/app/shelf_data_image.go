package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"io"
	"mime"
	"net/url"
	"strings"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/html"
)

// Old releases stored dragged data URIs as text. Let the owner extract a
// new image without rewriting the original, its ID or its pin state.
func (s *shelfController) shelfImageCopyMenu(m *ui.Menu, v shelf.Item) {
	if v.Kind != shelf.Text || v.Origin.Job != "" {
		return
	}
	text := strings.TrimSpace(v.Text)
	if !shelfImageURI(text) && (!strings.HasPrefix(text, "<") || len(shelfDataImage([]byte(text))) == 0) {
		return
	}
	if m.Item(s.tr("提取图片副本", "Extract image copy")).Chosen() {
		s.take(shelfDrag{external: transfer.TextData(text), origin: v.Origin}, shelfIntent{favorite: v.Pinned})
	}
}

func shelfImageURI[T string | []byte](b T) bool {
	const prefix = "data:image/"
	return len(b) > len(prefix) && strings.EqualFold(string(b[:len(prefix)]), prefix)
}

// Accept either an entire data URI or a single embedded image. A mention
// of a URI inside prose, code, or a richer HTML selection stays text.
// Tokenizing a fragment never opens the source or any surrounding links.
func shelfDataImage(raw []byte) []byte {
	raw = bytes.TrimSpace(raw)
	if shelfImageURI(raw) {
		return raw
	}
	if len(raw) == 0 || raw[0] != '<' {
		return nil
	}
	z := html.NewTokenizer(bytes.NewReader(raw))
	var src []byte
	for {
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() == io.EOF {
				return src
			}
			return nil
		case html.TextToken:
			if len(bytes.TrimSpace(z.Text())) > 0 {
				return nil
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			tag, more := z.TagName()
			if string(tag) != "img" {
				continue
			}
			if src != nil {
				return nil
			}
			for more {
				key, value, next := z.TagAttr()
				more = next
				if string(key) == "src" {
					value = bytes.TrimSpace(value)
					if src != nil || !shelfImageURI(value) {
						return nil
					}
					src = bytes.Clone(value)
				}
			}
			if src == nil {
				return nil
			}
		}
	}
}

func (s *shelfController) captureShelfDataImage(ctx context.Context, uri []byte, origin shelf.Origin) (shelf.Collection, error) {
	head, data, ok := bytes.Cut(uri, []byte(","))
	if !ok || len(data) == 0 {
		return nil, errShelfImage
	}
	header := strings.TrimSpace(string(head[len("data:"):]))
	encoded := strings.HasSuffix(strings.ToLower(header), ";base64")
	if encoded {
		header = header[:len(header)-len(";base64")]
	}
	media, _, err := mime.ParseMediaType(header)
	if err != nil {
		return nil, errShelfImage
	}
	kind := strings.TrimPrefix(media, "image/")
	switch kind {
	case "jpg":
		kind = "jpeg"
	case "png", "jpeg", "gif", "webp":
	default:
		return nil, errShelfImage
	}
	if bytes.IndexByte(data, '%') >= 0 {
		// '+' in base64 is a literal byte, not a form-encoded space.
		decoded, err := url.PathUnescape(string(data))
		if err != nil {
			return nil, errShelfImage
		}
		data = []byte(decoded)
	}
	if encoded {
		if bytes.IndexAny(data, " \t\r\n\f") >= 0 {
			clean := make([]byte, 0, len(data))
			for _, c := range data {
				switch c {
				case ' ', '\t', '\r', '\n', '\f':
				default:
					clean = append(clean, c)
				}
			}
			data = clean
		}
		codec := base64.StdEncoding
		if !bytes.HasSuffix(data, []byte("=")) {
			codec = base64.RawStdEncoding
		}
		if len(data) > codec.EncodedLen(shelfObjectLimit) {
			return nil, errShelfObjectSize
		}
		dst := make([]byte, codec.DecodedLen(len(data)))
		n, err := codec.Decode(dst, data)
		if err != nil {
			return nil, errShelfImage
		}
		data = dst[:n]
	}
	return s.captureShelfImage(ctx, data, kind, origin)
}

// Keep the original encoded bytes, including transparency and metadata.
// Require a complete, supported image before creating a shelf object.
func (s *shelfController) captureShelfImage(ctx context.Context, raw []byte, kind string, origin shelf.Origin) (shelf.Collection, error) {
	if len(raw) > shelfObjectLimit {
		return nil, errShelfObjectSize
	}
	cfg, actual, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || actual != kind || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 16<<20 {
		return nil, errShelfImage
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil || img.Bounds().Dx() != cfg.Width || img.Bounds().Dy() != cfg.Height {
		return nil, errShelfImage
	}
	v, err := s.files.capture(ctx, bytes.NewReader(raw), "image."+kind, "image/"+kind, origin)
	if err != nil {
		return nil, err
	}
	return shelf.Collection{v}, nil
}
