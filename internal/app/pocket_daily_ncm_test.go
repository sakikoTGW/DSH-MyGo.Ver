package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"image"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"time"
)

func pocketNCMTestPNG(t *testing.T, size int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, size, size))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pocketNCMTestClient(t *testing.T, reply func(string, map[string]any) string) *pocketDailyClient {
	t.Helper()
	n := newPocketNCMClient("fixture-node")
	n.run = func(ctx context.Context, node string, payload []byte) ([]byte, error) {
		t.Helper()
		var req struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if ctx.Err() != nil || node != "fixture-node" || json.Unmarshal(payload, &req, json.RejectUnknownMembers(true)) != nil || req.Params == nil {
			t.Fatal("invalid runner call")
		}
		return []byte(reply(req.Method, req.Params)), nil
	}
	return n
}

func TestPocketNCMLoginAndDaily(t *testing.T) {
	ctx := t.Context()
	picture := pocketNCMTestPNG(t, 96)
	const key = "qr-token+/="
	const session = "MUSIC_U=test-secret+/=; test=local"
	var state, calls int
	var refresh, expired bool
	n := pocketNCMTestClient(t, func(method string, params map[string]any) string {
		calls++
		switch method {
		case "login_qr_key":
			if len(params) != 0 {
				t.Fatal("unexpected key parameters")
			}
			return fmt.Sprintf(`{"code":200,"data":{"unikey":%q}}`, key)
		case "login_qr_create":
			if !reflect.DeepEqual(params, map[string]any{"key": key, "platform": "web", "qrimg": true, "ua": "pc"}) {
				t.Fatal("bad QR request fields")
			}
			return fmt.Sprintf(`{"code":200,"data":{"qrimg":"data:image/png;base64,%s"}}`, base64.StdEncoding.EncodeToString(picture))
		case "login_qr_check":
			if !reflect.DeepEqual(params, map[string]any{"key": key, "ua": "pc"}) {
				t.Fatal("bad QR status fields")
			}
			return fmt.Sprintf(`{"code":%d,"cookie":%q}`, state, session)
		case "recommend_songs":
			want := map[string]any{"cookie": session}
			if refresh {
				want["afresh"] = true
			}
			if !reflect.DeepEqual(params, want) {
				t.Fatal("bad session or refresh flag")
			}
			if expired {
				return `{"code":301}`
			}
			return `{"code":200,"data":{"dailySongs":[{"id":123,"name":"Sample","ar":[{"name":"Artist"}]}]}}`
		default:
			t.Fatal("unexpected method")
			return ""
		}
	})
	assertNoLogin := func(client *pocketDailyClient) {
		t.Helper()
		prev := calls
		if _, err := client.daily(ctx, false); err != errPocketDailyAuth || calls != prev {
			t.Fatal("anonymous lookup called the runner or skipped authorization")
		}
	}
	assertNoLogin(n)
	gotKey, gotPNG, err := n.qr(ctx)
	if err != nil || gotKey != key || !bytes.Equal(gotPNG, picture) || calls != 2 {
		t.Fatal("bad QR response", err)
	}
	if _, err := n.check(ctx, "unrelated-key"); err != errPocketDailyUnavailable || calls != 2 {
		t.Fatal("polled an unrelated QR code")
	}
	for _, code := range []int{801, 802, 803} {
		state = code
		prev := calls
		if got, err := n.check(ctx, key); got != code || err != nil || calls != prev+1 {
			t.Fatal("one request per check", got, err)
		}
		if code != 803 {
			assertNoLogin(n)
		}
	}
	n.cancelQR()
	for _, mode := range []bool{false, true} {
		refresh = mode
		tracks, err := n.daily(ctx, refresh)
		if err != nil || len(tracks) != 1 || tracks[0].ID != "netease:123" || tracks[0].Artist != "Artist" {
			t.Fatal("daily list unavailable after approval", err)
		}
	}
	other := newPocketNCMClient(n.node)
	other.run = n.run
	assertNoLogin(other)
	refresh, expired = false, true
	if _, err := n.daily(ctx, false); err != errPocketDailyAuth {
		t.Fatal("expired login was not recognized")
	}
	assertNoLogin(n)
}

func TestPocketNCMRejectsBadQR(t *testing.T) {
	for _, img := range []string{
		"https://example.invalid/qr.png", "data:image/png;base64,broken",
		base64.StdEncoding.EncodeToString(pocketNCMTestPNG(t, 513)),
		base64.StdEncoding.EncodeToString(pocketNCMTestPNG(t, 72)[:36]),
	} {
		n := pocketNCMTestClient(t, func(method string, _ map[string]any) string {
			if method == "login_qr_key" {
				return `{"code":200,"data":{"unikey":"test-only"}}`
			}
			return fmt.Sprintf(`{"code":200,"data":{"qrimg":%q}}`, img)
		})
		if key, data, err := n.qr(t.Context()); key != "" || data != nil || err != errPocketDailyUnavailable || n.pending != nil {
			t.Fatal("accepted malformed or oversized image")
		}
	}
}

