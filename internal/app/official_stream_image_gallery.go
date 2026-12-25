package app

import (
	"fmt"

	"dsh-mygo/internal/ui/imagestack"
	"github.com/egoist/mygo/ui"
)

type attachmentImageVariant uint8

const (
	attachmentImageSingle attachmentImageVariant = iota
	attachmentImageTile
	attachmentImageThumbnail
)

// attachmentImageView shares the decoded original and lightbox with read_image
// and message attachments. A gallery tile crops centrally; an extreme single
// image keeps its top or left edge, as MessageImage.tsx:31-47 specifies.
func (a *desktop) attachmentImageView(c *ui.Context, att attachmentRecord, image ui.ImageSource, width, height float32, tile bool) {
	variant := attachmentImageSingle
	if tile {
		variant = attachmentImageTile
	}
	a.attachmentImageFrameView(c, att, image, width, height, variant)
}

// The thumbnail variant uses MessageImage's 48px contained list frame; the
// lightbox and original-file actions are shared with the chat gallery.
func (a *desktop) attachmentImageFrameView(c *ui.Context, att attachmentRecord, image ui.ImageSource, width, height float32, variant attachmentImageVariant) {
	root := ui.Column(c).AlignItems(ui.Start)
	state := ui.Local(root, "image-gallery", func() attachmentGalleryState { return attachmentGalleryState{} })
	root.Children(func() {
		name := firstNonempty(att.Name, officialStreamText(c, "图片", "Image"))
		label := officialStreamText(c, "查看图片 · ", "View image · ") + name
		radius := float32(20)
		thumbnail := variant == attachmentImageThumbnail
		if thumbnail {
			radius = 16
		}
		button := ui.ButtonBase(c).Padding(0).Radius(radius).Label(label).Tooltip(label).Cursor(ui.CursorPointer)
		fit := ui.Cover
		if thumbnail {
			fit = ui.Contain
			button.Size(48, 48).Shrink(0).Padding(2).Clip().Border(.5, officialBorderL2(c.Theme().Dark)).Background(c.Theme().SurfaceHover)
			width, height = 43, 43
		}
		button.Children(func() {
			imageRadius := radius
			if thumbnail {
				imageRadius = 0
			}
			picture := ui.Image(c, image).Size(width, height).Fit(fit).Radius(imageRadius).Label(name)
			if variant == attachmentImageSingle {
				naturalWidth, naturalHeight := ui.ImageSize(image)
				if naturalHeight > 0 && naturalWidth/naturalHeight < .25 {
					picture.ObjectPosition(.5, 0)
				} else if naturalHeight > 0 && naturalWidth/naturalHeight > 4 {
					picture.ObjectPosition(0, .5)
				}
			}
		})
		source := fileActionSource{Path: att.Path, MediaType: att.MediaType, ImageTarget: true, SessionID: a.sessionID, ProjectPath: a.project.Path}
		a.mountFileActionMenu(c, button, source)
		a.mountImageFileDrag(c, button, source)
		if button.Clicked() {
			state.open, state.original = true, false
		}
		a.attachmentImageLightbox(c, att, image, state)
	})
}

