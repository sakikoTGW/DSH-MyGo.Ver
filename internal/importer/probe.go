package importer

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"dsh-mygo/internal/sessionlog"
	"github.com/klauspost/compress/zstd"
)

// Versions are the format versions one session log declares. They are what
// decides whether another DSH build can read the log: the header version for the
// envelope, and the subagent catalog version for the folded catalog fact.
type Versions struct {
	// Header is the version of the session header record.
	Header int
	// Catalog is the highest subagent/catalog version in the log, or 0 when the
	// log carries no catalog fact.
	Catalog int
	// Complete is false when the scan stopped before the end of the log, so a
	// later catalog fact could have been missed.
	Complete bool
}

// ProbeVersions reads one session log and reports its declared versions. A key
// fact about these logs: the catalog can appear anywhere, so a header-only read
// cannot answer the question. The whole decoded log is scanned unless the
// context is cancelled.
func ProbeVersions(ctx context.Context, logPath string) (Versions, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return Versions{}, err
	}
	defer file.Close()

	var reader io.Reader = file
	if strings.HasSuffix(logPath, ".zstd") {
		decoder, err := zstd.NewReader(reader)
		if err != nil {
			return Versions{}, fmt.Errorf("open zstd %s: %w", logPath, err)
		}
		defer decoder.Close()
		reader = decoder
	}

	versions := Versions{Complete: true}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64<<10), sessionlog.MaxRowBytes)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			versions.Complete = false
			return versions, nil
		}
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var row struct {
			Type    string          `json:"type"`
			Version int             `json:"version"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			continue
		}
		switch row.Type {
		case "session":
			if versions.Header == 0 {
				versions.Header = row.Version
			}
		case "subagent/catalog":
			var data struct {
				Version int `json:"version"`
			}
			if err := json.Unmarshal(row.Data, &data); err == nil && data.Version > versions.Catalog {
				versions.Catalog = data.Version
			}
		}
	}
	if err := scanner.Err(); err != nil {
		// A damaged tail is common after a crash; the versions found before it
		// still describe the log, so report them and mark the scan incomplete.
		versions.Complete = false
	}
	return versions, nil
}

// Risk explains why a log may not open in a home that expects a newer format.
type Risk struct {
	// Log is the session log the finding belongs to.
	Log string
	// Reason names the mismatch in user terms.
	Reason string
}

// Assess compares the versions a log declares with the versions the target home
// supports. A catalog older than the target's current version is a historical
// format the target still migrates (0.2.2 reads catalog 0..3), so only a catalog
// the target is older than is a real risk. The same holds for the header.
func Assess(versions Versions, logPath string, targetHeader, targetCatalog int) (Risk, bool) {
	if targetHeader > 0 && versions.Header > targetHeader {
		return Risk{Log: logPath, Reason: fmt.Sprintf("header v%d > target v%d", versions.Header, targetHeader)}, true
	}
	if versions.Catalog > 0 && targetCatalog > 0 && versions.Catalog > targetCatalog {
		return Risk{Log: logPath, Reason: fmt.Sprintf("catalog v%d > target v%d", versions.Catalog, targetCatalog)}, true
	}
	return Risk{}, false
}
