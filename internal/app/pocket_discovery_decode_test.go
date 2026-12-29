package app

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestPocketDiscoveryDecodeRows(t *testing.T) {
	body := []byte(`{"code":200,"items":[
		null,42,{"id":1,"title":"数字类型"},{"id":"0","title":"零"},{"id":"01","title":"前导零"},
		{"id":"1","title":" "},{"id":"1","title":"异常\u0000标题"},{"id":"1","title":"缺失","count":-1},
		{"id":"1","title":"  清晨  ","byline":"  测试频道  ","count":8,"cover":"http://p2.music.126.net/abcdefghijklmnopqrstuv==/123.jpg?secret=1"},
		{"id":"1","title":"重复"},{"id":"2","title":"异常字段","byline":[]},
		{"id":"2","title":"异常数量","count":1.5},{"id":"2","title":"午后","cover":"https://example.invalid/a.jpg"},
		{"id":"123456789012345678","title":"深夜","cover":"https://y.gtimg.cn/music/cover.jpg","url":"file:///ignored"}
	]}`)
	got, err := decodePocketDiscovery(body, pocketNetease, "playlist")
	want := []pocketDiscoveryItem{
		{ID: "1", Title: "清晨", Byline: "测试频道", Count: 8, Cover: "https://p2.music.126.net/abcdefghijklmnopqrstuv==/123.jpg?param=180y180"},
		{ID: "2", Title: "午后"},
		{ID: "123456789012345678", Title: "深夜"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
	got, err = decodePocketDiscovery(body, pocketQQ, "playlist")
	want[0].Cover, want[2].Cover = "", "https://y.gtimg.cn/music/cover.jpg"
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("QQ playlist got %+v, %v", got, err)
	}
	got, err = decodePocketDiscovery(body, pocketQQ, "radio")
	if err != nil || !slices.Equal(got, want[:2]) {
		t.Fatalf("QQ radio got %+v, %v", got, err)
	}
}

func TestPocketDiscoveryDecodeErrors(t *testing.T) {
	for _, code := range []int{301, 401} {
		body := fmt.Sprintf(`{"code":%d,"items":"ignored"}`, code)
		if got, err := decodePocketDiscovery([]byte(body), pocketQQ, "playlist"); got != nil || err != errPocketDailyAuth {
			t.Fatalf("code %d got %v, %v", code, got, err)
		}
	}
	for i, body := range []string{
		"", `{"code":200`, `{"code":503,"items":[{"id":"1","title":"失败"}]}`,
		`{"code":200}`, `{"code":200,"items":[]}`, `{"code":200,"items":{}}`,
		`{"code":200,"items":[{"id":"1/2","title":"非法"}]}`,
		`{"code":200,"items":[{"id":"1","title":"有效"}]} {}`,
	} {
		if got, err := decodePocketDiscovery([]byte(body), pocketNetease, "album"); got != nil || err != errPocketDailyUnavailable {
			t.Fatalf("case %d got %v, %v", i, got, err)
		}
	}
}

func TestPocketDiscoveryDecodeLimits(t *testing.T) {
	long := strings.Repeat("名", 513)
	var body strings.Builder
	fmt.Fprintf(&body, `{"code":200,"items":[{"id":"1","title":%q},{"id":"2","title":"简介过长","byline":%q}`, long, long)
	for i := 1; i <= 66; i++ {
		fmt.Fprintf(&body, `,{"id":"%d","title":"示例%d"}`, i, i)
	}
	body.WriteString(`]}`)
	body.WriteString(strings.Repeat(" ", (2<<20)-body.Len()))
	got, err := decodePocketDiscovery([]byte(body.String()), pocketNetease, "podcast")
	if err != nil || len(got) != 64 || got[0].Title != "示例1" || got[1].Title != "示例2" || got[63].ID != "64" {
		t.Fatalf("got %d items, %v", len(got), err)
	}
	body.WriteByte(' ')
	if got, err := decodePocketDiscovery([]byte(body.String()), pocketNetease, "podcast"); got != nil || err != errPocketDailyUnavailable {
		t.Fatal("accepted oversized response")
	}
}

func TestPocketDiscoveryLinks(t *testing.T) {
	body := []byte(`{"code":200,"items":[{"id":"42","title":"清晨","url":"https://invalid.example/"}]}`)
	for _, tc := range []struct{ source, kind, want string }{
		{pocketNetease, "playlist", "https://music.163.com/playlist?id=42"},
		{pocketNetease, "album", "https://music.163.com/album?id=42"},
		{pocketNetease, "podcast", "https://music.163.com/program?id=42"},
		{pocketNetease, "radio", "https://music.163.com/djradio?id=42"},
		{pocketQQ, "playlist", "https://y.qq.com/n/ryqq/playlist/42"},
		{pocketQQ, "radio", ""},
	} {
		items, err := decodePocketDiscovery(body, tc.source, tc.kind)
		if err != nil || len(items) != 1 || items[0].link(tc.source, tc.kind) != tc.want {
			t.Fatalf("%s %s got %+v, %v", tc.source, tc.kind, items, err)
		}
		if tc.kind == "playlist" {
			u, err := url.Parse(tc.want)
			ref, ok := parsePocketShare(u)
			if err != nil || !ok || !ref.playlist || ref.source != tc.source || ref.id != "42" {
				t.Fatalf("playlist cannot be re-imported: %s", tc.want)
			}
		}
	}
	for _, pair := range [][2]string{{"unknown", "playlist"}, {pocketQQ, "album"}, {pocketQQ, "podcast"}, {pocketNetease, "song"}} {
		items, err := decodePocketDiscovery(body, pair[0], pair[1])
		if err != errPocketDailyUnavailable || items != nil || (pocketDiscoveryItem{ID: "42"}).link(pair[0], pair[1]) != "" {
			t.Fatalf("unsupported pair accepted: %v", pair)
		}
	}
	for _, id := range []string{"", "0", "../42", "42&other=1", "42#more", strings.Repeat("9", 19)} {
		if (pocketDiscoveryItem{ID: id}).link(pocketQQ, "playlist") != "" {
			t.Fatalf("unsafe link generated for %q", id)
		}
	}
}

func TestPocketDiscoveryCoverURLs(t *testing.T) {
	for raw, want := range map[string]string{
		"http://p1.music.126.net/abcdefghijklmnopqrstuv==/42.jpg?param=30y30#private": "https://p1.music.126.net/abcdefghijklmnopqrstuv==/42.jpg?param=180y180",
		"https://Y.GTIMG.CN/music/photo_new/T002R300x300M000test.jpg?token=1":         "https://y.gtimg.cn/music/photo_new/T002R300x300M000test.jpg",
		"http://p.qpic.cn/qqmusic_cover/ZZ-abc_123/0":                                 "https://p.qpic.cn/qqmusic_cover/ZZ-abc_123/300",
		"https://p.qpic.cn/music_cover/abc/600?size=1":                                "https://p.qpic.cn/music_cover/abc/300",
		"https://qpic.y.qq.com/music_cover/abc!*/200#ignored":                         "https://qpic.y.qq.com/music_cover/abc!*/200",
	} {
		if got := pocketDiscoveryCover(raw); got != want || pocketDiscoveryCover(got) != want {
			t.Fatalf("cover %q got %q", raw, got)
		}
	}
	for _, raw := range []string{
		"//y.gtimg.cn/music/1.jpg", "file://y.gtimg.cn/music/1.jpg", "https://y.gtimg.cn:443/music/1.jpg",
		"https://user@y.gtimg.cn/music/1.jpg", "https://y.gtimg.cn.evil.invalid/music/1.jpg",
		"https://y.gtimg.cn/music/../1.jpg", "https://y.gtimg.cn/music/%2e%2e/1.jpg",
		"https://y.gtimg.cn/music/1.svg", "https://y.gtimg.cn/other/1.jpg",
		"https://qpic.cn/music_cover/abc/300", "https://other.qpic.cn/music_cover/abc/300",
		"https://p.qpic.cn/music_cover/abc/xyz", "https://p.qpic.cn/avatars/abc/300",
		"https://qpic.y.qq.com/qqmusic_cover/abc/300", "https://p1.music.126.net/nope/1.jpg",
		"https://y.gtimg.cn/music/" + strings.Repeat("a", 2048) + ".jpg",
	} {
		if got := pocketDiscoveryCover(raw); got != "" {
			t.Fatalf("unsafe cover accepted %q", got)
		}
	}
}
