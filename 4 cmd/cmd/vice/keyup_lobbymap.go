// cmd/vice/keyup_lobbymap.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the map in the lobby (Sam, 1-1): the sectors of the TRACON at
// three altitudes, or the airport with its runways and taxiways, in the
// colors of who has them. The sectors were drawn from the SOPs on the
// corners of the real video maps, in miles from the airport
// (resources/lobby/*.json).

import (
	"encoding/json"
	gomath "math"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/mmp/earcut"

	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/server"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

type lobbyRegion struct {
	Alt    int              `json:"alt"`
	ID     string           `json:"id"`
	Polys  [][][][2]float32 `json:"polys"` // each an outline, and holes
	Thin   [][][2]float32   `json:"thin"`  // the outline a little inward
	Wide   [][][2]float32   `json:"wide"`
	Labels [][3]float32     `json:"labels"` // where, and whether there is room for a name

	tris [][3][2]float32
}

type lobbyMap struct {
	Scenarios []string       `json:"scenarios"`
	Radius    float32        `json:"radius"`
	Lines     [][][2]float32 `json:"lines"`
	Regions   []*lobbyRegion `json:"regions"`
}

var lobbyMaps []*lobbyMap

// lobbyMapFor is the map for a scenario, or nil. One without sectors is
// used when there is none with them yet: then only the lines show.
func lobbyMapFor(scenario string) *lobbyMap {
	if lobbyMaps == nil {
		for _, name := range []string{"BNA_south", "M03_north", "M03_south", "BNA_north", "BNA_other", "M03_other"} {
			m := &lobbyMap{}
			if fn := "lobby/" + name + ".json"; util.ResourceExists(fn) && json.Unmarshal(util.LoadResourceBytes(fn), m) == nil {
				for _, r := range m.Regions {
					r.triangulate()
				}
				lobbyMaps = append(lobbyMaps, m)
			}
		}
	}
	for _, m := range lobbyMaps {
		for _, s := range m.Scenarios {
			if s == scenario || strings.HasSuffix(s, "*") && strings.HasPrefix(scenario, s[:len(s)-1]) {
				return m
			}
		}
	}
	return nil
}

func (r *lobbyRegion) triangulate() {
	for _, rings := range r.Polys {
		var poly earcut.Polygon
		for _, ring := range rings {
			var vs []earcut.Vertex
			for _, p := range ring {
				vs = append(vs, earcut.Vertex{P: [2]float64{float64(p[0]), float64(p[1])}})
			}
			if len(vs) > 2 {
				poly.Rings = append(poly.Rings, vs)
			}
		}
		if len(poly.Rings) == 0 {
			continue
		}
		for _, t := range earcut.Triangulate(poly) {
			var tr [3][2]float32
			for i := range 3 {
				tr[i] = [2]float32{float32(t.Vertices[i].P[0]), float32(t.Vertices[i].P[1])}
			}
			r.tris = append(r.tris, tr)
		}
	}
}

func (r *lobbyRegion) contains(p [2]float32) bool {
	for _, rings := range r.Polys {
		in := false
		for _, ring := range rings {
			for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
				if (ring[i][1] > p[1]) != (ring[j][1] > p[1]) &&
					p[0] < (ring[j][0]-ring[i][0])*(p[1]-ring[i][1])/(ring[j][1]-ring[i][1])+ring[i][0] {
					in = !in
				}
			}
		}
		if in {
			return true
		}
	}
	return false
}

// has reports whether a position has airspace at an altitude.
func (m *lobbyMap) has(pos sim.TCP, alt int) bool {
	for _, r := range m.Regions {
		if r.Alt == alt && r.ID == string(pos) {
			return true
		}
	}
	return false
}

// lobbyView is where a map is on the screen.
type lobbyView struct {
	dl    *imgui.DrawList
	c     imgui.Vec2
	s     float32 // pixels a unit
	flip  float32 // -1 if y goes up
	off   [2]float32
	alpha float32
	ui    float32 // the scale of the screen
}

func (v *lobbyView) at(p [2]float32) imgui.Vec2 {
	return imgui.Vec2{X: v.c.X + (p[0]-v.off[0])*v.s, Y: v.c.Y + (p[1]-v.off[1])*v.s*v.flip}
}

func (v *lobbyView) back(p imgui.Vec2) [2]float32 {
	return [2]float32{(p.X-v.c.X)/v.s + v.off[0], (p.Y-v.c.Y)/(v.s*v.flip) + v.off[1]}
}

func (v *lobbyView) col(c imgui.Vec4, a float32) uint32 { return keyUpU32(keyUpAlpha(c, a*v.alpha)) }

