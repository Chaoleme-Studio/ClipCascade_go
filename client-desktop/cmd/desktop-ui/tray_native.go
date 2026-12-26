//go:build darwin || windows

package main

import (
	"fyne.io/fyne/v2"
	"github.com/clipcascade/desktop/app"
	"github.com/clipcascade/desktop/ui"
)

func attachNativeHistory(uiApp fyne.App, client *app.Application) func(string) {
	tray := ui.NewTray()
	tray.SetHistory(client.TrayHistory, client.CopyHistory)
	tray.SetExtraActions(client.ClearHistory, func() string { return client.Snapshot().ServerURL })
	tray.OnConnect(func() { go client.Connect() })
	tray.OnDisconnect(func() { go client.Disconnect() })
	tray.OnQuit(func() {
		fyne.Do(func() {
			client.Shutdown()
			uiApp.Quit()
		})
	})
	tray.Attach()
	return tray.SetStatus
}
