//go:build !darwin

package main

import (
	"runtime"

	"github.com/cardinalby/go-systray"
)

func (a *App) startTray() {
	go func() {
		runtime.LockOSThread()
		systray.Run(a.onTrayReady, nil)
	}()
}

func stopTray() {
	systray.Quit()
}
