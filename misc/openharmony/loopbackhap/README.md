# loopbackhap —— 应用域的权限边界探针

这个夹具回答**三个**都只能靠「换个权限域再问一次」才能回答的问题：

1. 应用域能不能 bind/listen `127.0.0.1`？（`LoopProbeAbility`）
2. 应用域能不能读到系统 CA 根？（`CertProbe`，见下半篇）
3. 应用域能不能 **exec 一个落地在应用数据目录的测试二进制**？（`AppRunAbility`，见 §3）

两个问题的共同形状：**同一个操作，`sh` 域失败、应用域成功** ——
所以「设备上做不到」这个结论在只观察过 `sh` 域时是不成立的。

## 问题一：应用域能不能 bind 127.0.0.1？

B 层全量（262 个有测试的 std 包交叉编译 + 设备执行）里有 **17 个包**（`net`、`net/http`、
`internal/trace`、`os/exec` 一族……）的 FAIL 都指向同一个症状：用例要在 `127.0.0.1`
上起监听，拿不到端口。设备侧报出来的是 nettest 掩盖过的
`tcp is not supported on linux/arm64`，看不出真正的 errno。

当时的候选解释有两条，**它们对「要不要发 beta」的结论完全相反**：

1. **`sh` 权限域限制** —— 设备上跑测试的是 `uid=2000(shell)` / `context=u:r:sh:s0`；
   OHOS 的 SELinux 策略不给 shell 域 `node_bind`，所以是**跑测试的方式**受限。
2. **port 缺陷** —— 我们的移植让 `net` 的监听路径在 OHOS 上坏了。

第 2 条会**阻塞 beta**（下游 v2rayHM / xray 全靠应用内听 `127.0.0.1` 做本地代理）。
区分两条的办法只有一个：**换一个权限域去 bind**。这个 HAP 就是那个「换域」的最小载体 ——
应用域是 `uid=200200xx`、`u:r:app:s0`，与 shell 域不是同一套策略。

## 它做什么

一个**刻意无窗口**的 `UIAbility`（`LoopProbeAbility`，不调 `loadContent`），在
`onWindowStageCreate()` 里用 `@ohos.net.socket` 依次跑五个探针，结果只走 hilog：

| 探针 | 动作 | 意义 |
|---|---|---|
| A | `bind 127.0.0.1:0` | 环回 IPv4 能不能拿到端口（随机端口，排除占用干扰） |
| B | `bind ::1:0`（family 2 = IPv6） | 环回 IPv6 |
| C | `bind 0.0.0.0:0` | 通配地址 |
| D | `listen 127.0.0.1:39321` | 固定端口 + 真正 `listen` |
| E | 对自己 `connect 127.0.0.1:39321` | **证明 D 是真 listener**，不是只 bind 成功 |

只有 E 成功才排除了「bind 能返回但没真监听」这种假绿。
`hilog` tag 是 `LoopProbe`，域 `0x9b01`。

## 怎么跑

```bash
DEVECO=/Applications/DevEco-Studio.app/Contents
export PATH="$DEVECO/tools/node/bin:$PATH"          # hvigorw 要 node

cd misc/openharmony/loopbackhap
"$DEVECO/tools/ohpm/bin/ohpm" install --all
"$DEVECO/tools/hvigor/bin/hvigorw" --mode module -p product=default \
    -p buildMode=debug assembleHap --no-daemon

hdc install -r entry/build/default/outputs/default/entry-default-unsigned.hap
hdc shell aa start -a LoopProbeAbility -b com.9bt.ohosloop
hdc shell hilog -x | grep -E 'LoopProbe|CertProbe'   # 两组探针，或先 hilog -r 清缓冲
```

**模拟器上不需要签名。** 上表那条 `hdc install` 装的是 `-unsigned.hap`，
模拟器照收（`install bundle successfully`）。`hvigorw` 只会对缺失的
`signingConfigs` 报一句 WARN 然后跳过签名。**这是模拟器的性质，不是 HarmonyOS 的保证** ——
商用真机只信华为 CA，换真机要重新走签名（`~/.ohos/config/` 里那套 `*.p12/*.cer/*.p7b`）。

