package main

/*
#include <stdint.h>
void lupinusScheduleTrayStart(uintptr_t handle);
*/
import "C"

import (
	"runtime/cgo"

	"github.com/cardinalby/go-systray"
)

func (a *App) startTray() {
	start, _ := systray.RunWithExternalLoop(a.onTrayReady, nil)
	// Wails owns AppKit's event loop. Create the status item on its main
	// thread without taking over the application delegate or running NSApp again.
	C.lupinusScheduleTrayStart(C.uintptr_t(cgo.NewHandle(start)))
}

//export lupinusStartTray
func lupinusStartTray(value C.uintptr_t) {
	handle := cgo.Handle(value)
	defer handle.Delete()
	handle.Value().(func())()
}

// The tray lives for the lifetime of the app. Wails handles termination;
// systray's external-loop cleanup would ask NSApp to terminate again.
func stopTray() {}
