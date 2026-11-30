// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import "testing"

func TestTLSModelFor(t *testing.T) {
	for _, goarch := range []string{"arm64", "amd64"} {
		if got := tlsModelFor("openharmony", goarch); got != "GD" {
			t.Errorf("tlsModelFor(openharmony, %s) = %q, want %q", goarch, got, "GD")
		}
	}

	// Every other target keeps the TLS model its own loader expects. Forcing
	// GD there changes the runtime of platforms this fork does not own.
	for _, goos := range []string{"linux", "android", "freebsd", "darwin", "windows"} {
		for _, goarch := range []string{"arm64", "amd64"} {
			if got := tlsModelFor(goos, goarch); got != "" {
				t.Errorf("tlsModelFor(%s, %s) = %q, want %q", goos, goarch, got, "")
			}
		}
	}
	if got := tlsModelFor("openharmony", "386"); got != "" {
		t.Errorf("tlsModelFor(openharmony, 386) = %q, want %q", got, "")
	}
}
