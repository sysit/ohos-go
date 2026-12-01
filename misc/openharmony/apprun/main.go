// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Command apprun runs a cross-compiled OpenHarmony binary inside an
// application process (the "app domain") instead of in the hdc shell domain.
//
//	apprun [flags] ./prog.test -test.v
//
// Caveat: HarmonyOS 7.0's app domain refuses to exec a binary written to the
// app's data directory, even when the HAP and the binary are signed (verified
// on HED-AL00, 2026-12-01). This tool only works where the policy allows it;
// use misc/openharmony/goprobe to run Go code in-process instead.
//
// The transport is a TCP connection from the app back to this process. The
// app's native module (misc/openharmony/loopbackhap/entry/src/main/cpp/
// apprun.cpp) receives the argv and the ELF over that connection, writes the
// binary under the app's files directory, execs it, and streams stdout/stderr
// back, followed by an exit-status trailer.
//
// The point is the domain: the hdc shell domain (u:r:sh:s0, uid 2000) cannot
// bind loopback ports or read several system paths, while an application
// process (u:r:app:s0, uid 200200xx) can — subject to the exec caveat above.
// See docs/ohos-full-test-plan.md §5.3 and §4.5 of docs/go-upgrade-guide.md.
package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var (
	target   = flag.String("target", envOr("OHOS_TARGET", "127.0.0.1:5555"), "hdc target")
	hdcPath  = flag.String("hdc", envOr("OHOS_HDC", "hdc"), "hdc executable")
	bundle   = flag.String("bundle", "com.9bt.ohosloop", "application bundle name")
	ability  = flag.String("ability", "AppRunAbility", "ability that starts the runner")
	name     = flag.String("name", "", "name of the binary on the device (default: basename)")
	hap      = flag.String("hap", "", "install this HAP before running")
	rport    = flag.Bool("rport", false, "use `hdc rport` for the connection (real device over USB); default is 10.0.2.2 (emulator)")
	hostFlag = flag.String("host", "", "device-side address of this host (overrides the 10.0.2.2 default; mutually exclusive with -rport)")
	sign     = flag.Bool("sign", signDefault(), "self-sign the binary before sending (GOOHOS_SIGN)")
	timeout  = flag.Duration("timeout", 10*time.Minute, "overall timeout")
	debug    = flag.Bool("debug", false, "print the hdc commands")
	systemSh = flag.Bool("system-sh", false, "diagnostic: run /system/bin/sh in the app domain instead of the binary")
)

func signDefault() bool {
	switch strings.ToLower(os.Getenv("OHOS_SIGN")) {
	case "", "0", "false", "no", "off":
		return false
	}
	return true
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: apprun [flags] <host-binary> [args...]\n\nflags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() < 1 && !*systemSh {
		flag.Usage()
		os.Exit(2)
	}
	code, err := run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "apprun: %v\n", err)
		os.Exit(125)
	}
	os.Exit(code)
}

func hdc(args ...string) *exec.Cmd {
	full := append([]string{"-t", *target}, args...)
	cmd := exec.Command(*hdcPath, full...)
	if *debug {
		fmt.Fprintf(os.Stderr, "apprun: hdc %s\n", strings.Join(full, " "))
	}
	return cmd
}

