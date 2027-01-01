// platform/glfw/keyup_viewports.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package glfw

import (
	"time"
	"unsafe"

	"github.com/mmp/vice/math"
	"github.com/mmp/vice/platform"

	"github.com/AllenDang/cimgui-go/imgui"
	glfw3 "github.com/go-gl/glfw/v3.4/glfw"
)

// A window that is dragged out of the main one, to another monitor say, is a
// window of the system's own, which imgui makes. The keyboard and the mouse
// have to work there as they do in the main window.

// keyUpOtherWindows returns those windows.
func (g *glfwPlatform) keyUpOtherWindows() []*glfw3.Window {
	if imgui.CurrentIO().ConfigFlags()&imgui.ConfigFlagsViewportsEnable == 0 {
		return nil
	}
	vps := imgui.CurrentPlatformIO().Viewports()
	if vps.Size < 2 || vps.Data == nil {
		return nil
	}
	// The elements of the vector are pointers, which the Go wrapper takes
	// for the viewports themselves; see clampMonitorWorkBounds as well.
	array := *(*unsafe.Pointer)(unsafe.Pointer(vps.Data))
	var out []*glfw3.Window
	for i := 1; i < vps.Size; i++ { // the first is the main one
		vp := imgui.NewViewportFromC(*(*unsafe.Pointer)(unsafe.Add(array, i*int(unsafe.Sizeof(uintptr(0))))))
		if h := vp.PlatformHandle(); h != 0 {
			w := &glfw3.Window{}
			*(*unsafe.Pointer)(unsafe.Pointer(w)) = unsafe.Add(nil, h)
			out = append(out, w)
		}
	}
	return out
}

func keyUpHandle(w *glfw3.Window) uintptr {
	return uintptr(*(*unsafe.Pointer)(unsafe.Pointer(w)))
}

// KeyUpFocusMoved implements platform.Platform. Keys start to repeat within
// half a second.
func (g *glfwPlatform) KeyUpFocusMoved() bool {
	return g.IsAppFocused() && time.Since(g.keyUpFocusMoved) < 500*time.Millisecond
}

// keyUpUpdateInputWindow finds the window that has the keyboard, once a
// frame. That is the main one if none of KeyUp's has it.
func (g *glfwPlatform) keyUpUpdateInputWindow() {
	g.keyUpInput = g.window
	g.keyUpOther = nil
	others := g.keyUpOtherWindows()
	icons := make(map[uintptr]bool)
	for _, w := range others {
		h := keyUpHandle(w)
		if icons[h] = true; !g.keyUpIcons[h] {
			keyUpSetWindowIcon(w)
		}
	}
	g.keyUpIcons = icons
	defer func() {
		if h := keyUpHandle(g.keyUpInput); g.keyUpInput.GetAttrib(glfw3.Focused) != 0 && h != g.keyUpFocused {
			g.keyUpFocused, g.keyUpFocusMoved = h, time.Now()
		}
	}()
	if g.window.GetAttrib(glfw3.Focused) != 0 {
		return
	}
	for _, w := range others {
		if w.GetAttrib(glfw3.Focused) != 0 {
			g.keyUpInput, g.keyUpOther = w, w
		}
	}
	if g.keyUpOther != nil {
		for i, k := range keyUpFKeys {
			if g.keyUpOther.GetKey(k) == glfw3.Press {
				g.heldFKeys[imgui.KeyF1+imgui.Key(i)] = nil
			} else {
				delete(g.heldFKeys, imgui.KeyF1+imgui.Key(i))
			}
		}
	}
}

var keyUpFKeys = []glfw3.Key{glfw3.KeyF1, glfw3.KeyF2, glfw3.KeyF3, glfw3.KeyF4, glfw3.KeyF5, glfw3.KeyF6, glfw3.KeyF7, glfw3.KeyF8,
	glfw3.KeyF9, glfw3.KeyF10, glfw3.KeyF11, glfw3.KeyF12, glfw3.KeyF13, glfw3.KeyF14, glfw3.KeyF15, glfw3.KeyF16}

// keyUpTyped returns what was typed in a window other than the main one,
// whose characters only imgui gets.
func (g *glfwPlatform) keyUpTyped() string {
	q := imgui.CurrentIO().InputQueueCharacters()
	if q.Size == 0 || q.Data == nil {
		return ""
	}
	var s []rune
	for _, ch := range unsafe.Slice(q.Data, q.Size) {
		s = append(s, rune(ch))
	}
	return string(s)
}

// keyUpInputOffset is where the window with the keyboard is, seen from the
// main one: positions of the mouse are relative to that.
func (g *glfwPlatform) keyUpInputOffset() [2]float32 {
	if g.keyUpOther == nil {
		return [2]float32{}
	}
	x, y := g.keyUpOther.GetPos()
	mx, my := g.window.GetPos()
	return [2]float32{float32(x - mx), float32(y - my)}
}

// keyUpSetCursorPos moves the mouse. The system only allows that for the
// window that has the keyboard.
func (g *glfwPlatform) keyUpSetCursorPos(p [2]float32) {
	w := g.window
	if g.keyUpOther != nil {
		w, p = g.keyUpOther, math.Sub2f(p, g.keyUpInputOffset())
	}
	w.SetCursorPos(float64(p[0]), float64(p[1]))
}

// KeyUpMonitors implements platform.Platform.
func (g *glfwPlatform) KeyUpMonitors() []platform.KeyUpMonitor {
	var out []platform.KeyUpMonitor
	for _, m := range glfw3.GetMonitors() {
		vm := m.GetVideoMode()
		if vm == nil {
			continue
		}
		x, y := m.GetPos()
		out = append(out, platform.KeyUpMonitor{Name: m.GetName(), Pos: [2]float32{float32(x), float32(y)},
			Size: [2]float32{float32(vm.Width), float32(vm.Height)}})
	}
	return out
}
