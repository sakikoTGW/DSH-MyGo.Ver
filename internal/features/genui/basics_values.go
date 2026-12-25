package genui

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

var basicsMetricPattern = regexp.MustCompile(`^([+\-−]?[\d.,]+(?:[eE][+\-]?\d+)?)\s*(.*)$`)
var basicsMetricGrouped = regexp.MustCompile(`^[+\-−]?\d{1,3}(?:,\d{3})+(?:\.\d+)?$`)

type basicsMetricParts struct {
	number, unit string
	target       float64
	decimals     int
	numeric      bool
}

func basicsSplitMetric(value string) basicsMetricParts {
	parts := basicsMetricParts{number: value}
	match := basicsMetricPattern.FindStringSubmatch(strings.TrimSpace(value))
	if len(match) == 0 {
		return parts
	}
	parts.number, parts.unit = match[1], match[2]
	plain := parts.number
	if strings.Contains(plain, ",") {
		if !basicsMetricGrouped.MatchString(plain) {
			return parts
		}
		plain = strings.ReplaceAll(plain, ",", "")
	}
	if strings.ContainsAny(plain, "eE") {
		return parts
	}
	n, err := strconv.ParseFloat(plain, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return parts
	}
	parts.target, parts.numeric = n, true
	if i := strings.IndexByte(plain, '.'); i >= 0 {
		parts.decimals = min(4, len(plain)-i-1)
	}
	return parts
}

type basicsMetricMotion struct {
	source string
	start  time.Time
}

// Only hero values count up. The view's clock makes this deterministic in a
// Tester and the desktop's reduced-motion preference applies from first mount.
func basicsMetric(c *ui.Context, owner ui.Element, source string, size float32, color ui.Color, animate bool, opts Options, unitScale ...float32) ui.Element {
	parts := basicsSplitMetric(source)
	number := parts.number
	if parts.numeric {
		value := parts.target
		if animate && !c.Preferences().ReduceMotion {
			motion := ui.Local(owner, "basics:metric", func() basicsMetricMotion { return basicsMetricMotion{source, c.Now()} })
			if motion.source != source {
				*motion = basicsMetricMotion{source, c.Now()}
			}
			progress := basicsClamp(float64(c.Now().Sub(motion.start))/(720*float64(time.Millisecond)), 0, 1)
			value = parts.target * (1 - math.Pow(1-progress, 3))
			if progress < 1 {
				c.AnimationFrame()
			}
		}
		number = strconv.FormatFloat(value, 'f', parts.decimals, 64)
	}
	if parts.unit == "" {
		return basicsInline(c, number, size, color, opts)
	}
	ratio, unitWeight := float32(.5), 600
	if len(unitScale) > 0 {
		ratio = unitScale[0]
		if ratio == .44 {
			unitWeight = 650
		}
	}
	gap := 3 * opts.scale()
	if ratio == .44 {
		gap = 4 * opts.scale()
	}
	root := ui.RichText(c).FontSize(size).TextColor(color).Wrap()
	root.Children(func() {
		basicsInline(c, number, size, color, opts)
		unitOpts := opts
		unitOpts.basics.inlineWeight = unitWeight
		basicsInlineUnit(c, parts.unit, size*ratio, c.Theme().TextMuted, unitOpts, gap).FontWeight(unitWeight)
	})
	return root
}
