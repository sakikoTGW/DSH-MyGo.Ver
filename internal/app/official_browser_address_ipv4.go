package app

import (
	"net/url"
	"strconv"
	"strings"
)

// browserPanelNormalizeSpecialIPv4 applies the WHATWG special-IPv4 parser to
// domains whose final component is numeric. A numeric-looking invalid suffix
// is distinguished from a normal domain so callers can refuse it.
func browserPanelNormalizeSpecialIPv4(host string) (canonical string, special bool, valid bool) {
	if strings.Contains(host, ":") {
		return host, false, true
	}
	input := strings.TrimSuffix(host, ".")
	if input == "" {
		return host, false, true
	}
	parts := strings.Split(input, ".")
	last := parts[len(parts)-1]
	if _, ok := browserPanelParseIPv4Number(last); !ok && !browserPanelASCIIDecimal(last) {
		return host, false, true
	}
	if len(parts) > 4 {
		return "", true, false
	}
	numbers := make([]uint64, len(parts))
	for i, part := range parts {
		number, ok := browserPanelParseIPv4Number(part)
		if !ok {
			return "", true, false
		}
		numbers[i] = number
		if i < len(parts)-1 && number > 255 {
			return "", true, false
		}
	}
	lastLimit := uint64(1) << uint(8*(5-len(parts)))
	if numbers[len(numbers)-1] >= lastLimit {
		return "", true, false
	}
	address := numbers[len(numbers)-1]
	for i, number := range numbers[:len(numbers)-1] {
		address += number << uint(8*(3-i))
	}
	var octets [4]string
	for i := range octets {
		octets[i] = strconv.FormatUint((address>>uint(8*(3-i)))&0xff, 10)
	}
	return strings.Join(octets[:], "."), true, true
}

func browserPanelParseIPv4Number(component string) (number uint64, valid bool) {
	if component == "" {
		return 0, false
	}
	radix := uint64(10)
	if len(component) >= 2 && (component[:2] == "0x" || component[:2] == "0X") {
		radix, component = 16, component[2:]
	} else if len(component) >= 2 && component[0] == '0' {
		radix, component = 8, component[1:]
	}
	if component == "" {
		return 0, true
	}
	for i := 0; i < len(component); i++ {
		c := component[i]
		var digit uint64
		switch {
		case c >= '0' && c <= '9':
			digit = uint64(c - '0')
		case radix == 16 && c >= 'a' && c <= 'f':
			digit = uint64(c-'a') + 10
		case radix == 16 && c >= 'A' && c <= 'F':
			digit = uint64(c-'A') + 10
		default:
			return 0, false
		}
		if digit >= radix {
			return 0, false
		}
		if number > (^uint64(0)-digit)/radix {
			number = ^uint64(0)
		} else {
			number = number*radix + digit
		}
	}
	return number, true
}

func browserPanelASCIIDecimal(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

// Checkpoint migration runs only after the existing exact-URL and path/port
// guards. It rewrites a recognized numeric host while preserving its port.
func browserPanelMigrateSpecialIPv4(target *url.URL) bool {
	canonical, special, valid := browserPanelNormalizeSpecialIPv4(target.Hostname())
	if !valid {
		return false
	}
	if !special {
		return true
	}
	port := target.Port()
	target.Host = canonical
	if port != "" {
		target.Host += ":" + port
	}
	return true
}
