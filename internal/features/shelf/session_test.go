package shelf

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestShelfTypedSourcesRoundtrip(t *testing.T) {
	const secretID = "kept-local-session-id"
	sources := Collection{
		{Kind: Session, ID: "chat", Text: "方案评审", Origin: Origin{Project: "project", Session: secretID, Conversation: "方案评审"}},
		{Kind: Text, ID: "job", Text: "完成测试", Origin: Origin{Project: "project", Session: secretID, Job: "private-job-id", Role: "tool"}},
	}
	p := Item{ID: "prompt", Kind: Prompt, Name: "复查", Text: "请核对 " + Placeholder}.WithSources(sources)
	snapshot := Default()
	snapshot.Items = Collection{p}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	refs := loaded.Items[0].Sources()
	if len(refs) != 2 || refs[0].Origin.Session != secretID || refs[1].Origin.Job != "private-job-id" {
		t.Fatal(refs)
	}
	parts, err := Compose(Request{Items: refs, Instruction: p.Text, Quote: true})
	if err != nil || len(parts) != 3 || parts[1].Ref == nil || parts[1].Ref.Kind != Session {
		t.Fatal(parts, err)
	}
	for _, part := range parts {
		if strings.Contains(part.Text, secretID) || strings.Contains(part.Text, "private-job-id") {
			t.Fatal("local keys in quoted text")
		}
	}
	for _, invalid := range []Origin{{}, {Project: "p", Session: secretID}, {Project: "p", Session: "a\nb", Conversation: "方案评审"}, {Project: "p", Session: "a", Conversation: "方案评审", Job: "job"}} {
		copy := sources[0]
		copy.Origin = invalid
		if (Collection{copy}).Validate() == nil {
			t.Fatal("accepted damaged reference", invalid)
		}
	}
}
