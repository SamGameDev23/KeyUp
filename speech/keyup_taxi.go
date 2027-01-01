// speech/keyup_taxi.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package speech

import (
	"strings"

	"github.com/mmp/vice/rand"
)

// TaxiwaySnippetFormatter formats taxiways, separated by spaces: "J M1" is
// "juliet, mike one". Anything that isn't a taxiway's name is said as it is.
type TaxiwaySnippetFormatter struct{}

func isTaxiway(s string) bool {
	letters := strings.TrimRight(s, "0123456789")
	return len(letters) >= 1 && len(letters) <= 2 && strings.ToUpper(letters) == letters &&
		!strings.ContainsFunc(letters, func(r rune) bool { return r < 'A' || r > 'Z' })
}

func (TaxiwaySnippetFormatter) Written(arg any) (string, error) {
	s, err := stringArg(arg)
	if err != nil {
		return "", err
	}
	if f := strings.Fields(s); len(f) > 1 && isTaxiway(f[0]) {
		return strings.Join(f, ", "), nil
	}
	return s, nil
}

func (TaxiwaySnippetFormatter) Spoken(r *rand.Rand, arg any) (string, error) {
	s, err := stringArg(arg)
	if err != nil {
		return "", err
	}
	var out []string
	for _, t := range strings.Fields(s) {
		if !isTaxiway(t) {
			return s, nil
		}
		var say []string
		for _, ch := range t {
			if ch >= '0' && ch <= '9' {
				say = append(say, sayDigit(int(ch-'0')))
			} else {
				say = append(say, spokenLetters[string(ch)])
			}
		}
		out = append(out, strings.Join(say, " "))
	}
	return strings.Join(out, ", "), nil
}
