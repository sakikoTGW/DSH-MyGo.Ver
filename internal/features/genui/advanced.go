package genui

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/unicode/norm"
)

// advancedView owns the advanced/social vocabulary. Every drawing except visual
// is MyGo native. visual retains its HTML sandbox semantics through the host.
func advancedView(c *ui.Context, node Node, opts Options) (ui.Element, bool) {
	switch node.Type {
	case "svg":
		return advancedSVG(c, node, opts), true
	case "visual":
		box := ui.Column(c).FillWidth().Gap(12 * opts.scale())
		box.Children(func() {
			advancedTitle(c, node.String("title"), opts)
			html, isString := node.Any("html").(string)
			if !isString || advancedUTF16Length(html) > 12000 || strings.TrimFunc(html, advancedECMAScriptSpace) == "" {
				advancedError(c, "HTML 内容无效：请提供非空字符串，且长度不超过 12000 个 UTF-16 单元。", opts)
			} else if opts.HTML != nil {
				opts.HTML(c, node)
			} else {
				advancedError(c, "当前宿主未连接 HTML 沙箱；此原型没有被执行。", opts)
			}
		})
		return box, true
	case "mermaid":
		return advancedOfficialMermaid(c, node, opts), true
	case "diagram":
		return advancedDiagram(c, node, opts), true
	case "scene3d":
		return advancedScene(c, node, opts), true
	case "quiz":
		return advancedQuiz(c, node, opts), true
	case "entity-card":
		return advancedEntity(c, node, opts), true
	case "x-post":
		return advancedXPost(c, node, opts), true
	case "linkedin-post":
		return advancedLinkedIn(c, node, opts), true
	}
	return ui.Element{}, false
}

// String.prototype.trim uses ECMAScript WhiteSpace + LineTerminator, which
// includes BOM but excludes the Unicode NEXT LINE rune accepted by TrimSpace.
func advancedECMAScriptSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', '\u00a0', '\u1680', '\u2028', '\u2029', '\u202f', '\u205f', '\u3000', '\ufeff':
		return true
	}
	return r >= '\u2000' && r <= '\u200a'
}

func advancedTitle(c *ui.Context, title string, o Options) {
	if title != "" {
		ui.Text(c, title).FontSize(18 * o.scale()).FontWeight(600).TextColor(c.Theme().Text).LineHeight(1.3).Wrap()
	}
}
func advancedError(c *ui.Context, message string, o Options) ui.Element {
	return ui.Text(c, message).FontSize(12 * o.scale()).TextColor(c.Theme().Danger).Wrap()
}
func advancedPanel(c *ui.Context, o Options) ui.Element {
	return ui.Column(c).FillWidth().Gap(12 * o.scale())
}

// Viewer controls float above authored content; ordinary text needs no second
// card inside the GenUI surface.
func advancedToolbar(c *ui.Context, o Options) ui.Element {
	return basicsSurface(c, ui.Row(c), o).Absolute().Top(8 * o.scale()).Right(8 * o.scale()).
		Padding(4 * o.scale()).Gap(4 * o.scale()).AlignItems(ui.Center).BackdropBlur(14 * o.scale())
}
func advancedMenuLook(c *ui.Context, o Options) ui.PopoverMenuButtonOptions {
	return ui.PopoverMenuButtonOptions{
		At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd,
		Panel: func(panel ui.Element) {
			basicsSurface(c, panel, o).Padding(6 * o.scale()).BackdropBlur(16 * o.scale())
		},
		Item: func(item ui.Element) {
			item.MinHeight(34*o.scale()).Padding(8*o.scale(), 12*o.scale()).Radius(8 * o.scale()).FontSize(13 * o.scale())
		},
	}
}

type advancedNotice struct {
	Text  string
	Until time.Time
}

