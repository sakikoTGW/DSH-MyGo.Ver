package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

func footerInk(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return labelCaption
	}
	return labelSecondary
}

// Reserve space for the context meter before laying out either statistic.
// Fall back to the existing compact readings together, then icons if needed.
// The detailed controls keep their complete accessible names and dialogs.
func (a *desktop) footerReadings(c *ui.Context, activity, usage []string) ([]string, []string) {
	measure := func(text string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: text, Size: 12})
		return w
	}
	const gap = 12
	const iconWidth = 8 + 14 + 8
	remaining := a.composerCardWidth(c) + gap
	if _, _, percent, known := a.sessionMeta.Context.Occupancy(); known {
		remaining -= gap + iconWidth + 6 + measure(fmt.Sprintf("%d%%", percent))
	}
	var summary, extra float32
	for _, group := range [][]string{activity, usage} {
		if len(group) == 0 {
			continue
		}
		remaining -= gap + iconWidth
		summary += 6 + measure(group[len(group)-1])
		if len(group) == 2 {
			extra += measure(group[0]) + 12 + measure("·")
		}
	}
	if summary > remaining {
		return nil, nil
	}
	if summary+extra > remaining {
		return activity[max(0, len(activity)-1):], usage[max(0, len(usage)-1):]
	}
	return activity, usage
}

// metadataFooter fills the official slot with the SDK's authoritative projection.
// Connection state is exposed as a status label; only actual usage is painted.
func (a *desktop) metadataFooter(c *ui.Context) {
	status, _ := a.statusText()
	compact := a.chatPreference("performanceUsage") == "compact"
	// The composer root pads 0 16 4 (InputBar.module.css:10), so the footer uses
	// the same 16px clearance on both sides to keep the two centered bands aligned.
	ui.Column(c).FillWidth().Height(28).Shrink(0).Padding(0, 16, 0, 16).AlignItems(ui.Center).Children(func() {
		// InputBar.module.css:13-29: the dock is one centered flex row (gap 12,
		// padding-top 4, min-height 22) holding the stat entries and the meter.
		ui.Row(c).Width(a.composerCardWidth(c)).MaxWidthPercent(100).MinHeight(22).
			Padding(4, 0, 0, 0).Gap(12).Justify(ui.Center).AlignItems(ui.Center).
			Role(ui.RoleStatus).Label(status).Children(func() {
			// Text comes from the client dictionaries through officialTemplate:
			// 'stats.counts' 「{turns} 轮 {steps} 步」, 'message.tokensPerSecond'
			// 「{tps} tok/s」, 'message.turnUsage.count' 「{count} tok」 and
			// 'stats.cacheHit' 「缓存命中 {percent}%」 (ui-chat/src/client/locale.ts).
			// StatsPills.tsx: composer statistics are two dock entries — activity
			// (gauge icon; counts and decode speed) and usage (database icon; token
			// total and cache hit) — each a 12/20 tertiary pill with 1px 8px
			// padding, 8px corners, a 6px separator dot, and 14px icons.
			// Performance mode "compact" keeps only speed and cache hit.
			turns, steps := int64(0), int64(0)
			speedValue := ""
			if activity := a.sessionMeta.Activity; activity != nil {
				if !compact {
					turns, steps = activity.Turns, activity.Steps
				}
				if speed, known := activity.DecodeSpeed(); known {
					precision := 0
					if speed < 10 {
						precision = 1
					}
					speedValue = fmt.Sprintf("%.*f", precision, speed)
				}
			}
			countsText := ""
			if !compact && (turns > 0 || steps > 0) {
				countsText = officialTemplate(c, "{turns} 轮 {steps} 步", "turns", fmt.Sprintf("%d", turns), "steps", fmt.Sprintf("%d", steps))
			}
			speedText := ""
			if speedValue != "" {
				speedText = officialTemplate(c, "{tps} tok/s", "tps", speedValue)
			}
			totalText, cacheText := "", ""
			if usage := a.sessionMeta.Usage; usage != nil {
				if total := usage.TotalTokens(); !compact && total > 0 {
					totalText = officialTemplate(c, "{count} tok", "count", compactTokenCount(total))
				}
				if ratio, known := usage.CacheHit(); known {
					cacheText = officialTemplate(c, "缓存命中 {percent}%", "percent", ratio)
				}
			}
			// Detailed mode makes each pill a button that opens its own dialog
			// (StatsPills.tsx:196-244 DialogPill); compact mode stays a plain span.
			ink := footerInk(c)
			statPill := func(statID, iconKey string, readings, visible []string) {
				if len(readings) == 0 {
					return
				}
				reading := strings.Join(readings, " · ")
				render := func() {
					glyph(c, iconKey, 14).TextColor(ink)
					for i, text := range visible {
						if i > 0 {
							appText(c, "·").FontSize(12).FixedLineHeight(20).TextColor(ink)
						}
						appText(c, text).FontSize(12).FixedLineHeight(20).TextColor(ink).SingleLine().MinWidth(0)
					}
				}
				if compact {
					row := ui.Row(c).AlignItems(ui.Center).Gap(6).Padding(1, 8).Radius(8)
					if len(visible) == 0 {
						row.Label(reading).Tooltip(reading)
					}
					row.Children(render)
					return
				}
				pill := ui.ButtonBase(c).Row().AlignItems(ui.Center).Gap(6).Padding(1, 8).Radius(8).
					Label(reading).Tooltip(reading).Cursor(ui.CursorPointer)
				if pill.Hovered() {
					pill.Background(c.Theme().SurfaceHover)
				}
				pill.Children(render)
				if pill.Clicked() {
					a.statDialog = statID
				}
			}
			activityReadings := make([]string, 0, 2)
			if countsText != "" {
				activityReadings = append(activityReadings, countsText)
			}
			if speedText != "" {
				activityReadings = append(activityReadings, speedText)
			}
			usageReadings := make([]string, 0, 2)
			if totalText != "" {
				usageReadings = append(usageReadings, totalText)
			}
			if cacheText != "" {
				usageReadings = append(usageReadings, cacheText)
			}
			activity, usage := a.footerReadings(c, activityReadings, usageReadings)
			statPill("activity", "gauge-outline-regular", activityReadings, activity)
			statPill("usage", "database-outline-regular", usageReadings, usage)
			// ContextMeter.tsx: the meter shares the dock row with the readings.
			a.contextMeter(c)
		})
	})
	a.statDialogView(c)
}
func compactTokenCount(value int64) string {
	if value >= 1000000 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(value)/1000000), ".0") + "M"
	}
	if value >= 1000 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(value)/1000), ".0") + "K"
	}
	return fmt.Sprintf("%d", value)
}
