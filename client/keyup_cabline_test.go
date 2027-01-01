// client/keyup_cabline_test.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package client

import "testing"

func TestKeyUpParseCabLine(t *testing.T) {
	for said, want := range map[string]string{
		"Local, Ground, one to cross runway 27 at Bravo.":                          "LL/ASK/27/B/1",
		"local ground 1 to cross runway two seven at bravo":                        "LL/ASK/27/B/1",
		"Local ground to to cross 27 at charlie":                                   "LL/ASK/27/C/2",
		"Tower, Ground, three to cross 36 center at Victor":                        "LL/ASK/36C/V/3",
		"Local, Ground, one to cross runway one eight right at Sierra 5":           "LL/ASK/18R/S5/1",
		"Ground, Local, cross runway 27 at Bravo.":                                 "LL/ASK/27/B/1",
		"Cross runway 9 at Juliet":                                                 "LL/ASK/9/J/1",
		"One to cross 27 at Bravo approved":                                        "LL/OK/27/B",
		"Local, Ground, two to cross runway 31 at Tango 4":                         "LL/ASK/31/T4/2",
		"Local ground one to cross three one at tango four":                        "LL/ASK/31/T4/1",
		"Ground, Local, cross runway 2 left at Kilo":                               "LL/ASK/2L/K/1",
		"Cross two zero right at bravo five":                                       "LL/ASK/20R/B5/1",
		"Runway two center crossing complete":                                      "LL/DONE/2C",
		"Nashville Departure, Local, go around":                                    "LL/DEP",
		"Approved":                                                                 "LL/OK//",
		"Crossing complete.":                                                       "LL/DONE/",
		"Runway 27 crossing completed":                                             "LL/DONE/27",
		"Unable, hold short of 27":                                                 "LL/NO/27",
		"Stand by":                                                                 "LL/STANDBY/",
		"Standby.":                                                                 "LL/STANDBY/",
		"Approved, Sierra Victor":                                                  "LL/OK//",
		"Approved Lima Victor":                                                     "LL/OK//",
		"One to cross 36R at Papa approved, Sierra Victor":                         "LL/OK/36R/P",
		"two to cross runway 36 right at papa and sierra 3 approved sierra victor": "LL/OK/36R/P.S3",
		"Roger, Sierra Victor":                                                     "LL/ROGER",
		"Ground":                                                                   "LL/CALL",
		"Departure, Local, go around.":                                             "LL/DEP",
		"FedEx 123 going around, runway heading and 5,000.":                        "LL/GA/123",
		"FedEx one two three going around runway heading and five thousand":        "LL/GA/123",
		"FDX1412 heavy going around, runway heading, 5000 feet":                    "LL/GA/1412",
		"Local, Ground.":                                                           "LL/CALL",
		"Ground, Local":                                                            "LL/CALL",
		"Cross 27 at C":                                                            "LL/ASK/27/C/1",
		"M03, Local, go around.":                                                   "LL/DEP",
		"Mike zero three, Memphis Local, go around":                                "LL/DEP",
		"Em oh three, Local.":                                                      "LL/DEP",
		"Memphis zero three local FedEx 123 going around":                          "LL/GA/123",
		"M03, Local, request release FedEx 1412.":                                  "LL/REL/1412",
		"Departure, Local, request a release, Delta two two zero five":             "LL/REL/2205",
		"FedEx 1412 released, Local":                                               "LL/ROGER",
		"Hold for release":                                                         "LL/ROGER",
	} {
		if got := KeyUpParseCabLine(said); got != want {
			t.Errorf("%q: got %s, want %s", said, got, want)
		}
	}
}
