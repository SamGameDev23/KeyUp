// cmd/vice/keyup_sessionsave.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the debrief survives closing KeyUp (Sam, 16-12: after Continue,
// End session showed an empty debrief). The sim itself is saved when
// KeyUp closes (config.go); what the debrief is made of is kept by the
// client only: the coach's hints (with the losses of separation), the
// handoffs and point outs, the traffic, the time run and the aircraft
// worked. They are saved next to the sim and taken up again by Continue;
// the debrief then counts the whole session, before and after.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/sim"
)

// keyUpSavedSession is what is saved.
type keyUpSavedSession struct {
	Scenario            string
	Preset, Level       string
	Rate                float32
	Handoffs, PointOuts int
	MostAtOnce          int
	Coach               []string
	// Counted so far by the client: added to what it counts after Continue.
	RanFor                         time.Duration
	Arrivals, Departures, Aircraft int
}

func keyUpSessionFilePath(lg *log.Logger) string {
	return filepath.Join(filepath.Dir(configFilePath(lg)), "keyup-session.json")
}

// keyUpSaveSession saves the session's debrief so far, with the sim; with
// no sim it removes what was saved, unless a saved sim still waits for
// Continue.
func keyUpSaveSession(c *client.ControlClient, savingSim bool, lg *log.Logger) {
	fn := keyUpSessionFilePath(lg)
	if !savingSim || c == nil {
		if !keyUpSession.saved {
			keyUpRemoveSavedSession(lg)
		}
		return
	}
	ks := &keyUpSession
	sum := keyUpSummarize(c)
	saved := keyUpSavedSession{
		Scenario: c.State.ScenarioName,
		Preset:   ks.preset, Level: ks.level, Rate: ks.rate,
		Handoffs: ks.handoffs, PointOuts: ks.pointOuts, MostAtOnce: ks.mostAtOnce,
		RanFor: sum.RanFor, Arrivals: sum.Arrivals, Departures: sum.Departures, Aircraft: sum.Aircraft,
	}
	for _, m := range keyUpCoachMessages {
		saved.Coach = append(saved.Coach, m.text)
	}
	b, err := json.Marshal(saved)
	if err == nil {
		err = os.WriteFile(fn, b, 0o600)
	}
	if err != nil {
		lg.Errorf("saving the session: %v", err)
	}
}

// keyUpRemoveSavedSession removes the saved session's debrief.
func keyUpRemoveSavedSession(lg *log.Logger) {
	if err := os.Remove(keyUpSessionFilePath(lg)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		lg.Errorf("removing the saved session: %v", err)
	}
}

// keyUpRestoreSession takes up the saved debrief for a sim just continued.
func keyUpRestoreSession(c *client.ControlClient, lg *log.Logger) {
	ks := &keyUpSession
	b, err := os.ReadFile(keyUpSessionFilePath(lg))
	var saved keyUpSavedSession
	if err != nil || json.Unmarshal(b, &saved) != nil || saved.Scenario != c.State.ScenarioName {
		return // a sim saved by an older KeyUp: its debrief starts here
	}
	ks.client = c
	ks.preset, ks.level, ks.rate = saved.Preset, saved.Level, saved.Rate
	ks.handoffs, ks.pointOuts, ks.mostAtOnce = saved.Handoffs, saved.PointOuts, saved.MostAtOnce
	ks.carry = keyUpCarry{ranFor: saved.RanFor, arrivals: saved.Arrivals, departures: saved.Departures, aircraft: saved.Aircraft}
	ks.debrief = nil
	keyUpCoachClient, keyUpCoachMessages = c, nil
	for _, text := range saved.Coach {
		keyUpCoachMessages = append(keyUpCoachMessages, keyUpCoachMessage{text: text})
	}
	c.PostEvent(sim.Event{Type: sim.StatusMessageEvent, WrittenText: "Press Ctrl+P to pause the scenario."})
}

// keyUpCarry is what a continued session counted before it was saved.
type keyUpCarry struct {
	ranFor                         time.Duration
	arrivals, departures, aircraft int
}
