# OHOS Go 工具链 v1.27.4-ohos

**这是 `golang/go` 的 fork**，把 **OpenHarmony (OHOS)** 加成受支持的 `GOOS`。
基线是上游 **go1.27.4**（`VERSION` 文件是权威，值为 `go1.27.4-ohos`），OHOS delta 叠在其上。

**这是正式版**：目标平台（`openharmony/arm64`）在真实下游项目上编过、跑过、验过，
A/B/C 三层证据全部落在交付物本身上。**「正式」不是说覆盖面没有边界** —— 边界仍在
下面的「已知问题」里逐条写明。**edge 掉在边界外时表现为一段看不懂的链接器/加载器报错**，
而不是明确的功能缺失。

## 这个 cut 相对 v1.27.2-ohos-beta1 改了什么

| | v1.27.2-ohos-beta1 | v1.27.4-ohos |
|---|---|---|
| 上游基线 | go1.27.2 | **go1.27.4**（上游 26 个提交） |
| OHOS delta | net 接口表修复 | **review 修复 ×4、宿主侧签名、net MAC、os/user 沙箱兜底、rename 语义**（见下） |
| C 层已知 FAIL | 132（交付树口径） | **130**（= 上轮 −`nul1.go` 转绿 −`nilptr.go` 平台前提排除；名单见「验证到什么程度」） |

**1. 上游 go1.27.4 合入。** 26 个提交，主线是 **`cmd/go`/`cmd/cgo`/`cmd/link` 的
11 项供应链加固**，对下游直接相关的：

- **`cmd/cgo`/`cmd/link`**：cgo 符号名校验、`.syso` 拒绝、`#cgo` 指令里的
  `--sysroot`/`-target` 校验、`cgo_import_dynamic` 库名校验、pkg-config `.pc` 校验、
  `-Wl,` 拆分校验、GCC spec 文件识别收紧 —— **全部不影响对外 ABI**
  （下游 `LibXrayAPIVersion` 仍为 3，`CGoInvoke` 入口形状未变）；
- **`net/http`**：HTTP/1 server 因 `MaxBytesReader` 与 header 竞态崩溃；
- `cmd/compile`（PCALIGN、slice 边界）、`cmd/link`（`--dynamic-linker=` 形式）、FIPS140 收紧等。

合并按 `.claude/skills/merge-upstream/` 流程走：残留 diff 与 OHOS delta **逐字节相等**
（191 文件、+9397/−443），26 项特性锚点逐一核对在位。

**2. OHOS delta 本轮新增四组**（`git diff go1.27.4 main` 的功能性部分）：

- **宿主侧自签名 `GOOHOS_SIGN=1`**：`go` 命令在链接后用 SDK 的 `binary-sign-tool.jar`
  自签产物（接受自签的域/HAP 内可用）。配套修了 `cmd/link` 的 **`PT_TLS p_offset`** ——
  不修的话签名工具会改坏 TLS 程序头，二进制启动即 SIGSEGV。
  单文件签名用 `misc/openharmony/sign.sh`；测试扫描用 `runtests.sh --sign`。
  **边界**：签名解不开商用真机 `sh` 域的 exec 拒绝（见已知问题 5）。
- **`net` 接口表补 MAC**：`net.Interfaces()` 从 `getifaddrs` 的 AF_PACKET 记录取 MAC
  （NDK 兜底），另带 7 个不变量测试。真机 app 域实测：48 个接口、`wlan0` MAC 与
  `ifconfig` 一致。
- **`os/user` 沙箱兜底**：应用沙箱 uid 不在 `/etc/passwd` 时用 uid/gid/HOME 合成
  `user.Current()`，不再报错。
- **`os` rename 尾斜杠补偿**：OHOS 内核对带尾斜杠的 rename 吞掉斜杠而不是报
  `ENOTDIR`，按上游语义补正。
- 另有一组**对外部平台行为的修复**（2026-11 全面 review 的产物）：`-tls=GD` 不再外溢到
  其他平台的 arm64 c-archive/c-shared；musl 检测先看 `<features.h>`（glibc 不再被误判）；
  `net` 的 openharmony cgo 辅助收进专用文件（共享文件恢复零 delta、`!netgo` 标签补齐）。
  **这组让 fork 的 `go` 命令当通用工具链用时行为与上游一致** —— 用它编普通
  linux/darwin 产物不再有 OHOS 痕迹。