func (n *advancedNotice) show(c *ui.Context, text string) {
	n.Text, n.Until = text, c.Now().Add(1800*time.Millisecond)
	c.Invalidate()
}
func (n *advancedNotice) visible(c *ui.Context) string {
	if remaining := n.Until.Sub(c.Now()); remaining > 0 {
		c.After(remaining)
		return n.Text
	}
	return ""
}
func advancedCopyButton(c *ui.Context, owner ui.Element, key, label, text string, o Options) ui.Element {
	notice := ui.Local(owner, "copy:"+key, func() advancedNotice { return advancedNotice{} })
	caption := "复制"
	if copied := notice.visible(c); copied != "" {
		caption = copied
	}
	button := controlsButtonLook(c, caption, "ghost").Key(key).Label(label).Tooltip(label).
		Padding(6*o.scale(), 10*o.scale()).MinHeight(30 * o.scale()).Disabled(o.Disabled)
	button.OnClick(func() {
		c.WriteClipboard(text)
		notice.show(c, "已复制")
	})
	return button
}
func advancedNumber(n Node, k string, fallback float64) float64 {
	v, ok := n.Number(k)
	if !ok {
		return fallback
	}
	return v
}
func advancedObject(n Node, k string) Node { m, _ := n.Any(k).(map[string]any); return Node{Fields: m} }
func advancedColor(s string, fallback ui.Color) (out ui.Color) {
	out = fallback
	defer func() {
		if recover() != nil {
			out = fallback
		}
	}()
	if strings.HasPrefix(s, "#") {
		return ui.Hex(s)
	}
	switch strings.ToLower(s) {
	case "white":
		return ui.RGB(255, 255, 255)
	case "black":
		return ui.RGB(0, 0, 0)
	case "red":
		return ui.RGB(255, 0, 0)
	case "blue":
		return ui.RGB(0, 0, 255)
	case "green":
		return ui.RGB(0, 128, 0)
	case "orange":
		return ui.RGB(255, 165, 0)
	case "purple":
		return ui.RGB(128, 0, 128)
	case "transparent":
		return ui.Transparent
	}
	return
}

func advancedSVG(c *ui.Context, n Node, o Options) ui.Element {
	box := ui.Column(c).FillWidth().Gap(12 * o.scale())
	type parsed struct {
		code string
		svg  *ui.SVG
		err  error
	}
	memo := ui.Local(box, "svg", func() parsed { return parsed{} })
	if memo.code != n.String("code") {
		memo.code = n.String("code")
		if len(memo.code) > 256<<10 {
			memo.svg = nil
			memo.err = fmt.Errorf("SVG 超过 256 KiB 限额")
		} else {
			memo.svg, memo.err = ui.ParseSVG([]byte(memo.code))
		}
	}
	box.Children(func() {
		advancedTitle(c, n.String("title"), o)
		if memo.err != nil || memo.svg == nil {
			advancedError(c, fmt.Sprintf("SVG 无法解析：%v", memo.err), o)
			return
		}
		w, h := memo.svg.Size()
		if w <= 0 || h <= 0 {
			advancedError(c, "SVG 没有可绘制尺寸", o)
			return
		}
		height := float32(advancedNumber(n, "height", 240))
		height = max(40, min(1200, height)) * o.scale()
		ui.Image(c, memo.svg).FillWidth().Height(height).Fit(ui.Contain).Label(n.String("title"))
		if missing := memo.svg.Unsupported(); len(missing) > 0 {
			advancedError(c, "SVG 未绘制的语义："+strings.Join(missing, ", "), o)
		}
	})
	return box
}

type advancedQuizState struct {
	ID       string
	Selected int
}

