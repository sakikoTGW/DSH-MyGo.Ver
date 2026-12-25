// Plugin-sandbox is an isolated native MyGo window for trying DSH Client bundles.
// It never attaches to or changes the user's running DSH Host/profile.
package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"dsh-mygo/internal/plugins/dshclient/reacthost"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	_ "github.com/egoist/mygo/plugins/automation"
	"github.com/egoist/mygo/ui"
)

//go:embed demo-client.js
var demoSource []byte

const sandboxSession = "mygo-plugin-sandbox"

type packageEntry struct {
	Name, Version, Dir, Client, Description string
	Builtin                                 bool
	Problem                                 string
}

type sandbox struct {
	modules, profile, state string
	catalog                 []packageEntry
	selected                int
	path, query             string
	host                    *reacthost.Host
	runtime                 *reacthost.Runtime
	bundle                  *reacthost.BrowserBundle
	slot                    int
	problem                 string
	events                  []string
}

func main() {
	modules := flag.String("modules", `E:\mygo-debug-state\react-probe\node_modules`, "React runtime modules")
	profile := flag.String("profile", defaultProfile(), "read-only plugin discovery directory")
	state := flag.String("state", "", "sandbox-only window data directory")
	initial := flag.String("plugin", "", "initial plugin directory or Client bundle")
	flag.Parse()
	if *state == "" {
		executable, _ := os.Executable()
		*state = filepath.Join(filepath.Dir(executable), "plugin-sandbox-state")
	}
	if err := os.MkdirAll(*state, 0755); err != nil {
		log.Fatal(err)
	}
	if output, err := os.OpenFile(filepath.Join(*state, "sandbox.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600); err == nil {
		defer output.Close()
		log.SetOutput(output)
		os.Stdout, os.Stderr = output, output
	}
	s := newSandbox(*modules, *profile, *state)
	if *initial != "" {
		s.path = *initial
		s.loadPath(*initial)
	} else {
		s.selectPackage(0)
	}
	mygo.App.SetName("MyGo DSH Plugin Sandbox")
	mygo.App.SetPath(mygo.PathUserData, *state)
	mygo.App.SetLanguages("zh-CN", "en")
	mygo.Theme.SetSource(mygo.ThemeDark)
	mygo.App.WhenReady(func() {
		window := mygo.NewWindow(mygo.WindowOptions{
			Title: "MyGo · DSH 插件沙盒", Width: 1180, Height: 800,
			MinWidth: 880, MinHeight: 620, BackgroundColor: "#1b1b1c", Content: ui.View(s.view),
		})
		window.OnClosed(func() { s.closeBundle(); mygo.App.Quit() })
		window.Show()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func defaultProfile() string {
	if configured := os.Getenv("DSH_PROFILE_DIR"); configured != "" {
		return configured
	}
	userDir, _ := os.UserHomeDir()
	return filepath.Join(userDir, ".dsh", "profiles", "desktop")
}

func newSandbox(modules, profile, state string) *sandbox {
	s := &sandbox{modules: modules, profile: profile, state: state, selected: -1}
	s.catalog = append([]packageEntry{{Name: "插件交互示例", Description: "沙盒自带的 DSH 格式示例，操作数据仅存在本窗口。", Builtin: true}}, discoverPackages(filepath.Join(profile, "node_modules"))...)
	return s
}

// discoverPackages reads installed manifests. It does not alter enablement,
// execute Host code, or assume that a Host-only bundle has a Client UI.
func discoverPackages(root string) []packageEntry {
	var out []packageEntry
	entries, _ := os.ReadDir(root)
	appendPackage := func(dir string) {
		entry, ok := readPackage(dir)
		if ok {
			out = append(out, entry)
		}
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		if strings.HasPrefix(entry.Name(), "@") {
			children, _ := os.ReadDir(dir)
			for _, child := range children {
				appendPackage(filepath.Join(dir, child.Name()))
			}
		} else {
			appendPackage(dir)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func readPackage(dir string) (packageEntry, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return packageEntry{}, false
	}
	var manifest struct {
		Name        string                     `json:"name"`
		Version     string                     `json:"version"`
		Description string                     `json:"description"`
		DSH         map[string]json.RawMessage `json:"dsh"`
		Exports     map[string]json.RawMessage `json:"exports"`
	}
	if json.Unmarshal(data, &manifest) != nil || manifest.Name == "" || len(manifest.DSH) == 0 {
		return packageEntry{}, false
	}
	entry := packageEntry{Name: manifest.Name, Version: manifest.Version, Dir: dir, Description: manifest.Description}
	if raw, exists := manifest.Exports["./client"]; exists {
		if client := exportTarget(raw); client != "" {
			entry.Client = filepath.Join(dir, filepath.FromSlash(client))
		}
	}
	if _, client := manifest.DSH["client"]; client && entry.Client == "" {
		entry.Problem = "包声明了 Client，但没有可解析的 ./client 导出。"
	}
	return entry, true
}

func exportTarget(raw json.RawMessage) string {
	var target string
	if json.Unmarshal(raw, &target) == nil {
		return target
	}
	var conditions map[string]json.RawMessage
	if json.Unmarshal(raw, &conditions) != nil {
		return ""
	}
	for _, key := range []string{"browser", "import", "default", "require"} {
		if value, ok := conditions[key]; ok {
			if target := exportTarget(value); target != "" {
				return target
			}
		}
	}
	return ""
}

func (s *sandbox) record(event string) {
	log.Print(event)
	s.events = append(s.events, event)
	if len(s.events) > 8 {
		s.events = s.events[len(s.events)-8:]
	}
}

func (s *sandbox) closeBundle() {
	if s.bundle != nil {
		if err := s.bundle.Close(); err != nil {
			s.record("卸载失败：" + err.Error())
		}
	}
	s.host, s.runtime, s.bundle, s.slot = nil, nil, nil, 0
}

func (s *sandbox) selectPackage(index int) {
	if index < 0 || index >= len(s.catalog) {
		return
	}
	s.selected = index
	entry := s.catalog[index]
	s.path, s.problem = entry.Dir, ""
	s.closeBundle()
	if entry.Builtin {
		s.loadSource(demoSource)
		return
	}
	if entry.Problem != "" {
		s.problem = entry.Problem
		return
	}
	if entry.Client == "" {
		return
	}
	s.loadFile(entry.Client)
}

func (s *sandbox) loadPath(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	s.closeBundle()
	s.problem = ""
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		entry, ok := readPackage(path)
		if !ok {
			s.problem = "目录中没有 DSH 插件的 package.json。"
			return
		}
		if entry.Client == "" {
			s.problem = "这个包没有可加载的 Client 界面。"
			return
		}
		s.selected = -1
		for i := range s.catalog {
			if s.catalog[i].Dir == path {
				s.selected = i
				break
			}
		}
		s.loadFile(entry.Client)
		return
	}
	s.selected = -1
	s.loadFile(path)
}

func (s *sandbox) loadFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		s.problem = err.Error()
		return
	}
	s.record("读取原始 Client：" + path)
	s.loadSource(data)
}

func (s *sandbox) loadSource(source []byte) {
	host := reacthost.NewHost()
	host.SetStyles(demoStyles())
	host.Actions = func(name, _ string) { s.record("插件请求：" + name + "（未连接 Host，未执行）") }
	runtime, err := reacthost.NewRuntime(s.modules, host)
	if err != nil {
		s.problem = err.Error()
		return
	}
	bundle, err := runtime.LoadBrowserBundle(source, reacthost.BrowserBundleOptions{SessionID: sandboxSession, Locale: map[string]string{}})
	if err != nil {
		s.problem = err.Error()
		s.record("加载未完成：" + err.Error())
		return
	}
	s.host, s.runtime, s.bundle = host, runtime, bundle
	s.record(fmt.Sprintf("已执行 %s 的 Client；注册 %d 个插槽", bundle.ID, len(bundle.Slots)))
	for _, pending := range bundle.Pending {
		s.record("等待插件依赖 " + pending)
	}
	if len(bundle.Slots) == 0 {
		return
	}
	if err := bundle.RenderSlot(0); err != nil {
		s.problem = err.Error()
		return
	}
	if _, err := runtime.Pump(200); err != nil {
		s.problem = err.Error()
	}
}

func (s *sandbox) view(c *ui.Context) {
	if s.runtime != nil {
		if ran, err := s.runtime.Pump(200); err != nil {
			s.problem = err.Error()
		} else if ran {
			c.Invalidate()
		}
	}
	bg, side, border := ui.Hex("#1b1b1c"), ui.Hex("#171718"), ui.Hex("#343438")
	ui.Column(c).Fill().Background(bg).Children(func() {
		ui.Row(c).FillWidth().Height(76).Shrink(0).Padding(16, 24).AlignItems(ui.Center).BorderWidth(0, 0, 0.5, 0).BorderColor(border).Children(func() {
			ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, "DSH 插件沙盒").FontSize(20).FontWeight(500)
				ui.Text(c, "MyGo 原生界面 · 独立运行").FontSize(12).TextColor(c.Theme().TextMuted)
			})
			if ui.Button(c, "重新加载").Height(32).Clicked() {
				if s.selected >= 0 {
					s.selectPackage(s.selected)
				} else {
					s.loadPath(s.path)
				}
			}
		})
		ui.Row(c).Grow(1).MinHeight(0).FillWidth().AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Width(258).Shrink(0).Background(side).BorderWidth(0, 0.5, 0, 0).BorderColor(border).Children(func() {
				ui.Column(c).FillWidth().Gap(10).Padding(18, 16, 12).Children(func() {
					ui.Textf(c, "发现 %d 个 DSH 插件包", len(s.catalog)-1).FontSize(13).FontWeight(500)
					ui.TextInput(c, &s.query).Label("筛选插件").Placeholder("筛选插件").FillWidth().Height(32)
				})
				ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Padding(0, 8, 12).Children(func() {
					for i, entry := range s.catalog {
						if !strings.Contains(strings.ToLower(entry.Name), strings.ToLower(s.query)) {
							continue
						}
						row := ui.ButtonBase(c.Key(i)).FillWidth().Column().Padding(10, 10).Gap(4).Radius(6).Label(entry.Name)
						if i == s.selected {
							row.Background(ui.Hex("#2d2d31"))
						} else if row.Hovered() {
							row.Background(c.Theme().SurfaceHover)
						}
						row.Children(func() {
							ui.Text(c, entry.Name).FontSize(13).FillWidth().MaxLines(2)
							label := "Client 界面"
							if entry.Builtin {
								label = "沙盒自带示例"
							} else if entry.Client == "" {
								label = "Host 插件"
							}
							ui.Text(c, label).FontSize(11).TextColor(c.Theme().TextMuted)
						})
						if row.Clicked() {
							s.selectPackage(i)
							c.Invalidate()
						}
					}
				})
			})
			ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
				ui.Row(c).FillWidth().Padding(16, 24).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c, &s.path).Label("插件目录或 Client 文件").Placeholder("插件目录或 Client .js 文件").Height(34).Grow(1).MinWidth(0)
					if ui.Button(c, "加载").Height(34).Clicked() {
						s.loadPath(s.path)
						c.Invalidate()
					}
				})
				ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Padding(4, 24, 24).Children(func() { s.preview(c) })
				ui.Column(c).FillWidth().Shrink(0).Padding(12, 24).Gap(5).BorderWidth(0.5, 0, 0, 0).BorderColor(border).Children(func() {
					ui.Text(c, "运行记录").FontSize(12).TextColor(c.Theme().TextMuted)
					start := max(0, len(s.events)-3)
					for _, event := range s.events[start:] {
						ui.Text(c, event).FontSize(11).TextColor(c.Theme().TextMuted).FillWidth().MaxLines(2).Selectable()
					}
				})
			})
		})
	})
}

