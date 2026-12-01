// Copyright 2025 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build cgo && !netgo && openharmony

// Tests for the OpenHarmony interface table: hardware addresses come from the
// AF_PACKET records of getifaddrs (the kernel denies SIOCGIFHWADDR), with the
// NDK factory MAC as a fallback for interfaces that report none.
//
// In an environment where getifaddrs is denied (the hdc shell domain) the
// table cannot be enumerated at all; those tests skip with a reason instead of
// failing, because the denial is a property of the calling domain, not of the
// port. In an application sandbox, or on a device that grants the permission,
// the assertions run.

package net

import (
	"errors"
	"io/fs"
	"strings"
	"sync"
	"syscall"
	"testing"
	"unsafe"
)

// ohmacValidMAC reports whether b is a plausible unicast hardware address.
func ohmacValidMAC(b []byte) bool {
	if len(b) != 6 {
		return false
	}
	allZero, allFF := true, true
	for _, v := range b {
		if v != 0x00 {
			allZero = false
		}
		if v != 0xff {
			allFF = false
		}
	}
	return !allZero && !allFF
}

// ohmacSkipIfDenied skips the test when the calling domain cannot enumerate
// interfaces. This is expected in an hdc shell and says nothing about the
// port; surfacing it as SKIP keeps the failure taxonomy honest.
func ohmacSkipIfDenied(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	// Interfaces() wraps the syscall error in *OpError, which os.IsPermission
	// does not unwrap; errors.Is sees through it.
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) {
		t.Skipf("skipping: this domain may not enumerate interfaces: %v", err)
	}
	t.Fatalf("Interfaces: %v", err)
}

// TestOHMacInterfaceInvariants checks the invariants the table must restore:
// no duplicate entries, non-zero indexes, and well-formed MACs.
func TestOHMacInterfaceInvariants(t *testing.T) {
	ifts, err := Interfaces()
	ohmacSkipIfDenied(t, err)
	if len(ifts) == 0 {
		t.Fatal("Interfaces: no interfaces reported")
	}
	seenName := make(map[string]bool)
	seenIndex := make(map[int]bool)
	for _, ift := range ifts {
		if ift.Name == "" {
			t.Errorf("interface with empty name: %+v", ift)
			continue
		}
		if seenName[ift.Name] {
			t.Errorf("duplicate interface name %q (name-based dedup broken)", ift.Name)
		}
		seenName[ift.Name] = true

		if ift.Index <= 0 {
			t.Errorf("%s: invalid index %d (SIOCGIFINDEX failed?)", ift.Name, ift.Index)
		} else if seenIndex[ift.Index] {
			t.Errorf("duplicate interface index %d", ift.Index)
		}
		seenIndex[ift.Index] = true

		if len(ift.HardwareAddr) != 0 && !ohmacValidMAC(ift.HardwareAddr) {
			t.Errorf("%s: implausible MAC %x", ift.Name, ift.HardwareAddr)
		}
	}
}

// TestOHMacLoopback checks that lo is present and usable, and carries no MAC.
func TestOHMacLoopback(t *testing.T) {
	lo, err := InterfaceByName("lo")
	ohmacSkipIfDenied(t, err)
	if lo.Index <= 0 {
		t.Errorf("lo: invalid index %d", lo.Index)
	}
	if len(lo.HardwareAddr) != 0 {
		t.Errorf("lo: unexpected hardware address %x", lo.HardwareAddr)
	}
	addrs, err := lo.Addrs()
	if err != nil {
		ohmacSkipIfDenied(t, err)
	}
	if len(addrs) == 0 {
		t.Error("lo.Addrs: no loopback addresses")
	}
}

// TestOHMacNameIndexRoundTrip checks InterfaceByName/InterfaceByIndex
// consistency with Interfaces().
func TestOHMacNameIndexRoundTrip(t *testing.T) {
	ifts, err := Interfaces()
	ohmacSkipIfDenied(t, err)
	for _, ift := range ifts {
		byName, err := InterfaceByName(ift.Name)
		if err != nil {
			t.Errorf("InterfaceByName(%s): %v", ift.Name, err)
			continue
		}
		if byName.Index != ift.Index {
			t.Errorf("%s: index mismatch Interfaces=%d ByName=%d", ift.Name, ift.Index, byName.Index)
		}
		if ift.Index <= 0 {
			continue
		}
		byIndex, err := InterfaceByIndex(ift.Index)
		if err != nil {
			t.Errorf("InterfaceByIndex(%d): %v", ift.Index, err)
			continue
		}
		if byIndex.Name != ift.Name {
			t.Errorf("index %d: name mismatch Interfaces=%q ByIndex=%q", ift.Index, ift.Name, byIndex.Name)
		}
	}
}