事后清理：

```bash
hdc shell aa force-stop com.9bt.ohosloop
```

## 期望输出与判读

```
LoopProbe  A bind 127.0.0.1:0 OK -> local 127.0.0.1:39957
LoopProbe  B bind ::1:0 OK -> local ::1:60747
LoopProbe  C bind 0.0.0.0:0 OK -> local 0.0.0.0:58509
LoopProbe  D listen 127.0.0.1:39321 OK
LoopProbe  E connect 127.0.0.1:39321 OK
LoopProbe  E accepted inbound connection clientId=1 -> 环回 listener 真的能收
LoopProbe  === LoopProbe DONE ===
```

- **A~E 全 OK** → 那条 17 包 FAIL 类**已定性为 `sh` 权限域限制**，不是 port 缺陷。
  结论落在 `docs/ohos-full-test-plan.md` §5.7 与 `docs/go-upgrade-guide.md` §4.2。
- **A 或 D 失败** → 上面的分类是错的，需要重新定性，**它会阻塞 beta**。
  把 A 的 `describe(e)` 全文（`code`/`message`）、`hdc shell id`、以及
  `hdc shell hilog | grep avc` 一起留下来再判断。
- **B 失败但 A 通过**（只 IPv6 环回不行）→ 记成独立一条，不影响 A/D 的结论。

**确认跑在应用域里**：`hdc shell "ps -ef | grep ohosloop"` 应显示 `200200xx` 段的 uid
（6.1 上实测 `20020077`，7.0 上 `20020075`）。若显示的是 `2000(shell)`，那是启动方式错了，
探针结果不成立。

SELinux 域在 **HarmonyOS 7.0 变了**：`ps -ef` 不再打印域，要读
`hdc shell "cat /proc/<pid>/attr/current"` —— 6.1 是 `u:r:app:s0`，**7.0 的调试 HAP 是
`o:r:debug_hap:s0`**（`o:` 前缀、`debug_hap` 域）。两者都是应用域、都不是 `sh` 域，
结论一样；**别拿 `u:r:app:s0` 当 7.0 上的判据，会误判成「启动方式错了」**。

## 实测结果（2026-11-12，HarmonyOS 7.0 模拟器 `127.0.0.1:5557`）

`go1.27.4-ohos` 上 A–E 全 OK，与下面 2026-09-22 那轮逐条一致；CertProbe 同样全绿
（B 可读、C 191450 B 真 PEM、SC 非软链、F 仍 EACCES）。唯一差异是 SELinux 域变成
`o:r:debug_hap:s0`（见上）。完整输出存
`ohos-test-results/merge-1274-ohos7/capabilities.md`。

## 实测结果（2026-09-22，模拟器 `127.0.0.1:5555`）

五个探针全部 OK，进程 uid `20020077`（应用域）。独立旁证：同一个模拟器上
`com.9bt.transmissionbtm`（uid `20020076`）能 bind `0.0.0.0:51413` 与 `[fe80::…]:51413`。
**结论：17 包环回类是 `sh` 权限域限制，非 port 缺陷。**

## 问题二：应用域能不能读到系统 CA 根？

### 为什么问

B 层 `crypto/x509` FAIL，唯一报错是 `cert_pool_test.go:20: open /etc/ssl/certs: permission denied`
（出自 `TestCertPoolEqual` —— 它的**主题是池子相等语义**，`SystemCertPool()` 只是被 `t.Fatal`
护着的前置步骤。**所以这条 FAIL 说明的是「设备上取不到系统根」，不是「x509 坏了」**）。

release notes 当初据此让下游设 `SSL_CERT_FILE`，但那个处方有个已知硬伤：**包装不下发宿主 env**。
而更要紧的是另一个可能 —— `SystemCertPool()` 有三种结局，对下游意义完全不同
（`crypto/x509/root.go:153` `loadOnDiskRoots`）：