// attachmentImageLightbox is shared by individual images and an opened deck.
// Both retain the decoded original, original-file menu, drag and actual size.
func (a *desktop) attachmentImageLightbox(c *ui.Context, att attachmentRecord, image ui.ImageSource, state *attachmentGalleryState) {
	name := firstNonempty(att.Name, officialStreamText(c, "图片", "Image"))
	source := fileActionSource{Path: att.Path, MediaType: att.MediaType, ImageTarget: true, SessionID: a.sessionID, ProjectPath: a.project.Path}
	pageDialogBase(c, &state.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .72))
		bounds := c.Root().Bounds()
		maxWidth, maxHeight := max(float32(240), bounds.W*.92), max(float32(200), bounds.H*.9)
		panel.Column().Width(maxWidth).Height(maxHeight).MaxWidthPercent(96).MaxHeightPercent(94).
			Radius(16).Clip().Background(c.Theme().Background).Border(.5, c.Theme().Border).Label(officialStreamText(c, "图片预览", "Image preview"))
		ui.Row(c).FillWidth().MinHeight(48).Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			appText(c, name).FontSize(13).SingleLine().Grow(1).MinWidth(0)
			w, h := ui.ImageSize(image)
			appText(c, fmt.Sprintf("%dx%dpx", int(w), int(h))).FontSize(11).TextColor(c.Theme().TextMuted)
			label := officialStreamText(c, "原始尺寸", "Actual size")
			if state.original {
				label = officialStreamText(c, "适应窗口", "Fit to window")
			}
			if ui.Button(c, label).Height(28).FontSize(12).Clicked() {
				state.original = !state.original
			}
			if iconButton(c, "close-outline-regular", officialStreamText(c, "关闭图片预览", "Close image preview")).Clicked() {
				state.open = false
			}
		})
		horizontalRule(c)
		ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.ScrollHorizontal(c).FillWidth().Children(func() {
				w, h := attachmentGallerySize(image, maxWidth-32, maxHeight-72, state.original)
				preview := ui.Image(c, image).Size(w, h).Fit(ui.Contain).Label(att.Name).Margin(12, 16).Focusable()
				a.mountFileActionMenu(c, preview, source)
				a.mountImageFileDrag(c, preview, source)
			})
		})
	})
}

type attachmentGalleryState struct{ open, original bool }

type attachmentDeckGalleryState struct {
	index  int
	viewer attachmentGalleryState
}

// A message owns its deck and selected original independently of every other
// message, including decks which happen to contain the same file.
func (a *desktop) imageStackGalleryView(c *ui.Context, atts []attachmentRecord, align ui.Align) {
	root := ui.Column(c).FillWidth().MinWidth(0)
	state := ui.Local(root, "selected-original", func() attachmentDeckGalleryState { return attachmentDeckGalleryState{} })
	root.Children(func() {
		items := make([]imagestack.Item, len(atts))
		for i, att := range atts {
			a.requestImage(att.Path)
			items[i] = imagestack.Item{
				ID:   fmt.Sprintf("%d:%s", i, firstNonempty(att.ID, att.Path)),
				Name: att.Name, Image: a.images[att.Path],
				Width: float32(att.Width), Height: float32(att.Height), Failed: a.imageErrors[att.Path] != "",
			}
		}
		imagestack.View(c, items, imagestack.Options{
			Align: align, English: officialStreamText(c, "图片", "Image") == "Image",
			OnOpen:  func(index int) { state.index = index; state.viewer.open, state.viewer.original = true, false },
			OnRetry: func(index int) { delete(a.imageErrors, atts[index].Path); a.requestImage(atts[index].Path) },
			Decorate: func(c *ui.Context, card ui.Element, index int) {
				att := atts[index]
				source := fileActionSource{Path: att.Path, MediaType: att.MediaType, ImageTarget: true, SessionID: a.sessionID, ProjectPath: a.project.Path}
				a.mountFileActionMenu(c, card, source)
				a.mountImageFileDrag(c, card, source)
			},
		})
		if state.index >= 0 && state.index < len(atts) {
			att := atts[state.index]
			if image := a.images[att.Path]; image != nil {
				a.attachmentImageLightbox(c, att, image, &state.viewer)
			}
		}
	})
}

func attachmentGallerySize(image ui.ImageSource, availableWidth, availableHeight float32, original bool) (float32, float32) {
	width, height := ui.ImageSize(image)
	if !original && width > 0 && height > 0 {
		scale := min(float32(1), min(max(float32(1), availableWidth)/width, max(float32(1), availableHeight)/height))
		width, height = width*scale, height*scale
	}
	return width, height
}
