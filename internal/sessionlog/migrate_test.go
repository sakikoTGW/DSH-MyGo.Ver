package sessionlog

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// A log written by a newer release must open after the catalog version markers
// are lowered, and every other value must survive the rewrite unchanged.
func TestMigrateCatalogFactsPreservesPlainJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.v4.jsonl")
	rows := [][]byte{
		[]byte(`{"type":"session","version":4,"id":"session-plain","createdAt":1,"cwd":"E:\\work","isSeeded":false,"delegationDepth":0}`),
		[]byte(`{"type":"user/message","seq":0,"time":2,"data":{"id":"m1","role":"user","source":{"kind":"user"},"content":[{"type":"text","text":"保留历史"}]}}`),
		[]byte(`{"type":"subagent/catalog","seq":1,"time":3,"data":{"version":3,"childId":"child-1","childCreatedAt":4,"mode":"continuable","label":"子任务","name":"lead"}}`),
	}
	original := bytes.Join(rows, []byte("\n"))
	original = append(original, '\n')
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := MigrateCatalogFacts(path)
	if err != nil {
		t.Fatalf("migrate plain JSONL: %v", err)
	}
	if result.Rewritten != 1 {
		t.Fatalf("rewritten = %d, want the newer catalog fact", result.Rewritten)
	}
	migrated, err := Read(path)
	if err != nil {
		t.Fatalf("read migrated plain JSONL: %v", err)
	}
	if len(migrated.Rows) != 2 || !bytes.Contains(migrated.Rows[0], []byte("保留历史")) {
		t.Fatalf("migrated history lost rows: %+v", migrated)
	}
	backup, err := os.ReadFile(result.Backup)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(backup, original) {
		t.Fatal("the original plain JSONL backup changed")
	}
	encoded, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(encoded, []byte(`{"type":"session"`)) {
		t.Fatalf("plain JSONL migration changed the storage encoding: %x", encoded[:min(len(encoded), 8)])
	}
}

func TestMigrateCatalogFactsLowersOnlyTheVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.v4.jsonl.zstd")
	rows := []string{
		`{"type":"session","version":4,"id":"session-1","createdAt":1,"cwd":"E:\\work","isSeeded":false,"delegationDepth":0}`,
		`{"type":"user/message","seq":0,"time":10,"data":{"id":"m1","role":"user","source":{"kind":"user"},"content":[{"type":"text","text":"保留我"}]}}`,
		`{"type":"subagent/catalog","seq":1,"time":20,"data":{"version":3,"childId":"child-1","childCreatedAt":1796315768921,"mode":"continuable","label":"检查","name":"lead"}}`,
		`{"type":"subagent/catalog","seq":2,"time":30,"data":{"version":1,"childId":"child-2","childCreatedAt":5,"mode":"one-shot","label":"旧记录"}}`,
	}
	writeLog(t, path, rows)

	result, err := MigrateCatalogFacts(path)
	if err != nil {
		t.Fatal(err)
	}
	if result.Rewritten != 1 {
		t.Fatalf("rewritten = %d, want only the version 3 fact", result.Rewritten)
	}
	if _, err := os.Stat(result.Backup); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	migrated, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(migrated.Rows) != 3 {
		t.Fatalf("rows = %d, want the same three events", len(migrated.Rows))
	}
	var first map[string]json.RawMessage
	if err := json.Unmarshal(migrated.Rows[1], &first); err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err := json.Unmarshal(first["data"], &data); err != nil {
		t.Fatal(err)
	}
	if data["version"] != float64(1) || data["childId"] != "child-1" || data["mode"] != "continuable" ||
		data["label"] != "检查" || data["childCreatedAt"] != float64(1796315768921) {
		t.Fatalf("migrated fact lost fields: %v", data)
	}
	// The installed projection schema rejects unknown keys, so the newer
	// release's `name` must not survive the rewrite.
	if _, ok := data["name"]; ok {
		t.Fatalf("migrated fact kept an undeclared key: %v", data)
	}
	var second map[string]json.RawMessage
	if err := json.Unmarshal(migrated.Rows[2], &second); err != nil {
		t.Fatal(err)
	}
	var untouched map[string]any
	if err := json.Unmarshal(second["data"], &untouched); err != nil {
		t.Fatal(err)
	}
	if untouched["version"] != float64(1) || untouched["label"] != "旧记录" {
		t.Fatalf("an already readable fact changed: %v", untouched)
	}
	var userRow map[string]json.RawMessage
	if err := json.Unmarshal(migrated.Rows[0], &userRow); err != nil {
		t.Fatal(err)
	}
	var userData map[string]any
	if err := json.Unmarshal(userRow["data"], &userData); err != nil {
		t.Fatal(err)
	}
	if userData["id"] != "m1" {
		t.Fatalf("message row lost fields: %v", userData)
	}
	// A second run has nothing to lower and must not overwrite the first backup.
	if _, err := MigrateCatalogFacts(path); err == nil {
		t.Fatal("a second migration reported a rewrite")
	}
	original, err := os.ReadFile(result.Backup)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(original, []byte(`"version":1,"childId":"child-1"`)) {
		t.Fatal("the backup was overwritten with the migrated form")
	}
}