// TestOHMacSources verifies that every reported HardwareAddr comes from one of
// the three legitimate sources: the AF_PACKET sll_addr of getifaddrs, the NDK
// ethernet map (exact name match), or the NDK wifi device MAC (wlan prefix).
func TestOHMacSources(t *testing.T) {
	// Recompute the primary source: AF_PACKET records of getifaddrs.
	sllMAC := make(map[string]HardwareAddr)
	var res *_C_struct_ifaddrs
	if err := _C_getifaddrs(&res); err != nil {
		ohmacSkipIfDenied(t, err)
	}
	defer _C_freeifaddrs(res)
	for r := res; r != nil; r = *_C_ifa_next(r) {
		addr := *_C_ifa_addr(r)
		if addr == nil {
			continue
		}
		rsa := (*syscall.RawSockaddrAny)(unsafe.Pointer(addr))
		if rsa.Addr.Family != syscall.AF_PACKET {
			continue
		}
		sll := (*syscall.RawSockaddrLinklayer)(unsafe.Pointer(addr))
		if sll.Halen != 6 {
			continue
		}
		nonzero := false
		for _, b := range sll.Addr[:6] {
			if b != 0 {
				nonzero = true
				break
			}
		}
		if nonzero {
			sllMAC[_C_gifa_name(r)] = HardwareAddr(append([]byte(nil), sll.Addr[:6]...))
		}
	}

	ethMacs := getEthernetMacMap()
	wifiMac, wifiOK := getWifiMac()

	ifts, err := Interfaces()
	ohmacSkipIfDenied(t, err)
	for _, ift := range ifts {
		if len(ift.HardwareAddr) == 0 {
			continue
		}
		if want := sllMAC[ift.Name]; want != nil && string(ift.HardwareAddr) == string(want) {
			continue // primary source
		}
		if mac, ok := ethMacs[ift.Name]; ok && string(ift.HardwareAddr) == string(mac[:]) {
			continue // NDK ethernet fallback
		}
		if wifiOK && strings.HasPrefix(ift.Name, "wlan") && string(ift.HardwareAddr) == string(wifiMac[:]) {
			continue // NDK wifi fallback
		}
		t.Errorf("%s: HardwareAddr %x from none of the legitimate sources", ift.Name, ift.HardwareAddr)
	}
}

// TestOHMacEthernetMapShape validates the raw NDK wrapper output. The map may
// be empty when the permission is denied or no ethernet interface exists.
func TestOHMacEthernetMapShape(t *testing.T) {
	m := getEthernetMacMap()
	for name, mac := range m {
		if name == "" {
			t.Error("ethernet map: entry with empty interface name")
		}
		if !ohmacValidMAC(mac[:]) {
			t.Errorf("ethernet map[%s]: implausible MAC %x", name, mac)
		}
	}
}

// TestOHMacWifiDeviceMac validates the wifi wrapper and its stability across
// repeated calls. ok=false is acceptable when the permission is denied or wifi
// is off.
func TestOHMacWifiDeviceMac(t *testing.T) {
	mac1, ok1 := getWifiMac()
	if !ok1 {
		t.Log("wifi MAC unavailable (permission denied or wifi off); skipping value checks")
		return
	}
	if !ohmacValidMAC(mac1[:]) {
		t.Fatalf("wifi MAC implausible: %x", mac1)
	}
	mac2, ok2 := getWifiMac()
	if !ok2 || mac2 != mac1 {
		t.Fatalf("wifi MAC unstable between calls: %x vs %x (ok=%v/%v)", mac1, mac2, ok1, ok2)
	}
}

// TestOHMacConcurrentAccess hammers the table and both NDK wrappers from many
// goroutines to catch data races and crashes (run with -race where supported).
func TestOHMacConcurrentAccess(t *testing.T) {
	if _, err := Interfaces(); err != nil {
		ohmacSkipIfDenied(t, err)
	}
	const goroutines = 32
	const iterations = 10
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				if _, err := Interfaces(); err != nil {
					t.Errorf("Interfaces: %v", err)
					return
				}
				getEthernetMacMap()
				if _, err := InterfaceAddrs(); err != nil {
					t.Errorf("InterfaceAddrs: %v", err)
					return
				}
				getWifiMac()
			}
		}()
	}
	wg.Wait()
}
