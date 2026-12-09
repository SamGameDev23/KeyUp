// speech/tts/keyup_respell.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package tts

import "regexp"

// keyUpRespellings are words the voice says wrong, spelled the way they
// are said locally. Only what is spoken changes; the text that is shown
// and that speech recognition matches stays the same.
var keyUpRespellings = []struct {
	re  *regexp.Regexp
	say string
}{
	// Lafayette, Tennessee (3M7) is "luh-FAY-it", not "lah-fee-ET".
	{regexp.MustCompile(`(?i)\blafayette\b`), "luh fay it"},
	// Smyrna (MQY), as said in ZME: "Smeerna".
	{regexp.MustCompile(`(?i)\bsmyrna\b`), "smeerna"},
}

// keyUpRespell returns text with the respellings applied.
func keyUpRespell(text string) string {
	for _, r := range keyUpRespellings {
		text = r.re.ReplaceAllString(text, r.say)
	}
	return text
}
