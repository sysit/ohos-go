# 华为 ohos_go `go1.26.7.ohosv1r1` 对比评审

> 2026-11-30。对象：`~/projects/ohos_golang_go-go1.26.7.ohosv1r1`（官方发布树，无 `.git`）。
> 基线：本仓库 `main`（`go1.27.4-ohos`）。**2026-12-01 晚补注**：main 在评审后又进了 2 个提交
> （CI 迁 macos-15、`test/nilptr.go` 排除 openharmony），对结论的影响见 §1 脚注。
> 目的：① 他们 1.24 → 1.26.7 做了什么值得吸收；② 他们的测试怎么做的，能否解释/消掉我们那批 FAIL。

---

## 0. 结论先行

**先纠正一个前提。** 我们项目的 1.24 起点就是他们的 1.24 树（本仓库 `67b6cc417b`），
所以"他们 1.24 → 1.26.7 做了什么"**不等于他们把整个 delta 又做了一遍**：
逐项核对后，**1.24 树里已经有** TLS 三模型 + `R_ARM64/AMD64_TLS_GD`、`objcheck` 测试动作、
`test/tls_*.s`、`getifaddrs` 接口表、`heapAddrBits=39` 及其测试、`-Wl,-z,global`、shlib 的 `addendMap`、
`.note.ohos.ident` 跳过、`api/go1.22.txt` 的 `IsOpenharmony` 登记、`-tls` 汇编开关、**以及 amd64 支持**。
这些是**同源血统**，不是这轮的新工作。

1. **1.24 → 1.26.7 的新增工作只有六类**：
   **① 设备内自举 + 代码签名**（唯一的大特性）、**② net 的 MAC 获取**、**③ `os/user.current()` 沙箱兜底**、
   **④ `os.Rename` 尾斜杠语义补偿**、**⑤ `os.TempDir()`**、**⑥ 一组真机内核语义的测试适配**（合计涉及 20 余个文件）；
   另外**删除了** amd64 目标、`.idea/`、两个 `Þ` 测试夹具。
2. **最值得吸收的是 ①，但不必照单全收**：他们为"设备内自举"写的签名/缓存/buildid 那套，
   今天在**宿主侧**就能用——我用 SDK 自带的 `binary-sign-tool.jar` 实测：
   `sign -selfSign 1` 可离线给交叉编译产物签名；**但必须同时修 `PT_TLS` 的 `p_offset`**，
   否则签名后的二进制启动即 **SIGSEGV（rc=139）**，修好后在模拟器上跑通（第 3.1 节有完整证据）。
   但这**不会**让交叉编译产物在商用真机的 `sh` 域可执行——2026-12-01 真机实测否定了这个希望：
   真机 `sh` 域拒绝 exec `/data/local/tmp` 里的**任何**文件（未签名、宿主自签、甚至从 `/system/bin`
   复制的 toybox，全部 rc=126），宿主自签也解不开（`docs/go-upgrade-guide.md` §4.5）。
3. **他们的测试不如我们，但方向值得借。** 测试相关改动 53 个文件里 **30 个与我们逐字节相同**（其余 23 个不同，多数是上游 1.27 重构叠加了同一 hunk）；
   实质性的新测试只有 1 个（net MAC 不变量，7 个用例）。他们**没有 CI / runner / 结果台账 / wrapper / 文档**。
   我们那 22 个 B 层 FAIL **没有一条被他们的 delta 修掉或跳过**——但有 **17 条（环回类）**本来预期能靠
   **换执行域**消掉（应用域 bind/listen/accept 已由 HAP 夹具证实）。**2026-11-30 实测翻案**：
   应用域可以收下并落地测试二进制，但 `execv` 被 SELinux 拒绝（`app_data_file:file execute`，签名与否一样），
   所以这条路在模拟器与商用真机（签名 HAP 也已试）上都不成立（§3.1 路线 B、测试计划 §5.13）。
4. **发布工程有硬伤，别当范本**：`VERSION` 写 `go1.26.7`，实际基线是 1.26 分支 2026-08-28 的提交
   （= go1.26.7 + 5 个之后的上游补丁）；`opGen.go` 是陈旧的生成文件；`gcc_musl_linux.c` 缺 `<features.h>`
   （glibc 会被误判成 musl，我们已修）；`test/tls_*.s` 的逗号分隔符让三个用例**从未真正校验过**（我们已修）；
   `crash_cgo_test.go` 的 `"openharmony/arm64"` 是死代码。

---

## 1. 口径：他们的"1.26.7"到底是什么

他们的发布树不是 git 仓库，只能靠我们的 upstream tag 反推基线（可复现，见附录）：

- `VERSION` = `go1.26.7`，但树的实际基线是 **`release-branch.go1.26` 的 `3cc00d9c2b`（2026-08-28）**，
  即 **go1.26.7 tag 之后还有 5 个上游提交**：

  | 提交 | 内容 |
  |---|---|
  | `3cc00d9c2b` | cmd/compile: fix mergelocals for arm32/s390x/riscv64 |
  | `e9fde2dea1` | debug/elf: use addend when applying ppc relocations |
  | `d19a1e81bc` | cmd/go/internal: fix copy paste error |
  | `dbe8fd98d7` | os: don't symlink on Root.Mkdir("symlink/") on openbsd |
  | `d1434dbd34` | internal/cpu: disable AVX+ on netbsd/amd64 |

  所以严格说，官方"1.26.7.ohosv1r1"= **go1.26.7 + 5 个之后的上游补丁 + OHOS delta**。
  直接拿 `git diff go1.26.7 <树>` 会把 8 个文件的上游改动误记成他们的工作（`debug/elf`、`internal/cpu`、
  `cmd/compile/.../mergelocals` 等）。
