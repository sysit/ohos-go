// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package net

import (
	"fmt"
	"go/build"
	"testing"
)

// On openharmony the getifaddrs table (interface_table_openharmony.go) and
// the netlink table (interface_table_linux.go) each define interfaceTable and
// interfaceAddrTable. The getifaddrs one calls helpers declared in
// cgo_openharmony_cgo.go, which in turn needs the cgo types of
// cgo_unix_cgo.go. The constraints have to move together: selecting the
// consumer without its helpers leaves the package uncompilable, which is what
// CGO_ENABLED=1 -tags netgo used to do.
func TestOpenharmonyInterfaceTableTags(t *testing.T) {
	for _, goos := range []string{"openharmony", "linux"} {
		for _, cgoEnabled := range []bool{false, true} {
			for _, tags := range [][]string{nil, {"netgo"}, {"netcgo"}} {
				ctxt := build.Default
				ctxt.GOOS = goos
				ctxt.CgoEnabled = cgoEnabled
				ctxt.BuildTags = tags
				desc := fmt.Sprintf("GOOS=%s CGO_ENABLED=%v -tags %v", goos, cgoEnabled, tags)
				table := selected(t, &ctxt, "interface_table_openharmony.go")
				helpers := selected(t, &ctxt, "cgo_openharmony_cgo.go")
				shared := selected(t, &ctxt, "cgo_unix_cgo.go")
				mac := selected(t, &ctxt, "cgo_mac_openharmony.go")
				if goos == "linux" && table {
					t.Errorf("%s: interface_table_openharmony.go must not be selected", desc)
				}
				if table != helpers {
					t.Errorf("%s: interface_table_openharmony.go selected = %v, its cgo helpers selected = %v", desc, table, helpers)
				}
				if table && !shared {
					t.Errorf("%s: cgo helpers selected without cgo_unix_cgo.go, which declares the types they use", desc)
				}
				if mac != table {
					t.Errorf("%s: cgo_mac_openharmony.go selected = %v, want %v (it uses the same cgo helpers)", desc, mac, table)
				}
				if got := selected(t, &ctxt, "interface_table_linux.go"); got == table {
					t.Errorf("%s: interface_table_linux.go selected = %v, want %v", desc, got, !table)
				}
			}
		}
	}
}

func selected(t *testing.T, ctxt *build.Context, name string) bool {
	t.Helper()
	ok, err := ctxt.MatchFile(".", name)
	if err != nil {
		t.Fatalf("matching %s: %v", name, err)
	}
	return ok
}