| `/etc/ssl/certs` | 结果 | 下游 |
|---|---|---|
| 可读且有 PEM | 返回系统根 | HTTPS ✅ |
| EACCES | 返回 error | HTTPS ❌ **响亮失败**（当时的状态） |
| ENOENT | **空池 + nil** | HTTPS ⚠️ **静默失败**（`roots.len()==0 && firstErr==nil` 走 `root.go:199`） |

第三格最坏：不报错，等 TLS 握手才报 unknown authority。而 `sh` 域观测到的 EACCES
（或 ENOENT）**不能外推** —— 环回那件事已经证明同一操作在两域结论相反。

### 探针

`entry/src/main/ets/entryability/CertRootProbe.ets`，在环回那组跑完后由
`LoopProbeAbility.runProbes()` 调起（同一进程、同一域）。逐路径 `open` 并分三态报出，
再对同一批路径 `lstat` 一次：

| 探针 | 路径 | 问什么 |
|---|---|---|
| A | `/etc` | 可搜索 vs 可读的分界 |
| B | `/etc/ssl/certs` | **Go 的 `certDirectories[0]`**，EACCES 的来源 |
| C | `/etc/ssl/certs/cacert.pem` | 镜像里的主 bundle（**不在** Go 的 `certFiles` 里） |
| D | `/etc/ssl/cert.pem` | 在 Go 的 `certFiles` 里（`root_linux.go:16`） |
| E | `/system/etc/ssl/certs/cacert.pem` | system 分区那份 |
| F | `/data/certificates/user_cacerts` | OHOS 用户 CA（对应 Android 的 `certs-added`） |
| S* | 同上各路径 | `lstat`：**是不是 symlink**（见下，这条是隐藏杀手） |

**为什么必须单独问 symlink**：Go 的 `readUniqueDirectoryEntries`（`root.go:206`）会跳过
**目标串里不含 `/` 的 symlink**。而 `/etc/ssl/certs` 下**只有 `cacert.pem` 一个条目** ——
若它是同目录软链，Go 会把它剔掉 → 空池 + nil error，正是上表最坏那格。
A–F 的 `open` 会跟着软链走，**看不出来**。
（ArkTS 的 `fs` 没有 `readlink`，只有 `lstat` ——够用：不是软链，问题就不存在。）

### 实测结果（2026-09-22，模拟器 `127.0.0.1:5555`，uid `20020077`）

```
A /etc                        -> OPEN OK isDir=true entries=202[CollaborationFwk,...]
B /etc/ssl/certs              -> OPEN OK isDir=true entries=1[cacert.pem]
C /etc/ssl/certs/cacert.pem   -> OPEN OK isDir=false size=191450 head="-----BEGIN CERTIFICATE--"
D /etc/ssl/cert.pem           -> code=13900002 No such file or directory
E /system/etc/ssl/certs/cacert.pem -> OPEN OK isDir=false size=191450 head="-----BEGIN CERTIFICATE--"
F /data/certificates/user_cacerts  -> code=13900012 Permission denied
SC lstat /etc/ssl/certs/cacert.pem -> symlink=false
SF lstat /data/certificates/user_cacerts -> symlink=false
SA lstat /etc                 -> code=13900012 Permission denied   ← 但 A 读得到，见下
```

**结论：应用域读得到系统根，Go 上游默认路径本来就覆盖 OHOS —— 不需要任何 env。**
逐环对齐（`root.go:183-197`）：`ReadDir` 成功（B）→ 条目非软链（SC）→ `ReadFile` 成功（C）
→ 同一份字节在宿主上 `AppendCertsFromPEM` **125/125 成功** → `roots.len() > 0` → `root.go:199` 返回池子。

上游 6 个 `certFiles` 在 OHOS **全 ENOENT**（探针 D 是一个样本；ENOENT 被 `os.IsNotExist` 忽略，
不占 `firstErr`），但 `certDirectories[0] = "/etc/ssl/certs"` 正好命中。

