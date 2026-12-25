//go:build windows

package app

import (
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"syscall"
	"unsafe"
)

// Preserve the existing transport for first-party music and CDN requests.
// Windows desktop proxy settings are not part of Go's ProxyFromEnvironment.
func init() {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return
	}
	tr := base.Clone()
	tr.Proxy = func(r *http.Request) (*url.URL, error) {
		if r.URL.Host != "api.bugpk.com" || os.Getenv("HTTPS_PROXY") != "" || os.Getenv("NO_PROXY") != "" {
			return http.ProxyFromEnvironment(r)
		}
		return pocketWindowsProxy(r.URL.Host), nil
	}
	pocketAudioTransport = tr
}

func pocketWindowsProxy(host string) *url.URL {
	p, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Internet Settings`)
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, p, 0, syscall.KEY_QUERY_VALUE, &key) != nil {
		return nil
	}
	defer syscall.RegCloseKey(key)
	var enabled, kind uint32
	size := uint32(4)
	name, _ := syscall.UTF16PtrFromString("ProxyEnable")
	if syscall.RegQueryValueEx(key, name, nil, &kind, (*byte)(unsafe.Pointer(&enabled)), &size) != nil || kind != syscall.REG_DWORD || enabled != 1 {
		return nil
	}
	read := func(field string) string {
		name, _ := syscall.UTF16PtrFromString(field)
		var n uint32
		if syscall.RegQueryValueEx(key, name, nil, &kind, nil, &n) != nil || kind != syscall.REG_SZ || n == 0 || n > 65536 {
			return ""
		}
		b := make([]uint16, (n+1)/2)
		if syscall.RegQueryValueEx(key, name, nil, &kind, (*byte)(unsafe.Pointer(&b[0])), &n) != nil {
			return ""
		}
		return syscall.UTF16ToString(b)
	}
	return pocketProxyForHost(host, read("ProxyServer"), read("ProxyOverride"))
}

func pocketProxyForHost(host, server, bypass string) *url.URL {
	for mask := range strings.SplitSeq(strings.ToLower(bypass), ";") {
		if ok, _ := path.Match(strings.TrimSpace(mask), host); ok {
			return nil
		}
	}
	for entry := range strings.SplitSeq(server, ";") {
		address := strings.TrimSpace(entry)
		if scheme, value, ok := strings.Cut(address, "="); ok {
			if !strings.EqualFold(scheme, "https") {
				continue
			}
			address = value
		}
		if address == "" {
			continue
		}
		if !strings.Contains(address, "://") {
			address = "http://" + address
		}
		u, err := url.Parse(address)
		if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" {
			return u
		}
	}
	return nil
}
