// cmd/vice/keyup_layout.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: how the displays are laid out. A screen is divided in boxes, which
// never overlap; what is not in a box is black. This is the arithmetic of
// it: the presets, which boxes an edge is between, and how far it can go.

import "slices"

// boxRect is the left, top, right and bottom of a box, as parts of the
// screen from 0 to 1.
type boxRect [4]float32

func (r boxRect) w() float32 { return r[2] - r[0] }
func (r boxRect) h() float32 { return r[3] - r[1] }

var fullBox = boxRect{0, 0, 1, 1}

// Two edges closer than this are the same one.
const layoutEps = 0.002

func (r boxRect) full() bool {
	return r[0] < layoutEps && r[1] < layoutEps && r[2] > 1-layoutEps && r[3] > 1-layoutEps
}

func (r boxRect) contains(x, y float32) bool { return x >= r[0] && x < r[2] && y >= r[1] && y < r[3] }

func (r boxRect) overlaps(o boxRect) bool { return r.beside(o, 0) && r.beside(o, 1) }

// beside reports whether two boxes share a part of an axis: 0 for
// horizontally, 1 for vertically.
func (r boxRect) beside(o boxRect, axis int) bool {
	return min(r[axis+2], o[axis+2])-max(r[axis], o[axis]) > layoutEps
}

// screenPresets are the layouts to start from.
var screenPresets = []struct {
	name  string
	boxes []boxRect
}{
	{"One display", []boxRect{fullBox}},
	{"Side by side", []boxRect{{0, 0, 0.5, 1}, {0.5, 0, 1, 1}}},
	{"One large, two small", []boxRect{{0, 0, 0.64, 1}, {0.64, 0, 1, 0.5}, {0.64, 0.5, 1, 1}}},
	{"Four", []boxRect{{0, 0, 0.5, 0.5}, {0.5, 0, 1, 0.5}, {0, 0.5, 0.5, 1}, {0.5, 0.5, 1, 1}}},
}

const (
	presetOne = iota
	presetTwo
	presetThree
	presetFour
)

// presetOf returns which preset a screen has, or -1.
func presetOf(rects []boxRect) int {
	return slices.IndexFunc(screenPresets, func(p struct {
		name  string
		boxes []boxRect
	}) bool {
		if len(p.boxes) != len(rects) {
			return false
		}
		for _, b := range p.boxes {
			if !slices.ContainsFunc(rects, func(r boxRect) bool {
				for i := range r {
					if r[i]-b[i] > 0.01 || b[i]-r[i] > 0.01 {
						return false
					}
				}
				return true
			}) {
				return false
			}
		}
		return true
	})
}

// layoutEdge is a line that can be dragged: the boxes that end at it and
// the ones that begin there, which change together, so that no gap comes
// between them.
type layoutEdge struct {
	axis    int // 0 for a vertical line, which moves horizontally
	at      float32
	before  []int
	after   []int
	lo, hi  float32 // how far it can go
	visible [2]float32
}

// edgeAt finds the edge at a point, within a tolerance for each axis. The
// edges along the sides of the screen only count with outer.
func edgeAt(rects []boxRect, x, y, tolX, tolY float32, outer bool) (layoutEdge, bool) {
	best := float32(2)
	var e layoutEdge
	p, tol := [2]float32{x, y}, [2]float32{tolX, tolY}
	first, firstAfter := -1, false
	for i, r := range rects {
		for axis := range 2 {
			other := 1 - axis
			if p[other] < r[other] || p[other] > r[other+2] {
				continue
			}
			for _, side := range []int{axis, axis + 2} {
				at := r[side]
				if !outer && (at < layoutEps || at > 1-layoutEps) {
					continue
				}
				d := p[axis] - at
				if d < 0 {
					d = -d
				}
				if d <= tol[axis] && d/tol[axis] < best {
					best = d / tol[axis]
					e.axis, e.at = axis, at
					first, firstAfter = i, side == axis
				}
			}
		}
	}
	if first < 0 {
		return e, false
	}
	if firstAfter {
		e.after = []int{first}
	} else {
		e.before = []int{first}
	}
	// Every box on the other side of the line that is beside one of these,
	// and so on.
	near := func(a float32) bool { return a-e.at < layoutEps && e.at-a < layoutEps }
	other := 1 - e.axis
	for again := true; again; {
		again = false
		for i, r := range rects {
			if near(r[e.axis+2]) && !slices.Contains(e.before, i) &&
				slices.ContainsFunc(e.after, func(j int) bool { return r.beside(rects[j], other) }) {
				e.before = append(e.before, i)
				again = true
			}
			if near(r[e.axis]) && !slices.Contains(e.after, i) &&
				slices.ContainsFunc(e.before, func(j int) bool { return r.beside(rects[j], other) }) {
				e.after = append(e.after, i)
				again = true
			}
		}
	}
	e.visible = [2]float32{1, 0}
	for _, i := range append(slices.Clone(e.before), e.after...) {
		e.visible[0] = min(e.visible[0], rects[i][other])
		e.visible[1] = max(e.visible[1], rects[i][other+2])
	}
	return e, true
}

