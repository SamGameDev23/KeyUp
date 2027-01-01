// client/keyup_cabpos.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package client

// KeyUp: which part of a sim with a tower cab the controller works: the
// cab, the TRACON above it, or both (Sam, 1-1).

import "github.com/mmp/vice/sim"

// KeyUpWorksCab reports whether the controller has a position in the tower
// cab, and so its displays.
func (ss *SimState) KeyUpWorksCab() bool {
	if ss.KeyUpCab == nil {
		return false
	}
	if !ss.KeyUpCab.Combined {
		return true
	}
	for pos := range ss.KeyUpCab.Cover {
		if ss.UserControlsPosition(sim.ControlPosition(pos)) {
			return true
		}
	}
	return false
}

// KeyUpWorksTRACON reports whether the controller has a position of the
// TRACON.
func (ss *SimState) KeyUpWorksTRACON() bool {
	if ss.KeyUpCab == nil {
		return true
	}
	if !ss.KeyUpCab.Combined {
		return false
	}
	cons := ss.CurrentConsolidation[ss.UserTCW]
	if cons == nil {
		return false
	}
	for _, pos := range cons.OwnedPositions() {
		if _, cab := ss.KeyUpCab.Cover[pos]; !cab {
			return true
		}
	}
	return false
}

// KeyUpTowerScope reports whether the STARS is that of the tower (the TDW)
// and not the TRACON's.
func (ss *SimState) KeyUpTowerScope() bool { return ss.KeyUpWorksCab() && !ss.KeyUpWorksTRACON() }
