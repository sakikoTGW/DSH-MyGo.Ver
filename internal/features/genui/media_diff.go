package genui

import "strings"

// mediaDiffRow preserves the official block's clipboard and collapsed-middle
// semantics independently of the native editor's interactive split layout.
// SourceLine always refers to the complete original side of the change, before
// context windows and the collapsed middle remove any rows from presentation.
type mediaDiffRow struct {
	Kind, Text              string
	ChangeIndex, SourceLine int
	UseOld                  bool
}

func mediaContentLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// The official primitive bounds the Myers edit search at 256 edits. Keep the
// same whole-fragment replacement fallback rather than losing large changes.
func mediaLineEdits(old, next []string) []mediaDiffRow {
	n, m := len(old), len(next)
	const limit = 256
	offset := limit + 1
	v := make([]int, 2*limit+3)
	trace := make([][]int, 0, limit+1)
	for d := 0; d <= limit; d++ {
		trace = append(trace, append([]int(nil), v...))
		for k := -d; k <= d; k += 2 {
			x := 0
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && old[x] == next[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x < n || y < m {
				continue
			}
			var reversed []mediaDiffRow
			x, y = n, m
			for step := d; step >= 0; step-- {
				previous := trace[step]
				k := x - y
				previousK := k - 1
				if k == -step || (k != step && previous[offset+k-1] < previous[offset+k+1]) {
					previousK = k + 1
				}
				px := previous[offset+previousK]
				py := px - previousK
				for x > px && y > py {
					reversed = append(reversed, mediaDiffRow{Kind: "context", Text: old[x-1]})
					x--
					y--
				}
				if step > 0 {
					if x == px {
						reversed = append(reversed, mediaDiffRow{Kind: "add", Text: next[y-1]})
						y--
					} else {
						reversed = append(reversed, mediaDiffRow{Kind: "del", Text: old[x-1]})
						x--
					}
				}
				x, y = px, py
			}
			rows := make([]mediaDiffRow, len(reversed))
			for i := range reversed {
				rows[len(reversed)-1-i] = reversed[i]
			}
			return rows
		}
	}
	rows := make([]mediaDiffRow, 0, n+m)
	for _, text := range old {
		rows = append(rows, mediaDiffRow{Kind: "del", Text: text})
	}
	for _, text := range next {
		rows = append(rows, mediaDiffRow{Kind: "add", Text: text})
	}
	return rows
}

func mediaDiffRows(changes []Node) []mediaDiffRow {
	var result []mediaDiffRow
	previousPath := ""
	for i, change := range changes {
		path := change.String("path")
		if i > 0 && path == previousPath {
			result = append(result, mediaDiffRow{Kind: "gap", Text: "⋯", ChangeIndex: i, SourceLine: -1})
		} else {
			result = append(result, mediaDiffRow{Kind: "path", Text: path, ChangeIndex: i, SourceLine: -1})
		}
		previousPath = path
		edits := mediaLineEdits(mediaContentLines(change.String("oldText")), mediaContentLines(change.String("newText")))
		oldLine, newLine := 0, 0
		for j := range edits {
			row := &edits[j]
			row.ChangeIndex = i
			row.SourceLine = newLine
			switch row.Kind {
			case "del":
				row.SourceLine, row.UseOld = oldLine, true
				oldLine++
			case "add":
				newLine++
			case "context":
				oldLine++
				newLine++
			}
		}
		start, end := -1, -1
		flush := func() {
			if start >= 0 {
				result = append(result, edits[start:end]...)
			}
		}
		for index, row := range edits {
			if row.Kind == "context" {
				continue
			}
			a, b := max(0, index-3), min(len(edits), index+4)
			if start < 0 {
				start, end = a, b
				continue
			}
			if a <= end {
				end = max(end, b)
				continue
			}
			flush()
			result = append(result, mediaDiffRow{Kind: "gap", Text: "⋯", ChangeIndex: i, SourceLine: -1})
			start, end = a, b
		}
		flush()
	}
	return result
}

func mediaDiffText(rows []mediaDiffRow) string {
	lines := make([]string, len(rows))
	for i, row := range rows {
		prefix := ""
		switch row.Kind {
		case "del":
			prefix = "- "
		case "add":
			prefix = "+ "
		case "context":
			prefix = "  "
		}
		lines[i] = prefix + row.Text
	}
	return strings.Join(lines, "\n")
}
