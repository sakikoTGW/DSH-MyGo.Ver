package app

import "strings"

type browserAddressSuffix struct {
	query, fragment       string
	hasQuery, hasFragment bool
}

// browserPanelSplitSuffix retains empty delimiters and undecoded percent bytes.
func browserPanelSplitSuffix(value string) (string, browserAddressSuffix) {
	beforeFragment, fragment, hasFragment := strings.Cut(value, "#")
	base, query, hasQuery := strings.Cut(beforeFragment, "?")
	return base, browserAddressSuffix{query: query, fragment: fragment, hasQuery: hasQuery, hasFragment: hasFragment}
}

func (suffix browserAddressSuffix) appendTo(base string) string {
	var result strings.Builder
	result.Grow(len(base) + len(suffix.query) + len(suffix.fragment) + 2)
	result.WriteString(base)
	if suffix.hasQuery {
		result.WriteByte('?')
		result.WriteString(browserPanelEncodeSuffix(suffix.query, false))
	}
	if suffix.hasFragment {
		result.WriteByte('#')
		result.WriteString(browserPanelEncodeSuffix(suffix.fragment, true))
	}
	return result.String()
}

// browserPanelEncodeSuffix follows the HTTP(S) special-query or fragment encode
// set. Existing escapes, including malformed percent sequences, stay verbatim.
func browserPanelEncodeSuffix(value string, fragment bool) string {
	const hex = "0123456789ABCDEF"
	var result strings.Builder
	result.Grow(len(value))
	for i := 0; i < len(value); i++ {
		b := value[i]
		if b == '\t' || b == '\n' || b == '\r' {
			continue
		}
		if b <= 0x20 || b >= 0x7f || b == '"' || b == '<' || b == '>' || fragment && b == '`' || !fragment && b == '\'' {
			result.WriteByte('%')
			result.WriteByte(hex[b>>4])
			result.WriteByte(hex[b&15])
		} else {
			result.WriteByte(b)
		}
	}
	return result.String()
}
