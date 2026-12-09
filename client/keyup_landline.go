// client/keyup_landline.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package client

// KeyUp: the landline. What the controller says with the landline
// push-to-talk key goes to the tower of a satellite that asked for a
// release, not through the pilots' speech recognition: "released" or
// "hold for release", with the callsign or without it when only one
// request is waiting.

import (
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/util"
)

// SetKeyUpLandline marks the transmission being recorded as one on the
// landline.
func (c *ControlClient) SetKeyUpLandline(landline bool) {
	c.mu.Lock()
	c.keyUpLandline = landline
	c.mu.Unlock()
}

// KeyUpLandline reports whether the transmission is one on the landline.
func (c *ControlClient) KeyUpLandline() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.keyUpLandline
}

var keyUpDigitWords = map[string]string{"zero": "0", "one": "1", "two": "2", "three": "3", "four": "4",
	"five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9", "niner": "9", "tree": "3", "fife": "5"}

func (c *ControlClient) keyUpHandleLandline(text, timing string, lg *log.Logger) {
	c.transmissions.Unhold()
	said := strings.ToLower(text)

	command := ""
	switch {
	case strings.Contains(said, "hold"):
		command = "HFR"
	case strings.Contains(said, "releas"):
		command = "REL"
	}

	// The digits said, to tell the requests apart.
	var digits strings.Builder
	for _, w := range strings.Fields(said) {
		if d, ok := keyUpDigitWords[w]; ok {
			digits.WriteString(d)
		} else if strings.Trim(w, "0123456789") == "" {
			digits.WriteString(w)
		}
	}

	var waiting []av.ADSBCallsign
	for callsign, trk := range util.SortedMap(c.State.Tracks) {
		if trk.KeyUpTowerRequest {
			waiting = append(waiting, callsign)
		}
	}
	callsign := av.ADSBCallsign("")
	if len(waiting) == 1 {
		callsign = waiting[0]
	} else {
		for _, cs := range waiting {
			csDigits := strings.Map(func(r rune) rune {
				if r >= '0' && r <= '9' {
					return r
				}
				return -1
			}, string(cs))
			if csDigits != "" && strings.Contains(digits.String(), csDigits) {
				callsign = cs
				break
			}
		}
		if callsign == "" && len(waiting) > 0 {
			callsign = waiting[0] // the first that asked
		}
	}

	decoded := "LANDLINE"
	if callsign != "" && command != "" {
		decoded += " " + string(callsign) + " " + command
	}
	c.postSTTEvent(text, decoded, timing)
	if callsign == "" || command == "" {
		lg.Infof("KeyUp landline: nothing to do for %q (waiting: %v)", text, waiting)
		return
	}
	c.RunAircraftCommands(AircraftCommandRequest{
		Callsign: callsign,
		Commands: command,
	}, func(err error, remainingInput string) {
		if err != nil {
			lg.Infof("KeyUp landline: %v", err)
		}
	})
}