- 用 `3cc00d9c2b` 做基线后，他们的 OHOS delta = **154 个文件（132 改 + 22 新增）/ 5461 行**。
- 评审时的 delta（`90db406e05`）= **194 个文件（123 改 + 71 新增）/ 12519 行**
  （多出来的是文档、CI、wrapper 及其单测、`misc/openharmony` 夹具、amd64 支持、FIPS 修复等）。
  **2026-12-01 晚补注**：main 又进了 2 个提交（`150394bc50` CI 迁 macos-15、`805a126816`
  `test/nilptr.go` 排除 openharmony），现在 `git diff go1.27.4 main` = **195 文件 / +9615 −444**；
  下面的 70/76/6/2 逐文件对账**不受影响**（这两个文件都不在他们的 delta 里）。
- 逐文件对账（他们的 delta 文件 × 我们 HEAD）：

  | 关系 | 数量 | 含义 |
  |---|---|---|
  | 与我们逐字节相同 | **70** | 同一份血统，或我们原样移植过 |
  | 不同 | **76** | 绝大多数是 1.26→1.27 上游重构，或我们更宽/更严 |
  | 我们没有 | **6** | 自举/签名 4 个 + net MAC 2 个 |
  | 他们删掉 | **2** | `test/fixedbugs/issue27836.dir/Þ{foo,main}.go`（见 §5） |

- 他们的[更新公告]页面是前端渲染，抓不到正文；本报告全部基于**代码与上游 tag 的对账**，每条结论都给了路径。

[更新公告]: https://gitcode.com/openharmony-sig/ohos_golang_go/compare/release-branch.go1.24...go1.26.7.ohosv1r1

---

## 2. 1.24 → 1.26.7：实际变化

对齐点：本仓库 `67b6cc417b`（他们 1.24.5 树的导入点）。逐项核对"1.24 有没有"之后：

### 2.1 1.24 树里**已经有**的（= 我们的起点，不属于这轮新工作）

| 能力 | 证据 |
|---|---|
| TLS 三模型 `-tls=GD/IE/LE` + `R_ARM64_TLS_GD` + `R_AMD64_TLS_GD` + runtime `LOAD_TLS_G_R0` | `67b6cc417b:src/runtime/tls_arm64.h`、`objabi/reloctype.go`（含 amd64）、`test/tls_{le,ie,gd}.s` |
| `objcheck` 测试动作（编译 `.o` → `objdump` → 匹配机器码/重定位） | `67b6cc417b:src/cmd/internal/testdir/testdir_test.go` 含 `objcheck` |
| musl 检测 + C `environ` 捕获 | `runtime/cgo/{gcc_musl_linux.c,callbacks_musl_linux.go}` |
| `getifaddrs` 接口表（替换 netlink） | `net/interface_table_openharmony.go`（当时取 MAC 用 `SIOCGIFHWADDR`） |
| `heapAddrBits=39` + 导出常量 + 三个 page-alloc 测试跳过 | `runtime/malloc.go`、`heap_addr_bits_test.go` |
| `-Wl,-z,global`（OHOS dlopen 跟随 bionic，忽略 `RTLD_GLOBAL`） | `ld/lib.go` |
| shlib gcdata 的 `addendMap` | `ld/{lib,decodesym}.go`、`loader.go` |
| `.note.ohos.ident` 跳过、`api/go1.22.txt` 的 `IsOpenharmony` 登记 | — |
| **amd64 目标**（`rt0_openharmony_amd64.s`、x86 `asm6.go` 的 TLS_GD、`link/internal/amd64` 降级） | `67b6cc417b:src/runtime/rt0_openharmony_amd64.s` 等 |

### 2.2 1.26.7 **新增/修复**的（这轮真正的工作）

| # | 内容 | 代表文件 | 我们 |
|---|---|---|---|
| 1 | **早启 GODEBUG 的免分配修复**：1.24 的 `getGodebugEarly` 在 musl 分支里读 `/proc/self/environ`（`make`/`append`/`gostring`），而它跑在 `mallocinit` **之前** → 加载即崩。1.26.7 改成扫描 `libpreinit` 捕获的 C `environ` 指针，**全程不分配** | `runtime/proc.go`、`runtime1.go`、`os_linux.go` | ✅ 我们独立修过（`ce51b2141c`），代码与之一致 |
| 2 | **设备内自举 + 代码签名**（详见 §3.1） | 6 个新文件 + 7 处改动 | ❌ 没有 |
| 3 | **net MAC**：`SIOCGIFHWADDR` 被内核隐私策略拒绝 → 改读 `getifaddrs` 的 AF_PACKET + NDK 兜底 + 7 个不变量测试 | `net/interface_table_openharmony.go`、`net/cgo_mac_openharmony.go`（新）、`net/interface_mac_openharmony_test.go`（新） | ❌ 没有 |
| 4 | **`os/user.current()` 沙箱兜底**：应用沙箱 uid 不在 `/etc/passwd` | `os/user/cgo_lookup_unix.go` | ❌ 没有 |
| 5 | **`os.Rename` 尾斜杠语义补偿**：OHOS 内核会吞掉尾斜杠而不是 `ENOTDIR` | `os/file_unix.go`（+26） | ❌ 没有 |
| 6 | **`os.TempDir()` → `/data/local/tmp`**（照 android 先例） | `os/file_unix.go` | ❌ 没有（见 §3.3 的保留） |
| 7 | **真机内核语义的测试适配**：`TestPassFD` 先读后 `Wait`（SCM_RIGHTS 在发送进程退出时丢）、`Chtimes` 容忍 EACCES、`getwd` 4096→4000、`fallocate`/`outbuf` 容忍 EACCES、tsan（musl 不填 `uc_stack`）、bogo shim、`loopvar`/`fmahash` 的 `os.Environ()` | 见 §3.4 | ❌ 没有 |
| 8 | **`scripttest/setup.go` 的 `toolsub`**：`pkg/tool/openharmony_<arch>` | 同上 | ❌ 没有（只在设备上跑 `cmd/go` 测试时需要） |

### 2.3 1.26.7 **删除**的

