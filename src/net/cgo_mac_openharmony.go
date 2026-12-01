// Copyright 2025 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build cgo && !netgo && openharmony

package net

/*
#cgo LDFLAGS: -ldl

#include <dlfcn.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>

// The struct layouts mirror net_ethernet_type.h (NDK API 26+,
// libnet_ethernet.so). They are repeated here because the toolchain's sysroot
// does not ship the OHOS NDK headers; keep them in sync with the NDK header
// if it ever changes. They are plain char arrays plus int32_t, so there are no
// alignment surprises.
#define OHMAC_ETH_MAX_NET_SIZE 32
#define OHMAC_ETH_MAX_STR_LEN 256

typedef struct {
	char ifaceName[OHMAC_ETH_MAX_STR_LEN];
	char macAddr[OHMAC_ETH_MAX_STR_LEN];
} ohmac_ethMacInfo;

typedef struct {
	ohmac_ethMacInfo list[OHMAC_ETH_MAX_NET_SIZE];
	int32_t size;
} ohmac_ethMacInfoList;

// OH_Wifi_GetDeviceMacAddress (oh_wifi.h, NDK API 21+, libwifi_ndk.so) fills
// a "AA:BB:CC:DD:EE:FF" string.
#define OHMAC_WIFI_MAC_BUF 18

static void *ohmac_eth_lib;
static void *ohmac_wifi_lib;
static int (*ohmac_eth_getmac_fn)(ohmac_ethMacInfoList *);
static int (*ohmac_wifi_getmac_fn)(char *, unsigned int *);

// ohmac_load dlopens both NDK libraries once. A missing library or symbol is
// remembered as a nil function pointer and never retried.
static void ohmac_load(void) {
	ohmac_eth_lib = dlopen("libnet_ethernet.so", RTLD_LAZY | RTLD_LOCAL);
	if (ohmac_eth_lib != NULL) {
		ohmac_eth_getmac_fn = (int (*)(ohmac_ethMacInfoList *))dlsym(ohmac_eth_lib, "OH_Ethernet_GetMacAddress");
	}
	ohmac_wifi_lib = dlopen("libwifi_ndk.so", RTLD_LAZY | RTLD_LOCAL);
	if (ohmac_wifi_lib != NULL) {
		ohmac_wifi_getmac_fn = (int (*)(char *, unsigned int *))dlsym(ohmac_wifi_lib, "OH_Wifi_GetDeviceMacAddress");
	}
}

// ohmac_parse_mac parses "aa:bb:cc:dd:ee:ff".
static int ohmac_parse_mac(const char *s, unsigned char *out) {
	unsigned int v[6];
	if (s == NULL) {
		return -1;
	}
	if (sscanf(s, "%2x:%2x:%2x:%2x:%2x:%2x", &v[0], &v[1], &v[2], &v[3], &v[4], &v[5]) != 6) {
		return -1;
	}
	for (int i = 0; i < 6; i++) {
		out[i] = (unsigned char)v[i];
	}
	return 0;
}

// ohmac_get_eth_macs fills the caller-provided list and returns the entry
// count, or -1 on failure.
static int ohmac_get_eth_macs(ohmac_ethMacInfoList *l) {
	if (ohmac_eth_getmac_fn == NULL) {
		return -1;
	}
	memset(l, 0, sizeof(*l));
	if (ohmac_eth_getmac_fn(l) != 0) {
		return -1;
	}
	if (l->size < 0 || l->size > OHMAC_ETH_MAX_NET_SIZE) {
		return -1;
	}
	return l->size;
}

// ohmac_get_wifi_mac fills out with the device WiFi MAC.
static int ohmac_get_wifi_mac(unsigned char *out) {
	char buf[OHMAC_WIFI_MAC_BUF];
	unsigned int len = sizeof(buf);
	if (ohmac_wifi_getmac_fn == NULL) {
		return -1;
	}
	memset(buf, 0, sizeof(buf));
	if (ohmac_wifi_getmac_fn(buf, &len) != 0) {
		return -1;
	}
	return ohmac_parse_mac(buf, out);
}
*/
import "C"

import (
	"sync"
	"unsafe"
)

// ohmacLoadOnce guards the one-time dlopen/dlsym of both NDK libraries.
var ohmacLoadOnce sync.Once

// getEthernetMacMap queries OH_Ethernet_GetMacAddress and returns a map from
// interface name to MAC address. On any failure it returns an empty map:
// HardwareAddr stays nil, which is the same observable result as the
// SIOCGIFHWADDR path that the kernel denies.
func getEthernetMacMap() map[string][6]byte {
	m := make(map[string][6]byte)
	ohmacLoadOnce.Do(func() { C.ohmac_load() })
	var l C.ohmac_ethMacInfoList
	n := int(C.ohmac_get_eth_macs(&l))
	for i := 0; i < n; i++ {
		var mac [6]byte
		if C.ohmac_parse_mac(&l.list[i].macAddr[0], (*C.uchar)(unsafe.Pointer(&mac[0]))) != 0 {
			continue
		}
		m[C.GoString(&l.list[i].ifaceName[0])] = mac
	}
	return m
}

// getWifiMac returns the device WiFi MAC address. The second result reports
// whether it was successfully retrieved.
func getWifiMac() ([6]byte, bool) {
	var mac [6]byte
	ohmacLoadOnce.Do(func() { C.ohmac_load() })
	if C.ohmac_get_wifi_mac((*C.uchar)(unsafe.Pointer(&mac[0]))) != 0 {
		return mac, false
	}
	return mac, true
}
