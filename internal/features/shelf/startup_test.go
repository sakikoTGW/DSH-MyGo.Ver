package shelf

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestShelfStartupReadsOnlyHeader(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		snapshot := Default()
		snapshot.Hotkey = enabled
		snapshot.Items = Collection{{ID: "A", Kind: Text, Text: strings.Repeat("请不要在启动时加载内容", 1200), Pinned: true}}
		data, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		r := bytes.NewReader(data)
		if got := StartupHotkey(r); got != enabled || len(data)-r.Len() > 4096 {
			t.Fatal("unexpected startup read", got, len(data)-r.Len())
		}
	}
	for _, s := range []string{"", `{"version":1,"items":[{"hotkey":true}]}`, `{"hotkey":"true"}`, `[{"hotkey":true}]`} {
		if StartupHotkey(strings.NewReader(s)) {
			t.Fatal(s)
		}
	}
}
