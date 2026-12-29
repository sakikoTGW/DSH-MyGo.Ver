package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"image/png"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Only explicit QR approval establishes a session. The runner receives each
// request on stdin and returns the public Node API's response body.
// The provider and its session are bound to this instance for its lifetime.
type pocketDailyClient struct {
	node, source, secret string
	run                  func(context.Context, string, []byte) ([]byte, error)

	mu      sync.Mutex
	pending *pocketDailyLogin
	session *string
}

type pocketDailyLogin struct {
	key     string
	expires time.Time
}

func newPocketNCMClient(node string) *pocketDailyClient {
	return &pocketDailyClient{node: node, source: pocketNetease, run: pocketDailyNode}
}

func newPocketQQClient(node, secret string) *pocketDailyClient {
	return &pocketDailyClient{node: node, source: pocketQQ, secret: secret, run: pocketDailyNode}
}

func (n *pocketDailyClient) request(ctx context.Context, method string, params map[string]any, limit int) ([]byte, error) {
	if n.run == nil || ctx.Err() != nil {
		return nil, errPocketDailyUnavailable
	}
	if n.source == pocketQQ {
		if strings.TrimSpace(n.secret) == "" {
			return nil, errPocketDailyUnavailable
		}
		params["sessionSecret"] = n.secret
	}
	payload, err := json.Marshal(map[string]any{"method": method, "params": params})
	if err != nil {
		return nil, errPocketDailyUnavailable
	}
	body, err := n.run(ctx, n.node, payload)
	if err != nil || ctx.Err() != nil || len(body) == 0 || len(body) > limit {
		return nil, errPocketDailyUnavailable
	}
	return body, nil
}

func (n *pocketDailyClient) daily(ctx context.Context, refresh bool) ([]pocketTrack, error) {
	n.mu.Lock()
	session := n.session
	n.mu.Unlock()
	if session == nil {
		return nil, errPocketDailyAuth
	}
	params := map[string]any{"cookie": *session}
	method, decode := "recommend_songs", decodePocketNeteaseDaily
	if n.source == pocketQQ {
		method, decode = "qq_daily", decodePocketQQDaily
	} else if refresh {
		params["afresh"] = true
	}
	body, err := n.request(ctx, method, params, 2<<20)
	if err != nil {
		return nil, err
	}
	tracks, err := decode(body)
	n.mu.Lock()
	defer n.mu.Unlock()
	// A late result cannot replace another account's list or clear its login.
	if n.session != session || ctx.Err() != nil {
		return nil, errPocketDailyUnavailable
	}
	if err == errPocketDailyAuth {
		n.session = nil
	} else if err == nil && n.source == pocketQQ {
		// The SDK may rotate its sealed token while serving a successful
		// request. Never commit an update from an old or interrupted session.
		var update struct {
			Cookie string `json:"rotatedCookie"`
		}
		if json.Unmarshal(body, &update) == nil && validPocketDailyToken(update.Cookie, 64<<10) {
			n.session = &update.Cookie
		}
	}
	return tracks, err
}

func (n *pocketDailyClient) cancelQR() {
	n.mu.Lock()
	n.pending = nil
	n.mu.Unlock()
}

