// stars/keyup_lists.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stars

import (
	"fmt"

	"github.com/AllenDang/cimgui-go/imgui"
)

// The STARS lists the user can leave off the scope, one by one (Sam,
// 14-12: some he does not use, and moved them into a corner). A hidden
// list is not drawn at all; STARS commands that show or move it still
// work, and it is back when it is ticked again. Kept with the scope's
// other settings, so for every session.
var keyUpLists = []struct{ key, label string }{
	{"ssa", "System status area (time, altimeters, status)"},
	{"tab", "Flight plan list (TAB)"},
	{"vfr", "VFR list"},
	{"alert", "LA/CA/MCI list"},
	{"coast", "Coast/suspend list"},
	{"signon", "Sign-on list"},
	{"tower", "Tower lists"},
	{"coordination", "Coordination (release) lists"},
	{"maps", "Maps list"},
	{"restriction", "Restriction areas list"},
	{"crda", "CRDA status list"},
	{"mci", "MCI suppression list"},
}

// keyUpDrawListsUI draws the choice of lists in Settings > Scope: a drop
// down with a tick box for each.
func (sp *Scope) keyUpDrawListsUI() {
	n := 0
	for _, l := range keyUpLists {
		if !sp.KeyUpHiddenLists[l.key] {
			n++
		}
	}
	preview := "All shown"
	if n < len(keyUpLists) {
		preview = fmt.Sprintf("%d of %d shown", n, len(keyUpLists))
	}
	if imgui.BeginComboV("Lists on the scope", preview, imgui.ComboFlagsHeightLarge) {
		for _, l := range keyUpLists {
			on := !sp.KeyUpHiddenLists[l.key]
			if imgui.Checkbox(l.label+"##keyuplist"+l.key, &on) {
				if sp.KeyUpHiddenLists == nil {
					sp.KeyUpHiddenLists = make(map[string]bool)
				}
				if on {
					delete(sp.KeyUpHiddenLists, l.key)
				} else {
					sp.KeyUpHiddenLists[l.key] = true
				}
			}
		}
		imgui.EndCombo()
	}
}
