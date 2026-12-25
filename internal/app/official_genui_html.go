package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"dsh-mygo/internal/features/genui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// genuiHTMLView belongs to one mounted native element. Only the main thread
// changes its fields; the cancellable reader returns reports through RunOnMain.
// Closing advances the generation before destroying the view, so late reports
// from a replaced fragment cannot change its successor.
type genuiHTMLView struct {
	owner        *mygo.Window
	view         *mygo.WebView
	fragment     string
	title        string
	document     string
	theme        string
	themes       chan string
	err          error
	contentError string
	height       float32
	ready        bool
	generation   uint64
	cancel       context.CancelFunc
	off          []func()
}

func (s *genuiHTMLView) Close() error {
	s.generation++
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.themes = nil
	for _, off := range s.off {
		off()
	}
	s.off = nil
	if s.view != nil && !s.view.IsDestroyed() {
		s.view.Destroy()
	}
	s.view = nil
	return nil
}

func (a *desktop) genuiHTML(c *ui.Context, node genui.Node) ui.Element {
	fragment, title := node.String("html"), node.String("title")
	label := title
	if strings.TrimSpace(label) == "" {
		label = localizedText(c, "自由展示区", "Custom visual")
	}
	root := ui.Column(c).FillWidth().Gap(6).Role(ui.RoleGroup).Label(label)
	state := ui.Local(root, "genui-html", func() genuiHTMLView { return genuiHTMLView{} })
	// Theme changes use the official theme bridge, preserving the prototype's
	// controls and script state. Only a changed fragment/title/owner rebuilds it.
	if state.document == "" || state.fragment != fragment || state.title != title || state.owner != a.window {
		state.load(a.window, fragment, title, c.Theme())
	} else {
		state.setTheme(genuiHTMLTheme(c.Theme()))
	}
	root.Children(func() {
		if state.err != nil {
			ui.Text(c, localizedText(c, "无法显示 HTML 沙箱：", "Unable to display the HTML sandbox: ")+state.err.Error()).
				Wrap().TextColor(c.Theme().Danger).Role(ui.RoleAlert)
		} else if state.view != nil {
			// visual has no authored height field. The HTML default is 150 until
			// its opaque child reports content height, with a 4096px ceiling.
			ui.WebView(c, state.view).FillWidth().Height(state.height).MinHeight(0).Shrink(0).Label(label)
		}
		if state.contentError != "" {
			ui.Text(c, localizedText(c, "展示内容运行出错。", "This visual could not run. ")+state.contentError).
				FontSize(12).Wrap().TextColor(c.Theme().Danger).Role(ui.RoleAlert)
		}
	})
	return root
}

func (s *genuiHTMLView) load(owner *mygo.Window, fragment, title string, theme *ui.Theme) {
	_ = s.Close()
	s.owner, s.fragment, s.title = owner, fragment, title
	s.document, s.theme = genuiHTMLDocument(fragment, title, theme), genuiHTMLTheme(theme)
	s.err, s.contentError, s.height, s.ready = nil, "", 150, false
	if owner == nil {
		s.err = fmt.Errorf("窗口尚未就绪")
		return
	}
	// Never bind trusted IPC or a preload to model-authored HTML. The shared
	// document additionally keeps its child opaque and network-isolated.
	// A single initial data document avoids WebView2 cancelling an explicit
	// about:blank navigation when LoadHTML immediately follows it.
	documentURL := "data:text/html;base64," + base64.StdEncoding.EncodeToString([]byte(s.document))
	s.view, s.err = owner.NewWebView(mygo.WebViewOptions{
		URL: documentURL, Page: mygo.PageOptions{Untrusted: true},
	})
	if s.err != nil {
		return
	}
	view, generation := s.view, s.generation
	page := view.Page()
	s.off = append(s.off, page.OnWillNavigate(func(event *mygo.NavigateEvent) {
		if event.URL != documentURL && event.URL != "about:blank" && event.URL != "about:srcdoc" {
			event.PreventDefault()
		}
	}))
	s.off = append(s.off, page.OnPageTitleUpdated(func(event *mygo.TitleEvent) { event.PreventDefault() }))
	page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	failed := func(err error) {
		if s.generation == generation && s.view == view {
			s.err = err
			owner.Invalidate()
		}
	}
	s.off = append(s.off, page.OnDidFailLoad(func(err *mygo.LoadError) {
		if err.URL == "about:blank" && err.Code == 9 {
			return // Browser-created blank startup page, never our data document.
		}
		failed(err)
	}))
	s.off = append(s.off, page.OnRenderProcessGone(func(reason string) { failed(fmt.Errorf("%s", reason)) }))
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.themes = make(chan string, 1)
	go s.readReports(ctx, owner, view, generation, s.theme, s.themes)
}