func (v *lobbyView) line(pts [][2]float32, c uint32, w float32, closed bool) {
	if len(pts) < 2 {
		return
	}
	sc := make([]imgui.Vec2, len(pts))
	for i, p := range pts {
		sc[i] = v.at(p)
	}
	v.dl.AddPolyline(&sc[0], int32(len(sc)), c, util.Select(closed, imgui.DrawFlagsClosed, imgui.DrawFlagsNone), w)
}

// lobbyLook is how a position looks on the map.
type lobbyLook struct {
	color imgui.Vec4
	by    string // the name under the position
	mine  bool
	lit   bool // the mouse is on it, here or in the list
	taken bool // somebody else has it
}

// lobbyChip draws a position's chip: as in the list.
func (v *lobbyView) chip(at imgui.Vec2, id string, l lobbyLook, name bool) {
	s := v.ui
	w, h := 50*s, util.Select(name, 47*s, 32*s)
	p0 := imgui.Vec2{X: at.X - w/2, Y: at.Y - h/2}
	p1 := imgui.Vec2{X: at.X + w/2, Y: at.Y + h/2}
	dark, white := imgui.Vec4{X: 0.07, Y: 0.09, Z: 0.106, W: 1}, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 1}
	ink, bg, edge := l.color, dark, l.color
	go_ := l.lit && !l.mine && !l.taken
	switch {
	case l.mine:
		bg, ink = l.color, imgui.Vec4{X: 0.043, Y: 0.05, Z: 0.06, W: 1}
	case go_:
		bg, ink, edge = white, imgui.Vec4{X: 0.043, Y: 0.05, Z: 0.06, W: 1}, white
	case l.by == "" || l.by == "Take":
		ink = white
	}
	v.dl.AddRectFilledV(p0, p1, v.col(bg, 1), 5*s, 0)
	v.dl.AddRectV(p0, p1, v.col(edge, 1), 5*s, 0, 1.8*s)
	lobbyText(v.dl, imgui.Vec2{X: at.X, Y: p0.Y + util.Select(name, 15*s, h/2)}, 17.5*s, true, v.col(ink, 1), id, 0.5)
	if name {
		lobbyText(v.dl, imgui.Vec2{X: at.X, Y: p0.Y + 33.5*s}, 14*s, false, v.col(ink, 1), l.by, 0.5)
	}
}

// lobbyText writes with the middle of the text at the height of at; anchor
// 0 has it start there, 0.5 in the middle and 1 end there. It returns the
// width.
func lobbyText(dl *imgui.DrawList, at imgui.Vec2, px float32, bold bool, col uint32, text string, anchor float32) float32 {
	f := gui.KeyUpPixelFont(util.Select(bold, gui.Fonts.RobotoBold, gui.Fonts.RobotoRegular), max(int(px+0.5), 8))
	gui.PushFont(f)
	sz := imgui.CalcTextSize(text)
	dl.AddTextVec2(imgui.Vec2{X: at.X - sz.X*anchor, Y: at.Y - sz.Y/2}, col, text)
	gui.PopFont()
	return sz.X
}

// drawTRACON draws the sectors, and returns the one under the mouse.
func (m *lobbyMap) drawTRACON(v *lobbyView, alt int, mouse imgui.Vec2, hover bool, look func(pos sim.TCP) (lobbyLook, bool)) sim.TCP {
	grey, white := imgui.Vec4{X: 0.604, Y: 0.635, Z: 0.659, W: 1}, imgui.Vec4{X: 0.902, Y: 0.914, Z: 0.925, W: 1}
	under := sim.TCP("")
	at := v.back(mouse)
	for _, r := range m.Regions {
		if r.Alt != alt {
			continue
		}
		l, known := look(sim.TCP(r.ID))
		if known && hover && r.contains(at) {
			under = sim.TCP(r.ID)
		}
		a := float32(0)
		if known && l.lit {
			a = 0.26
		} else if known && l.mine {
			a = 0.13
		}
		if a > 0 {
			for _, t := range r.tris {
				v.dl.AddTriangleFilled(v.at(t[0]), v.at(t[1]), v.at(t[2]), v.col(l.color, a))
			}
		}
	}
	for i := 1; i < 9; i++ {
		v.dl.AddCircleV(v.at([2]float32{}), float32(i)*5*v.s, v.col(white, 0.06), 96, 1)
	}
	for _, l := range m.Lines {
		v.line(l, v.col(grey, 0.7), 1, false)
	}
	for _, mine := range []bool{false, true} { // one's own on top
		for _, r := range m.Regions {
			if r.Alt != alt {
				continue
			}
			l, known := look(sim.TCP(r.ID))
			if !known {
				if !mine {
					for _, o := range r.Thin {
						v.line(o, v.col(imgui.Vec4{X: 0.34, Y: 0.38, Z: 0.42, W: 1}, 1), 1.5*v.ui, true)
					}
				}
				continue
			}
			if l.mine != mine {
				continue
			}
			for _, o := range util.Select(mine, r.Wide, r.Thin) {
				v.line(o, v.col(l.color, 1), util.Select(mine, 3.5*v.ui, 1.7*v.ui), true)
			}
		}
	}
	for _, r := range m.Regions {
		if r.Alt != alt {
			continue
		}
		l, known := look(sim.TCP(r.ID))
		for _, lb := range r.Labels {
			p := v.at([2]float32{lb[0], lb[1]})
			if !known {
				if r.ID == "TWR" {
					lobbyText(v.dl, p, 14*v.ui, false, v.col(grey, 1), "TWR", 0.5)
				}
				continue
			}
			v.chip(p, r.ID, l, lb[2] > 0)
		}
	}
	return under
}

