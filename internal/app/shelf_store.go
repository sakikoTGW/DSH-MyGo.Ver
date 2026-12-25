package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/shelf"
)

// The shelf is local to one desktop profile. It has no DSH storage or Host of
// its own. Ordinary files are borrowed paths; only blobs explicitly captured
// by the user become private files under this directory.
const (
	shelfObjectLimit  = 32 << 20
	shelfStorageLimit = 256 << 20
)

type shelfFiles struct {
	dir         string
	mu          sync.Mutex
	owned       map[string]int64
	pending     map[string]bool
	draftAssets []string
	closed      bool
}

func (s *shelfFiles) path(item shelf.Item) string {
	if item.Asset == "" {
		return item.Path
	}
	if s.dir == "" || !shelf.ValidAsset(item.Asset) {
		return ""
	}
	s.mu.Lock()
	_, known := s.owned[item.Asset]
	s.mu.Unlock()
	if !known || !s.safeObject(item.Asset) {
		return ""
	}
	path := filepath.Join(s.dir, "objects", item.Asset)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return path
}

// The profile is supplied by the desktop. Do not follow a redirected shelf
// or object directory, even when it was swapped after opening the window.
func (s *shelfFiles) safeLayout() bool {
	if s.dir == "" {
		return false
	}
	for _, path := range []string{s.dir, filepath.Join(s.dir, "objects")} {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return true
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

func (s *shelfFiles) safeObject(asset string) bool {
	if !shelf.ValidAsset(asset) || !s.safeLayout() {
		return false
	}
	if folder, _, ok := strings.Cut(asset, "/"); ok {
		st, err := os.Lstat(filepath.Join(s.dir, "objects", folder))
		return err == nil && st.IsDir() && st.Mode()&os.ModeSymlink == 0
	}
	return true
}

func (s *shelfFiles) load(stateDir string) (shelf.Book, error) {
	book := shelf.Book{Snapshot: shelf.Default()}
	if stateDir == "" {
		return book, nil
	}
	s.dir = filepath.Join(stateDir, "shelf")
	path := filepath.Join(s.dir, "library.json")
	if !s.safeLayout() {
		return book, shelf.ErrStorage
	}
	if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() {
		return book, shelf.ErrStorage
	}
	f, err := os.Open(path)
	if err == nil {
		defer f.Close()
		state, readErr := shelf.Read(f)
		if readErr != nil {
			return book, readErr
		}
		book.Snapshot = state
	} else if !errors.Is(err, os.ErrNotExist) {
		return book, err
	}
	s.owned = make(map[string]int64)
	s.pending = make(map[string]bool)
	live := book.Assets(true)
	// A saved draft may outlive the last library item that owned a capture.
	// Keep the ownership list separate from library.json for older clients.
	held := filepath.Join(s.dir, "draft-objects.json")
	if info, err := os.Lstat(held); err == nil && info.Mode().IsRegular() && info.Size() <= 4<<20 {
		var assets []string
		if raw, err := os.ReadFile(held); err == nil && json.Unmarshal(raw, &assets) == nil {
			s.draftAssets = assets
			for _, id := range assets {
				if shelf.ValidAsset(id) {
					live[id] = true
				}
			}
		}
	}
	for asset := range live {
		if !s.safeObject(asset) {
			continue
		}
		if info, err := os.Lstat(filepath.Join(s.dir, "objects", asset)); err == nil && info.Mode().IsRegular() {
			s.owned[asset] = info.Size()
		}
	}
	book.Write = func(b []byte) error {
		if !s.safeLayout() {
			return shelf.ErrStorage
		}
		return writeStateFile(path, b, 0600)
	}
	return book, nil
}

// A file chip stores the captured original's path. Unpinning it must not
// break a saved draft. Only an already-owned file can be kept this way:
// ordinary paths in a draft never give the shelf permission to delete them.
func (s *shelfController) collectShelfAssets(closing bool) {
	f, a := &s.files, s.app
	live := s.book.Assets(closing)
	if !closing {
		for _, id := range f.draftAssets {
			live[id] = true
		}
	}
	var candidates map[string]string
	f.mu.Lock()
	for id := range f.owned {
		if !live[id] && !f.pending[id] {
			if candidates == nil {
				candidates = make(map[string]string)
			}
			candidates[filepath.Join(f.dir, "objects", id)] = id
		}
	}
	f.mu.Unlock()

	var held []string
	if len(candidates) != 0 {
		keep := func(draft workspace.DraftSnapshot) {
			for _, ref := range draft.References {
				if id, ok := candidates[ref.ID]; ok && ref.Kind == composerReferenceFile && !live[id] {
					live[id] = true
					held = append(held, id)
				}
			}
		}
		if a.store != nil {
			for _, project := range a.store.Snapshot().Projects {
				for _, draft := range project.Drafts {
					keep(draft)
				}
			}
		}
		if !closing && a.composerState != nil {
			keep(a.composerDraftSnapshot())
		}
	}
	if closing {
		slices.Sort(held)
		if !slices.Equal(f.draftAssets, held) && f.safeLayout() {
			path := filepath.Join(f.dir, "draft-objects.json")
			if info, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) || err == nil && info.Mode().IsRegular() {
				if data, err := json.Marshal(held); err == nil {
					_ = writeStateFile(path, data, 0600)
				}
			}
		}
	}
	f.collect(live, closing)
}

func (s *shelfFiles) begin(asset string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.dir == "" || s.owned == nil || !shelf.ValidAsset(asset) || !s.safeLayout() {
		return "", shelf.ErrStorage
	}
	s.pending[asset] = true
	return filepath.Join(s.dir, "objects"), nil
}

// collect never enumerates or deletes user-provided file paths. A worker
// holds its reservation until the UI accepts (or rejects) the new item.
func (s *shelfFiles) collect(live map[string]bool, closing bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if closing {
		s.closed = true
	}
	for id := range s.owned {
		if live[id] || !closing && s.pending[id] {
			continue
		}
		if !s.safeObject(id) {
			continue
		}
		dir, err := os.OpenRoot(filepath.Join(s.dir, "objects"))
		if err != nil {
			continue
		}
		info, err := dir.Lstat(id)
		if err == nil && info.Mode().IsRegular() {
			err = dir.Remove(id)
		} else if err == nil {
			err = shelf.ErrPath
		}
		if err == nil || errors.Is(err, os.ErrNotExist) {
			// Never recursively delete an object directory. Other files
			// placed there do not belong to us.
			if folder, _, ok := strings.Cut(id, "/"); ok {
				_ = dir.Remove(folder)
			}
			delete(s.owned, id)
		}
		_ = dir.Close()
	}
}

func (s *shelfFiles) publish(items shelf.Collection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range items {
		delete(s.pending, v.Asset)
	}
}

func (s *shelfFiles) capture(ctx context.Context, r io.Reader, name, media string, origin shelf.Origin) (shelf.Item, error) {
	name = fileActionExportName(name)
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	if ext == "" {
		if list, _ := mime.ExtensionsByType(media); len(list) > 0 {
			ext = strings.TrimPrefix(list[0], ".")
			name += "." + ext
		}
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return shelf.Item{}, err
	}
	name = fileActionExportName(name)
	folder := hex.EncodeToString(raw[:])
	id := folder + "/" + name
	root, err := s.begin(id)
	if err != nil {
		return shelf.Item{}, err
	}
	committed := false
	defer func() {
		if !committed {
			s.mu.Lock()
			delete(s.pending, id)
			s.mu.Unlock()
		}
	}()
	if err := os.MkdirAll(root, 0700); err != nil {
		return shelf.Item{}, err
	}
	if !s.safeLayout() {
		return shelf.Item{}, shelf.ErrStorage
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return shelf.Item{}, err
	}
	defer dir.Close()
	if err := dir.Mkdir(folder, 0700); err != nil {
		return shelf.Item{}, err
	}
	defer func() {
		if !committed {
			_ = dir.Remove(folder)
		}
	}()
	if !s.safeObject(id) {
		return shelf.Item{}, shelf.ErrStorage
	}
	file, err := dir.OpenFile(id, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return shelf.Item{}, err
	}
	defer func() {
		if file != nil {
			_ = file.Close()
		}
		if !committed {
			_ = dir.Remove(id)
		}
	}()
	n, err := io.Copy(file, io.LimitReader(fileSourceContextReader{ctx: ctx, reader: r}, shelfObjectLimit+1))
	if err != nil {
		return shelf.Item{}, err
	}
	if n > shelfObjectLimit {
		return shelf.Item{}, errShelfObjectSize
	}
	if err := file.Sync(); err != nil {
		return shelf.Item{}, err
	}
	if err := file.Close(); err != nil {
		return shelf.Item{}, err
	}
	file = nil
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || ctx.Err() != nil {
		return shelf.Item{}, context.Canceled
	}
	used := n
	for _, size := range s.owned {
		used += size
	}
	if used > shelfStorageLimit {
		return shelf.Item{}, errShelfStorageSize
	}
	s.owned[id] = n
	committed = true
	return shelf.Item{Asset: id, Name: name, Kind: shelfFileKind(name, false), Origin: origin}, nil
}

func shelfFileKind(path string, isDir bool) shelf.Kind {
	if isDir {
		return shelf.Folder
	}
	if classifyFileType(path) == "image" {
		return shelf.Image
	}
	return shelf.File
}

func shelfPaths(paths []string, origin shelf.Origin) (shelf.Collection, error) {
	if len(paths) > shelf.MaxBatch {
		return nil, shelf.ErrBatch
	}
	var out shelf.Collection
	for _, path := range paths {
		if !filepath.IsAbs(path) || hasMentionControlRune(path) {
			return nil, shelf.ErrPath
		}
		path = filepath.Clean(path)
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() && !info.Mode().IsRegular() {
			return nil, &shelfMissingFile{name: filepath.Base(path)}
		}
		out = append(out, shelf.Item{Path: path, Kind: shelfFileKind(path, info.IsDir()), Origin: origin})
	}
	if len(out) == 0 {
		return nil, shelf.ErrPath
	}
	return out, nil
}
