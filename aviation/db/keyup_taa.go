// aviation/db/keyup_taa.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package db

import (
	av "github.com/mmp/vice/aviation"
)

// keyUpMarkTAANoPT marks the hold in lieu of a procedure turn of an RNAV
// approach, at a fix that no other initial approach fix feeds, as one that
// an aircraft coming to the fix from within 90 degrees of the final
// course does not fly. Such approaches have a terminal arrival area (TAA)
// whose straight-in area is charted NoPT (AIM 5-4-5); the CIFP does not
// give the TAA, so this is the common case taken for all of them. A T-bar
// approach's center fix is marked the same way by markTBarNoPT.
func keyUpMarkTAANoPT(kind av.ApproachType, transitions map[string]av.WaypointArray) {
	if kind != av.RNAVApproach {
		return
	}
	for t, w := range transitions {
		for i := range w {
			pt := w[i].ProcedureTurn()
			if pt == nil || pt.Entry180NoPT {
				continue
			}
			fed := false
			for t2, w2 := range transitions {
				if t2 != "" && t2 != t && t2 != w[i].Fix && len(w2) > 0 && w2[len(w2)-1].Fix == w[i].Fix {
					fed = true
				}
			}
			if !fed {
				w[i].InitExtra().ProcedureTurn.Entry180NoPT = true
			}
		}
	}
}
