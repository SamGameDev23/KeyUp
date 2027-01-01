// cmd/vice/keyup_cabcommon.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: what the ASDE-X (keyup_asdex.go) and the tower cab display
// (keyup_towercab.go) share: the view, the triangles of the maps, text, the
// symbols, and the targets between two updates of the sim.

import (
	"image"
	gomath "math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/mmp/earcut"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/client"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

type rgb8 [3]uint8

func (c rgb8) u32(alpha float32) uint32 {
	return imgui.ColorU32Vec4(imgui.Vec4{X: float32(c[0]) / 255, Y: float32(c[1]) / 255, Z: float32(c[2]) / 255, W: alpha})
}

// lit is the color at a brightness of 1 to 99; the colors are given as they
// look at the default, 95.
func (c rgb8) lit(brite int) uint32 {
	s := float32(brite) / 95
	f := func(v uint8) uint8 { return uint8(min(float32(v)*s, 255)) }
	return rgb8{f(c[0]), f(c[1]), f(c[2])}.u32(1)
}

///////////////////////////////////////////////////////////////////////////
// The view

// cabViewport is a map view of the surface: what is at its center, how many
// feet a pixel is, and how far it is turned.
type cabViewport struct {
	Center  sim.FeetPt
	FtPx    float32
	Rot     float32 // degrees
	min     imgui.Vec2
	max     imgui.Vec2
	sin     float32
	cos     float32
	half    imgui.Vec2
	corners float32 // from the center to a corner, feet
}

func (v *cabViewport) begin(p0, p1 imgui.Vec2) {
	v.min, v.max = p0, p1
	v.half = imgui.Vec2{X: (p0.X + p1.X) / 2, Y: (p0.Y + p1.Y) / 2}
	s, c := gomath.Sincos(float64(v.Rot) * gomath.Pi / 180)
	v.sin, v.cos = float32(s), float32(c)
	v.corners = float32(gomath.Hypot(float64(p1.X-p0.X), float64(p1.Y-p0.Y))) / 2 * v.FtPx
}

func (v *cabViewport) screen(p sim.FeetPt) imgui.Vec2 {
	x, y := (p[0]-v.Center[0])/v.FtPx, (p[1]-v.Center[1])/v.FtPx
	return imgui.Vec2{X: v.half.X + x*v.cos + y*v.sin, Y: v.half.Y - (-x*v.sin + y*v.cos)}
}

func (v *cabViewport) feet(p imgui.Vec2) sim.FeetPt {
	x, y := (p.X-v.half.X)*v.FtPx, -(p.Y-v.half.Y)*v.FtPx
	return sim.FeetPt{v.Center[0] + x*v.cos - y*v.sin, v.Center[1] + x*v.sin + y*v.cos}
}

// heading is the direction of a true heading on the screen, clockwise from
// up.
func (v *cabViewport) heading(h float32) float32 { return h - v.Rot }

// sees reports whether a circle is in view.
func (v *cabViewport) sees(p sim.FeetPt, r float32) bool {
	dx, dy := p[0]-v.Center[0], p[1]-v.Center[1]
	return float32(gomath.Hypot(float64(dx), float64(dy))) < v.corners+r
}

// zoomAt zooms by a factor, keeping the point under the cursor where it is
// if at is not nil.
func (v *cabViewport) zoomAt(f, lo, hi float32, at *imgui.Vec2) {
	was := v.FtPx
	v.FtPx = min(max(v.FtPx*f, lo), hi)
	if at == nil || v.FtPx == was {
		return
	}
	s := v.FtPx
	v.FtPx = was
	p := v.feet(*at)
	v.FtPx = s
	q := v.feet(*at)
	v.Center[0] += p[0] - q[0]
	v.Center[1] += p[1] - q[1]
}

///////////////////////////////////////////////////////////////////////////
// Maps

type cabTriangle struct {
	p     [3]sim.FeetPt
	mid   sim.FeetPt
	r     float32
	color int
}

// cabTriangles cuts an area with holes into triangles.
func cabTriangles(rings [][]sim.FeetPt, color int) []cabTriangle {
	var poly earcut.Polygon
	for _, r := range rings {
		var vs []earcut.Vertex
		for i, p := range r {
			if i > 0 && i == len(r)-1 && p == r[0] {
				break
			}
			vs = append(vs, earcut.Vertex{P: [2]float64{float64(p[0]), float64(p[1])}})
		}
		if len(vs) > 2 {
			poly.Rings = append(poly.Rings, vs)
		}
	}
	if len(poly.Rings) == 0 {
		return nil
	}
	var out []cabTriangle
	for _, t := range earcut.Triangulate(poly) {
		tr := cabTriangle{color: color}
		for i := range 3 {
			tr.p[i] = sim.FeetPt{float32(t.Vertices[i].P[0]), float32(t.Vertices[i].P[1])}
			tr.mid[0] += tr.p[i][0] / 3
			tr.mid[1] += tr.p[i][1] / 3
		}
		for i := range 3 {
			tr.r = max(tr.r, feetDist(tr.p[i], tr.mid))
		}
		out = append(out, tr)
	}
	return out
}

func feetDist(a, b sim.FeetPt) float32 {
	return float32(gomath.Hypot(float64(a[0]-b[0]), float64(a[1]-b[1])))
}

func drawCabTriangles(dl *imgui.DrawList, v *cabViewport, tris []cabTriangle, colors []uint32) {
	// Without anti-aliasing, or the seams between the triangles show.
	flags := dl.Flags()
	dl.SetFlags(flags &^ imgui.DrawListFlags(imgui.DrawListFlagsAntiAliasedFill))
	for i := range tris {
		t := &tris[i]
		if v.sees(t.mid, t.r) {
			dl.AddTriangleFilled(v.screen(t.p[0]), v.screen(t.p[1]), v.screen(t.p[2]), colors[t.color])
		}
	}
	dl.SetFlags(flags)
}

// The areas of the ASDE-X map.
const (
	asdexTaxiway = iota
	asdexApron
	asdexStructure
	asdexRunway
)

type cabLine struct {
	pts   []sim.FeetPt
	mid   sim.FeetPt
	r     float32
	color rgb8
	width float32
}

// cabShape is an area of the cab's map. Its edges are drawn smoothly, and a
// stripe that is thinner than a pixel is drawn as a line that fades.
type cabShape struct {
	tris  []cabTriangle
	rings [][]sim.FeetPt
	color rgb8
	mid   sim.FeetPt
	r     float32
	thin  float32 // the width, if it is a stripe
	axis  [2]sim.FeetPt
}

func makeCabShape(rings [][]sim.FeetPt, color rgb8) cabShape {
	s := cabShape{tris: cabTriangles(rings, 0), rings: rings, color: color}
	var pts []sim.FeetPt
	for _, r := range rings {
		pts = append(pts, r...)
	}
	lo, hi := pts[0], pts[0]
	for _, p := range pts {
		lo = sim.FeetPt{min(lo[0], p[0]), min(lo[1], p[1])}
		hi = sim.FeetPt{max(hi[0], p[0]), max(hi[1], p[1])}
	}
	s.mid = sim.FeetPt{(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2}
	s.r = feetDist(lo, s.mid)
	if len(rings) != 1 || len(rings[0]) > 7 || len(rings[0]) < 4 {
		return s
	}
	// Along its longest side.
	var u sim.FeetPt
	var long float32
	for i := 1; i < len(rings[0]); i++ {
		a, b := rings[0][i-1], rings[0][i]
		if d := feetDist(a, b); d > long {
			long, u = d, sim.FeetPt{(b[0] - a[0]) / d, (b[1] - a[1]) / d}
		}
	}
	var al, ac [2]float32
	for i, p := range rings[0] {
		d := sim.FeetPt{p[0] - s.mid[0], p[1] - s.mid[1]}
		along, across := d[0]*u[0]+d[1]*u[1], d[0]*u[1]-d[1]*u[0]
		if i == 0 {
			al, ac = [2]float32{along, along}, [2]float32{across, across}
		}
		al, ac = [2]float32{min(al[0], along), max(al[1], along)}, [2]float32{min(ac[0], across), max(ac[1], across)}
	}
	s.thin = max(ac[1]-ac[0], 0.1)
	c := (ac[0] + ac[1]) / 2
	for i, d := range al {
		s.axis[i] = sim.FeetPt{s.mid[0] + u[0]*d + u[1]*c, s.mid[1] + u[1]*d - u[0]*c}
	}
	return s
}

func (s *cabShape) draw(dl *imgui.DrawList, v *cabViewport) {
	if !v.sees(s.mid, s.r) {
		return
	}
	if w := s.thin / v.FtPx; s.thin > 0 && w < 1.6 {
		if w > 0.12 {
			dl.AddLineV(v.screen(s.axis[0]), v.screen(s.axis[1]), s.color.u32(min(w, 1)), max(w, 1))
		}
		return
	}
	drawCabTriangles(dl, v, s.tris, []uint32{s.color.u32(1)})
	for _, r := range s.rings {
		pts := make([]imgui.Vec2, len(r))
		for i, p := range r {
			pts[i] = v.screen(p)
		}
		dl.AddPolyline(&pts[0], int32(len(pts)), s.color.u32(0.5), 0, 1)
	}
}

// cabHoldBar is where a hold bar of a runway is: at the runway's edge,
// across the mouth of a taxiway.
type cabHoldBar struct {
	strip string
	a, b  sim.FeetPt
}

// cabMaps are an airport's maps, ready to draw.
type cabMaps struct {
	sf       *sim.Surface
	asdex    []cabTriangle
	cabFill  []cabShape
	cabLines []cabLine
	holdBars []cabHoldBar
}

func makeCabMaps(sf *sim.Surface) *cabMaps {
	m := &cabMaps{sf: sf}
	kind := map[string]int{"taxiway": asdexTaxiway, "apron": asdexApron, "structure": asdexStructure, "runway": asdexRunway}
	for _, k := range []string{"apron", "taxiway", "structure", "runway"} {
		for _, a := range sf.ASDEX {
			if a.Type == k {
				m.asdex = append(m.asdex, cabTriangles(a.Rings, kind[k])...)
			}
		}
	}
	for _, s := range sf.Cab {
		c := parseHexColor(s.Color)
		if len(s.Fill) > 0 {
			m.cabFill = append(m.cabFill, makeCabShape(s.Fill, c))
			continue
		}
		if len(s.Line) < 2 {
			continue
		}
		l := cabLine{pts: s.Line, color: c, width: max(s.Width, 1)}
		for _, p := range s.Line {
			l.mid[0] += p[0] / float32(len(s.Line))
			l.mid[1] += p[1] / float32(len(s.Line))
		}
		for _, p := range s.Line {
			l.r = max(l.r, feetDist(p, l.mid))
		}
		m.cabLines = append(m.cabLines, l)
	}
	m.findHoldBars()
	return m
}

func parseHexColor(s string) rgb8 {
	var c rgb8
	s = strings.ToLower(strings.TrimPrefix(s, "#"))
	if len(s) != 6 {
		return rgb8{255, 255, 255}
	}
	for i := range 3 {
		for _, ch := range s[2*i : 2*i+2] {
			d := strings.IndexRune("0123456789abcdef", ch)
			c[i] = c[i]*16 + uint8(max(d, 0))
		}
	}
	return c
}

// findHoldBars looks along both edges of every runway for the taxiways that
// open on to it.
func (m *cabMaps) findHoldBars() {
	paved := func(p sim.FeetPt) bool {
		for _, a := range m.sf.ASDEX {
			if a.Type == "taxiway" && sim.InsideRings(a.Rings, p) {
				return true
			}
		}
		return false
	}
	for _, rw := range m.sf.Runways {
		a, b := rw.Ends[0].P, rw.Ends[1].P
		l := feetDist(a, b)
		u := sim.FeetPt{(b[0] - a[0]) / l, (b[1] - a[1]) / l}
		for _, side := range []float32{-1, 1} {
			at := func(d, off float32) sim.FeetPt {
				return sim.FeetPt{a[0] + u[0]*d + u[1]*off*side, a[1] + u[1]*d - u[0]*off*side}
			}
			from := float32(-1)
			for d := float32(-60); d <= l+60; d += 10 {
				in := d < l+60 && paved(at(d, rw.Width/2+14))
				if in && from < 0 {
					from = d
				} else if !in && from >= 0 {
					if d-from > 40 {
						m.holdBars = append(m.holdBars, cabHoldBar{rw.ID, at(from, rw.Width/2+4), at(d, rw.Width/2+4)})
					}
					from = -1
				}
			}
		}
	}
}

///////////////////////////////////////////////////////////////////////////
// Text

// cabFonts are the scopes' bitmap fonts, in an atlas that imgui's windows
// can draw from.
type cabFonts struct {
	fonts []*renderer.Font
}

func loadCabFonts(r renderer.Renderer, p platform.Platform, lg *log.Logger) *cabFonts {
	fonts, err := renderer.LoadBitmapFonts(util.LoadFontBytes("stars-bitmaps.msgpack.zst"))
	if err != nil {
		lg.Errorf("cab fonts: %v", err)
		return &cabFonts{}
	}
	for _, s := range []*cabSymbol{&cabSymbols.asdex, &cabSymbols.jet, &cabSymbols.jetEngines, &cabSymbols.quad, &cabSymbols.tri, &cabSymbols.rear, &cabSymbols.bizjet,
		&cabSymbols.prop, &cabSymbols.twin, &cabSymbols.turboprop, &cabSymbols.heli} {
		s.tex = s.texture(r)
	}
	scale := util.Select(runtime.GOOS == "windows", p.DPIScale(), float32(1))
	return &cabFonts{fonts: append(renderer.CreateBitmapFontAtlas(r, p.DPIScale(), util.SortedMap(fonts)), makeASDEXFonts(r, scale)...)}
}

// cabFont is a font at a size, with the distance between its characters.
type cabFont struct {
	f       *renderer.Font
	advance float32
	line    float32 // distance between lines
	top     float32 // blank rows above a capital
	cap     float32 // height of a capital
}

func (cf *cabFonts) get(name string, advance, line float32) cabFont {
	for _, f := range cf.fonts {
		if f.Id.Name == name {
			scale := float32(f.Size) / float32(max(f.Id.Size, 1))
			g := f.LookupGlyph('H')
			if strings.HasPrefix(name, "asdex") {
				// Its characters have room around them for the soft edges.
				size, _ := strconv.Atoi(strings.TrimPrefix(name, "asdex"))
				k := float32(f.Size) / float32(asdexFontSizes[size-1].height)
				return cabFont{f: f, advance: g.AdvanceX, line: line * k, cap: float32(f.Size)}
			}
			adv := g.AdvanceX
			if advance > 0 {
				adv = advance * scale
			}
			return cabFont{f: f, advance: adv, line: line * scale, top: g.Y0, cap: g.Y1 - g.Y0}
		}
	}
	return cabFont{}
}

func (cf cabFont) width(s string) float32 { return float32(len(s)) * cf.advance }

// draw draws a line of text with the top of its capitals at y.
func (cf cabFont) draw(dl *imgui.DrawList, x, y float32, s string, col uint32) {
	if cf.f == nil {
		return
	}
	tex := *imgui.NewTextureRefTextureID(imgui.TextureID(cf.f.TexId))
	x, y = float32(int(x+0.5)), float32(int(y+0.5))-cf.top
	for _, ch := range s {
		if g := cf.f.LookupGlyph(ch); g.Visible {
			dl.AddImageV(tex, imgui.Vec2{X: x + g.X0, Y: y + g.Y0}, imgui.Vec2{X: x + g.X1, Y: y + g.Y1},
				imgui.Vec2{X: g.U0, Y: g.V0}, imgui.Vec2{X: g.U1, Y: g.V1}, col)
		}
		x += cf.advance
	}
}

///////////////////////////////////////////////////////////////////////////
// Symbols

// The outlines are for an aircraft of length 1 with its nose up, the middle
// at the origin; right half only, from the nose to the tail.
var (
	asdexHalf = [][2]float32{{0, 0.5}, {0.05, 0.47}, {0.08, 0.38}, {0.088, 0.05}, {0.5, -0.15}, {0.5, -0.27}, {0.088, -0.17},
		{0.075, -0.35}, {0.23, -0.4}, {0.23, -0.5}, {0, -0.5}}
	jetHalf = [][2]float32{{0, 0.5}, {0.035, 0.46}, {0.052, 0.38}, {0.052, 0.14}, {0.46, -0.13}, {0.46, -0.19}, {0.052, -0.08},
		{0.045, -0.33}, {0.17, -0.43}, {0.17, -0.48}, {0, -0.45}}
	rearHalf = [][2]float32{{0, 0.5}, {0.03, 0.45}, {0.042, 0.36}, {0.042, 0.08}, {0.4, -0.15}, {0.4, -0.21}, {0.05, -0.13},
		{0.05, -0.2}, {0.1, -0.2}, {0.1, -0.34}, {0.04, -0.35}, {0.03, -0.4}, {0.15, -0.46}, {0.15, -0.5}, {0, -0.48}}
	bizjetHalf = [][2]float32{{0, 0.5}, {0.03, 0.44}, {0.045, 0.34}, {0.045, 0.06}, {0.42, -0.14}, {0.42, -0.2}, {0.05, -0.12},
		{0.085, -0.17}, {0.085, -0.3}, {0.035, -0.32}, {0.16, -0.46}, {0.16, -0.5}, {0, -0.46}}
	propHalf = [][2]float32{{0, 0.5}, {0.05, 0.46}, {0.06, 0.24}, {0.62, 0.21}, {0.62, 0.06}, {0.055, 0.04}, {0.035, -0.32},
		{0.2, -0.35}, {0.2, -0.47}, {0, -0.47}}
	turbopropHalf = [][2]float32{{0, 0.5}, {0.04, 0.44}, {0.05, 0.16}, {0.15, 0.15}, {0.15, 0.27}, {0.2, 0.27}, {0.2, 0.14}, {0.55, 0.1},
		{0.55, 0.0}, {0.05, 0.0}, {0.04, -0.34}, {0.19, -0.38}, {0.19, -0.47}, {0, -0.47}}
	heliHalf = [][2]float32{{0, 0.34}, {0.07, 0.29}, {0.1, 0.12}, {0.09, -0.06}, {0.025, -0.14}, {0.02, -0.4}, {0.09, -0.42}, {0.09, -0.48}, {0, -0.48}}
)

type cabSymbol struct {
	tris  [][3][2]float32
	rotor bool
	tex   uint32
}

// add adds an outline, the right half of a shape that is the same on both
// sides.
func (s *cabSymbol) add(half [][2]float32) {
	ring := make([][2]float32, 0, 2*len(half))
	ring = append(ring, half...)
	for i := len(half) - 2; i > 0; i-- {
		ring = append(ring, [2]float32{-half[i][0], half[i][1]})
	}
	s.addRing(ring)
}

func (s *cabSymbol) addRing(ring [][2]float32) {
	var vs []earcut.Vertex
	for _, p := range ring {
		vs = append(vs, earcut.Vertex{P: [2]float64{float64(p[0]), float64(p[1])}})
	}
	for _, t := range earcut.Triangulate(earcut.Polygon{Rings: [][]earcut.Vertex{vs}}) {
		var tr [3][2]float32
		for i := range 3 {
			tr[i] = [2]float32{float32(t.Vertices[i].P[0]), float32(t.Vertices[i].P[1])}
		}
		s.tris = append(s.tris, tr)
	}
}

// engines adds a pair of engines at x from the middle, their front at y.
func (s *cabSymbol) engines(x, y, w, l float32) {
	for _, k := range []float32{1, -1} {
		c := x * k
		s.addRing([][2]float32{{c - w*0.35, y}, {c + w*0.35, y}, {c + w/2, y - l*0.25}, {c + w/2, y - l}, {c - w/2, y - l}, {c - w/2, y - l*0.25}})
	}
}

var cabSymbols = func() (s struct{ asdex, jet, jetEngines, quad, tri, rear, bizjet, prop, twin, turboprop, heli cabSymbol }) {
	s.asdex.add(asdexHalf)
	s.jet.add(jetHalf)
	s.jetEngines.add(jetHalf)
	s.jetEngines.engines(0.16, 0.13, 0.062, 0.13)
	s.quad.add(jetHalf)
	s.quad.engines(0.16, 0.13, 0.055, 0.12)
	s.quad.engines(0.29, 0.03, 0.05, 0.11)
	s.tri.add(jetHalf)
	s.tri.engines(0.16, 0.13, 0.062, 0.13)
	s.tri.addRing([][2]float32{{-0.03, -0.36}, {0.03, -0.36}, {0.03, -0.52}, {-0.03, -0.52}})
	s.rear.add(rearHalf)
	s.bizjet.add(bizjetHalf)
	s.prop.add(propHalf)
	s.twin.add(propHalf)
	s.twin.engines(0.2, 0.33, 0.07, 0.2)
	s.turboprop.add(turbopropHalf)
	s.heli.add(heliHalf)
	s.heli.rotor = true
	return s
}()

// cabSymbolFor is the symbol and the length in feet of a type.
func cabSymbolFor(t sim.CabTarget) (*cabSymbol, float32) {
	typ := t.Type
	has := func(prefixes ...string) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(typ, p) })
	}
	length := max(2*t.Half, 30)
	switch {
	case has("B74", "A34", "A38", "C17", "A124", "C5M", "K35", "B52"):
		return &cabSymbols.quad, length
	case has("MD11", "DC10", "B72"):
		return &cabSymbols.tri, length
	case has("CRJ", "E13", "E14", "E45", "MD8", "MD9", "B71", "DC9"):
		return &cabSymbols.rear, length
	}
	switch perf := db.DB.AircraftPerformance[typ]; perf.Engine.AircraftType {
	case "H":
		return &cabSymbols.heli, max(length, 42)
	case "T":
		if perf.Engine.Number < 2 {
			return &cabSymbols.prop, length
		}
		return &cabSymbols.turboprop, length
	case "P":
		if perf.Engine.Number > 1 {
			return &cabSymbols.twin, length
		}
		return &cabSymbols.prop, length
	default:
		if t.CWT != "" && t.CWT[0] >= 'H' {
			return &cabSymbols.bizjet, length
		}
	}
	return &cabSymbols.jetEngines, length
}

