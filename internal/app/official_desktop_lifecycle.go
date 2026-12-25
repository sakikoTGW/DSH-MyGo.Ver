package app

import (
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

type appUpdateScheduleConfig struct {
	interval, maxBackoff time.Duration
	jitter               float64
}

func resolveAppUpdateSchedule() (appUpdateScheduleConfig, error) {
	config := appUpdateScheduleConfig{10 * time.Minute, time.Hour, .2}
	for name, target := range map[string]*time.Duration{"DSH_MYGO_UPDATE_CHECK_INTERVAL_MS": &config.interval, "DSH_MYGO_UPDATE_CHECK_MAX_BACKOFF_MS": &config.maxBackoff} {
		if value := os.Getenv(name); value != "" {
			ms, err := strconv.ParseInt(value, 10, 64)
			if err != nil || ms < 1000 || ms > int64(24*time.Hour/time.Millisecond) {
				return config, errors.New(name + " must be between 1000 and 86400000 milliseconds")
			}
			*target = time.Duration(ms) * time.Millisecond
		}
	}
	if value := os.Getenv("DSH_MYGO_UPDATE_CHECK_JITTER"); value != "" {
		n, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 1 {
			return config, errors.New("DSH_MYGO_UPDATE_CHECK_JITTER must be in [0, 1]")
		}
		config.jitter = n
	}
	if os.Getenv("DSH_MYGO_UPDATE_CHECK_MAX_BACKOFF_MS") == "" {
		config.maxBackoff = max(config.maxBackoff, config.interval)
	}
	if config.maxBackoff < config.interval {
		return config, errors.New("update maximum backoff must cover the interval")
	}
	return config, nil
}

func (a *desktop) startDesktopLifecycle() {
	if a.appUpdate.lifecycleStarted {
		return
	}
	go func() { _ = pruneHostDiagnostics(a.stateDir, 10) }()
	go pruneAppUpdateDownloads(a.stateDir, appVersion)
	config, err := resolveAppUpdateSchedule()
	if err != nil {
		a.notice = err.Error()
		return
	}
	a.appUpdate.lifecycleStarted = true
	a.appUpdate.polling, a.appUpdate.pollingDelay = config, config.interval
	checkWhenDue := func() {
		if !shellWindow.quitting() && !time.Now().Before(a.appUpdate.nextCheck) {
			a.checkAppUpdate(false)
		}
	}
	if a.window != nil {
		a.window.OnFocus(checkWhenDue)
	}
	mygo.Power.OnResume(checkWhenDue)
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if a.appUpdate.timer != nil {
			a.appUpdate.timer.Stop()
		}
		a.appUpdate.lifecycleStarted = false
	})
	a.checkAppUpdate(false)
}

func appUpdateDelay(config appUpdateScheduleConfig, previous time.Duration, failed bool, sample float64) (time.Duration, time.Duration) {
	delay := config.interval
	if failed {
		delay = min(config.maxBackoff, max(config.interval, previous)*2)
	}
	lower := max(time.Second, time.Duration(float64(delay)*(1-config.jitter)))
	upper := min(config.maxBackoff, time.Duration(float64(delay)*(1+config.jitter)))
	return delay, lower + time.Duration(float64(upper-lower)*sample)
}

func (a *desktop) scheduleAppUpdateCheck(failed bool) {
	state := &a.appUpdate
	if !state.lifecycleStarted || a.ctx != nil && a.ctx.Err() != nil || shellWindow.quitting() {
		return
	}
	if state.timer != nil {
		state.timer.Stop()
	}
	delay, wait := appUpdateDelay(state.polling, state.pollingDelay, failed, rand.Float64())
	state.pollingDelay, state.nextCheck = delay, time.Now().Add(wait)
	state.timer = time.AfterFunc(wait, func() {
		if a.window != nil && (a.ctx == nil || a.ctx.Err() == nil) {
			a.window.Update(func() { a.checkAppUpdate(false) })
		}
	})
}

func validAppUpdateVersion(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || strings.ContainsRune(".-+", r)) {
			return false
		}
	}
	return true
}