func TestPocketNCMLateApproval(t *testing.T) {
	for _, tc := range []string{"cancel", "leave", "replace", "timeout", "expired", "empty", "malformed"} {
		t.Run(tc, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var n *pocketDailyClient
			n = pocketNCMTestClient(t, func(method string, _ map[string]any) string {
				if method != "login_qr_check" {
					t.Fatal("unexpected request")
				}
				// Interleave UI events with an approval already in flight.
				switch tc {
				case "cancel":
					cancel()
				case "leave":
					n.cancelQR()
				case "replace":
					n.pending = &pocketDailyLogin{key: "replacement", expires: time.Now().Add(time.Minute)}
				case "timeout":
					n.pending.expires = time.Now().Add(-time.Second)
				case "expired":
					return `{"code":800,"cookie":"ignored"}`
				case "empty":
					return `{"code":803,"cookie":""}`
				case "malformed":
					return `{"code":803,"cookie":"must-be-ignored","code":803}`
				}
				return `{"code":803,"cookie":"must-be-ignored"}`
			})
			n.pending = &pocketDailyLogin{key: "test", expires: time.Now().Add(time.Minute)}
			code, err := n.check(ctx, "test")
			if tc == "expired" || tc == "timeout" {
				if code != 800 || err != nil {
					t.Fatal("expected expiry")
				}
			} else if code != 0 || err != errPocketDailyUnavailable {
				t.Fatal("accepted invalid approval")
			}
			if tc == "replace" {
				if n.pending == nil || n.pending.key != "replacement" {
					t.Fatal("old response lost new attempt")
				}
			} else if n.pending != nil {
				t.Fatal("stale QR still active")
			}
			if _, err := n.daily(t.Context(), false); err != errPocketDailyAuth {
				t.Fatal("invalid or canceled approval established a session")
			}
		})
	}
}

func TestPocketNCMRejectsRunnerFailures(t *testing.T) {
	n := newPocketNCMClient("fixture-node")
	n.run = func(context.Context, string, []byte) ([]byte, error) {
		return nil, errors.New("fixture secret - must never reach UI")
	}
	if _, _, err := n.qr(t.Context()); err != errPocketDailyUnavailable {
		t.Fatal("leaked raw runner error")
	}
	session := "test-only"
	n.session = &session
	n.run = func(context.Context, string, []byte) ([]byte, error) {
		return []byte(`{"code":200,"data":{"dailySongs":[{"id":123,"name":"Sample"}]}}` + strings.Repeat(" ", 2<<20)), nil
	}
	if tracks, err := n.daily(t.Context(), false); tracks != nil || err != errPocketDailyUnavailable || n.session == nil {
		t.Fatal("accepted oversized response or invalidated a usable session")
	}
}

func TestPocketNCMSeparateQQSession(t *testing.T) {
	ctx := t.Context()
	png := pocketNCMTestPNG(t, 96)
	const secret = "fixture-secret"
	key := strings.Repeat("k", 256<<10)
	cookie := strings.Repeat("c", 64<<10)
	var code int
	var expired bool
	netease := pocketNCMTestClient(t, func(method string, params map[string]any) string {
		if params["sessionSecret"] != secret {
			t.Fatal("missing temporary session secret")
		}
		switch method {
		case "qq_qr_create":
			if len(params) != 1 {
				t.Fatal("unexpected QQ QR creation parameters")
			}
			return fmt.Sprintf(`{"code":200,"key":%q,"png":%q}`, key, base64.StdEncoding.EncodeToString(png))
		case "qq_qr_check":
			if len(params) != 2 || params["key"] != key {
				t.Fatal("unexpected QQ QR status parameters")
			}
			return fmt.Sprintf(`{"code":%d,"cookie":%q}`, code, cookie)
		case "qq_daily":
			if len(params) != 2 || params["cookie"] != cookie {
				t.Fatal("wrong QQ session")
			}
			if expired {
				return `{"code":401}`
			}
			return `{"code":200,"songs":[{"mid":"001AbCdEf12345","name":"Sample","artist":"Artist"}]}`
		default:
			t.Fatal("unexpected method")
			return ""
		}
	})
	q := newPocketQQClient(netease.node, secret)
	q.run = netease.run
	gotKey, gotPNG, err := q.qr(ctx)
	if err != nil || gotKey != key || !bytes.Equal(gotPNG, png) {
		t.Fatal("bad QQ QR response", err)
	}
	netease.cancelQR()
	for _, state := range []int{801, 802, 803} {
		code = state
		if got, err := q.check(ctx, key); err != nil || got != state {
			t.Fatal("bad QQ QR status", err)
		}
		if state != 803 {
			if _, err := q.daily(ctx, false); err != errPocketDailyAuth {
				t.Fatal("QQ lookup before approval")
			}
		}
	}
	if _, err := netease.daily(ctx, false); err != errPocketDailyAuth {
		t.Fatal("QQ approval affected NetEase")
	}
	if tracks, err := q.daily(ctx, true); err != nil || len(tracks) != 1 || tracks[0].Title != "Sample" {
		t.Fatal("QQ daily unavailable after approval", err)
	}
	expired = true
	if _, err := q.daily(ctx, false); err != errPocketDailyAuth || q.session != nil {
		t.Fatal("expired QQ session retained")
	}
	key += "x"
	if _, _, err := q.qr(ctx); err != errPocketDailyUnavailable {
		t.Fatal("accepted oversized QR state")
	}
	key = "fixture-key"
	if _, _, err := q.qr(ctx); err != nil {
		t.Fatal(err)
	}
	cookie += "x"
	if _, err := q.check(ctx, key); err != errPocketDailyUnavailable || q.session != nil {
		t.Fatal("accepted oversized session")
	}
}