| 删除项 | 判断 |
|---|---|
| **amd64 目标**（`rt0_openharmony_amd64.s`、`R_AMD64_TLS_GD`、x86 发射器、`link/internal/amd64` 的 TLSDESC 降级） | 相对他们自己的 1.24 是**能力回退**；我们保留，且修过 amd64 默认构建缺陷（roadmap ④⑤） |
| `.idea/` 目录 | 1.24 发布包**带 IDE 配置**，这轮清掉了（发布卫生） |
| `test/fixedbugs/issue27836.dir/Þ{foo,main}.go` | **失误**：`issue27836.go` 还写着 `// compiledir`，`.dir` 被删空 ⇒ 该用例必然失败。像是打包时非 ASCII 文件名丢失，修法应是修打包，不是删测试 |

### 2.4 他们**一直没修**的（我们已修，别回退）

- `runtime/cgo/gcc_musl_linux.c` 只含 `<stddef.h>`：glibc 只有包含其头文件后才定义 `__GLIBC__`，
  所以 `x_cgo_is_musl()` 在任何 libc 上都返回 1。我们的 `ad0d26ca` 加了 `<features.h>` 并配了单测。
- `src/cmd/compile/internal/ssa/opGen.go` 陈旧：树里的 `_gen/main.go`/`RISCV64Ops.go` 支持 `auxSizeAndAlign`，
  但 `opGen.go` 里 **0 处**（上游分支 4 处）⇒ 发布前没有用本树 generator 重新生成。
- `loopvar_test.go` 只改了 skip 文案、没改 `switch` 的 case；`crash_cgo_test.go` 加的 `"openharmony/arm64"`
  在 `platform := runtime.GOOS+"/"+runtime.GOARCH` 下永远匹配不到（死代码）。

---

## 3. 值得吸收的（按价值排序）

### 3.1 P0：代码签名 + 自举（含**已验证**的宿主侧签名方案）

**他们做了什么**：让 Go 工具链本身在 HarmonyOS 设备的应用沙箱里跑起来，并让 `go build`/`go test`
**每产出一个可执行文件就自动签名**（OHOS 上未签名/权限位不对的 ELF 不能执行）。四层设计：

| 层 | 文件 | 做法 | 关键坑 |
|---|---|---|---|
| 主机识别 | `cmd/internal/codesign/hos_sign.go`、`cmd/dist/harmonyos_{linux,other}.go` | `utsname.sysname == "HarmonyOS"`；`/data/storage/el2/base` 存在 ⇒ 应用沙箱 | split identity 下 `runtime.GOOS=="linux"`，build tag/head type 都区分不了 Linux 与 HarmonyOS，`uname` 是唯一稳定信号 |
| 缓存/临时目录 | `cmd/go/internal/cache/default.go`、`work/action.go` | 沙箱：`GOCACHE=/data/storage/el2/base/files/go-build`、`GOTMPDIR=/data/storage/el2/base/cache`；`hdc shell`：`~/.cache` 或 `/data/local/tmp` | 沙箱里没有 XDG，`HOME` 常未设，`os.UserCacheDir` 不可靠 |
| 构建期签名 | `work/exec.go`（`autoSignOutput`）、`ld/lib.go`（`elfCodeSign`）、`ld/main.go`、`cmd/dist/buildtool.go`、`bootstrap.bash`、`make.bash` | link 后签一次；`updateBuildID` 后重签；bootstrap 阶段（无 cmd/go 参与）由 linker 自己签，**失败即 fatal**；`bootstrap.bash` 对整棵 `bin/` 与 `pkg/tool/<goos>_<goarch>/` 逐个签 | 只签 `ET_EXEC`/`ET_DYN`（签 `ET_REL` 会破坏 `.o`）；签名工具**不改执行位**，必须自己 `chmod 770` |
| 与 buildid 共存 | `cmd/internal/buildid/rewrite.go`（排除 `.codesign` 段）、`work/buildid.go`（改完 buildid 重签）、`work/exec.go`（`PutExecutable` 挪到签名之后） | 签名覆盖 buildid、buildid 又覆盖签名，必须解耦 | 否则缓存里存的是未签名版本，或签名失效 |

两处只有自举才会碰到的细节：

- `ld/elf.go`：把 `PT_TLS` 的 `p_offset` 从 0 改成 `Segdata.Fileoff`——否则 `binary-sign-tool`
  会**改坏 `PT_TLS` 的 Filesz/Memsz**。
- `cmd/dist/buildtool.go`：交叉自举时 bootstrap 的 `go install` 会把工具装进 `bin/<GOOS>_<GOARCH>/`
  子目录，所以要 `glob bin/*_*/<name>` 兜底；`cmd/dist/main.go` 再用 `uname -s` 把 `gohostos` 改成 `openharmony`，
  否则 `toolchain1` 的输出布局对不上。
  （注意：`cmd/dist` 是由**官方 bootstrap 工具链**编译的，`runtime.IsOpenharmony` 在它眼里不存在，
  所以这里**不能**简单换成编译期常量——他们用 `uname` 是有原因的。）

#### 我今天实测的两条结论（这是本轮最硬的东西）

**A. 宿主侧自签名可行，不需要自举。** SDK 自带 `toolchains/lib/binary-sign-tool.jar`，
`-selfSign 1` 不需要 keystore/证书：

```bash
# 交叉编译一个 OHOS 程序（我们自己的 bin/go）
GOOS=openharmony GOARCH=arm64 CGO_ENABLED=0 ~/projects/ohos-go/bin/go build -o hello.ohos main.go

# 宿主侧自签名（Java 用 DevEco 自带的 JBR）
java -jar $OHOS_SDK/toolchains/lib/binary-sign-tool.jar sign -selfSign 1 \
     -inFile hello.ohos -outFile hello.signed
# → "Self-sign elf success" / "sign success"；display-sign 认 "code signature is self-sign"
```

**B. 但不修 `PT_TLS` 就签出坏二进制——这是实测的，不是推断。**

