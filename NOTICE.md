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

- 2026-12-08: Renamed the application to KeyUp (window title, About window,
  executable name) and gave it its own settings folder ("KeyUp") so it does not
  share settings with an installed vice. KeyUp never sends voice recordings or
  flight records to the vice server (the data-sharing dialog and setting are
  removed). Added a GitHub Actions workflow (.github/workflows/trainer.yml) that
  builds a portable Windows version.

Based on vice release 0.15.5 (8 December 2026).