**3. 测试面**：`test/nilptr.go` 对 openharmony 排除（DefaultPIE 高位加载使 256MB 自检恒假，
实测 `&dummy≈0x55762a5ea0`；同上游 darwin/arm64 先例）；`runtests.sh` 续跑键带上运行模式。

## 拿到

两份预编译树（**免 `./make.bash`**），挑你宿主的那份：

| 宿主 | 文件 | 大小 |
|---|---|---|
| macOS Apple Silicon | `go1.27.4-ohos-darwin-arm64.tar.gz`（70 MiB） | — |
| Linux x86-64 | `go1.27.4-ohos-linux-amd64.tar.gz`（73 MiB） | — |

各带一个 `.sha256`（**字节级凭据是它**，`shasum -a 256 -c` 验）。
**本文件在包内、不写包自身的摘要与精确字节数**（自指，beta2 的教训）；包的 sha256
前缀看发布页正文。

> 两份资产的**树指纹**（`bin/go`+`gofmt`+两个 `_exec` 包装的合并 sha256）：
> darwin `eafc050faf4e…`、linux `a05af046d1d7…` —— darwin 那棵就是跑出 B/C 两层数字的
> 解包树（证据 MANIFEST 里有同一行）；linux 只做构建期验收。两棵树的 `bin/`
> **逐字节同源**（同一仓库、同一提交、同一 `make.bash` 配方）。

```bash
shasum -a 256 -c go1.27.4-ohos-darwin-arm64.tar.gz.sha256   # Linux 用 sha256sum -c
cd ~ && tar xzf /path/to/go1.27.4-ohos-<宿主>.tar.gz          # → ~/go1.27.4-ohos
export PATH="$HOME/go1.27.4-ohos/bin:$PATH"                         # 是功能开关，见下
```

**先读 `docs/ohos-toolchain-install.md`（在树里）** —— 四条硬前提（`bin` 上 `PATH`、`CC` 写
SDK clang 绝对路径、`go.env` 的 `GOTOOLCHAIN=local` 不要改、目标为 amd64 时 `CGO_ENABLED=1`）
各对应一个**指向错误方向**的报错，不知道就查不出来。

> **「免编译环境」指的是不用自己 `./make.bash` 造 Go 工具链**，不是不需要 SDK。
> 只要你编的是 **cgo** 产物（下游几乎都是），就仍然需要 OHOS SDK 的 clang 与 sysroot，
> `CC` 还得写成 SDK 里 clang 的**绝对路径**。纯 Go 的 arm64 产物才不需要 SDK。

## 支持矩阵

| | |
|---|---|
| 宿主 | **darwin/arm64、linux/amd64**，两份都是各自宿主上重建并实测的（见下）。其他宿主可自行 `make.bash` |
| 目标 | `openharmony/amd64`、`openharmony/arm64` |
| 设备侧执行 | 模拟器实测；商用真机 `sh` 域不能 exec `/data/local/tmp` 下任何文件（签名也一样），app 域也拒 app 数据 exec；真机可用 in-process 探针（见已知问题 5） |

> **「支持」的粒度不一样，别当成一样**：`arm64` 是**构建期 + 运行期都验过**（模拟器上跑了
> 262 个有测试的包）；`amd64` 只验到**构建期** —— 编译、链接、shlib gcprog 解码，
> 即宿主侧可验的全部，**运行期零证据**（无 amd64 设备，模拟器是 aarch64）。
> 且 `amd64` 目标要求 `CGO_ENABLED=1`，`CC` 的 `--target` 要换成 `x86_64-linux-ohos`。

## 验证到什么程度

前三条（A/B/C）各自独立，**结论不互相背书**（这是本项目反复吃过的教训）。
B/C 两层**都重跑在解包后的 darwin 交付物上**，不是开发树上：