| 二进制 | 模拟器（127.0.0.1:5555，sh 域）结果 |
|---|---|
| 原始（未签名） | `hello ohos`，rc=0 |
| 签名、**未**修 `PT_TLS` | **`Signal 11`，rc=139（SIGSEGV）** |
| 签名、`PT_TLS.p_offset` 置非 0（模拟他们的修法） | `hello ohos`，rc=0 |

原因（`llvm-readelf -l` 实测）：原二进制 `PT_TLS` 是 `offset=0, filesz=0, memsz=0x10`；
签名后变成 `filesz=0x934c0, memsz=0x934d0`——签名工具把第一个 LOAD 段的尺寸套到了 `PT_TLS` 上。
把 `p_offset` 改成非 0（我手工写成 `0x1a0000`）后，签名工具只把它挪到 `0x1a9d38`，
`filesz=0, memsz=0x10` **保持不变**，二进制正常运行。
⇒ **`codesign` 与 `ld/elf.go` 的 `PT_TLS` 修正是必须成对出现的一对**，这也解释了他们的注释为什么写得那么具体。

#### 我们该怎么接（两条路线，可先后）

**路线 A（已落地，2026-11-30）：宿主侧签名 + `PT_TLS` 修正。**

| 步 | 落点 | 状态 |
|---|---|---|
| 1 | `src/cmd/internal/codesign/hos_sign.go` / `_other.go`：设备侧 `SignElf`（PATH 上的 `binary-sign-tool`）+ `HostIsHarmonyOS` / `InAppSandbox`；**不沿用他们的 gate**：沙箱内失败即 fatal，hdc shell 里失败只告警 | ✅ |
| 2 | `src/cmd/link/internal/ld/elf.go`：`PT_TLS.p_offset = Segdata.Fileoff`，**用 `buildcfg.GOOS == "openharmony"` 收窄**（他们对所有 ELF 目标生效） | ✅ |
| 3 | `src/cmd/go/internal/work/sign.go` + `exec.go`：`GOOHOS_SIGN=1` 时在 `updateBuildID` **之后**用 SDK jar 自签 `a.Target`；`linkShared` 同样签；链接缓存 key 带上签名配置 | ✅ |
| 4 | `misc/openharmony/sign.sh`、`ohosrun` 的 `OHOS_SIGN=1`、`runtests.sh --sign` | ✅ |
| 5 | 模拟器实测（`127.0.0.1:5555`）：`GOOHOS_SIGN=1 go build` / `go test -c` 产出 `.codesign` 段，`PT_TLS` 保持 `filesz=0`、`memsz=0x10`，签后二进制正常执行 | ✅ |
| 6 | **商用真机** `4VM0125513000074` 的 sh 域 exec 已签名二进制 | ❌ **2026-12-01 实测否定**：未签名、宿主自签、复制系统二进制全部 `Permission denied`（rc=126）；宿主自签不改变结果（最可能是 `data_local_tmp` 目录标签策略；真机 avc 日志不可读，无法与内核签名校验区分）（见 upgrade-guide §4.5） |

`GOOHOS_SIGN` 的边界：只在 `cfg.Goos == "openharmony"` 时生效；jar/java 缺失时**构建失败**
并提示 `GOOHOS_SIGN_JAR` / `JAVA_HOME`，绝不静默产出未签名二进制。宿主 `java` 的坑：macOS 的
`/usr/bin/java` 是桩，DevEco 的 JBR 优先。

**路线 B（已实测，2026-11-30）：应用域载体——传输通，exec 被策略拒绝。**

按计划先做探针，结论比预期糟。应用进程（`uid=20020077`，`o:r:debug_hap:s0`）能收下并落地测试二进制
（`mode=100755`、`access(X_OK)=ok`），但 **`execv` 返回 EACCES，未签名与宿主自签都一样**；
把能正常执行的 `/system/bin/toybox` **复制**到应用数据目录后同样 EACCES。
⇒ **不是"应用域不能 exec"，是"应用数据目录里的文件不能 exec"**（`app_data_file:file execute` 被 SELinux 拒绝）。

所以**"在 HAP 里跑 `go test`"在模拟器上不成立**，17 条环回 FAIL 不能靠它消掉。
**但 in-process 载体成立**：把 Go 代码编成 c-shared `.so` 随 HAP 加载（`misc/openharmony/goprobe`），
模拟器 app 域实测 `net.Interfaces()`（含 MAC）、`InterfaceAddrs()`、`user.Current()` 兜底、
`127.0.0.1`/`[::1]` 的 listen+dial+accept 全部工作（测试计划 §5.13 有原始 JSON）。
这验证了我们落地的 net MAC / os/user 改动，也把"环回是 `sh` 域限制"升级为 Go 代码级证据；
它跑不了测试二进制，所以 17 条 FAIL 仍在。

**真机（2026-12-01 晚，签名 HAP 装上后）**：DevEco 自动签名给 `com.9bt.ohosloop` 生成了绑定本机 UDID
的 debug profile，`entry-default-signed.hap` 安装成功。随后两件事：

- **app 域 exec 仍被拒**：`o:r:debug_hap:s0` 下 `/system/bin/toybox` 能跑，app 数据目录里的同一二进制
  `EACCES`；宿主 `GOOHOS_SIGN` 自签的 Go 探针也 `EACCES` ⇒ 华为的 codesign/自举路线在这台商用真机上
  **不能用来执行应用数据里的二进制**；
- **in-process 全绿**：`uid=20020301`、48 个接口（`wlan0` MAC 与 `ifconfig` 一致）、`InterfaceAddrs`、
  `user.Current()` 兜底、`127.0.0.1`/`[::1]` 环回都通过。