// cabSymbolReach is how much of the symbol's plane is on its texture, from
// the middle.
const cabSymbolReach = 0.68

// texture draws the symbol in white, with smooth edges, at all sizes.
func (s *cabSymbol) texture(r renderer.Renderer) uint32 {
	const n, sub = 256, 3
	inside := func(p [2]float32) bool {
		if s.rotor {
			for _, k := range []float32{-0.7, 0.7} {
				// The blades
				d := (p[0]*k - (p[1] - 0.08)) / float32(gomath.Hypot(float64(k), 1))
				if gomath.Abs(float64(d)) < 0.018 && gomath.Hypot(float64(p[0]), float64(p[1]-0.08)) < 0.5 {
					return true
				}
			}
		}
		for _, t := range s.tris {
			side := func(a, b [2]float32) bool { return (b[0]-a[0])*(p[1]-a[1])-(b[1]-a[1])*(p[0]-a[0]) >= 0 }
			if a, b, c := side(t[0], t[1]), side(t[1], t[2]), side(t[2], t[0]); a == b && b == c {
				return true
			}
		}
		return false
	}
	alpha := make([]float32, n*n)
	for y := range n {
		for x := range n {
			in := 0
			for i := range sub * sub {
				fx := (float32(x) + (float32(i%sub)+0.5)/sub) / n
				fy := (float32(y) + (float32(i/sub)+0.5)/sub) / n
				if inside([2]float32{(2*fx - 1) * cabSymbolReach, (1 - 2*fy) * cabSymbolReach}) {
					in++
				}
			}
			alpha[y*n+x] = float32(in) / (sub * sub)
		}
	}
	var pyramid []image.Image
	for w := n; ; w /= 2 {
		im := image.NewRGBA(image.Rect(0, 0, w, w))
		for i, a := range alpha {
			im.Pix[4*i], im.Pix[4*i+1], im.Pix[4*i+2] = 255, 255, 255
			// The small ones a little fuller, or they fade away.
			im.Pix[4*i+3] = uint8(255 * min(a*util.Select(w <= 64, float32(1.8), 1.2), 1))
		}
		pyramid = append(pyramid, im)
		if w == 1 {
			break
		}
		half := make([]float32, w/2*w/2)
		for i := range half {
			x, y := 2*(i%(w/2)), 2*(i/(w/2))
			half[i] = (alpha[y*w+x] + alpha[y*w+x+1] + alpha[(y+1)*w+x] + alpha[(y+1)*w+x+1]) / 4
		}
		alpha = half
	}
	return r.CreateTextureFromImages(pyramid, false)
}