func (s *sandbox) preview(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		if s.selected >= 0 && s.selected < len(s.catalog) {
			entry := s.catalog[s.selected]
			ui.Text(c, entry.Name).FontSize(18).FontWeight(500).FillWidth()
			if entry.Description != "" {
				ui.Text(c, entry.Description).FontSize(13).FixedLineHeight(21).TextColor(c.Theme().TextMuted).FillWidth().MaxLines(4)
			}
			if !entry.Builtin && entry.Client == "" && entry.Problem == "" {
				ui.Text(c, "这个包只有 Host 能力，没有独立的 Client 界面。").FontSize(14).FillWidth()
				ui.Text(c, "当前沙盒没有启动 DSH Host，因此没有运行此包的服务或工具。").FontSize(13).TextColor(c.Theme().TextMuted).FillWidth()
				return
			}
		}
		if s.problem != "" {
			ui.Text(c, "加载未完成").FontSize(16).TextColor(c.Theme().Danger)
			ui.Text(c, s.problem).FontSize(13).FixedLineHeight(20).FillWidth().Selectable()
			ui.Text(c, "这是当前适配器遇到的真实错误。插件原文件未修改。").FontSize(12).TextColor(c.Theme().TextMuted).FillWidth()
			return
		}
		if s.bundle == nil {
			return
		}
		if len(s.bundle.Slots) == 0 {
			ui.Text(c, "Client 已执行，但没有注册可预览的插槽。").FontSize(13).FillWidth()
			return
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "插槽").FontSize(12).TextColor(c.Theme().TextMuted)
			for i, slot := range s.bundle.Slots {
				button := ui.Button(c.Key(fmt.Sprintf("slot:%d", i)), slot.Name).Height(28)
				if i == s.slot {
					button.Background(c.Theme().SurfaceHover)
				}
				if button.Clicked() {
					s.slot = i
					if err := s.bundle.RenderSlot(i); err != nil {
						s.problem = err.Error()
					}
					c.Invalidate()
				}
			}
		})
		ui.Column(c).FillWidth().Padding(20).Radius(8).Border(0.5, ui.Hex("#3d3d42")).Gap(12).Children(func() {
			if s.host != nil {
				s.host.View(c).FillWidth()
			}
		})
		ui.Text(c, "未连接 DSH Host：按钮、输入和组件状态在本窗口运行；涉及真实会话的命令会明确报错。").FontSize(12).FixedLineHeight(19).TextColor(c.Theme().TextMuted).FillWidth()
	})
}

func demoStyles() reacthost.StyleTable {
	return reacthost.StyleTable{
		"sandbox-stack":  {"gap": float64(16), "width": float64(540)},
		"sandbox-row":    {"display": "flex", "flexDirection": "row", "alignItems": "center", "gap": float64(10)},
		"sandbox-title":  {"fontSize": float64(17), "color": "#e5e5e8"},
		"sandbox-body":   {"fontSize": float64(13), "color": "#c7c7ce"},
		"sandbox-note":   {"fontSize": float64(12), "color": "#a9a9b3"},
		"sandbox-result": {"padding": map[string]any{"top": float64(12), "right": float64(14), "bottom": float64(12), "left": float64(14)}, "background": "#252529", "radius": float64(6), "fontSize": float64(13)},
	}
}
