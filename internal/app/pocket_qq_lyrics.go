package app

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"html"
	"net/url"
)

type pocketQQLyricData struct {
	Code, Crypt, Qrc int
	Lyric            *string
}

// QQ's public song service accepts the same MID used by the player.
// Request only the default timed text, without session or playback data.
func (c pocketSourceClient) qqLyrics(ctx context.Context, mid string) []pocketLine {
	if !pocketMid.MatchString(mid) || ctx.Err() != nil {
		return nil
	}
	payload, err := json.Marshal(map[string]any{"req_0": map[string]any{
		"module": "music.musichallSong.PlayLyricInfo",
		"method": "GetPlayLyricInfo",
		"param":  map[string]string{"songMID": mid},
	}})
	if err != nil {
		return nil
	}
	var response struct {
		Code    int
		Request struct {
			Code int
			Data *pocketQQLyricData
		} `json:"req_0"`
	}
	endpoint := "https://u.y.qq.com/cgi-bin/musicu.fcg?data=" + url.QueryEscape(string(payload))
	if c.metadata(ctx, endpoint, &response) != nil || response.Code != 0 || response.Request.Code != 0 {
		return nil
	}
	data := response.Request.Data
	if data == nil || data.Code != 0 || data.Crypt != 0 || data.Qrc != 0 {
		return nil
	}
	// Older responses lack the lyric field. Only in that case use the
	// original guest endpoint. An empty lyric or a refusal is final.
	if data.Lyric == nil {
		legacy := "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg?format=json&songmid=" + mid
		if c.metadata(ctx, legacy, data) != nil || data.Code != 0 || data.Crypt != 0 || data.Qrc != 0 || data.Lyric == nil {
			return nil
		}
	}
	raw, err := base64.StdEncoding.DecodeString(*data.Lyric)
	if err != nil {
		return nil
	}
	return pocketLyrics(html.UnescapeString(string(raw)))
}