// draw draws the symbol at a size in pixels, its nose hdg degrees clockwise
// from up.
// drawCrisp draws a symbol that is small on the screen with hard edges, as
// CRC's ASDE-X does.
func (s *cabSymbol) drawCrisp(dl *imgui.DrawList, at imgui.Vec2, size, hdg float32, col uint32) {
	if size >= asdexCrispSize {
		s.draw(dl, at, size, hdg, col)
		return
	}
	sn, cs := gomath.Sincos(float64(hdg) * gomath.Pi / 180)
	pt := func(p [2]float32) imgui.Vec2 {
		x, y := p[0]*size, p[1]*size
		return imgui.Vec2{X: at.X + x*float32(cs) + y*float32(sn), Y: at.Y - (-x*float32(sn) + y*float32(cs))}
	}
	flags := dl.Flags()
	dl.SetFlags(flags &^ imgui.DrawListFlags(imgui.DrawListFlagsAntiAliasedFill))
	for _, t := range s.tris {
		dl.AddTriangleFilled(pt(t[0]), pt(t[1]), pt(t[2]), col)
	}
	dl.SetFlags(flags)
}

func (s *cabSymbol) draw(dl *imgui.DrawList, at imgui.Vec2, size, hdg float32, col uint32) {
	if s.tex == 0 {
		return
	}
	sn, cs := gomath.Sincos(float64(hdg) * gomath.Pi / 180)
	pt := func(x, y float32) imgui.Vec2 {
		x, y = x*size*cabSymbolReach, y*size*cabSymbolReach
		return imgui.Vec2{X: at.X + x*float32(cs) + y*float32(sn), Y: at.Y - (-x*float32(sn) + y*float32(cs))}
	}
	dl.AddImageQuadV(*imgui.NewTextureRefTextureID(imgui.TextureID(s.tex)), pt(-1, 1), pt(1, 1), pt(1, -1), pt(-1, -1),
		imgui.Vec2{}, imgui.Vec2{X: 1}, imgui.Vec2{X: 1, Y: 1}, imgui.Vec2{Y: 1}, col)
}