func advancedQuiz(c *ui.Context, n Node, o Options) ui.Element {
	box := advancedPanel(c, o)
	st := ui.Local(box, "quiz", func() advancedQuizState { return advancedQuizState{ID: n.String("id"), Selected: -1} })
	if st.ID != n.String("id") {
		st.ID = n.String("id")
		st.Selected = -1
	}
	choices := n.Objects("options")
	if len(choices) > 12 {
		choices = choices[:12]
	}
	if st.Selected >= len(choices) {
		st.Selected = -1
	}
	box.Children(func() {
		advancedTitle(c, n.String("question"), o)
		if len(choices) == 0 {
			advancedError(c, "测验没有选项", o)
			return
		}
		correctCount := 0
		for _, option := range choices {
			if option.Bool("correct") {
				correctCount++
			}
		}
		if correctCount != 1 {
			advancedError(c, "测验必须恰有一个正确选项，当前无法评分。", o)
		}
		for i, option := range choices {
			color, fill, edge := c.Theme().Text, c.Theme().Surface, c.Theme().Border
			marked := st.Selected == i
			if st.Selected >= 0 {
				if option.Bool("correct") {
					color, fill, edge = c.Theme().Success, c.Theme().Success.Alpha(.07), c.Theme().Success.Alpha(.42)
					marked = true
				} else if marked {
					color, fill, edge = c.Theme().Danger, c.Theme().Danger.Alpha(.07), c.Theme().Danger.Alpha(.42)
				}
			}
			b := controlsButtonLook(c, "", "ghost").Label(option.String("label")).FillWidth().MinHeight(44*o.scale()).
				Padding(12*o.scale(), 14*o.scale()).Gap(12 * o.scale()).Justify(ui.Start).
				Disabled(st.Selected >= 0 || o.State == nil || o.Disabled || correctCount != 1).DimDisabled(st.Selected < 0)
			if st.Selected < 0 && b.Hovered() {
				fill, edge = c.Theme().SurfaceHover, c.Theme().Accent.Alpha(.4)
			}
			b.Background(b.AnimateColor("quiz:fill", fill, ui.Animation{Duration: 140 * time.Millisecond, NonMotion: true})).
				Border(1, b.AnimateColor("quiz:edge", edge, ui.Animation{Duration: 140 * time.Millisecond, NonMotion: true}))
			b.Children(func() {
				ui.Box(c).Size(18*o.scale(), 18*o.scale()).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
					x, y, radius := r.X+r.W/2, r.Y+r.H/2, r.W/2-o.scale()
					path := (&ui.Path{}).Circle(x, y, radius)
					p.StrokePath(path, 1.5*o.scale(), color.Mix(c.Theme().Border, .25))
					if marked {
						p.FillPath((&ui.Path{}).Circle(x, y, radius*.5), color)
					}
				})
				ui.Text(c, option.String("label")).Grow(1).TextColor(color).FontSize(14 * o.scale()).LineHeight(1.5).Wrap()
			})
			if b.Clicked() {
				st.Selected = i
				if o.OnAction != nil && n.String("action") != "" {
					o.OnAction(Action{Kind: "quiz", ID: n.String("action"), Value: map[string]any{"type": "quiz", "question": n.String("question"), "answer": option.String("label"), "correct": option.Bool("correct")}})
				}
			}
		}
		if st.Selected >= 0 {
			chosen := choices[st.Selected]
			score := "回答错误 · 得分 0/1"
			color := c.Theme().Danger
			if chosen.Bool("correct") {
				score = "回答正确 · 得分 1/1"
				color = c.Theme().Success
			}
			ui.Column(c).FillWidth().Padding(12 * o.scale()).Gap(8 * o.scale()).Radius(10 * o.scale()).Background(color.Alpha(.07)).Children(func() {
				ui.Text(c, score).TextColor(color).FontSize(14 * o.scale()).FontWeight(600)
				if chosen.String("feedback") != "" {
					ui.Text(c, chosen.String("feedback")).FontSize(14 * o.scale()).LineHeight(1.5).Wrap()
				}
				if n.String("explanation") != "" {
					ui.Text(c, n.String("explanation")).FontSize(14 * o.scale()).LineHeight(1.5).Wrap().TextColor(c.Theme().TextMuted)
				}
			})
			if controlsButtonLook(c, "重新作答", "ghost").AlignSelf(ui.Start).Disabled(o.Disabled || o.State == nil).Clicked() {
				st.Selected = -1
			}
		}
	})
	return box
}

// URI schemes are never executed from author data. File links go to the host.
func advancedLink(c *ui.Context, label, target string, o Options) {
	u, err := url.Parse(strings.TrimSpace(target))
	if err == nil && (u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "mailto") {
		ui.Link(c, label, target).FontSize(13 * o.scale()).Disabled(o.Disabled)
		return
	}
	if target != "" && (err != nil || u.Scheme == "" || u.Scheme == "file") {
		if controlsButtonLook(c, label, "ghost").Disabled(o.OnAction == nil || o.Disabled).Clicked() {
			o.OnAction(Action{Kind: "open-file", ID: target, Value: target})
		}
	}
}