// The converted fact must satisfy the installed reader's rules, which tie the
// version to the mode: 2 <=> external, and 0 + unknown is invalid. A fixed
// "always version 1" rewrite would make an external fact illegal.
func TestCatalogVersionFollowsTheFactMode(t *testing.T) {
	cases := []struct {
		name    string
		fact    string
		want    float64
		rewrote bool
	}{
		{"continuable", `{"version":3,"childId":"c1","childCreatedAt":5,"mode":"continuable","label":"检查","name":"lead"}`, 1, true},
		{"one-shot", `{"version":3,"childId":"c2","childCreatedAt":5,"mode":"one-shot"}`, 1, true},
		{"external", `{"version":3,"childId":"c3","childCreatedAt":5,"mode":"external","label":"外部"}`, 2, true},
		{"unknown", `{"version":3,"childId":"c4","childCreatedAt":5,"mode":"unknown"}`, 1, true},
		{"continuable without label", `{"version":3,"childId":"c5","childCreatedAt":5,"mode":"continuable"}`, 3, false},
		{"unreadable mode", `{"version":3,"childId":"c6","childCreatedAt":5,"mode":"weird"}`, 3, false},
		{"named native", `{"version":3,"childId":"child","childCreatedAt":5,"mode":"continuable","name":"review","label":"检查"}`, 3, false},
		{"named external", `{"version":3,"childId":"child","childCreatedAt":5,"mode":"external","name":"verify-1"}`, 3, false},
		{"legacy zero", `{"version":0,"childId":"child","childCreatedAt":5,"mode":"one-shot"}`, 0, false},
		{"missing identity", `{"version":3,"mode":"one-shot"}`, 3, false},
		{"null label", `{"version":3,"childId":"child","childCreatedAt":5,"mode":"continuable","label":null}`, 3, false},
		{"already supported", `{"version":2,"childId":"c7","childCreatedAt":5,"mode":"external"}`, 2, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "session.v4.jsonl.zstd")
			writeLog(t, path, []string{
				`{"type":"session","version":4,"id":"session-1","createdAt":1,"cwd":"E:\\work","isSeeded":false,"delegationDepth":0}`,
				`{"type":"subagent/catalog","seq":0,"time":2,"data":` + tc.fact + `}`,
			})
			_, err := MigrateCatalogFacts(path)
			if tc.rewrote != (err == nil) {
				t.Fatalf("rewrite = %v (err %v), want %v", err == nil, err, tc.rewrote)
			}
			log, readErr := Read(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			var row map[string]json.RawMessage
			if err := json.Unmarshal(log.Rows[0], &row); err != nil {
				t.Fatal(err)
			}
			var data map[string]any
			if err := json.Unmarshal(row["data"], &data); err != nil {
				t.Fatal(err)
			}
			if data["version"] != tc.want {
				t.Fatalf("version = %v, want %v", data["version"], tc.want)
			}
			if !tc.rewrote {
				// Left alone on purpose: the fact has no mode the older rules can
				// express, so the kernel's own diagnostic stays the outcome.
				return
			}
			// Mirror the installed rule so a test cannot pass a fact the kernel
			// would still reject.
			if (data["version"] == float64(2)) != (data["mode"] == "external") {
				t.Fatalf("fact breaks 2 <=> external: %v", data)
			}
			if data["version"] == float64(0) && data["mode"] == "unknown" {
				t.Fatalf("fact breaks the version 0 / unknown rule: %v", data)
			}
			if data["mode"] == "continuable" && data["label"] == nil {
				t.Fatalf("continuable fact lost its label: %v", data)
			}
		})
	}
}