// drawLobbyCab draws the airport, and returns the position under the mouse.
func drawLobbyCab(v *lobbyView, facility string, cm *cabMaps, mouse imgui.Vec2, hover bool, st *server.LobbyState, look func(pos sim.TCP) (lobbyLook, bool)) sim.TCP {
	sf := cm.sf
	p2 := func(p sim.FeetPt) [2]float32 { return [2]float32{p[0], p[1]} }
	for _, t := range cm.asdex {
		c := imgui.Vec4{X: 0.13, Y: 0.15, Z: 0.17, W: 1}
		switch t.color {
		case asdexStructure:
			c = imgui.Vec4{X: 0.27, Y: 0.31, Z: 0.35, W: 1}
		case asdexRunway, asdexTaxiway:
			continue
		}
		v.dl.AddTriangleFilled(v.at(p2(t.p[0])), v.at(p2(t.p[1])), v.at(p2(t.p[2])), v.col(c, 1))
	}
	under := sim.TCP("")
	best := float32(260) // feet
	m := v.back(mouse)
	mp := sim.FeetPt{m[0], m[1]}
	// Ground has the taxiways.
	for i := range sf.Edges {
		e := &sf.Edges[i]
		if e.Runway != "" || e.Name == "" {
			continue
		}
		line := e.Centerline()
		a, b := line[0], line[len(line)-1]
		pos := sim.KeyUpCabGroundAt(facility, sim.FeetPt{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2})
		if l, ok := look(pos); ok {
			pts := make([][2]float32, len(line))
			for j, p := range line {
				pts[j] = p2(p)
				if hover {
					if d := float32(gomath.Hypot(float64(p[0]-mp[0]), float64(p[1]-mp[1]))); d < best {
						best, under = d, pos
					}
				}
			}
			v.line(pts, v.col(l.color, util.Select(l.lit, float32(1), util.Select(l.mine, float32(0.85), 0.5))), max(95*v.s, 2), false)
		}
	}
	// Local has the runways.
	for i := range sf.Runways {
		r := &sf.Runways[i]
		pos := sim.KeyUpCabLocalOf(facility, r.Ends[0].ID)
		l, ok := look(pos)
		if !ok {
			l.color = imgui.Vec4{X: 0.5, Y: 0.55, Z: 0.6, W: 1}
		}
		a, b := v.at(p2(r.Ends[0].P)), v.at(p2(r.Ends[1].P))
		v.dl.AddLineV(a, b, v.col(imgui.Vec4{W: 1}, 1), max(310*v.s, 8))
		v.dl.AddLineV(a, b, v.col(l.color, 1), max(util.Select(l.lit || l.mine, float32(190), 150)*v.s, 4))
		if ok && hover && r.Contains(mp, 160) {
			under = pos
		}
		u := imgui.Vec2{X: b.X - a.X, Y: b.Y - a.Y}
		n := float32(gomath.Hypot(float64(u.X), float64(u.Y)))
		u.X, u.Y = u.X/n, u.Y/n
		for k, e := range r.Ends {
			q, d := a, float32(-1)
			if k == 1 {
				q, d = b, 1
			}
			off := 20 * v.ui
			shift := float32(0)
			if strings.HasSuffix(e.ID, "C") && u.Y*u.Y > 0.5 {
				shift = -9 * v.ui // next to its parallel
			} else if (e.ID == "18L" || e.ID == "36R") && u.Y*u.Y > 0.5 {
				shift = 9 * v.ui
			}
			lobbyText(v.dl, imgui.Vec2{X: q.X + u.X*d*off + shift, Y: q.Y + u.Y*d*off}, 16*v.ui, false, v.col(imgui.Vec4{X: 0.875, Y: 0.894, Z: 0.91, W: 1}, 1), e.ID, 0.5)
		}
	}
	for pos, at := range util.SortedMap(sim.KeyUpCabFor(facility).Chips) {
		if l, ok := look(pos); ok {
			p := v.at(at)
			v.chip(p, string(pos), l, true)
			if hover && cabAbs32(mouse.X-p.X) < 25*v.ui && cabAbs32(mouse.Y-p.Y) < 24*v.ui {
				under = pos
			}
		}
	}
	return under
}