func advancedMedia(c *ui.Context, src, alt string, w, h float32, o Options) bool {
	if src == "" {
		return false
	}
	box := ui.Box(c).Height(h).Radius(10 * o.scale()).Clip().Role(ui.RoleImage).Label(alt)
	if w > 0 {
		box.Width(w)
	} else {
		box.FillWidth()
	}
	image, err := mediaLoadImage(c, box, o.mediaURL(src))
	box.Children(func() {
		switch {
		case image != nil:
			ui.Image(c, image).Fill().Fit(ui.Cover).IgnoreInput(true)
		case err != nil:
			advancedError(c, "图片加载失败："+alt, o)
		default:
			ui.Text(c, "正在加载图片…").FontSize(12 * o.scale()).TextColor(c.Theme().TextMuted)
		}
	})
	return true
}

func advancedAvatar(c *ui.Context, name, src string, size float32, o Options) {
	box := ui.Box(c).Size(size, size).Radius(size / 2).Clip().Background(c.Theme().Accent.Alpha(.12)).Center()
	var image ui.ImageSource
	if src != "" {
		image, _ = mediaLoadImage(c, box, o.mediaURL(src))
	}
	initials := "?"
	words := strings.Fields(name)
	if len(words) > 0 {
		initials = string([]rune(words[0])[0])
		if len(words) > 1 {
			initials += string([]rune(words[len(words)-1])[0])
		}
	}
	box.Children(func() {
		if image != nil {
			ui.Image(c, image).Fill().Fit(ui.Cover)
		} else {
			ui.Text(c, strings.ToUpper(initials)).FontSize(size * .38).TextColor(c.Theme().Accent)
		}
	})
}
func advancedEntity(c *ui.Context, n Node, o Options) ui.Element {
	box := advancedPanel(c, o)
	box.Children(func() {
		ui.Row(c).FillWidth().Gap(16 * o.scale()).AlignItems(ui.Start).Children(func() {
			if !advancedMedia(c, n.String("image"), n.String("name"), 64*o.scale(), 64*o.scale(), o) {
				advancedAvatar(c, n.String("name"), "", 56*o.scale(), o)
			}
			ui.Column(c).Grow(1).Gap(8 * o.scale()).Children(func() {
				advancedTitle(c, n.String("name"), o)
				if n.String("description") != "" {
					ui.Text(c, n.String("description")).FontSize(14 * o.scale()).LineHeight(1.6).Wrap()
				}
				for i, m := range n.Objects("metadata") {
					if i >= 12 {
						break
					}
					ui.Row(c).FillWidth().Gap(12 * o.scale()).AlignItems(ui.Start).Children(func() {
						ui.Text(c, m.String("label")).MinWidth(48 * o.scale()).FontSize(12 * o.scale()).TextColor(c.Theme().TextMuted)
						ui.Text(c, m.String("value")).Grow(1).FontSize(14 * o.scale()).Wrap()
					})
				}
				ui.Row(c).FillWidth().Wrap().Gap(8 * o.scale()).AlignItems(ui.Center).Children(func() {
					label := n.String("sourceLabel")
					if label == "" {
						label = "来源"
					}
					advancedLink(c, label, n.String("href"), o)
					for i, a := range n.Objects("actions") {
						if i >= 8 {
							break
						}
						tone := a.String("tone")
						if tone == "" && i == 0 {
							tone = "primary"
						}
						button := controlsButtonLook(c, a.String("label"), tone).Disabled(o.OnAction == nil || o.Disabled)
						if tone != "" && tone != "primary" {
							button.TextColor(toneColor(c, tone))
						}
						if button.Clicked() {
							o.OnAction(Action{Kind: "action", ID: a.String("action"), Value: map[string]any{"type": "entity-card", "name": n.String("name"), "label": a.String("label")}})
						}
					}
				})
			})
		})
	})
	return box
}

var advancedSocialToken = regexp.MustCompile(`[@#][\p{L}\p{N}_]+`)