func (n *pocketDailyClient) qr(ctx context.Context) (string, []byte, error) {
	if ctx.Err() != nil {
		return "", nil, errPocketDailyUnavailable
	}
	attempt := &pocketDailyLogin{}
	n.mu.Lock()
	n.pending = attempt
	n.mu.Unlock()

	key, encoded, err := n.makeQR(ctx)
	var data []byte
	if err == nil {
		data, err = decodePocketDailyQR(encoded)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.pending != attempt {
		return "", nil, errPocketDailyUnavailable
	}
	if err != nil || ctx.Err() != nil {
		n.pending = nil
		return "", nil, errPocketDailyUnavailable
	}
	attempt.key, attempt.expires = key, time.Now().Add(2*time.Minute)
	return key, data, nil
}

func validPocketDailyToken(value string, limit int) bool {
	return len(value) <= limit && strings.TrimSpace(value) != "" && !strings.ContainsFunc(value, unicode.IsControl)
}

func (n *pocketDailyClient) makeQR(ctx context.Context) (key, encoded string, err error) {
	if n.source == pocketQQ {
		body, err := n.request(ctx, "qq_qr_create", map[string]any{}, 512<<10)
		var reply struct {
			Code  int    `json:"code"`
			Key   string `json:"key"`
			Image string `json:"png"`
		}
		if err != nil || json.Unmarshal(body, &reply) != nil || reply.Code != 200 || !validPocketDailyToken(reply.Key, 256<<10) {
			return "", "", errPocketDailyUnavailable
		}
		return reply.Key, reply.Image, nil
	}
	// https://github.com/MFC-Creations/NeteaseCloudMusicApi/blob/v4.42.1/public/docs/home.md
	body, err := n.request(ctx, "login_qr_key", map[string]any{}, 128<<10)
	var ticket struct {
		Code int `json:"code"`
		Data struct {
			Key string `json:"unikey"`
		} `json:"data"`
	}
	if err != nil || json.Unmarshal(body, &ticket) != nil || ticket.Code != 200 || !validPocketDailyToken(ticket.Data.Key, 64<<10) || strings.ContainsFunc(ticket.Data.Key, unicode.IsSpace) {
		return "", "", errPocketDailyUnavailable
	}
	params := map[string]any{"key": ticket.Data.Key, "platform": "web", "qrimg": true, "ua": "pc"}
	body, err = n.request(ctx, "login_qr_create", params, 128<<10)
	var image struct {
		Code int `json:"code"`
		Data struct {
			Image string `json:"qrimg"`
		} `json:"data"`
	}
	if err != nil || json.Unmarshal(body, &image) != nil || image.Code != 200 {
		return "", "", errPocketDailyUnavailable
	}
	return ticket.Data.Key, image.Data.Image, nil
}

func decodePocketDailyQR(encoded string) ([]byte, error) {
	// Never resolve a remote QR URL. Bound the decoded dimensions before
	// allocating pixels, then check the full PNG.
	encoded = strings.TrimPrefix(encoded, "data:image/png;base64,")
	if len(encoded) > 192<<10 {
		return nil, errPocketDailyUnavailable
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errPocketDailyUnavailable
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != cfg.Height || cfg.Width > 512 {
		return nil, errPocketDailyUnavailable
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return nil, errPocketDailyUnavailable
	}
	return data, nil
}

func (n *pocketDailyClient) check(ctx context.Context, key string) (int, error) {
	n.mu.Lock()
	attempt := n.pending
	if attempt == nil || key == "" || attempt.key != key {
		n.mu.Unlock()
		return 0, errPocketDailyUnavailable
	}
	n.mu.Unlock()

	var reply struct {
		Code   int    `json:"code"`
		Cookie string `json:"cookie"`
	}
	if time.Now().Before(attempt.expires) {
		method, params := "login_qr_check", map[string]any{"key": key}
		if n.source == pocketQQ {
			method = "qq_qr_check"
		} else {
			params["ua"] = "pc"
		}
		body, err := n.request(ctx, method, params, 512<<10)
		if err != nil || json.Unmarshal(body, &reply) != nil {
			reply.Code = 0
		}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.pending != attempt {
		return 0, errPocketDailyUnavailable
	}
	if ctx.Err() != nil {
		n.pending = nil
		return 0, errPocketDailyUnavailable
	}
	if !time.Now().Before(attempt.expires) {
		reply.Code = 800
	}
	switch reply.Code {
	case 801, 802:
		return reply.Code, nil
	case 800:
		n.pending = nil
		return 800, nil
	case 803:
		if validPocketDailyToken(reply.Cookie, 64<<10) {
			n.pending = nil
			n.session = &reply.Cookie
			return 803, nil
		}
	}
	n.pending = nil
	return 0, errPocketDailyUnavailable
}
