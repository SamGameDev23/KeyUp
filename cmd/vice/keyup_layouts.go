// cmd/vice/keyup_layouts.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: more than one layout for a place (Sam, 1-1), as for one monitor and
// for two. With one it opens by itself; with more there is a screen to choose
// from at the start, which Arrange screens goes to as well.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"

	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/util"
)

// layoutName is what a layout is called that is not given a name.
func (d *cabDisplays) layoutName() string {
	n := 1
	for _, s := range d.screens[1:] {
		if len(s.boxes) > 0 {
			n++
		}
	}
	return monitorCount(n)
}

func monitorCount(n int) string {
	if n <= 1 {
		return "One monitor"
	}
	return util.Select(n == 2, "Two monitors", fmt.Sprintf("%d monitors", n))
}

// freeName returns the name, with a number if there is a layout of that name.
func (d *cabDisplays) freeName(name string) string {
	out := name
	for i := 2; slices.ContainsFunc(d.saved.Layouts, func(l *LayoutConfig) bool { return strings.EqualFold(l.Name, out) }); i++ {
		out = fmt.Sprintf("%s %d", name, i)
	}
	return out
}

// layoutOrder is the order to choose from: first the ones for the monitors
// that are on, then the ones for fewer, and then what needs more; the one
// used last goes first in each.
func layoutOrder(layouts []*LayoutConfig, monitors int) []*LayoutConfig {
	rank := func(l *LayoutConfig) int {
		switch n := l.monitors(); {
		case n == monitors:
			return 0
		case n < monitors:
			return 1
		}
		return 2
	}
	out := slices.Clone(layouts)
	slices.SortStableFunc(out, func(a, b *LayoutConfig) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(b.Used, a.Used))
	})
	return out
}

// nameField is where a layout gets its name: a profile, as KeyUp calls it on
// the screen. Without one you do not go on (Sam, 1-1).
func (a *arrangeState) nameField(u *lobbyScreen, x, y, w float32) {
	missing := a.noName && strings.TrimSpace(a.name) == ""
	u.text(x, y+8, 13, false, util2(missing, lobbyRed, lobbyGrey), strings.Join(strings.Split("PROFILE NAME", ""), " "), 0)
	gui.PushFont(keyUpFont(max(int(16*u.s+0.5), 11)))
	imgui.PushStyleColorVec4(imgui.ColFrameBg, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.06})
	imgui.PushStyleColorVec4(imgui.ColBorder, util2(missing, lobbyRed, imgui.Vec4{X: 0.29, Y: 0.333, Z: 0.365, W: 1}))
	imgui.PushStyleVarFloat(imgui.StyleVarFrameRounding, 5)
	imgui.PushStyleVarFloat(imgui.StyleVarFrameBorderSize, 1)
	imgui.PushStyleVarVec2(imgui.StyleVarFramePadding, imgui.Vec2{X: 10 * u.s, Y: 8 * u.s})
	imgui.SetCursorScreenPos(u.pt(x, y+22))
	imgui.SetNextItemWidth(w * u.s)
	if a.focusName {
		imgui.SetKeyboardFocusHere()
		a.focusName = false
	}
	imgui.InputTextWithHint("##layoutname", "For example: "+a.d.layoutName(), &a.name, 0, nil)
	imgui.PopStyleVarV(3)
	imgui.PopStyleColorV(2)
	gui.PopFont()
}

