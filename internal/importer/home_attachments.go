package importer

import (
	"fmt"
	"path/filepath"
)

// CopyAttachmentStore repairs the attachment store left in a legacy home after
// its sessions were moved elsewhere. It copies only the three durable attachment
// trees, keeps existing target files, and never copies request caches or logs.
// The count is the number of store trees to which this call added files.
func CopyAttachmentStore(sourceHome, target string) (int, error) {
	copied := 0
	for _, name := range []string{"objects", "file-objects", "files"} {
		rel := filepath.Join("attachments", "v1", name)
		_, added, err := copyTreeIfExists(sourceHome, target, rel)
		if err != nil {
			return copied, fmt.Errorf("copy attachment store %s: %w", name, err)
		}
		if added {
			copied++
		}
	}
	return copied, nil
}
