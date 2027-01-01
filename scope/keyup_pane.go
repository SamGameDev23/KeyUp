// scope/keyup_pane.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package scope

import (
	"runtime"

	"github.com/AllenDang/cimgui-go/imgui"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

// KeyUpPane is a part of a window that a scope is drawn in (KeyUp: the tower
// cab has STARS in a tab next to the ASDE-X and the cab,
// cmd/vice/keyup_displays.go).
type KeyUpPane struct {
	Origin  [2]float32 // the upper left corner, in screen coordinates
	Size    [2]float32
	Hovered bool
	Focused bool
}

// panePlatform is the platform as a scope in a pane sees it: the display is
// the pane.
type panePlatform struct {
	platform.Platform
	pane KeyUpPane
}

func (p panePlatform) scale() float32 {
	return p.Platform.FramebufferSize()[1] / max(p.Platform.DisplaySize()[1], 1)
}

func (p panePlatform) DisplaySize() [2]float32 { return p.pane.Size }

func (p panePlatform) FramebufferSize() [2]float32 {
	return math.Scale2f(p.pane.Size, p.scale())
}

// offset is the pane's corner in the main window.
func (p panePlatform) offset() [2]float32 {
	mv := imgui.MainViewport().Pos()
	return [2]float32{p.pane.Origin[0] - mv.X, p.pane.Origin[1] - mv.Y}
}

func (p panePlatform) GetMouse() *platform.MouseState {
	m := p.Platform.GetMouse()
	m.Pos = math.Sub2f(m.Pos, p.offset())
	return m
}

func (p panePlatform) SetMousePosition(pos [2]float32) {
	p.Platform.SetMousePosition(math.Add2f(pos, p.offset()))
}

func (p panePlatform) StartCaptureMouse(e math.Extent2D) {
	p.Platform.StartCaptureMouse(math.Extent2D{P0: math.Add2f(e.P0, p.offset()), P1: math.Add2f(e.P1, p.offset())})
}

var paneDragging bool

// KeyUpDrawPane draws the scope for a pane in the lower left corner of the
// framebuffer. The caller copies it from there to where it belongs
// (renderer.KeyUpFramebufferCopier) and clears the framebuffer.
func KeyUpDrawPane(sc Scope, p platform.Platform, r renderer.Renderer, controlClient *client.ControlClient,
	pane KeyUpPane, events []sim.Event, lg *log.Logger) renderer.Stats {
	if pane.Size[0] < 1 || pane.Size[1] < 1 {
		return renderer.Stats{}
	}
	pp := panePlatform{Platform: p, pane: pane}
	extent := math.Extent2D{P1: pane.Size}

	commandBuffer := renderer.GetCommandBuffer(lg)
	defer renderer.ReturnCommandBuffer(commandBuffer)
	commandBuffer.ClearRGB(renderer.RGB{})

	ctx := Context{
		DrawExtent:          extent,
		ParentDrawExtent:    extent,
		Platform:            pp,
		DrawPixelScale:      util.Select(runtime.GOOS == "windows", p.DPIScale(), float32(1)),
		PixelsPerInch:       util.Select(runtime.GOOS == "windows", 96*p.DPIScale(), float32(72)),
		DPIScale:            p.DPIScale(),
		Renderer:            r,
		InterpolatedSimTime: controlClient.InterpolatedSimTime(),
		Events:              events,
		Lg:                  lg,
		Client:              controlClient,
		UserTCW:             controlClient.State.UserTCW,
		NmPerLongitude:      controlClient.State.NmPerLongitude,
		MagneticVariation:   controlClient.State.MagneticVariation,
		FacilityAdaptation:  &controlClient.State.FacilityAdaptation,
		displaySize:         pane.Size,
	}
	if pane.Focused {
		ctx.Keyboard = p.GetKeyboard()
	}

	// A drag that began in the pane stays with it.
	down := imgui.IsMouseDown(platform.MouseButtonPrimary) || imgui.IsMouseDown(platform.MouseButtonSecondary) ||
		imgui.IsMouseDown(platform.MouseButtonTertiary)
	if pane.Hovered && down {
		paneDragging = true
	}
	p.ClearCursorOverride()
	if pane.Hovered || paneDragging {
		ctx.InitializeMouse(pp)
	}
	if !down {
		paneDragging = false
	}

	commandBuffer.SetDrawBounds(extent, pp.scale())
	sc.Draw(&ctx, commandBuffer)
	commandBuffer.ResetState()
	return r.RenderCommandBuffer(commandBuffer)
}
