// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package codesign

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSignElfNonHarmonyOSHost checks the contract callers rely on: on a host
// that is not HarmonyOS, SignElf is a successful no-op and the file is left
// untouched. This is the path every cross-compiling host takes, so a
// regression here would mean "every openharmony build tries to exec
// binary-sign-tool and fails".
func TestSignElfNonHarmonyOSHost(t *testing.T) {
	if HostIsHarmonyOS() {
		t.Skip("running on a HarmonyOS host; the no-op path does not apply")
	}
	if InAppSandbox() {
		t.Fatal("InAppSandbox reports true on a non-HarmonyOS host")
	}
	path := filepath.Join(t.TempDir(), "not-elf")
	content := []byte("this is not an ELF file")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SignElf(path); err != nil {
		t.Fatalf("SignElf on a non-HarmonyOS host: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(content) {
		t.Fatalf("SignElf modified the file on a non-HarmonyOS host")
	}
}
