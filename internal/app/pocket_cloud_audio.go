package app

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

var pocketAudioTransport = http.DefaultTransport

// Only playback, prefetch and explicit availability checks use the resolver.
// Import, profile discovery, artwork and lyrics never contact it.
func pocketPlaybackClient() pocketSourceClient {
	c := pocketProviderClient()
	c.Transport = pocketAudioTransport
	c.resolveMissing = true
	return c
}

func (c pocketSourceClient) canResolveMissing(row pocketCloudMedia) bool {
	return c.resolveMissing && (row.Code == -110 && row.URL == "" ||
		row.Code == 200 && (row.URL == "" || row.FreeTrialInfo != nil))
}

type pocketCloudLink struct {
	Status        int
	Name, URL     string
	Artist        string `json:"ar_name"`
	Album         string `json:"al_name"`
	FreeTrialInfo *struct{}
}

// The BugPk backend used by Jiexiang accepts a public NetEase ID. Treat
// its response solely as a candidate URL. Derive the identity, format and
// exact byte count separately from NetEase; never follow provider redirects.
func (c pocketSourceClient) resolveCloudMP3(parent context.Context, id string) (string, int64, error) {
	if !c.resolveMissing || !pocketNumber.MatchString(id) {
		return "", 0, errPocketSource
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	failed := func() (string, int64, error) {
		if parent.Err() != nil {
			return "", 0, parent.Err()
		}
		// A resolver outage must not permanently mark a song unplayable.
		return "", 0, errPocketNetwork
	}
	var catalog struct {
		Code  int
		Songs []struct {
			ID             int64
			Name           string
			Artists        []pocketArtist
			Album          struct{ Name string }
			Duration       int64
			BMusic, LMusic struct {
				Extension      string
				Size, PlayTime int64
			}
		}
	}
	if err := c.metadata(ctx, "https://music.163.com/api/song/detail?ids=%5B"+id+"%5D", &catalog); err != nil || catalog.Code != 200 || len(catalog.Songs) != 1 {
		return failed()
	}
	s := catalog.Songs[0]
	audio := s.BMusic
	if audio.Size == 0 {
		audio = s.LMusic
	}
	if strconv.FormatInt(s.ID, 10) != id || audio.Extension != "mp3" || audio.Size <= 0 ||
		s.Duration <= 0 || audio.PlayTime != s.Duration || s.Name == "" || s.Album.Name == "" || len(s.Artists) == 0 {
		return "", 0, errPocketUnavailable
	}
	var reply struct {
		pocketCloudLink
		Code int
		Data *pocketCloudLink
	}
	if err := c.metadata(ctx, "https://api.bugpk.com/api/163_music?type=json&ids="+id+"&level=standard", &reply); err != nil {
		return failed()
	}
	link := reply.pocketCloudLink
	if reply.Data != nil && reply.Code == 200 {
		link = *reply.Data
	} else if link.Status != 200 {
		return failed()
	}
	if (reply.Code != 0 && reply.Code != 200) || (link.Status != 0 && link.Status != 200) || link.FreeTrialInfo != nil ||
		pocketSongName(link.Name) != pocketSongName(s.Name) || pocketSongName(link.Album) != pocketSongName(s.Album.Name) ||
		link.Artist == "" || pocketCredits(link.Artist) != pocketCredits(pocketArtists(s.Artists)) {
		return "", 0, errPocketUnavailable
	}
	u, err := url.Parse(link.URL)
	if err != nil {
		return "", 0, errPocketUnavailable
	}
	media := pocketCloudMP3(u)
	if media == "" {
		return "", 0, errPocketUnavailable
	}
	return media, audio.Size, nil
}