///////////////////////////////////////////////////////////////////////////
// Targets

// cabTargets keeps the last two updates from the sim, to show the aircraft
// in between.
type cabTargets struct {
	cur, prev map[av.ADSBCallsign]sim.CabTarget
	state     *sim.CabState
	simTime   sim.Time
	arrived   time.Time
	interval  time.Duration
	history   map[av.ADSBCallsign][]sim.FeetPt // newest last
}

func (t *cabTargets) update(c *client.ControlClient) {
	st := c.State.KeyUpCab
	if st == nil || c.State.SimTime == t.simTime {
		t.state = st
		return
	}
	now := time.Now()
	back := c.State.SimTime.Before(t.simTime) || c.State.SimTime.Sub(t.simTime) > 8*time.Second
	t.prev = t.cur
	if back {
		t.prev, t.history = nil, nil
	}
	if d := now.Sub(t.arrived); !t.arrived.IsZero() && d < 3*time.Second {
		t.interval = (t.interval*3 + d) / 4
	} else {
		t.interval = time.Second
	}
	t.arrived, t.simTime, t.state = now, c.State.SimTime, st
	t.cur = make(map[av.ADSBCallsign]sim.CabTarget)
	if t.history == nil {
		t.history = make(map[av.ADSBCallsign][]sim.FeetPt)
	}
	for _, tg := range st.Targets {
		t.cur[tg.Callsign] = tg
		h := t.history[tg.Callsign]
		if len(h) == 0 || feetDist(h[len(h)-1], tg.P) > 1 {
			if h = append(h, tg.P); len(h) > 8 {
				h = h[1:]
			}
			t.history[tg.Callsign] = h
		}
	}
	for cs := range t.history {
		if _, ok := t.cur[cs]; !ok {
			delete(t.history, cs)
		}
	}
}

