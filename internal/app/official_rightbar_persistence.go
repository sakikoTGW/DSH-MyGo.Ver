package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo"
)

// Only current layout and stable addresses cross a desktop restart. Native
// WebViews, terminal processes, undo history and width preferences stay live.
type rightbarPersistenceState struct {
	path    string
	last    []byte
	blocked bool
	err     error
}

type rightbarSavedPanel struct {
	Version   int                                          `json:"version"`
	Project   string                                       `json:"project"`
	Session   string                                       `json:"session"`
	Minted    *int                                         `json:"minted"`
	Layout    rightbarSavedLayout                          `json:"layout"`
	Resources map[dockkit.TabID]string                     `json:"resources,omitempty"`
	Browser   map[dockkit.TabID]rightbarBrowserCheckpoint  `json:"browser,omitempty"`
	Terminal  map[dockkit.TabID]rightbarTerminalCheckpoint `json:"terminal,omitempty"`
	Windows   map[dockkit.PaneID]mygo.Rectangle            `json:"windows,omitempty"`
}

type rightbarBrowserCheckpoint struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

type rightbarSavedLayout struct {
	Nodes        map[dockkit.NodeID]rightbarSavedNode `json:"nodes"`
	Tabs         map[dockkit.TabID]dockkit.TabRecord  `json:"tabs"`
	RootID       dockkit.NodeID                       `json:"rootId"`
	Floats       []dockkit.PaneID                     `json:"floats"`
	ActivePaneID dockkit.PaneID                       `json:"activePaneId"`
	Expanded     *bool                                `json:"expanded"`
	Mode         string                               `json:"mode"`
}

type rightbarSavedNode struct {
	Kind        string              `json:"kind"`
	ID          dockkit.NodeID      `json:"id"`
	Host        string              `json:"host,omitempty"`
	Tabs        []dockkit.TabID     `json:"tabs,omitempty"`
	ActiveTabID dockkit.TabID       `json:"activeTabId,omitempty"`
	Rect        *dockkit.FloatRect  `json:"rect,omitempty"`
	ReturnSlot  *dockkit.ReturnSlot `json:"returnSlot,omitempty"`
	Axis        string              `json:"axis,omitempty"`
	Children    []dockkit.NodeID    `json:"children,omitempty"`
	Sizes       []float64           `json:"sizes,omitempty"`
}

const rightbarSnapshotLimit = 4 << 20

var rightbarSavedID = regexp.MustCompile(`^(pane|float|split|tab)([1-9][0-9]*)$`)
var rightbarTerminalID = regexp.MustCompile(`^[\w-]{1,128}$`)

func (a *desktop) rightbarPersistencePath(state *rightbarPanelState) string {
	if a == nil || a.store == nil || state == nil || strings.TrimSpace(a.stateDir) == "" || !filepath.IsAbs(a.stateDir) || strings.TrimSpace(state.project) == "" || state.session == "" {
		return ""
	}
	key := sha256.Sum256([]byte(filepath.Clean(state.project) + "\x00" + state.session))
	return filepath.Join(a.sessionDataRoot(), "sidebar-right", "v1", hex.EncodeToString(key[:])+".json")
}

func (a *desktop) rightbarPersistenceFailure(state *rightbarPanelState, operation string, err error) {
	state.persistence.err = err
	a.storageError = fmt.Sprintf("右侧栏布局%s失败：%v", operation, err)
}

