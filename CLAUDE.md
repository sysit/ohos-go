# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this repository is

A fork of the Go toolchain (`golang/go`) that adds **OpenHarmony (OHOS)** as a supported platform. It is a full Go source tree, not a Go module. `VERSION` tracks the upstream release it is based on (currently `go1.27.5-ohos`).

Branches:
- `main` — the default branch and active OHOS tree (upstream `go1.27.5` + OHOS delta); development happens here (since 2026-09-25)
- `ohos-1.27-base` — the go1.27 development branch; an ancestor of `main` kept as history (v1.27.1-beta1/beta2/ohos were cut from it)
- `release-branch.go1.26` — the previous code generation (upstream go1.26.5 + OHOS delta, `VERSION` = `go1.26.5`), kept as history; the authoritative OHOS delta is `git diff <current upstream tag> main`. Note the fork's *released* lineage is shorter: before `v1.27.1-*` the only published points are `v1.24.5` (stable) and `v1.26.5-beta1` (prerelease), cut on `star4277/ohos-go` — see "Git remote state" below

## Commands

Everything runs from `src/`. `bin/` (`bin/go`, `bin/gofmt`) is git-ignored and holds the host toolchain for the machine it was last built on; a fresh clone has none until `cd src && ./make.bash`.

```bash
# Rebuild the toolchain (3-stage bootstrap; requires Go >= 1.24.6 via GOROOT_BOOTSTRAP or PATH)
cd src && ./make.bash

# Rebuild + run the full Go test suite
cd src && ./all.bash

# Test a single package, or a single test
../bin/go test runtime
../bin/go test -run TestLink ./cmd/link/internal/ld
../bin/go test -v -run TestName ./internal/platform
```

**Fresh GOCACHE is mandatory after a toolchain change.** A stale cache makes reloc enum numbering drift and the link step fails with `unknown reloc to ...: 105 (RelocType(105))`. Run `go clean -cache` or point `GOCACHE` at a new directory.

