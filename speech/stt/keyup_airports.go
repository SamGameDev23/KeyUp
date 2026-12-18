// speech/stt/keyup_airports.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stt

import (
	"maps"
	"slices"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/speech"
)

// KeyUp: the names controllers use for the airports in and around the
// Nashville and Memphis TRACONs, for "cleared to the Lebanon airport" and the like. The
// database gives most of them only a long official name ("City of
// Murfreesboro Airport") or none at all (M54, 1M5, 3M7, M91), so the
// decoder never heard "cleared to" for them (Sam, 10-12).
var keyUpAirportNames = map[string][]string{
	"KBNA": {"nashville", "nashville international"},
	"KMQY": {"smyrna"},
	"KJWN": {"john tune", "john c tune"},
	"KMBT": {"murfreesboro", "murfreesboro municipal"},
	"KXNX": {"music city executive", "music city", "gallatin", "sumner county"},
	"M54":  {"lebanon", "lebanon municipal"},
	"1M5":  {"portland", "portland municipal"},
	"3M7":  {"lafayette", "lafayette municipal"},
	"M91":  {"springfield", "springfield robertson county", "robertson county"},
	"KCKV": {"clarksville", "outlaw field"},
	"KMEM": {"memphis", "memphis international"},
	"KHSV": {"huntsville", "huntsville international"},
	"KCHA": {"chattanooga", "lovell field"},
	"KBWG": {"bowling green"},
	"KEVV": {"evansville"},
	"KTYS": {"knoxville", "mcghee tyson"},
	"KSDF": {"louisville"},
	"KMSL": {"muscle shoals", "northwest alabama"},
	"KTHA": {"tullahoma"},
	"KMRC": {"columbia", "maury county"},
	"KCSV": {"crossville"},
	"KDYR": {"dyersburg"},
	"KMKL": {"jackson", "mckellar sipes"},
	"KSRB": {"upper cumberland", "sparta"},
	// Memphis TRACON (M03) and around it.
	"KOLV": {"olive branch"},
	"KNQA": {"millington", "millington memphis", "millington regional"},
	"KAWM": {"west memphis", "west memphis municipal"},
	"KUTA": {"tunica", "tunica municipal"},
	"KFYE": {"fayette county", "fayette"},
	"2M8":  {"charles baker", "charles w baker", "baker"},
	"M41":  {"holly springs", "holly springs marshall county"},
	"M01":  {"dewitt spain", "general dewitt spain"},
	"M04":  {"covington", "covington municipal"},
	"7M4":  {"osceola", "osceola municipal"},
	"KPMU": {"panola county", "batesville"},
	"KJBR": {"jonesboro"},
	"KTUP": {"tupelo"},
	"KLIT": {"little rock", "clinton national"},
	"KJAN": {"jackson evers", "jackson international"},
	"KBHM": {"birmingham"},
	"KGLH": {"greenville"},
}

// keyUpAirportNameList is keyUpAirportNames as names for the {airport}
// slot, for the airports among the aircraft's fixes (its destination is
// one): any airport at all would let a landmark be taken for one.
func keyUpAirportNameList(ac *Aircraft) []name {
	var names []name
	for _, id := range slices.Sorted(mapKeys(keyUpAirportNames)) {
		if !slices.Contains(slices.Collect(maps.Values(ac.Fixes)), id) {
			continue
		}
		for _, n := range keyUpAirportNames[id] {
			names = append(names, name{spoken: makeVocabWord(n), id: id, prior: 1})
		}
	}
	return names
}

// keyUpAllApproaches adds all of an airport's approaches, and visual
// approaches to all of its runways, to an aircraft's candidates.
func keyUpAllApproaches(ac *Aircraft, state *sim.UserState, icao av.ICAOAirportCode) {
	ap, ok := state.Airports[icao]
	if !ok || ap == nil {
		return
	}
	for code, appr := range ap.Approaches {
		ac.CandidateApproaches[appr.FullName] = code
		fixes := make(map[string]string)
		for _, wps := range appr.Waypoints {
			for _, wp := range wps {
				if av.IsNamedFix(wp.Fix) {
					fixes[speech.GetFixTelephony(wp.Fix)] = wp.Fix
				}
			}
		}
		if len(fixes) > 0 {
			ac.ApproachFixes[code] = fixes
		}
	}
	if db.DB == nil {
		return
	}
	if dbap, ok := db.DB.Airports[icao]; ok {
		for _, rwy := range dbap.Runways {
			base := av.RunwayID(rwy.Id).Base()
			for _, phrase := range visualApproachTelephonyVariants(base) {
				ac.CandidateVisualApproaches[phrase] = base
			}
		}
	}
}
