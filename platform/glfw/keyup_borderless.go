// platform/glfw/keyup_borderless.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

//go:build !darwin

package glfw

import (
	glfw3 "github.com/go-gl/glfw/v3.4/glfw"
)

// KeyUp's full screen is borderless (Sam, 14-12): a window without a frame
// that covers the monitor, rather than taking the monitor over, so that
// clicking on another monitor or Alt+Tab works as with any window.

// keyUpFullScreenMonitor returns the monitor chosen for full screen.
func (g *glfwPlatform) keyUpFullScreenMonitor() *glfw3.Monitor {
	monitors := glfw3.GetMonitors()
	if g.config.FullScreenMonitor >= len(monitors) {
		g.config.FullScreenMonitor = 0
	}
	return monitors[g.config.FullScreenMonitor]
}

// keyUpEnableFullScreen goes to borderless full screen or back to a window
// (fullscreen_windows.go and fullscreen_linux.go).
func (g *glfwPlatform) keyUpEnableFullScreen(fullscreen bool) {
	monitor := g.keyUpFullScreenMonitor()
	vm := monitor.GetVideoMode()
	g.window.SetAttrib(glfw3.Resizable, 1) // after KeyUpSmallWindow
	if fullscreen {
		mx, my := monitor.GetPos()
		g.window.SetAttrib(glfw3.Decorated, 0)
		// One pixel taller than the monitor, so that the graphics driver
		// does not take it for an exclusive full screen window.
		g.window.SetMonitor(nil, mx, my, vm.Width, vm.Height+1, glfw3.DontCare)
		g.keyUpBorderless = true
		return
	}

	g.keyUpBorderless = false
	g.window.SetAttrib(glfw3.Decorated, 1)
	windowSize := [2]int{g.config.InitialWindowSize[0], g.config.InitialWindowSize[1]}
	if windowSize[0] == 0 || windowSize[1] == 0 || (windowSize[0] >= vm.Width && windowSize[1] >= vm.Height) {
		windowSize[0] = vm.Width - 200
		windowSize[1] = vm.Height - 300
	}
	if g.config.MainWindowSquare {
		windowSize = squareWindowSize(windowSize)
	}
	pos := g.config.InitialWindowPosition
	if pos[0] < 0 || pos[1] < 0 {
		pos = [2]int{100, 100}
	}
	g.window.SetMonitor(nil, pos[0], pos[1], windowSize[0], windowSize[1], glfw3.DontCare)
}