**顺带证伪了「x509 需设 `SSL_CERT_FILE`」那条处方** —— 那是把 `sh` 域限制当成了平台限制。

**真正的缺口只剩一条**：`F` 得 EACCES（而 `SF` 的 `lstat` 成功 ⇒ 该目录**存在**，只是不给应用读）
→ **用户自装 CA 取不到**。上游给 Android 加的两行（`root_linux.go:26-30`）照抄无效，
因为问题不是路径不对是权限不给。要支持得走 OHOS cert framework + cgo，是真特性不是补丁。

`SA` 得 EACCES 而 `A` 读得到，看似矛盾，其实不是：`lstat("/etc")` 要的是 `/etc` 自身的 `getattr`，
`open("/etc")` 要的是 `search`+`open`+`read`，OHOS 的策略在这两者上不同。**Go 不 lstat `/etc`**，无关结论。

**没做的**：没在应用域里跑真的 Go 二进制。证据是逐 syscall 对齐的，不是端到端的 ——
剩下的推断只有「ArkTS 的 `open` ≡ Go 的 `open`」。要端到端铁证得建 native 载体
（HAP + Go c-shared `.so` + N-API 胶水），判断是不值得。

两组探针在**同一次** `aa start` 里串行跑完（`LoopProbeAbility.runProbes()` 尾部调
`probeCertRoots()`），所以构建、安装、启动都只有一次。

## 工程文件是怎么来的（别手写那两个 json5）

`build-profile.json5`、`entry/build-profile.json5`、`oh-package.json5`、
`hvigorfile.ts`、`hvigor/hvigor-config.json5` 是从 DevEco 自带的脚手架**原样拷**的，
不是手写的：

- `plugins/codegenie-plugin/previewProject/` —— 整个工程骨架
- `plugins/codegenie-plugin/previewProjectTemplate/oh-package.json5` —— 注意用**这个**，
  `previewProject` 那份的 `@ohos/hamock@1.0.1-rc2` 已经不在 registry 里，
  `ohpm install` 会 `NOTFOUND`。模板那份的 `modelVersion` 同为 `5.0.0`，
  依赖/devDependencies 都是空的。

本仓库有一条 hook 禁止直接改这两个 `*.json5`（要改走 DevEco 的项目结构面板），
拷脚手架是既合规又不易错的路子。`local.properties`、`oh_modules/`、`build/`、
`.hvigor/` 都已在 `.gitignore` 里。

## 已知的无关干扰

- `hdc shell` 读不到应用沙箱（`/data/app/el2/...`），所以结果通道只能是 `hilog`。
- 视觉上它就是个白屏/无窗口应用 —— 这是故意的，见 `entry/src/main/ets/pages/Index.ets`
  的注释：加 UI 只会多一条与结论无关、却可能失败的路径。


---

## 问题三：应用域能不能 exec 一个测试二进制？（AppRunAbility + libapprun.so）

**问题**：B 层 22 个 FAIL 里 17 个是环回类，已证是 `sh` 域限制。能不能把**测试二进制**送进
应用进程去跑？`go test` 的 `-exec` 需要一个"能跑二进制"的载体，而 HAP 里没有现成的 exec API。

**载体**：

```
host                                   app process (o:r:debug_hap:s0, uid 2002007x)
apprun ──TCP (10.0.2.2 / hdc rport)──▶ AppRunAbility ──NAPI──▶ libapprun.so
                                                     │ 收 argv 帧 + ELF 帧
                                                     │ 写 filesDir/apprun/<name>、chmod 755
                                                     └─ fork/exec，stdout/stderr 接回 socket
```

- `entry/src/main/cpp/apprun.cpp`：NAPI 模块，导出 `run(host, port, destDir, fileName)`；
  worker 线程连回宿主，收 **argv 帧 + ELF 帧**（各 8 字节大端长度前缀），落地、`fork/exec`、
  退出码用 `\x00APPEXIT:<code>\n` 尾标回传。