func advancedPostText(c *ui.Context, text string, o Options) {
	text = norm.NFC.String(text)
	spans := []ui.Span{}
	plain := func(chunk string) {
		at := 0
		for _, m := range advancedSocialToken.FindAllStringIndex(chunk, -1) {
			if m[0] > 0 {
				prev, _ := utf8.DecodeLastRuneInString(chunk[:m[0]])
				if unicode.IsLetter(prev) || unicode.IsNumber(prev) || prev == '_' {
					continue
				}
			}
			if m[0] > at {
				spans = append(spans, ui.Span{Text: chunk[at:m[0]]})
			}
			spans = append(spans, ui.Span{Text: chunk[m[0]:m[1]], Color: c.Theme().Accent})
			at = m[1]
		}
		if at < len(chunk) {
			spans = append(spans, ui.Span{Text: chunk[at:]})
		}
	}
	status := advancedXMeasure(text, 280)
	at := 0
	for _, match := range status.URLs {
		start, end := advancedUTF16Byte(text, match.Indices[0]), advancedUTF16Byte(text, match.Indices[1])
		if start < at || end < start || end > len(text) {
			continue
		}
		plain(text[at:start])
		spans = append(spans, ui.Span{Text: advancedXDisplayURL(match.URL), Color: c.Theme().Accent})
		at = end
	}
	plain(text[at:])
	ui.RichText(c, spans...).FillWidth().FontSize(14 * o.scale()).LineHeight(1.6).PreserveSpaces().Wrap().Selectable()
	if status.Error != "" {
		advancedError(c, status.Error, o)
	}
}
func advancedSocialImages(c *ui.Context, images []string, o Options) {
	if len(images) > 4 {
		images = images[:4]
	}
	if len(images) == 0 {
		return
	}
	gallery := ui.Row(c).FillWidth().Wrap().Gap(8 * o.scale())
	width := gallery.Bounds().W
	if width <= 0 {
		width = max(160*o.scale(), basicsSurfaceWidth(c, o)-32*o.scale())
	}
	gallery.Children(func() {
		for i, src := range images {
			w, h := max(80*o.scale(), (width-8*o.scale())/2), min(200*o.scale(), width*.4)
			if len(images) == 1 {
				w, h = 0, min(280*o.scale(), width*.6)
			}
			if !advancedMedia(c, src, fmt.Sprintf("附件 %d", i+1), w, h, o) {
				advancedError(c, "无法读取附件："+src, o)
			}
		}
	})
}
func advancedSocialHeader(c *ui.Context, author Node, timestamp string, o Options) {
	ui.Row(c).FillWidth().Gap(12 * o.scale()).AlignItems(ui.Start).Children(func() {
		advancedAvatar(c, author.String("name"), author.String("avatar"), 40*o.scale(), o)
		ui.Column(c).Grow(1).Gap(4 * o.scale()).Children(func() {
			ui.Row(c).Gap(8 * o.scale()).Wrap().Children(func() {
				ui.Text(c, author.String("name")).FontSize(14 * o.scale()).FontWeight(600)
				if author.Bool("verified") {
					ui.Text(c, "已认证").TextColor(c.Theme().Accent).FontSize(12 * o.scale())
				}
				if handle := strings.TrimLeft(author.String("handle"), "@"); handle != "" {
					ui.Text(c, "@"+handle).FontSize(12 * o.scale()).TextColor(c.Theme().TextMuted)
				}
			})
			if author.String("headline") != "" {
				ui.Text(c, author.String("headline")).FontSize(12 * o.scale()).TextColor(c.Theme().TextMuted).Wrap()
			}
			if timestamp != "" {
				ui.Text(c, timestamp).TextColor(c.Theme().TextMuted).FontSize(12 * o.scale())
			}
		})
	})
}