| 层 | 覆盖什么 | 结果 |
|---|---|---|
| **A** 宿主编译器自测 | 编译器/链接器在宿主上的正确性 | **darwin/arm64：`./all.bash` 全量 ALL TESTS PASSED（461 ok / 0 FAIL，`GIT_CONFIG_GLOBAL=/dev/null`）**；linux/amd64 由 CI 门禁覆盖（本轮 push 双宿主绿，macos-15 首验通过） |
| **B** 交叉编译 + 设备执行 | 262 个**有测试的** std 包能不能编、能不能在设备上跑 | **240 PASS / 22 FAIL / 0 TIMEOUT / 0 WRAPPER**（在交付物解包树上，7.0 模拟器；**22 条 FAIL 名单与 v1.27.1/v1.27.2 交付基线逐条 diff 为零**，全为已知环境类） |
| **C** `test/` 编译器测试集 | 编译 + 链接 + 设备上运行 | **RUN 2745（含 `nilptr.go` 1 条 SKIP）/ FAIL 130**（在交付物解包树上。130 = 上轮交付 132 − `nul1.go` 转绿 − `nilptr.go` 平台前提排除；`R_ARM64_TLS_IE` 恰 125 条不变；`fixedbugs/issue10607.go` 本轮两树同形状 FAIL（`cgo is not enabled` 载体怪癖），不再随载体漂移） |
| **§4.2 能力链** | 九种能力逐项实测 | 全绿（见下表） |
| **端到端** | 真实下游项目构建 | v2rayHM 用本工具链编 `libxray.so`/`libsingbox.so` 退出 0，产物过全部检查（`GOOS=openharmony` 内嵌、`.tdata` PT_TLS、`R_AARCH64_TLSDESC`、导出集、`LibXrayAPIVersion=3` 与 native 侧对齐） |

## 能力表（每条都有设备上的实测证据）

> **2026-12-11 补记（证据来源更正）**：下表除 `-race` 一行（决策项）外，其余各行的证据发布时**并非出自本版交付物** ——
> 它们来自 2026-11-12 合并当天的那棵树（指纹 `da2cc0610e46…`），早于其后合入的 `tlsModelFor` 收窄、签名管线与
> `PT_TLS` 修正；`GOOHOS_SIGN` 一行的证据出自实现该功能的工作树。也就是说当时写的「本轮证据」不准确。
> 2026-12-11 已对本版交付物（解包后指纹 `eafc050faf4e…`，与发布资产同值）补测：HarmonyOS 7.0.0.107 模拟器上
> **14 项全部通过**（含签名后启动与 `GODEBUG=fips140=on|only` 下的 crypto 程序），**结论不变**。
> 流程更正见 `docs/go-upgrade-guide.md` §4.2。

| 能力 | 结论 | 本轮证据 |
|---|---|---|
| split identity | `goos=linux` + `IsOpenharmony=true` | `probe` 上设备 |
| 纯 Go 可执行 | 默认 buildmode 产出 PIE + musl 解释器，上设备跑通 | 解包树构建 + 模拟器执行 |
| cgo 可执行 | 同上（`Signal 11` 回归哨兵） | `cgomin` → `cgo ok 42` |
| `c-shared` | `dlopen(RTLD_NOW)`+`dlsym` → 42 | `cdriver dlopen` → `Add(40,2)=42` |
| `c-archive` | 静态链 → 42（macOS 须 `AR=llvm-ar`） | `cdriver link` → 42 |
| `plugin` | `plugin.Open`→`Lookup` → 42 | `hostplug` + `plug.so` |
| `shared` | `-linkshared` 宿主 + 设备侧 `libstd.so` → 42 | 本轮在 7.0 模拟器复验（`libstd.so` 71 MB） |
| `-asan` | 检出 heap-buffer-overflow 并 abort | `asandemo` → `ERROR: AddressSanitizer` + rc=2 |
| `GOOHOS_SIGN` | 产物被 `binary-sign-tool` 改坏 TLS 头的回归已修 | 签名后二进制启动正常 |
| `-race` | ❌ 不开门（决策，见已知问题 1） | — |

## 已知问题

### 1. `-race` 不可用（不开门）

**「不移植」是决策，不是欠债。** 四层闸：平台登记无 openharmony case（构建期一句干净报错）、
`runtime/race/race.go` 的 build constraint、race runtime 是预编译 blob（无 C++ 源码）、
race 堆硬编在 824 GiB 区间而设备只有 39 位 VMA。上游立场：平台自己调 VMA，Go 不适配。
替代：竞态在宿主上验（`GOOS=linux` + `-race`）；原生胶水层走 C++ 侧 `-fsanitize=thread`。
何时重估：OHOS 改 VA/页大小配置时（16KB 页下必然 ≥42 位，进 Go 允许集）。

