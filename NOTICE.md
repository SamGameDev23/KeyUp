# NOTICE

KeyUp is a modified version of **vice** (https://github.com/mmp/vice),
Copyright (c) 2023-2026 Matt Pharr and the vice contributors, licensed under
the GNU General Public License, version 3 (GPL-3.0-only). KeyUp is distributed
under the same license; see LICENSE.txt. The credits for the libraries and
data sets vice and KeyUp build on are in CREDITS.txt; the speech models in
resources/models carry their own license files.

Files that come from vice keep their original copyright headers. Files added
for KeyUp carry the header "Copyright(c) KeyUp contributors, licensed under
the GNU Public License, Version 3."

## Changes made in KeyUp (most recent first)

- 2026-12-08: In STARS, the Delete key followed by a click on an aircraft
  deletes it (stars/commands.go). Arrivals to an airport other than the
  facility's own say where they are landing when they check in ("at six
  thousand, inbound Portland").
  Asked for their approach request, pilots ask for an ILS or RNAV approach
  more often and a visual about one time in six (sim/approach.go).
- 2026-12-08: IFR arrivals to airports without a control tower (7110.65
  4-8-8, 4-2-10, 5-1-9). New file sim/keyup_uncontrolled.go and
  speech/stt/phraseology_keyup.go; small hooks in sim/aircraft.go,
  sim/command_parser.go, sim/command_run.go, sim/commands.go, sim/control.go,
  sim/radio.go, sim/state.go, sim/update.go, sim/waypointactions.go,
  speech/stt/phraseology.go, speech/stt/phraseology_radio.go and
  speech/stt/decode.go. "Change to advisory frequency approved" and
  "frequency change approved" release the pilot to the advisory frequency;
  pilots cancel IFR on the approach frequency in the air (VMC) or after
  landing, and stay on the runway until they have; "IFR cancellation
  received", "radar service terminated", and traffic advisories about the
  airport (pattern traffic, a departure holding short) are understood; training hints
  for a missing communications release, a missing "radar service
  terminated", an unanswered cancellation, and an IFR release while an
  arrival has not cancelled (one in, one out).
- 2026-12-08: Renamed the application to KeyUp (window title, About window,
  executable name) and gave it its own settings folder ("KeyUp") so it does not
  share settings with an installed vice. KeyUp never sends voice recordings or
  flight records to the vice server (the data-sharing dialog and setting are
  removed). Added a GitHub Actions workflow (.github/workflows/trainer.yml) that
  builds a portable Windows version.

Based on vice release 0.15.5 (8 December 2026).
