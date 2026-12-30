package main

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

type dockController struct {
	browser         *fsbrowser.Browser
	stop            chan struct{}
	done            chan struct{}
	once            sync.Once
	publish         func(dockModel)
	reducer         dockReducer
	disabled        atomic.Bool
	settingsChanged chan struct{}
}

func newDockController(b *fsbrowser.Browser, publish func(dockModel)) *dockController {
	return &dockController{browser: b, stop: make(chan struct{}), done: make(chan struct{}), publish: publish, settingsChanged: make(chan struct{}, 1)}
}

func (d *dockController) setEnabled(enabled bool) {
	d.disabled.Store(!enabled)
	select {
	case d.settingsChanged <- struct{}{}:
	default:
	}
}

func (d *dockController) presentation(infos []fsbrowser.FileOperationDockInfo, now time.Time) dockModel {
	// Keep observing while muted so enabling does not replay old attention.
	m := d.reducer.reduce(infos, now)
	if d.disabled.Load() {
		return dockModel{}
	}
	return m
}
func (d *dockController) run() {
	defer close(d.done)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	updates := d.browser.FileOperationDockUpdates()
	var previous dockModel
	refresh := func() {
		m := d.presentation(d.browser.FileOperationDockInfos(), time.Now())
		if m != previous || m.Attention {
			d.publish(m)
			previous = m
			previous.Attention = false
		}
	}
	refresh()
	for {
		select {
		case <-d.stop:
			return
		case <-ticker.C:
			refresh()
		case <-updates:
			refresh()
		case <-d.settingsChanged:
			refresh()
		}
	}
}
func (d *dockController) close() { d.once.Do(func() { close(d.stop) }); <-d.done }
func (a *App) domReady(_ context.Context) {
	if !nativeDockSupported() {
		return
	}
	a.dockMutex.Lock()
	defer a.dockMutex.Unlock()
	if a.dock != nil {
		return
	}
	d := newDockController(a.browser, func(m dockModel) {
		data, _ := json.Marshal(m)
		updateNativeDock(string(data))
	})
	d.setEnabled(a.preferences.LoadPreferencesSnapshot().Preferences.PanelsDisplay.DockActivityEnabled)
	installNativeDock()
	a.dock = d
	go d.run()
}

func (a *App) applyDockActivityPreference(value bool) {
	a.dockMutex.Lock()
	defer a.dockMutex.Unlock()
	// Read the latest committed value: concurrent saves may finish out of order.
	if a.preferences != nil {
		value = a.preferences.LoadPreferencesSnapshot().Preferences.PanelsDisplay.DockActivityEnabled
	}
	if a.dock != nil {
		a.dock.setEnabled(value)
	}
}

func (a *App) stopDock() {
	a.dockMutex.Lock()
	d := a.dock
	a.dock = nil
	a.dockMutex.Unlock()
	if d != nil {
		d.close()
		uninstallNativeDock()
	}
}
