// cmd/vice/keyup_small.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the small windows, Messages, Coach, Controllers and the flight
// strips, which are on top of the displays or beside them. Where they are
// goes with a layout (Sam, 1-1): which ones show, on which monitor, where and
// how large.

import (
	"slices"

	"github.com/AllenDang/cimgui-go/imgui"

	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/util"
)

// displayStrips are the flight strips, which are never in a box.
const displayStrips = "Flight strips"

// smallWindow is what there is to know of each: the name imgui has it by, and
// its least and its usual size, in pixels.
type smallWindow struct {
	title        string
	least, usual [2]float32
}

var smallWindows = map[string]smallWindow{
	displayMessages:    {"Messages", [2]float32{300, 100}, [2]float32{400, 240}},
	displayCoach:       {keyUpCoachWindowTitle, [2]float32{250, 80}, [2]float32{330, 240}},
	displayControllers: {keyUpControllersTitle, [2]float32{200, 60}, [2]float32{280, 240}},
	displayStrips:      {"Flight Strips", [2]float32{400, 200}, [2]float32{480, 400}},
}

// SmallConfig is where a small window is, as it is saved.
type SmallConfig struct {
	Main    bool // on the monitor of KeyUp's own window
	Monitor platform.KeyUpMonitor
	Rect    boxRect
}

// smallPlace is where a small window is, or goes.
type smallPlace struct {
	s    *cabScreen
	rect boxRect
}

// smallModes are the small windows there are here.
func (d *cabDisplays) smallModes() []string {
	out := slices.Clone(smallDisplays)
	if !d.cabin { // the tower has no strips yet
		out = append(out, displayStrips)
	}
	return out
}

// smallShown is the switch of a small window.
func (d *cabDisplays) smallShown(mode string) bool {
	switch mode {
	case displayMessages:
		return ui.showMessages
	case displayCoach:
		return !d.config.KeyUpHideCoach
	case displayControllers:
		return d.config.KeyUpShowControllers
	case displayStrips:
		return ui.showFlightStrips && !d.cabin
	}
	return false
}

func (d *cabDisplays) showSmall(mode string, on bool) {
	switch mode {
	case displayMessages:
		ui.showMessages = on
	case displayCoach:
		d.config.KeyUpHideCoach = !on
	case displayControllers:
		d.config.KeyUpShowControllers = on
	case displayStrips:
		if !d.cabin {
			ui.showFlightStrips = on
		}
	}
}

// area is the part of the desktop that a screen's displays are on.
func (d *cabDisplays) area(s *cabScreen) (pos, size imgui.Vec2, ok bool) {
	if s == d.screens[0] {
		vp := imgui.MainViewport()
		return vp.Pos(), vp.Size(), vp.Size().X > 100 && vp.Size().Y > 100
	}
	if s.now == nil {
		return pos, size, false
	}
	return imgui.Vec2{X: s.now.Pos[0], Y: s.now.Pos[1]}, imgui.Vec2{X: s.now.Size[0], Y: s.now.Size[1]}, true
}

// smallNow is where the small windows are that show, those that are in a box
// apart.
func (d *cabDisplays) smallNow() map[string]*smallPlace {
	out := make(map[string]*smallPlace)
	for _, mode := range d.smallModes() {
		if _, _, t := d.find(mode); t != nil || !d.smallShown(mode) {
			continue
		}
		if p := d.placing[mode]; p != nil {
			out[mode] = &smallPlace{p.s, p.rect} // not drawn since
			continue
		}
		p := d.smallStart(mode)
		if w := imgui.InternalFindWindowByName(smallWindows[mode].title); w != nil && w.CData != nil && w.Size().X > 50 {
			at, size := w.Pos(), w.Size()
			mid := imgui.Vec2{X: at.X + size.X/2, Y: at.Y + size.Y/2}
			for _, s := range d.screens {
				if pos, sz, ok := d.area(s); ok && inside(mid, pos, imgui.Vec2{X: pos.X + sz.X, Y: pos.Y + sz.Y}) {
					r := boxRect{(at.X - pos.X) / sz.X, (at.Y - pos.Y) / sz.Y, (at.X + size.X - pos.X) / sz.X, (at.Y + size.Y - pos.Y) / sz.Y}
					p = &smallPlace{s, r.pushedIn()}
					break
				}
			}
		}
		out[mode] = p
	}
	return out
}

// pushedIn is the same size, all of it on the screen.
func (r boxRect) pushedIn() boxRect {
	for axis := range 2 {
		l := min(r[axis+2]-r[axis], 1)
		lo := min(max(r[axis], 0), 1-l)
		r[axis], r[axis+2] = lo, lo+l
	}
	return r
}

// smallSize is a size in pixels as a part of a screen.
func (d *cabDisplays) smallSize(s *cabScreen, px [2]float32) [2]float32 {
	_, size, ok := d.area(s)
	if !ok {
		size = imgui.Vec2{X: 1920, Y: 1080}
	}
	return [2]float32{min(px[0]/size.X, 1), min(px[1]/size.Y, 1)}
}

