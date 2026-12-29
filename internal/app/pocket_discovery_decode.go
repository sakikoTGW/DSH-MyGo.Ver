package app

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type pocketDiscoveryItem struct {
	ID      string `json:"id"`
	AudioID string `json:"audioId,omitempty"`
	Title   string `json:"title"`
	Byline  string `json:"byline"`
	Cover   string `json:"cover"`
	Count   int    `json:"count"`
}

// Only known provider/kind pairs are accepted. QQ radio has a native detail
// page but no external destination. Never trust a URL from a discovery row.
var pocketDiscoveryPages = map[[2]string]string{
	{pocketNetease, "playlist"}: "https://music.163.com/playlist?id=",
	{pocketNetease, "album"}:    "https://music.163.com/album?id=",
	{pocketNetease, "podcast"}:  "https://music.163.com/program?id=",
	{pocketNetease, "radio"}:    "https://music.163.com/djradio?id=",
	{pocketQQ, "playlist"}:      "https://y.qq.com/n/ryqq/playlist/",
	{pocketQQ, "radio"}:         "",
}

func (item pocketDiscoveryItem) link(source, kind string) string {
	prefix := pocketDiscoveryPages[[2]string{source, kind}]
	if prefix == "" || !pocketNumber.MatchString(item.ID) {
		return ""
	}
	return prefix + item.ID
}

func decodePocketDiscovery(body []byte, source, kind string) ([]pocketDiscoveryItem, error) {
	if _, ok := pocketDiscoveryPages[[2]string{source, kind}]; !ok || len(body) == 0 || len(body) > 2<<20 {
		return nil, errPocketDailyUnavailable
	}
	var reply struct {
		Code  int            `json:"code"`
		Items jsontext.Value `json:"items"`
	}
	if json.Unmarshal(body, &reply) != nil {
		return nil, errPocketDailyUnavailable
	}
	if reply.Code == 301 || reply.Code == 401 {
		return nil, errPocketDailyAuth
	}
	if reply.Code != 200 || reply.Items.Kind() != '[' {
		return nil, errPocketDailyUnavailable
	}

	d := jsontext.NewDecoder(bytes.NewReader(reply.Items))
	if _, err := d.ReadToken(); err != nil {
		return nil, errPocketDailyUnavailable
	}
	coverURL := pocketDiscoveryNeteaseCover
	if source == pocketQQ {
		coverURL = pocketDiscoveryQQCover
	}
	var items []pocketDiscoveryItem
	seen := make(map[string]bool)
	for len(items) < 64 && d.PeekKind() != ']' {
		row, err := d.ReadValue()
		if err != nil {
			return nil, errPocketDailyUnavailable
		}
		var item pocketDiscoveryItem
		if json.Unmarshal(row, &item) != nil || !pocketNumber.MatchString(item.ID) || seen[item.ID] ||
			item.Count < 0 || item.Count > 1<<31-1 || !validPocketDiscoveryText(item.Title) || !validPocketDiscoveryText(item.Byline) {
			continue
		}
		// The QQ radio detail method only accepts IDs up to 15 digits.
		if source == pocketQQ && kind == "radio" && len(item.ID) > 15 {
			continue
		}
		item.Title, item.Byline = strings.TrimSpace(item.Title), strings.TrimSpace(item.Byline)
		if kind != "podcast" || source != pocketNetease || !pocketNumber.MatchString(item.AudioID) {
			item.AudioID = ""
		}
		if item.Title == "" {
			continue
		}
		item.Cover = coverURL(item.Cover)
		seen[item.ID] = true
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, errPocketDailyUnavailable
	}
	return items, nil
}

func validPocketDiscoveryText(text string) bool {
	return utf8.RuneCountInString(text) <= 512 && strings.IndexFunc(text, unicode.IsControl) < 0 &&
		!strings.ContainsAny(text, "\u2028\u2029") && !strings.Contains(text, "://")
}

// Rebuild public thumbnail URLs without credentials, query strings or fragments.
func pocketDiscoveryCover(raw string) string {
	if cover := pocketDiscoveryNeteaseCover(raw); cover != "" {
		return cover
	}
	return pocketDiscoveryQQCover(raw)
}

func pocketDiscoveryNeteaseCover(raw string) string {
	if cover := pocketCloudPictureURL(raw); cover != "" {
		base, _, _ := strings.Cut(cover, "?")
		return base + "?param=180y180"
	}
	return ""
}

var (
	pocketDiscoveryGTImage = regexp.MustCompile(`^/music/(?:[A-Za-z0-9_~!.*-]+/)*[A-Za-z0-9_~!.*-]+\.(?i:jpe?g|png|webp)$`)
	pocketDiscoveryQPic    = regexp.MustCompile(`^/(?:music_cover|qqmusic_[A-Za-z0-9_-]+)/(?:[A-Za-z0-9_~!.*-]+/)+[0-9]{1,4}$`)
)

func pocketDiscoveryQQCover(raw string) string {
	if raw == "" || len(raw) > 2048 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || strings.Contains(u.RawPath, "%") ||
		path.Clean(u.Path) != u.Path {
		return ""
	}
	host := strings.ToLower(u.Host)
	switch host {
	case "y.gtimg.cn":
		if !pocketDiscoveryGTImage.MatchString(u.Path) {
			return ""
		}
	case "p.qpic.cn", "qpic.y.qq.com":
		if !pocketDiscoveryQPic.MatchString(u.Path) || (host == "qpic.y.qq.com" && !strings.HasPrefix(u.Path, "/music_cover/")) {
			return ""
		}
		switch path.Base(u.Path) {
		case "180", "200", "240", "256", "300":
		default:
			u.Path = path.Dir(u.Path) + "/300"
		}
	default:
		return ""
	}
	return "https://" + host + u.Path
}
