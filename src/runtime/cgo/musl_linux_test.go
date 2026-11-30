// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux

package cgo

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// glibc only defines __GLIBC__ once one of its headers has been included, so
// x_cgo_is_musl has to look at <features.h> before deciding; without that,
// every libc reads as musl. Compile the real file with the host C compiler
// and compare what it reports with the libc that compiler targets.
func TestXCgoIsMusl(t *testing.T) {
	cc := strings.Fields(os.Getenv("CC"))
	if len(cc) == 0 {
		cc = []string{"gcc"}
	}
	if _, err := exec.LookPath(cc[0]); err != nil {
		t.Skipf("no host C compiler: %v", err)
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(cc[0], append(cc[1:], args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", cc[0], args, err, out)
		}
		return string(out)
	}

	// glibc and uClibc identify themselves in <features.h>; nothing else does.
	macros := run("-E", "-dM", "-include", "features.h", "-x", "c", os.DevNull)
	want := "1"
	if bytes.Contains([]byte(macros), []byte("__GLIBC__")) || bytes.Contains([]byte(macros), []byte("__UCLIBC__")) {
		want = "0"
	}

	dir := t.TempDir()
	main := filepath.Join(dir, "main.c")
	src := "#include <stdio.h>\nint x_cgo_is_musl(void);\n" +
		"int main(void) { printf(\"%d\\n\", x_cgo_is_musl()); return 0; }\n"
	if err := os.WriteFile(main, []byte(src), 0666); err != nil {
		t.Fatal(err)
	}
	prog := filepath.Join(dir, "a.out")
	run("-o", prog, main, "gcc_musl_linux.c")
	out, err := exec.Command(prog).Output()
	if err != nil {
		t.Skipf("cannot run %s output here: %v", cc[0], err)
	}
	if got := strings.TrimSpace(string(out)); got != want {
		t.Errorf("x_cgo_is_musl() = %s, want %s for this C library", got, want)
	}
}
