package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPocketProgramDiscoveryActions(t *testing.T) {
	s, v, b := pocketDiscoveryTester(t)
	p := &s.pocket
	v.Advance(250 * time.Millisecond)
	old := slices.Clone(p.tracks)
	p.current, p.playing, p.position = old[0], true, 18880
	var calls []pocketTrack
	var action pocketAdvance
	p.daily.start = func(track pocketTrack, a pocketAdvance) {
		if !validPocketTrack(track) || !a.episode {
			t.Fatal("wrong playback route", track)
		}
		calls, action = append(calls, track), a
	}
	it := b.daily.discovery.mix.rows[3].item
	if it.ID != "611" || it.AudioID != "911" {
		t.Fatal(it)
	}
	shelfClick(t, v, "播放节目 "+it.Title)
	if len(calls) != 1 || calls[0].ID != "program:611:911" || calls[0].URL != "https://music.163.com/program?id=611" || p.browser != b {
		t.Fatal(calls)
	}
	if _, ok := action.skip(&p.pocketQueue, calls[0].ID, errPocketUnavailable); ok || p.current != old[0] || !p.playing || p.position != 18880 || !slices.Equal(old, p.tracks) {
		t.Fatal("an unavailable episode changed the queue")
	}
	p.loading, p.pendingID = true, calls[0].ID
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p.cancel = cancel
	v.Frame()
	shelfClick(t, v, "取消加载 "+it.Title)
	if ctx.Err() == nil || p.loading || len(calls) != 1 {
		t.Fatal("loading not cancelled")
	}
	shelfClick(t, v, "播客")
	v.Advance(500 * time.Millisecond)
	shelfClick(t, v, "播放节目")
	if len(calls) != 2 || calls[1] != calls[0] {
		t.Fatal(calls)
	}
	action.started(&p.pocketQueue, calls[1])
	if !p.custom || len(p.tracks) != 1 || p.current != calls[1] || p.tracks[0] != calls[1] {
		t.Fatal("episode did not reach the native queue")
	}
	if got := (pocketSessionSong{ID: p.current.ID, Title: p.current.Title, Artist: p.current.Artist}).cloudTrack(); got != p.current {
		t.Fatal("episode identity lost on restore", got)
	}
	p.duration, p.position, p.playing = 3720000, 234000, true
	v.Frame()
	v.Frame()
	if !v.HasText("暂停节目") || !v.HasText("3:54") || !v.HasText("62:00") || v.HasText("去网易云听") {
		t.Fatal(v.Texts())
	}
	shelfTestImage(t, v, "program-playing")
	v.SetSize(320, pocketMusicHeight)
	s.app.settings.theme = "dark"
	v.Frame()
	v.Frame()
	shelfTestImage(t, v, "program-small")
	if !b.showingProgram(p.current.ID) {
		t.Fatal("duplicate transport on the focused episode")
	}
	shelfClick(t, v, "综合")
	v.Frame()
	v.Frame()
	if b.showingProgram(p.current.ID) || !v.HasText("3:54") {
		t.Fatal("progress lost in the feed", v.Texts())
	}
	shelfTestImage(t, v, "program-mixed")
	shelfClick(t, v, "播客")
	p.playing = false
	v.Frame()
	if !v.HasText("继续播放") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "电台")
	shelfClick(t, v, "查看节目")
	shelfClick(t, v, "播放节目 从码头出发")
	if len(calls) != 3 || calls[2].ID != "program:801:901" || p.browser.parent != b {
		t.Fatal(calls)
	}
	s.openDailyProgram(pocketDiscoveryItem{ID: "611", Title: "缺少音轨"}, pocketNetease)
	if len(calls) != 3 || p.notice == "" || p.current != calls[1] {
		t.Fatal("guessed track or dropped current")
	}
}

func TestPocketProgramManualFailureDoesNotSkip(t *testing.T) {
	episode := pocketTrack{ID: "program:611:911", Title: "单集", Source: pocketNetease, URL: "https://music.163.com/program?id=611"}
	next := pocketProviderTrack(pocketNetease, "222", "单曲", "")
	order := []pocketTrack{episode, next}
	q := pocketQueue{current: episode, tracks: slices.Clone(order), mode: pocketSequence}
	manual := pocketAdvance{step: 1}
	for _, err := range []error{errPocketUnavailable, errPocketPath, errPocketNetwork, errPocketStaleMedia} {
		if _, ok := manual.skip(&q, episode.ID, err); ok || q.current != episode || !slices.Equal(q.tracks, order) {
			t.Fatal("failed resume jumped to another track", err)
		}
	}
	manual.started(&q, episode)
	if !slices.Equal(q.tracks, order) {
		t.Fatal("resume replaced queue")
	}
	auto := pocketAdvance{step: 1, automatic: true}
	if got, ok := auto.skip(&q, episode.ID, errPocketUnavailable); !ok || got != next {
		t.Fatal("automatic advancement stopped", got)
	}
}

func TestPocketProgramOriginalRecordingOnly(t *testing.T) {
	track := pocketTrack{ID: "program:611:911", Title: "本地测试", Source: pocketNetease, URL: "https://music.163.com/program?id=611"}
	for _, bad := range []string{"program:611", "program:611:0", "program:612:911", "program:611:12:33", "program:611:9&x=1"} {
		o := track
		o.ID = bad
		if validPocketTrack(o) {
			t.Fatal(bad)
		}
	}
	for _, tc := range []struct {
		name, extra string
		ok          bool
	}{
		{"full", "", true},
		{"standard", `,"fee":8,"payed":0,"freeTrialInfo":null`, true},
		{"standardTrial", `,"fee":8,"freeTrialInfo":{}`, false},
		{"standardRestricted", `,"fee":8,"freeTrialPrivilege":{"cannotListenReason":1}`, false},
		{"trial", `,"freeTrialInfo":{}`, false},
		{"paid", `,"fee":1`, false},
		{"denied", `,"freeTrialPrivilege":{"cannotListenReason":1}`, false},
		{"oversized", "", false},
		{"other", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := pocketPlaybackClient()
			n := 0
			client.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
				n++
				if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
					t.Fatal("session leaked")
				}
				if n == 1 && r.URL.Host == "music.163.com" && r.URL.Path == "/api/song/enhance/player/url" && r.URL.Query().Get("ids") == "[911]" {
					body := `{"code":200,"data":[{"id":911,"code":200,"size":7,"type":"mp3","time":90000,"url":"https://m7.music.126.net/mock.mp3"` + tc.extra + `}]}`
					if tc.name == "oversized" {
						body = strings.Replace(body, `"size":7`, `"size":270000000`, 1)
					}
					if tc.name == "other" {
						body = strings.Replace(body, `"id":911`, `"id":611`, 1)
					}
					return pocketCloudResponse(body), nil
				}
				if tc.ok && n == 2 && r.URL.String() == "https://m7.music.126.net/mock.mp3" {
					return pocketCloudResponse("ID3mock"), nil
				}
				t.Fatal("unexpected fallback", r.URL.Host, r.URL.Path)
				return nil, errPocketNetwork
			})
			f := client.cachedRecording(t.Context(), track, t.TempDir(), nil)
			if !tc.ok {
				if f.err == nil || n != 1 || f.path != "" {
					t.Fatal(f.err, n)
				}
				return
			}
			if f.err != nil || n != 2 || f.recording != track || f.cleanup == nil {
				t.Fatal(f.err, n)
			}
			f.cleanup()
			if _, err := os.Stat(f.path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("temporary file left behind")
			}
		})
	}
}
