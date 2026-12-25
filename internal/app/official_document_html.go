package app

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// One mounted renderer owns its operation and watches. Only dispatched UI
// callbacks mutate this state; workers retain immutable inputs and generations.
type documentHTMLState struct {
	path, session, tabID string
	interactive          bool
	mounted              bool
	loading              bool
	document             string
	err, watchErr        error
	generation           uint64
	mount                uint64
	cancel               context.CancelFunc
	rootCancel           context.CancelFunc
	root                 documentHTMLResource
	depCancel            context.CancelFunc
	view                 *mygo.WebView
	owner                *mygo.Window
	off                  []func()
	parent               context.Context
	files                documentHTMLFiles
	dispatch             func(func())
	invalidate           func()
}

func documentPreviewIsHTML(path string) bool {
	suffix := documentPreviewSuffix(path)
	return suffix == ".html" || suffix == ".htm"
}

func (state *documentPreviewState) closeHTML() {
	if state.html != nil {
		state.html.close()
		state.html = nil
	}
}

func (s *documentHTMLState) retireView() {
	for _, off := range s.off {
		off()
	}
	s.off = nil
	if s.view != nil && !s.view.IsDestroyed() {
		s.view.Destroy()
	}
	s.view, s.owner = nil, nil
}

func (s *documentHTMLState) stopOperation() {
	s.generation++
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.depCancel != nil {
		s.depCancel()
		s.depCancel = nil
	}
	s.retireView()
}

func (s *documentHTMLState) unmount() {
	s.stopOperation()
	if s.rootCancel != nil {
		s.rootCancel()
		s.rootCancel = nil
	}
	s.mounted, s.loading = false, false
}

func (s *documentHTMLState) close() {
	s.unmount()
	s.document = ""
	s.err, s.watchErr = nil, nil
}

// A mount leaving the native element tree cancels its reads/watchers and
// destroys its carrier. A replacement mount must not be closed by the old one.
type documentHTMLMount struct {
	state *documentHTMLState
	id    uint64
}

func (m *documentHTMLMount) Close() error {
	if m.state != nil && m.state.mount == m.id {
		m.state.unmount()
	}
	return nil
}

func (s *documentHTMLState) reload() {
	s.stopOperation()
	s.document, s.err, s.watchErr, s.loading = "", nil, nil, true
	generation, mode := s.generation, s.interactive
	ctx, cancel := context.WithCancel(s.parent)
	s.cancel = cancel
	files, session, path, id := s.files, s.session, s.path, s.tabID
	go func() {
		result := documentHTMLPrepare(ctx, files, session, path, id, mode)
		if ctx.Err() != nil {
			return
		}
		s.dispatch(func() {
			if ctx.Err() != nil || !s.mounted || s.generation != generation {
				return
			}
			s.loading, s.document, s.err = false, result.Document, result.Err
			s.watchRoot(result.Root)
			if mode {
				s.watchDependencies(result.Resources)
			}
			s.invalidate()
		})
	}()
}

func (s *documentHTMLState) watchRoot(resource documentHTMLResource) {
	if resource.Path == "" || s.files.Watch == nil {
		return
	}
	if s.rootCancel != nil && s.root.Path == resource.Path {
		return // Keep the root subscription when switching static/script mode.
	}
	if s.rootCancel != nil {
		s.rootCancel()
	}
	s.root = resource
	ctx, cancel := context.WithCancel(s.parent)
	s.rootCancel = cancel
	s.watch(ctx, resource)
}

func (s *documentHTMLState) watchDependencies(resources []documentHTMLResource) {
	if len(resources) == 0 || s.files.Watch == nil {
		return
	}
	ctx, cancel := context.WithCancel(s.parent)
	s.depCancel = cancel
	for _, resource := range resources {
		s.watch(ctx, resource)
	}
}

func (s *documentHTMLState) watch(ctx context.Context, resource documentHTMLResource) {
	files, session := s.files, s.session
	go func() {
		err := files.Watch(ctx, session, resource, func() {
			s.dispatch(func() {
				if ctx.Err() == nil && s.mounted {
					s.reload()
					s.invalidate()
				}
			})
		})
		if err != nil && ctx.Err() == nil {
			s.dispatch(func() {
				if ctx.Err() == nil && s.mounted {
					s.watchErr = err
					s.invalidate()
				}
			})
		}
	}()
}

