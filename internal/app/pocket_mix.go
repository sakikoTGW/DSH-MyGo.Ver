package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
)

// Each request gets its own numbering. Identically named tracks from different
// sources remain separate, and neither their IDs nor their locations leave Go.
func pocketMixCatalog(tracks, current []pocketTrack) ([]dsh.PocketMixTrack, []int, bool) {
	numbers := make(map[string]int, len(tracks))
	catalog := make([]dsh.PocketMixTrack, len(tracks))
	for i, t := range tracks {
		if t.ID == "" || numbers[t.ID] != 0 {
			return nil, nil, false
		}
		// Imports without a title display a local provider/ID placeholder.
		// Leave that slot unnamed in the model-facing copy.
		if _, id, ok := strings.Cut(t.ID, ":"); ok && t.Source != "" && t.Title == t.Source+" · "+id {
			t.Title = ""
		}
		for _, value := range []string{t.Title, t.Artist} {
			v := strings.TrimSpace(value)
			if v != "" && (v == t.Path || v == t.URL || filepath.IsAbs(v) || strings.HasPrefix(v, "/") ||
				strings.Contains(v, "://") || strings.Contains(v, "\\")) {
				return nil, nil, false
			}
		}
		numbers[t.ID] = i + 1
		catalog[i] = dsh.PocketMixTrack{Title: t.Title, Artist: t.Artist}
	}
	queue := make([]int, 0, len(current))
	for _, t := range current {
		if n := numbers[t.ID]; n != 0 {
			queue = append(queue, n)
		}
	}
	return catalog, queue, true
}

func pocketMixSelection(tracks []pocketTrack, order []int) ([]pocketTrack, bool) {
	if len(order) == 0 || len(order) > len(tracks) {
		return nil, false
	}
	seen := make([]bool, len(tracks))
	next := make([]pocketTrack, len(order))
	for i, n := range order {
		if n < 1 || n > len(tracks) || seen[n-1] {
			return nil, false
		}
		seen[n-1] = true
		next[i] = tracks[n-1]
	}
	return next, true
}

// Called only on explicit submission. The UI owner applies the returned queue
// after checking that the user's selection has not changed in the meantime.
func (s *shelfController) requestPocketMix(prompt string, tracks, current []pocketTrack, done func([]pocketTrack, error)) {
	a := s.app
	window, client := a.window, a.client
	model := a.currentSelectedModel()
	if model.Model == "" {
		model.Provider, model.Model = a.settings.models.Default.Provider, a.settings.models.Default.Model
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" || len(tracks) == 0 {
		done(nil, errors.New(s.tr("请添加歌曲并描述想听的内容", "Add songs and describe your mix.")))
		return
	}
	if window == nil || client == nil || model.Provider == "" || model.Model == "" {
		done(nil, errors.New(s.tr("请先连接工作区并选择模型", "Connect to a workspace and choose a model first.")))
		return
	}
	tracks, current = slices.Clone(tracks), slices.Clone(current)
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Minute)
	go func() {
		defer cancel()
		catalog, queue, valid := pocketMixCatalog(tracks, current)
		var order []int
		var err error
		if valid {
			order, err = client.PocketMix(ctx, model.Provider, model.Model, prompt, catalog, queue)
		}
		next, ok := pocketMixSelection(tracks, order)
		window.Update(func() {
			if s.closed {
				return
			}
			switch {
			case !valid:
				done(nil, errors.New(s.tr("请检查曲目信息，歌名和歌手不能包含路径或链接", "Check your tracks. Titles and artists must not contain paths or links.")))
			case a.client != client:
				done(nil, errors.New(s.tr("工作区连接已更改，请重新编排", "Workspace connection changed. Try again.")))
			case errors.Is(err, context.DeadlineExceeded):
				done(nil, errors.New(s.tr("编排超时，请稍后重试", "The mix timed out. Try again.")))
			case err != nil:
				done(nil, errors.New(s.tr("模型未能完成编排，请重试", "The model couldn't complete the mix. Try again.")))
			case !ok:
				done(nil, errors.New(s.tr("没有匹配的曲目，请换个描述", "No matching songs. Try another description.")))
			default:
				done(next, nil)
			}
		})
	}()
}
