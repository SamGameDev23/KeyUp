// util/keyup_release.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package util

// KeyUp: the releases of KeyUp on GitHub, for its updater
// (cmd/vice/keyup_update.go). A build knows the commit it was made from, and
// so does a release.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

// KeyUpUpdateFile is the installer that updates a KeyUp that is there.
const KeyUpUpdateFile = "KeyUp-Update.exe"

var keyUpReleaseURL = "https://api.github.com/repos/SamGameDev23/KeyUp/releases/latest"

// KeyUpRelease is a published release.
type KeyUpRelease struct {
	TagName string    `json:"tag_name"`
	Name    string    `json:"name"`
	Body    string    `json:"body"`
	Page    string    `json:"html_url"`
	Commit  string    `json:"target_commitish"`
	Created time.Time `json:"created_at"` // the time of its commit
	Assets  []struct {
		Name   string `json:"name"`
		Size   int64  `json:"size"`
		Digest string `json:"digest"`
		URL    string `json:"browser_download_url"`
	} `json:"assets"`
}

// KeyUpBuild is the commit this KeyUp was made from, and its time.
func KeyUpBuild() (revision string, at time.Time, err error) {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" {
				revision = s.Value
			}
		}
	}
	at, err = buildTime()
	return
}

// newerThan reports whether the release is of a later commit.
func (r *KeyUpRelease) newerThan(revision string, at time.Time) bool {
	return r.Commit != revision && r.Created.After(at)
}

// KeyUpNewerRelease returns the last release if it is newer than this KeyUp,
// and nil if there is none.
func KeyUpNewerRelease(ctx context.Context) (*KeyUpRelease, error) {
	revision, at, err := KeyUpBuild()
	if err != nil {
		return nil, err // built by hand: there is nothing to compare with
	}
	rq, err := http.NewRequestWithContext(ctx, http.MethodGet, keyUpReleaseURL, nil)
	if err != nil {
		return nil, err
	}
	rq.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(rq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil // nothing released yet
	} else if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("releases: %s", resp.Status)
	}
	var r KeyUpRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
		return nil, err
	}
	if !r.newerThan(revision, at) {
		return nil, nil
	}
	return &r, nil
}

// Download gets the update installer of a release into dir, and checks that it is
// whole. progress is called with how much there is, from 0 to 1.
func (r *KeyUpRelease) Download(ctx context.Context, dir string, progress func(float32)) (string, error) {
	for _, a := range r.Assets {
		if a.Name != KeyUpUpdateFile {
			continue
		}
		if u, err := url.Parse(a.URL); err != nil || u.Scheme != "https" || u.Host != "github.com" {
			return "", errors.New("the update is not on GitHub")
		}
		rq, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
		if err != nil {
			return "", err
		}
		resp, err := http.DefaultClient.Do(rq)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("download: %s", resp.Status)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		path := filepath.Join(dir, KeyUpUpdateFile)
		if err := saveChecked(path, resp.Body, a.Size, a.Digest, progress); err != nil {
			os.Remove(path)
			return "", err
		}
		return path, nil
	}
	return "", errors.New("this release has no " + KeyUpUpdateFile)
}

// saveChecked writes a download, and fails if it has another size or another
// SHA-256 than GitHub says it has.
func saveChecked(path string, from io.Reader, size int64, digest string, progress func(float32)) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	sum, n, buf := sha256.New(), int64(0), make([]byte, 128*1024)
	for {
		k, rerr := from.Read(buf)
		if k > 0 {
			if n += int64(k); n > size {
				f.Close()
				return errors.New("the download is not what it should be")
			}
			sum.Write(buf[:k])
			if _, err := f.Write(buf[:k]); err != nil {
				f.Close()
				return err
			}
			progress(float32(n) / float32(max(size, 1)))
		}
		if rerr == io.EOF {
			break
		} else if rerr != nil {
			f.Close()
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	want, ok := strings.CutPrefix(digest, "sha256:")
	if n != size || !ok || !strings.EqualFold(want, hex.EncodeToString(sum.Sum(nil))) {
		return errors.New("the download is not whole")
	}
	return nil
}