### 2. x509 系统根：公共 CA 可用，**用户自装的不可用**

应用域直接可用、不需要任何 env：`/etc/ssl/certs` 命中 OHOS bundle 目录，读链逐环验过
（`ReadDir` → 非 softlink → `ReadFile` 191450 B → `AppendCertsFromPEM` 125/125）。
唯一真缺口：`/data/certificates/user_cacerts`（OHOS 用户 CA）应用域 EACCES → 用户自装 CA
取不到。要做得走 OHOS cert framework + cgo，是真特性不是补丁。

### 3. 非 PIE 的内部链接不支持 `R_ARM64_TLS_IE`

模拟器/真机的 musl 加载器对 `-shared` 产物的 TLS 模型要求，导致部分 `test/` 用例
（125 条）在链接期报 `cannot handle R_ARM64_TLS_IE (sym runtime.load_g) when linking internally`。
这是 C 层 130 条 FAIL 的主体，全部为载体限制。默认构建路径（PIE/c-shared）不受影响。

### 4. `hdc shell` 传不了 NUL

设备侧 stdio 的载体限制，影响部分测试输出比对，不影响正常产物。

### 5. 真机不能跑设备侧测试

商用真机的 `sh` 域不能 exec `/data/local/tmp` 下的**任何**文件 —— 未签名、
`GOOHOS_SIGN` 自签、复制系统二进制全拒（`u:object_r:data_local_tmp:s0` 标签所致）。
app 域也不是出口：签名 HAP 的进程（`o:r:debug_hap:s0`）同样拒绝 exec 应用数据目录里的
二进制。本轮所有设备侧结论出自模拟器。**真机上跑 Go 的现实路径是 HAP 内加载 c-shared
库**（下游 v2rayHM 即此形态；本轮的 in-process 探针在真机上验过接口表/MAC、
`user.Current()`、v4/v6 环回）。详见 `docs/go-upgrade-guide.md` §4.5 与
`docs/ohos-full-test-plan.md` §5.13。

### 6. 不要在设备上跑 `runtime/TestTracebackSystem`

该测试把构建机绝对路径烧进测试二进制，镜像 GOROOT 救不了。B 层 22 条 FAIL 里有它。

### 7. 覆盖度的坦白

- `amd64` 目标运行期零证据（无设备）。
- 16KB 页设备未实测（无硬件）；39 位 VMA 结论全部出自 4KB 页模拟器。
- 环回类限制（B 层 22 条 FAIL 的主体）是 **`sh` 权限域**的载体限制，不是 port 缺陷——
  已用应用域 HAP 夹具（`loopbackhap`）定案：同一台模拟器，应用域 `bind 127.0.0.1` 成功
  （7.0 上复验逐条同结论）。但这同时意味着：**通过 `hdc shell` 直接跑的测试看不到环回行为**，
  应用域的网络行为由下游真实项目与 in-process 探针覆盖。
- **运行期证据的边界**：端到端 VPN/TUN 收发在真机上的长稳证据出自 v1.27.1 工具链
  （30 分钟）；本版对下游只验到**编译期 + in-process 探针**。

## 与上一代（v1.27.2-ohos-beta1）的差异

- 基线 go1.27.2 → **go1.27.4**（供应链加固为主，全部不影响对外 ABI）；
- OHOS delta 新增：签名管线、net MAC、os/user 沙箱兜底、rename 语义、review 修复 ×4；
- C 层 FAIL 132 → **130**：`nul1.go` 转绿、`nilptr.go` 按平台前提排除（SKIP），其余名单零新增，
  `R_ARM64_TLS_IE` 仍恰 125；
- B 层 240/22 与上轮交付基线逐条相同（22 条全为已知环境类）；
- 已知问题新增 0 条；已知问题 5 按真机实测补全边界（签名与 app 域 exec）。

## 反馈

问题请到 <https://github.com/sysit/ohos-go> 提 issue；下游（v2rayHM）相关问题请附
`go version` 输出与 `CC` 的完整命令行。
