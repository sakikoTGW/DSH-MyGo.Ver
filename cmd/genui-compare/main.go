// Command genui-compare opens the canonical comparison of all 65 official GenUI
// types in a native WebView. The comparison service owns both implementations;
// this command never substitutes a demo spec or a hand-built browser imitation.
//
//	go run ./cmd/genui-compare
//	go run ./cmd/genui-compare -url http://127.0.0.1:3093/components.html
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const defaultPage = "http://127.0.0.1:3093/components.html"
const startCommand = `ops\genui-compare.cmd`

type compareApp struct {
	ctx      context.Context
	window   *mygo.Window
	web      *mygo.WebView
	page     string
	checking bool
	err      error
}

func (a *compareApp) view(c *ui.Context) {
	theme := c.Theme()
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Padding(10, 16).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "GenUI · 65 项真实实现比较").FontSize(13)
			ui.Text(c, a.page).FontSize(12).TextColor(theme.TextMuted).Grow(1)
			if !a.checking && ui.Button(c, "重新连接").Clicked() {
				a.connect()
			}
		})
		if a.checking {
			ui.Text(c, "正在连接比较服务……").Padding(24).TextColor(theme.TextMuted)
			return
		}
		if a.err != nil {
			ui.Column(c).FillWidth().Padding(24).Gap(12).Children(func() {
				ui.Text(c, "无法打开真实比较页").FontSize(20)
				ui.Text(c, a.err.Error()).TextColor(theme.TextMuted)
				ui.Text(c, "请在仓库根目录启动比较服务，然后点击“重新连接”：")
				ui.Text(c, startCommand)
				ui.Text(c, "请保持该终端中的比较服务运行。启动脚本会生成所需产物；服务地址不同时可使用 -url 参数。").TextColor(theme.TextMuted)
			})
			return
		}
		if a.web != nil {
			ui.WebView(c, a.web).Fill()
		}
	})
}

// connect probes off the UI thread so a missing service leaves the native
// startup instructions usable. Both failed HTTP responses and navigation
// failures keep their error visible until the user explicitly retries.
func (a *compareApp) connect() {
	if a.checking {
		return
	}
	a.checking, a.err = true, nil
	a.window.Invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 4*time.Second)
		defer cancel()
		err := probePage(ctx, a.page)
		mygo.RunOnMain(func() {
			if a.window.IsDestroyed() {
				return
			}
			a.checking, a.err = false, err
			if err == nil {
				a.loadPage()
			}
			a.window.Invalidate()
		})
	}()
}

func (a *compareApp) loadPage() {
	if a.web == nil {
		web, err := a.window.NewWebView(mygo.WebViewOptions{
			URL: "about:blank", Page: mygo.PageOptions{Untrusted: true},
		})
		if err != nil {
			a.err = fmt.Errorf("创建系统 WebView 失败：%w", err)
			return
		}
		a.web = web
		web.Page().OnPageTitleUpdated(func(e *mygo.TitleEvent) { e.PreventDefault() })
		web.Page().OnDidFailLoad(func(err *mygo.LoadError) {
			a.err = fmt.Errorf("比较页加载失败：%w", err)
			a.window.Invalidate()
		})
	}
	if err := a.web.Page().LoadURL(a.page); err != nil {
		a.err = fmt.Errorf("比较页加载失败：%w", err)
	}
}

func pageURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	parsed, err := url.ParseRequestURI(raw)
	if err != nil || parsed == nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", fmt.Errorf("-url 必须是完整的 HTTP(S) 比较页地址")
	}
	return parsed.String(), nil
}

func probePage(ctx context.Context, page string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, page, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("比较服务不可用：%w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("比较服务返回 %s：%s", response.Status, page)
	}
	return nil
}

func main() {
	rawPage := flag.String("url", defaultPage, "canonical GenUI comparison page URL")
	flag.Parse()
	page, err := pageURL(*rawPage)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app := &compareApp{ctx: ctx, page: page}
	mygo.App.SetName("genui-compare")
	mygo.App.WhenReady(func() {
		app.window = mygo.NewWindow(mygo.WindowOptions{
			Title: "GenUI · 官方与 MyGo 真实比较", Width: 1440, Height: 900,
			MinWidth: 900, Content: ui.View(app.view),
		})
		app.window.OnClosed(cancel)
		app.connect()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