// chooseLayout draws the layouts to choose from.
func (a *arrangeState) chooseLayout(u *lobbyScreen, p platform.Platform, x, w float32) {
	d := a.d
	u.text(x, 50, 34, true, lobbyWhite, "Choose your screens", 0)
	sub := "For " + d.key() + "."
	if a.first && a.paused {
		sub += " The traffic waits until you choose."
	}
	u.text(x, 88, 17, false, lobbySoft, sub, 0)

	layouts := layoutOrder(d.saved.Layouts, len(d.monitors))
	n := len(layouts) + 1 // and a new one
	cols := util.Select(n <= 6, 3, 4)
	rows := max((n+cols-1)/cols, 1)
	const gap = 18
	cw := (w - gap*float32(cols-1)) / float32(cols)
	ch := min((u.h-130-90-gap*float32(rows-1))/float32(rows), cw*0.72)
	for i := range n {
		cx, cy := x+float32(i%cols)*(cw+gap), 126+float32(i/cols)*(ch+gap)
		if i == len(layouts) {
			a.newLayoutCard(u, p, cx, cy, cw, ch)
			break
		}
		if a.layoutCard(u, layouts[i], cx, cy, cw, ch) {
			if layouts[i] != d.layout {
				d.save()
				d.useLayout(layouts[i])
				d.resolve(p)
			}
			a.name = d.layout.Name
			a.done()
			return
		}
		if !a.choosing || a.d == nil {
			return // to Arrange screens
		}
	}

	by := u.h - 66
	if len(a.elsewhere()) > 0 {
		if u.button(x, by, 250, 44, 16, "Copy from another scenario...", lobbyPlain) {
			imgui.OpenPopupStr("##copylayout")
		}
		a.copyMenu(u, p)
	}
	if !a.first && u.button(x+w-130, by, 130, 44, 16, "Back", lobbyPlain) {
		a.choosing = false
	}
}

// layoutCard is a layout to choose, with Edit and Delete; it reports a click
// on the card itself.
func (a *arrangeState) layoutCard(u *lobbyScreen, l *LayoutConfig, x, y, w, h float32) bool {
	d := a.d
	const foot = 76
	needs := l.monitors()
	missing := needs > len(d.monitors)

	// The small buttons first: what is there first gets the mouse.
	can := l != d.layout || a.first
	edit := u.button(x+w-util.Select(can, float32(134), 70), y+h-46, 58, 32, 14, "Edit", lobbyPlain)
	del := can && u.button(x+w-70, y+h-46, 58, 32, 14, "Delete", lobbyPlain)
	hov, click := u.hit(x, y, w, h)
	now := l == d.layout && !a.first
	u.rect(x, y, w, h, util2(hov, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.07}, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.03}), util2(hov || now, keyUpLink, lobbyEdge), 10, util.Select(hov || now, float32(1.5), 1))
	a.layoutPicture(u, l, x+14, y+14, w-28, h-foot-20)
	room := w - 150
	name := l.Name
	for r := []rune(name); len(r) > 1 && u.width(17, name) > room; {
		r = r[:len(r)-1]
		name = strings.TrimSpace(string(r)) + "..."
	}
	u.text(x+16, y+h-44, 17, true, lobbyWhite, name, 0)
	note, ink := fmt.Sprintf("%d monitor%s", needs, util.Select(needs == 1, "", "s")), lobbyGrey
	switch {
	case missing:
		note, ink = fmt.Sprintf("Needs %d monitors, %d on", needs, len(d.monitors)), keyUpWarn
	case now:
		note += ", in use"
	case l.Name == d.saved.Last && len(d.saved.Layouts) > 1:
		note += ", used last"
	}
	u.text(x+16, y+h-20, 14, false, ink, note, 0)

	if a.remove == l {
		u.rect(x+1, y+1, w-2, h-2, imgui.Vec4{X: 0.07, Y: 0.05, Z: 0.05, W: 0.96}, imgui.Vec4{}, 10, 0)
		u.text(x+w/2, y+h/2-34, 17, true, lobbyWhite, "Delete "+name+"?", 0.5)
		mouse := u.mouse
		in := func(bx float32) bool {
			p0, p1 := u.pt(bx, y+h/2-6), u.pt(bx+110, y+h/2+34)
			return inside(mouse, p0, p1)
		}
		for _, b := range []struct {
			x     float32
			label string
			fill  imgui.Vec4
		}{{x + w/2 - 116, "Delete", imgui.Vec4{X: 0.55, Y: 0.17, Z: 0.15, W: 1}}, {x + w/2 + 6, "Keep it", imgui.Vec4{X: 0.2, Y: 0.23, Z: 0.26, W: 1}}} {
			u.rect(b.x, y+h/2-6, 110, 40, b.fill, util2(in(b.x), lobbyWhite, imgui.Vec4{}), 6, 1)
			u.text(b.x+55, y+h/2+14, 15, true, lobbyWhite, b.label, 0.5)
		}
		if click || edit || del {
			if in(x + w/2 - 116) {
				d.saved.Layouts = slices.DeleteFunc(d.saved.Layouts, func(o *LayoutConfig) bool { return o == l })
				if d.layout == l { // at the start, before one is chosen
					d.layout = nil
					if len(d.saved.Layouts) == 0 {
						a.choosing = false
					}
				}
			}
			a.remove = nil
		}
		return false
	}
	switch {
	case edit:
		if l != d.layout {
			d.save()
			d.useLayout(l)
			d.resolved = false
		}
		a.name, a.choosing, a.screen = l.Name, false, d.screens[0]
	case del:
		a.remove = l
	case click:
		return true
	}
	return false
}