func run() (int, error) {
	bin := flag.Arg(0)
	argv := flag.Args()
	if *systemSh {
		bin = "/system/bin/sh"
		argv = []string{"/system/bin/sh", "-c", "id"}
	}
	if !*systemSh {
		if _, err := os.Stat(bin); err != nil {
			return 0, err
		}
	}
	remoteName := *name
	if *systemSh {
		remoteName = "system-sh"
	} else if remoteName == "" {
		remoteName = filepath.Base(bin)
	}

	if *hap != "" {
		out, err := hdc("install", "-r", *hap).CombinedOutput()
		if err != nil {
			return 0, fmt.Errorf("install %s: %v\n%s", *hap, err, out)
		}
	}

	sendPath := bin
	if *sign {
		signed, cleanup, err := signBinary(bin)
		if err != nil {
			return 0, err
		}
		defer cleanup()
		sendPath = signed
	}
	var payload []byte
	if !*systemSh {
		var err error
		payload, err = os.ReadFile(sendPath)
		if err != nil {
			return 0, err
		}
	}

	// Listen on the host; the device connects back either through hdc's
	// reverse port forwarding (rport) or, on an emulator, via 10.0.2.2.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	host := "10.0.2.2" // emulator NAT address of the host
	if *hostFlag != "" && !*rport {
		host = *hostFlag
	}
	if *rport {
		host = "127.0.0.1"
		if out, err := hdc("rport", fmt.Sprintf("tcp:%d", port), fmt.Sprintf("tcp:%d", port)).CombinedOutput(); err != nil {
			return 0, fmt.Errorf("hdc rport: %v\n%s", err, out)
		}
		defer func() {
			// hdc's fport rm does not always accept the reverse rule string;
			// best effort, and the rule dies with the hdc server anyway.
			hdc("fport", "rm", fmt.Sprintf("tcp:%d tcp:%d", port, port)).Run()
		}()
	}

	// Start the ability; it spawns the native worker, which connects back.
	start := hdc("shell", "aa", "start", "-a", *ability, "-b", *bundle,
		"--ps", "apprunHost", host,
		"--ps", "apprunPort", strconv.Itoa(port),
		"--ps", "apprunName", remoteName)
	if out, err := start.CombinedOutput(); err != nil {
		return 0, fmt.Errorf("aa start: %v\n%s", err, out)
	} else if *debug {
		os.Stderr.Write(out)
	}

	_ = *timeout // the accept timeout below bounds the handshake; the run itself may be long
	type acceptResult struct {
		c   io.ReadWriteCloser
		err error
	}
	ch := make(chan acceptResult, 1)
	go func() {
		c, err := ln.Accept()
		ch <- acceptResult{c, err}
	}()
	var conn io.ReadWriteCloser
	select {
	case r := <-ch:
		if r.err != nil {
			return 0, r.err
		}
		conn = r.c
	case <-time.After(30 * time.Second):
		return 0, errors.New("timed out waiting for the app to connect back (is the HAP installed and does it have INTERNET permission?)")
	}
	defer conn.Close()

	if err := writeFrame(conn, []byte(strings.Join(argv, "\n"))); err != nil {
		return 0, fmt.Errorf("sending argv: %w", err)
	}
	if err := writeFrame(conn, payload); err != nil {
		return 0, fmt.Errorf("sending binary: %w", err)
	}

	out, err := io.ReadAll(conn)
	if err != nil {
		return 0, fmt.Errorf("reading output: %w", err)
	}
	code := 125
	marker := []byte("\x00APPEXIT:")
	if i := lastIndex(out, marker); i >= 0 {
		codeStr := strings.TrimSpace(string(out[i+len(marker):]))
		if c, err := strconv.Atoi(codeStr); err == nil {
			code = c
		}
		out = out[:i]
	}
	os.Stdout.Write(out)
	return code, nil
}

func lastIndex(b, sub []byte) int {
	for i := len(b) - len(sub); i >= 0; i-- {
		if string(b[i:i+len(sub)]) == string(sub) {
			return i
		}
	}
	return -1
}

func writeFrame(w io.Writer, data []byte) error {
	var lenBuf [8]byte
	binary.BigEndian.PutUint64(lenBuf[:], uint64(len(data)))
	if _, err := w.Write(lenBuf[:]); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}

// signBinary copies bin to a temporary file and self-signs the copy with the
// OHOS SDK's host-side signing tool, leaving the build cache untouched.
func signBinary(bin string) (string, func(), error) {
	tmp, err := os.MkdirTemp("", "apprun-sign")
	if err != nil {
		return "", func() {}, err
	}
	cleanup := func() { os.RemoveAll(tmp) }
	dst := filepath.Join(tmp, filepath.Base(bin))
	data, err := os.ReadFile(bin)
	if err != nil {
		cleanup()
		return "", func() {}, err
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		cleanup()
		return "", func() {}, err
	}
	jar := os.Getenv("GOOHOS_SIGN_JAR")
	if jar == "" {
		if sdk := os.Getenv("OHOS_SDK"); sdk != "" {
			jar = filepath.Join(sdk, "toolchains", "lib", "binary-sign-tool.jar")
		}
	}
	if jar == "" {
		jar = "/Applications/DevEco-Studio.app/Contents/sdk/default/openharmony/toolchains/lib/binary-sign-tool.jar"
	}
	if _, err := os.Stat(jar); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("signing requested but binary-sign-tool.jar not found (set GOOHOS_SIGN_JAR or OHOS_SDK)")
	}
	java := os.Getenv("JAVA_HOME")
	if java != "" {
		java = filepath.Join(java, "bin", "java")
	} else if p, err := os.Stat("/Applications/DevEco-Studio.app/Contents/jbr/Contents/Home/bin/java"); err == nil {
		// Prefer DevEco's JBR: /usr/bin/java on macOS is a stub that fails
		// with "Unable to locate a Java Runtime".
		java = p.Name()
		java = "/Applications/DevEco-Studio.app/Contents/jbr/Contents/Home/bin/java"
	} else if p, err := exec.LookPath("java"); err == nil {
		java = p
	}
	cmd := exec.Command(java, "-jar", jar, "sign", "-selfSign", "1", "-inFile", dst, "-outFile", dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("signing: %v\n%s", err, out)
	}
	return dst, cleanup, nil
}
