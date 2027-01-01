// speech/stt/phraseology_tower_test.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stt

import (
	"testing"

	"github.com/mmp/vice/log"
)

// TestKeyUpTowerPhrases has what ground and local say to an aircraft of the
// tower cab, as speech recognition writes it.
func TestKeyUpTowerPhrases(t *testing.T) {
	ac := Aircraft{Callsign: "FDX1234", State: "departure", Altitude: 341, Tower: true,
		TowerRunways: []string{"18L", "36R", "18C", "36C", "18R", "36L", "9", "27"},
		Taxiways: []string{"A", "B", "C", "D", "E", "H", "J", "K", "L", "M", "M1", "M2", "M3", "M4", "M5", "M6", "N", "P", "P1", "P2", "Q", "R", "S",
			"S1", "S5", "T", "V", "Y", "C2"}}
	tr := NewTranscriber(log.New(false, "error", ""))
	for said, want := range map[string]string{
		// Ground.
		"FedEx 1234 heavy, runway 36 center, taxi via Victor, Charlie, Echo, Juliet, Romeo, cross runway 27 at Charlie.": "TW/TAXI/36C/V.C.E.J.R TW/X/27/C",
		"FedEx 1234 runway 36C taxi via V C E J R cross runway 27 at C":                                                  "TW/TAXI/36C/V.C.E.J.R TW/X/27/C",
		"FedEx 1234, push and start onto November approved, face south.":                                                 "TW/PUSH//@S",
		"FedEx 1234 pushback approved.":                                                                                  "TW/PUSH",
		"FedEx 1234, push approved onto Victor, face Charlie.":                                                           "TW/PUSH//C",
		"FedEx 1234, taxi to the ramp via Mike, November.":                                                               "TW/RAMP//M.N",
		"FedEx 1234 hold short of taxiway Charlie.":                                                                      "TW/HST/C",
		"FedEx 1234, hold short of runway 27.":                                                                           "TW/HS/27",
		"FedEx 1234, cross runway 27 at Bravo.":                                                                          "TW/X/27/B",
		"FedEx 1234, runway 36L, taxi via Kilo, Foxtrot.":                                                                "TW/TAXI/36L/K.F",
		"FedEx 1234, runway three six left, taxi via November, Mike.":                                                    "TW/TAXI/36L/N.M",
		"FedEx 1234, give way to the Southwest Boeing 737 on November.":                                                  "",
		"FedEx 1234, runway 36L, taxi via Kilo, Quebec.":                                                                 "TW/TAXI/36L/K.Q",
		// Class B.
		"FedEx 1234, cleared through the Bravo at or below 2,500.":                         "TW/BRAVO/25",
		"FedEx 1234, cleared into the class Bravo, maintain VFR at or below two thousand.": "TW/BRAVO/20",
		"FedEx 1234, cleared into the Bravo.":                                              "CLB",
		"FedEx 1234, Bravo transition approved.":                                           "TW/BRAVO",
		// Local.
		"FedEx 1234, runway 36 left, line up and wait.":                                "TW/LUAW/36L",
		"FedEx 1234, runway 36 left, cleared for takeoff.":                             "TW/TKO/36L",
		"FedEx 1234, fly runway heading, runway 36 center, cleared for takeoff.":       "",
		"FedEx 1234, runway 36 right, cleared to land.":                                "TW/LAND/36R",
		"FedEx 1234, wind 340 at 8, runway 36 right, cleared to land.":                 "TW/LAND/36R",
		"FedEx 1234, go around, fly runway heading, climb and maintain five thousand.": "",
	} {
		// The callsign is decoded elsewhere; here it is the only aircraft.
		got, err := tr.DecodeTranscript(map[string]Aircraft{"FedEx 1234": ac, "FedEx 1234 heavy": ac}, said, "")
		if err != nil {
			t.Errorf("%q: %v", said, err)
			continue
		}
		if want == "" {
			t.Logf("%q => %s", said, got)
		} else if got != "FDX1234 "+want {
			t.Errorf("%q: got %s, want %s", said, got, want)
		}
	}
}