// restoreRightbarPanel runs before default tabs are allocated. Invalid input is
// never installed or erased, and prevents a later default layout overwriting it.
func (a *desktop) restoreRightbarPanel(state *rightbarPanelState) bool {
	path := a.rightbarPersistencePath(state)
	if path == "" {
		return false
	}
	state.persistence.path = path
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		state.persistence.blocked = true
		a.rightbarPersistenceFailure(state, "恢复", err)
		return false
	}
	data, readErr := io.ReadAll(io.LimitReader(file, rightbarSnapshotLimit+1))
	closeErr := file.Close()
	if readErr == nil {
		readErr = closeErr
	}
	if readErr == nil && len(data) > rightbarSnapshotLimit {
		readErr = errors.New("saved sidebar layout exceeds size limit")
	}
	var saved rightbarSavedPanel
	if readErr == nil {
		readErr = decodeRightbarSnapshot(data, &saved)
	}
	if readErr == nil && (saved.Project != state.project || saved.Session != state.session) {
		readErr = errors.New("saved sidebar project/session does not match")
	}
	var surface *dockkit.Surface
	var minter *dockkit.IDMinter
	if readErr == nil {
		surface, minter, readErr = saved.restore()
	}
	if readErr != nil {
		state.persistence.blocked = true
		a.rightbarPersistenceFailure(state, "恢复", readErr)
		return false
	}
	tabs := make([]*rightbarTabRecord, 0, len(surface.Layout().Tabs))
	ids := make([]string, 0, len(surface.Layout().Tabs))
	for id := range surface.Layout().Tabs {
		ids = append(ids, string(id))
	}
	sort.Strings(ids)
	for _, id := range ids {
		record := surface.Layout().Tabs[dockkit.TabID(id)]
		tab := &rightbarTabRecord{id: id, kind: record.Kind, resource: saved.Resources[record.ID], document: documentPreviewState{wrap: true}}
		if checkpoint, ok := saved.Browser[record.ID]; ok {
			tab.browser.restoreURL, tab.browser.restoreTitle = checkpoint.URL, checkpoint.Title
		}
		if checkpoint, ok := saved.Terminal[record.ID]; ok {
			applyRightbarTerminalCheckpoint(&tab.terminal, checkpoint)
		}
		tabs = append(tabs, tab)
	}
	state.dock, state.minter, state.tabs = surface, minter, tabs
	state.windowBounds = saved.Windows
	pane, _ := dockkit.GetPane(surface.Layout(), dockkit.NodeID(surface.Layout().ActivePaneID))
	state.activeID = string(pane.ActiveTabID)
	if tab := state.active(); tab != nil {
		state.tab = tab.kind
	}
	state.persistence.last, state.persistence.err, state.persistence.blocked = data, nil, false
	return true
}

func decodeRightbarSnapshot(data []byte, saved *rightbarSavedPanel) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(saved); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("saved sidebar contains trailing JSON")
	}
	if saved.Version != 1 || saved.Minted == nil || *saved.Minted < 0 || saved.Layout.Expanded == nil {
		return errors.New("invalid saved sidebar version or required fields")
	}
	return nil
}

