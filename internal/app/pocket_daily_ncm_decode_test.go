package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestDecodePocketNeteaseDailyMetadata(t *testing.T) {
	body := []byte(`{"code":200,"data":{"dailySongs":[
		{"id":914000000000000001,"name":"  无人信箱 A  ","ar":[{"name":" 甲组 "},{"name":""},{"name":"乙组"}],
		 "url":"https://example.invalid/private","path":"unused","album":{"name":"未公开备注"}},
		{"id":"914000000000000001","name":"同一编号的第二份"},
		{"id":"7","name":"虚构样本 B","artists":[{"name":"丙组"}]},
		{"id":8,"name":"虚构样本 C"}
	],"private":"不应返回"}}`)
	got, err := decodePocketNeteaseDaily(body)
	want := []pocketTrack{
		pocketProviderTrack(pocketNetease, "914000000000000001", "无人信箱 A", "甲组 / 乙组"),
		pocketProviderTrack(pocketNetease, "7", "虚构样本 B", "丙组"),
		pocketProviderTrack(pocketNetease, "8", "虚构样本 C", ""),
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestDecodePocketNeteaseDailyRejectsInvalidRows(t *testing.T) {
	body := []byte(`{"code":200,"data":{"dailySongs":[
		null,42,{"id":-2,"name":"负值"},{"id":0,"name":"零"},
		{"id":5.1,"name":"小数"},{"id":1e4,"name":"指数"},
		{"id":"12?extra","name":"附带参数"},{"id":"012","name":"前导零"},
		{"id":13,"name":"  "},{"id":13,"name":"控制\u0000字符"},
		{"id":13,"name":"无效歌手","ar":[{"name":"甲\n乙"}]},
		{"id":13,"name":"无效结构","ar":false},
		{"id":13,"name":"有效样本"}
	]}}`)
	got, err := decodePocketNeteaseDaily(body)
	if err != nil || len(got) != 1 || got[0].ID != "netease:13" || got[0].Title != "有效样本" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestDecodePocketNeteaseDailyErrors(t *testing.T) {
	for _, code := range []int{301, 401} {
		input := fmt.Sprintf(`{"code":%d,"message":"隐私字段","data":"仅用于测试"}`, code)
		if got, err := decodePocketNeteaseDaily([]byte(input)); err != errPocketDailyAuth || got != nil {
			t.Fatalf("code %d: got %+v, %v", code, got, err)
		}
	}
	for i, input := range []string{
		"", `{"code":200,`, `{"code":500,"message":"隐私字段"}`, `{"code":200}`,
		`{"code":200,"data":{"dailySongs":[]}}`,
		`{"code":200,"data":{"dailySongs":{"id":1,"name":"结构不符"}}}`,
		`{"code":200,"data":{"recommend":[{"id":5,"name":"非日推"}]}}`,
		`{"code":200,"data":{"dailySongs":[{"id":-1,"name":"无效样本"}]}}`,
		`{"code":200,"data":{"dailySongs":[{"id":1,"name":"样本"}]}} {}`,
		`{"code":200,"data":{"dailySongs":[{"id":1,"name":"样本"}]},"extra":"` + strings.Repeat("x", 2<<20) + `"}`,
	} {
		if got, err := decodePocketNeteaseDaily([]byte(input)); err != errPocketDailyUnavailable || got != nil {
			t.Fatalf("case %d: got %+v, %v", i, got, err)
		}
	}
}

func TestDecodePocketNeteaseDailyLimit(t *testing.T) {
	var body strings.Builder
	body.WriteString(`{"code":200,"data":{"dailySongs":[{"id":1,"name":"首项"}`)
	for i := 1; i <= 35; i++ {
		fmt.Fprintf(&body, `,{"id":%d,"name":"测试项%d"}`, i, i)
	}
	body.WriteString(`]}}`)
	got, err := decodePocketNeteaseDaily([]byte(body.String()))
	if err != nil || len(got) != 30 || got[0].Title != "首项" || got[29].ID != "netease:30" {
		t.Fatalf("got %d, %v", len(got), err)
	}
}
