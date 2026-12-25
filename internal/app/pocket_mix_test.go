package app

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestPocketMixUsesOnlyTitlesArtistsAndPositions(t *testing.T) {
	tracks := []pocketTrack{
		{ID: "local:secret", Title: "明天", Artist: "甲", Path: "D:\\我的音乐\\明天.mp3"},
		{ID: "qq:song", Title: "明天", Artist: "乙", URL: "https://private.test/song", Source: "账号"},
		{ID: "netease:song", Title: "雨天", Artist: "丙"},
	}
	current := []pocketTrack{tracks[2], tracks[0]}
	catalog, order, ok := pocketMixCatalog(tracks, current)
	if !ok || !slices.Equal(order, []int{3, 1}) {
		t.Fatalf("current queue numbering: %v", order)
	}
	body, err := json.Marshal(catalog)
	if err != nil || string(body) != `[{"title":"明天","artist":"甲"},{"title":"明天","artist":"乙"},{"title":"雨天","artist":"丙"}]` {
		t.Fatalf("unexpected model input: %s (%v)", body, err)
	}
	next, ok := pocketMixSelection(tracks, []int{2, 3})
	if !ok || !slices.Equal(next, []pocketTrack{tracks[1], tracks[2]}) || !slices.Equal(current, []pocketTrack{tracks[2], tracks[0]}) {
		t.Fatal("the proposed mix lost local track identity or mutated the existing queue")
	}
	for _, invalid := range [][]int{nil, {}, {2, 2}, {1, -1}, {0}, {2, 4}} {
		if got, ok := pocketMixSelection(tracks, invalid); ok || got != nil {
			t.Fatalf("accepted invalid mix %v", invalid)
		}
	}
	unnamed := pocketTrack{ID: "netease:7654", Source: "网易云音乐", Title: "网易云音乐 · 7654"}
	if hidden, _, ok := pocketMixCatalog([]pocketTrack{unnamed}, nil); !ok || hidden[0].Title != "" {
		t.Fatal("a provider ID was sent in place of a song title")
	}
	for _, unsafe := range []pocketTrack{
		{ID: "one", Title: tracks[0].Path}, {ID: "two", Artist: tracks[1].URL},
		{ID: "three", Title: "/home/private/song.wav"}, {ID: tracks[1].ID},
	} {
		if _, _, ok := pocketMixCatalog(append(tracks, unsafe), current); ok {
			t.Fatal("a path, link or duplicate candidate reached the model")
		}
	}
}

func TestPocketMixMissingModelLeavesConversationAlone(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.app.draft = "另一件事的草稿"
	tracks := []pocketTrack{{ID: "one", Title: "明天"}}
	called := false
	s.requestPocketMix("帮我把节奏慢的放在最后", tracks, tracks, func(next []pocketTrack, err error) {
		called = true
		if next != nil || err == nil {
			t.Fatal("missing model produced a local fallback")
		}
	})
	if !called || s.app.draft != "另一件事的草稿" || s.app.sending[s.app.sessionID] {
		t.Fatal("unavailable mix affected the conversation")
	}
}
