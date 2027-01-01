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

## Music

The music is not KeyUp's own and is not under the GPL; it is used under the
licenses of Uppbeat and Pixabay (credits, with links, also in
resources/music/CREDITS.md). On the home screens:

- Music: 'Light Between Us' by Abstract Aprils on Uppbeat
  (https://uppbeat.io/c/abstract-aprils), license code UETOG1FNAWIJ2SAO.
- Music: 'Bap' by Walz on Uppbeat (https://uppbeat.io/c/walz), license code
  WCEZU7RY6TQ1JAKD.
- Music: 'Golden Skies' by Pryces on Uppbeat (https://uppbeat.io/c/pryces),
  license code VDCGVYNVGW36FDJN.
- 'Tranquil Breeze': Music by Oleksii Holubiev
  (https://pixabay.com/users/loksii-40853646/) from Pixabay.
- 'Chillwave Driving': came without a credit or an artist's name.

While controlling, all of Pixabay: music by Dmitrii Kolesnikov (the_mountain;
587598, 171605), Marco Conti (velariomusic; 582875, 585949), prettyjohn1
(575306, 575307), Marek Zielinski (zephiramusic; 582283), AtlasAudio
(606223), Alehandro Vodnik (kulakovka; 570489, 295903), APALONBeats (566688,
540590) and Pavel Bekirov (paulyudin; 113444), from Pixabay.

## Changes made in KeyUp (most recent first)

- 2027-01-01, night: an updater, and fixes for a first tester.
  - KeyUp looks for a newer release on GitHub when it starts, and offers to
    install it in a small window (cmd/vice/keyup_update*.go,
    util/keyup_release.go, platform/glfw/keyup_smallwindow.go,
    windows/keyup.nsi); it can be turned off in the settings.
  - Ground: a route that goes back along the taxiway off an angled turnoff is
    taxied that way (sim/keyup_surface.go); jets to a tower scenario have an
    arrival in their route (sim/keyup_cabflights.go).
  - Words that the speech recognition writes in another script are left out
    (speech/stt/transcriber.go).

- 2027-01-01, evening: after the first hours on Memphis tower, and for playing
  together. Most of it is in the files of the entries below.
  - Ground: taxi routes are taken as they are given when they can be taxied
    at all, with gaps filled in and partly given routes finished later; the
    computer's controllers use the routes that Memphis does, and the taxiway
    between the parallels is Local's; pushes wait for each other; aircraft
    stop after the exit until Ground calls; runways by departure fix
    (sim/keyup_cabairport.go); the odd cargo departure from runway 27.
  - Radio and landline: check-in with the callsign only, monitoring when
    Ground is busy, "standby" and calling back on the landline, in both
    directions; flight plans with Ctrl+click and dropping a track with the
    Delete key on the ASDE-X, SAID and tower cab; the RNAV fix in
    scratchpad 1.
  - Display windows on other monitors: the keyboard, the function keys, the
    mouse of the DCB and push-to-talk work there as in the main window
    (platform/glfw/keyup_viewports.go, scope/keyup_pane.go); STARS larger
    than the main window (renderer/ogl21/keyup_copy.go).
  - Arrange screens: KeyUp's window is a canvas with the displays in boxes
    (cmd/vice/keyup_layout.go, keyup_displays.go), set up in a screen of its
    own (cmd/vice/keyup_arrange.go) that comes up the first time at a place;
    the STARS-only scenarios have it as well. More than one layout for a
    place, to choose from at the start: cmd/vice/keyup_layouts.go. Tabs go on
    in a second row, and the DCB of the ASDE-X scrolls, where they don't fit. The messages, the coach and the
    controller list can be in a box (cmd/vice/messages.go, keyup_coach.go,
    keyup_controllers.go).
  - A simpler Multiplayer screen (cmd/vice/keyup_multi.go).
  - A new README, with screenshots of KeyUp in docs/images.
  - Installers for Windows (windows/keyup.nsi, .github/workflows/trainer.yml).
  - scenario/catalog.go, scenario/load.go: from vice, commit 6766a1de: arrivals
    that no published STAR traffic goes to no longer stop the start.
- 2027-01-01, later: Nashville tower and ground, and more of the ground.
  - Eight scenarios for Nashville (KBNA TWR + GND, Tower, Ground and TRACON +
    ATCT, South and North; resources/scenarios/bna.json,
    resources/configurations/ZME/BNA.json) with the airport's taxiways, hold
    lines, ramps and gates (resources/surface/KBNA.json, drawn from vZME's
    video maps and the FAA airport diagram). What differs per airport is in
    sim/keyup_cabairport.go. Nashville has a SAID in the place of the ASDE-X
    (cmd/vice/keyup_asdex.go, keyup_displays.go, keyup_safetylogic.go).
  - RNAV off the ground: "RNAV to FRNCS, runway 2L, cleared for takeoff"
    (speech/stt/phraseology_tower.go, sim/keyup_cabradio.go,
    sim/keyup_cabcoach.go). Pushback with the nose or the tail to a side,
    give way, behind and follow (sim/keyup_cabground.go). Helicopters leave
    from and land at a ramp at their own risk.
  - VFR arrivals come in on 1200 and get their code from the controller
    (sim/keyup_cabstate.go, sim/nas.go). Mostly airliners, limits on what
    waits and on the pattern (sim/keyup_cab.go, sim/keyup_cabflights.go,
    resources/scenarios/m03.json); tower scenarios start in good weather.
  - A TRACON's scope opens without video maps the first time, and keeps its
    maps, center and range after that (stars/prefs.go).
  - From vice after release 0.15.5, as they were: the scenarios and
    configurations a80, btv, chs, cid, cos, d10, dab, eug, hsv, ilm, jax, l30,
    lex, m98, m98_historic, mfr, orf, p50, pct shd, san, sav, sct, zlae, zlcc,
    zmawsc, BGR, COS, D01 and CHS; faster decoding of speech
    (speech/stt/decode.go, grammar.go, transcriber.go), "+" entries of ATPA
    scratchpads, checks of beacon code pools, less memory for departure
    routes, traces compressed once, and starting from a terminal on macOS.
    "expect_runway" and "tower_hours" of newer scenarios are read
    (aviation/arrival.go, aviation/airport.go).

- 2027-01-01: Positions, playing together, and the TRACON with its tower.
  - The TRACON and the tower of Memphis in one sim (KMEM TRACON + ATCT North
    and South; resources/scenarios/m03.json,
    resources/configurations/ZME/M03.json): arrivals of the TRACON land and
    taxi in, departures of the tower go to the TRACON, and go-arounds go back
    (sim/keyup_cabtracon.go). A third ground position at Memphis.
  - The computer can work a whole layer, TRACON, tower or ground: taxi routes
    that are planned so that the aircraft do not meet (sim/keyup_cabplan.go,
    keyup_cabai.go, keyup_cabground.go), and wake turbulence on the runways
    (sim/keyup_cabwake.go).
  - A screen to pick positions, with the order of consolidation of the SOPs
    and a map of the sectors or of the airport (cmd/vice/keyup_multi.go,
    keyup_lobbymap.go; resources/lobby, drawn from the video maps and the
    SOPs of vZME; sim/keyup_multi.go).
  - Playing together in place of vice's own screens for that: one hosts and
    the others join with the host's address and port, or with a code by a
    relay (server/keyup_lobby.go, keyup_host.go, client/keyup_lobby.go,
    cmd/keyuprelay). Requests to hand positions over, observers, positions
    that go to the host when somebody leaves. The server of a sim of one's
    own is only reachable from the computer itself (server/server.go,
    http.go); what friends can call is limited to the game.
  - Changed for the above: client/client.go, connectmgr.go,
    server/dispatcher.go, manager.go, session.go, sim/schedule.go, pattern.go,
    spawn_vfr.go, sim.go, stars/prefs.go and cmd/vice/ui.go, dialogs.go,
    simconfig.go and config.go.

- 2026-12-31: Memphis tower and ground, the first version.
  - Six scenarios (KMEM TWR + GND, Tower and Ground, North and South;
    resources/scenarios/m03.json, resources/configurations/ZME/M03.json) with
    the airport's taxiways, runways and parking positions
    (resources/surface/KMEM.json, sim/keyup_surface.go). Aircraft park, push
    back, taxi, hold short, cross, take off, fly the pattern, land and exit
    (sim/keyup_cab*.go, with hooks in sim/aircraft.go, sim/launch_config.go,
    sim/nas.go, sim/radio.go, sim/sim.go, sim/spawn.go, sim/state.go and
    sim/update.go). Where historical flights are available the traffic is what
    really flew, with the routes filed. The position that the controller does
    not work is played by the sim.
  - Displays as in CRC (cmd/vice/keyup_displays.go, keyup_asdex.go,
    keyup_asdexfont.go, keyup_towercab.go, keyup_cabcommon.go,
    keyup_cabtiles.go, keyup_safetylogic.go; scope/keyup_pane.go;
    renderer/keyup_copy.go and renderer/ogl21/keyup_copy.go): ASDE-X with
    hold bars and safety logic, the tower cab, a tower STARS
    (stars/keyup_tower.go), in windows with tabs. The tower cab's imagery is
    fetched while it is shown and is not part of KeyUp.
    A new airport starts with its main display alone, as a new profile in CRC;
    other windows and tabs can be added, and setups of them can be
    saved under a name. The ASDE-X's text is a font of KeyUp's own, drawn from
    lines (keyup_asdexfont.go).
  - The words of ground and local control
    (speech/stt/phraseology_tower.go) and of the landline between ground,
    local and departure (client/keyup_cabline.go, sim/keyup_cabline.go).
  - The coach for ground and tower (sim/keyup_cabcoach.go): head to head,
    collisions, an occupied runway, separation in the air, runway crossings
    that were not coordinated, and taxi routes that do not work. The panel of
    a loss of separation shows these as well (cmd/vice/keyup_los.go).
  - Autotrack can be turned off per airport (cmd/vice/keyup_newsim.go,
    sim/nas.go); the controller list has the Memphis tower apart from the
    TRACON.
  - From vice after release 0.15.5, taken over by hand or as they were:
    straight-in visual approaches to runways without an approach, fixes of
    turn prediction and turn directions, holds in wind, crossings after an
    approach clearance, descend via with an except altitude, VFR routes near
    the field, malformed historical callsigns, callsign mix-ups at most every
    two minutes, runway transitions, ERAM route lines, geomaps and altimeters,
    and the scenarios, facility configurations, routes and FAA data that the
    vice contributors updated, FSM (Jake) among them. Fields that need newer
    vice code were left out.

- 2026-12-21: Fixes after Sam's 21-12 sessions, and a clean-up.
  - "Correction" naming another aircraft no longer undoes the previous
    transmission (sim/command_run.go): that pilot read it back and flies it.
    An arrival stayed at 7,000 after "descend and maintain 4,000" because a
    later "correction, November 6JU, contact tower" silently undid it. Only
    an explicit retraction ("disregard", "that was not for you",
    "negative, that was for ...") undoes it; the decoder marks those
    ROLLBACK (speech/stt/transcriber.go), and the messages window says
    which aircraft's instruction was cancelled.
  - Finals scenarios: an arrival that comes from another approach position
    of the TRACON (the virtual ARW/ARE) has the altimeter setting already;
    no hint (sim/keyup_altimeter.go, hook in sim/radio.go).
  - Loss of separation: visual approaches to parallel runways 2,500 ft or
    more apart need only that the targets don't touch once both aircraft
    are on an intercept of their own extended centerline of 30 degrees or
    less, one cleared for a visual and the other for a visual or an
    instrument approach (7110.65 7-4-4; sim/keyup_separation.go).
  - BNA and M03 scenarios: each satellite has its own short list of
    departures (one per destination, no copies of one big list), no
    traffic_routes at the satellites, satellite jet arrivals that differed
    only in airlines merged, route coordinates written as vice writes them,
    clear descriptions. BNA: center hands STAR arrivals off about 6 NM
    before the corner post; satellite props and turboprops cross the TCP
    at the BNA LOA altitudes (turboprops 7,000 from sector 42, else 8,000;
    props 5,000 / 6,000); two KBNA departures got their destination STAR
    back. M03: satellite turboprops at 8,000 (LOA).
  - Clean-up: unused code and fields removed (KeyUpFacilityInfo, the pilot's
    altimeter question that was switched off on 17-12, write-only fields),
    one list of spoken digits, one helper for the final approach geometry,
    stale comments fixed, tests brought in line with what KeyUp does
    (approach requests, flight following position reports, corrections),
    and these notes sorted by date.
- 2026-12-18 (night): Memphis TRACON (M03), made like BNA (Sam, 18-12; M03
  TRACON SOP 3.0.2, MEM ATCT SOP 2.2, the ZME/MEM ATCT/M03 LOA, ZME Minor
  Field Reference).
  - New scenario group resources/scenarios/m03.json and configuration
    resources/configurations/ZME/M03.json, replacing vice's: KMEM North 27,
    North 9 and South 27 (whole TRACON on Arrival East, 1E), SATS North and
    South, Final North and South, IMC and VMC (1F/1M, with 1N). Jets on the
    STARs with the SOP's runway by STAR; turboprops via the arrival fix at
    8,000 and props direct at 4,000/6,000 (LOA 4); satellite arrivals
    direct, crossing the TCP at 9,000 (jets), 8,000 and 4,000/6,000; MEM
    jets on the RNAV SIDs to 5,000 (no climb via), props on the ELVIS4 with
    the ATCT's headings to 3,000; Olive Branch and Millington with tower
    releases (initial 2,000), the other satellites with KeyUp's clearance
    flow; the satellites' runways with an approach in the CIFP. Finals fed
    as the SOP's feeders do (downwinds to 3,000/4,000, bases at
    5,000/6,000). The runway 9/27 final's airspace is the arrival radar's
    when not in use (vice left it to nobody). Center is Razorback, as for
    BNA.
  - What KeyUp knows per facility in one place (new sim/keyup_facility.go):
    city, main airport, top of the airspace (16,000 for M03), towers and
    their frequencies (MEM by runway), diversion airports, pop-up fields,
    the SOP's scratchpads and tower switch. The code that took BNA for
    granted asks it (names on the radio and the landline, the main
    airport, the traffic presets and their numbers, the controller list).
  - Class B (new sim/keyup_classb.go): a VFR aircraft needs "cleared into
    the (Memphis) Class Bravo airspace"; without it the pilot asks once
    (again after 3 minutes) and keeps clear, below the shelf or by turning,
    whatever the controller says; the coach says so if one gets in anyway.
    "Remain outside the Class Bravo airspace" is understood too.
  - SOP coach checks (new sim/keyup_sop.go): the approach scratchpad (M03
    SOP 6-1-2, also the satellites') once an arrival is cleared for its
    approach; the switch to the tower not before 20 DME MEM and not later
    than the final approach fix (on a visual, the Class B surface area).
  - Inbound VFR: to the tower about 10 miles out (the pilot still asks at 8),
    or radar service terminated then without a tower; the coach says so at
    7 miles. No pattern entry tip any more.
  - The rubric's "left your airspace" counts a mile around the aircraft and
    holes between altitude layers as inside (sector boundaries that ought
    to meet leave slivers).
  - Speech: the Memphis-area airports by name, "Memphis" heard for the
    altimeter and the facility, sayairport.json names for them.
- 2026-12-18: Fixes after the first test on another computer.
  - Speed on slower computers: the two voice engines (readbacks and pilot
    calls) each take half the cores instead of all of them, and the pilot
    call engine runs at normal priority (a 4-core laptop took 8 to 16
    seconds to make a readback and up to 52 to make a pilot call). The
    rewind snapshot every 10 seconds leaves out what never changes (the
    airports and inbound flows, 85% of it); a rewind keeps the running
    sim's. A slow sim update is logged without the whole sim.
  - The key set as push-to-talk (or the landline's) does nothing else on the
    scope: on Delete, every transmission had put the scope in delete mode.
  - Readback errors are set as errors an hour (never at the left).
  - A "SAT CL" video map with the extended centerlines of JWN 2, JWN 20 and
    MQY 32, 10 NM with a tick mark every NM (stars/keyup_centerlines.go).
  - Void times: "off" heard as "all"; "no later than" heard as "later then".
  - Holds in lieu of a procedure turn on RNAV approaches: not flown from the
    straight-in side also at the center fix of a T (M54, 3M7, KJWN, KBNA).
- 2026-12-17 (night): Conflict alert and low altitude alert worked out once in
  the sim (new file sim/keyup_alerts.go) for both the scope and the coach
  (Sam, 17-12: the coach called alerts the scope never showed). They look 30
  seconds ahead, as a real STARS does: each aircraft turning to its assigned
  heading or flying its route, levelling off at the altitude it is cleared
  to. The CA uses the separation the two need (the same as the loss of
  separation check), not when they are diverging (5-5-7), on final for the
  same runway, or taking off or landing; the LA is for IFR aircraft below
  the MVA or descending below it. An alert stays on 6 seconds after it was
  last found, so that it does not flicker. The scope's CA and LA in the data
  block and their sound come from these; the coach hints only at an alert
  the scope shows.
- 2026-12-17: Fixes and traffic after Sam's 17-12 sessions.
  - Frequency time: the pause before the next pilot calls is 1 second after a
    readback and 5 seconds after a pilot call (vice: 3 and 8), both set in
    Settings, Audio. Aircraft checking in are heard before KeyUp's requests
    (clearance and ready calls, direct requests and the like), so arrivals no
    longer wait until the final for a gap.
  - The altimeter: a setting heard without the word "altimeter" ("the
    national terminal is two nine eight nine") counts as given; pilots no
    longer ask for it, only the coach gives a hint.
  - Loss of separation: two departures from one airport, both still on their
    SIDs and not vectored, need only that their targets do not touch while
    they get apart on courses 10 degrees or more apart (7110.65 5-8-3,
    5-5-7), not only within 5 NM of the airport.
  - Uncontrolled IFR departures: a frequency change before the clearance is
    refused ("we haven't received our IFR clearance yet"); a clearance
    request not answered in 2.5 minutes is made again, at most twice.
  - Traffic: the props apart from the other arrivals, to the facility's
    airport and to the uncontrolled fields, each a line of its own. The OTS
    and "Only" presets: 52 arrivals an hour on Medium and 65 on Hard, one
    prop an hour to the facility's airport; the OTS preset one prop an hour
    to the uncontrolled fields and no other arrivals there. Satellite
    training 3 props an hour to the uncontrolled fields; the full TRACON
    scenarios as they start 3 an hour (bna.json).
- 2026-12-16 (hotfix): Uncontrolled IFR departure clearances (Sam, 16-12).
  An altitude in a "cleared to ..." clearance was taken as one given before an
  approach clearance, so the pilot read back "up to 9,000" and then asked
  "what altitude?"; it now goes through KeyUp's departure clearance. An "as
  filed" after the clearance no longer starts the clearance over (the pilot
  asked again for the departure frequency and the squawk). More ways to say
  "advise when number one and ready for departure" and "read back correct"
  are understood.
- 2026-12-16 (night): The OTS preset's Medium follows the OTS files more
  closely (a file is about 40 minutes: 22 arrivals to BNA, 9 to the
  satellites, a few satellite departures, some 25 BNA departures an hour
  added by the trainer): BNA 33 arrivals and 25 departures, satellites 7-8
  towered and 6 uncontrolled arrivals, 4 towered and 3 uncontrolled
  departures an hour; Hard a third more (cmd/vice/keyup_traffic.go). The
  debrief survives closing KeyUp: its hints, losses of separation and
  counts are saved with the sim and taken up by Continue (new file
  cmd/vice/keyup_sessionsave.go; config.go, main.go, keyup_shell.go).
- 2026-12-16 (evening): Presets after Sam's look at the ZME OTS files:
  Medium is now the OTS pace (26 arrivals and 18 departures at the
  facility's airport, 5 and 5 IFR at the satellites, 4 VFR departures, a
  pop-up, a flight following request and a diversion an hour), Hard a
  third more with two of each request; center VFR one an hour at every
  difficulty. Finals scenarios: about 65 arrivals an hour on Hard. Every
  scenario has Custom again, showing only the rates its kind uses
  (cmd/vice/keyup_traffic.go, keyup_newsim.go).
- 2026-12-16: Diversions (Sam, 16-12; new file sim/keyup_diversion.go):
  now and then an IFR arrival to or departure from the facility's airport
  has an engine failure or a medical emergency and asks to divert to an
  airport of the facility (most often JWN, BNA, MQY, XNX or MBT, never its
  own destination); "cleared to the X airport via ..." makes it an arrival
  there, and "advise when you have the weather and approach request" or
  "say approach request" has the pilot ask for an approach. Three an hour
  on Hard with "Only BNA" and "OTS", a slider under Custom, only in the
  full TRACON scenarios (cmd/vice/keyup_traffic.go, keyup_newsim.go,
  launchcontrol.go; sim/launch_config.go, sim.go, radio.go, state.go,
  keyup_uncontrolled.go, keyup_spacing.go, keyup_centervfr.go,
  keyup_autocontrol.go; speech/stt/context.go takes the diversion
  airport's approaches). New simulation offers only the presets a
  scenario has: finals "Only BNA", SATS "Satellite training" and "Pop-up
  & VFR practice". Push-to-talk does nothing outside a session
  (cmd/vice/ui.go).
- 2026-12-15 (night): Fixes after testing, and fixes from vice. The home
  screen is less green. KBNA arrivals on CHSNE3, RYYMN4, PASLY5 and SWFFT3
  appear about 10 NM before their handoff instead of up to 40 NM
  (resources/scenarios/bna.json). Loss of separation: the scope glides in
  more slowly, the distance is in a box under the two aircraft, and after
  a rewind the scope shows the rewound traffic at once without history
  (stars/keyup_los.go, stars/track.go). Coach: a hint when the altimeter is
  given to an arrival that reported the ATIS (sim/keyup_altimeter.go); a
  visual approach to an airport without a tower is "cleared visual
  approach at the Lebanon airport", with a hint for a runway or a sequence
  number (sim/keyup_uncontrolled.go, speech/stt/phraseology_keyup.go).
  Departures from airports without a tower: a release time ("released in 3
  minutes", "released at 1545"), a void time as a time of day, standby or
  hold for release with the minutes to wait, now and then a missed void
  time and a call for a new release, and the heading in the airborne call
  (sim/keyup_departure.go; as in vice's own uncontrolled-airport support,
  written into KeyUp's flow). Departures on a SID no longer ask for a direct
  or get the coach's hint for it; a SID is no longer twice in a
  departure's route (sim/spawn_departures.go). IFR clearance requests and
  the towers' release requests are spaced with the pop-ups and flight
  following requests, two minutes apart (sim/keyup_spacing.go, radio.go,
  keyup_centervfr.go). From vice (Matt Pharr, 8-13 December 2026, applied
  by hand without its tests): the resources-missing error lists where it
  looked (util/resources.go), duplicate errors dropped (util/error.go),
  "proceed direct, descend via" keeps the direct and "resume the STAR"
  after a direct to its last fix (nav/join.go, nav/restriction.go), a
  visual's direct to an approach fix flies along it (nav/approach.go,
  nav/route.go, nav/visual.go), speech recognition improvements
  (speech/stt: callsign hesitations and teen/tens, "disregard", "cleared
  visual approach" without a runway, "descend via, except maintain", fixes
  heard as two words or spelled, computer navigation fixes left out, a
  crossing whose fix was lost, "until" distances, "N knots" as a speed;
  aviation/db/arinc424.go, db.go mark computer navigation fixes), and STARS
  datablock alignment, single radar target extents, the preview area kept
  when a flight plan fails, the former owner's FDB after an automatic
  transfer, and leader direction of external tracks (stars/fdb.go and
  others).
- 2026-12-15 (evening): Loss of separation and rewind (Sam, 15-12). KeyUp
  finds a loss of separation itself, apart from the conflict alert (new file
  sim/keyup_separation.go): IFR/IFR 3 NM or 1,000 ft (7110.65 5-5-4), 2.5 NM
  on the same final within 10 NM, parallel finals per 5-9-6/5-9-7 (none
  needed 3,600 ft or more apart, 1 NM diagonal 2,500-3,600 ft), departures
  from one airport diverging 15 degrees or more 1 NM (5-8-3), and VFR
  aircraft that get radar service 500 ft or target resolution from IFR
  (7-6-2, N JO 7110.803) and, in Class B, from each other (7-9-4); not when
  the pilot maintains visual separation or follows on a visual approach.
  Five seconds of it pauses the sim; the scope glides in to the two
  (stars/keyup_los.go) with a panel to rewind about two minutes or go on
  (cmd/vice/keyup_los.go). The sim keeps a snapshot every 10 seconds for
  four minutes (sim/keyup_rewind.go, server/keyup_rewind.go,
  client/keyup_rewind.go); after a rewind it stays paused. Small hooks in
  sim/sim.go, sim/eventstream.go, sim/lifecycle.go,
  sim/keyup_uncontrolled.go, sim/keyup_rubric.go (the coach's separation
  hint is gone), stars/stars.go, cmd/vice/ui.go, keyup_pause.go and
  keyup_coach.go. The presets have a difficulty (Easy 0.5x to Extreme 1.6x,
  what is one an hour or more on Hard stays at least one) and new numbers
  on Hard; the separate rates are only under Custom; satellites are towered
  or uncontrolled (cmd/vice/keyup_traffic.go, keyup_newsim.go,
  keyup_shell.go, config.go). Music while controlling: thirteen tracks of
  its own (resources/music), the menu's too; the one playing named in the
  bottom right; softer while someone talks (cmd/vice/keyup_music.go,
  main.go). The home screen's background has less traffic (20 arrivals and
  12 departures an hour), a final box with three aircraft, and a new view
  every 45 seconds (cmd/vice/keyup_background.go).
- 2026-12-15 (hotfix): The controller list no longer crashes KeyUp when a
  session starts: its line spacing was set back after the window was ended,
  which imgui stops the program on (cmd/vice/keyup_controllers.go).
- 2026-12-15 (afternoon): The home screen's background always has at
  least four aircraft in sight: more traffic (30 arrivals and 16 departures
  an hour), the final box only (of the busiest final) when it has four, and
  a scene that stays below four for ten seconds ends early
  (cmd/vice/keyup_background.go). Its controller lands all of an airport's
  arrivals on one runway, about 5 NM apart, joins at the final approach fix
  an arrival already inside the intermediate fix, sends one that has to
  wait out parallel to the final, and spaces them by how much further they
  have to fly, speeding them up again as the gap opens
  (sim/keyup_autocontrol.go, sim/sim.go). Satellite VFR departures follow
  the rates set in New simulation from the start of the sim (vice took the
  scenario's at the start; sim/spawn_departures.go), and none means no
  pattern traffic either (cmd/vice/keyup_traffic.go). Each traffic preset
  can be made heavier or lighter under "Adjust this traffic"
  (cmd/vice/keyup_newsim.go). The scenario list's text is centered; the
  scenario briefing no longer opens when a scenario starts unless turned on
  in Settings (cmd/vice/config.go, settings.go, ui.go).
- 2026-12-15 (later): Fixes after testing the home screen. The home
  screen's background shows one airport at a time, alternately BNA, Memphis
  and Huntsville, each time either the whole TRACON or the final box, for a
  minute or two, with a bit more traffic, and without weather and without
  conflict and low-altitude alerts (cmd/vice/keyup_background.go,
  stars/keyup_background.go, stars/alerts.go, stars/stars.go). The darkening
  over it is pure black, so that it no longer shows bands across the screen.
  Weather is off at the start of every session; the DCB buttons still turn
  it on (stars/prefs.go). The controller list shows the user's own position
  with its frequency, not the positions combined into it, and the positions
  someone else works (cmd/vice/keyup_controllers.go). The pause screen's
  Scenario briefing and Launch control buttons open and close their windows
  (cmd/vice/keyup_pause.go). The messages and coach windows use the
  controller list's small font and start smaller (cmd/vice/messages.go,
  cmd/vice/keyup_coach.go, cmd/vice/ui.go, cmd/vice/config.go). After End
  session the home screen offers Play again: the same scenario and traffic,
  set up in New simulation's second step (cmd/vice/keyup_shell.go). The
  controller list also shows the tower of the user's own facility. The
  background controller clears arrivals one by one, about 6 NM apart as one
  stream to the airport (parallel runways too), straight in, and keeps them
  at most 180 kt and no faster than the one ahead (sim/keyup_autocontrol.go).
  Full screen on Windows and Linux is borderless: a window without a frame
  over the monitor, so that Alt+Tab and other monitors work as usual (new
  file platform/glfw/keyup_borderless.go; platform/glfw/glfw.go,
  fullscreen_windows.go, fullscreen_linux.go; cmd/vice/config.go keeps the
  window's size while in full screen). The darkening over the background
  has a faint, even green tint. Menu music (new file cmd/vice/keyup_music.go,
  resources/music; a music queue in platform/sdl2/audio.go; hooks in
  cmd/vice/main.go and keyup_shell.go): calm tracks on KeyUp's own screens,
  shuffled, crossfading into each other, fading out when a session starts
  and back in softly a few seconds into a pause; the track playing is
  credited at the bottom right of the home screen. Settings > Audio has the
  menu music's volume, and music while controlling with its own volume
  (cmd/vice/settings.go, config.go). Settings > Scope can leave any of the
  STARS lists off the scope (new file stars/keyup_lists.go; stars/lists.go,
  stars/ui.go, stars/stars.go). The controller list's facilities are closer
  together, and the folded pause screen's PAUSED tag is on a solid panel.
- 2026-12-15: The home screen's live background (new files
  cmd/vice/keyup_background.go, scope/keyup_background.go,
  stars/keyup_background.go, sim/keyup_autocontrol.go): a dimmed STARS scope
  of a sim worked by the sim itself (LaunchConfig.KeyUpAutoControl: it takes
  handoffs and calls, clears arrivals for an approach after their STAR,
  spaces them, sends them to tower, climbs departures and hands them to
  center), with calm traffic to and from the main airport only
  (sim.KeyUpBackgroundTraffic). Scenes of BNA, Memphis and Huntsville, two
  views each, fade from one to the next; the next is made and run ten
  minutes ahead meanwhile (client/connectmgr.go KeyUpBackgroundSim; the
  server ends such a sim when its viewer leaves, server/manager.go and
  session.go). Home in the new design (logo, a menu of text lines, the last
  session at the top right, credits at the bottom left) with small
  animations. The New simulation window is wider and in the middle
  (gui/dialog.go CenteredDialogClient), with inset columns; the Custom
  traffic shows its rates at once. The pause screen is more opaque, its
  buttons wider, and windows turned on from it stay behind it; pin icons
  are drawn on their window (cmd/vice/ui.go).
- 2026-12-14 (night): KeyUp's own screens (Sam, 14-12; new files
  cmd/vice/keyup_shell.go and cmd/vice/keyup_newsim.go). No menu bar: pause
  is Ctrl+P, fast forward Ctrl+F, full screen Alt+Enter, and a TX tag shows
  while push-to-talk is down (cmd/vice/ui.go; Alt+Enter is no Enter for the
  scope, platform/keymouse.go). KeyUp starts on a home screen (Continue a
  saved sim, Start simulation, Settings, Quit, the last session and the
  personal best; the background is a placeholder for now; cmd/vice/main.go,
  config.go, platform/platform.go and platform/glfw/glfw.go for Quit). The
  pause screen has Settings at the top left, End session (with a debrief:
  stats, the coach's hints grouped by kind, and a personal best per
  scenario, the busiest traffic held for an hour), the windows to show at
  the bottom left and Scenario briefing and Launch control at the bottom
  right (cmd/vice/keyup_pause.go). Settings is a menu with categories
  (cmd/vice/settings.go) with a Keys page of KeyUp's and the STARS keys only
  (cmd/vice/keyboard.go; no TGT GEN key, stars/ui.go). The New simulation
  window is restyled in two steps, with the traffic presets as cards and
  Custom (cmd/vice/dialogs.go, keyup_traffic.go, launchcontrol.go,
  simconfig.go, gui/dialog.go). No SIMULATION PAUSED banner on the STARS
  scope (stars/stars.go) and no "paused the sim" message
  (server/dispatcher.go); "Press Ctrl+P to pause." at the start. Local sims
  only: no connection to the public vice server (client/connectmgr.go). No
  Discord status and none of vice's startup dialogs; "vice" taken out of
  KeyUp's texts except the credits.
- 2026-12-14 (late): The pause screen no longer covers the menu bar while
  it slides, and its fold button stays in front of it so it can always be
  clicked again (cmd/vice/keyup_pause.go). The Windows build packs the
  small resource files kept in git (scenarios, configurations, say*.json)
  into keyup-app, so KeyUp's own scenarios come with every build
  (.github/workflows/trainer.yml).
- 2026-12-14 (evening): The BNA overlay is part of KeyUp now: its files
  are in resources/ (configurations/ZME/BNA.json, scenarios/bna.json and
  the say*/openscope-* files), so no overlay folder is needed. A pause
  screen over the scope (new file cmd/vice/keyup_pause.go, hooked in
  cmd/vice/ui.go): PAUSED, Resume, New simulation, Home (not yet working)
  and the session's numbers, folded up and back down with a button at the
  top right. Speech stops when the sim pauses and plays again from the
  start on resume (client/transmissions.go). KeyUp's hints all go to the
  coach window (sim/keyup_uncontrolled.go); a pop-up asks for IFR only 25
  NM or more from its destination (sim/keyup_popup.go); the Pop-up & VFR
  practice mode is busier (cmd/vice/keyup_traffic.go).
- 2026-12-14: Fixes after testing. One center: in the BNA overlay every
  handoff, point out and landline call goes to Razorback (C22), and a STARS
  point out goes to a center that is online (sim/handoff.go), accepted or
  one in twenty refused, answering an APREQ that waited for it
  (sim/update.go, sim/keyup_center.go). No "altitude until established"
  question or coach hint for a visual approach, nor for KeyUp's commands
  that start with C (sim/keyup_coach.go); no low altitude alert on a
  visual approach (sim/aircraft.go, sim/keyup_rubric.go). The pilot reads
  a hold back with the direction the controller said (sim/command_run.go).
  A pop-up answers the terrain question after its clearance too
  (sim/keyup_popup.go). "Nashville (ah) 3014" is an altimeter setting
  (speech/stt/phraseology_keyup.go). The first pop-up or flight following
  request comes within two minutes, and the spacing between requests runs
  from when one is said; none is queued while another waits
  (sim/keyup_centervfr.go, sim/vfr.go, sim/spawn.go, sim/launch_config.go,
  sim/radio.go). The controller list has a smaller font, names cut short
  rather than running into the frequency, center first and the BNA tower
  (cmd/vice/keyup_controllers.go).
- 2026-12-12 (afternoon): Fixes after testing build C, and checks from
  Sam's OTS rubric. New files sim/keyup_rubric.go (coach checks: safety
  alerts, an altitude below the MVA, a vector off a procedure without an
  altitude, loss of separation, traffic not called, traffic at an airport
  without a tower with an approach clearance, leaving the airspace without
  a handoff, switching before the handoff was accepted) and
  cmd/vice/keyup_controllers.go (a controller list as CRC's, Ctrl+L, with
  the vNAS position names). One pop-up in three flies below the MVA
  (sim/keyup_popup.go). The landline goes to a tower that is waiting for
  an answer or is told "released"/"hold", and otherwise to center; center's
  name and "APREQ" are understood as speech recognition hears them, an
  altitude in words and an approach are restated, center's answers come
  before pilot calls and an old one is dropped (client/keyup_landline.go,
  sim/keyup_center.go, sim/radio.go, sim/state.go). A STARS point out to
  center is refused, as in CRC (sim/handoff.go). "Radar service
  terminated" and "frequency change approved" as they are misheard, "squawk
  VFR" alone ends flight following, "expect further clearance in 10
  minutes", "low altitude alert", an altimeter setting without the word
  "altimeter" (speech/stt/phraseology_keyup.go, sim/keyup_coach.go,
  sim/command_run.go); a pop-up that cancelled IFR on top and is answered
  without "IFR cancellation received" is taken as cancelled, with a hint;
  "VFR070" is VFR/070 in the flight plan window and ALT is wider
  (cmd/vice/keyup_fpwindow.go); a flight following request names only
  airports of the scenario (sim/vfr.go). Changes to sim/sim.go,
  sim/update.go, sim/keyup_uncontrolled.go, cmd/vice/ui.go,
  cmd/vice/config.go and cmd/vice/settings.go hook these in.
- 2026-12-12: Build C, part 1: holds (7110.65 4-6-4). "Expect further
  clearance 1530" (also "EFC 1530") is understood and read back
  (speech/stt/phraseology_keyup.go, sim/keyup_coach.go,
  sim/keyup_uncontrolled.go). A radial or bearing in a spoken hold is
  measured from the fix, so "hold west of X on the 270 radial" is now an
  inbound course of 090 (vice took the radial as the inbound course and held
  on the other side); the direction from the fix decides when the number
  does not fit it, and "on the 090 course inbound" is understood too
  (speech/stt/phraseology_lateral.go, its tests and two corpus files). The
  pilot reads a hold back with its side, radial, leg length and turns
  (nav/maneuver.go, speech/intent_clearance.go). A training hint lists what
  a holding instruction left out: the direction, the expect further
  clearance time and, for a hold that is not published, the radial or
  course; standard values said for nothing ("right turns", "one minute
  legs" at or below 14,000) get a hint as frequency time not needed.
  Build C, part 2: APREQs and point outs to center on the landline
  (client/keyup_landline.go, new file sim/keyup_center.go; hooks in
  sim/keyup_uncontrolled.go, sim/keyup_departure.go, sim/keyup_coach.go,
  sim/radio.go, sim/sim.go and sim/update.go). "Razorback, Nashville
  Approach, APREQ" gets "go for Razorback"; an APREQ is approved (restated
  when the altitude or the fix was understood), answered after "stand by",
  taken with "radar contact" (a training hint if no handoff follows), needs
  a point out first, or is refused. A point out said on the landline is
  approved or refused; one made with STARS is accepted by center, or once
  in twenty refused. Center speaks in its own voice. Also: a heading next to "radar
  service terminated" or "squawk VFR, frequency change approved" for a VFR
  aircraft is a misheard word and is dropped (sim/keyup_popup.go); Ctrl+M,
  and a checkbox in Settings, show and hide the MVA map (stars/commands.go,
  stars/keyup_tdm.go, stars/ui.go, platform/keymouse.go); "VFR/" can be typed in front of an
  altitude in the flight plan window (cmd/vice/keyup_fpwindow.go); a "Pop-up
  & VFR practice" mode in the traffic panel (cmd/vice/keyup_traffic.go).
- 2026-12-10 (night): The last of build B. The traffic panel's modes set
  aircraft an hour ("Only BNA", "OTS", "Satellite training") instead of
  multiples of the scenario's rates (cmd/vice/keyup_traffic.go). Pop-ups
  and flight following requests come at least two minutes apart, only
  from aircraft still 20 nm or more from their destination, and flight
  following only from aircraft with Mode C (sim/vfr.go,
  sim/keyup_popup.go). A pilot call made ready before a pause or a
  fast-forward is made again if it no longer says what the pilot would say
  now (sim/radio.go, sim/sim.go). The pilot asks for a fix to be spelled
  after missing it twice, and "at" ends a spelling
  (sim/keyup_uncontrolled.go, speech/stt/names.go). "Proceed on course"
  and "resume own navigation" send a VFR aircraft direct to its field; a
  center VFR aircraft's flight plan shows a VOR and its destination as its
  route; a VFR aircraft asks for the tower only a minute after radar
  contact, and a pop-up not yet cleared never does
  (sim/keyup_centervfr.go).
- 2026-12-10 (evening): Fixes after testing all of build B. Speech
  recognition: the airports in and around the TRACON by the names
  controllers use (new speech/stt/keyup_airports.go, speech/stt/names.go),
  "cleared to X via ..." is a clearance limit and never a direct to X
  (speech/stt/phraseology_keyup.go), "stand by" gets no answer, "the field
  is at your seven o'clock, about a mile" is understood, and all approaches
  of an airport without an active runway can be expected
  (speech/stt/context.go). A pilot asks when the clearance limit is another
  airport than his destination (sim/keyup_popup.go,
  sim/keyup_departure.go). Route fixes also come from an unassociated
  plan with the callsign, and a fix that is not understood is written to
  the log with the fixes speech recognition knew (sim/keyup_sttfixes.go,
  sim/keyup_uncontrolled.go). "Nine approach" counts as Nashville for the
  coach (sim/keyup_coach.go). The flight plan window makes up no route for
  a pop-up or from approach fixes, and keeps a VFR plan VFR when ALT is
  left empty (cmd/vice/keyup_fpwindow.go, sim/state.go). A digit and a
  click on any track sets its leader line (stars/commands.go). One
  "Traffic" panel with a line per kind of traffic in aircraft an hour,
  each with a checkbox; vice's own tables under "Advanced"
  (cmd/vice/keyup_traffic.go, launchcontrol.go, simconfig.go). A KeyUp VFR
  aircraft off the frequency flies to its field itself; a pop-up that
  cancelled IFR on top is no longer an IFR arrival (sim/keyup_centervfr.go,
  sim/keyup_popup.go).
- 2026-12-10: The rest of build B, and a second round of fixes after
  testing it. VFR aircraft on flight following with ZME are handed off to
  the TRACON on the way to a satellite and check in "..., 5,500, VFR to
  ..." (new sim/keyup_centervfr.go; the overlay's "VFRFF" flow; a hook in
  sim/spawn_inbound.go). VFR aircraft on flight following to Smyrna, John
  Tune or Nashville ask to go to the tower a few miles out, and the coach
  says so if they are still on the approach frequency close in; they read
  back a pattern entry ("enter left downwind runway three two", "make
  straight in runway two"), and the coach gives a tip when one goes to
  the tower without one. VFR
  overflights come down to their field once they are off the frequency
  and leave the sim there. One pop-up in four only wants IFR to get
  through the clouds and cancels on top; "IFR cancellation received" makes
  it VFR again (sim/keyup_popup.go, sim/radio.go). Pop-ups go mostly to
  the TRACON's own airports, give their position from those airports
  only, always have Mode C, and are never asked to fly flight following
  as well (sim/vfr.go). "Via radar vectors" with a fix that was not
  understood makes the pilot ask for the routing again
  (speech/stt/phraseology_keyup.go, sim/keyup_departure.go). A "Center VFR
  on flight following" rate in the training traffic panel. The "Show
  unsupported scenarios" setting has its own "KeyUp" section in the
  settings window (cmd/vice/settings.go).
- 2026-12-10: Fixes after testing build B. Pop-ups are aircraft of their
  own (sim/keyup_popup.go): VFR aircraft that come into the TRACON from
  outside, 42 nm from the main airport, flying toward a field outside,
  a satellite or (seldom) the main airport at a VFR cruising altitude, or
  VFR aircraft that just took off from a satellite; each calls two to five
  minutes later, once it is in the flight following airspace. A VFR
  aircraft on flight following to an airport answers "airport in sight"
  and "report the field in sight" (sim/sighting.go) and "squawk VFR,
  frequency change approved" ends flight following like "radar service
  terminated" (sim/command_run.go). IFR arrivals that landed at an airport
  without a tower stay in top-down mode until they cancel (sim/state.go).
  A "KeyUp training traffic" panel in the new-sim dialog and the launch
  control window (cmd/vice/keyup_traffic.go, simconfig.go, launchcontrol.go,
  launchrates.go) sets the main airport's IFR and VFR departures, the
  satellites' IFR and VFR departures, flight following and pop-up rates,
  with "OTS settings" and "Satellite training" buttons. The scenario list
  shows only facilities KeyUp supports (BNA), unless "Show unsupported
  scenarios" is set (client/keyup_scenarios.go, client/connectmgr.go,
  cmd/vice/config.go, main.go, settings.go). Speech: "go ahead with the
  request", "say request", "say intentions", "frequency approved", more
  ways of hearing "radar service terminated", and traffic "a mile" away
  (speech/stt/phraseology_keyup.go, speech/stt/traffic.go). Smaller
  markers; a VFR flight plan's altitude stays empty; direct-to requests
  come two minutes after radar contact; no clearance questions or vector
  hint for a clearance in the air (sim/keyup_departure.go,
  sim/keyup_coach.go, stars/keyup_markers.go, cmd/vice/keyup_fpwindow.go).
  README: a KeyUp section.
- 2026-12-10: Build B: pop-up IFR requests and changes to VFR flight
  following (new sim/keyup_popup.go; hooks in sim/keyup_uncontrolled.go,
  sim/keyup_coach.go, sim/radio.go, sim/sim.go, sim/launch_config.go,
  cmd/vice/launchrates.go, cmd/vice/keyup_traffic.go). A VFR aircraft in
  the flight following airspace calls with its position "with a pop-up IFR
  request"; after "go ahead with the request" it gives destination,
  altitude, type and equipment suffix; "are you able to maintain your own
  terrain and obstruction clearance until reaching ..." is answered (three
  in four can), "maintain VFR at or above ..." and "advise upon reaching
  ..." are flown and reported; "cleared to ... via ... climb and maintain
  ..." makes it IFR. The coach checks a climb below the MVA without the
  terrain question and the flight plan against the request. Flight
  following requests give the position first and destination, altitude and
  type after "go ahead"; one in six pilots cancels flight following
  himself; the coach asks for "radar service terminated" when flight
  following ends. A "Pop-up IFR request rate" in the launch window (two an
  hour by default; the presets set it with the flight following rate).
  ".find <fix>" shows a blinking marker for five seconds
  (stars/keyup_markers.go). "... airspace 270 frequency change approved"
  is heard whole (speech/stt/phraseology_keyup.go). The RTE and RMK text
  sits 5 px under the top of its box, as in CRC.
- 2026-12-09: IFR departures from airports without a tower, as in a ZME
  OTS (sim/keyup_departure.go; hooks in sim/keyup_uncontrolled.go,
  sim/spawn_departures.go, sim/radio.go, sim/state.go, sim/keyup_coach.go,
  speech/stt/phraseology_keyup.go and phraseology_radio.go). A departure
  held for release asks for its IFR clearance on the ground instead of
  appearing in a list. "Clearance on request", the clearance (cleared to,
  as filed / radar vectors / direct, maintain, departure frequency,
  squawk, hold for release), "advise ready", the pilot's ready call with
  the runway, the release with the void time and "upon entering
  controlled airspace fly heading", and the airborne call are spoken and
  read back; the pilot asks for what a clearance leaves out of CRAFT and
  for a missing void time. "Radar contact" is a command (RCT).
- 2026-12-09: Top-down mode (Ctrl+T, stars/keyup_tdm.go, platform/keymouse.go,
  stars/commands.go, stars/radar.go) shows those departures on the ground;
  Ctrl+Shift+click on a target starts a track, with a waiting flight plan
  of the same ACID if there is one.
- 2026-12-09: Fourth round of fixes after testing build A. A clearance's
  readback starts with "cleared to <destination>", from the flight plan
  when the limit was not understood, and an uncontrolled departure sent to
  the advisory frequency without it still calls ready
  (sim/keyup_departure.go). "Number one and ready" without "advise when",
  "say out your passing" / "out of passing" (speech/stt/phraseology_keyup.go).
  The pilot asks for a direct after two minutes. Smaller scope markers
  (stars/keyup_markers.go). The flight plan window's field text is centered
  in its fields and the beacon code under its label.
- 2026-12-09: Third round of fixes after testing build A. KeyUp's
  handling of commands comes before vice's, so that "maintain 3000" in a
  clearance on the ground is the altitude to maintain and is not flown
  (sim/command_parser.go); "radar vectors X then as filed" is read back
  whole; more ways of hearing the void time ("for/four is not off",
  "above") and "VOR" after a fix ("cleared direct", "V O R", "for")
  (speech/stt/phraseology_keyup.go). Satellite departures are seen on the
  scope from takeoff (sim/nas.go). A departure still not flying toward its
  next fix four minutes after takeoff asks for a direct; one still not
  handed off at 15,000 asks about center, with a coach tip
  (sim/keyup_departure.go, sim/radio.go). The pilot no longer asks "confirm
  this is Nashville Approach?" or about a vector's purpose; those are coach
  hints only (sim/keyup_coach.go), and the coach window shows a line
  between hints and no times. A click on a track in beacon mismatch does
  nothing, as in CRC (stars/cmdslew.go). Ctrl+F8 shows and hides the DCB
  and Ctrl+F9 starts the range ring spacing, as in CRC, with a "Show DCB"
  setting (stars/commands.go, stars/ui.go). CRC's scope markers: ".ff",
  ".marker", ".markers" and ".nomarkers" (stars/keyup_markers.go,
  stars/stars.go). The flight plan window's field text is 14 px and its
  labels, title and Amend 12 px, its fields as tall as CRC's, in CRC's
  blue.
- 2026-12-09: Second round of fixes after testing build A. Speech
  recognition hears every fix of an aircraft's filed route within 250 nm
  and the VORs within 60 nm (sim/keyup_sttfixes.go, sim/state.go), so that
  "radar vectors Mystic", "direct MYS" spelled and "direct Shelbyville VOR"
  are understood. On the ground: a heading with the release ("fly heading
  280") is the heading upon entering controlled airspace, "then ...
  maintain" an altitude, "release for departure", "void if not up/of by",
  "no later than ... minutes", "upon entering control airspace 270"; a
  pilot who did not understand part of the transmission, or has no void
  time, stays on the frequency instead of following "frequency change
  approved", and changes once the rest is settled (sim/keyup_departure.go,
  sim/command_run.go). A departure still on its heading four minutes after
  takeoff asks for a direct (sim/radio.go). The departure call comes a
  little earlier. Coach hints have a window of their own
  (cmd/vice/keyup_coach.go, cmd/vice/messages.go, cmd/vice/ui.go,
  cmd/vice/config.go). The flight plan window's text is larger and of the
  lighter blue of the field being typed in; Create fills in a plan of the
  same ACID that a started track made instead of failing on a duplicate.
- 2026-12-09: Fixes after testing build A. The landline is separate from
  the pilots' speech recognition (client/keyup_landline.go, client/stt.go,
  client/client.go): "released" / "hold for release" go to the tower's
  waiting request, the callsign optional with one request. Uncontrolled
  departures: never in the SAT COORD list, no automatic track (sim/nas.go;
  Ctrl+Shift+click), the departure call made once airborne, commands that
  are no part of the clearance not flown on the ground, "expect ... after
  departure", "void" misheard, a spelled fix after "radar vectors", a turn
  direction with the release heading, CRAFT checked without "cleared to".
  "Direct <fix> VOR". Coach altitude and heading checks for all
  departures. Top-down data blocks show the waiting flight plan's
  destination and type. The flight plan window is sized as CRC's (16 px)
  and its fields are real text fields, centered, with selection and
  Ctrl+C. "Smyrna" is said "Smeerna".
- 2026-12-09: Releases asked for by the towers of satellites over the
  landline (sim/keyup_departure.go; sim/radio.go, sim/spawn_departures.go):
  the tower asks in its own voice, "released" / "hold for release" are
  answered with "rolling" / "holding" and the tower's operating initials.
  A second push-to-talk key for the landline (cmd/vice/ui.go,
  settings.go, config.go) holds the pilots' calls while it is down.
- 2026-12-09: Top-down mode as CRC's (stars/keyup_tdm.go, stars.go, ssa.go,
  ui.go): ground targets are data blocks only (ID; destination or beacon
  code and type) with a leader line, dragged with the left button,
  Ctrl+click for the flight plan; "TDM" in the SSA; a setting in the
  Settings window.
