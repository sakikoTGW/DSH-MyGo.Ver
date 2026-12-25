package genui

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type mediaTimeRange struct {
	Start, End float64
	Date       bool
}
type mediaTimeEvent struct {
	Node          Node
	Start, End    float64
	Track, Tracks int
	Group         string
}
type mediaTimeRow struct {
	Label             string
	Events            []mediaTimeEvent
	Axis              mediaTimeRange
	Now, NowLabel     string
	Group, CustomAxis bool
}

func mediaTimeValue(text string) (float64, bool, bool) {
	if len(text) == 5 && text[2] == ':' {
		h, e1 := strconv.Atoi(text[:2])
		m, e2 := strconv.Atoi(text[3:])
		if e1 == nil && e2 == nil && h >= 0 && h <= 24 && m >= 0 && m < 60 && (h < 24 || m == 0) {
			return float64(h*60 + m), false, true
		}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, text); err == nil {
			return float64(t.Unix()) / 60, layout == "2006-01-02", true
		}
	}
	return 0, false, false
}
func mediaResolveRange(value any) (mediaTimeRange, bool) {
	n := mediaObject(value)
	start, date, ok := mediaTimeValue(n.String("start"))
	end, endDate, endOK := mediaTimeValue(n.String("end"))
	if !ok || !endOK || date != endDate {
		return mediaTimeRange{}, false
	}
	if date {
		end += 1440
	}
	if end <= start {
		return mediaTimeRange{}, false
	}
	return mediaTimeRange{start, end, date}, true
}
func mediaResolveRows(node Node) []mediaTimeRow {
	shared, explicit := mediaResolveRange(node.Any("axis"))
	rows := make([]mediaTimeRow, 0)
	var minTime, maxTime float64 = math.Inf(1), math.Inf(-1)
	dateAxis := false
	for _, row := range node.Objects("rows") {
		entries := []Node{row}
		if row.String("group") != "" {
			entries = row.Objects("items")
		}
		resolved := mediaTimeRow{Label: row.String("group"), Group: row.String("group") != "", Now: node.String("now"), NowLabel: node.String("nowLabel")}
		if resolved.Label == "" {
			resolved.Label = row.String("label")
		}
		axis, custom := mediaResolveRange(row.Any("axis"))
		if custom {
			resolved.CustomAxis = true
			resolved.Now, resolved.NowLabel = row.String("now"), row.String("nowLabel")
			resolved.Axis = axis
		} else if explicit {
			resolved.Axis = shared
		}
		for _, entry := range entries {
			start, date, ok := mediaTimeValue(entry.String("start"))
			end, endDate, endOK := mediaTimeValue(entry.String("end"))
			if entry.Bool("milestone") {
				end = start
				endDate = date
				endOK = ok
			}
			if !ok || !endOK || date != endDate || end < start {
				continue
			}
			if date && !entry.Bool("milestone") {
				end += 1440
			}
			if end == start && !entry.Bool("milestone") {
				continue
			}
			resolved.Events = append(resolved.Events, mediaTimeEvent{Node: entry, Start: start, End: end, Group: row.String("group")})
			if !custom {
				minTime = min(minTime, start)
				bound := end
				if date && entry.Bool("milestone") {
					bound += 1440
				}
				maxTime = max(maxTime, bound)
				dateAxis = date
			}
		}
		resolved.Events = mediaPositionEvents(resolved.Events)
		rows = append(rows, resolved)
	}
	if !explicit {
		if math.IsInf(minTime, 0) {
			minTime = 9 * 60
			maxTime = 18 * 60
		}
		if maxTime <= minTime {
			if dateAxis {
				maxTime = minTime + 1440
			} else {
				maxTime = minTime + 60
			}
		}
		shared = mediaTimeRange{minTime, maxTime, dateAxis}
	}
	for i := range rows {
		if rows[i].Axis.End <= rows[i].Axis.Start {
			rows[i].Axis = shared
		}
	}
	return rows
}