// TestKeyUpTowerPhrasesBNA has the RNAV takeoff clearance and the ramps of
// Nashville, and what ground says to put one aircraft behind another.
func TestKeyUpTowerPhrasesBNA(t *testing.T) {
	ac := Aircraft{Callsign: "SWA2103", State: "departure", Altitude: 599, Tower: true,
		Fixes:        map[string]string{"francis": "FRNCS", "french": "FRNCS", "red": "RRETT"},
		TowerRunways: []string{"2L", "20R", "2C", "20C", "2R", "20L", "13", "31"},
		Taxiways: []string{"A", "B", "B1", "C", "E", "G4", "H", "H1", "J", "K", "L", "N", "R", "S", "S7", "T1", "T2", "T3", "T4", "T5", "T6", "U4", "U5",
			"Y", "Z"}}
	tr := NewTranscriber(log.New(false, "error", ""))
	for said, want := range map[string]string{
		"Southwest 2103, RNAV to francis, runway two left, cleared for takeoff.":   "TW/RNAV/FRNCS TW/TKO/2L",
		"Southwest 2103, RNAV two francis, runway 2L, cleared for takeoff.":        "TW/RNAV/FRNCS TW/TKO/2L",
		"Southwest 2103, r nav to francis runway two left cleared for takeoff":     "TW/RNAV/FRNCS TW/TKO/2L",
		"Southwest 2103, are nav to francis, runway 2 left, cleared for takeoff.":  "TW/RNAV/FRNCS TW/TKO/2L",
		"Southwest 2103, runway two left, RNAV to francis, cleared for takeoff.":   "TW/RNAV/FRNCS TW/TKO/2L",
		"Southwest 2103, RNAV to grizzly bear, runway 2 left cleared for takeoff.": "TW/RNAV/? TW/TKO/2L",
		"Southwest 2103, runway two left, cleared for takeoff.":                    "TW/TKO/2L",
		"Southwest 2103, wind 020 at 5, runway 2 right, cleared for takeoff.":      "TW/TKO/2R",
		"Southwest 2103, runway 2 left, line up and wait.":                         "TW/LUAW/2L",
		// Ground.
		"Southwest 2103, runway 20 center, taxi via tango 4, hold short of runway 31.":                "TW/TAXI/20C/T4 TW/HS/31",
		"Southwest 2103, push approved, face north.":                                                  "TW/PUSH//@N",
		"Southwest 2103, pushback approved, tail north.":                                              "TW/PUSH//@S",
		"Southwest 2103, push and start approved, facing northeast.":                                  "TW/PUSH//@NE",
		"Southwest 2103, pushback approved, face tango 4.":                                            "TW/PUSH//T4",
		"Southwest 2103, hold position.":                                                              "TW/HOLD",
		"Southwest 2103, continue taxi.":                                                              "TW/CONT",
		"Southwest 2103, give way to the CRJ on your left.":                                           "TW/GIVE/CRJ",
		"Southwest 2103, give way to the c r j.":                                                      "TW/GIVE/CRJ",
		"Southwest 2103, follow the American Airbus ahead.":                                           "TW/FOL/AAL.AIRBUS",
		"Southwest 2103, follow company.":                                                             "TW/FOL/COMPANY",
		"Southwest 2103, behind the Delta 737 on your right, runway 2 left, taxi via tango 2, bravo.": "TW/GIVE/DAL.737 TW/TAXI/2L/T2.B",
		"Southwest 2103, departure from the ramp will be at your own risk, use caution.":              "TW/OWNRISK/T",
		"Southwest 2103, landing at signature will be at your own risk, use caution.":                 "TW/OWNRISK/L/SIGNATURE",
	} {
		got, err := tr.DecodeTranscript(map[string]Aircraft{"Southwest 2103": ac}, said, "")
		if err != nil {
			t.Errorf("%q: %v", said, err)
		} else if got != "SWA2103 "+want {
			t.Errorf("%q: got %s, want %s", said, got, want)
		}
	}
}