- `entry/src/main/ets/entryability/AppRunAbility.ets`：无窗口 ability，从 `aa start --ps` 取
  `apprunHost` / `apprunPort` / `apprunName`，调 `apprun.run(...)`（`onCreate` 与 `onNewWant` 都要）。
- 宿主工具 `misc/openharmony/apprun`：

  ```bash
  cd misc && ../bin/go build -o /tmp/apprun ./openharmony/apprun   # 或 go run
  export PATH="$OHOS_SDK/toolchains:$PATH"
  /tmp/apprun -debug -target 127.0.0.1:5555 ./some.test -test.v
  /tmp/apprun -system-sh        # 诊断模式：不传二进制，跑应用域的 exec 探针
  ```

  默认让设备连 `10.0.2.2:P`（模拟器的宿主 NAT 地址，不需要 hdc 状态）；真机走 USB 时加 `-rport`，
  工具会做 `hdc rport tcp:P tcp:P` 让设备连 `127.0.0.1:P`（hdc 的 `fport rm` 有时删不掉
  反向规则，属于 hdc 的毛病，不碍事）。

**构建注意**：`hvigorw assembleHap` 需要 `DEVECO_SDK_HOME=$DEVECO/sdk` 与 `JAVA_HOME=$DEVECO/jbr/Contents/Home`
（`PackageHap` 要 Java；macOS 的 `/usr/bin/java` 是桩）。原生模块用 SDK 自带的 CMake/ninja，`hvigorw` 会调。

## 实测结果（2026-11-30，HarmonyOS 7.0 模拟器 `127.0.0.1:5555`）

| 观测 | 值 |
|---|---|
| 应用进程身份 | `uid=20020077`，`/proc/self/attr/current` = `o:r:debug_hap:s0` |
| 二进制落地 | `mode=100755`，`access(X_OK)=ok` |
| `execv(应用数据里的二进制)` | **EACCES**（未签名、宿主 jar 自签**都一样**） |
| `execv(/system/bin/toybox)` | **成功**（`id: bad uid 20020077`，toybox 不认识该 uid，但 exec 过了） |
| 把 toybox **复制**到应用数据再 exec | **EACCES** |
| `stat /bin/sh`、`/system/bin/sh` | 对 app 域 **EACCES**（连 stat 都不行） |

**判读**：不是"应用域不能 exec"，是"**应用数据目录里的文件不能 exec**"——
`app_data_file:file execute` 在 `debug_hap` 域被 SELinux 拒绝，签名不改变这一点
（`/system/bin/toybox` 能跑，说明 exec 通道本身是通的）。

**结论**：**"在 HAP 里跑 `go test`"在模拟器上不成立**；17 条环回 FAIL 仍是 `sh` 域载体限制。

**真机（2026-12-01，`4VM0125513000074` / HED-AL00 / HarmonyOS 7.0.0.130，API 26）**：

- `sh` 域：`/data/local/tmp` 里**任何**文件都不能 exec（未签名、宿主自签、从 `/system/bin` 复制的
  toybox，全部 `Permission denied`/rc=126）；`/system/bin/toybox` 本身能跑。
- HAP：未签名装不上（`code:9568320 error: no signature file`）；2026-12-01 晚用 DevEco 自动签名
  为 `com.9bt.ohosloop` 生成 profile 后，`entry-default-signed.hap` **安装成功**。
- **装上也仍然不能 exec**：app 域在 `o:r:debug_hap:s0`，`/system/bin/toybox` 能跑，但复制到 app
  数据目录的同一二进制 `exec → EACCES`；宿主 `GOOHOS_SIGN` 自签的 Go 探针同样 EACCES。
  ⇒ 本文的 exec 载体在这台设备上不成立（HAP 签名与二进制签名都改变不了）。
