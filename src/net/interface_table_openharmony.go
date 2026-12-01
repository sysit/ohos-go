// Copyright 2025 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build cgo && !netgo && openharmony

package net

import (
	"os"
	"syscall"
	"unsafe"
)

// Huawei's 1.26.7 port reports that the HarmonyOS kernel security policy
// rejects the SIOCGIFHWADDR ioctl because MAC addresses are protected by
// privacy restrictions. That is domain- and device-specific: on HED-AL00's
// hdc shell domain toybox ifconfig still shows MAC addresses, and on the
// emulator SIOCGIFHWADDR succeeds while getifaddrs and netlink are denied.
// This file therefore takes hardware addresses from two sources that work
// wherever the ioctl is denied:
//
//  1. the AF_PACKET records returned by getifaddrs, which expose the same
//     kernel data as SIOCGIFHWADDR would; and
//  2. as a fallback for interfaces getifaddrs reports no address for, the
//     HarmonyOS NDK factory MAC (see cgo_mac_openharmony.go).
//
// Interfaces without a packet address (loopback, tunnels) keep a nil
// HardwareAddr, matching Linux behaviour.

type ifreq struct {
	Name [16]uint8
	Ifru [24]byte
}

// packetMACs collects the AF_PACKET hardware addresses from one getifaddrs
// pass. A nil value means "the interface was reported without a usable
// address", which is what triggers the NDK fallback.
func packetMACs(res *_C_struct_ifaddrs) map[string]HardwareAddr {
	macs := make(map[string]HardwareAddr)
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
		name := _C_gifa_name(r)
		macs[name] = nil
		// Only a 6-byte non-zero address is an Ethernet MAC. Tunnels
		// report halen 4 or 16, and unconfigured interfaces report zeros.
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
			macs[name] = HardwareAddr(append([]byte(nil), sll.Addr[:6]...))
		}
	}
	return macs
}

// interfaceTable returns the list of network interfaces. If ifindex is not
// zero, only the interface with that index is returned.
func interfaceTable(ifindex int) ([]Interface, error) {
	var res *_C_struct_ifaddrs
	if err := _C_getifaddrs(&res); err != nil {
		return nil, err
	}
	defer _C_freeifaddrs(res)

	macs := packetMACs(res)

	// The NDK fallback costs an IPC round trip per call, so only query it
	// when some interface is missing an address.
	var (
		ethMacs map[string][6]byte
		wifiMac [6]byte
		wifiOK  bool
	)
	for _, mac := range macs {
		if mac == nil {
			ethMacs = getEthernetMacMap()
			wifiMac, wifiOK = getWifiMac()
			break
		}
	}

	// One socket for all the ioctls.
	s, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, 0)
	if err != nil {
		return nil, os.NewSyscallError("Socket", err)
	}
	defer syscall.Close(s)

	var ifts []Interface
	seenIndex := make(map[int]bool)
	seenName := make(map[string]bool)
	for r := res; r != nil; r = *_C_ifa_next(r) {
		addr := *_C_ifa_addr(r)
		if addr == nil {
			continue
		}
		name := _C_gifa_name(r)
		if seenName[name] {
			// Several address records per interface; one entry is
			// enough, and the MAC map is keyed by name.
			continue
		}
		seenName[name] = true

		ift := Interface{
			Name:  name,
			Flags: linkFlags(uint32(*_C_ifa_flags(r))),
		}

		ifr := &ifreq{}
		copy(ifr.Name[:], ift.Name)
		// An index failure is not fatal: the interface is still usable by
		// name, and dropping it would hide it entirely. SIOCGIFINDEX is
		// permitted by the kernel policy, so this should not happen.
		_, _, ep := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s), syscall.SIOCGIFINDEX, uintptr(unsafe.Pointer(ifr)))
		if ep == 0 {
			ift.Index = int(*(*uint32)(unsafe.Pointer(&ifr.Ifru[:4][0])))
			if ift.Index != 0 && seenIndex[ift.Index] {
				continue
			}
			if ifindex != 0 && ift.Index != ifindex {
				continue
			}
			seenIndex[ift.Index] = true
		} else if ifindex != 0 {
			// No index, so it cannot match a specific interface.
			continue
		}

		if _, _, ep := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s), syscall.SIOCGIFMTU, uintptr(unsafe.Pointer(ifr))); ep == 0 {
			ift.MTU = int(*(*uint32)(unsafe.Pointer(&ifr.Ifru[:4][0])))
		}

		// Hardware address: AF_PACKET first, then the NDK fallbacks.
		if mac := macs[ift.Name]; mac != nil {
			ift.HardwareAddr = mac
		} else if mac, ok := ethMacs[ift.Name]; ok {
			ift.HardwareAddr = append(ift.HardwareAddr, mac[:]...)
		} else if wifiOK && len(ift.Name) >= 4 && ift.Name[:4] == "wlan" {
			ift.HardwareAddr = append(ift.HardwareAddr, wifiMac[:]...)
		}

		ifts = append(ifts, ift)
	}

	return ifts, nil
}

// interfaceAddrTable returns the addresses of the network interfaces. If ifi
// is not nil, only that interface's addresses are returned.
func interfaceAddrTable(ifi *Interface) ([]Addr, error) {
	var res *_C_struct_ifaddrs
	if err := _C_getifaddrs(&res); err != nil {
		return nil, err
	}
	defer _C_freeifaddrs(res)

	s, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, 0)
	if err != nil {
		return nil, os.NewSyscallError("Socket", err)
	}
	defer syscall.Close(s)

	var addrs []Addr
	for r := res; r != nil; r = *_C_ifa_next(r) {
		addr := *_C_ifa_addr(r)
		if addr == nil {
			continue
		}
		ifr := &ifreq{}
		copy(ifr.Name[:], _C_gifa_name(r))
		_, _, ep := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s), syscall.SIOCGIFINDEX, uintptr(unsafe.Pointer(ifr)))
		if ep != 0 {
			continue
		}
		index := int(*(*uint32)(unsafe.Pointer(&ifr.Ifru[:4][0])))
		if ifi != nil && ifi.Index != index {
			continue
		}

		rsa := (*syscall.RawSockaddrAny)(unsafe.Pointer(addr))
		switch rsa.Addr.Family {
		case syscall.AF_INET:
			sa := (*syscall.RawSockaddrInet4)(unsafe.Pointer(rsa))
			ipv4 := &IPNet{IP: IPv4(sa.Addr[0], sa.Addr[1], sa.Addr[2], sa.Addr[3])}
			if maskAddr := *_C_ifa_mask(r); maskAddr != nil {
				maskSa := (*syscall.RawSockaddrInet4)(unsafe.Pointer(maskAddr))
				ipv4.Mask = CIDRMask(simpleMaskLength(maskSa.Addr[:]), 8*IPv4len)
			}
			addrs = append(addrs, ipv4)
		case syscall.AF_INET6:
			sa := (*syscall.RawSockaddrInet6)(unsafe.Pointer(rsa))
			ipv6 := &IPNet{IP: make(IP, IPv6len)}
			copy(ipv6.IP, sa.Addr[:])
			if maskAddr := *_C_ifa_mask(r); maskAddr != nil {
				maskSa := (*syscall.RawSockaddrInet6)(unsafe.Pointer(maskAddr))
				ipv6.Mask = CIDRMask(simpleMaskLength(maskSa.Addr[:]), 8*IPv6len)
			}
			addrs = append(addrs, ipv6)
		}
	}

	return addrs, nil
}
