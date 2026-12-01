// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// goprobe is built as a c-shared library and loaded by the loopbackhap app
// (AppRunAbility) inside an OpenHarmony application process. It exists because
// the app domain refuses to exec binaries written to its data directory, so
// the only way to run Go platform code there is in-process.
//
// It reports the facts the OHOS port has to get right: the process identity,
// the interface table (names, indexes, MTUs, MACs), and user.Current().
package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"net"
	"os"
	"os/user"
	"time"
)

type ifaceInfo struct {
	Name  string `json:"name"`
	Index int    `json:"index"`
	MTU   int    `json:"mtu"`
	MAC   string `json:"mac"`
	Flags string `json:"flags"`
}

type probeResult struct {
	UID        int         `json:"uid"`
	Interfaces []ifaceInfo `json:"interfaces,omitempty"`
	IfaceErr   string      `json:"ifaceErr,omitempty"`
	Addrs      []string    `json:"addrs,omitempty"`
	AddrErr    string      `json:"addrErr,omitempty"`
	User       string      `json:"user,omitempty"`
	UserErr    string      `json:"userErr,omitempty"`
	TempDir    string      `json:"tempDir,omitempty"`
	Loopback4  string      `json:"loopback4,omitempty"`
	Loopback6  string      `json:"loopback6,omitempty"`
}

//export GoProbe
func GoProbe() *C.char {
	var r probeResult
	r.UID = os.Getuid()
	if ifs, err := net.Interfaces(); err != nil {
		r.IfaceErr = err.Error()
	} else {
		for _, i := range ifs {
			r.Interfaces = append(r.Interfaces, ifaceInfo{
				Name: i.Name, Index: i.Index, MTU: i.MTU,
				MAC: i.HardwareAddr.String(), Flags: i.Flags.String(),
			})
		}
	}
	if addrs, err := net.InterfaceAddrs(); err != nil {
		r.AddrErr = err.Error()
	} else {
		for _, a := range addrs {
			r.Addrs = append(r.Addrs, a.String())
		}
	}
	if u, err := user.Current(); err != nil {
		r.UserErr = err.Error()
	} else {
		r.User = u.Uid + "/" + u.Username + "/" + u.HomeDir
	}
	r.TempDir = os.TempDir()
	r.Loopback4 = tryListen("tcp4", "127.0.0.1:0")
	r.Loopback6 = tryListen("tcp6", "[::1]:0")
	b, err := json.Marshal(r)
	if err != nil {
		return C.CString(`{"marshalErr":"` + err.Error() + `"}`)
	}
	return C.CString(string(b))
}

// tryListen binds, listens, dials itself, accepts, and reports the outcome.
// This is the Go-level version of the loopback probe: the sh domain cannot do
// it, and the app domain is the whole point of the exercise.
func tryListen(network, addr string) string {
	ln, err := net.Listen(network, addr)
	if err != nil {
		return "listen ERR: " + err.Error()
	}
	defer ln.Close()
	if tc, ok := ln.(*net.TCPListener); ok {
		tc.SetDeadline(time.Now().Add(3 * time.Second))
	}
	accepted := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			accepted <- "accept ERR: " + err.Error()
			return
		}
		defer c.Close()
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		buf := make([]byte, 16)
		n, err := c.Read(buf)
		if err != nil {
			accepted <- "read ERR: " + err.Error()
			return
		}
		c.Write([]byte("pong"))
		accepted <- "read " + string(buf[:n])
	}()
	c, err := net.DialTimeout(network, ln.Addr().String(), 3*time.Second)
	if err != nil {
		return "listen OK " + ln.Addr().String() + "; dial ERR: " + err.Error()
	}
	c.Write([]byte("ping"))
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 16)
	n, err := c.Read(buf)
	c.Close()
	if err != nil {
		return "listen OK " + ln.Addr().String() + "; dial OK; read ERR: " + err.Error()
	}
	got := <-accepted
	return "listen OK " + ln.Addr().String() + "; dial OK; " + got + "; reply " + string(buf[:n])
}

func main() {}
