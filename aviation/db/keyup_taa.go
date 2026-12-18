// aviation/db/keyup_taa.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package db

import (
	av "github.com/mmp/vice/aviation"
)

// keyUpMarkTAANoPT marks the hold in lieu of a procedure turn of an RNAV
// approach as one that an aircraft coming to the fix from within 90
// degrees of the final course does not fly. Such approaches have a
// terminal arrival area (TAA) whose straight-in area is charted NoPT (AIM
// 5-4-5); the CIFP does not give the TAA, so this is the common case taken
// for all of them. Also at the center fix of a T, which the side initial
// approach fixes feed (Sam, 18-12: aircraft sent direct to it from the
// straight-in side flew the hold at M54, 3M7 and KJWN, where markTBarNoPT
// did not find the T).
func keyUpMarkTAANoPT(kind av.ApproachType, transitions map[string]av.WaypointArray) {
	if kind != av.RNAVApproach {
		return
	}
	for _, w := range transitions {
		for i := range w {
			if pt := w[i].ProcedureTurn(); pt != nil && !pt.Entry180NoPT {
				w[i].InitExtra().ProcedureTurn.Entry180NoPT = true
			}
		}
	}
}