- **in-process 探针全绿**（`--ps goprobe 1`）：`uid=20020301`；`net.Interfaces()` 返回 48 个接口，
  `wlan0` MAC `42:4c:d8:6c:81:f3` 与 `ifconfig` 一致；`user.Current()` 兜底；
  `127.0.0.1`/`[::1]` 环回 listen+dial+read+reply 全通。
- 清掉装过的调试应用：`hdc -t 4VM0125513000074 uninstall com.9bt.ohosloop`。

真机 `sh` 域其余实测（`/etc/ssl/certs`、`/sys/class/net` 不可读，`ifconfig` 能读 MAC）
见 `docs/go-upgrade-guide.md` §4.5。

## in-process 载体：不 exec，直接把 Go 装进应用进程

exec 被拒不等于 app 域不可用：把 Go 代码编成 **c-shared `.so`**、放进 `entry/libs/arm64-v8a/`，
由 NAPI `dlopen` 调用即可。本夹具带了 `libgoprobe.so`（源码 `misc/openharmony/goprobe/`）：

```bash
# 1) 编 c-shared 探针，拷进 HAP 的 libs
OHOS_SDK=/Applications/DevEco-Studio.app/Contents/sdk/default/openharmony
cd misc && GOOS=openharmony GOARCH=arm64 CGO_ENABLED=1   CC="$OHOS_SDK/native/llvm/bin/clang --target=aarch64-linux-ohos --sysroot=$OHOS_SDK/native/sysroot -D__MUSL__"   ../bin/go build -buildmode=c-shared -o openharmony/loopbackhap/entry/libs/arm64-v8a/libgoprobe.so ./openharmony/goprobe
# 2) 重新打包安装，然后
hdc shell aa start -a AppRunAbility -b com.9bt.ohosloop --ps goprobe 1
hdc shell hilog -x | grep GoProbe
```

模拟器 app 域实测（`127.0.0.1:5555`）一次输出里同时拿到：

```
uid=20020077
net.Interfaces(): lo/eth0/wifi_eth/sit0/wlan0，eth0=52:54:00:12:34:56、wlan0=52:54:00:12:34:57
net.InterfaceAddrs(): 127.0.0.1/8, 10.0.2.15/24, ::1/128, fe80::...
user.Current(): 20020077/20020077//storage/Users/currentUser   ← os/user 兜底生效
os.TempDir(): /data/storage/el2/base/cache
loopback4: listen OK 127.0.0.1:40389; dial OK; read ping; reply pong
loopback6: listen OK [::1]:37221;  dial OK; read ping; reply pong
```

⇒ 这验证了 net 的 MAC 改动与 `os/user` 兜底，也把"环回是 `sh` 域限制"升级为 Go 代码级证据。
**它跑不了 `go test` 的测试二进制**（测试驱动要 exec），所以 B 层那 17 条环回 FAIL 不会因此消失。

复现：

```bash
/tmp/apprun -system-sh      # 一条命令复现上表：uid/上下文/toybox 直跑 vs 复制到 app 数据
```

细节与对测试计划的影响见 `docs/ohos-full-test-plan.md` §5.13。

---

## 拿到 debug profile 之后：真机装包与验证清单

需要的东西只有一个：**绑定 `com.9bt.ohosloop` + 真机 UDID 的华为 debug profile**。
本机 `~/.ohos/config` 里已有的 profile 都绑在别的 bundle 上，不能复用（复用会顶掉用户自己装的应用）。

### 1. 生成签名（DevEco，人工/账号步骤）

1. 用 DevEco 打开 `misc/openharmony/loopbackhap`，Project Structure → Signing Configs →
   勾选 **Automatically generate signature**（登录华为账号，真机已连接）；
2. 确认 `~/.ohos/config/` 下出现 `default_<工程名>_*.p12/.cer/.p7b`（本次是
   `default_loopbackhap_….{p12,cer,p7b}`），且 profile 的 `bundle-name` 是 `com.9bt.ohosloop`、
   `debug-info.device-ids` 含本机 UDID（`hdc -t 4VM... shell bm get -u` 核对）；
