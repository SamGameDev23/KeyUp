// client/keyup_scenarios.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package client

import (
	"github.com/mmp/vice/scenario"
	"github.com/mmp/vice/sim"
)

// KeyUp is made for Nashville (BNA) and Memphis (M03) TRACON so far
// (sim.KeyUpSupported); vice's other facilities are not adapted and are
// hidden from the scenario selection unless KeyUpShowUnsupported is set
// (Settings: "Show unsupported scenarios"). ZME center comes later.

// KeyUpShowUnsupported shows all of vice's facilities.
var KeyUpShowUnsupported bool

// keyUpFilterCatalogs keeps the supported facilities, unless all are to be
// shown or none of them is there (then everything is, rather than
// nothing).
func keyUpFilterCatalogs(all map[string]map[string]*scenario.Catalog) map[string]map[string]*scenario.Catalog {
	if KeyUpShowUnsupported {
		return all
	}
	kept := make(map[string]map[string]*scenario.Catalog)
	for facility, groups := range all {
		if sim.KeyUpSupported(facility) {
			kept[facility] = groups
		}
	}
	if len(kept) == 0 {
		return all
	}
	return kept
}
