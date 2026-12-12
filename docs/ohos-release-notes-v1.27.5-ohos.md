# OHOS Go 工具链 v1.27.5-ohos

`golang/go` 的 fork，把 **OpenHarmony (OHOS)** 加成受支持的 `GOOS`。
基线是上游 **go1.27.5**（`VERSION` = `go1.27.5-ohos`）。

## 修改了什么

**上游 go1.27.5 —— 安全版本（27 个提交）**

- **安全修复**：`encoding/json`、`encoding/json/v2`、`mime`、`mime/multipart`、`net/http`。
  代理类应用直接用到的包，建议升级。
- **缺陷修复**：
  - `crypto/tls`：新增 `tlskex`、`tlsauth` 两个 `GODEBUG` 设置
  - `net`：`Resolver.LookupNetIP` 保留 IPv6 zone
  - `net/http`：到代理的连接不再使用 HTTP/2
  - `time`：超出最后一个时区转换点后按真实年长推算
  - `encoding/json`：`Indent` 遇到非空格的前缀/缩进、循环引用时的 `UnsupportedValueError.Value`
  - `cmd/compile`：unsafe.Pointer 算术不再被提升出循环、phiopt 的循环布尔、x86 SBB 标志等 4 项

**优化**

- HTTP/2 的 trailer 去重从 O(N²) 降为线性
- MIME 媒体类型解码、`encoding/json` 的错误路径减少了分配
- `mime/multipart` 不再为大的 content-disposition 头固定内存

**OHOS 侧**

- `cmd/dist` 对 `-race` 的支持判定与 go 命令对齐。原先两处相反，在 OHOS 原生宿主上跑
  `dist test` 会注册整套 race 用例然后全部失败；现在统一为不支持，并加了对账测试。

## 行为变化（下游需要知道的）

- **`crypto/tls`**：ClientHello 默认多带一个 P-384 key share；`GODEBUG=tlskex=` / `tlsauth=`
  取非法值会在包初始化时 panic。
- **模块校验**：`sum.golang.org` 的记录必须同时带 Ed25519 与 ML-DSA 两个签名。
  主流镜像（goproxy.cn、goproxy.io）已是双签；`go.sum` 齐全时不查 sumdb，不受影响。
  只有缓存里还是单签记录的镜像会报 `verifying … reading tree note`，可临时用
  `GOSUMDB="sum.golang.org https://sum.golang.org"` 绕开。
- **cgo 链接**：允许外部链接的对象里带内嵌 LLVM bitcode 段，并遵守 `CGO_LDFLAGS_ALLOW`。
  只是放宽校验，默认构建无变化。
- **FIPS**：`lib/fips140` 更新到 `v1.26.0`。

## 获取

| 宿主 | 文件 | 大小 |
|---|---|---|
| macOS Apple Silicon | `go1.27.5-ohos-darwin-arm64.tar.gz` | 70 MiB |
| Linux x86-64 | `go1.27.5-ohos-linux-amd64.tar.gz` | 73 MiB |

各带同名 `.sha256`。解包后目录是 `~/go1.27.5-ohos`，正是 v2rayHM 构建脚本的默认路径：

```bash
shasum -a 256 -c go1.27.5-ohos-darwin-arm64.tar.gz.sha256   # Linux 用 sha256sum -c
cd ~ && tar xzf /path/to/go1.27.5-ohos-<宿主>.tar.gz
export PATH="$HOME/go1.27.5-ohos/bin:$PATH"
```

四条硬前提（`bin` 上 `PATH`、`CC` 写 SDK clang 绝对路径、不要改 `go.env` 的
`GOTOOLCHAIN=local`、amd64 目标要 `CGO_ENABLED=1`）见树内 `docs/ohos-toolchain-install.md`。

## 验证

| 层 | 结果 |
|---|---|
| 宿主自测 `./all.bash` | darwin/arm64：462 ok / 0 FAIL；linux/amd64 由 CI 覆盖 |
| 263 个有测试的标准库包，设备上执行 | 241 PASS / 22 FAIL（22 条与上一版逐条相同，均为已知环境类） |
| 编译器测试集 `test/` | 2749 RUN / 130 FAIL（名单与上一版逐条相同） |
| 能力（cgo、c-shared、c-archive、plugin、shared、`-asan`、签名、FIPS、`-exec`） | 14 / 14 |
| 下游 | v2rayHM 用本版重编 `libxray.so` / `libsingbox.so`，产物形状正确（仅编译期） |

设备为 HarmonyOS 7.0.0.107 模拟器（aarch64）。`openharmony/amd64` 只验到构建期，运行期无证据。

## 已知问题

1. **`-race` 不可用**：race 堆需要 48 位 VMA，设备只有 39 位。竞态检测请在宿主上做。
2. **x509**：系统 CA 直接可用；用户自装 CA（`/data/certificates/user_cacerts`）应用域读不到。
3. **真机不能跑测试二进制**：商用真机的 `sh` 域和 app 域都拒绝 exec `/data/local/tmp`
   与应用数据目录下的文件。真机上 Go 以 c-shared 库的形式在 HAP 内加载。
4. **FIPS 模式下不要用打包重定位**：`GOFIPS140` 未关闭时加
   `-Wl,--pack-dyn-relocs=android` 这类选项，链接期不报错，产物启动即
   `fips140: verification mismatch`。默认链接路径不受影响。
5. 16 KB 页设备未实测；环回监听在 `hdc shell`（`sh` 域）下不可用，应用域正常。

## 反馈

问题请到 <https://github.com/sysit/ohos-go> 提 issue。
