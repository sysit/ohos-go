// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !linux && !openharmony

package codesign

// HostIsHarmonyOS is always false on non-linux platforms.
func HostIsHarmonyOS() bool { return false }

// InAppSandbox is always false on non-linux platforms.
func InAppSandbox() bool { return false }

// SignElf is a no-op on non-linux platforms.
func SignElf(path string) error { return nil }
