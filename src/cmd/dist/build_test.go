// Copyright 2023 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"internal/platform"
	"testing"
)

// TestMustLinkExternal verifies that the mustLinkExternal helper
// function matches internal/platform.MustLinkExternal.
func TestMustLinkExternal(t *testing.T) {
	for _, goos := range okgoos {
		for _, goarch := range okgoarch {
			for _, cgoEnabled := range []bool{true, false} {
				got := mustLinkExternal(goos, goarch, cgoEnabled)
				want := platform.MustLinkExternal(goos, goarch, cgoEnabled)
				if got != want {
					t.Errorf("mustLinkExternal(%q, %q, %v) = %v; want %v", goos, goarch, cgoEnabled, got, want)
				}
			}
		}
	}
}

// TestRaceDetectorSupported verifies that the raceDetectorSupported helper
// function matches internal/platform.RaceDetectorSupported. The two copies
// drifted once: the dist copy said "supported" for openharmony/arm64 while the
// go command's said "not supported", so "dist test" on an OHOS host would have
// registered the whole race suite only to see every case fail to build.
func TestRaceDetectorSupported(t *testing.T) {
	for _, goos := range okgoos {
		for _, goarch := range okgoarch {
			got := raceDetectorSupported(goos, goarch)
			want := platform.RaceDetectorSupported(goos, goarch)
			if got != want {
				t.Errorf("raceDetectorSupported(%q, %q) = %v; want %v", goos, goarch, got, want)
			}
		}
	}
}

func TestRequiredBootstrapVersion(t *testing.T) {
	testCases := map[string]string{
		"1.22": "1.20",
		"1.23": "1.20",
		"1.24": "1.22",
		"1.25": "1.22",
		"1.26": "1.24",
		"1.27": "1.24",
	}

	for v, want := range testCases {
		if got := requiredBootstrapVersion(v); got != want {
			t.Errorf("requiredBootstrapVersion(%v): got %v, want %v", v, got, want)
		}
	}
}
