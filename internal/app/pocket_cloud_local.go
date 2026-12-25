package app

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The desktop cache can contain several previously used accounts. A cache
// hit is not proof that the user is still logged in. Never select one here.
type pocketCloudLocalAccount struct {
	ID, Name, Avatar string
	Lists            []pocketCloudPublicList
}

var errPocketLocalCloud = errors.New("未找到可读取的网易云音乐本地歌单，可打开客户端刷新歌单后重试")

// Some client versions keep only the playlist summary, or omit the song
// details table. Keep the primary rows available if the optional join cannot
// be prepared. Never mix rows across two reads of a changing cache.
const (
	pocketCloudIndex      = "WITH cached AS (SELECT id,jsonStr FROM playlistTrackIds)"
	pocketCloudCredits    = "WITH cached AS (SELECT id,jsonStr FROM dbTrack)"
	pocketCloudEmptyCache = "WITH cached(id,jsonStr) AS (SELECT NULL,NULL WHERE 0)"
)

func pocketCloudReadOptional(ctx context.Context, extra, query, param string, visit func(func(int) string) error) error {
	started := false
	err := pocketCloudRead(ctx, extra+query, param, func(col func(int) string) error {
		started = true
		return visit(col)
	})
	if !started && errors.Is(err, errPocketLocalCloud) {
		return pocketCloudRead(ctx, pocketCloudEmptyCache+query, param, visit)
	}
	return err
}

// Only project public display fields from the desktop client's plain SQLite
// playlist cache. The request key never leaves SQLite. Do not use playback
// history or other users' profile pages as the user's personal playlists.
// A personal list starts with that account's own un-subscribed liked songs.
// Keep row numbers, not whole response blobs, when choosing the latest copy.
const pocketCloudAccountsSQL = `
, candidates AS (
    SELECT rowid AS rev, jsonStr,
           substr(id,instr(id,',"uid":"')+8,instr(id,'"}-')-instr(id,',"uid":"')-8) AS uid
    FROM requestCache
    WHERE id GLOB '{"url":"/eapi/user/playlist",*'
      AND instr(id,',"uid":"') > 0
      AND instr(id,'"}-')>instr(id,',"uid":"')+8
), mine AS (
    SELECT uid,max(rev) AS rev
    FROM candidates
    WHERE json_valid(jsonStr)
      AND json_valid(json_extract(jsonStr,'$.cache'))
      AND json_extract(json_extract(jsonStr,'$.cache'),'$.code')=200
      AND cast(json_extract(json_extract(jsonStr,'$.cache'),'$.playlist[0].userId') AS text)=uid
      AND json_extract(json_extract(jsonStr,'$.cache'),'$.playlist[0].specialType')=5
      AND json_extract(json_extract(jsonStr,'$.cache'),'$.playlist[0].subscribed')=0
    GROUP BY uid
)
SELECT uid, CASE WHEN l.key=0 THEN json_extract(l.value,'$.creator.nickname') END,
    json_extract(l.value,'$.id'), json_extract(l.value,'$.name'),
    json_extract(l.value,'$.trackCount'), json_extract(l.value,'$.userId'),
    CASE WHEN l.key=0 THEN json_extract(l.value,'$.creator.avatarUrl') END,
    json_extract(l.value,'$.coverImgUrl'),
    CASE WHEN json_valid(c.jsonStr) THEN json_array_length(c.jsonStr,'$.trackIds') END
FROM mine JOIN requestCache r ON r.rowid=rev
    JOIN json_each(json_extract(r.jsonStr,'$.cache'),'$.playlist') l
    LEFT JOIN cached c ON c.id=cast(json_extract(l.value,'$.id') AS text)
WHERE l.type='object' ORDER BY rev DESC,l.key`