func (saved rightbarSavedPanel) restore() (*dockkit.Surface, *dockkit.IDMinter, error) {
	reject := func() (*dockkit.Surface, *dockkit.IDMinter, error) {
		return nil, nil, errors.New("invalid saved sidebar layout")
	}
	if saved.Minted == nil || saved.Layout.Expanded == nil || *saved.Minted < 0 || int64(*saved.Minted) > 9007199254740991 || saved.Layout.Nodes == nil || saved.Layout.Tabs == nil {
		return reject()
	}
	validID := func(id, prefix string) bool {
		match := rightbarSavedID.FindStringSubmatch(id)
		if match == nil || !strings.Contains("|"+prefix+"|", "|"+match[1]+"|") {
			return false
		}
		n, err := strconv.Atoi(match[2])
		return err == nil && n <= *saved.Minted
	}
	layout := dockkit.LayoutState{Nodes: make(map[dockkit.NodeID]dockkit.LayoutNode), Tabs: saved.Layout.Tabs, RootID: saved.Layout.RootID, Floats: saved.Layout.Floats, ActivePaneID: saved.Layout.ActivePaneID, Expanded: *saved.Layout.Expanded}
	switch saved.Layout.Mode {
	case "push":
		layout.Mode = dockkit.ModePush
	case "fullscreen":
		layout.Mode = dockkit.ModeFullscreen
	default:
		return reject()
	}
	for id, node := range saved.Layout.Nodes {
		if id != node.ID {
			return reject()
		}
		switch node.Kind {
		case "pane":
			if !validID(string(id), "pane|float") || (node.Host != "dock" && node.Host != "float") || node.Axis != "" || len(node.Children) != 0 || len(node.Sizes) != 0 {
				return reject()
			}
			host := dockkit.HostDock
			if node.Host == "float" {
				host = dockkit.HostFloat
			}
			if slot := node.ReturnSlot; slot != nil {
				if host != dockkit.HostFloat || !validID(string(slot.PaneID), "pane") || slot.BeforeTabID != "" && !validID(string(slot.BeforeTabID), "tab") || slot.AfterTabID != "" && !validID(string(slot.AfterTabID), "tab") {
					return reject()
				}
				for _, tab := range slot.TabOrder {
					if !validID(string(tab), "tab") {
						return reject()
					}
				}
				if split := slot.Split; split != nil {
					if !validID(string(split.ID), "split") || split.Axis != dockkit.AxisRow || len(split.Children) != 2 {
						return reject()
					}
					for _, child := range split.Children {
						if !validID(string(child), "pane|split") {
							return reject()
						}
					}
				}
			}
			layout.Nodes[id] = dockkit.PaneNode{ID: dockkit.PaneID(id), Host: host, Tabs: node.Tabs, ActiveTabID: node.ActiveTabID, Rect: node.Rect, ReturnSlot: node.ReturnSlot}
		case "split":
			if !validID(string(id), "split") || node.Axis != "row" || node.Host != "" || len(node.Tabs) != 0 || node.ActiveTabID != "" || node.Rect != nil || node.ReturnSlot != nil {
				return reject()
			}
			layout.Nodes[id] = dockkit.SplitNode{ID: dockkit.SplitID(id), Axis: dockkit.AxisRow, Children: node.Children, Sizes: node.Sizes}
		default:
			return reject()
		}
	}
	for id, tab := range layout.Tabs {
		if !validID(string(id), "tab") || tab.ID != id || tab.Kind == "" || tab.ContentID == "" {
			return reject()
		}
	}
	for id := range saved.Resources {
		if _, ok := layout.Tabs[id]; !ok {
			return reject()
		}
	}
	for id, checkpoint := range saved.Terminal {
		tab, ok := saved.Layout.Tabs[id]
		if !ok || tab.Kind != "terminal" || !rightbarTerminalID.MatchString(checkpoint.ID) {
			return reject()
		}
	}
	for id, checkpoint := range saved.Browser {
		tab, ok := layout.Tabs[id]
		normalized, failure := browserPanelAddress(checkpoint.URL)
		if failure != "" {
			// Encoding a permitted input can exceed its 16 Ki UTF-16 limit.
			// Retain only an already canonical checkpoint without that input gate.
			normalized, failure = browserPanelParseAddress(checkpoint.URL, false)
			if failure != "" || normalized != checkpoint.URL {
				return reject()
			}
		}
		if !ok || tab.Kind != "browser" {
			return reject()
		}
		if normalized != checkpoint.URL {
			// Older checkpoints retained noncanonical ports, dot paths, query bytes,
			// escaped Unicode domains and BOM tails. Require the existing URL roundtrip.
			legacy, err := url.Parse(checkpoint.URL)
			if err != nil || legacy.String() != checkpoint.URL || !browserPanelNormalizePort(legacy) || !browserPanelNormalizePath(legacy) || !browserPanelMigrateInternationalHost(legacy) || !browserPanelMigrateSpecialIPv4(legacy) || !browserPanelMigrateIPv6Host(legacy) {
				return reject()
			}
			if legacy.Fragment == "" && strings.HasSuffix(legacy.RawQuery, "\uFEFF") {
				legacy.RawQuery = strings.TrimRightFunc(legacy.RawQuery, browserAddressTrimSpace)
			}
			legacy.RawQuery = browserPanelEncodeSuffix(legacy.RawQuery, false)
			if legacy.String() != normalized {
				return reject()
			}
			checkpoint.URL = normalized
			saved.Browser[id] = checkpoint
		}
	}
	for id, bounds := range saved.Windows {
		pane, err := dockkit.GetPane(layout, id.NodeID())
		if err != nil || pane.Host != dockkit.HostFloat || !validRightbarNativeWindowBounds(bounds) {
			return nil, nil, errors.New("invalid saved sidebar window bounds")
		}
	}
	minter := dockkit.NewIDMinter(*saved.Minted)
	surface, err := dockkit.RestoreSurface(layout, minter, 2, rightbarFloatBounds(0, 0), dockkit.CascadePlacement)
	if err != nil {
		return nil, nil, err
	}
	for id, tab := range layout.Tabs {
		if strings.HasPrefix(tab.ContentID, "sidebar://"+tab.Kind+"/content/") {
			if err := surface.CloseTab(id); err != nil {
				return nil, nil, err
			}
		}
	}
	surface.Settle()
	root, err := dockkit.GetPane(surface.Layout(), surface.Layout().RootID)
	if err == nil && len(root.Tabs) == 0 {
		surface.SetExpanded(false)
		surface.SetMode(dockkit.ModePush)
	}
	return surface, minter, nil
}

