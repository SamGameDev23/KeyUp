// platform/glfw/fullscreen_windows.go
// Copyright(c) vice contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package glfw

// KeyUp: full screen is borderless (keyup_borderless.go).

func (g *glfwPlatform) IsFullScreen() bool {
	return g.keyUpBorderless
}

func (g *glfwPlatform) EnableFullScreen(fullscreen bool) {
	g.keyUpEnableFullScreen(fullscreen)
}