// TestKeyUpTowerHeard has what speech recognition made of Sam's own
// instructions on 1-1: "Sierra" as "share" and "short", "hold short" as
// "hotel", and "left when able" without a verb.
func TestKeyUpTowerHeard(t *testing.T) {
	cab := func(callsign, state string) Aircraft {
		return Aircraft{Callsign: callsign, State: state, Altitude: 341, Tower: true,
			TowerRunways: []string{"18L", "36R", "18C", "36C", "18R", "36L", "9", "27"},
			Taxiways: []string{"A", "B", "C", "D", "E", "H", "J", "K", "L", "M", "M1", "M2", "M3", "M4", "M5", "M6", "N", "P", "P1", "P2", "Q", "R", "S",
				"S1", "S5", "T", "V", "Y", "C2"}}
	}
	all := map[string]Aircraft{"Commute Air 4252": cab("UCA4252", "arrival"), "Blue Streak 5573": cab("JIA5573", "arrival"),
		"November 8 9 6 1 echo": cab("N8961E", "vfr flight following"), "United 2111": cab("UAL2111", "arrival"),
		"American 1935": cab("AAL1935", "arrival")}
	tr := NewTranscriber(log.New(false, "error", ""))
	for said, want := range map[string]string{
		"united twenty one eleven taxi sierra hold short of bravo contact ground one two one point nine":              "UAL2111 TW/TAXI//S TW/HST/B TW/CTC/G",
		"commute air forty two fifty two taxi sierra hold short of bravo":                                             "UCA4252 TW/TAXI//S TW/HST/B",
		"commute air forty two fifty two taxi share hold short of bravo":                                              "UCA4252 TW/TAXI//S TW/HST/B",
		"blue streak fifty five seventy three taxi short hold short of bravo":                                         "JIA5573 TW/TAXI//S TW/HST/B",
		"blue streak fifty five seventy three taxi sierra hotel short of bravo":                                       "JIA5573 TW/TAXI//S TW/HST/B",
		"blue streak fifty five seventy three taxi sierra hotel bravo":                                                "JIA5573 TW/TAXI//S.H.B",
		"blue streak fifty five seventy three taxi sierra hotel short bravo":                                          "JIA5573 TW/TAXI//S TW/HST/B",
		"blue streak fifty five seventy three hotel short of runway three six center":                                 "JIA5573 TW/HS/36C",
		"blue streak fifty five seventy three cross runway three six center at papa contact ground on the other side": "JIA5573 TW/X/36C/P TW/CTC/G/AFTER",
		"blue streak fifty five seventy three cross runway three six center contact ground point nine after crossing": "JIA5573 TW/X/36C TW/CTC/G/AFTER",
		"blue streak fifty five seventy three cross three six center at papa contact ground when clear":               "JIA5573 TW/X/36C/P TW/CTC/G/AFTER",
		"blue streak fifty five seventy three taxi sierra hold short of bravo contact ground when holding short":      "JIA5573 TW/TAXI//S TW/HST/B TW/CTC/G/AFTER",
		"blue streak fifty five seventy three taxi sierra hold short of bravo when you hold short contact ground":     "JIA5573 TW/TAXI//S TW/HST/B TW/CTC/G/AFTER",
		"blue streak fifty five seventy three on the other side contact ground one two one point nine":                "JIA5573 TW/CTC/G/AFTER",
		"blue streak fifty five seventy three following a cessna one seventy two one mile final":                      "JIA5573 TW/FOL/CESSNA.172",
		"blue streak fifty five seventy three follow the boeing seven thirty seven on two mile final":                 "JIA5573 TW/FOL/BOEING.737",
		"blue streak fifty five seventy three follow the southwest seven thirty seven two mile final":                 "JIA5573 TW/FOL/SWA.737",
		"november six one echo left when able":                                                                        "N8961E TW/EXIT/L",
		"november six one echo welcome to memphis left when able":                                                     "N8961E TW/EXIT/L",
		"november six one echo walk to memphis left unable":                                                           "N8961E TW/EXIT/L",
		"november six one echo welcome to memphis exit left when able contact ground point nine":                      "N8961E TW/EXIT/L TW/CTC/G",
		"november six one echo left less than able":                                                                   "N8961E TW/EXIT/L",
		"november six one echo turn left when able":                                                                   "N8961E TW/EXIT/L",
		"november six one echo turn left heading zero one zero":                                                       "N8961E L010",
		"november six one echo taxi echo hold short of juliett":                                                       "N8961E TW/TAXI//E TW/HST/J",
		"american nineteen thirty five taxi hotel hold short of alpha":                                                "AAL1935 TW/TAXI//H TW/HST/A",
		"american nineteen thirty five taxi via sierra bravo hotel":                                                   "AAL1935 TW/TAXI//S.B.H",
	} {
		got, err := tr.DecodeTranscript(all, said, "")
		if err != nil {
			t.Errorf("%q: %v", said, err)
		} else if got != want {
			t.Errorf("%q: got %s, want %s", said, got, want)
		}
	}
}

// The recognizer now and then writes a word in another script (Sam, 1-1).
func TestKeyUpLatinOnly(t *testing.T) {
	for said, want := range map[string]string{
		"a memph \u044d\u044d ta":            "a memph ta",
		"taxi via mike, hold short of bravo": "taxi via mike, hold short of bravo",
		"caf\u00e9 \u041c\u0435\u043c":       "caf\u00e9",
	} {
		if got := latinOnly(said); got != want {
			t.Errorf("%q: got %q, want %q", said, got, want)
		}
	}
}