3. DevEco 会把 `signingConfigs` 写进 `build-profile.json5`（含本机路径与加密凭据）。
   **这段是本机信息，不要提交**：本仓库把它留在未修改状态，需要重新签名时在 DevEco 里
   Project Structure → Signing Configs 重新勾选一次即可（材料仍在 `~/.ohos/config`）。

### 2. 构建 + 安装

```bash
DEVECO=/Applications/DevEco-Studio.app/Contents
export PATH="$DEVECO/tools/node/bin:$DEVECO/jbr/Contents/Home/bin:$PATH"
export DEVECO_SDK_HOME="$DEVECO/sdk" JAVA_HOME="$DEVECO/jbr/Contents/Home"

# libgoprobe.so 是构建产物（entry/libs/ 已 gitignore），先编一次
OHOS_SDK=$DEVECO/sdk/default/openharmony
cd misc && GOOS=openharmony GOARCH=arm64 CGO_ENABLED=1 \
  CC="$OHOS_SDK/native/llvm/bin/clang --target=aarch64-linux-ohos --sysroot=$OHOS_SDK/native/sysroot -D__MUSL__" \
  ../bin/go build -buildmode=c-shared -o openharmony/loopbackhap/entry/libs/arm64-v8a/libgoprobe.so ./openharmony/goprobe

cd ../misc/openharmony/loopbackhap
"$DEVECO/tools/hvigor/bin/hvigorw" --mode module -p product=default -p buildMode=debug assembleHap --no-daemon
ls entry/build/default/outputs/default/*.hap     # 配了签名后应有 entry-default-signed.hap
hdc -t 4VM0125513000074 install -r entry/build/default/outputs/default/entry-default-signed.hap
```

### 3. 验证 A：in-process（MAC / user / 环回，不需要 exec）

```bash
hdc -t 4VM0125513000074 shell 'hilog -r'
hdc -t 4VM0125513000074 shell 'aa start -a AppRunAbility -b com.9bt.ohosloop --ps goprobe 1'
hdc -t 4VM0125513000074 shell 'hilog -x' | grep GoProbe
```

期望（与模拟器同形）：`uid=200202xx`；`interfaces` 含 `wlan0` 的 MAC；`user` 走兜底；
`loopback4/6` 都是 `listen OK … dial OK; read ping; reply pong`。

### 4. 验证 B：app 域 exec（决定“测试二进制”载体能不能成立）

```bash
export PATH="$OHOS_SDK/toolchains:$PATH"
/tmp/apprun -rport -target 4VM0125513000074 -system-sh
```

判读：

- `/system/bin/toybox -> exit 1`（能跑）但 `…/files/apprun/toybox -> exit 127`
  ⇒ 真机 app 域也拒绝 exec 应用数据文件（与模拟器同），“跑测试二进制”这条路在本机不成立；
  **2026-12-01 晚实测：签名 HAP 装好后这条结论不变**（`o:r:debug_hap:s0`，仍是 EACCES）；
- 两者都能跑 ⇒ **真机 app 域 exec 可用**，接着用
  `/tmp/apprun -rport -target 4VM0125513000074 ./strings.test -test.v`
  （先 `go test -c` 编一个）验证输出/退出码回传，再谈把 `runtests.sh` 接上 app 域。

> `-rport` 走 `hdc rport`（USB 真机必需）。hdc 的 `fport rm` 删反向规则不可靠，跑完用
> `hdc kill -r && hdc tconn 4VM0125513000074` 清一下即可（或忽略，规则随 hdc 重启消失）。
> 若 `rport` 不通（例如 hdc 版本问题），改用 `-host <宿主在设备侧可达的 IP>`（同一 Wi-Fi 时用 Mac 的局域网 IP），
> 工具会跳过 `rport` 直接让应用连过去。

### 5. 清理

```bash
hdc -t 4VM0125513000074 shell 'aa force-stop com.9bt.ohosloop'
```
