package genui

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

type mediaPlayback struct {
	Player          *ui.VideoPlayer
	Err             error
	Source          string
	Volume          float64
	Muted           bool
	ConfiguredMuted bool
	Loop            bool
	Started         bool
}

func (p *mediaPlayback) Close() error {
	if p.Player != nil {
		p.Player.Close()
		p.Player = nil
	}
	return nil
}
func mediaOpenPlayer(source string) (*ui.VideoPlayer, error) {
	if runtime.GOOS != "js" {
		source = mediaLocalPath(source)
	}
	// Animated GIFs are decoded by Go on all targets. Other media stays in the
	// system framework (Media Foundation / browser media engine / AVF / GST).
	if strings.HasPrefix(source, "data:") {
		data, err := mediaDataURL(source)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(source, "data:image/gif") {
			decoder, err := ui.NewGIFDecoder(data)
			if err != nil {
				return nil, err
			}
			return ui.NewVideoPlayer(decoder)
		}
		return video.OpenData(data)
	}
	parsed, err := url.Parse(source)
	if err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https" || parsed.Scheme == "data" || runtime.GOOS == "js") {
		return video.OpenURL(source)
	}
	if runtime.GOOS != "js" {
		return video.Open(mediaLocalPath(source))
	}
	return video.OpenURL(source)
}
func mediaPreparePlayback(state *mediaPlayback) {
	state.Started = false
	state.Player, state.Err = mediaOpenPlayer(state.Source)
	if state.Player != nil {
		// The engine opens held. Pause before its first Video is built so
		// metadata and the first frame load without starting sound/playback.
		state.Player.Pause()
		state.Player.SetLoop(state.Loop).SetMuted(state.Muted).SetVolume(state.Volume)
	}
}
func mediaTransportButton(c *ui.Context, icon, label, kind string, opts Options) ui.Element {
	s := opts.scale()
	// Keep the native text node as a nonvisual name as well as the typed
	// accessibility label. Existing callers can target either name, and
	// pointer/keyboard hit testing stays on the native button.
	button := controlsButtonLook(c, label, "primary").Label(kind+" "+label).Tooltip(label).
		Size(36*s, 36*s).MinHeight(36 * s).Padding(0).Radius(18 * s).TextColor(ui.Transparent).Shrink(0)
	button.DrawOver(func(p *ui.Painter, r ui.Rect) {
		p.SVG(mediaIconSVG(icon), ui.Rect{X: r.X + (r.W-18*s)/2, Y: r.Y + (r.H-18*s)/2, W: 18 * s, H: 18 * s}, 0, c.Theme().AccentText)
	})
	return button
}
func mediaPlayerView(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	root := basicsSurface(c, ui.Column(c).FillWidth().Gap(10*s).Padding(12*s), opts)
	source := opts.mediaURL(node.String("src"))
	state := ui.Local(root, "playback:"+source, func() mediaPlayback {
		return mediaPlayback{Source: source, Volume: 1, Muted: node.Bool("muted"), ConfiguredMuted: node.Bool("muted"), Loop: node.Bool("loop")}
	})
	active := ui.Local(root, "active-playback", func() *mediaPlayback { return nil })
	if *active != state {
		if *active != nil {
			(*active).Close()
		}
		*active = state
	}
	if source != "" && state.Player == nil && state.Err == nil {
		mediaPreparePlayback(state)
	}
	if muted := node.Bool("muted"); muted != state.ConfiguredMuted {
		state.ConfiguredMuted, state.Muted = muted, muted
		if state.Player != nil {
			state.Player.SetMuted(muted)
		}
	}
	if loop := node.Bool("loop"); loop != state.Loop {
		state.Loop = loop
		if state.Player != nil {
			state.Player.SetLoop(loop)
		}
	}
	if state.Player != nil && state.Player.Playing() {
		state.Started = true
	}
	root.Children(func() {
		mediaTitle(c, node.String("alt"), opts)
		if node.Type == "video" {
			ratio := float32(16.0 / 9)
			switch node.String("aspectRatio") {
			case "4:3":
				ratio = 4.0 / 3
			case "1:1":
				ratio = 1
			case "9:16":
				ratio = 9.0 / 16
			}
			_, viewportHeight := c.Size()
			// Follow the authored aspect ratio at the full content width; the
			// old 280px cap widened the frame and letterboxed the picture.
			height := min(max(120*s, (mediaContainerWidth(c, root)-24*s)/ratio), max(160*s, viewportHeight-124*s))
			ui.Box(c).FillWidth().Height(height).Radius(10 * s).Background(c.Theme().Background).Clip().Children(func() {
				if state.Player != nil {
					ui.Video(c, state.Player).Fill().Fit(ui.Contain).Role(ui.RoleImage).Label(node.String("alt"))
					// Metadata may decode a frame while paused. Keep the authored
					// poster until playback starts, then retain decoded paused frames.
					if (!state.Started || !state.Player.Ready()) && node.String("poster") != "" {
						mediaPicture(c, node.String("poster"), node.String("alt"), height, ui.Contain, opts).Absolute().Fill().IgnoreInput(true)
					}
				} else if poster := node.String("poster"); poster != "" {
					mediaPicture(c, poster, node.String("alt"), height, ui.Contain, opts).Fill()
				} else {
					ui.Box(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						mediaIcon(c, "play", 28*s, c.Theme().TextMuted)
					})
				}
			})
		} else {
			// The native video engine also advances audio-only sources. Its
			// stable owner keeps transport focus when the lazy player opens.
			ui.Box(c).Absolute().Size(1, 1).AccessHidden(true).IgnoreInput(true).Children(func() {
				if state.Player != nil {
					ui.Video(c, state.Player).Size(1, 1).AccessHidden(true).IgnoreInput(true)
				}
			})
		}
		playing := state.Player != nil && state.Player.Playing()
		position, duration := time.Duration(0), time.Duration(0)
		if state.Player != nil {
			position, duration = state.Player.Position(), state.Player.Duration()
		}
		toggle := func() {
			if state.Player == nil {
				mediaPreparePlayback(state)
				if state.Player != nil {
					state.Player.Play()
				}
			} else if playing {
				state.Player.Pause()
			} else {
				state.Player.Play()
			}
			c.Invalidate()
		}
		timeline := func() {
			seconds := position.Seconds()
			slider := ui.Slider(c, &seconds, 0, max(1, duration.Seconds())).Grow(1).MinWidth(40 * s).Height(28 * s).Disabled(duration <= 0).Label("播放进度")
			designSliderInput(c, slider, &seconds, 0, max(1, duration.Seconds()), 0, func() {
				if state.Player != nil {
					target := time.Duration(seconds * float64(time.Second))
					// Browser clocks round to microseconds. Do not repeatedly
					// seek while a held thumb differs only by that rounding.
					delta := target - state.Player.Position()
					if delta <= -time.Microsecond || delta >= time.Microsecond {
						state.Player.Seek(target)
					}
				}
			})
		}
		// Replay and volume are secondary. A resting player keeps one transport
		// row, and the volume slider appears only after its speaker control opens.
		volumeOpen := ui.Local(root, "volume-open", func() bool { return false })
		ended := duration > 0 && position >= duration && !playing
		started := state.Started || position > 0 || ended
		ui.Row(c).FillWidth().Gap(8 * s).AlignItems(ui.Center).Children(func() {
			label, icon := "播放", "play"
			if playing {
				label, icon = "暂停", "pause"
			}
			if mediaTransportButton(c, icon, label, node.Type, opts).Clicked() {
				toggle()
			}
			end := "--:--"
			if duration > 0 {
				end = mediaDuration(duration)
			}
			ui.Text(c, mediaDuration(position)+" / "+end).FontSize(13 * s).FontWeight(500).FontFeatures("tnum").TextColor(c.Theme().Text).SingleLine().Shrink(0)
			timeline()
			// The replay slot keeps its width whether or not replay is offered,
			// so starting playback never shifts the progress control under the
			// pointer.
			ui.Row(c).Width(34 * s).Shrink(0).Justify(ui.Center).Children(func() {
				if started {
					if mediaButton(c, "restart", "", "重新开始", "ghost", opts).Disabled(state.Player == nil).Clicked() {
						state.Player.Seek(0)
						state.Player.Play()
						c.Invalidate()
					}
				}
			})
			muteLabel, muteIcon := "静音", "volume"
			if state.Muted || state.Volume <= 0 {
				muteLabel, muteIcon = "取消静音", "muted"
			}
			trigger := mediaButton(c, muteIcon, "", "音量", "ghost", opts).
				Tooltip(fmt.Sprintf("%s · 音量 %.0f%%", muteLabel, state.Volume*100))
			trigger.OnClick(func() {
				*volumeOpen = !*volumeOpen
				c.Invalidate()
			})
			panel := ui.PopoverBase(c, trigger, volumeOpen, func(panel ui.Element) {
				designFloating(c, panel.Column()).Padding(10).Gap(8).Children(func() {
					ui.Row(c).FillWidth().Gap(8 * s).AlignItems(ui.Center).Children(func() {
						slider := ui.Slider(c, &state.Volume, 0, 1).Width(128 * s).Height(28 * s).Label("音量").AutoFocus()
						designSliderInput(c, slider, &state.Volume, 0, 1, 0, func() {
							if state.Player != nil {
								state.Player.SetVolume(state.Volume)
							}
						})
						ui.Text(c, fmt.Sprintf("%.0f%%", state.Volume*100)).FontSize(12 * s).FontFeatures("tnum").TextColor(c.Theme().TextMuted).Width(36 * s).TextAlign(ui.End)
					})
					controlsButtonLook(c, muteLabel, "ghost").OnClick(func() {
						state.Muted = !state.Muted
						if state.Player != nil {
							state.Player.SetMuted(state.Muted)
						}
						c.Invalidate()
					})
				})
			})
			if panel.Valid() && panel.Dismissed() && !panel.PressedOutside() {
				trigger.Focus()
			}
		})
		if state.Player != nil {
			if err := state.Player.Err(); err != nil {
				ui.Text(c, "播放失败："+err.Error()).TextColor(c.Theme().Danger).FontSize(12 * s).FillWidth().Wrap()
			}
			if state.Player.Playing() {
				c.After(100 * time.Millisecond)
			}
		}
		if state.Err != nil {
			ui.Text(c, "无法打开媒体："+state.Err.Error()).FontSize(12 * s).TextColor(c.Theme().Danger).FillWidth().Wrap()
		}
	})
	return root
}
func mediaDataURL(source string) ([]byte, error) {
	header, payload, ok := strings.Cut(source, ",")
	if !ok {
		return nil, fmt.Errorf("无效媒体data URL")
	}
	if strings.HasSuffix(header, ";base64") {
		return base64.StdEncoding.DecodeString(payload)
	}
	decoded, err := url.PathUnescape(payload)
	return []byte(decoded), err
}
func mediaDuration(d time.Duration) string {
	seconds := int(max(0, d.Seconds()))
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}
