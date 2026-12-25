package genui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
)

// regexp2's compiled charset keys use UTF-8 strings. Raw surrogate runes all
// become U+FFFD in those keys, so distinct official twitter-text emoji branches
// can alias. Encode each UTF-16 surrogate as its own supplementary private-use
// scalar in both the expression and input. The mapping is injective: original
// supplementary characters first become two UTF-16 units. Other code units,
// including every ECMAScript word, whitespace and case-folding character, stay
// unchanged. This changes representation only, not twitter-text's expression.
func advancedTwitterUnit(unit rune) rune {
	if unit >= 0xd800 && unit <= 0xdfff {
		return 0xf0000 + unit - 0xd800
	}
	return unit
}

func advancedTwitterUnits(input string) []rune {
	encoded := utf16.Encode([]rune(input))
	units := make([]rune, len(encoded))
	for i, unit := range encoded {
		units[i] = advancedTwitterUnit(rune(unit))
	}
	return units
}

type advancedTwitterRegexToken struct {
	raw     string
	value   rune
	literal bool
	dash    bool
}

func advancedTwitterRegexTokenAt(source []rune, start int, inClass bool) (advancedTwitterRegexToken, int) {
	value := source[start]
	if value != '\\' || start+1 == len(source) {
		return advancedTwitterRegexToken{raw: string(value), value: value, literal: true, dash: value == '-'}, start + 1
	}
	end := start + 2
	kind := source[start+1]
	literal := true
	switch kind {
	case 'u', 'x':
		digits := 4
		if kind == 'x' {
			digits = 2
		}
		if end+digits <= len(source) {
			if decoded, err := strconv.ParseUint(string(source[end:end+digits]), 16, 32); err == nil {
				value = rune(decoded)
				end += digits
			} else {
				literal = false
			}
		} else {
			literal = false
		}
	case 'n':
		value = '\n'
	case 'r':
		value = '\r'
	case 't':
		value = '\t'
	case 'f':
		value = '\f'
	case 'v':
		value = '\v'
	case 'b':
		value, literal = '\b', inClass
	case '0':
		value = 0
		for end < len(source) && end < start+4 && source[end] >= '0' && source[end] <= '7' {
			value = value*8 + source[end] - '0'
			end++
		}
	case 'c':
		if end < len(source) && (source[end] >= 'A' && source[end] <= 'Z' || source[end] >= 'a' && source[end] <= 'z') {
			value = source[end] % 32
			end++
		} else {
			literal = false
		}
	default:
		value = kind
		literal = !strings.ContainsRune("dDsSwWB123456789pPk", kind)
	}
	return advancedTwitterRegexToken{raw: string(source[start:end]), value: value, literal: literal}, end
}

func advancedTwitterRegexRune(value rune) string {
	value = advancedTwitterUnit(value)
	if value <= 0xffff {
		return fmt.Sprintf(`\u%04x`, value)
	}
	return string(value)
}

func advancedTwitterRegexRange(a, b rune) string {
	var result strings.Builder
	appendRange := func(first, last rune) {
		if first > last {
			return
		}
		result.WriteString(advancedTwitterRegexRune(first))
		if first != last {
			result.WriteByte('-')
			result.WriteString(advancedTwitterRegexRune(last))
		}
	}
	appendRange(a, min(b, 0xd7ff))
	appendRange(max(a, 0xd800), min(b, 0xdfff))
	appendRange(max(a, 0xe000), b)
	return result.String()
}

func advancedTwitterRegexSource(source string) string {
	// Literal non-BMP characters also have two UTF-16 units in a non-u JS regexp.
	encoded := utf16.Encode([]rune(source))
	units := make([]rune, len(encoded))
	for i, unit := range encoded {
		units[i] = rune(unit)
	}
	var result strings.Builder
	for i := 0; i < len(units); {
		if units[i] != '[' {
			token, next := advancedTwitterRegexTokenAt(units, i, false)
			if token.literal && token.value >= 0xd800 && token.value <= 0xdfff {
				result.WriteRune(advancedTwitterUnit(token.value))
			} else {
				result.WriteString(token.raw)
			}
			i = next
			continue
		}
		result.WriteByte('[')
		i++
		if i < len(units) && units[i] == '^' {
			result.WriteByte('^')
			i++
		}
		var tokens []advancedTwitterRegexToken
		for i < len(units) && units[i] != ']' {
			token, next := advancedTwitterRegexTokenAt(units, i, true)
			tokens = append(tokens, token)
			i = next
		}
		for j := 0; j < len(tokens); j++ {
			token := tokens[j]
			if j+2 < len(tokens) && token.literal && tokens[j+1].dash && tokens[j+2].literal {
				last := tokens[j+2]
				if token.value <= last.value && token.value <= 0xdfff && last.value >= 0xd800 {
					result.WriteString(advancedTwitterRegexRange(token.value, last.value))
				} else {
					result.WriteString(token.raw + "-" + last.raw)
				}
				j += 2
			} else if token.literal && token.value >= 0xd800 && token.value <= 0xdfff {
				result.WriteRune(advancedTwitterUnit(token.value))
			} else {
				result.WriteString(token.raw)
			}
		}
		if i < len(units) {
			result.WriteByte(']')
			i++
		}
	}
	return result.String()
}
