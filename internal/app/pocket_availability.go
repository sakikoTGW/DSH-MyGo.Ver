package app

import (
	"encoding/json/v2"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"dsh-mygo/internal/features/shelf"
)

// Only stable catalog IDs go on disk. A missing key means "not checked";
// use an explicit value for misses so damaged/null JSON cannot hide a song.
const pocketNoRecording = "-"

// Earlier indexes matched QQ's abbreviated name and could also remember
// transient service failures as misses. Keep unrelated and direct hits.
const pocketMatchVersion = "3"

var pocketMetadataKey = regexp.MustCompile(`^metadata:[0-9a-f]{32}$`)

type pocketAvailability struct {
	files *shelfFiles

	mu      sync.RWMutex
	catalog map[string]string
	local   map[string]*pocketFileCheck
	version uint64

	writeMu sync.Mutex
	saved   uint64
}

type pocketFileCheck struct {
	info     os.FileInfo
	playable bool
}

func (a *pocketAvailability) path() (string, error) {
	if a.files == nil || a.files.dir == "" {
		return "", nil
	}
	if !a.files.safeLayout() {
		return "", shelf.ErrStorage
	}
	path := filepath.Join(a.files.dir, "pocket-availability.json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", shelf.ErrStorage
	}
	return path, nil
}

func loadPocketAvailability(f *shelfFiles) *pocketAvailability {
	a := &pocketAvailability{
		files:   f,
		catalog: make(map[string]string),
		local:   make(map[string]*pocketFileCheck),
	}
	path, err := a.path()
	if err != nil || path == "" {
		return a
	}
	file, err := os.Open(path)
	if err != nil {
		return a
	}
	defer file.Close()
	var ids map[string]string
	if json.UnmarshalRead(file, &ids) != nil || ids == nil {
		return a
	}
	oldVersion := ids["version"]
	legacy := oldVersion != "2" && oldVersion != pocketMatchVersion
	delete(ids, "version")
	for id, recording := range ids {
		// Revisit misses when additional audio sources become available.
		missed := oldVersion != pocketMatchVersion && recording == pocketNoRecording
		if missed || legacy && id != recording && (strings.HasPrefix(id, "qq:") || strings.HasPrefix(recording, "qq:")) {
			delete(ids, id)
			a.version++
			continue
		}
		if (!pocketMetadataKey.MatchString(id) && pocketTrackURL(pocketTrack{ID: id}) == "") ||
			(recording != pocketNoRecording && pocketTrackURL(pocketTrack{ID: recording}) == "") {
			delete(ids, id)
		}
	}
	a.catalog = ids
	return a
}

// This is also called while painting the queue. Do not stat files or hash
// titles here. The ID survives replacing a platform's placeholder title.
func (a *pocketAvailability) lookup(t pocketTrack) (pocketTrack, bool) {
	if a == nil {
		return pocketTrack{}, false
	}
	a.mu.RLock()
	if t.Path != "" {
		check := a.local[t.ID]
		a.mu.RUnlock()
		if check != nil && check.playable {
			return t, true
		}
		return pocketTrack{}, check != nil
	}
	id, known := a.catalog[t.ID]
	a.mu.RUnlock()
	switch {
	case !known || id == pocketNoRecording:
		return pocketTrack{}, known
	case id == t.ID:
		return t, true
	}
	kind, number, _ := strings.Cut(id, ":")
	source := pocketNetease
	if kind == "qq" {
		source = pocketQQ
	}
	recording := pocketProviderTrack(source, number, t.Title, t.Artist)
	return recording, recording.ID == id
}

// Open before Stat so Windows captures the file identity at check time,
// even when a later replacement preserves both size and modification time.
func pocketCheckedFile(path string) (os.FileInfo, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.Stat()
}

// Background scans revalidate local entries lazily. File identities remain
// session-local; a restart cannot turn a path into a stale permanent miss.
func (a *pocketAvailability) checked(t pocketTrack) (pocketTrack, bool) {
	if a == nil || t.Path == "" {
		return a.lookup(t)
	}
	a.mu.RLock()
	prev := a.local[t.ID]
	a.mu.RUnlock()
	if prev == nil || !validPocketTrack(t) {
		return pocketTrack{}, false
	}
	info, err := pocketCheckedFile(t.Path)
	same := info == nil && prev.info == nil ||
		info != nil && prev.info != nil && info.Size() == prev.info.Size() &&
			info.ModTime().Equal(prev.info.ModTime()) && os.SameFile(info, prev.info)
	if err != nil || !same {
		a.mu.Lock()
		if a.local[t.ID] == prev {
			delete(a.local, t.ID)
		}
		a.mu.Unlock()
	}
	return a.lookup(t)
}

func (a *pocketAvailability) remember(t, recording pocketTrack) {
	if a == nil || !validPocketTrack(t) || recording != (pocketTrack{}) && !validPocketTrack(recording) {
		return
	}
	if t.Path != "" {
		if recording.ID != "" && recording.ID != t.ID {
			return
		}
		info, err := pocketCheckedFile(t.Path)
		if err != nil || recording.ID != "" && (info == nil || !info.Mode().IsRegular()) {
			a.forget(t)
			return
		}
		a.mu.Lock()
		a.local[t.ID] = &pocketFileCheck{info: info, playable: recording.ID != ""}
		a.mu.Unlock()
		return
	}
	id := recording.ID
	if id == "" {
		id = pocketNoRecording
	} else if recording.URL == "" {
		return
	}
	a.mu.Lock()
	if a.catalog[t.ID] != id {
		a.catalog[t.ID] = id
		a.version++
	}
	a.mu.Unlock()
}

func (a *pocketAvailability) forget(t pocketTrack) {
	if a == nil {
		return
	}
	a.mu.Lock()
	delete(a.local, t.ID)
	if _, ok := a.catalog[t.ID]; ok {
		delete(a.catalog, t.ID)
		a.version++
	}
	a.mu.Unlock()
}

// Serialize only the writers. A scan may finish more tracks while the
// previous batch is syncing; its higher version remains pending.
func (a *pocketAvailability) flush() error {
	if a == nil || a.files == nil || a.files.dir == "" {
		return nil
	}
	a.writeMu.Lock()
	defer a.writeMu.Unlock()
	a.mu.RLock()
	version := a.version
	if version == a.saved {
		a.mu.RUnlock()
		return nil
	}
	ids := maps.Clone(a.catalog)
	a.mu.RUnlock()
	ids["version"] = pocketMatchVersion
	path, err := a.path()
	if err != nil {
		return err
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	if err := writeStateFile(path, data, 0600); err != nil {
		return err
	}
	a.saved = version
	return nil
}
