// Package imagestack presents a message's images as a small deck that opens
// into a horizontally scrollable strip. File actions and the full-size viewer
// remain the owning application's responsibility.
package imagestack

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// Item retains the original image; the card crops only its preview.
type Item struct {
	ID, Name      string
	Image         ui.ImageSource
	Width, Height float32
	Failed        bool
}

// Options connects the deck to the message's existing image/file actions.
type Options struct {
	Align    ui.Align
	English  bool
	OnOpen   func(int)
	OnRetry  func(int)
	Decorate func(*ui.Context, ui.Element, int)
}

type deckState struct {
	expanded    bool
	focusToggle bool
	scroll      ui.ScrollState
}

// View keeps the same keyed cards alive through both states. Their original
// order determines the strip order; at most three are visible in the deck.
func View(c *ui.Context, items []Item, opts Options) ui.Element {
	root := ui.Column(c).FillWidth().MinWidth(0).Gap(4).Role(ui.RoleGroup)
	if len(items) == 0 {
		return root
	}
	st := ui.Local(root, "deck", func() deckState { return deckState{} })
	label := fmt.Sprintf("%d 张图片", len(items))
	if opts.English {
		label = fmt.Sprintf("%d images", len(items))
	}
	root.Label(label)
	if st.expanded && root.Shortcut(0, ui.KeyEscape) {
		st.expanded, st.focusToggle = false, true
	}
	root.Children(func() {
		available := root.Bounds().W
		if available <= 0 {
			available = max(float32(160), c.Root().Bounds().W)
			c.Invalidate()
		}
		cardWidth := min(float32(240), max(float32(96), available-56))
		aspect := float32(4.0 / 3)
		if items[0].Width > 0 && items[0].Height > 0 {
			aspect = items[0].Width / items[0].Height
		} else if items[0].Image != nil {
			w, h := ui.ImageSize(items[0].Image)
			if h > 0 {
				aspect = w / h
			}
		}
		aspect = min(float32(1.6), max(float32(.8), aspect))
		cardHeight := min(float32(280), cardWidth/aspect)
		const inset, gap = float32(12), float32(16)
		stripWidth := max(available, float32(len(items))*(cardWidth+gap)-gap+inset*2)
		closedX := inset
		if opts.Align == ui.End {
			closedX = max(inset, available-cardWidth-44)
		}
		target := float32(0)
		if st.expanded {
			target = 1
		}
		duration := 320 * time.Millisecond
		if !st.expanded {
			duration = 240 * time.Millisecond
		}
		progress := root.AnimateTo("spread", target, ui.Animation{Duration: duration, Ease: ui.EaseOut})
		viewport := ui.ScrollHorizontal(c).Key("cards").FillWidth().Height(cardHeight+44).
			TrackScroll(&st.scroll).Scrollbars(st.expanded).ScrollbarAxes(st.expanded, false).
			Label(label)
		viewport.HandleInput(func(ev ui.InputEvent) bool {
			// Do not scroll an invisible strip. Ordinary vertical scrolling is
			// still left to the surrounding transcript.
			return !st.expanded && ev.Kind == ui.InputScroll && (ev.DX != 0 || ev.Mods&ui.Shift != 0)
		})
		viewport.Children(func() {
			ui.Box(c).Width(stripWidth).Height(cardHeight + 36).Shrink(0).Children(func() {
				for i := len(items) - 1; i >= 0; i-- {
					item := items[i]
					depth := float32(min(i, 2))
					// Keeping the scroller's offset while closed makes a deck close
					// back into the same place even after browsing its last image.
					x0 := closedX + depth*8 + st.scroll.X
					x1 := inset + float32(i)*(cardWidth+gap)
					x := x0 + (x1-x0)*progress
					y := inset + depth*5*(1-progress)
					angle := depth * 3.5 * (1 - progress)
					alpha := float32(1)
					if i >= 3 {
						alpha = progress
					}
					name := item.Name
					if name == "" {
						name = fmt.Sprintf("图片 %d", i+1)
						if opts.English {
							name = fmt.Sprintf("Image %d", i+1)
						}
					}
					buttonLabel := "查看图片 · " + name
					if opts.English {
						buttonLabel = "View image · " + name
					}
					if !st.expanded && i == 0 {
						buttonLabel = fmt.Sprintf("展开 %d 张图片", len(items))
						if opts.English {
							buttonLabel = fmt.Sprintf("Expand %d images", len(items))
						}
					}
					card := ui.ButtonBase(c).Key(item.ID).Absolute().Left(0).Top(0).
						Size(cardWidth, cardHeight).Padding(0).Radius(12).
						Translate(x, y).Rotate(angle).TransformOrigin(.5, .5).
						ZIndex(len(items) - i).Opacity(alpha).Label(buttonLabel).Tooltip(buttonLabel).
						Cursor(ui.CursorPointer).Disabled(!st.expanded && i != 0).DimDisabled(false)
					if alpha <= 0 {
						card.Hidden(true)
					}
					shadow := float32(.16)
					if c.Theme().Dark {
						shadow = .32
					}
					card.Background(c.Theme().SurfaceHover).Shadow(0, 3, 12, 0, ui.RGBA(0, 0, 0, shadow))
					if card.Hovered() || card.FocusVisible() {
						card.Border(1, c.Theme().Accent)
					}
					card.Children(func() {
						if item.Image != nil && !item.Failed {
							ui.Image(c, item.Image).Size(cardWidth, cardHeight).Fit(ui.Cover).Radius(12).Label(name)
						} else {
							copy := "加载中"
							if opts.English {
								copy = "Loading"
							}
							if item.Failed {
								copy = "加载失败，点击重试"
								if opts.English {
									copy = "Could not load. Click to retry"
								}
							}
							ui.Box(c).Fill().Center().Padding(16).Children(func() {
								ui.Text(c, copy).FontSize(13).TextColor(c.Theme().TextMuted)
							})
						}
					})
					if opts.Decorate != nil {
						opts.Decorate(c, card, i)
					}
					if card.Clicked() {
						if !st.expanded {
							st.expanded = true
						} else if item.Failed {
							if opts.OnRetry != nil {
								opts.OnRetry(i)
							}
						} else if item.Image != nil && opts.OnOpen != nil {
							opts.OnOpen(i)
						}
						c.Invalidate()
					}
				}
			})
		})
		ui.Row(c).FillWidth().Justify(opts.Align).Children(func() {
			copy := fmt.Sprintf("展开 %d 张", len(items))
			if opts.English {
				copy = fmt.Sprintf("Expand %d", len(items))
			}
			if st.expanded {
				copy = fmt.Sprintf("收起 %d 张", len(items))
				if opts.English {
					copy = fmt.Sprintf("Collapse %d", len(items))
				}
			}
			toggle := ui.Button(c, copy).Key("toggle").Height(36).Padding(4, 12).Radius(999).
				FontSize(13).Label(copy).Background(c.Theme().SurfaceHover).TextColor(c.Theme().TextMuted)
			if st.focusToggle {
				toggle.Focus()
				st.focusToggle = false
			}
			if toggle.Clicked() {
				st.expanded = !st.expanded
				c.Invalidate()
			}
		})
	})
	return root
}
