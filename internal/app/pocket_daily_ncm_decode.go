package app

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
)

// Only retain public song metadata from the recommend/songs response.
// The account response, provider URLs and error details stay out of Pocket.
func decodePocketNeteaseDaily(body []byte) ([]pocketTrack, error) {
	return decodePocketNeteaseSongs(body, 30)
}

func decodePocketNeteaseSongs(body []byte, maxSongs int) ([]pocketTrack, error) {
	if len(body) > 2<<20 {
		return nil, errPocketDailyUnavailable
	}
	var reply struct {
		Code int            `json:"code"`
		Data jsontext.Value `json:"data"`
	}
	if json.Unmarshal(body, &reply) != nil {
		return nil, errPocketDailyUnavailable
	}
	switch reply.Code {
	case 301, 401:
		return nil, errPocketDailyAuth
	case 200:
	default:
		return nil, errPocketDailyUnavailable
	}
	var data struct {
		DailySongs jsontext.Value `json:"dailySongs"`
	}
	if json.Unmarshal(reply.Data, &data) != nil || data.DailySongs.Kind() != '[' {
		return nil, errPocketDailyUnavailable
	}
	// Read one row at a time. A malformed item need not discard its neighbors.
	d := jsontext.NewDecoder(bytes.NewReader(data.DailySongs))
	if _, err := d.ReadToken(); err != nil {
		return nil, errPocketDailyUnavailable
	}
	var tracks []pocketTrack
	seen := make(map[string]bool)
	for len(tracks) < maxSongs && d.PeekKind() != ']' {
		row, err := d.ReadValue()
		if err != nil {
			return nil, errPocketDailyUnavailable
		}
		var song struct {
			ID          jsontext.Value
			Name        string
			Ar, Artists []pocketArtist
		}
		if json.Unmarshal(row, &song, json.MatchCaseInsensitiveNames(true)) != nil || strings.TrimSpace(song.Name) == "" {
			continue
		}
		// Keep IDs exact even when the provider sends a large JSON integer.
		id := string(song.ID)
		if song.ID.Kind() == '"' && json.Unmarshal(song.ID, &id) != nil {
			continue
		}
		if !pocketNumber.MatchString(id) || seen[id] {
			continue
		}
		artists := song.Ar
		if len(artists) == 0 {
			artists = song.Artists
		}
		for i := range artists {
			artists[i].Name = strings.TrimSpace(artists[i].Name)
		}
		track := pocketProviderTrack(pocketNetease, id, song.Name, pocketArtists(artists))
		if validPocketTrack(track) {
			seen[id] = true
			tracks = append(tracks, track)
		}
	}
	if len(tracks) == 0 {
		return nil, errPocketDailyUnavailable
	}
	return tracks, nil
}