// smallStart is where a small window goes the first time: with the tower a
// row along the bottom, which the displays leave free, and else the corners
// of the scope.
func (d *cabDisplays) smallStart(mode string) *smallPlace {
	s := d.screens[0]
	if d.cabin {
		if r, ok := d.smallRow()[mode]; ok {
			return &smallPlace{s, r}
		}
	}
	sz := d.smallSize(s, smallWindows[mode].usual)
	r := boxRect{0, 0, sz[0], sz[1]}
	const in = 0.008
	switch mode {
	case displayMessages: // bottom left
		r = boxRect{in, 1 - in - sz[1], in + sz[0], 1 - in}
	case displayCoach: // next to it
		x := in*2 + d.smallSize(s, smallWindows[displayMessages].usual)[0]
		r = boxRect{x, 1 - in - sz[1], x + sz[0], 1 - in}
	default: // bottom right
		r = boxRect{1 - in - sz[0], 1 - in - sz[1], 1 - in, 1 - in}
	}
	return &smallPlace{s, r.pushedIn()}
}

// smallRowTop is how much of the screen is left above the row of small
// windows, and smallRowWidth how wide that is.
const smallRowTop = 0.79

func (d *cabDisplays) smallRowWidth() float32 {
	return util.Select(d.kind == kindGround, float32(1), 0.64)
}

func (d *cabDisplays) smallRow() map[string]boxRect {
	w := d.smallRowWidth()
	return map[string]boxRect{displayMessages: {0, smallRowTop, 0.4 * w, 1}, displayControllers: {0.4 * w, smallRowTop, 0.68 * w, 1},
		displayCoach: {0.68 * w, smallRowTop, w, 1}}
}

// putSmall shows the small windows that are in places, there, and hides the
// other ones.
func (d *cabDisplays) putSmall(places map[string]*smallPlace) {
	d.placing = make(map[string]*smallPlace)
	for _, mode := range d.smallModes() {
		p := places[mode]
		if _, _, t := d.find(mode); t != nil {
			p = nil // in a box
		}
		d.showSmall(mode, p != nil)
		if p != nil {
			d.placing[mode] = &smallPlace{p.s, p.rect}
		}
	}
}

// keyUpPlaceSmall has a small window go where the layout has it, before it is
// drawn the first time after that.
func keyUpPlaceSmall(mode string) {
	d := keyUpCab
	if d == nil || d.placing[mode] == nil {
		return
	}
	p := d.placing[mode]
	pos, size, ok := d.area(p.s)
	if !ok { // on a monitor that is not there
		p = d.smallStart(mode)
		if pos, size, ok = d.area(p.s); !ok {
			return
		}
	}
	least := smallWindows[mode].least
	px := func(v float32) float32 { return float32(int(v + 0.5)) }
	w, h := max(px(p.rect.w()*size.X), least[0]), max(px(p.rect.h()*size.Y), least[1])
	// One that gets larger than it was here stays on the screen.
	x, y := max(min(px(p.rect[0]*size.X), size.X-w), 0), max(min(px(p.rect[1]*size.Y), size.Y-h), 0)
	imgui.SetNextWindowPosV(imgui.Vec2{X: pos.X + x, Y: pos.Y + y}, imgui.CondAlways, imgui.Vec2{})
	imgui.SetNextWindowSizeV(imgui.Vec2{X: w, Y: h}, imgui.CondAlways)
	delete(d.placing, mode)
}

// smallConfigs is where they are, to save; loadSmall puts them there again.
func (d *cabDisplays) smallConfigs() map[string]SmallConfig { return d.smallSaved(d.smallNow()) }

func (d *cabDisplays) loadSmall(saved map[string]SmallConfig) {
	places := make(map[string]*smallPlace)
	for mode, c := range saved {
		p := &smallPlace{d.screens[0], c.Rect}
		if !c.Main {
			i := slices.IndexFunc(d.screens, func(s *cabScreen) bool { return s != d.screens[0] && s.now != nil && s.monitor == c.Monitor })
			if i < 0 {
				p = d.smallStart(mode)
			} else {
				p.s = d.screens[i]
			}
		}
		places[mode] = p
	}
	d.putSmall(places)
}

// putOneSmall shows a small window somewhere; hideSmall takes it away.
func (d *cabDisplays) putOneSmall(mode string, p *smallPlace) {
	if d.placing == nil {
		d.placing = make(map[string]*smallPlace)
	}
	d.placing[mode] = p
	d.showSmall(mode, true)
}

func (d *cabDisplays) hideSmall(mode string) {
	delete(d.placing, mode)
	d.showSmall(mode, false)
}

// smallSaved is places in the form that is saved.
func (d *cabDisplays) smallSaved(places map[string]*smallPlace) map[string]SmallConfig {
	out := make(map[string]SmallConfig)
	for mode, p := range places {
		out[mode] = SmallConfig{Main: p.s == d.screens[0], Monitor: p.s.monitor, Rect: p.rect}
	}
	return out
}
