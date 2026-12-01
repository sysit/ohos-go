// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Run a test binary inside the application process, in the app domain.
// The binary is received over a TCP connection to host:port, written under
// destDir, executed, and its output is streamed back over the same socket.
// Returns 0 when the worker thread started; transport and exec errors are
// reported in-band on the socket.
export const run: (host: string, port: number, destDir: string, fileName: string) => number;

// Load the packaged Go c-shared probe and return its JSON report.
export const goprobe: () => string;
