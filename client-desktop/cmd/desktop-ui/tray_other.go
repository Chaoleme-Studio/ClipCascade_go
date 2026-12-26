//go:build !darwin && !windows

package main

import (
	"fyne.io/fyne/v2"
	"github.com/clipcascade/desktop/app"
)

func attachNativeHistory(fyne.App, *app.Application) func(string) {
	return func(string) {}
}
