package app

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
)

// Only reuse the temporary profile. Do not copy clients, secrets or snapshots.
func reopenDailyFixture(t *testing.T, dir string) *shelfController {
	t.Helper()
	a := &desktop{stateDir: dir}
	s := a.localShelf()
	if s.loadErr != nil {
		t.Fatal(s.loadErr)
	}
	t.Cleanup(s.dispose)
	return s
}

func TestPocketDailySessionAfterRestart(t *testing.T) {
	for _, source := range []string{pocketNetease, pocketQQ} {
		t.Run(source, func(t *testing.T) {
			s, v, _ := pocketLibraryTester(t)
			netease, qq := stubPocketDaily(t, s)
			shelfClick(t, v, "歌单")
			shelfClick(t, v, "每日推荐")
			fixture := netease
			expected := "fixture-netease"
			if source == pocketQQ {
				shelfClick(t, v, "QQ 音乐")
				fixture = qq
				expected = "fixture-qq"
			}
			file, err := s.files.dailySessionPath(source)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = os.Stat(file); !os.IsNotExist(err) {
				t.Fatal("persisted login before phone confirmation")
			}
			confirmPocketDaily(t, v, s.pocket.browser.daily, fixture)
			s.dispose()
			encrypted, err := os.ReadFile(file)
			if err != nil || len(encrypted) == 0 || bytes.Contains(encrypted, []byte(expected)) || (fixture.secret != "" && bytes.Contains(encrypted, []byte(fixture.secret))) {
				t.Fatal("missing or plaintext credential file")
			}
			next := reopenDailyFixture(t, s.app.stateDir)
			calls := 0
			next.pocket.daily.run = func(ctx context.Context, node string, payload []byte) ([]byte, error) {
				var req struct {
					Method string         `json:"method"`
					Params map[string]any `json:"params"`
				}
				if json.Unmarshal(payload, &req) != nil || req.Params["cookie"] != expected {
					t.Fatal("lost login or restarted QR")
				}
				calls++
				if source == pocketQQ {
					if req.Method != "qq_daily" || req.Params["sessionSecret"] != fixture.secret {
						t.Fatal("QQ session not restored")
					}
					return []byte(`{"code":200,"rotatedCookie":"fixture-refreshed","songs":[{"mid":"mockTrack00001","name":"Sample"}]}`), nil
				}
				if req.Method != "recommend_songs" || req.Params["sessionSecret"] != nil {
					t.Fatal("wrong daily provider")
				}
				return []byte(`{"code":200,"data":{"dailySongs":[{"id":2222,"name":"Sample"}]}}`), nil
			}
			next.openDaily(nil, "")
			b := next.pocket.browser
			if calls != 1 || b.daily.source != source || b.daily.auth || b.daily.qr != nil || len(b.tracks) != 1 {
				t.Fatal("did not open signed-in provider directly")
			}
			if source == pocketQQ {
				expected = "fixture-refreshed"
			}
			saved, err := next.files.readDailySession(source)
			if err != nil || saved.Cookie != expected || saved.QQSecret != fixture.secret {
				t.Fatal("stored session did not match active session")
			}
		})
	}
}

func TestPocketDailySessionOutageThenExpiry(t *testing.T) {
	s := shelfDesktopFixture(t)
	session := pocketDailySession{Source: pocketNetease, Cookie: "test-session"}
	if err := s.files.saveDailySession(session); err != nil {
		t.Fatal(err)
	}
	netease, _ := stubPocketDaily(t, s)
	qr := s.pocket.daily.run
	attempts := 0
	s.pocket.daily.run = func(ctx context.Context, node string, payload []byte) ([]byte, error) {
		var req struct {
			Method string `json:"method"`
		}
		if json.Unmarshal(payload, &req) != nil {
			t.Fatal("bad payload")
		}
		if req.Method == "recommend_songs" {
			attempts++
			if attempts == 1 {
				return nil, errPocketDailyUnavailable
			}
			return []byte(`{"code":301}`), nil
		}
		return qr(ctx, node, payload)
	}
	s.openDaily(nil, pocketNetease)
	b := s.pocket.browser
	if got, err := s.files.readDailySession(pocketNetease); err != nil || got != session || netease.codes != 0 || b.daily.auth {
		t.Fatal("outage discarded saved login")
	}
	s.loadDaily(b, true)
	if got, err := s.files.readDailySession(pocketNetease); err != nil || got.Cookie != "" || !b.daily.auth || netease.codes != 1 || b.daily.qr == nil {
		t.Fatal("expired login did not return to a fresh QR")
	}
}

func TestPocketDailySessionProfileIsolation(t *testing.T) {
	first := shelfDesktopFixture(t)
	second := shelfDesktopFixture(t)
	a := pocketDailySession{Source: pocketNetease, Cookie: "fixture-a"}
	if err := first.files.saveDailySession(a); err != nil {
		t.Fatal(err)
	}
	src, _ := first.files.dailySessionPath(a.Source)
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dst, _ := second.files.dailySessionPath(a.Source)
	if err := writeStateFile(dst, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if v, err := second.files.readDailySession(a.Source); err == nil || v.Cookie != "" {
		t.Fatal("credential crossed profiles")
	}
	if err := first.files.removeDailySession(a.Source); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("disconnect failed to delete saved login")
	}
	if _, err := first.files.dailySessionPath(filepath.Join("..", "bogus")); err == nil {
		t.Fatal("unknown provider accepted")
	}
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	if first.files.saveDailySession(a) == nil || first.files.removeDailySession(a.Source) == nil {
		t.Fatal("non-file replaced or removed")
	}
}
