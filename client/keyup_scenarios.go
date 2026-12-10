// client/keyup_scenarios.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package client

import "github.com/mmp/vice/scenario"

// KeyUp is made for Nashville TRACON (BNA) only so far; vice's other
// facilities are not adapted and are hidden from the scenario selection
// unless KeyUpShowUnsupported is set (Settings: "Show unsupported
// scenarios"). Memphis (MEM) and ZME center come later.
var keyUpSupportedFacilities = map[string]bool{"BNA": true}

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
		if keyUpSupportedFacilities[facility] {
			kept[facility] = groups
		}
	}
	if len(kept) == 0 {
		return all
	}
	return kept
}