func snapshotRightbarPanel(state *rightbarPanelState) (rightbarSavedPanel, error) {
	layout := state.dock.Layout()
	minted, expanded := state.minter.Used(), layout.Expanded
	saved := rightbarSavedPanel{Version: 1, Project: state.project, Session: state.session, Minted: &minted, Resources: make(map[dockkit.TabID]string), Browser: make(map[dockkit.TabID]rightbarBrowserCheckpoint), Terminal: make(map[dockkit.TabID]rightbarTerminalCheckpoint), Layout: rightbarSavedLayout{Nodes: make(map[dockkit.NodeID]rightbarSavedNode), Tabs: layout.Tabs, RootID: layout.RootID, Floats: layout.Floats, ActivePaneID: layout.ActivePaneID, Expanded: &expanded, Mode: layout.Mode.String()}}
	for id, node := range layout.Nodes {
		switch node := node.(type) {
		case dockkit.PaneNode:
			saved.Layout.Nodes[id] = rightbarSavedNode{Kind: "pane", ID: id, Host: node.Host.String(), Tabs: node.Tabs, ActiveTabID: node.ActiveTabID, Rect: node.Rect, ReturnSlot: node.ReturnSlot}
		case dockkit.SplitNode:
			saved.Layout.Nodes[id] = rightbarSavedNode{Kind: "split", ID: id, Axis: node.Axis.String(), Children: node.Children, Sizes: node.Sizes}
		default:
			return saved, errors.New("unknown sidebar node type")
		}
	}
	for _, id := range layout.Floats {
		if bounds, ok := state.windowBounds[id]; ok {
			if saved.Windows == nil {
				saved.Windows = map[dockkit.PaneID]mygo.Rectangle{}
			}
			saved.Windows[id] = bounds
		}
	}
	seen := make(map[dockkit.TabID]bool)
	for _, tab := range state.tabs {
		if tab == nil {
			return saved, errors.New("nil sidebar content record")
		}
		id := dockkit.TabID(tab.id)
		docked, ok := layout.Tabs[id]
		if !ok || seen[id] || docked.Kind != tab.kind {
			return saved, errors.New("sidebar content records do not match layout")
		}
		seen[id] = true
		if tab.kind == "terminal" {
			if checkpoint, ok := checkpointRightbarTerminal(&tab.terminal); ok {
				saved.Terminal[id] = checkpoint
			}
		}
		if tab.kind == "browser" && tab.browser.restoreURL != "" {
			saved.Browser[id] = rightbarBrowserCheckpoint{URL: tab.browser.restoreURL, Title: tab.browser.restoreTitle}
		}
		if tab.resource != "" {
			saved.Resources[id] = tab.resource
		}
	}
	if len(seen) != len(layout.Tabs) {
		return saved, errors.New("missing sidebar content records")
	}
	_, _, err := saved.restore()
	return saved, err
}

// persistRightbarPanel is called on committed user changes, never per frame.
// Identical snapshots skip all IO; failed snapshots leave the previous file intact.
func (a *desktop) persistRightbarPanel(state *rightbarPanelState) {
	path := a.rightbarPersistencePath(state)
	if path == "" || state.dock == nil || state.minter == nil || state.persistence.blocked {
		return
	}
	saved, err := snapshotRightbarPanel(state)
	var data []byte
	if err == nil {
		data, err = json.Marshal(saved)
	}
	if err == nil && len(data) > rightbarSnapshotLimit {
		err = errors.New("sidebar snapshot exceeds size limit")
	}
	if err != nil {
		a.rightbarPersistenceFailure(state, "保存", err)
		return
	}
	if state.persistence.path == path && bytes.Equal(state.persistence.last, data) {
		return
	}
	if err := writeRightbarSnapshot(path, data); err != nil {
		a.rightbarPersistenceFailure(state, "保存", err)
		return
	}
	state.persistence.path, state.persistence.last, state.persistence.err = path, data, nil
}

func writeRightbarSnapshot(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".sidebar-*.tmp")
	if err != nil {
		return err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return replaceRightbarSnapshot(temporary, path)
}
