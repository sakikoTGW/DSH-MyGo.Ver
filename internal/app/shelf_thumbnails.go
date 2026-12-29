package app

import (
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Decode only a visible image, never in parallel with another thumbnail.
// The list stores at most 24 small bitmaps. Full-size originals are never
// cached in the shelf or sent to the GPU for a 32 DIP thumbnail.
type shelfPicture struct {
	id     string
	bitmap *ui.Bitmap
}
type shelfPictures struct {
	rows      []shelfPicture
	preview   shelfPicture
	loading   bool
	visible   int
	loadingID string
	replaced  bool
}

func decodeShelfPicture(path string, edge int) *ui.Bitmap {
	// Reopening the shelf must not contact a network share to make a thumbnail.
	if path == "" || strings.HasPrefix(filepath.ToSlash(path), "//") || edge < 1 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > shelfObjectLimit {
		return nil
	}
	cfg, _, err := image.DecodeConfig(io.LimitReader(f, shelfObjectLimit))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 16<<20 {
		return nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	img, _, err := image.Decode(io.LimitReader(f, shelfObjectLimit))
	if err != nil || img.Bounds().Dx() != cfg.Width || img.Bounds().Dy() != cfg.Height {
		return nil
	}
	longest := max(cfg.Width, cfg.Height)
	if longest <= edge {
		return ui.NewBitmap(img)
	}
	w, h := max(1, cfg.Width*edge/longest), max(1, cfg.Height*edge/longest)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return ui.NewBitmap(dst)
}

func (p *shelfPictures) remember(pic shelfPicture, large bool) {
	if large {
		p.preview = pic
		return
	}
	if len(p.rows) == 24 {
		p.rows = p.rows[:copy(p.rows, p.rows[1:])]
	}
	p.rows = append(p.rows, pic)
}

// An explicit drop can refer to a freshly generated file at the same
// path. Discard just those cached images, including any pending decode.
func (p *shelfPictures) forget(ids []string) {
	p.rows = slices.DeleteFunc(p.rows, func(pic shelfPicture) bool { return slices.Contains(ids, pic.id) })
	if slices.Contains(ids, p.preview.id) {
		p.preview = shelfPicture{}
	}
	if p.loading && slices.Contains(ids, p.loadingID) {
		p.replaced = true
	}
}

func (s *shelfController) picture(item shelf.Item, large bool) *ui.Bitmap {
	if item.Kind != shelf.Image || item.ID == "" {
		return nil
	}
	p := &s.pictures
	edge := 80
	if large {
		if p.preview.id == item.ID {
			return p.preview.bitmap
		}
		edge = 960
	} else {
		// On very tall displays, avoid cycling the FIFO forever when a
		// frame can show more thumbnails than the cache can hold.
		p.visible++
		if p.visible > 24 {
			return nil
		}
		for _, v := range p.rows {
			if v.id == item.ID {
				return v.bitmap
			}
		}
	}
	if p.loading {
		return nil
	}
	path := s.files.path(item)
	w := s.window
	if w == nil {
		// The headless view has no native event queue.
		if s.app.window != nil {
			return nil
		}
		v := shelfPicture{item.ID, decodeShelfPicture(path, edge)}
		p.remember(v, large)
		return v.bitmap
	}
	p.loading, p.loadingID, p.replaced = true, item.ID, false
	go func() {
		bitmap := decodeShelfPicture(path, edge)
		w.Update(func() {
			if s.closed || s.window != w {
				return
			}
			p.loading, p.loadingID = false, ""
			if p.replaced {
				return
			}
			var v shelf.Item
			var ok bool
			if large {
				v, ok = s.currentPreview()
			} else {
				v, ok = s.book.Items.Get(item.ID)
				if !ok && s.entry != nil {
					// An attached image can outlive its original shelf row.
					v, ok = s.entry.Sources().Get(item.ID)
				}
			}
			if ok && v.ID == item.ID && v.Path == item.Path && v.Asset == item.Asset {
				p.remember(shelfPicture{item.ID, bitmap}, large)
			}
		})
	}()
	return nil
}