- 2026-12-09: Coach for departures from airports without a tower: altitude
  asked when already reported, climb before the readout was verified, a
  departure still on its release heading two minutes after radar contact,
  and an approach clearance at the airport while a released departure is
  not yet radar identified (one in, one out).
- 2026-12-09: Traffic mix presets in the launch control window
  (cmd/vice/keyup_traffic.go): "OTS realistic" and "Satellite training".
  NetJets (EJA) and Flexjet (LXJ) in resources/openscope-airlines.json and
  sayairline.json.
- 2026-12-09: Flight plan window no smaller than CRC's, with room after
  BCN.
- 2026-12-08: The main window shows the KeyUp icon (platform/glfw). On the
  ground, "IFR cancellation received" (with "frequency change approved") is
  all the pilot needs (7110.65 5-1-9: radar service ends with the landing);
  "squawk VFR" heard alone after an airborne cancellation counts as "radar
  service terminated". The coach's facility check is less strict and uses
  the same name as the pilot; "affirmative, you're talking to Nashville
  Approach" gets a roger. "We have the weather at Murfreesboro".
- 2026-12-08: Placeholder KeyUp icon (a radar antenna patch) in place of the
  vice icon: cmd/vice/icons/windows/*.png, cmd/vice/icons/generic/*.png, source
  cmd/vice/icons/generic/keyup-icon.svg.
- 2026-12-08: Windows (Settings, Messages, Launch Control and the rest) stay
  inside the main window as in CRC; one dragged outside it becomes its own
  window without a taskbar button (cmd/vice/ui.go). A pilot who asked for
  the purpose of a vector acknowledges the answer ("vector for spacing")
  (speech/stt/phraseology_lateral.go).
- 2026-12-08: KeyUp coach (sim/keyup_coach.go, hooked into
  sim/command_run.go): for spoken transmissions, the pilot asks about what
  was left out and a hint is posted: the purpose of the first vector off the
  route (7110.65 5-6-2), the facility name on the first transmission to an
  aircraft (2-4-8), and for an approach clearance on a vector the position
  from a fix on the final approach course and an altitude until established
  (5-9-4). The question comes at the end of the full readback, after the
  callsign (sim/radio.go).
- 2026-12-08: An IFR arrival to an airport without a tower that is close in
  and not yet released asks to switch to advisory, not to tower. An aircraft
  on the ground waiting to cancel IFR is no longer shown on the scope (below
  radar coverage) but can still be answered (sim/state.go, stars/radar.go). A
  go-around before the cancellation starts the arrival over
  (sim/goaround.go). The abbreviated callsign pilots use is "November" and
  the last three.
- 2026-12-08: RNAV approaches with a hold in lieu of a procedure turn at an
  initial approach fix that no other one feeds are treated as having a TAA
  straight-in area: an aircraft that comes to the fix from within 90 degrees
  of the final course does not fly the hold (aviation/db/keyup_taa.go,
  aviation/db/arinc424_procs.go).
- 2026-12-08: "Advise when you have the weather and approach request": the
  pilot calls back with the weather and an approach request (or has it
  already). A pilot released to the advisory frequency in VMC may cancel IFR
  right away in the readback; one that cancels in the air says so. The
  readback of "radar service terminated" always includes "squawk VFR". "November"
  and the last three characters are understood as an abbreviated callsign,
  and once the controller has abbreviated a GA callsign the pilot uses the
  abbreviated form when calling too (AIM 4-2-4). Files: sim/radio.go,
  speech/intent_clearance.go, speech/telephony.go, speech/stt/context.go.
- 2026-12-08: In STARS, the Delete key followed by a click on an aircraft
  deletes it (stars/commands.go). Arrivals to an airport other than the
  facility's own say where they are landing when they check in ("at six
  thousand, inbound Portland").
  Asked for their approach request, pilots ask for an ILS or RNAV approach
  more often and a visual about one time in six (sim/approach.go).
  The SSA altimeter list shows an airport without a weather report of its
  own with the altimeter setting of the nearest airport that has one
  (stars/keyup_ssa.go, stars/ssa.go).
- 2026-12-08: Flight plan window laid out like CRC's Flight Plan Editor
  (cmd/vice/keyup_fpwindow.go, scope/keyup_fpwindow.go,
  sim/keyup_flightplan.go; hooks in sim/flightplan.go, stars/commands.go,
  cmd/vice/ui.go and cmd/vice/config.go). Ctrl+click on a track opens it:
  AID, CID and BCN are shown, the button next to BCN gives the plan a new
  beacon code; TYP, EQ, DEP, DEST, SPD, ALT ("VFR/045" for VFR), RTE and RMK
  can be edited, values centered as in CRC. Amend (or Enter) changes the
  flight plan (the strip) only; an aircraft without one gets an empty plan
  that Create makes as it is, with a beacon code. IFR arrivals whose plan
  only has "/. STAR" are shown a made-up route (VORs between the airports,
  the entry fix, the STAR) and a cruise altitude for their type and
  distance by the hemispheric rule instead of the altitude they come in at;
  plans without an equipment suffix show one by aircraft type. Fields take
  only what CRC takes (ALT: three digits, or VFR/ and three digits), and a
  new destination also changes the arrival's destination in its datablock.
  One window,
  resizable, whose position and size are kept. Ctrl+click no longer
  highlights a track (the middle button still does), and the aircraft
  information box shown while paused is removed. FlightPlan has a Remarks
  field and FlightPlanSpecifier sets the departure and arrival airports,
  cruise speed, route and remarks.
- 2026-12-08: Altimeter setting for arrivals (7110.65 4-7-10), in
  sim/keyup_altimeter.go with hooks in sim/keyup_coach.go,
  sim/command_run.go and sim/radio.go. Arrivals report the ATIS of their
  destination 60% of the time (vice: 85%), never at airports without a
  tower. When one that didn't is not given the altimeter setting on the
  first transmission, the pilot asks for it and the coach gives a hint; a
  setting other than the destination's (or, for airports without a tower,
  the facility airport's) gets a hint. A setting the pilot asked for is read
  back. "Affirm(ative)" alone answers the pilot's question whether this is
  the facility; "the altimeter is ..." and "Nashville" heard as
  "departing" or "national" are understood. An altimeter setting is a
  command (ALTM, speech/stt/phraseology_radio.go and phraseology_keyup.go)
  so that it is understood when it is all that is said.
- 2026-12-08: The Daher Kodiak 100 has its ICAO designator KODI instead of
  K100 (resources/openscope-aircraft.json, openscope-airlines.json,
  sayactype.json). The voice says Lafayette (3M7) as it is said in
  Tennessee, "luh-FAY-it" (speech/tts/keyup_respell.go, speech/tts/engine.go).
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