// Overlaps occupy independent tracks within their overlap cluster; touching
// endpoints share a track. This prevents events from covering one another.
func mediaPositionEvents(events []mediaTimeEvent) []mediaTimeEvent {
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].Start == events[j].Start {
			return events[i].End > events[j].End
		}
		return events[i].Start < events[j].Start
	})
	ends := []float64{}
	cluster := 0
	clusterEnd := math.Inf(-1)
	finish := func(until int) {
		for i := cluster; i < until; i++ {
			events[i].Tracks = max(1, len(ends))
		}
		ends = nil
		cluster = until
	}
	for i := range events {
		if events[i].Start >= clusterEnd {
			finish(i)
		}
		track := -1
		for j, end := range ends {
			if end <= events[i].Start {
				track = j
				break
			}
		}
		if track < 0 {
			track = len(ends)
			ends = append(ends, 0)
		}
		ends[track] = events[i].End
		events[i].Track = track
		clusterEnd = max(clusterEnd, events[i].End)
	}
	finish(len(events))
	return events
}
func mediaTimeLabel(value float64, axis mediaTimeRange) string {
	if axis.Date {
		return time.Unix(int64(value*60), 0).UTC().Format("01-02")
	}
	if value >= 24*60 {
		return time.Unix(int64(value*60), 0).UTC().Format("01-02 15:04")
	}
	return fmt.Sprintf("%02d:%02d", int(value)/60, int(value)%60)
}
func mediaEventColor(c *ui.Context, node Node) ui.Color {
	fallback := c.Theme().Accent
	if tone := strings.TrimSpace(node.String("tone")); tone != "" && tone != "neutral" {
		fallback = toneColor(c, tone)
	}
	return basicsThemeColor(c, node.String("color"), fallback)
}
func mediaSchedule(c *ui.Context, node Node, opts Options) ui.Element {
	root := ui.Column(c).FillWidth().Gap(12 * opts.scale())
	selected := ui.Local(root, "schedule-selected", func() *mediaTimeEvent { return nil })
	rows := mediaResolveRows(node)
	root.Children(func() {
		mediaTitle(c, node.String("title"), opts)
		if node.Type == "schedule" && node.String("view") != "timeline" {
			mediaWeek(c, rows, opts, selected)
		} else {
			mediaTimeline(c, rows, node.Type == "gantt", opts, selected)
		}
		if event := *selected; event != nil {
			basicsSurface(c, ui.Column(c).FillWidth().Padding(12*opts.scale()).Gap(8*opts.scale()), opts).Children(func() {
				mediaTitle(c, event.Node.String("label"), opts)
				ui.Text(c, event.Node.String("start")+" – "+event.Node.String("end")).FontSize(12)
				if hint := event.Node.String("hint"); hint != "" {
					ui.Text(c, hint).FontSize(12)
				}
				if event.Node.Bool("milestone") {
					ui.Text(c, "里程碑").FontSize(12)
				} else if progress, ok := event.Node.Number("progress"); ok {
					ui.Text(c, fmt.Sprintf("进度 %.0f%%", max(0, min(100, progress)))).FontSize(12)
				}
				if mediaButton(c, "close", "关闭详情", "关闭详情", "ghost", opts).AlignSelf(ui.Start).Clicked() {
					*selected = nil
				}
			})
		}
	})
	return root
}
func mediaActivateEvent(kind string, event mediaTimeEvent, opts Options, selected **mediaTimeEvent) {
	if action := event.Node.String("action"); action != "" && opts.OnAction != nil {
		value := map[string]any{"type": kind, "label": event.Node.String("label"), "start": event.Node.String("start"), "end": event.Node.String("end")}
		if event.Group != "" {
			value["group"] = event.Group
		}
		opts.OnAction(Action{Kind: "action", ID: action, Value: value})
		*selected = nil
		return
	}
	copy := event
	*selected = &copy
}
func mediaTimeTicks(axis mediaTimeRange, width float32) []float64 {
	span := axis.End - axis.Start
	if span <= 0 {
		return nil
	}
	count := max(2, int(width/88))
	step := float64(1)
	if axis.Date {
		step = math.Ceil(span/1440/float64(count)) * 1440
	} else {
		for _, candidate := range []float64{1, 5, 15, 30, 60, 120, 180, 360, 720, 1440, 10080} {
			step = candidate
			if candidate >= span/float64(count) {
				break
			}
		}
	}
	ticks := []float64{axis.Start}
	for tick := math.Ceil(axis.Start/step) * step; tick < axis.End; tick += step {
		if tick-axis.Start > step*.3 && axis.End-tick > step*.3 {
			ticks = append(ticks, tick)
		}
	}
	return append(ticks, axis.End)
}
func mediaTimelineAxis(c *ui.Context, row mediaTimeRow, gantt bool, viewport ui.Element, scroll *ui.ScrollState, opts Options) {
	s := opts.scale()
	ui.Row(c).FillWidth().Gap(8 * s).AlignItems(ui.Center).Children(func() {
		label := "时间"
		if gantt {
			label = "任务"
		}
		ui.Column(c).Width(140 * s).Height(44 * s).Shrink(0).Sticky().Left(0).ZIndex(3).Background(c.Theme().Background).
			Justify(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(12 * s).TextColor(c.Theme().TextMuted)
		})
		axis := ui.Box(c).Grow(1).Height(44 * s).Clip()
		axis.Children(func() {
			width := axis.Bounds().W
			if width <= 0 {
				width = 440 * s
			}
			for _, tick := range mediaTimeTicks(row.Axis, width) {
				pos := float32((tick - row.Axis.Start) / (row.Axis.End - row.Axis.Start) * 100)
				label := mediaTimeLabel(tick, row.Axis)
				if gantt && axis.Bounds().W > 0 && viewport.Bounds().W > 0 {
					textWidth, _ := c.MeasureText(0, ui.Span{Text: label, Size: 12 * s})
					left := pos * width / 100
					if tick == row.Axis.End {
						left = width - 2*s - textWidth
					}
					if left < max(0, scroll.X-8*s) || left+textWidth > scroll.X+viewport.Bounds().W-148*s {
						continue
					}
				}
				text := ui.Text(c, label).Absolute().Top(2 * s).FontSize(12 * s).TextColor(c.Theme().TextMuted).SingleLine()
				if tick == row.Axis.End {
					text.Right(2 * s)
				} else {
					text.LeftPercent(pos)
				}
			}
			if pos, ok := mediaNowPosition(row); ok {
				label := row.Now
				if now, _, ok := mediaTimeValue(row.Now); ok {
					label = mediaTimeLabel(now, row.Axis)
				}
				if row.NowLabel != "" {
					label = row.NowLabel + " " + label
				}
				// Both percentages resolve from this frame's final boxes. Keep
				// the marker inside its label without reading last frame's width.
				ui.Text(c, label).Absolute().LeftPercent(pos).TranslatePercent(-pos, 0).Top(23 * s).FontSize(12 * s).FontFeatures("tnum").TextColor(c.Theme().Accent).SingleLine()
				ui.Box(c).Absolute().LeftPercent(pos).Bottom(0).Size(5*s, 5*s).Radius(3 * s).Background(c.Theme().Accent)
			}
		})
	})
}
func mediaNowPosition(row mediaTimeRow) (float32, bool) {
	now, date, ok := mediaTimeValue(row.Now)
	if !ok || date != row.Axis.Date || now < row.Axis.Start || now >= row.Axis.End {
		return 0, false
	}
	if date {
		now += 720
	}
	return float32((now - row.Axis.Start) / (row.Axis.End - row.Axis.Start) * 100), true
}
func mediaTimeline(c *ui.Context, rows []mediaTimeRow, gantt bool, opts Options, selected **mediaTimeEvent) {
	viewport := ui.ScrollHorizontal(c).FillWidth().Scrollbars(true).Focusable().Label("时间轴")
	if viewport.Bounds().W == 0 {
		// Offscreen task affordances depend on the first measured viewport.
		c.Invalidate()
	}
	scroll := ui.Local(viewport, "timeline-scroll", func() ui.ScrollState { return ui.ScrollState{} })
	collapsed := ui.Local(viewport, "gantt-collapsed", func() map[int]bool { return map[int]bool{} })
	viewport.TrackScroll(scroll)
	if viewport.Shortcut(0, ui.KeyHome) {
		scroll.X = 0
	}
	if viewport.Shortcut(0, ui.KeyEnd) {
		scroll.X = scroll.MaxX
	}
	width := float32(520) * opts.scale()
	if gantt {
		for _, row := range rows {
			if row.Axis.Date {
				width = max(width, float32((row.Axis.End-row.Axis.Start)/1440)*72*opts.scale()+148*opts.scale())
			}
		}
	}
	viewport.Children(func() {
		ui.Column(c).MinWidth(max(width, viewport.Bounds().W)).FillWidth().Gap(0).Children(func() {
			for rowIndex, row := range rows {
				c.Key(rowIndex)
				if rowIndex == 0 || row.Axis != rows[rowIndex-1].Axis || row.Now != rows[rowIndex-1].Now || row.NowLabel != rows[rowIndex-1].NowLabel {
					mediaTimelineAxis(c, row, gantt, viewport, scroll, opts)
				}
				ui.Column(c).FillWidth().Gap(0).Children(func() {
					if gantt && row.Group {
						ui.Row(c).FillWidth().Gap(8).Children(func() {
							verb := "收起"
							if (*collapsed)[rowIndex] {
								verb = "展开"
							}
							if controlsButtonLook(c, fmt.Sprintf("%s %s (%d)", verb, row.Label, len(row.Events)), "ghost").Label("切换分组 " + row.Label).Sticky().Left(0).ZIndex(3).Clicked() {
								(*collapsed)[rowIndex] = !(*collapsed)[rowIndex]
							}
							ui.Text(c, mediaTimeLabel(row.Axis.Start, row.Axis)+" — "+mediaTimeLabel(row.Axis.End, row.Axis)).FontSize(11).TextColor(c.Theme().TextMuted)
						})
						if !row.CustomAxis && (len(row.Events) > 1 || (*collapsed)[rowIndex]) && len(row.Events) > 0 {
							start, end := row.Events[0].Start, row.Events[0].End
							for _, event := range row.Events {
								start = min(start, event.Start)
								end = max(end, event.End)
							}
							ui.Row(c).FillWidth().Gap(8).Children(func() {
								ui.Text(c, "分组范围").Width(140 * opts.scale()).FontSize(11).Sticky().Left(0).ZIndex(2).Background(c.Theme().Background)
								ui.Box(c).Grow(1).Height(16).Label("分组摘要 " + row.Label).Children(func() {
									x := float32((start - row.Axis.Start) / (row.Axis.End - row.Axis.Start) * 100)
									w := float32((end - start) / (row.Axis.End - row.Axis.Start) * 100)
									ui.Box(c).Absolute().LeftPercent(x).WidthPercent(w).Top(5).Height(8).Border(1, c.Theme().TextMuted).Radius(2)
								})
							})
						}
						if (*collapsed)[rowIndex] {
							return
						}
					}
					if gantt {
						for i, event := range row.Events {
							c.Key(i)
							mediaTimelineLane(c, row, []mediaTimeEvent{event}, true, viewport, scroll, opts, selected)
						}
					} else {
						mediaTimelineLane(c, row, row.Events, false, viewport, scroll, opts, selected)
					}
				})
			}
		})
	})
	// Keyboard changes follow the initial binding; adopt them before layout.
	viewport.TrackScroll(scroll)
}
func mediaTimelineLane(c *ui.Context, row mediaTimeRow, events []mediaTimeEvent, gantt bool, viewport ui.Element, scroll *ui.ScrollState, opts Options, selected **mediaTimeEvent) {
	s := opts.scale()
	tracks := 1
	if !gantt {
		for _, event := range events {
			tracks = max(tracks, event.Tracks)
		}
	}
	ui.Row(c).FillWidth().Gap(8 * s).AlignItems(ui.Center).Children(func() {
		metadata := ui.Column(c).Width(140*s).Shrink(0).Gap(4*s).Padding(6*s, 0)
		if gantt {
			metadata.Sticky().Left(0).ZIndex(2).Background(c.Theme().Background)
			if len(events) > 0 {
				metadata.Label("任务信息 " + events[0].Node.String("label"))
			}
		}
		metadata.Children(func() {
			label := row.Label
			if gantt && len(events) > 0 {
				label = events[0].Node.String("label")
			}
			ui.Text(c, label).FontSize(13 * s).FontWeight(550).FillWidth().Wrap()
			if gantt && len(events) > 0 {
				text := events[0].Node.String("start")
				if !events[0].Node.Bool("milestone") {
					text += " — " + events[0].Node.String("end")
				}
				ui.Text(c, text).FontSize(12 * s).FillWidth().TextColor(c.Theme().TextMuted).Wrap()
				if hint := events[0].Node.String("hint"); hint != "" {
					metadata.Tooltip(hint)
				}
			}
		})
		lane := ui.Box(c).Grow(1).Height((float32(tracks)*44 + 12) * s).Background(c.Theme().Surface.Alpha(.6)).Clip()
		lane.Draw(func(p *ui.Painter, r ui.Rect) {
			for _, tick := range mediaTimeTicks(row.Axis, r.W) {
				x := r.X + float32((tick-row.Axis.Start)/(row.Axis.End-row.Axis.Start))*r.W
				p.Line(x, r.Y, x, r.Y+r.H, s, c.Theme().Border.Alpha(.55))
			}
			p.Line(r.X, r.Y+r.H-s, r.X+r.W, r.Y+r.H-s, s, c.Theme().Border.Alpha(.45))
		})
		laneWidth, viewWidth := lane.Bounds().W, viewport.Bounds().W
		// The sticky metadata covers the first 140px of the viewport. In lane
		// coordinates its trailing edge is scroll.X minus only the 8px gap.
		visibleStart := max(0, scroll.X-8*s)
		visibleEnd := min(laneWidth, scroll.X+viewWidth-148*s)
		lane.Children(func() {
			for _, event := range events {
				if event.End < row.Axis.Start || event.Start > row.Axis.End {
					continue
				}
				start := max(0, min(100, (event.Start-row.Axis.Start)/(row.Axis.End-row.Axis.Start)*100))
				end := max(start, min(100, (event.End-row.Axis.Start)/(row.Axis.End-row.Axis.Start)*100))
				track := event.Track
				if gantt {
					track = 0
				}
				color := mediaEventColor(c, event.Node)
				label := event.Node.String("label")
				fullLabel := label + " " + event.Node.String("start") + " – " + event.Node.String("end")
				duration := mediaEventDuration(event, row.Axis)
				if progress, ok := event.Node.Number("progress"); ok {
					progress = max(0, min(100, progress))
					if progress >= 100 {
						duration = "✓ " + duration
					} else {
						duration += fmt.Sprintf(" · %.0f%%", progress)
					}
				}
				bar := ui.Box(c).Absolute().LeftPercent(float32(start)).Top((float32(track)*44 + 7) * s).
					WidthPercent(float32(end - start)).MinWidth(10 * s).Height(40 * s).Radius(8 * s).Clip().Focusable().Label(fullLabel).Tooltip(fullLabel)
				if gantt && !event.Node.Bool("milestone") {
					bar.Tooltip(fullLabel + " · " + duration)
				}
				active := *selected != nil && (*selected).Node.String("label") == event.Node.String("label") && (*selected).Start == event.Start
				fill := color.Alpha(.18)
				if active || bar.Hovered() {
					fill = color.Alpha(.19)
				}
				if bar.Pressed() {
					fill = color.Alpha(.25)
				}
				bar.Background(bar.AnimateColor("media:event", fill, ui.Animation{Duration: 140 * time.Millisecond, NonMotion: true})).Border(1, color.Alpha(.32))
				if event.Node.Bool("milestone") {
					bar.Width(28*s).Height(28*s).Top((float32(track)*44+13)*s).Background(ui.Transparent).Border(0, ui.Transparent)
					if start > 95 {
						bar.LeftPercent(100).Margin(0, 0, 0, -28*s)
					}
					bar.Draw(func(p *ui.Painter, r ui.Rect) {
						path := new(ui.Path).MoveTo(r.X+r.W/2, r.Y+4*s).LineTo(r.X+r.W-4*s, r.Y+r.H/2).
							LineTo(r.X+r.W/2, r.Y+r.H-4*s).LineTo(r.X+4*s, r.Y+r.H/2).Close()
						p.FillPath(path, color.Alpha(.18))
						p.StrokePath(path, 1.5*s, color)
					})
				} else {
					bar.Children(func() {
						if progress, ok := event.Node.Number("progress"); gantt && ok {
							amount := float32(max(0, min(100, progress)))
							if !c.Preferences().ReduceMotion {
								amount = bar.AnimateWith("media:progress", amount, 180*time.Millisecond, ui.EaseOut)
							}
							ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).WidthPercent(amount).Background(color.Alpha(.48)).IgnoreInput(true)
						}
						available := lane.Bounds().W*float32(end-start)/100 - 12*s
						fits := func(text string) bool {
							width, _ := c.MeasureText(0, ui.Span{Text: text, Size: 12 * s})
							return available >= width || lane.Bounds().W == 0
						}
						if gantt {
							textStart := float32(start)*laneWidth/100 + 6*s
							textWidth, _ := c.MeasureText(0, ui.Span{Text: duration, Size: 12 * s, Weight: 550, Features: "tnum"})
							// Hide the entire label when either edge is behind the
							// pinned task column or outside the horizontal viewport.
							if available >= textWidth && textStart >= visibleStart && textStart+textWidth <= visibleEnd {
								ui.Text(c, duration).FontSize(12*s).FontWeight(550).FontFeatures("tnum").TextColor(c.Theme().Text).Padding(11*s, 6*s).SingleLine().IgnoreInput(true)
							}
						} else {
							// Keep the complete interval visible when it fits; narrow
							// events still expose it through their label and tooltip.
							interval := event.Node.String("start") + "–" + event.Node.String("end")
							ui.Column(c).Padding(4*s, 6*s).Gap(2 * s).IgnoreInput(true).Children(func() {
								if fits(label) {
									ui.Text(c, label).FontSize(12 * s).LineHeight(1.2).FontWeight(550).TextColor(c.Theme().Text).SingleLine().IgnoreInput(true)
								}
								if fits(interval) {
									ui.Text(c, interval).FontSize(12 * s).LineHeight(1.2).FontFeatures("tnum").TextColor(c.Theme().Text).SingleLine().IgnoreInput(true)
								}
							})
						}
					})
				}
				kind := "schedule"
				if gantt {
					kind = "gantt"
				}
				if bar.Clicked() {
					mediaActivateEvent(kind, event, opts, selected)
				}
				if gantt && laneWidth > 0 && viewWidth > 0 {
					startPx, endPx := float32(start)*laneWidth/100, float32(end)*laneWidth/100
					if startPx > visibleEnd-8*s || endPx < visibleStart+8*s {
						left, icon := max(4*s, visibleStart+8*s), "left"
						if startPx > visibleEnd-8*s {
							left, icon = max(visibleStart+4*s, visibleEnd-110*s), "right"
						}
						if mediaButton(c, icon, event.Node.String("start"), "跳转到任务 "+label, "ghost", opts).Absolute().Left(left).Top(9 * s).MaxWidth(120 * s).Clicked() {
							// Center in the timeline area to the right of the sticky
							// metadata, then let the viewport adopt it before layout.
							scroll.X = max(0, min(scroll.MaxX, (startPx+endPx)/2-(viewWidth-148*s)/2))
						}
					}
				}
			}
			if pos, ok := mediaNowPosition(row); ok {
				ui.Box(c).Absolute().LeftPercent(pos).Top(0).Bottom(0).Width(s).Background(c.Theme().Accent.Alpha(.65)).IgnoreInput(true)
			}
		})
	})
}
func mediaEventDuration(event mediaTimeEvent, axis mediaTimeRange) string {
	minutes := event.End - event.Start
	if axis.Date {
		return fmt.Sprintf("%.0f天", minutes/1440)
	}
	if minutes >= 60 {
		return fmt.Sprintf("%g小时", minutes/60)
	}
	return fmt.Sprintf("%g分钟", minutes)
}
func mediaWeek(c *ui.Context, rows []mediaTimeRow, opts Options, selected **mediaTimeEvent) {
	ui.ScrollHorizontal(c).FillWidth().Scrollbars(true).Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			for rowIndex, row := range rows {
				c.Key(rowIndex)
				ui.Column(c).Width(180 * opts.scale()).Shrink(0).Gap(5).Children(func() {
					mediaTitle(c, row.Label, opts)
					ui.Text(c, mediaTimeLabel(row.Axis.Start, row.Axis)+" — "+mediaTimeLabel(row.Axis.End, row.Axis)).FontSize(11).TextColor(c.Theme().TextMuted)
					lane := ui.Box(c).FillWidth().Height(360*opts.scale()).Border(1, c.Theme().Border).Radius(4).Clip()
					lane.Children(func() {
						for tick := 0; tick <= 4; tick++ {
							ui.Box(c).Absolute().TopPercent(float32(tick) * 25).Left(0).Right(0).Height(1).Background(c.Theme().Border)
						}
						for _, event := range row.Events {
							if event.End < row.Axis.Start || event.Start > row.Axis.End {
								continue
							}
							start := max(0, min(100, (event.Start-row.Axis.Start)/(row.Axis.End-row.Axis.Start)*100))
							end := max(start, min(100, (event.End-row.Axis.Start)/(row.Axis.End-row.Axis.Start)*100))
							color := mediaEventColor(c, event.Node)
							bar := ui.Column(c).Absolute().LeftPercent(float32(event.Track)*100/float32(event.Tracks)).WidthPercent(100/float32(event.Tracks)).TopPercent(float32(start)).HeightPercent(float32(end-start)).MinHeight(22).Padding(4).Background(color.Alpha(.18)).Border(1, color.Alpha(.6)).Radius(4).Clip().Focusable().Label(event.Node.String("label"))
							bar.Children(func() {
								ui.Text(c, event.Node.String("label")).FontSize(11).SingleLine().IgnoreInput(true)
								ui.Text(c, event.Node.String("start")+"–"+event.Node.String("end")).FontSize(10).SingleLine().IgnoreInput(true)
							})
							if bar.Clicked() {
								mediaActivateEvent("schedule", event, opts, selected)
							}
						}
					})
				})
			}
		})
	})
}
