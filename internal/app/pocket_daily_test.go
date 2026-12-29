package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Each in-process provider gets a new key per scan. No Node processes,
// accounts, network or audio devices are needed.
type pocketDailyFixture struct {
	codes, checks, lists int
	key, secret          string
	failNext             bool
}

func pocketDailyCheckerboard(t *testing.T) string {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 128, 128))
	for i := range img.Pix {
		if (i%128/8+i/128/8)%2 == 0 {
			img.Pix[i] = 255
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func stubPocketDaily(t *testing.T, s *shelfController) (netease, qq *pocketDailyFixture) {
	t.Helper()
	netease, qq = &pocketDailyFixture{}, &pocketDailyFixture{}
	qr := pocketDailyCheckerboard(t)
	s.pocket.daily.run = func(ctx context.Context, _ string, payload []byte) ([]byte, error) {
		var req struct {
			Method string `json:"method"`
			Params struct {
				Secret  string `json:"sessionSecret"`
				Key     string `json:"key"`
				Cookie  string `json:"cookie"`
				Refresh bool   `json:"afresh"`
			} `json:"params"`
		}
		if ctx.Err() != nil || json.Unmarshal(payload, &req) != nil {
			t.Fatal("bad daily lookup")
		}
		f, cookie := netease, "fixture-netease"
		if strings.HasPrefix(req.Method, "qq_") {
			f, cookie = qq, "fixture-qq"
			if req.Method == "qq_qr_create" {
				f.secret = req.Params.Secret
			}
			if len(f.secret) != 43 || req.Params.Secret != f.secret {
				t.Fatal("missing or inconsistent QQ session secret")
			}
		} else if req.Params.Secret != "" {
			t.Fatal("QQ secret leaked to NetEase")
		}
		switch req.Method {
		case "login_qr_key", "qq_qr_create":
			f.codes++
			f.key = fmt.Sprintf("%s-%d", cookie, f.codes)
			f.checks = 0
			if f.failNext {
				f.failNext = false
				return nil, errPocketDailyUnavailable
			}
			if f == qq {
				return fmt.Appendf(nil, `{"code":200,"key":%q,"png":%q}`, f.key, qr), nil
			}
			return fmt.Appendf(nil, `{"code":200,"data":{"unikey":%q}}`, f.key), nil
		case "login_qr_create":
			if req.Params.Key != f.key {
				t.Fatal("wrong QR key")
			}
			return fmt.Appendf(nil, `{"code":200,"data":{"qrimg":"data:image/png;base64,%s"}}`, qr), nil
		case "login_qr_check", "qq_qr_check":
			if req.Params.Key != f.key {
				t.Fatal("polled stale QR")
			}
			f.checks++
			if f.checks == 1 {
				return []byte(`{"code":802}`), nil
			}
			return fmt.Appendf(nil, `{"code":803,"cookie":%q}`, cookie), nil
		case "recommend_songs", "qq_daily":
			if f.checks != 2 || req.Params.Cookie != cookie {
				t.Fatal("recommendations requested before confirmation or with wrong session")
			}
			f.lists++
			if f == qq {
				return []byte(`{"code":200,"songs":[{"mid":"mockTrack00001","name":"半片晚霞","artist":"北岸"}]}`), nil
			}
			if req.Params.Refresh != (f.lists > 1) {
				t.Fatal("unexpected refresh flag")
			}
			if f.lists > 2 {
				return nil, errPocketDailyUnavailable
			}
			return fmt.Appendf(nil, `{"code":200,"data":{"dailySongs":[{"id":2222,"name":"水面慢半拍 · %d","ar":[{"name":"纸屿电台"}]},{"id":2223,"name":"雪线以南三里","ar":[{"name":"蓝砾合唱团"}]},{"id":2224,"name":"湖心寄存处","ar":[{"name":"沐斜"}]},{"id":2225,"name":"潮汐借火","ar":[{"name":"绘岸双人组"}]}]}}`, f.lists), nil
		default:
			t.Fatal("unexpected provider or method")
			return nil, errPocketDailyUnavailable
		}
	}
	return netease, qq
}

func checkPocketDailyScan(t *testing.T, v *ui.Tester, page *pocketDailyPage, f *pocketDailyFixture, label string) {
	t.Helper()
	if !page.auth || page.qr == nil || page.key == "" || page.key != f.key || f.checks != 0 || !v.HasText(label) || v.HasText("获取登录二维码") || v.HasText("重新获取二维码") {
		t.Fatal("missing automatic QR or unexpected manual login prompt", v.Texts())
	}
}

func confirmPocketDaily(t *testing.T, v *ui.Tester, page *pocketDailyPage, f *pocketDailyFixture) {
	t.Helper()
	page.nextCheck = time.Now().Add(-time.Second)
	v.Frame()
	if f.checks != 1 || f.lists != 0 || page.hint != "请在手机上确认" || !page.auth {
		t.Fatal("confirmation was not requested", v.Texts())
	}
	page.nextCheck = time.Now().Add(-time.Second)
	v.Frame()
	v.Frame()
	if f.checks != 2 || f.lists != 1 || page.qr != nil || page.key != "" || page.auth {
		t.Fatal("login did not open the recommendations", v.Texts())
	}
}

func TestPocketDailyBrowseAndRefresh(t *testing.T) {
	s, v, _ := pocketLibraryTester(t)
	netease, qq := stubPocketDaily(t, s)
	p := &s.pocket
	before := slices.Clone(p.tracks)
	revision := p.revision
	shelfClick(t, v, "歌单")
	if netease.codes != 0 || qq.codes != 0 {
		t.Fatal("sign-in started before daily picks opened")
	}
	shelfClick(t, v, "每日推荐")
	checkPocketDailyScan(t, v, p.browser.daily, netease, "用网易云音乐扫码")
	if netease.codes != 1 || qq.codes != 0 {
		t.Fatal("unexpected QR requests for initial page")
	}
	shelfTestImage(t, v, "native-daily-setup")
	confirmPocketDaily(t, v, p.browser.daily, netease)
	if !v.HasText("水面慢半拍 · 1") || p.daily.clients[pocketNetease] == nil {
		t.Fatal(v.Texts())
	}
	shelfTestImage(t, v, "native-daily")
	shelfClick(t, v, "刷新推荐")
	if !v.HasText("水面慢半拍 · 2") || netease.lists != 2 {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "刷新推荐")
	if !v.HasText("水面慢半拍 · 2") || p.notice == "" || netease.lists != 3 {
		t.Fatal("refresh failure lost snapshot", v.Texts())
	}
	shelfClick(t, v, "QQ 音乐")
	checkPocketDailyScan(t, v, p.browser.daily, qq, "用手机 QQ 扫码")
	if v.HasText("水面慢半拍 · 2") || p.browser.daily.source != pocketQQ || qq.codes != 1 {
		t.Fatal("source data leak or extra QR", v.Texts())
	}
	confirmPocketDaily(t, v, p.browser.daily, qq)
	if !v.HasText("半片晚霞") || len(p.daily.clients) != 2 {
		t.Fatal("QQ recommendations not shown", v.Texts())
	}
	shelfClick(t, v, "网易云音乐")
	if netease.codes != 1 || netease.lists != 3 || !v.HasText("水面慢半拍 · 2") || v.HasText("半片晚霞") {
		t.Fatal("returned to a different list", v.Texts())
	}
	shelfClick(t, v, "连接选项")
	if err := v.ChooseMenuItem("断开当前账号"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	checkPocketDailyScan(t, v, p.browser.daily, netease, "用网易云音乐扫码")
	if netease.codes != 2 || netease.lists != 3 || p.daily.clients[pocketNetease] != nil || len(p.daily.snapshots[pocketNetease].tracks) > 0 || v.HasText("水面慢半拍 · 2") {
		t.Fatal("disconnect retained account state or reconnected", v.Texts())
	}
	shelfClick(t, v, "QQ 音乐")
	if qq.codes != 1 || qq.lists != 1 || !v.HasText("半片晚霞") || p.daily.clients[pocketQQ] == nil {
		t.Fatal("disconnect cleared the other account", v.Texts())
	}
	if p.revision != revision || !slices.Equal(before, p.tracks) || p.playing {
		t.Fatal("browsing started playback or edited queue")
	}
}

func TestPocketDailyQRStopsAndResumes(t *testing.T) {
	s, v, _ := pocketLibraryTester(t)
	netease, _ := stubPocketDaily(t, s)
	v.SetSize(320, s.pocketHeight())
	shelfClick(t, v, "歌单")
	shelfClick(t, v, "每日推荐")
	page := s.pocket.browser.daily
	checkPocketDailyScan(t, v, page, netease, "用网易云音乐扫码")
	shelfTestImage(t, v, "native-daily-setup-320")
	firstKey, firstClient := page.key, page.client
	shelfClick(t, v, "返回上一级")
	if page.qr != nil || page.key != "" || netease.checks != 0 || firstClient.pending != nil {
		t.Fatal("scan kept polling after leaving")
	}
	netease.failNext = true
	shelfClick(t, v, "每日推荐")
	v.Frame()
	if !v.HasText("重新获取二维码") || netease.codes != 2 || s.pocket.browser.daily.qr != nil {
		t.Fatal("login failure should offer retry without restarting automatically", v.Texts())
	}
	shelfClick(t, v, "重新获取二维码")
	page = s.pocket.browser.daily
	checkPocketDailyScan(t, v, page, netease, "用网易云音乐扫码")
	if page.key == firstKey || netease.codes != 3 {
		t.Fatal("reopening login reused the previous code")
	}
	confirmPocketDaily(t, v, page, netease)
	shelfTestImage(t, v, "native-daily-320")
	if !v.HasText("水面慢半拍 · 1") {
		t.Fatal("no recommendations after retry", v.Texts())
	}
}