func advancedXPost(c *ui.Context, n Node, o Options) ui.Element {
	box := advancedPanel(c, o)
	limit := int(advancedNumber(n, "limit", 280))
	if limit < 1 {
		limit = 280
	}
	posts := n.Objects("posts")
	if len(posts) > 25 {
		posts = posts[:25]
	}
	rejected := 0
	for _, post := range posts {
		status := advancedXMeasure(post.String("text"), limit)
		if status.WeightedLength > limit || post.String("text") != "" && !status.Valid {
			rejected++
		}
	}
	box.Children(func() {
		for i, post := range posts {
			ui.Column(c).Key(fmt.Sprintf("post:%d", i)).FillWidth().Gap(8 * o.scale()).Children(func() {
				advancedSocialHeader(c, advancedObject(n, "author"), n.String("timestamp"), o)
				advancedPostText(c, post.String("text"), o)
				advancedSocialImages(c, post.Strings("images"), o)
				q := advancedObject(post, "quote")
				if q.String("text") != "" {
					ui.Column(c).FillWidth().Padding(12 * o.scale()).Gap(8 * o.scale()).Radius(10 * o.scale()).Background(c.Theme().Background).Children(func() {
						ui.Row(c).Wrap().Gap(8 * o.scale()).Children(func() {
							ui.Text(c, q.String("name")).FontSize(13 * o.scale()).FontWeight(600)
							if handle := strings.TrimLeft(q.String("handle"), "@"); handle != "" {
								ui.Text(c, "@"+handle).FontSize(12 * o.scale()).TextColor(c.Theme().TextMuted)
							}
						})
						advancedPostText(c, q.String("text"), o)
					})
				}
				status := advancedXMeasure(post.String("text"), limit)
				color := c.Theme().Accent
				label := fmt.Sprintf("加权字数 %d/%d", status.WeightedLength, limit)
				if status.WeightedLength > limit {
					color = c.Theme().Danger
					label = fmt.Sprintf("%d · 超出 %d 字（上限 %d）", limit-status.WeightedLength, status.WeightedLength-limit, limit)
				} else if !status.Valid && post.String("text") != "" {
					color = c.Theme().Danger
					label += " · X 会拒绝此帖子"
				} else if limit-status.WeightedLength <= 20 {
					color = c.Theme().Warning
				}
				textColor := c.Theme().TextMuted
				if color != c.Theme().Accent {
					textColor = color
				}
				toolsOpen := ui.Local(box, fmt.Sprintf("post-tools:%d", i), func() bool { return false })
				ui.Row(c).FillWidth().Gap(8 * o.scale()).AlignItems(ui.Center).Children(func() {
					advancedCopyButton(c, box, fmt.Sprintf("post:%d", i), fmt.Sprintf("复制帖子 %d", i+1), post.String("text"), o)
					ui.Box(c).Grow(1)
					// The budget chip is the details entry: it carries the real
					// weighted count instead of a repeated generic "tools" label.
					trigger := controlsButtonLook(c, fmt.Sprintf("%d/%d", status.WeightedLength, limit), "ghost").
						Label(fmt.Sprintf("帖子 %d 字数与线程", i+1)).Tooltip("加权字数、超限与线程信息").
						Padding(6*o.scale(), 9*o.scale()).MinHeight(28 * o.scale()).TextColor(textColor).Disabled(o.Disabled)
					trigger.OnClick(func() { *toolsOpen = !*toolsOpen })
					ui.PopoverBase(c, trigger, toolsOpen, func(panel ui.Element) {
						basicsSurface(c, panel, o).Column().Width(280*o.scale()).Padding(12*o.scale()).Gap(8*o.scale()).BackdropBlur(16*o.scale()).AttachTo(trigger, ui.AnchorBottomEnd, ui.AnchorTopEnd)
						panel.Children(func() {
							if len(posts) > 1 {
								ui.Text(c, fmt.Sprintf("第 %d 条，共 %d 条", i+1, len(posts))).FontSize(12 * o.scale()).TextColor(c.Theme().TextMuted)
							}
							ui.Row(c).Gap(6 * o.scale()).AlignItems(ui.Center).Children(func() {
								advancedXCounterRing(c, status, color, o)
								ui.Text(c, label).FontSize(12 * o.scale()).TextColor(textColor).Wrap()
							})
						})
					})
				})
				if color == c.Theme().Danger {
					ui.Text(c, label).FontSize(12 * o.scale()).TextColor(color).Wrap()
				}
				if status.Error != "" {
					advancedError(c, status.Error, o)
				}
				if i < len(posts)-1 {
					ui.Box(c).FillWidth().Height(1).Margin(4*o.scale(), 0).Background(c.Theme().Border.Alpha(.6))
				}
			})
		}
		if len(posts) > 1 && rejected > 0 {
			ui.Text(c, fmt.Sprintf("线程共 %d 条，X 会拒绝其中 %d 条", len(posts), rejected)).FontSize(12 * o.scale()).TextColor(c.Theme().Danger)
		}
	})
	return box
}

type advancedLinkedInState struct {
	Device   string
	Expanded bool
}