func (s *documentHTMLState) syncMode(interactive bool) {
	if s.interactive != interactive {
		s.interactive = interactive
		s.reload()
	}
}

func (s *documentHTMLState) createView(owner *mygo.Window) error {
	if owner == nil {
		return errors.New("native HTML WebView requires a window")
	}
	if s.view != nil && !s.view.IsDestroyed() && s.owner == owner {
		return nil
	}
	s.retireView()
	generation := s.generation
	// data: is an opaque carrier, never a permissive file:// navigation. The
	// sandboxed child has exactly allow-scripts or no grants, no same-origin.
	documentURL := "data:text/html;base64," + base64.StdEncoding.EncodeToString([]byte(s.document))
	view, err := owner.NewWebView(mygo.WebViewOptions{URL: documentURL, Page: mygo.PageOptions{Untrusted: true}})
	if err != nil {
		return err
	}
	s.view, s.owner = view, owner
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
			s.invalidate()
		}
	}
	s.off = append(s.off, page.OnDidFailLoad(func(failure *mygo.LoadError) {
		if failure.URL == "about:blank" && failure.Code == 9 {
			return
		}
		failed(failure)
	}))
	s.off = append(s.off, page.OnRenderProcessGone(func(reason string) { failed(fmt.Errorf("HTML renderer: %s", reason)) }))
	return nil
}

func documentPreviewHTML(a *desktop, c *ui.Context, path string) {
	state := a.rightbarDocument()
	if state.html == nil {
		state.html = &documentHTMLState{path: path, session: a.sessionID}
	}
	s := state.html
	root := ui.Column(c).FillWidth().Grow(1).MinHeight(0).Role(ui.RoleGroup).Label(localizedText(c, "HTML 预览", "HTML preview"))
	mount := ui.Local(root, "html-preview-mount", func() documentHTMLMount {
		s.mount++
		return documentHTMLMount{state: s, id: s.mount}
	})
	if mount.state != s {
		_ = mount.Close()
		s.mount++
		*mount = documentHTMLMount{state: s, id: s.mount}
	}
	if !s.mounted {
		s.mounted = true
		s.parent = a.ctx
		if s.parent == nil {
			s.parent = context.Background()
		}
		if tab := a.rightbarCurrentTab(); tab != nil {
			s.tabID = tab.id
		}
		s.files = a.documentHTMLFileService()
		s.dispatch = a.onRuntimeUI
		s.invalidate = a.invalidateRightbarNativeWindows
		s.interactive = a.settings.developerTools
		s.reload()
	} else {
		s.syncMode(a.settings.developerTools)
	}
	root.Children(func() {
		if s.watchErr != nil {
			ui.Text(c, localizedText(c, "自动刷新不可用：", "Automatic reload unavailable: ")+documentHTMLFailureText(s.watchErr)).
				Wrap().FontSize(12).TextColor(c.Theme().Warning).Role(ui.RoleStatus)
		}
		switch {
		case s.loading:
			a.rightbarNote(c, officialText(c, "文档渲染中..."))
		case s.err != nil:
			ui.Column(c).FillWidth().Grow(1).Center().Gap(8).Padding(20).Children(func() {
				ui.Text(c, localizedText(c, "无法预览 HTML 文件", "Unable to preview this HTML file")).Role(ui.RoleAlert).TextColor(c.Theme().Danger)
				ui.Text(c, documentHTMLFailureText(s.err)).Wrap().MaxWidth(480).FontSize(12).TextColor(c.Theme().TextMuted)
				if ui.Button(c, officialText(c, "重试")).Clicked() {
					s.reload()
					c.Invalidate()
				}
			})
		case a.window == nil:
			// ui.Tester can paint this native shell, not a system WebView. Do not
			// substitute an image/browser mock or claim authored HTML painted.
			a.rightbarNote(c, localizedText(c, "HTML 已准备；无窗口模式不绘制原生 WebView。", "HTML prepared; native WebView painting is unavailable without a window."))
		default:
			if err := s.createView(a.window); err != nil {
				s.err = err
				c.Invalidate()
				return
			}
			ui.WebView(c, s.view).FillWidth().Grow(1).MinHeight(0).Label(localizedText(c, "HTML 预览", "HTML preview"))
		}
	})
}
