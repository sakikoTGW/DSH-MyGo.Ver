package app

import (
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// browserPanelNormalizeIPv6Authority validates a bracketed, zone-free IPv6
// authority and serializes its address with WHATWG URL host formatting.
func browserPanelNormalizeIPv6Authority(authority string) (string, bool) {
	if !strings.HasPrefix(authority, "[") {
		return "", false
	}
	close := strings.IndexByte(authority, ']')
	if close < 0 {
		return "", false
	}
	literal, tail := authority[1:close], authority[close+1:]
	if literal == "" || strings.ContainsAny(literal, "%[]") || tail != "" && tail[0] != ':' || strings.ContainsAny(tail, "[]") {
		return "", false
	}
	address, err := netip.ParseAddr(literal)
	if err != nil || !address.Is6() || address.Zone() != "" {
		return "", false
	}
	return "[" + browserPanelFormatIPv6(address.As16()) + "]" + tail, true
}

func browserPanelFormatIPv6(raw [16]byte) string {
	var groups [8]uint16
	for i := range groups {
		groups[i] = uint16(raw[2*i])<<8 | uint16(raw[2*i+1])
	}
	bestStart, bestLength := -1, 0
	for i := 0; i < len(groups); {
		if groups[i] != 0 {
			i++
			continue
		}
		start := i
		for i < len(groups) && groups[i] == 0 {
			i++
		}
		if length := i - start; length >= 2 && length > bestLength {
			bestStart, bestLength = start, length
		}
	}
	format := func(values []uint16) string {
		parts := make([]string, len(values))
		for i, value := range values {
			parts[i] = strconv.FormatUint(uint64(value), 16)
		}
		return strings.Join(parts, ":")
	}
	if bestStart < 0 {
		return format(groups[:])
	}
	before := format(groups[:bestStart])
	after := format(groups[bestStart+bestLength:])
	switch {
	case before == "" && after == "":
		return "::"
	case before == "":
		return "::" + after
	case after == "":
		return before + "::"
	default:
		return before + "::" + after
	}
}

// browserPanelMigrateIPv6Host canonicalizes only an already parsed bracketed
// host. Callers retain the legacy URL roundtrip and unrelated-field guards.
func browserPanelMigrateIPv6Host(target *url.URL) bool {
	if !strings.HasPrefix(target.Host, "[") {
		return true
	}
	canonical, ok := browserPanelNormalizeIPv6Authority(target.Host)
	if !ok {
		return false
	}
	target.Host = canonical
	return true
}