func advancedLinkedInFold(text, device string) (string, bool) {
	chars := []rune(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"))
	budget, lineWidth := 210, 70
	if device == "mobile" {
		budget, lineWidth = 140, 47
	}
	cut := min(len(chars), budget)
	lines := 3
	index := 0
	for index < len(chars) {
		end := index
		for end < len(chars) && chars[end] != '\n' {
			end++
		}
		spent := max(1, (end-index+lineWidth-1)/lineWidth)
		if spent > lines {
			cut = min(cut, index+lines*lineWidth)
			break
		}
		lines -= spent
		if lines == 0 {
			cut = min(cut, end)
			break
		}
		index = end + 1
	}
	if strings.TrimSpace(string(chars[cut:])) == "" {
		return string(chars), false
	}
	if cut > 0 && cut < len(chars) && !unicode.IsSpace(chars[cut]) && !unicode.IsSpace(chars[cut-1]) {
		for i := cut - 1; i > 0; i-- {
			if unicode.IsSpace(chars[i]) {
				cut = i
				break
			}
		}
	}
	return strings.TrimRightFunc(string(chars[:cut]), unicode.IsSpace), true
}
func advancedLinkedIn(c *ui.Context, n Node, o Options) ui.Element {
	box := advancedPanel(c, o)
	st := ui.Local(box, "linkedin", func() advancedLinkedInState {
		d := n.String("device")
		if d != "mobile" {
			d = "desktop"
		}
		return advancedLinkedInState{Device: d}
	})
	box.Children(func() {
		advancedSocialHeader(c, advancedObject(n, "author"), n.String("timestamp"), o)
		text := n.String("text")
		visible, folded := advancedLinkedInFold(text, st.Device)
		if folded {
			width := box.Bounds().W
			if width <= 0 {
				width = max(120*o.scale(), basicsSurfaceWidth(c, o)-32*o.scale())
			}
			paragraphs := []string{}
			for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
				if strings.TrimSpace(line) != "" {
					paragraphs = append(paragraphs, line)
				}
			}
			_, contentHeight := c.MeasureText(width, ui.Span{Text: strings.Join(paragraphs, "\n"), Size: 14 * o.scale()})
			_, lineHeight := c.MeasureText(width, ui.Span{Text: "Ag国", Size: 14 * o.scale()})
			if contentHeight <= 3*lineHeight+.5 || strings.TrimSpace(visible) == strings.TrimSpace(text) {
				visible, folded = text, false
			}
		}
		if st.Expanded {
			visible = text
		}
		advancedPostText(c, visible, o)
		if folded {
			label := "…查看更多"
			if st.Expanded {
				label = "收起"
			}
			if controlsButtonLook(c, label, "ghost").AlignSelf(ui.Start).Padding(4*o.scale(), 0).MinHeight(28 * o.scale()).Disabled(o.State == nil || o.Disabled).Clicked() {
				st.Expanded = !st.Expanded
			}
		}
		advancedSocialImages(c, n.Strings("images"), o)
		count := utf8.RuneCountInString(n.String("text"))
		ui.Row(c).FillWidth().Wrap().Gap(8 * o.scale()).AlignItems(ui.Center).Children(func() {
			for _, d := range []string{"desktop", "mobile"} {
				label, accessible := "桌面", "桌面预览"
				if d == "mobile" {
					label, accessible = "手机", "手机预览"
				}
				button := controlsButtonLook(c, label, "ghost").Label(accessible).Tooltip(accessible).
					Padding(6*o.scale(), 10*o.scale()).MinHeight(30 * o.scale()).Selected(st.Device == d).Disabled(o.State == nil || o.Disabled)
				if st.Device == d {
					button.Background(c.Theme().Accent.Alpha(.10)).TextColor(c.Theme().Accent)
				}
				if button.Clicked() {
					st.Device = d
					st.Expanded = false
				}
			}
			ui.Box(c).Grow(1)
			color := c.Theme().TextMuted
			if count > 3000 {
				color = c.Theme().Danger
			}
			ui.Text(c, fmt.Sprintf("%d/3000 字", count)).FontSize(12 * o.scale()).TextColor(color)
			advancedCopyButton(c, box, "linkedin", "复制 LinkedIn 帖子", n.String("text"), o)
		})
	})
	return box
}
