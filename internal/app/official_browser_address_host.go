package app

import (
	"net/url"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// WHATWG domain-to-ASCII uses nontransitional UTS #46 without STD3, hyphen or
// DNS-length checks. Keep its joiner and bidirectional-label validation.
var browserHostIDNA = idna.New(
	idna.MapForLookup(), idna.Transitional(false), idna.StrictDomainName(false),
	idna.CheckHyphens(false), idna.VerifyDNSLength(false), idna.BidiRule(),
)

// browserPanelNormalizeHostInput converts only an HTTP(S) domain authority.
// Decode host escapes before net/url, which rejects escaped ASCII host bytes;
// credentials, port, path, query and fragment retain their own parsing rules.
func browserPanelNormalizeHostInput(value string) (string, bool) {
	separator := strings.Index(value, "://")
	if separator < 0 || value[:separator] != "http" && value[:separator] != "https" {
		return value, true
	}
	start, end := separator+3, len(value)
	if suffix := strings.IndexAny(value[start:], "/?#"); suffix >= 0 {
		end = start + suffix
	}
	authority := value[start:end]
	hostStart := strings.LastIndexByte(authority, '@') + 1
	hostPort := authority[hostStart:]
	if strings.HasPrefix(hostPort, "[") {
		normalized, ok := browserPanelNormalizeIPv6Authority(hostPort)
		if !ok {
			return "", false
		}
		return value[:start] + authority[:hostStart] + normalized + value[end:], true
	}
	domain, port, hasPort := strings.Cut(hostPort, ":")
	decoded, err := url.PathUnescape(domain)
	if err != nil || !utf8.ValidString(decoded) || browserPanelForbiddenDomain(decoded) {
		return "", false
	}
	for _, label := range strings.Split(strings.ToLower(decoded), ".") {
		if label == "xn--" {
			return "", false
		}
	}
	ascii, err := browserHostIDNA.ToASCII(decoded)
	if err != nil || ascii == "" || browserPanelForbiddenDomain(ascii) {
		return "", false
	}
	ipv4, special, valid := browserPanelNormalizeSpecialIPv4(ascii)
	if !valid {
		return "", false
	}
	if special {
		ascii = ipv4
	}
	if hasPort {
		ascii += ":" + port
	}
	return value[:start] + authority[:hostStart] + ascii + value[end:], true
}

func browserPanelForbiddenDomain(value string) bool {
	return strings.ContainsFunc(value, func(r rune) bool {
		return r <= 0x20 || r == 0x7f || strings.ContainsRune("#%/:<>?@[\\]^|", r)
	})
}

// Earlier native checkpoints escaped Unicode host bytes. Migrate those domains
// only after the existing saved-URL roundtrip checks; leave ASCII checks intact.
func browserPanelMigrateInternationalHost(target *url.URL) bool {
	if !strings.ContainsFunc(target.Hostname(), func(r rune) bool { return r >= utf8.RuneSelf }) {
		return true
	}
	normalized, ok := browserPanelNormalizeHostInput(target.String())
	if !ok {
		return false
	}
	parsed, err := url.Parse(normalized)
	if err != nil {
		return false
	}
	target.Host = parsed.Host
	return true
}