⇒ 结论定型：**测试二进制载体在真机无解；能验证的平台能力用 in-process 探针覆盖**，17 条环回 FAIL
确定是 `sh` 域载体限制（真机 Go 代码级证据）。
细节见 `docs/ohos-full-test-plan.md` §5.13；载体在 `misc/openharmony/loopbackhap`
（`AppRunAbility` + `entry/src/main/cpp/apprun.cpp`），宿主工具 `misc/openharmony/apprun`。
真机策略是否不同：**2026-12-01 已验，结论相同** —— 真机装签名 HAP（`o:r:debug_hap:s0`）、
送宿主自签二进制，`execv` 仍是 EACCES。华为注释里的“签名后可在应用沙箱执行”在这台设备上不成立。

**风险**：

- `binary-sign-tool` 在宿主是 **Java jar**（要 DevEco 的 JBR 或系统 Java），在设备是原生工具；
  CI（Linux）要么装 Java，要么用 Linux SDK 的对应工具——**需要在 CI 上验证**。
- 签名改变二进制字节：Go buildid 稳定（他们用 `.codesign` 排除），但**产物哈希不稳定**；
  我们 release 对账的 `bin/` 指纹口径要同步调整。
- 他们的 `bootstrap.bash` 在缺 `binary-sign-tool` 时**直接失败**——对"只想交叉编译、不需要签名"的宿主是误伤，
  移植时改成**告警 + 跳过**。
- ~~自签二进制是否被商用真机接受~~ **已验（2026-12-01）**：真机 `sh` 域连系统二进制副本都拒，
  签名与否无法区分；app 域里自签二进制同样 EACCES。
- ~~应用域 exec 的拒绝是否模拟器特有~~ **已验：不是**。真机签名 HAP（`o:r:debug_hap:s0`）同样拒绝
  app 数据目录 exec；能跑通的只有 in-process c-shared。

### 3.2 P0：net 的 MAC 获取

**现状（我们的）**：`src/net/interface_table_openharmony.go` 用 `SIOCGIFHWADDR` ioctl 取 MAC，失败静默留空。
他们的注释给出了平台事实：

> The HarmonyOS kernel security policy rejects the SIOCGIFHWADDR ioctl because MAC addresses are protected
> by privacy restrictions. Other socket ioctls, such as SIOCGIFINDEX and SIOCGIFMTU, are still permitted.

⇒ 华为据此把取 MAC 改成了 AF_PACKET + NDK。**但 2026-12-01 真机实测削弱了这个理由**：真机 `sh` 域
`toybox ifconfig -a` 能读出 `wlan0` 的 MAC（`42:4c:d8:6c:81:f3`），模拟器探针里 `SIOCGIFHWADDR`
也成功；被拒的是 `getifaddrs`/netlink（`sh` 域）与 `SIOCGIFINDEX`。真机 `sh` 域真正的问题是
**枚举**（getifaddrs EACCES），所以我们的 MAC 改动在 `sh` 域仍用不上。**真机 app 域实测（2026-12-01 晚）**：`net.Interfaces()`
返回 48 个接口、`wlan0` MAC 与 `ifconfig` 逐字节一致 ⇒ 我们的 getifaddrs/AF_PACKET 路径在真机 app 域工作。

**他们的做法**（`interface_table_openharmony.go` + `cgo_mac_openharmony.go`）：

1. 主来源：遍历 `getifaddrs` 的 **AF_PACKET** 记录，取 `sockaddr_ll.sll_addr`，
   只接受 `halen==6` 且非全零（隧道 4/16 字节、未配置接口的全零都排除）；
2. 兜底 1：`dlopen("libnet_ethernet.so")` → `OH_Ethernet_GetMacAddress`（NDK API 26+，一次拿全部以太网口）；
3. 兜底 2：`dlopen("libwifi_ndk.so")` → `OH_Wifi_GetDeviceMacAddress`，只用于 `wlan*`；
4. NDK 结构体**手写 ABI**（`net_ethernet_type.h` 不在 sysroot 里），注释要求与 NDK 头同步；
5. `dlopen` 用 `sync.Once` 一次，失败记住；所有失败**退化到空**，不报错。

**配套测试**（252 行 / 7 个用例，是他们测试工作里唯一的实质性新增）：

| 用例 | 断言 |
|---|---|
| `TestOHMacInterfaceInvariants` | 接口名不重复、`Index>0`、MAC 形状合法（6 字节、非全 0、非全 ff） |
| `TestOHMacLoopback` | `lo` 存在、`Index>0`、**无 MAC**、有地址 |
| `TestOHMacNameIndexRoundTrip` | `InterfaceByName`/`InterfaceByIndex` 与 `Interfaces()` 一致 |
| `TestOHMacSources` | 每个非空 MAC 必须来自三条合法路径之一——**防伪造** |
| `TestOHMacEthernetMapShape` | NDK 返回的 MAC 必须形状合法；**空 map 允许**（权限拒绝） |
| `TestOHMacWifiDeviceMac` | 两次调用稳定一致；`ok=false` 允许 |
| `TestOHMacConcurrentAccess` | 32 goroutine × 10 轮并发调 `Interfaces`/两个 NDK wrapper |

"**权限拒绝 ⇒ 允许为空；非空就必须合法且来源可证**"这个断言形状，正是我们 §8
"SKIP 必须可见、但不要用 SKIP 掩盖缺陷"的正确写法。**建议连测试一起移植**。
我们的 `interface_table_tags_test.go` 只测构建标签矩阵，不测运行时行为，两者互补。

**注意**：他们的构建约束是 `cgo && openharmony`（不带 `!netgo`），我们是 `cgo && !netgo && openharmony`，
且用测试钉住了"消费者与 cgo helper 的约束必须一起动"（`CGO_ENABLED=1 -tags netgo` 曾把包编不出来）。
**保留我们的约束**，否则 `-tags netgo` 会再次编译失败。

### 3.3 P1：`os/user`、`os.Rename`、`os.TempDir`

- **`os/user.current()`**：应用沙箱 uid 是动态分配的、不在 `/etc/passwd`，`lookupUnixUid` 直接失败。
  他们兜底构造 `User{Uid, Gid, Username: "<uid>", HomeDir: $HOME}`。
  下游拿 `user.Current()` 拼缓存/日志路径的代码会直接报错。**建议原样移植。**
