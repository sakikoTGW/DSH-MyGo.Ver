package app

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const pocketDailyFileLimit = 512 << 10

var errPocketDailyStore = errors.New("Pocket login storage unavailable")

// Keep credentials separate from library exports, recent tracks and DSH.
// The QQ SDK needs its original secret to reopen its sealed session.
type pocketDailySession struct {
	Source   string `json:"source"`
	Cookie   string `json:"cookie"`
	QQSecret string `json:"qqSecret,omitempty"`
}

func (c *pocketDailyClient) credentials() pocketDailySession {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session == nil {
		return pocketDailySession{}
	}
	return pocketDailySession{Source: c.source, Cookie: *c.session, QQSecret: c.secret}
}

func (a pocketDailySession) valid(source string) bool {
	if a.Source != source || !validPocketDailyToken(a.Cookie, 64<<10) {
		return false
	}
	switch source {
	case pocketNetease:
		return a.QQSecret == ""
	case pocketQQ:
		if len(a.QQSecret) != 43 {
			return false
		}
		key, err := base64.RawURLEncoding.Strict().DecodeString(a.QQSecret)
		defer clear(key)
		return err == nil && len(key) == 32
	}
	return false
}

func (f *shelfFiles) dailySessionPath(source string) (string, error) {
	var name string
	switch source {
	case pocketNetease:
		name = "pocket-daily-netease.bin"
	case pocketQQ:
		name = "pocket-daily-qq.bin"
	default:
		return "", errPocketDailyStore
	}
	if !f.safeLayout() {
		return "", errPocketDailyStore
	}
	path := filepath.Join(f.dir, name)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return "", errPocketDailyStore
	}
	return path, nil
}

func dailyScope(path string) []byte {
	// Bind the encrypted record to this MyGo profile and this platform.
	return []byte("DSH-MyGo/Pocket/daily/v1/" + strings.ToLower(filepath.Clean(path)))
}

func (f *shelfFiles) saveDailySession(a pocketDailySession) error {
	path, err := f.dailySessionPath(a.Source)
	if err != nil || !a.valid(a.Source) {
		return errPocketDailyStore
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return errPocketDailyStore
	}
	defer clear(raw)
	encrypted, err := pocketDailyCrypt(raw, dailyScope(path), true)
	if err != nil || writeStateFile(path, encrypted, 0600) != nil {
		return errPocketDailyStore
	}
	return nil
}

func (f *shelfFiles) readDailySession(source string) (pocketDailySession, error) {
	var empty pocketDailySession
	path, err := f.dailySessionPath(source)
	if err != nil {
		return empty, err
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, errPocketDailyStore
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, pocketDailyFileLimit+1))
	if err != nil || len(data) > pocketDailyFileLimit {
		return empty, errPocketDailyStore
	}
	raw, err := pocketDailyCrypt(data, dailyScope(path), false)
	if err != nil {
		return empty, errPocketDailyStore
	}
	defer clear(raw)
	var a pocketDailySession
	if json.Unmarshal(raw, &a) != nil || !a.valid(source) {
		return empty, errPocketDailyStore
	}
	return a, nil
}

func (f *shelfFiles) removeDailySession(source string) error {
	path, err := f.dailySessionPath(source)
	if err != nil {
		return err
	}
	if err = os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errPocketDailyStore
	}
	return nil
}

// On first entry open a signed-in provider, even if only QQ was connected.
// Inspect file metadata only. The other platform's session stays unopened.
func (f *shelfFiles) dailyStartSource() string {
	best := pocketNetease
	var latest os.FileInfo
	for _, source := range []string{pocketNetease, pocketQQ} {
		path, err := f.dailySessionPath(source)
		if err != nil {
			continue
		}
		if info, err := os.Lstat(path); err == nil && (latest == nil || info.ModTime().After(latest.ModTime())) {
			latest, best = info, source
		}
	}
	return best
}