// smooth is where a target is now, between the two updates.
func (t *cabTargets) smooth(tg sim.CabTarget, paused bool) sim.CabTarget {
	p, ok := t.prev[tg.Callsign]
	if !ok || feetDist(p.P, tg.P) > 3000 {
		return tg
	}
	f := float32(1)
	if t.interval > 0 {
		f = min(float32(time.Since(t.arrived))/float32(t.interval), 1)
	}
	tg.P = sim.FeetPt{p.P[0] + (tg.P[0]-p.P[0])*f, p.P[1] + (tg.P[1]-p.P[1])*f}
	d := float32(gomath.Mod(float64(tg.Hdg-p.Hdg)+540, 360)) - 180
	tg.Hdg = p.Hdg + d*f
	return tg
}

// cabHeavy reports whether the ASDE-X shows the type as a heavy: CWT A to
// E, and the 757 (Sam, 31-12: B752 and B753 are orange).
func cabHeavy(t sim.CabTarget) bool {
	if t.Type == "B752" || t.Type == "B753" {
		return true
	}
	return t.CWT != "" && t.CWT[0] >= 'A' && t.CWT[0] <= 'E'
}

// cabDeleteCommand is what the surface displays show after the Delete key:
// the aircraft clicked next goes, as on STARS (Sam, 1-1).
const cabDeleteCommand = "DELETE"

// cabDeletePressed reports whether Delete was pressed, as long as it is not
// the key to talk with.
func cabDeletePressed() bool {
	return imgui.IsKeyPressedBoolV(imgui.KeyDelete, false) && !slices.Contains(platform.KeyUpPTTKeys, imgui.KeyDelete)
}

// cabDelete takes an aircraft out of the sim.
func cabDelete(c *client.ControlClient, callsign av.ADSBCallsign) {
	c.RunAircraftCommands(client.AircraftCommandRequest{Callsign: callsign, Commands: "X"}, func(error, string) {})
}
