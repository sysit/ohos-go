# ohos-go

**A fork of [golang/go](https://github.com/golang/go) that adds OpenHarmony / HarmonyOS as a supported target (`GOOS=openharmony`) — based on upstream Go 1.27.5.**

[中文](#中文) · [English](#english) · [安装文档 / Install guide](docs/ohos-toolchain-install.md) · [Releases](https://github.com/sysit/ohos-go/releases) · [Upstream README](README.upstream.md)

[![CI](https://github.com/sysit/ohos-go/actions/workflows/ohos.yml/badge.svg)](https://github.com/sysit/ohos-go/actions/workflows/ohos.yml)
[![Release](https://img.shields.io/github/v/release/sysit/ohos-go?display_name=tag&include_prereleases)](https://github.com/sysit/ohos-go/releases)

---

## 中文

### 这是什么

`golang/go` 的 fork，把 **OpenHarmony (OHOS) / HarmonyOS** 加成受支持的 `GOOS=openharmony`。基线是上游 **go1.27.5**（`VERSION` 与 `go version` 都报 `go1.27.5-ohos`）。

| 项 | 支持情况 |
|---|---|
| 目标平台 | `openharmony/arm64`（完整验证：构建 + 设备运行 + 能力链 14/14）<br>`openharmony/amd64`（构建期已验证：编译 / 链接 / 共享库 GC 解码；无 amd64 设备，**运行期未验**） |
| 预编译宿主 | **macOS Apple Silicon** (`darwin/arm64`)、**Linux x86-64** (`linux/amd64`) |
| 其他宿主 | 同样可 `cd src && ./make.bash` 自建（需要 Go ≥ 1.24.6 作 bootstrap）。Windows 不在验证矩阵内 —— 请用 Linux 包 / WSL2 |
| 产物形态 | 默认可执行文件为 **PIE**（解释器 `/lib/ld-musl-aarch64.so.1`）；支持 `-buildmode=c-shared`、`c-archive`、`plugin`、`shared`、`-asan` |

### 与官方 golang/go 的差异

- **新增平台** `GOOS=openharmony`（构建标签也是 `openharmony`）。为了保留标准库的 Linux 语义，运行时 `runtime.GOOS` 仍等于 `"linux"`；判断平台请用 `runtime.IsOpenharmony`。
- **musl 模拟 TLS**：使用通用动态 TLS 模型（`R_ARM64_TLS_GD` / `R_AMD64_TLS_GD`），纯 Go 产物和 `c-shared` 库可直接运行 / 加载在 OHOS 的 musl 进程中。
- **amd64 强制外部链接**：`openharmony/amd64` 每次构建都需要 `CGO_ENABLED=1` 和 OHOS SDK 的 clang（`--target=x86_64-linux-ohos`）；**arm64 纯 Go 构建不需要 SDK**（`CGO_ENABLED=0`）。
- **OHOS 专属标准库实现**：网络接口枚举与 MAC（`getifaddrs`/`AF_PACKET` + NDK 兜底）、`os/user` 沙箱 uid 兜底、musl 打包时区数据解析、`os.Rename` 尾斜杠补偿。系统根证书在应用域直接可用；用户自装 CA（`/data/certificates/user_cacerts`）暂取不到。
- **不支持**：`-race`（设备 39 位 VMA 装不下 race 堆，请在宿主上做竞态检测）、`-msan`；16 KB 页设备未实测。
- **真机执行限制**：商用真机的 `sh` 域和 app 域都拒绝 `exec` `/data/local/tmp` 与应用数据目录下的二进制。可执行文件可直接在**模拟器**上运行；真机上请把 Go 编成 **c-shared `.so`**，在 HAP 进程内由 N-API `dlopen` 加载。这是平台权限域限制，不是 Go 缺陷（细节见 `docs/go-upgrade-guide.md` §4.5）。

### 安装（约 1 分钟）

一键安装脚本（自动取最新 GitHub Release、校验 `sha256`、解包到 `~/go1.27.5-ohos`）：

```bash
curl -fsSL https://raw.githubusercontent.com/sysit/ohos-go/main/ohos-go-install.sh | sh
export PATH="$HOME/go1.27.5-ohos/bin:$PATH"
go version   # go version go1.27.5-ohos darwin/arm64   （Linux 上是 linux/amd64）
```

或手动安装：从 [Releases](https://github.com/sysit/ohos-go/releases) 下载 `go1.27.5-ohos-<宿主>.tar.gz` 和同名 `.sha256`，校验后 `cd ~ && tar xzf /path/to/...tar.gz`。

### 3 分钟快速上手

#### A. 编译可执行文件（arm64，不需要 OHOS SDK）

```bash
mkdir -p ~/hello-ohos && cd ~/hello-ohos
cat > main.go <<'EOF'
package main

import (
	"fmt"
	"runtime"
)

func main() {
	fmt.Println("hello from openharmony", runtime.GOOS, runtime.GOARCH,
		"IsOpenharmony:", runtime.IsOpenharmony)
}
EOF
go mod init hello-ohos

GOOS=openharmony GOARCH=arm64 CGO_ENABLED=0 go build -o hello .

# 推到模拟器上直接跑（目标以 `hdc list targets` 为准，默认 127.0.0.1:5555）
hdc -t 127.0.0.1:5555 file send hello /data/local/tmp/hello
hdc -t 127.0.0.1:5555 shell 'chmod +x /data/local/tmp/hello && /data/local/tmp/hello'
# → hello from openharmony linux arm64 IsOpenharmony: true
#   （runtime.GOOS 保持 "linux" 是刻意设计，见上）
```

#### B. 编译 `.so` 给 HAP 加载（真机与模拟器都适用）

真机上不能 `exec` 应用文件，所以把 Go 编成 c-shared 库，由 HAP 里的 N-API 代码 `dlopen` 调用。需要 cgo 和 OHOS SDK：

```bash
# SDK 根目录：macOS 上 DevEco Studio 默认是 /Applications/DevEco-Studio.app/Contents/sdk/default/openharmony
export OHOS_SDK=/path/to/openharmony
export CC="$OHOS_SDK/native/llvm/bin/clang --target=aarch64-linux-ohos \
  --sysroot=$OHOS_SDK/native/sysroot -D__MUSL__"

mkdir -p ~/hello-so && cd ~/hello-so
cat > main.go <<'EOF'
package main

import "C"

//export Add
func Add(a, b C.int) C.int { return a + b }

func main() {}
EOF
go mod init hello-so

GOOS=openharmony GOARCH=arm64 CGO_ENABLED=1 go build -buildmode=c-shared -o libhello.so .
```

把 `libhello.so` 放进 HAP 的 `entry/libs/arm64-v8a/`，N-API 里 `dlopen` 后调用 `Add(a, b)`。完整可跑夹具见 `misc/openharmony/loopbackhap`（`libgoprobe.so`）和 `misc/openharmony/cshared`。

#### C. amd64 目标（必须外部链接）

```bash
export OHOS_SDK=/path/to/openharmony
export CC="$OHOS_SDK/native/llvm/bin/clang --target=x86_64-linux-ohos \
  --sysroot=$OHOS_SDK/native/sysroot -D__MUSL__"
GOOS=openharmony GOARCH=amd64 CGO_ENABLED=1 go build -o app-amd64 .
```

### 四条硬前提

1. `$GOROOT/bin` 必须在 `PATH` 上（`go test` 靠它找到 `go_openharmony_<arch>_exec` 包装）。
2. `CC` 必须是 OHOS SDK 里 clang 的**绝对路径**（裸 `clang` 会命中宿主的 Apple/GNU clang，不认识 OHOS target）。
3. 不要改 `go.env` 里的 `GOTOOLCHAIN=local` —— 官方工具链编不出 `GOOS=openharmony`。
4. `GOARCH=amd64` 时 `CGO_ENABLED` 必须为 `1`。

### 文档

- [docs/ohos-toolchain-install.md](docs/ohos-toolchain-install.md) —— 安装、交叉编译、设备测试与已知限制
- [docs/ohos-release-notes-v1.27.5-ohos.md](docs/ohos-release-notes-v1.27.5-ohos.md) —— 最新版本发布说明
- [docs/go-upgrade-guide.md](docs/go-upgrade-guide.md) —— 移植实现与验收证据
- [docs/ohos-full-test-plan.md](docs/ohos-full-test-plan.md) —— 全量测试方案
- [README.upstream.md](README.upstream.md) —— 上游 golang/go 原始 README

---

## English

### What is this?

A fork of [golang/go](https://github.com/golang/go) that adds **OpenHarmony (OHOS) / HarmonyOS** as a supported `GOOS=openharmony`. It tracks upstream **Go 1.27.5** (`VERSION` and `go version` both report `go1.27.5-ohos`).

| Item | Status |
|---|---|
| Target platforms | `openharmony/arm64` (fully validated: build + on-device runtime + 14/14 capability probes)<br>`openharmony/amd64` (build-time validated: compile / link / shlib GC decoding; **runtime untested** — no amd64 device) |
| Prebuilt hosts | **macOS Apple Silicon** (`darwin/arm64`), **Linux x86-64** (`linux/amd64`) |
| Other hosts | Rebuild from source with `cd src && ./make.bash` (needs Go ≥ 1.24.6 as bootstrap). Windows is not in the validation matrix — use the Linux package or WSL2 |
| Artifacts | Executables are **PIE** by default (interpreter `/lib/ld-musl-aarch64.so.1`); supports `-buildmode=c-shared`, `c-archive`, `plugin`, `shared`, `-asan` |

### Differences from upstream golang/go

- **New platform** `GOOS=openharmony` (build tag `openharmony`). To preserve Linux semantics in the standard library, runtime `runtime.GOOS` stays `"linux"`; use `runtime.IsOpenharmony` to detect OHOS at run time.
- **musl emulated TLS** via the general-dynamic model (`R_ARM64_TLS_GD` / `R_AMD64_TLS_GD`), so pure-Go binaries and `c-shared` libraries run/load inside OHOS musl processes.
- **amd64 always requires external linking**: every `openharmony/amd64` build needs `CGO_ENABLED=1` and the OHOS SDK clang (`--target=x86_64-linux-ohos`). **arm64 pure-Go builds need no SDK** (`CGO_ENABLED=0`).
- **OHOS-specific stdlib implementations**: interface enumeration + MAC addresses (`getifaddrs`/`AF_PACKET` with NDK fallback), sandbox-uid fallback for `os/user`, musl packed-tzdata parsing, trailing-slash compensation in `os.Rename`. System root CAs work directly in the app domain; user-installed CAs (`/data/certificates/user_cacerts`) are not reachable yet.
- **Unsupported**: `-race` (39-bit VMA cannot host the race heap — run race tests on the host), `-msan`; 16 KB-page devices are untested.
- **Execution limits on devices**: on commercial devices both the `sh` and app domains refuse to `exec` binaries under `/data/local/tmp` or app data dirs. Executables run directly on the **emulator**; on real devices build a **c-shared `.so`** and load it in-process from a HAP via N-API `dlopen`. This is a platform permission-domain restriction, not a Go bug (see `docs/go-upgrade-guide.md` §4.5).

### Install (~1 minute)

One-liner (fetches the latest GitHub Release, verifies `sha256`, extracts to `~/go1.27.5-ohos`):

```bash
curl -fsSL https://raw.githubusercontent.com/sysit/ohos-go/main/ohos-go-install.sh | sh
export PATH="$HOME/go1.27.5-ohos/bin:$PATH"
go version   # go version go1.27.5-ohos darwin/arm64   (linux/amd64 on Linux)
```

Or manually: download `go1.27.5-ohos-<host>.tar.gz` and the matching `.sha256` from [Releases](https://github.com/sysit/ohos-go/releases), verify, then `cd ~ && tar xzf /path/to/...tar.gz`.

### 3-minute quickstart

**A. Executable (arm64, no OHOS SDK needed)** — runs on the emulator:

```bash
mkdir -p ~/hello-ohos && cd ~/hello-ohos
cat > main.go <<'EOF'
package main

import (
	"fmt"
	"runtime"
)

func main() {
	fmt.Println("hello from openharmony", runtime.GOOS, runtime.GOARCH,
		"IsOpenharmony:", runtime.IsOpenharmony)
}
EOF
go mod init hello-ohos

GOOS=openharmony GOARCH=arm64 CGO_ENABLED=0 go build -o hello .

# Push to the emulator (target per `hdc list targets`, default 127.0.0.1:5555)
hdc -t 127.0.0.1:5555 file send hello /data/local/tmp/hello
hdc -t 127.0.0.1:5555 shell 'chmod +x /data/local/tmp/hello && /data/local/tmp/hello'
# → hello from openharmony linux arm64 IsOpenharmony: true
```

**B. c-shared `.so` for a HAP (works on real devices and the emulator)** — needs cgo + OHOS SDK:

```bash
# SDK root: on macOS DevEco Studio defaults to /Applications/DevEco-Studio.app/Contents/sdk/default/openharmony
export OHOS_SDK=/path/to/openharmony
export CC="$OHOS_SDK/native/llvm/bin/clang --target=aarch64-linux-ohos \
  --sysroot=$OHOS_SDK/native/sysroot -D__MUSL__"

mkdir -p ~/hello-so && cd ~/hello-so
cat > main.go <<'EOF'
package main

import "C"

//export Add
func Add(a, b C.int) C.int { return a + b }

func main() {}
EOF
go mod init hello-so

GOOS=openharmony GOARCH=arm64 CGO_ENABLED=1 go build -buildmode=c-shared -o libhello.so .
```

Drop `libhello.so` into the HAP's `entry/libs/arm64-v8a/` and call `Add(a, b)` after `dlopen` from N-API. Runnable fixtures: `misc/openharmony/loopbackhap` (`libgoprobe.so`) and `misc/openharmony/cshared`.

**C. amd64 target (external linking required)**:

```bash
export OHOS_SDK=/path/to/openharmony
export CC="$OHOS_SDK/native/llvm/bin/clang --target=x86_64-linux-ohos \
  --sysroot=$OHOS_SDK/native/sysroot -D__MUSL__"
GOOS=openharmony GOARCH=amd64 CGO_ENABLED=1 go build -o app-amd64 .
```

### Four hard requirements

1. `$GOROOT/bin` must be on `PATH` (`go test` resolves `go_openharmony_<arch>_exec` from it).
2. `CC` must be the **absolute path** of the OHOS SDK's clang (a bare `clang` resolves to the host compiler and does not know the OHOS target).
3. Do not edit `GOTOOLCHAIN=local` in `go.env` — the official toolchain cannot build `GOOS=openharmony`.
4. For `GOARCH=amd64`, `CGO_ENABLED` must be `1`.

### Docs

- [docs/ohos-toolchain-install.md](docs/ohos-toolchain-install.md) — install, cross-compile, device tests, known limits
- [docs/ohos-release-notes-v1.27.5-ohos.md](docs/ohos-release-notes-v1.27.5-ohos.md) — latest release notes
- [docs/go-upgrade-guide.md](docs/go-upgrade-guide.md) — port architecture and verification evidence
- [docs/ohos-full-test-plan.md](docs/ohos-full-test-plan.md) — full test plan

---

## Upstream

The original upstream Go README is preserved in [README.upstream.md](README.upstream.md). Go source files are distributed under the BSD-style license found in [LICENSE](LICENSE).
