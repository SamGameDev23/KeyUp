// util/keyup_release_test.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package util

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKeyUpReleaseNewer(t *testing.T) {
	at := time.Date(2027, 1, 1, 20, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		commit  string
		created time.Time
		want    bool
	}{
		{"bbb", at.Add(time.Hour), true},
		{"aaa", at.Add(time.Hour), false}, // this very build, released later
		{"bbb", at.Add(-time.Hour), false},
		{"bbb", at, false},
	} {
		r := KeyUpRelease{Commit: tc.commit, Created: tc.created}
		if got := r.newerThan("aaa", at); got != tc.want {
			t.Errorf("%s %v: newer %v, want %v", tc.commit, tc.created, got, tc.want)
		}
	}
}

func TestKeyUpSaveChecked(t *testing.T) {
	const data = "an installer"
	sum := sha256.Sum256([]byte(data))
	digest := "sha256:" + hex.EncodeToString(sum[:])
	path := filepath.Join(t.TempDir(), KeyUpUpdateFile)
	for _, tc := range []struct {
		name, data, digest string
		size               int64
		ok                 bool
	}{
		{"whole", data, digest, int64(len(data)), true},
		{"cut short", data[:5], digest, int64(len(data)), false},
		{"too long", data + "!", digest, int64(len(data)), false},
		{"changed", "an INstaller", digest, int64(len(data)), false},
		{"no digest", data, "", int64(len(data)), false},
	} {
		last := float32(0)
		err := saveChecked(path, strings.NewReader(tc.data), tc.size, tc.digest, func(p float32) { last = p })
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.name, err)
		}
		if tc.ok && last != 1 {
			t.Errorf("%s: progress ended at %v", tc.name, last)
		}
	}
}