// newLayoutCard starts a layout from the beginning.
func (a *arrangeState) newLayoutCard(u *lobbyScreen, p platform.Platform, x, y, w, h float32) {
	hov, click := u.hit(x, y, w, h)
	u.rect(x, y, w, h, util2(hov, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.07}, imgui.Vec4{}), util2(hov, keyUpLink, lobbyEdge), 10, util.Select(hov, float32(1.5), 1))
	u.text(x+w/2, y+h/2-16, 40, false, util2(hov, lobbyWhite, lobbySoft), "+", 0.5)
	u.text(x+w/2, y+h/2+22, 17, true, util2(hov, lobbyWhite, lobbySoft), "New profile", 0.5)
	if click {
		a.newLayout(p, nil)
	}
}

// newLayout goes to Arrange screens with one that has no name yet: the
// standard one, or a copy.
func (a *arrangeState) newLayout(p platform.Platform, from *LayoutConfig) {
	d := a.d
	d.save()
	d.each(func(_ *cabScreen, _ *cabBox, t *cabTab) bool { d.park(t); return true })
	d.layout, a.name = nil, ""
	if from == nil {
		d.standard()
	} else {
		a.openLayout(from.Screens)
		d.loading = from.Small
		a.name = from.Name
	}
	d.resolve(p)
	a.choosing, a.screen = false, d.screens[0]
}

// openLayout puts up the screens of another scenario, with the displays set
// as they are here.
func (a *arrangeState) openLayout(screens []ScreenConfig) {
	d := a.d
	var out []ScreenConfig
	for _, s := range screens {
		s.Boxes = slices.Clone(s.Boxes)
		for i := range s.Boxes {
			s.Boxes[i].Tabs = util.MapSlice(s.Boxes[i].Tabs, func(t CabTabConfig) CabTabConfig {
				if pc, ok := d.parked[t.Mode]; ok {
					return pc
				}
				return CabTabConfig{Mode: t.Mode}
			})
		}
		out = append(out, s)
	}
	d.load(out)
	// What there is not here leaves a box empty: something else goes there.
	d.fillEmpty()
}

// fillEmpty puts what is not shown yet in the boxes with nothing.
func (d *cabDisplays) fillEmpty() {
	for _, s := range d.screens {
		for _, b := range s.boxes {
			for _, mode := range d.displays() {
				if len(b.tabs) > 0 {
					break
				}
				if _, _, t := d.find(mode); t == nil {
					if t := d.newTab(mode); t != nil {
						b.tabs = []*cabTab{t}
					}
				}
			}
		}
	}
}

// copied is a layout of another place or kind of scenario.
type copied struct {
	label  string
	layout *LayoutConfig
}

func (a *arrangeState) elsewhere() []copied {
	var out []copied
	for key, sc := range util.SortedMap(a.d.config.KeyUpScreens) {
		if key == a.d.key() {
			continue
		}
		for _, l := range sc.Layouts {
			out = append(out, copied{label: key + ": " + l.Name, layout: l})
		}
	}
	return out
}