// limit works out how far the edge can go: no box gets smaller than the
// least size, and none goes over another.
func (e *layoutEdge) limit(rects []boxRect, least [2]float32) {
	e.lo, e.hi = 0, 1
	other := 1 - e.axis
	for _, i := range e.before {
		r := rects[i]
		e.lo = max(e.lo, r[e.axis]+min(least[e.axis], r[e.axis+2]-r[e.axis]))
		for j, o := range rects {
			if j != i && !slices.Contains(e.after, j) && !slices.Contains(e.before, j) && r.beside(o, other) && o[e.axis] >= e.at-layoutEps {
				e.hi = min(e.hi, o[e.axis])
			}
		}
	}
	for _, i := range e.after {
		r := rects[i]
		e.hi = min(e.hi, r[e.axis+2]-min(least[e.axis], r[e.axis+2]-r[e.axis]))
		for j, o := range rects {
			if j != i && !slices.Contains(e.after, j) && !slices.Contains(e.before, j) && r.beside(o, other) && o[e.axis+2] <= e.at+layoutEps {
				e.lo = max(e.lo, o[e.axis+2])
			}
		}
	}
}

// move puts the edge somewhere else, as far as it can go, at the edge of
// another box if that is near.
func (e *layoutEdge) move(rects []boxRect, to, tol float32) {
	var others []float32
	for i, r := range rects {
		if !slices.Contains(e.before, i) {
			others = append(others, r[e.axis+2])
		}
		if !slices.Contains(e.after, i) {
			others = append(others, r[e.axis])
		}
	}
	to = min(max(snapTo(to, append(others, 0, 0.5, 1), tol), e.lo), e.hi)
	for _, i := range e.before {
		rects[i][e.axis+2] = to
	}
	for _, i := range e.after {
		rects[i][e.axis] = to
	}
	e.at = to
}

// snapTo returns the nearest of the values within the tolerance, or else
// what it was given.
func snapTo(v float32, to []float32, tol float32) float32 {
	out := v
	for _, t := range to {
		if d := max(t-v, v-t); d < tol {
			tol, out = d, t
		}
	}
	return out
}

// placeBox finds where a box goes that is dragged to an empty part of a
// screen: against the edges that are near, and smaller if it does not fit
// otherwise. It returns false if there is no room.
func placeBox(others []boxRect, r boxRect, tol, least [2]float32) (boxRect, bool) {
	w, h := min(r.w(), 1), min(r.h(), 1)
	size := [2]float32{w, h}
	for axis := range 2 {
		at := []float32{0, 1}
		for _, o := range others {
			at = append(at, o[axis], o[axis+2])
		}
		lo := r[axis]
		if s := snapTo(lo, at, tol[axis]); s != lo {
			lo = s
		} else {
			lo = snapTo(lo+size[axis], at, tol[axis]) - size[axis]
		}
		lo = min(max(lo, 0), 1-size[axis])
		r[axis], r[axis+2] = lo, lo+size[axis]
	}
	// Cut off what is over another box, where that leaves the most.
	for _, o := range others {
		if !r.overlaps(o) {
			continue
		}
		best, area := boxRect{}, float32(0)
		for _, cut := range []boxRect{{r[0], r[1], o[0], r[3]}, {o[2], r[1], r[2], r[3]}, {r[0], r[1], r[2], o[1]}, {r[0], o[3], r[2], r[3]}} {
			if cut.w() >= least[0] && cut.h() >= least[1] && cut.w()*cut.h() > area {
				best, area = cut, cut.w()*cut.h()
			}
		}
		if area == 0 {
			return r, false
		}
		r = best
	}
	return r, true
}

// emptyRoom returns the largest part of the screen without boxes that has a
// point in it, for a box that is added there.
func emptyRoom(rects []boxRect, x, y float32, least [2]float32) (boxRect, bool) {
	xs, ys := []float32{0, 1}, []float32{0, 1}
	for _, r := range rects {
		xs, ys = append(xs, r[0], r[2]), append(ys, r[1], r[3])
	}
	best, area := boxRect{}, float32(0)
	for _, l := range xs {
		for _, t := range ys {
			for _, r := range xs {
				for _, b := range ys {
					c := boxRect{l, t, r, b}
					if c.w() < least[0] || c.h() < least[1] || c.w()*c.h() <= area || !c.contains(x, y) ||
						slices.ContainsFunc(rects, func(o boxRect) bool { return c.overlaps(o) }) {
						continue
					}
					best, area = c, c.w()*c.h()
				}
			}
		}
	}
	return best, area > 0
}

// splitLargest makes room by halving the largest box.
func splitLargest(rects []boxRect, aspect float32) boxRect {
	if len(rects) == 0 {
		return fullBox
	}
	i := 0
	for j, r := range rects {
		if r.w()*r.h() > rects[i].w()*rects[i].h()+layoutEps {
			i = j
		}
	}
	r := rects[i]
	out := r
	if r.w()*aspect >= r.h() {
		mid := (r[0] + r[2]) / 2
		rects[i][2], out[0] = mid, mid
	} else {
		mid := (r[1] + r[3]) / 2
		rects[i][3], out[1] = mid, mid
	}
	return out
}

// closeGap has the boxes next to a place that came free grow over it, if
// they fill the whole of a side of it.
func closeGap(rects []boxRect, gap boxRect) {
	for _, axis := range []int{1, 0} {
		other := 1 - axis
		for _, side := range []int{axis, axis + 2} {
			var next []int
			length := float32(0)
			for i, r := range rects {
				far := r[(side+2)%4]
				if d := far - gap[side]; d < layoutEps && d > -layoutEps && r[other] > gap[other]-layoutEps && r[other+2] < gap[other+2]+layoutEps {
					next = append(next, i)
					length += r[other+2] - r[other]
				}
			}
			if len(next) > 0 && length > gap[other+2]-gap[other]-4*layoutEps {
				for _, i := range next {
					rects[i][(side+2)%4] = gap[(side+2)%4]
				}
				return
			}
		}
	}
}
