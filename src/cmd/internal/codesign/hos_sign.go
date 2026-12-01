// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux || openharmony

// HarmonyOS ELF code signing.
//
// OpenHarmony (HarmonyOS) enforces an execution policy on writable
// filesystems; on the devices tested even a signed ELF is refused under an
// app's data directory or /data/local/tmp. The signature is produced by
// binary-sign-tool, which ships with the OHOS SDK (device-side, found through
// PATH; host-side it is toolchains/lib/binary-sign-tool.jar).
//
// This package carries the device-side half: the host-side half is a shell
// script (misc/openharmony/sign.sh) because it needs a JVM and an SDK path.
//
// The split identity matters here: on a HarmonyOS host runtime.GOOS is
// "linux", and neither runtime.GOOS nor build tags can distinguish a
// HarmonyOS device from a Linux box. utsname.sysname is the only stable
// signal, so HostIsHarmonyOS asks it once and caches the answer.

package codesign

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
)

// harmonyOSSysname is the utsname.sysname value reported by the HarmonyOS
// kernel. Plain Linux reports "Linux"; OpenHarmony systems running on the
// Linux kernel also report "Linux" and do not require code signing, so they
// are deliberately not matched.
const harmonyOSSysname = "HarmonyOS"

// hostIsHarmonyOS reports whether this process runs on a HarmonyOS host.
var hostIsHarmonyOS = sync.OnceValue(func() bool {
	var uts syscall.Utsname
	if err := syscall.Uname(&uts); err != nil {
		return false
	}
	return int8Str(uts.Sysname[:]) == harmonyOSSysname
})

// HostIsHarmonyOS reports whether the current process is running on a
// HarmonyOS host. The self-hosted toolchain carries a "linux" GOOS label, so
// runtime.GOOS and build tags cannot tell the two hosts apart.
func HostIsHarmonyOS() bool { return hostIsHarmonyOS() }

// inAppSandbox reports whether the process runs inside an OpenHarmony
// application sandbox. /data/storage/el2/base exists only within an app's
// mount namespace; in an hdc shell (the developer view of the device) it does
// not, and writable scratch space lives under /data/local/tmp instead.
var inAppSandbox = sync.OnceValue(func() bool {
	fi, err := os.Stat("/data/storage/el2/base")
	return err == nil && fi.IsDir()
})

// InAppSandbox reports whether the process runs inside an OpenHarmony
// application sandbox. Callers need this to decide how to treat a signing
// failure: in the sandbox an unsigned binary cannot run at all, while in an
// hdc shell development environment the requirement depends on the device
// build (commercial devices also reject unsigned binaries under
// /data/local/tmp; emulators accept them).
func InAppSandbox() bool { return inAppSandbox() }

// SignElf signs an ELF file in place with binary-sign-tool in self-sign mode,
// then makes it executable (the tool does not preserve the mode).
//
// On a non-HarmonyOS host it is a no-op. Callers decide whether a failure is
// fatal; SignElf itself returns an error if the tool is missing or fails.
func SignElf(path string) error {
	if !HostIsHarmonyOS() {
		return nil
	}
	tool, err := exec.LookPath("binary-sign-tool")
	if err != nil {
		return fmt.Errorf("sign %s: binary-sign-tool not found in PATH: %w", path, err)
	}
	cmd := exec.Command(tool, "sign", "-inFile", path, "-outFile", path, "-selfSign", "1")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("sign %s: binary-sign-tool failed: %w\n%s", path, err, out)
	}
	if err := os.Chmod(path, 0o770); err != nil {
		return fmt.Errorf("sign %s: chmod: %w", path, err)
	}
	return nil
}

// int8Str converts a fixed-size int8 array from utsname to a string,
// truncating at the first NUL byte.
func int8Str(b []int8) string {
	s := make([]byte, 0, len(b))
	for _, c := range b {
		if c == 0 {
			break
		}
		s = append(s, byte(c))
	}
	return string(s)
}
