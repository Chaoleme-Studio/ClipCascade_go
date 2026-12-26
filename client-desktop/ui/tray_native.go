//go:build darwin || windows

// Package ui provides the desktop system tray.
package ui

import (
	"log/slog"
	"sync"

	"fyne.io/systray"
	"github.com/clipcascade/desktop/traymodel"
	"github.com/gen2brain/beeep"
)

// Tray owns the native status icon and its clipboard history panel.
type Tray struct {
	mu             sync.RWMutex
	menuMu         sync.Mutex
	onConnect      func()
	onDisconnect   func()
	onQuit         func()
	history        func() []traymodel.HistoryItem
	copyHistory    func(string) error
	clearHistory   func() error
	serverURL      func() string
	status         string
	externalLoop   bool
	statusItem     *systray.MenuItem
	connectItem    *systray.MenuItem
	disconnectItem *systray.MenuItem
}

func NewTray() *Tray { return &Tray{status: "Disconnected"} }

func (t *Tray) OnConnect(fn func())    { t.onConnect = fn }
func (t *Tray) OnDisconnect(fn func()) { t.onDisconnect = fn }
func (t *Tray) OnQuit(fn func())       { t.onQuit = fn }

func (t *Tray) SetHistory(history func() []traymodel.HistoryItem, copyHistory func(string) error) {
	t.history = history
	t.copyHistory = copyHistory
}

func (t *Tray) SetExtraActions(clearHistory func() error, serverURL func() string) {
	t.clearHistory = clearHistory
	t.serverURL = serverURL
}

func (t *Tray) Run() {
	setActiveTray(t)
	systray.SetOnTapped(t.ShowHistory)
	systray.Run(t.onReady, func() { slog.Info("tray: exiting") })
}

// Attach uses the tray icon and event loop owned by the desktop window.
func (t *Tray) Attach() {
	t.externalLoop = true
	setActiveTray(t)
	systray.SetOnTapped(t.ShowHistory)
}

func (t *Tray) Quit() { systray.Quit() }

// ShowHistory opens the compact history panel attached to the tray icon.
func (t *Tray) ShowHistory() { t.showHistory() }

func (t *Tray) onReady() {
	if len(iconData) > 0 {
		systray.SetIcon(iconData)
	}
	systray.SetTooltip("ClipCascade - Clipboard Sync")
	statusItem := systray.AddMenuItem("状态：未连接", "")
	statusItem.Disable()
	systray.AddSeparator()
	connectItem := systray.AddMenuItem("连接服务端", "连接到 ClipCascade 服务端")
	disconnectItem := systray.AddMenuItem("断开连接", "断开当前同步连接")
	systray.AddSeparator()
	quitItem := systray.AddMenuItem("退出 ClipCascade", "退出程序")
	t.mu.Lock()
	t.statusItem, t.connectItem, t.disconnectItem = statusItem, connectItem, disconnectItem
	t.mu.Unlock()
	t.refreshStatus()
	go func() {
		for {
			select {
			case <-connectItem.ClickedCh:
				t.connect()
			case <-disconnectItem.ClickedCh:
				t.disconnect()
			case <-quitItem.ClickedCh:
				t.quit()
				return
			}
		}
	}()
}

func (t *Tray) SetStatus(status string) {
	switch status {
	case "Connected ✓", "Connecting...", "Reconnecting...", "Disconnected", "Login Failed", "WS Failed", "Key Error", "Clipboard Error":
	default:
		return
	}
	t.mu.Lock()
	t.status = status
	t.mu.Unlock()
	t.refreshStatus()
}

func (t *Tray) refreshStatus() {
	t.menuMu.Lock()
	defer t.menuMu.Unlock()
	t.mu.RLock()
	status := t.status
	statusItem, connectItem, disconnectItem := t.statusItem, t.connectItem, t.disconnectItem
	t.mu.RUnlock()
	if statusItem != nil {
		statusItem.SetTitle("状态：" + status)
	}
	if connectItem != nil && disconnectItem != nil {
		switch status {
		case "Connected ✓":
			connectItem.Disable()
			disconnectItem.Enable()
		case "Connecting...", "Reconnecting...":
			connectItem.Disable()
			disconnectItem.Disable()
		default:
			connectItem.Enable()
			disconnectItem.Disable()
		}
	}
	updatePanelStatus(status)
}

func (t *Tray) connect() {
	if t.onConnect != nil {
		t.onConnect()
	}
}

func (t *Tray) disconnect() {
	if t.onDisconnect != nil {
		t.onDisconnect()
	}
}

func (t *Tray) quit() {
	if t.onQuit != nil {
		t.onQuit()
	}
	if !t.externalLoop {
		systray.Quit()
	}
}

func (t *Tray) items() []traymodel.HistoryItem {
	if t.history == nil {
		return nil
	}
	return t.history()
}

func (t *Tray) currentStatus() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.status
}

func Notify(title, message string) {
	if err := beeep.Notify(title, message, ""); err != nil {
		slog.Warn("notification failed", "error", err)
	}
}
