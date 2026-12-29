package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestPocketQQDailyMetadata(t *testing.T) {
	body := []byte(`{"code":200,"songs":[
		{"mid":"TestTrack001","name":"  晨光  ","artist":"  小满 / 白露  ","url":"https://invalid.example","path":"unused"},
		{"mid":"TestTrack001","name":"重复"},
		{"mid":"../other/path","name":"错误标识"},
		{"mid":"TestTrack002","name":"  "},
		{"mid":"TestTrack002","name":"错误字段","artist":[]},
		{"mid":"TestTrack002","name":"异常\u0000标题"},
		{"mid":"TestTrack002","name":"暮色","artist":"白露"},
		null,42,{"mid":"TestTrack003","name":"无署名"}
	]}`)
	tracks, err := decodePocketQQDaily(body)
	want := []pocketTrack{
		pocketProviderTrack(pocketQQ, "TestTrack001", "晨光", "小满 / 白露"),
		pocketProviderTrack(pocketQQ, "TestTrack002", "暮色", "白露"),
		pocketProviderTrack(pocketQQ, "TestTrack003", "无署名", ""),
	}
	if err != nil || !slices.Equal(tracks, want) {
		t.Fatalf("got %+v, %v", tracks, err)
	}
}

func TestPocketQQDailyErrors(t *testing.T) {
	for _, code := range []int{301, 401} {
		body := fmt.Sprintf(`{"code":%d,"songs":"ignored"}`, code)
		if tracks, err := decodePocketQQDaily([]byte(body)); err != errPocketDailyAuth || tracks != nil {
			t.Fatalf("authorization code %d: got %v, %v", code, tracks, err)
		}
	}
	for i, body := range []string{
		"", `{"code":200,`, `{"code":503,"message":"private detail"}`,
		`{"code":200}`, `{"code":200,"songs":[]}`, `{"code":200,"songs":{}}`,
		`{"code":200,"songs":[{"mid":"bad","name":"无效"}]}`,
		`{"code":200,"songs":[{"mid":"TestTrack001","name":"晨光"}]} {}`,
	} {
		if tracks, err := decodePocketQQDaily([]byte(body)); err != errPocketDailyUnavailable || tracks != nil {
			t.Fatalf("case %d: got %v, %v", i, tracks, err)
		}
	}
}

func TestPocketQQDailyLimits(t *testing.T) {
	var body strings.Builder
	body.WriteString(`{"code":200,"songs":[{"mid":"TestTrack001","name":"首项"}`)
	for i := 1; i <= 35; i++ {
		fmt.Fprintf(&body, `,{"mid":"TestTrack%03d","name":"测试项%d"}`, i, i)
	}
	body.WriteString(`]}`)
	body.WriteString(strings.Repeat(" ", (2<<20)-body.Len()))
	got, err := decodePocketQQDaily([]byte(body.String()))
	if err != nil || len(got) != 30 || got[0].Title != "首项" || got[29].ID != "qq:TestTrack030" {
		t.Fatalf("got %d, %v", len(got), err)
	}
	body.WriteByte(' ')
	if got, err := decodePocketQQDaily([]byte(body.String())); err != errPocketDailyUnavailable || got != nil {
		t.Fatal("accepted an oversized response")
	}
}
