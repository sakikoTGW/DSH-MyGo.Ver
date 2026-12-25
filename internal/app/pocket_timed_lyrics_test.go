package app

import (
	"context"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"
	"unicode/utf8"
)

func TestPocketTimedLyricsLocal(t *testing.T) {
	lines := pocketLyrics("[00:01][00:11]<00:01.25>  雨<00:01.5>夜 <00:02.3>rain<00:03>  \n" +
		"[00:01]风声\n[00:04]I <3 you\n[00:07]甲<00:07.5>乙\n[offset:100]")
	want := []pocketWordMark{{0, 3, 1150, 1400}, {3, 7, 1400, 2200}, {7, 11, 2200, 2900}}
	if len(lines) != 4 || lines[0].text != "雨夜 rain" || lines[0].translation != "风声" || lines[0].ms != 900 || !slices.Equal(lines[0].marks, want) {
		t.Fatal(lines)
	}
	if lines[1].text != "I <3 you" || len(lines[1].marks) > 0 || !slices.Equal(lines[2].marks, []pocketWordMark{{0, 3, 6900, 7400}, {3, 6, 7400, 0}}) {
		t.Fatal(lines)
	}
	for i := range want {
		want[i].ms += 10000
		want[i].until += 10000
	}
	if lines[3].ms != 10900 || !slices.Equal(lines[3].marks, want) {
		t.Fatal("repeat used the first verse's timestamps", lines[3])
	}
	lines = pocketLyrics("[00:01]零<00:03>一<00:02>二\n[00:04]\n[00:04]<00:04>三<00:05>四")
	if len(lines) != 2 || lines[0].text != "零一二" || len(lines[0].marks) != 0 || len(lines[1].marks) != 2 {
		t.Fatal("broken stamps leaked or empty line hid a cue", lines)
	}
}

func TestPocketTimedLyricsOnline(t *testing.T) {
	c := pocketProviderClient()
	requests := 0
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		requests++
		q := r.URL.Query()
		if r.URL.Path != "/api/song/lyric" || q.Get("yv") != "0" || q.Get("ytv") != "0" || r.Header.Get("Cookie") != "" {
			t.Error("expected a single public YRC + LRC request")
		}
		return pocketCloudResponse(`{
			"lrc":{"lyric":"[00:01.1]Blue (sky)\n[00:01.8]\n[00:03.1]星光\n[00:05]"},
			"tlyric":{"lyric":"[00:01.1]天蓝\n[00:03.1]星の光"},
			"yrc":{"lyric":"[1000,1100](1000,420,0)Blue (1420,680,0)(sky)\n[3050,700](3050,250,0)星(3300,450,0)光"},
			"ytlrc":{"lyric":"[00:01]蓝天"}
		}`), nil
	})
	lines := c.onlineLyrics(t.Context(), "netease", "123")
	if requests != 1 || len(lines) != 3 || lines[0].text != "Blue (sky)" || lines[0].translation != "蓝天" || lines[0].ms != 1000 || !slices.Equal(lines[0].marks, []pocketWordMark{{0, 5, 1000, 1420}, {5, 10, 1420, 2100}}) {
		t.Fatal(requests, lines)
	}
	if lines[1].translation != "星の光" || lines[1].ms != 3050 || !slices.Equal(lines[1].marks, []pocketWordMark{{0, 3, 3050, 3300}, {3, 6, 3300, 3750}}) || lines[2].ms != 5000 || lines[2].text != "" {
		t.Fatal(lines)
	}
}

func TestPocketTimedLyricsFallback(t *testing.T) {
	for _, y := range []string{"", "[0,1000](0,1000,0)snow", "[0,1000](500,200,0)s(0,200,0)now\n[1000,800](1000,800,0)rain", "[0,1000](0,1000,0)snow\n[1000,800]bad"} {
		lines := pocketCloudLyrics("[00:00]snow\n[00:01]rain", "[00:01]雨", y, "")
		if len(lines) != 2 || lines[0].text != "snow" || lines[1].text != "rain" || lines[1].translation != "雨" {
			t.Fatal("plain lyrics lost", lines)
		}
	}
}

func TestPocketTimedLyricsPartial(t *testing.T) {
	lines := pocketCloudLyrics("[00:00]作词：灯\n[00:02]Again\n[00:04]Snow\n[00:06]Again", "[00:06]再一次",
		"[2100,1500](2100,300,0)A(2400,1200,0)gain\n[4000,600](4000,bad,0)S(4200,400,0)now\n[5920,900](5920,100,0)A(6020,800,0)gain", "")
	if len(lines) != 4 || lines[0].text != "作词：灯" || lines[1].ms != 2100 || len(lines[1].marks) != 2 || lines[2].text != "Snow" || len(lines[2].marks) != 0 || lines[3].ms != 5920 || len(lines[3].marks) != 2 || lines[3].translation != "再一次" {
		t.Fatal(lines)
	}
}

func TestPocketTimedLyricsLive(t *testing.T) {
	if os.Getenv("MYGO_TEST_POCKET_SOURCES") != "1" {
		t.Skip("public word-timed lyric endpoint")
	}
	for _, id := range []string{"185868", "1868553"} {
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		lines := pocketProviderClient().onlineLyrics(ctx, "netease", id)
		cancel()
		marks, translated := 0, 0
		for _, line := range lines {
			if line.translation != "" {
				translated++
			}
			at, ms := 0, line.ms
			for _, word := range line.marks {
				if word.at != at || word.end <= at || word.end > len(line.text) || !utf8.ValidString(line.text[at:word.end]) || word.ms < ms {
					t.Fatalf("invalid cue at %d", ms)
				}
				at, ms = word.end, word.ms
				marks++
			}
			if len(line.marks) > 0 && at != len(line.text) {
				t.Fatalf("incomplete timed text at %d", ms)
			}
		}
		if marks <= len(lines) {
			t.Fatalf("track %s: no word timings", id)
		}
		t.Logf("track %s: %d cues, %d words, %d translations", id, len(lines), marks, translated)
	}
}
