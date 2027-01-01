// sim/keyup_multi_test.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

import (
	"slices"
	"testing"
)

func TestKeyUpConsolidationOrder(t *testing.T) {
	pc := PositionConsolidation{
		"1E": {"1W", "1V", "1F", "1N", "2T"}, "1W": {"1A"}, "1F": {"1M"},
		"2T": {"1T", "2G"}, "1T": {"3T"}, "2G": {"1G"}, "1G": {"3G"},
	}
	order := pc.Order()
	if want := []TCP{"1E", "1W", "1A", "1V", "1F", "1M", "1N", "2T", "1T", "3T", "2G", "1G", "3G"}; !slices.Equal(order, want) {
		t.Errorf("order %v, want %v", order, want)
	}
	// One gets what is under a position, and never what is over it.
	for pos, want := range map[TCP][]TCP{"1W": {"1A"}, "2T": {"1G", "1T", "2G", "3G", "3T"}, "3G": nil} {
		got := slices.DeleteFunc(slices.Clone(pc.Under(pos)), func(p TCP) bool { return p == pos })
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("under %s: %v, want %v", pos, got, want)
		}
	}
}