- **`os.Rename` 尾斜杠**：OHOS 内核会**吞掉** `oldname` 末尾的 `/` 而不是返回 `ENOTDIR`，
  于是 `rename("file/", "x")` 在 OHOS 上会成功（Linux 上必须失败）。他们用 `runtime.IsOpenharmony` 守卫，
  在用户态补回 Linux 语义（`Lstat` + `ENOTDIR`/`ENOENT`）。**建议移植**（这是内核行为差异，不是测试问题）。
- **`os.TempDir()` → `/data/local/tmp`**：照 android 先例。但应用沙箱对 `/data/local/tmp` 未必可写，
  **建议先在探针里验证**；更稳的是由 runner 显式设 `TMPDIR` 到 app 数据目录。

### 3.4 P1：六处小而稳的测试/构建适配

| 文件 | 改动 | 为什么 |
|---|---|---|
| `src/cmd/cgo/internal/testshared/shared_test.go` | `resetFileStamps` 容忍 `os.IsPermission`（`Chtimes` 被 SELinux 拒绝） | 设备上"执行过的文件不能改时间戳"，否则整个 testshared 直接失败 |
| `src/syscall/syscall_unix_test.go` | `TestPassFD` 改成**先读 socket、后 `cmd.Wait()`** | 发送进程退出、socket 关闭时 SCM_RIGHTS 辅助数据会丢。**我们的症状是子进程 `failed to find unix fd`**，与"父进程读得太晚"不完全同形，**移植后要实测** |
| `src/os/getwd_unix_test.go` | 4096 → 4000 | 设备路径长度上限更小 |
| `src/cmd/link/internal/ld/{fallocate_test.go,outbuf_mmap.go}` | `EACCES` 与 `ENOTSUP/EPERM` 同等对待 | 设备 FS 拒绝 `fallocate` |
| `src/cmd/cgo/internal/testsanitizers/cshared_test.go` | tsan 在 OHOS 跳过（musl 不填 `uc_stack`） | 我们本来不开 tsan，但注释值得记进文档 |
| `src/cmd/compile/internal/loopvar/loopvar_test.go`、`ssa/fmahash_test.go` | `append(os.Environ(), …)` 而不是 `append(cmd.Env, …)` | `testenv.Command` 的 `cmd.Env` 为 nil 时，`append` 只得到那几个变量，`CC`/`PATH` 全丢。上游潜在 bug |

### 3.5 P2：`scripttest/setup.go` 的 `toolsub`

上游靠 `go env GOHOSTOS` 推 `pkg/tool/<goos>_<arch>`；OHOS 上 `runtime.GOOS=="linux"` 而目录是 `openharmony_<arch>`，
于是 `failed to find toolsub`。他们改成直接按 `openharmony` 拼。**只在设备上跑 `go test cmd/go` 时才需要**，
随自举一起做，现在做没有收益。

---

## 4. 测试：他们怎么测，我们怎么测

### 4.1 数量与结构

| | 他们 | 我们 |
|---|---|---|
| OHOS delta 文件 | 154 | 194 |
| 其中 `*_test.go` | 33 | 36 |
| 其中 script `.txt` | 14 | 14 |
| 其中 `.s` | 7 | 8 |
| 新的平台不变量测试 | **1 个文件 / 7 用例**（net MAC） | 8 个文件（wrapper 单测 5、musl 检测、interface 构建标签、TLS 模型） |
| 与对方逐字节相同的测试文件 | 30 / 53（其余多为上游漂移） | — |
| CI / runner / 结果台账 / 文档 | **无** | 有（`ohos.yml`、`runtests.sh`、`ohos-full-test-plan.md`） |
| 设备执行方式 | **自举：工具链跑在设备上**（`go test` 原生执行） | **交叉编译 + `-exec` wrapper** |

### 4.2 他们真正做对的三件事

1. **`objcheck`**：把"看 `-S` 文本"升级到"看 `objdump` 的机器码 + 重定位名"。没有它，
   `R_ARM64_TLS_GD` 这种"汇编器发得对不对"无法断言。我们已吸收，并修好了他们的分隔符 bug。
2. **平台不变量测试**：`heap_addr_bits_test.go`（39 位 VMA）与 net MAC 的 7 个用例。
   共同点是"**把一个平台假设写成会失败的测试**"，而不是写在注释里。
3. **权限容忍的断言**：MAC 允许为空、`resetFileStamps` 容忍 EACCES、`fallocate` 容忍 EACCES——
   把"环境不给"与"实现错了"分开，且**不隐藏**。

### 4.3 他们的测试盲点

- **从不在应用域验证权限类问题**：delta 里没有任何 loopback/unix socket/`/etc/ssl` 相关的 skip 或修复；
  唯一带 "loopback" 的是 `TestOHMacLoopback`（接口名，不是监听）。这与他们"自举跑在设备上"的假设一致：
  应用域里这些本来就能过——但**反过来说明他们的结论不能外推到 `sh` 域**。
- **没有内存纪律**：我们用 `-short` 挡掉 `archive/zip` 那个 16GB 用例（否则 4GB guest 直接 kernel panic，`docs/ohos-full-test-plan.md` §5.2），
  他们没有对应物——大概率没在 4GB 设备上跑过全量。
- **没有验收口径**：我们的判据是"FAIL 集合 ⊆ 已知类"（`docs/ohos-full-test-plan.md` §8）；他们树里没有任何结果记录。
- **`test/` 层没有分片/续跑**：125 条同因 FAIL 那种形态，没有 runner 就永远看不清。
- 他们自己的 `test/tls_*.s` 因逗号分隔符**从未真正校验过**（我们已修）；`crash_cgo_test.go` 的新 case 是死代码。
  ⇒ **"加了测试"与"测试真的在跑"是两件事。**

### 4.4 我们的 22 个 FAIL vs 他们的 delta

