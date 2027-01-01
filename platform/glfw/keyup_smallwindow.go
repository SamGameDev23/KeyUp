// platform/glfw/keyup_smallwindow.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package glfw

import (
	"runtime"

	glfw3 "github.com/go-gl/glfw/v3.4/glfw"
)

// KeyUpSmallWindow implements platform.Platform.
func (g *glfwPlatform) KeyUpSmallWindow(width, height int) float32 {
	monitors := glfw3.GetMonitors()
	monitor := monitors[0]
	if i := g.config.FullScreenMonitor; i > 0 && i < len(monitors) {
		monitor = monitors[i]
	}
	vm := monitor.GetVideoMode()
	scale := float32(1)
	if runtime.GOOS == "windows" {
		scale, _ = monitor.GetContentScale()
	}
	w, h := int(float32(width)*scale), int(float32(height)*scale)
	mx, my := monitor.GetPos()
	g.window.SetAttrib(glfw3.Resizable, 0)
	g.window.SetSize(w, h)
	g.window.SetPos(mx+(vm.Width-w)/2, my+(vm.Height-h)/2)
	return scale
}