If you change `src/cmd/internal/objabi/reloctype.go`, regenerate `reloctype_string.go` with `stringer` (the in-tree `stringer` isn't built until the toolchain is, so do it in a scratch module and copy the result back).

Cross-compiling for OHOS (clang is the default CC for this GOOS; external linking is forced):

```bash
OHOS_SDK=/Applications/DevEco-Studio.app/Contents/sdk/default/openharmony
GOOS=openharmony GOARCH=arm64 CGO_ENABLED=1 \
CC="$OHOS_SDK/native/llvm/bin/clang --target=aarch64-linux-ohos --sysroot=$OHOS_SDK/native/sysroot -D__MUSL__" \
cd misc && ../bin/go build -buildmode=c-shared -o /tmp/libadd.so ./openharmony/cshared   # from the repo root
```

`CC` **must name the SDK's clang by absolute path.** A bare `clang` resolves to Apple's
`/usr/bin/clang`, which does not know the `aarch64-linux-ohos` target and dies with
`clang: error: unable to execute command: posix_spawn failed: No such file or directory`.
Also export `OHOS_SDK` as above or define it inline — the snippet used to assume an unset
variable was already in the environment.

Only packages that need **external linking** invoke clang at all, so a wrong `CC` stays
invisible until some cgo-using package breaks. That selectivity is what makes this easy to
miss: it looks like "one weird package" rather than a bad toolchain setting.

Running cross-compiled tests on a device/emulator (`-exec` wrapper, device facts, and the
wrapper's known gaps around working directory and testdata) is covered in
`docs/ohos-full-test-plan.md`; the short version is `GOOS=openharmony GOARCH=arm64 \
CGO_ENABLED=1 ./bin/go test <pkg>`, with `$GOROOT/bin` on `PATH` so the
`go_openharmony_<arch>_exec` wrapper is found.

Host-side code signing (`GOOHOS_SIGN=1`):
set `GOOHOS_SIGN=1` and, if the SDK is not at the DevEco default, `GOOHOS_SIGN_JAR`; the `go`
command then self-signs the linked output with `toolchains/lib/binary-sign-tool.jar` after
`updateBuildID` (see `src/cmd/go/internal/work/sign.go`). `misc/openharmony/sign.sh` signs a
single file, and `runtests.sh --sign` turns it on for a test sweep. Signing only works because
`cmd/link/internal/ld/elf.go` gives `PT_TLS` a non-zero `p_offset` on openharmony: without it
`binary-sign-tool` overwrites the TLS program header and the binary dies with SIGSEGV at startup.
The same signing pipeline exists device-side (`src/cmd/internal/codesign`).

**Signing does not unlock a commercial device's `sh` domain.** On `4VM0125513000074` (HED-AL00,
HarmonyOS 7.0.0.130, API 26) the `sh` domain refuses to exec *any* file under `/data/local/tmp` —
unsigned, host-signed, and even a copy of `/system/bin/toybox` all fail with `Permission denied`
(rc=126), because the directory is labelled `u:object_r:data_local_tmp:s0`. The app domain is not
an escape hatch: it needs a signed HAP (a Huawei debug profile bound to the bundleName and device
UDID; the emulator accepts unsigned debug HAPs) and then still refuses to exec app-data files (see
the pitfall below). Details: `docs/go-upgrade-guide.md` §4.5.

## Conventions

- **Release notes and commit messages must be in English.** This covers GitHub Release bodies and `docs/ohos-release-notes-*.md` as well as every git commit subject/body. The README is bilingual (Chinese + English); internal engineering docs (roadmap, test plan, upgrade guide) may stay Chinese.

## Architecture: the OpenHarmony port

The port's defining trick is a **split identity**:

- Build tags and filenames use `openharmony` (`//go:build openharmony`, `*_openharmony.go`).
- But `runtime.GOOS == "linux"` — `src/internal/goos/zgoos_openharmony.go` sets `GOOS = "linux"` and `IsOpenharmony = 1`. Every "is this Linux?" check in the runtime and stdlib therefore stays true, and the port layers on top via `runtime.IsOpenharmony` (a const in `runtime/extern.go`).
- Supported targets are only `openharmony/amd64` and `openharmony/arm64`.

`zgoos_openharmony.go` is **generated** by `src/internal/goos/gengoos.go`; edit the generator, not the generated file.

The hard part of the port is **musl emulated TLS**, because OHOS c-shared libraries are loaded into a musl process where the Go runtime cannot use the standard TLS model:

- `runtime/os_linux.go` detects musl at init (`libpreinit`, `_cgo_is_musl`, `libmusl`) and captures the C `environ` pointer rather than reading `/proc/self/environ`.
- `runtime/proc.go` (`getGodebugEarly`'s musl branch) and `runtime/runtime1.go` (`muslEnviron`, `goenvs_musl`, `readNullTerminatedStringsFromFile`) parse argv/env from those pre-captured C pointers. Only the `proc.go` branch runs before `mallocinit` and **must not allocate** (see pitfall below); the `runtime1.go` functions run later from `goenvs()` and may allocate.
- `runtime/cgo/callbacks_musl_linux.go` + `gcc_musl_linux.c` provide the musl detection (`x_cgo_is_musl`, which checks `<features.h>` first so glibc is not misread as musl) and the C `environ` capture. `runtime/tls_arm64.{h,s}` hold the general-dynamic (TLS descriptor) access macros for the g register.
- The compiler and linker emit/consume the extra relocations `R_AMD64_TLS_GD` / `R_ARM64_TLS_GD` (`cmd/internal/objabi/reloctype.go`, `cmd/internal/obj/x86/asm6.go`, `cmd/internal/obj/arm64/asm7.go`) and resolve the c-shared entry points in `runtime/rt0_openharmony_amd64.s` / `rt0_openharmony_arm64.s`.
- `cmd/link/internal/ld/decodesym.go`'s `decodetypeGcprogShlibByReloc` reads GC data out of shared-library type descriptors, which normal Go binaries never need.

Platform registration lives in `src/internal/platform/{zosarch,supported}.go`, `src/cmd/dist/build.go`, and `src/cmd/go/internal/{cfg,work}`; `runtime/malloc.go` caps `heapAddrBits` at 39 on `openharmony/arm64` (39-bit VMA devices). OHOS-specific stdlib replacements: `net/interface_table_openharmony.go` (getifaddrs enumeration; MAC from AF_PACKET records with an NDK fallback in `cgo_mac_openharmony.go`; build tag `cgo && !netgo && openharmony`), `os/user/cgo_lookup_unix.go` (sandbox-uid fallback), `os/file_unix.go` (rename trailing-slash compensation), `time/zoneinfo_openharmony.go` (parses musl's packed `tzdata`), `mime/type_openharmony.go`.

### Pitfall: early-init allocation order

Upstream moved `getGodebugEarly()` to run *before* `mallocinit()`. The OHOS musl hunk originally read `/proc/self/environ` with `append`/`make`/`gostring`, which crashes with a nil dereference at `.so` load. The current implementation scans the C `environ` pointer captured by `libpreinit` and never allocates. Logged as commit `ce51b2141c`. **Any change to the early GODEBUG/environ path must stay allocation-free.**

### Pitfall: app-domain exec is denied by SELinux

An OpenHarmony application process cannot `exec` a file it created in its own data directory:
on HarmonyOS 7.0 the `debug_hap` domain rejects `app_data_file:file execute` with EACCES even for
a binary that is mode 0755 and host-self-signed (a copy of `/system/bin/toybox` fails the same way,
while running it from `/system/bin` succeeds). The app-domain test carrier built to work around the
`sh`-domain loopback restrictions therefore cannot run test binaries; see
`docs/ohos-full-test-plan.md` §5.13 and `misc/openharmony/loopbackhap` (AppRunAbility + `apprun`).
Do not assume "run the tests in the app sandbox" is available. A commercial device additionally
requires a signed HAP (DevEco automatic signing is a per-bundle, account-backed step; the unsigned
HAP fails with `error: no signature file`), **but signing does not fix the exec denial**: on
HED-AL00 with a properly signed debug HAP the process runs in `o:r:debug_hap:s0`, yet exec of a
binary in the app's data directory still fails with EACCES — both for a copied system binary and
for a `GOOHOS_SIGN`-signed Go binary (the same binary runs fine from `/system/bin`). Verified
2026-12-01.

There is a working in-process variant: build the Go code as a c-shared library, package it under
`entry/libs/arm64-v8a/`, and `dlopen` it from the HAP's NAPI module (`misc/openharmony/goprobe`,
started with `aa start ... --ps goprobe 1`). On the emulator **and on the real device** it reports working
`net.Interfaces()` (with MACs), `InterfaceAddrs()`, `user.Current()` fallback, and `127.0.0.1` /
`[::1]` listen+dial+accept (real device: 48 interfaces, wlan0 MAC matching ifconfig). It cannot run
`go test` binaries (those need exec), but it is the only way to verify platform code inside the app
domain.

## Upstream merges

`docs/go-upgrade-guide.md` is the authoritative, reusable playbook for merging a newer upstream Go tag into an OHOS branch. Read it before starting a merge. Its two load-bearing ideas:

1. **Extract the OHOS delta first** (`git diff <old-upstream-tag> <OHOS-HEAD>`) so conflicts can be resolved as "take theirs, then re-apply the OHOS hunk" rather than by guessing.
2. **Verify by diffing against the new upstream tag at the end** — the residual diff for each file must be *exactly* the OHOS delta, nothing more. Zero diff on a file means upstream has since implemented that change natively and the OHOS hunk should be dropped (the guide §3.4 lists ones already subsumed, e.g. `encoding/pem`, `net/url`, `os/exec/lp_*`).

Its §4 is the checklist of OHOS capabilities to re-verify after every merge, and §6 catalogues the specific conflicts previously hit (arm64 `asm7.go` case-number collisions, duplicate `sizeFixups` loops, a dropped `goos` var in `cmd/go/go_test.go`).

The `.claude/skills/merge-upstream/` skill is the executable summary of that playbook — it adds the conflict-classification table and the residual-diff verification gate. (It also records the PR history-bridging `commit-tree` recipe as **obsolete** — the branches share history since 2026-09-25.)

### Git remote state

This clone is a **partial clone** (`blob:none` promisor) of the fork. The fork's history descends from `star4277/ohos-go` — the repo where its pre-`v1.27.1` releases were cut (`v1.24.5` stable, `v1.26.5-beta1` prerelease); both of those tags are still ancestors of `main` here, and both `star4277/ohos-go` and the current `sysit/ohos-go` exist as separate repos today (hence the `star4277` references the docs used to carry).

The `upstream` remote points at `https://github.com/golang/go.git` and its tags **are fetched** (388 of them, through `go1.27.5`); `git fetch upstream tag <tag>` is only needed for something newer. Fork tags so far: `v1.24.5`, `v1.26.5-beta1`, `v1.27.1-beta1`, `v1.27.1-beta2`, `v1.27.1-ohos`, `v1.27.2-ohos-beta1`, `v1.27.4-ohos`. The pre-flight section of the merge skill assumes this.

## Tooling notes

The ECC plugin's Go tooling assumes an *application* Go module and is miscalibrated for a toolchain source tree:

| ECC assumes | Reality here |
|---|---|
| `/go-build` → `go build ./...`, `golangci-lint`, `staticcheck` | The tree is built with `./make.bash`; the Go project does not use golangci-lint and running it produces overwhelming noise |
| `/go-test` → table-driven TDD, 80% coverage | Tests are `go test <pkg>` / `./all.bash`; `test/` has its own `test/run.go` harness |
| `go-build-resolver` agent | Unhelpful for reloc-enumeration drift and musl TLS link errors — the failures this port actually produces |

Prefer plain `./make.bash` plus a scoped `go test <single-package>` over invoking those commands. `go-reviewer` is still useful for the ordinary Go code in the tree.

There is no tooling for Go assembly (`.s` in plan9 syntax — `rt0_openharmony_*.s`, `tls_arm64.s`, `asm_arm64.s`) or for linker/relocation internals; both must be read by hand.