数据取自 `docs/ohos-full-test-plan.md` §5.8（交付物上 240 PASS / 22 FAIL）与 §5.12。

| 我们的 FAIL 类 | 包数 | 他们 delta 里有对应的修/跳吗 | 结论 |
|---|---|---|---|
| 环回 listen 被拒（`sh` 域） | **17** | **没有**（他们不在 `sh` 域跑） | 不能靠补丁消；**应用域载体已实测被 SELinux 否定**（§3.1 路线 B、测试计划 §5.13），仍按 `sh` 域载体限制登记 |
| `sh` 读不了 `/etc/ssl/certs` | 1 | 没有 | 同上；应用域已证可读（§5.3） |
| unix socket / `SCM_RIGHTS` | 1 | 有：`TestPassFD` 调整顺序 | **值得移植**，但我们的症状可能不同，需实测 |
| 设备权限模型（`os`、`time`） | 2 | 部分：`Chtimes` 容忍、`getwd` 长度、`os.Rename` 语义 | 移植后可能少几条；`linkat`/fifo/`/dev/null` 仍属权限类 |
| 设备无 C 编译器（9 个 cgo 用例）+ `TestTracebackSystem` | 1 | 没有（他们"启用"的两个 cgo crash 测试是死代码） | 不相关；`-trimpath` 是我们的正解 |

**结论：他们的 delta 没有修掉我们任何一条 FAIL**。本来能改变局面的"换执行域"已在模拟器上被
SELinux 否定（§3.1 路线 B），而他们把我们缺的签名/缓存/buildid 基础设施写完了——
那套东西在真机 `sh` 域仍然有用，只是救不了这 17 条。这个判断比"抄几个补丁"重要。

### 4.5 两件收尾（原建议）

1. **未做（暂缓）**：给 `runtests.sh` 的失败分类加"域"维度。app 域已确认不能执行测试二进制，
   现在只剩 `sh` 域与 in-process 两类，标签的收益下降；等有可 exec 的设备/域时再做。
2. **已完成**：`net/interface_mac_openharmony_test.go`——`sh` 域 skip、app 域/真机跑，
   并已用 `goprobe` 在真机 app 域验证 MAC（`wlan0` 与 `ifconfig` 一致）。

---

## 5. 不要照抄

| 他们的东西 | 问题 |
|---|---|
| 删除 `test/fixedbugs/issue27836.dir/Þ{foo,main}.go` | `issue27836.go` 仍写 `// compiledir`，`.dir` 为空 ⇒ 用例必然失败。修打包，不是删测试 |
| `opGen.go` 陈旧 | 生成文件与输入不一致（`auxSizeAndAlign` 0 处 vs 上游 4 处）。教训：`go generate` 后 `git diff` 必须为零，且用**本树**工具链生成 |
| `gcc_musl_linux.c` 缺 `<features.h>` | glibc 被误判 musl；我们已修（`ad0d26ca` + 单测），**不要退回** |
| 砍掉 amd64 | 相对他们自己的 1.24 是回退；我们是唯一保留 amd64 的树，别跟 |
| `cmd/api` 放行 `gitee/` 提案号 | 我们也照抄了（`api/go1.22.txt` + 检查器放行）。**技术债**：要么换数字占位，要么记进 `api/next/` 例外清单并在升级指南登记 |
| `PT_TLS` 修正**不设 GOOS 守卫** | 他们对**所有 ELF 目标**改 `p_offset`；我们应 `buildcfg.GOOS == "openharmony"` |
| `bootstrap.bash` 缺签名工具即失败 | 对"只交叉编译、不签名"的宿主是误伤；改成告警 + 跳过 |
| `cmd/dist/main.go` 的 `uname` 子进程探测 | 对自举必要（`cmd/dist` 由官方 bootstrap 工具链编译，看不到 `runtime.IsOpenharmony`），但别扩散到其他组件——我们有编译期信号 |
| `loopvar_test.go` 只改 skip 文案、`crash_cgo_test.go` 加死代码 | 无效改动，别当"他们支持了" |
| 硬编码 `/data/storage/el2/base/...` | 作为兜底可以，但必须让 `GOCACHE`/`GOTMPDIR` 环境变量优先（他们保留了上游 `GOCACHE=off` 错误路径，别"优化"掉） |

---

## 6. 我们在前面/比他们好的地方（保持住）

1. **amd64 目标**：他们砍了，我们保留且修过默认构建缺陷。
2. **FIPS 完整性**：他们 1.26.7 在 `cmd/internal/obj/fips140.go`、`ld/fips140.go`、`ld/data.go` 全部回到上游，
   即**没有我们的 `.rela.dyn` addend 回填修复**（§5.4）。他们含 crypto 的产物在 `GODEBUG=fips140=only` 下应当同样 panic
   （test plan §5.4 有完整机理）——这是一条可以回馈给他们的真缺陷。
3. **musl 检测**：`<features.h>`（§2.4）。
4. **netgo 构建约束**：我们的 `!netgo` + 构建标签矩阵测试；他们无条件走 cgo。
5. **`decodesym` 的静默回落**：我们把它改成 `Exitf`（静默错值比报错更坏，见 test plan §5.5）；他们保留静默回退。
6. **`DefaultPIE`**：我们把 openharmony 加进 PIE 默认（非 PIE 的 cgo 可执行文件会冻结 `runtime.tlsg` 的 TP 相对偏移，
   在 init 之前就 fault）；他们没加。
7. **测试基建**：wrapper（cwd/GOROOT 镜像/env 白名单）、`runtests.sh`（四态、续跑、失败分类）、
   结果台账与指纹、三层验收口径、HAP 夹具、CI。
8. **发布工程**：VERSION 与 tag 对齐、产物对账、`.gitignore` 吞 testdata 的教训。
9. **文档**：他们**没有任何 OHOS 文档**（delta 里 0 个 doc/README/misc 条目）。

---