func TestCatalogNativeRowsSurviveMixedMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.v4.jsonl.zstd")
	rows := []string{
		`{"type":"session","version":4,"id":"test"}`,
		`{"type":"subagent/catalog","data":{"version":3, "childId":"a","childCreatedAt":0,"mode":"external","name":"review"}}`,
		`{"type":"subagent/catalog","data":{"version":0, "childId":"b","childCreatedAt":1,"mode":"continuable","label":"早期"}}`,
		`{"type":"subagent/catalog","data":{"version":5,"childId":"c","childCreatedAt":2,"mode":"future"}}`,
	}
	writeLog(t, path, rows)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateCatalogFacts(path); err == nil {
		t.Fatal("nothing convertible should have changed")
	}
	if raw, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, original) {
		t.Fatal("rewrote original frames")
	}
	writeLog(t, path, append(rows, `{"type":"subagent/catalog","data":{"version":1,"childId":"d","childCreatedAt":3,"mode":"one-shot","obsolete":true}}`, `{"type":"subagent/catalog","data":{"version":3,"childId":"e","childCreatedAt":4,"mode":"external","name":"keep","extra":true}}`))
	result, err := MigrateCatalogFacts(path)
	if err != nil || result.Rewritten != 2 {
		t.Fatalf("mixed migration: %+v %v", result, err)
	}
	log, err := Read(path)
	if err != nil || len(log.Rows) != 5 {
		t.Fatalf("mixed log: %+v %v", log, err)
	}
	for i, original := range rows[1:] {
		if string(log.Rows[i]) != original {
			t.Errorf("changed unrelated row %d: %s", i, log.Rows[i])
		}
	}
	if bytes.Contains(log.Rows[3], []byte("obsolete")) || bytes.Contains(log.Rows[4], []byte("extra")) || !bytes.Contains(log.Rows[4], []byte(`"name":"keep"`)) {
		t.Fatalf("strict projection: %s", log.Rows[3:])
	}
	rows[0] = `{"type":"session","version":3,"id":"test"}`
	legacy := filepath.Join(t.TempDir(), "session.v3.jsonl.zstd")
	writeLog(t, legacy, rows[:2])
	if _, err := MigrateCatalogFacts(legacy); err != nil {
		t.Fatal(err)
	}
	older, err := Read(legacy)
	if err != nil || len(older.Rows) != 1 || !bytes.Contains(older.Rows[0], []byte(`"version":2`)) || bytes.Contains(older.Rows[0], []byte(`"name"`)) {
		t.Fatalf("legacy fact: %v %v", older, err)
	}
}

func writeLog(t *testing.T, path string, rows []string) {
	t.Helper()
	var compressed bytes.Buffer
	for _, row := range rows {
		writer, err := zstd.NewWriter(&compressed)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(row + "\n")); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, compressed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
