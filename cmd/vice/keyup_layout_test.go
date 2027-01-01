// cmd/vice/keyup_layout_test.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

import (
	"math/rand"
	"slices"
	"testing"
)

func presetBoxes(i int) []boxRect { return slices.Clone(screenPresets[i].boxes) }

func checkLayout(t *testing.T, what string, rects []boxRect) {
	t.Helper()
	for i, r := range rects {
		if r[0] < -0.001 || r[1] < -0.001 || r[2] > 1.001 || r[3] > 1.001 || r.w() <= 0 || r.h() <= 0 {
			t.Fatalf("%s: box %d is off the screen: %v", what, i, r)
		}
		for j, o := range rects[:i] {
			if r.overlaps(o) {
				t.Fatalf("%s: boxes %d and %d overlap: %v %v", what, i, j, r, o)
			}
		}
	}
}

func TestPresets(t *testing.T) {
	for i := range screenPresets {
		r := presetBoxes(i)
		checkLayout(t, screenPresets[i].name, r)
		var area float32
		for _, b := range r {
			area += b.w() * b.h()
		}
		if area < 0.999 || presetOf(r) != i {
			t.Errorf("%s: area %f, preset %d", screenPresets[i].name, area, presetOf(r))
		}
	}
	r := presetBoxes(presetTwo)
	r[0][2] = 0.4
	if presetOf(r) != -1 {
		t.Error("still a preset after a change")
	}
}

func TestEdgeBetweenBoxes(t *testing.T) {
	least := [2]float32{0.1, 0.1}
	r := presetBoxes(presetThree)
	e, ok := edgeAt(r, 0.641, 0.2, 0.01, 0.01, false)
	if !ok || e.axis != 0 || len(e.before) != 1 || len(e.after) != 2 {
		t.Fatalf("the line between the large one and both small ones: %+v %v", e, ok)
	}
	e.limit(r, least)
	e.move(r, 0.7, 0)
	checkLayout(t, "after dragging", r)
	if r[0][2] != 0.7 || r[1][0] != 0.7 || r[2][0] != 0.7 {
		t.Errorf("a gap: %v", r)
	}
	e.move(r, 0.99, 0)
	if r[1].w() < 0.099 {
		t.Errorf("too small: %v", r)
	}
	// The line between the small ones leaves the large one alone.
	e, ok = edgeAt(r, 0.95, 0.5, 0.01, 0.01, false)
	if !ok || e.axis != 1 || slices.Contains(append(e.before, e.after...), 0) {
		t.Errorf("the line between the small ones: %+v %v", e, ok)
	}
	// The sides of the screen only where asked for.
	if _, ok := edgeAt(r, 0.001, 0.5, 0.01, 0.01, false); ok {
		t.Error("the side of the screen can be dragged")
	}
	if _, ok := edgeAt(r, 0.001, 0.5, 0.01, 0.01, true); !ok {
		t.Error("the side of the screen can't be dragged")
	}
}

func TestPlaceBox(t *testing.T) {
	tol, least := [2]float32{0.02, 0.02}, [2]float32{0.1, 0.1}
	others := []boxRect{{0, 0, 0.5, 1}}
	r, ok := placeBox(others, boxRect{0.45, 0.01, 0.85, 0.5}, tol, least)
	if !ok || r.overlaps(others[0]) || r[0] != 0.5 || r[1] != 0 {
		t.Errorf("not next to the other one: %v %v", r, ok)
	}
	if _, ok := placeBox([]boxRect{fullBox}, boxRect{0.2, 0.2, 0.6, 0.6}, tol, least); ok {
		t.Error("room on a full screen")
	}
}

func TestEmptyRoom(t *testing.T) {
	least := [2]float32{0.1, 0.1}
	if r, ok := emptyRoom([]boxRect{{0, 0, 0.5, 1}, {0.5, 0, 1, 0.3}}, 0.7, 0.6, least); !ok || r != (boxRect{0.5, 0.3, 1, 1}) {
		t.Errorf("the corner that is free: %v %v", r, ok)
	}
	if r, ok := emptyRoom([]boxRect{fullBox}, 0.5, 0.5, least); ok {
		t.Errorf("room on a full screen: %v", r)
	}
}

func TestCloseGap(t *testing.T) {
	r := presetBoxes(presetThree)
	gap, left := r[1], []boxRect{r[0], r[2]}
	if closeGap(left, gap); left[1] != (boxRect{0.64, 0, 1, 1}) || left[0] != r[0] {
		t.Errorf("the other small one: %v", left)
	}
	gap, left = r[0], []boxRect{r[1], r[2]}
	if closeGap(left, gap); left[0][0] != 0 || left[1][0] != 0 {
		t.Errorf("both small ones: %v", left)
	}
}

// TestDragAnything drags edges and places boxes at random: they never
// overlap, and never leave the screen.
func TestDragAnything(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	least := [2]float32{0.08, 0.1}
	for n := range 400 {
		r := presetBoxes(n % len(screenPresets))
		for range 60 {
			switch x, y := rnd.Float32(), rnd.Float32(); rnd.Intn(7) {
			case 0:
				if len(r) < 7 {
					r = append(r, splitLargest(r, 1.6))
				}
			case 4:
				if len(r) > 1 {
					i := rnd.Intn(len(r))
					gap := r[i]
					r = slices.Delete(r, i, i+1)
					closeGap(r, gap)
				}
			case 1:
				i := rnd.Intn(len(r))
				others := append(slices.Clone(r[:i]), r[i+1:]...)
				if b, ok := placeBox(others, boxRect{x, y, x + r[i].w(), y + r[i].h()}, [2]float32{0.01, 0.01}, least); ok {
					r[i] = b
				}
			default:
				if e, ok := edgeAt(r, x, y, 0.05, 0.05, true); ok {
					e.limit(r, least)
					for range 4 {
						e.move(r, rnd.Float32()*1.2-0.1, 0.01)
					}
				}
			}
			checkLayout(t, "random", r)
		}
	}
}