## 7. 建议行动（按投入产出排序）

| # | 动作 | 工作量 | 验收 |
|---|---|---|---|
| 1 | **真机验证宿主侧签名** | ❌ 2026-12-01 | 商业化真机 `sh` 域拒绝 exec `/data/local/tmp` 的任何文件（含自签）；宿主自签不改变结果。结论：`sh` 域不可用；app 域也拒 app 数据 exec（见动作 5），真机只剩 in-process |
| 2 | `codesign` 包 + `PT_TLS` 修正 + 宿主侧签名（`GOOHOS_SIGN` / `sign.sh`） | ✅ 2026-11-30（真机边界 2026-12-01） | 模拟器已验（`.codesign` 段 + `PT_TLS` 不变 + 可执行）；真机：签名不改变 `sh`/app 域的 exec 拒绝，见动作 1/5 |
| 3 | net MAC + 7 个不变量测试（保留 `!netgo` 约束） | ✅ 2026-11-30（app 域实测 2026-12-01） | in-process c-shared 探针在**模拟器与真机** app 域都拿到 `wlan0` MAC（真机 42:4c:d8:6c:81:f3 与 ifconfig 一致）、`InterfaceAddrs` 正常；`sh` 域按设计 SKIP |
| 4 | `os/user` 兜底、`os.Rename` 尾斜杠、`Chtimes` 容忍、`getwd` 长度、`fallocate` EACCES、`TestPassFD` 顺序 | ✅ 2026-11-30 | 模拟器：rename 返回 `ENOTDIR`、`user.Current()` 正常；`TestPassFD` 卡在 `sh` 域 unix socket 权限（未验） |
| 5 | 应用域载体（HAP + `apprun`）跑 `go test` | ❌ 被策略否定（模拟器 + 真机签名 HAP） | `app_data_file:file execute` 被拒；真机装签名 HAP 后依旧；in-process c-shared 可验证平台能力，但跑不了测试二进制。见测试计划 §5.13 |
| 6 | 自举全量（四层）+ 设备内 `go build` | 1–2 周 | 只在真机/系统应用上才有意义，见 §5.13 |
| 7 | 回馈：FIPS、`<features.h>`、`opGen` 陈旧、`Þ` 删除、amd64 缺失 —— 整理成 issue/邮件 | 0.5d | 发到 openharmony-sig/ohos_golang_go |

**不建议现在做**：`scripttest` 的 `toolsub`（等自举）、任何 `-race` 投入（39 位 VMA 与 race runtime 的 48 位布局冲突）。

---

本次评审的方法已沉淀到：`.claude/skills/merge-upstream/SKILL.md` §9（外部树对比流程）、
`docs/go-upgrade-guide.md` §3.6（基线定位）与 §3.7（delta 分类清单）。

## 附录 A：可复现的核对命令

```bash
# 1. 他们的基线：go1.26.7 之后还有哪 5 个提交
git log --oneline go1.26.7..3cc00d9c2b

# 2. 把他们的树变成可 diff 的基线
git worktree add --detach /tmp/base126 3cc00d9c2b
diff -rq /tmp/base126 ~/projects/ohos_golang_go-go1.26.7.ohosv1r1 | grep -v '/\.git'

# 3. 他们的 OHOS delta（154 个文件）
diff -ur -N /tmp/base126 ~/projects/ohos_golang_go-go1.26.7.ohosv1r1 > /tmp/their_ohos.patch

# 4. 我们的 delta（194 个文件）
git diff go1.27.4 HEAD > /tmp/our_ohos.patch

# 5. 判断"1.24 有没有"：本仓库的导入点就是他们的 1.24 树
git show 67b6cc417b:src/runtime/tls_arm64.h | grep TLS_GD     # 有
git show 67b6cc417b:src/cmd/internal/testdir/testdir_test.go | grep objcheck  # 有
git show 67b6cc417b:src/net/cgo_mac_openharmony.go             # 不存在（1.26.7 才有）

# 6. 宿主侧签名 + PT_TLS 验证（本轮实测）
GOOS=openharmony GOARCH=arm64 CGO_ENABLED=0 bin/go build -o /tmp/hello.ohos main.go
java -jar $OHOS_SDK/toolchains/lib/binary-sign-tool.jar sign -selfSign 1 \
     -inFile /tmp/hello.ohos -outFile /tmp/hello.signed
$OHOS_SDK/native/llvm/bin/llvm-readelf -l /tmp/hello.signed | grep -A1 TLS
# 未修 PT_TLS 时：filesz 从 0 变成 0x934c0，设备上跑 → Signal 11 / rc=139
# 手工把 PT_TLS.p_offset 置 0x1a0000 后重签：filesz 保持 0，设备上跑 → hello ohos / rc=0
```

## 附录 B：未能核实的点（如实标注）

- 他们的[更新公告]正文抓不到（前端渲染），无法核对其自述的变更清单。
- 他们**是否真的在应用沙箱里跑过**这套自举工具链：树里没有脚本/文档/结果记录，只能从代码路径推断。
- **自签二进制是否被商用真机接受**：无法单独判断——真机 `sh` 域连**未签名的系统二进制副本**都拒绝
  （rc=126），拒绝发生在"目录可执行"这一层，签名与否看不出差异。真机执行需 app 域载体。
- `TestPassFD` 的顺序调整**是否足以**修复我们 `syscall` 的 `failed to find unix fd`（症状出现在子进程侧，不完全同形）。
- `os.TempDir()` 在应用沙箱里对 `/data/local/tmp` 的可写性。
- ~~应用域 exec 的拒绝是否模拟器特有~~ **已证实非模拟器特有**：真机装上用华为 debug profile 签名的
  HAP 后（`o:r:debug_hap:s0`），app 数据目录里的二进制仍 `EACCES`；in-process c-shared 则全绿。
- 宿主 jar 与设备原生 `binary-sign-tool` 的**签名结果是否等价**（我只验了宿主 jar + 模拟器执行）。