// Only query track IDs and song credits after a playlist was selected.
// LEFT JOIN exposes missing songs so a partial local cache never silently
// shortens an imported playlist. Keep the original platform order.
const pocketCloudSongsSQL = `
SELECT cast(json_extract(t.value,'$.id') AS text),
       CASE WHEN json_valid(d.jsonStr) THEN json_extract(d.jsonStr,'$.name') END,
       CASE WHEN json_valid(d.jsonStr) THEN json_extract(d.jsonStr,'$.artists') END
FROM playlistTrackIds p JOIN json_each(p.jsonStr,'$.trackIds') t
LEFT JOIN cached d ON d.id=cast(json_extract(t.value,'$.id') AS text)
WHERE p.id=?1
ORDER BY t.key`

func pocketCloudLocalAccounts(ctx context.Context) ([]pocketCloudLocalAccount, error) {
	var accounts []pocketCloudLocalAccount
	var seen map[string]bool
	err := pocketCloudReadOptional(ctx, pocketCloudIndex, pocketCloudAccountsSQL, "", func(col func(int) string) error {
		uid, id, name := col(0), col(2), strings.TrimSpace(col(3))
		count, err := strconv.Atoi(col(4))
		if !pocketNumber.MatchString(uid) || !pocketNumber.MatchString(id) || err != nil || count < 0 || !validPocketPlaylistName(name) {
			return nil
		}
		if len(accounts) == 0 || accounts[len(accounts)-1].ID != uid {
			nick := strings.TrimSpace(col(1))
			if !utf8.ValidString(nick) || strings.IndexFunc(nick, unicode.IsControl) >= 0 {
				nick = ""
			}
			accounts = append(accounts, pocketCloudLocalAccount{ID: uid, Name: nick, Avatar: pocketCloudPictureURL(col(6))})
			seen = make(map[string]bool)
		}
		if !seen[id] {
			seen[id] = true
			// The local index can update before the summary. A shorter index
			// may be incomplete, so it must never reduce the expected count.
			if indexed, err := strconv.Atoi(col(8)); err == nil {
				count = max(count, indexed)
			}
			a := &accounts[len(accounts)-1]
			a.Lists = append(a.Lists, pocketCloudPublicList{ID: id, Name: name, Count: count, Owned: col(5) == uid, Cover: pocketCloudPictureURL(col(7))})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(accounts) == 0 {
		return nil, errPocketLocalCloud
	}
	return accounts, nil
}

func pocketCloudLocalTracks(ctx context.Context, list pocketCloudPublicList) ([]pocketTrack, error) {
	tracks, err := pocketCloudCachedSongs(ctx, list)
	if err != nil {
		return nil, err
	}
	for _, track := range tracks {
		if track.Title == "" {
			return nil, errPocketPartial
		}
	}
	return tracks, nil
}

// A complete ordered ID list is useful even when the desktop client has
// evicted individual song details. ID-only entries must be resolved before
// saving. The strictly offline entry point above still rejects these rows.
func pocketCloudCachedSongs(ctx context.Context, list pocketCloudPublicList) ([]pocketTrack, error) {
	if !pocketNumber.MatchString(list.ID) || list.Count < 0 {
		return nil, errPocketSource
	}
	var tracks []pocketTrack
	seen := make(map[string]bool)
	err := pocketCloudReadOptional(ctx, pocketCloudCredits, pocketCloudSongsSQL, list.ID, func(col func(int) string) error {
		id, name := col(0), strings.TrimSpace(col(1))
		if !pocketNumber.MatchString(id) || seen[id] {
			return errPocketPartial
		}
		track := pocketTrack{ID: "netease:" + id}
		if name != "" {
			var artists []pocketArtist
			if raw := col(2); raw != "" && json.Unmarshal([]byte(raw), &artists, json.MatchCaseInsensitiveNames(true)) != nil {
				artists = nil
			}
			detail := pocketProviderTrack(pocketNetease, id, name, pocketArtists(artists))
			if validPocketTrack(detail) {
				track = detail
			}
		}
		seen[id] = true
		tracks = append(tracks, track)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(tracks) == 0 || len(tracks) != list.Count {
		return nil, errPocketPartial
	}
	return tracks, nil
}
