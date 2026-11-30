// Copyright 2025 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build cgo && !netgo && openharmony

package net

/*
#include <ifaddrs.h>
*/
import "C"

import (
	"errors"
	"os"
)

type _C_struct_ifaddrs = C.struct_ifaddrs

// _C_getifaddrs reports failure by the return value only. The second result
// of a cgo call is whatever errno was left at, and a getifaddrs that succeeds
// after a harmless internal failure leaves it non-zero.
func _C_getifaddrs(res **_C_struct_ifaddrs) error {
	if r, errno := C.getifaddrs(res); r != 0 {
		if errno == nil {
			errno = errors.New("getifaddrs failed")
		}
		return os.NewSyscallError("getifaddrs", errno)
	}
	return nil
}

func _C_freeifaddrs(ifa *_C_struct_ifaddrs) {
	C.freeifaddrs(ifa)
}

func _C_ifa_next(ifa *_C_struct_ifaddrs) **_C_struct_ifaddrs  { return &ifa.ifa_next }
func _C_ifa_addr(ifa *_C_struct_ifaddrs) **_C_struct_sockaddr { return &ifa.ifa_addr }
func _C_ifa_mask(ifa *_C_struct_ifaddrs) **_C_struct_sockaddr { return &ifa.ifa_netmask }
func _C_ifa_flags(ifa *_C_struct_ifaddrs) *_C_uint            { return &ifa.ifa_flags }
func _C_gifa_name(ifa *_C_struct_ifaddrs) string              { return C.GoString(ifa.ifa_name) }