// copyMenu is the list of those.
func (a *arrangeState) copyMenu(u *lobbyScreen, p platform.Platform) {
	s := u.s
	imgui.PushStyleColorVec4(imgui.ColPopupBg, imgui.Vec4{X: 0.094, Y: 0.106, Z: 0.118, W: 1})
	imgui.PushStyleColorVec4(imgui.ColBorder, imgui.Vec4{X: 0.29, Y: 0.333, Z: 0.365, W: 1})
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 12 * s, Y: 12 * s})
	imgui.PushStyleVarFloat(imgui.StyleVarPopupRounding, 8)
	defer func() { imgui.PopStyleVarV(2); imgui.PopStyleColorV(2) }()
	if !imgui.BeginPopup("##copylayout") {
		return
	}
	defer imgui.EndPopup()
	gui.PushFont(keyUpFont(max(int(15*s+0.5), 11)))
	defer gui.PopFont()
	for i, c := range a.elsewhere() {
		imgui.PushIDInt(int32(i))
		if arrangeRow(c.label, "", false, 380*s, 34*s) {
			a.newLayout(p, c.layout)
			imgui.CloseCurrentPopup()
		}
		imgui.PopID()
	}
}

// layoutPicture draws the monitors of a layout, small.
func (a *arrangeState) layoutPicture(u *lobbyScreen, l *LayoutConfig, x, y, w, h float32) {
	d := a.d
	main := platform.KeyUpMonitor{Size: [2]float32{1920, 1080}}
	if d.mainMon < len(d.monitors) {
		main = d.monitors[d.mainMon]
	}
	type mon struct {
		m     platform.KeyUpMonitor
		whole bool
		boxes []BoxConfig
	}
	var ms []mon
	for i, s := range l.Screens {
		if i == 0 {
			ms = append(ms, mon{main, true, s.Boxes})
		} else if len(s.Boxes) > 0 {
			ms = append(ms, mon{s.Monitor, s.Whole, s.Boxes})
		}
	}
	lo, hi := [2]float32{1e9, 1e9}, [2]float32{-1e9, -1e9}
	for _, m := range ms {
		for i := range 2 {
			lo[i], hi[i] = min(lo[i], m.m.Pos[i]), max(hi[i], m.m.Pos[i]+m.m.Size[i])
		}
	}
	k := min(w/max(hi[0]-lo[0], 1), h/max(hi[1]-lo[1], 1))
	ox, oy := x+(w-(hi[0]-lo[0])*k)/2, y+(h-(hi[1]-lo[1])*k)/2
	in := util.Select(len(ms) > 1, float32(3), 0)
	for _, m := range ms {
		p0 := u.pt(ox+(m.m.Pos[0]-lo[0])*k+in, oy+(m.m.Pos[1]-lo[1])*k)
		p1 := u.pt(ox+(m.m.Pos[0]+m.m.Size[0]-lo[0])*k-in, oy+(m.m.Pos[1]+m.m.Size[1]-lo[1])*k)
		u.dl.AddRectFilled(p0, p1, keyUpU32(util2(m.whole, imgui.Vec4{W: 1}, arrangeDesktop)))
		for _, b := range m.boxes {
			q0, q1 := boxPixels(b.Rect, p0, imgui.Vec2{X: p1.X - p0.X, Y: p1.Y - p0.Y})
			u.dl.PushClipRectV(q0, q1, true)
			if len(b.Tabs) > 0 {
				t := b.Tabs[min(max(b.Active, 0), len(b.Tabs)-1)]
				a.picture(u.dl, &cabTab{mode: t.Mode}, q0, q1)
				lobbyText(u.dl, imgui.Vec2{X: (q0.X + q1.X) / 2, Y: (q0.Y + q1.Y) / 2}, 12*u.s, true, keyUpU32(lobbyWhite), d.modeName(t.Mode), 0.5)
			}
			u.dl.PopClipRect()
			u.dl.AddRectV(q0, q1, keyUpU32(imgui.Vec4{X: 0.38, Y: 0.42, Z: 0.45, W: 1}), 0, 0, 1)
		}
		u.dl.AddRectV(p0, p1, keyUpU32(arrangeFrame), 2, 0, 1.5)
	}
}