func (s *genuiHTMLView) setTheme(theme string) {
	if s.theme == theme {
		return
	}
	s.theme = theme
	if s.themes == nil {
		return
	}
	// Keep only the newest requested theme while a native evaluation is in flight.
	select {
	case <-s.themes:
	default:
	}
	s.themes <- theme
}

func (s *genuiHTMLView) readReports(ctx context.Context, owner *mygo.Window, view *mygo.WebView, generation uint64, theme string, themes <-chan string) {
	ticks := time.NewTicker(100 * time.Millisecond)
	defer ticks.Stop()
	lastTheme := ""
	for {
		if ctx.Err() != nil || view.IsDestroyed() {
			return
		}
		select {
		case theme = <-themes:
		default:
		}
		code := "window.__genuiVisual || null"
		if theme != lastTheme {
			// This runs in our outer policy document, never in or through the
			// child's DOM. The outer validates message source and forwards theme.
			code = "(()=>{const state=window.__genuiVisual;if(state?.ready)window.postMessage({bridge:'dsh-genui:visual',type:'theme',value:" + theme + "},'*');return state||null})()"
		}
		evalContext, cancel := context.WithTimeout(ctx, time.Second)
		report, err := view.Page().EvalContext(evalContext, code)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			if record, ok := report.(map[string]any); ok && record["ready"] == true {
				lastTheme = theme
			}
			mygo.RunOnMain(func() {
				if ctx.Err() == nil && s.generation == generation && s.view == view && s.applyReport(report) {
					owner.Invalidate()
				}
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-ticks.C:
		}
	}
}

func (s *genuiHTMLView) applyReport(report any) bool {
	record, ok := report.(map[string]any)
	if !ok {
		return false
	}
	changed := false
	if ready, ok := record["ready"].(bool); ok && s.ready != ready {
		s.ready, changed = ready, true
	}
	if height, ok := record["height"].(float64); ok && !math.IsNaN(height) && !math.IsInf(height, 0) && height >= 0 {
		height := float32(min(4096, math.Ceil(height)))
		if s.height != height {
			s.height, changed = height, true
		}
	}
	if message, ok := record["error"].(string); ok {
		if runes := []rune(message); len(runes) > 800 {
			message = string(runes[:800])
		}
		if s.contentError != message {
			s.contentError, changed = message, true
		}
	}
	return changed
}

func genuiHTMLTheme(theme *ui.Theme) string {
	color := func(value ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", value.R, value.G, value.B) }
	scheme := "light"
	if int(theme.Background.R)+int(theme.Background.G)+int(theme.Background.B) < 3*128 {
		scheme = "dark"
	}
	value, _ := json.Marshal(map[string]string{
		"color-scheme": scheme, "--foreground": color(theme.Text), "--background": color(theme.Background),
		"--primary": color(theme.Accent), "--muted-foreground": color(theme.TextMuted),
		"--border": color(theme.Border), "--font-size-base": "14px", "--viz-series-1": "var(--primary)",
	})
	return string(value)
}

func genuiHTMLDocument(fragment, title string, theme *ui.Theme) string {
	return genui.VisualDocument(fragment, title, theme)
}
