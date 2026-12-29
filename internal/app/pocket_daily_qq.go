package app

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
)

// Keep only public song metadata. The QR session belongs to the worker client.
func decodePocketQQDaily(body []byte) ([]pocketTrack, error) {
	if len(body) == 0 || len(body) > 2<<20 {
		return nil, errPocketDailyUnavailable
	}
	var reply struct {
		Code  int            `json:"code"`
		Songs jsontext.Value `json:"songs"`
	}
	if json.Unmarshal(body, &reply) != nil {
		return nil, errPocketDailyUnavailable
	}
	if reply.Code == 401 || reply.Code == 301 {
		return nil, errPocketDailyAuth
	}
	if reply.Code != 200 || reply.Songs.Kind() != '[' {
		return nil, errPocketDailyUnavailable
	}

	// A malformed row must not hide valid songs or reserve its MID.
	d := jsontext.NewDecoder(bytes.NewReader(reply.Songs))
	if _, err := d.ReadToken(); err != nil {
		return nil, errPocketDailyUnavailable
	}
	seen := make(map[string]bool)
	var tracks []pocketTrack
	for len(tracks) < 30 && d.PeekKind() != ']' {
		row, err := d.ReadValue()
		if err != nil {
			return nil, errPocketDailyUnavailable
		}
		var song struct {
			Mid    string `json:"mid"`
			Name   string `json:"name"`
			Artist string `json:"artist"`
		}
		if json.Unmarshal(row, &song) != nil || seen[song.Mid] || strings.TrimSpace(song.Name) == "" {
			continue
		}
		track := pocketProviderTrack(pocketQQ, song.Mid, song.Name, song.Artist)
		if validPocketTrack(track) {
			seen[song.Mid] = true
			tracks = append(tracks, track)
		}
	}
	if len(tracks) == 0 {
		return nil, errPocketDailyUnavailable
	}
	return tracks, nil
}
