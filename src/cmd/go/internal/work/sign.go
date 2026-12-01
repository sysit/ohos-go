// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"cmd/go/internal/cfg"
	"cmd/internal/codesign"
)

// HarmonyOS enforces an execution policy on writable filesystems: on the
// devices tested, a binary under an app's data directory or /data/local/tmp
// is refused even when it is signed. Signing is still needed by domains that
// check the signature (and by HAP content), so two signing paths exist:
//
//   - On a HarmonyOS host (a self-hosted toolchain, or the toolchain running
//     in an hdc shell) codesign.SignElf calls the device's binary-sign-tool.
//   - On a cross-compiling host, GOOHOS_SIGN=1 makes the go command run the
//     OHOS SDK's host-side binary-sign-tool.jar (a JVM program) over the
//     linked output. This does NOT unlock a commercial device's sh domain:
//     it refuses to exec any file under /data/local/tmp, signed or not (see
//     docs/go-upgrade-guide.md §4.5).
//
// Signing happens after updateBuildID, so the signature covers the final
// build ID and does not need the ".codesign" exclusion that a link-time
// signature would.

// signOutput signs a freshly linked openharmony binary, if signing is
// configured for this build.
func (b *Builder) signOutput(target string) error {
	if cfg.Goos != "openharmony" || target == "" {
		return nil
	}
	if codesign.HostIsHarmonyOS() {
		err := codesign.SignElf(target)
		if err == nil {
			return nil
		}
		if codesign.InAppSandbox() {
			// Inside an app sandbox an unsigned binary cannot run at all.
			return err
		}
		// In an hdc shell (developer view) the requirement depends on the
		// device build: commercial devices also refuse unsigned binaries
		// under /data/local/tmp, emulators run them. A warning beats
		// failing every build on a host without the SDK tools.
		fmt.Fprintf(os.Stderr, "go: warning: %v\n", err)
		return nil
	}
	if !signRequested() {
		return nil
	}
	return hostSign(target)
}

// signRequested reports whether the user asked for host-side signing.
func signRequested() bool {
	switch strings.ToLower(os.Getenv("GOOHOS_SIGN")) {
	case "", "0", "false", "no", "off":
		return false
	}
	return true
}

// hostSign signs an ELF file with the OHOS SDK's host-side signing tool.
func hostSign(path string) error {
	jar := os.Getenv("GOOHOS_SIGN_JAR")
	if jar == "" {
		jar = defaultSignJar()
	}
	if jar == "" {
		return fmt.Errorf("GOOHOS_SIGN is set but binary-sign-tool.jar was not found; set GOOHOS_SIGN_JAR or OHOS_SDK")
	}
	java := javaCmd()
	if java == "" {
		return fmt.Errorf("GOOHOS_SIGN is set but no java was found; set JAVA_HOME or put java on PATH (DevEco Studio ships one under Contents/jbr)")
	}
	cmd := exec.Command(java, "-jar", jar, "sign", "-selfSign", "1", "-inFile", path, "-outFile", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("signing %s: %v\n%s", path, err, out)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		return err
	}
	return nil
}

// defaultSignJar locates the host-side signing tool. A missing tool is not an
// error until signing is actually requested.
func defaultSignJar() string {
	if sdk := os.Getenv("OHOS_SDK"); sdk != "" {
		p := filepath.Join(sdk, "toolchains", "lib", "binary-sign-tool.jar")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	// DevEco Studio's default SDK location on macOS.
	p := "/Applications/DevEco-Studio.app/Contents/sdk/default/openharmony/toolchains/lib/binary-sign-tool.jar"
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

// javaCmd locates a java executable for the signing tool.
func javaCmd() string {
	if jh := os.Getenv("JAVA_HOME"); jh != "" {
		p := filepath.Join(jh, "bin", "java")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	// Prefer the JBR bundled with DevEco Studio over whatever `java` is on
	// PATH: on macOS /usr/bin/java is a stub that only points at a JDK the
	// user may never have installed, and running it fails the build with a
	// message that has nothing to do with signing.
	p := "/Applications/DevEco-Studio.app/Contents/jbr/Contents/Home/bin/java"
	if _, err := os.Stat(p); err == nil {
		return p
	}
	if p, err := exec.LookPath("java"); err == nil {
		return p
	}
	return ""
}
