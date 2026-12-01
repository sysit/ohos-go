// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// apprun: the native half of the app-domain test runner.
//
// The hdc shell domain cannot bind loopback ports or read several system
// paths, which is why a large part of the B-layer test suite fails there
// (docs/ohos-full-test-plan.md). This library runs a test binary inside an
// OpenHarmony *application* process instead:
//
//	host                      app process (app domain)
//	apprun.sh ──TCP──▶ libapprun.so ──fork/exec──▶ test binary
//
// The binary is streamed over the socket (the app cannot read the host's
// filesystem and an app-private data directory is not writable from hdc
// shell), written under the app's files directory, made executable, and run
// with stdout/stderr wired back to the same socket. The exit status follows in
// a trailer so the host can tell output from status.

#include <arpa/inet.h>
#include <dlfcn.h>
#include <fcntl.h>
#include <netinet/in.h>
#include <pthread.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>

#include <cerrno>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <ctime>
#include <string>
#include <vector>

#include "napi/native_api.h"

namespace {

constexpr size_t kMaxPayload = 512 << 20;  // 512 MiB is plenty for a test binary
constexpr char kExitMarker[] = "\x00APPEXIT:";

bool ReadFull(int fd, void* buf, size_t n) {
    char* p = static_cast<char*>(buf);
    while (n > 0) {
        ssize_t r = read(fd, p, n);
        if (r < 0) {
            if (errno == EINTR) continue;
            return false;
        }
        if (r == 0) return false;
        p += r;
        n -= static_cast<size_t>(r);
    }
    return true;
}

bool WriteFull(int fd, const void* buf, size_t n) {
    const char* p = static_cast<const char*>(buf);
    while (n > 0) {
        ssize_t w = write(fd, p, n);
        if (w < 0) {
            if (errno == EINTR) continue;
            return false;
        }
        p += w;
        n -= static_cast<size_t>(w);
    }
    return true;
}

uint64_t ReadBE64(const unsigned char* b) {
    uint64_t v = 0;
    for (int i = 0; i < 8; i++) v = (v << 8) | b[i];
    return v;
}

void ReportError(int fd, const std::string& msg) {
    std::string out = "apprun: " + msg + "\n";
    WriteFull(fd, out.data(), out.size());
}

int ConnectToHost(const std::string& host, int port) {
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) return -1;
    sockaddr_in addr{};
    addr.sin_family = AF_INET;
    addr.sin_port = htons(static_cast<uint16_t>(port));
    if (inet_pton(AF_INET, host.c_str(), &addr.sin_addr) != 1) {
        close(fd);
        return -1;
    }
    if (connect(fd, reinterpret_cast<sockaddr*>(&addr), sizeof(addr)) != 0) {
        close(fd);
        return -1;
    }
    return fd;
}

int Mkdirs(const std::string& path) {
    std::string cur;
    for (size_t i = 0; i < path.size(); i++) {
        cur.push_back(path[i]);
        if (path[i] == '/' && cur.size() > 1) {
            mkdir(cur.c_str(), 0770);
        }
    }
    return mkdir(path.c_str(), 0770);
}

// Read one length-prefixed frame.
bool ReadFrame(int fd, std::vector<char>* out, std::string* err) {
    unsigned char lenBuf[8];
    if (!ReadFull(fd, lenBuf, sizeof(lenBuf))) {
        *err = "reading frame length failed";
        return false;
    }
    uint64_t n = ReadBE64(lenBuf);
    if (n == 0 || n > kMaxPayload) {
        *err = "implausible frame length";
        return false;
    }
    out->resize(static_cast<size_t>(n));
    if (!ReadFull(fd, out->data(), out->size())) {
        *err = "reading frame failed";
        return false;
    }
    return true;
}

// Write one length-prefixed frame.
bool WriteFrame(int fd, const void* data, size_t n) {
    unsigned char lenBuf[8];
    for (int i = 0; i < 8; i++) lenBuf[i] = static_cast<unsigned char>((n >> (8 * (7 - i))) & 0xff);
    return WriteFull(fd, lenBuf, sizeof(lenBuf)) && WriteFull(fd, data, n);
}

// Write the received binary to destDir/<fileName>, make it executable.
std::string Materialize(int fd, const std::string& destDir, const std::string& fileName, std::string* err) {
    std::vector<char> data;
    if (!ReadFrame(fd, &data, err)) {
        return "";
    }
    Mkdirs(destDir);
    std::string path = destDir + "/" + fileName;
    unlink(path.c_str());
    int out = open(path.c_str(), O_CREAT | O_TRUNC | O_WRONLY, 0755);
    if (out < 0) {
        *err = std::string("creating ") + path + " failed: " + strerror(errno);
        return "";
    }
    bool ok = WriteFull(out, data.data(), data.size());
    close(out);
    if (!ok) {
        *err = "writing payload failed: " + std::string(strerror(errno));
        return "";
    }
    if (chmod(path.c_str(), 0755) != 0) {
        *err = std::string("chmod failed: ") + strerror(errno);
        return "";
    }
    return path;
}

void RunWorker(std::string host, int port, std::string destDir, std::string fileName) {
    int fd = ConnectToHost(host, port);
    if (fd < 0) {
        return;  // nowhere to report to
    }
    std::string err;
    // Frame 1: newline-separated argv (argv[0] is the program name).
    std::vector<char> argvFrame;
    if (!ReadFrame(fd, &argvFrame, &err)) {
        ReportError(fd, err);
        std::string trailer = std::string(kExitMarker) + "125\n";
        WriteFull(fd, trailer.data(), trailer.size());
        close(fd);
        return;
    }
    std::string argvJoined(argvFrame.begin(), argvFrame.end());

    // A diagnostic mode: run /system/bin/sh instead of a received binary, so
    // the host can tell "the app cannot exec anything" from "the app cannot
    // exec files in its own data directory".
    if (fileName == "system-sh") {
        std::string diag;
        const char* cands[] = {"/system/bin/sh", "/bin/sh", "/system/bin/toybox", "/system/bin/aa"};
        for (const char* cand : cands) {
            struct stat st;
            diag += std::string("cand ") + cand;
            if (stat(cand, &st) == 0) {
                char buf[64];
                snprintf(buf, sizeof(buf), " mode=%o", st.st_mode);
                diag += buf;
            } else {
                diag += std::string(" stat=") + strerror(errno);
            }
            diag += access(cand, X_OK) == 0 ? " access=ok" : " access=denied";
            diag += "\n";
        }
        auto readFile = [&](const char* path) {
            int f = open(path, O_RDONLY);
            if (f < 0) return std::string("<") + strerror(errno) + ">";
            char b[256] = {0};
            ssize_t n = read(f, b, sizeof(b) - 1);
            close(f);
            if (n <= 0) return std::string("<empty>");
            std::string v(b, static_cast<size_t>(n));
            while (!v.empty() && (v.back() == '\n' || v.back() == 0)) v.pop_back();
            return v;
        };
        diag += "selinux_enforce=" + readFile("/sys/fs/selinux/enforce") + "\n";
        diag += "current=" + readFile("/proc/self/attr/current") + "\n";
        diag += "exe=" + readFile("/proc/self/exe") + "\n";
        WriteFull(fd, diag.data(), diag.size());
        // Run one candidate and report how it ended, so a single invocation
        // answers "can this domain exec at all" and "can it exec files in its
        // own data directory" separately.
        auto tryExec = [&](const char* path, const char* arg0, const char* arg1) {
            pid_t p = fork();
            if (p == 0) {
                dup2(fd, 1);
                dup2(fd, 2);
                if (arg1 != nullptr) {
                    execl(path, arg0, arg1, nullptr);
                } else {
                    execl(path, arg0, nullptr);
                }
                std::string msg = std::string("exec ") + path + " failed: " + strerror(errno) + "\n";
                WriteFull(1, msg.data(), msg.size());
                _exit(127);
            }
            int st = 0;
            while (waitpid(p, &st, 0) < 0 && errno == EINTR) {
            }
            std::string msg = std::string("== ") + path + " -> ";
            if (WIFEXITED(st)) {
                msg += "exit " + std::to_string(WEXITSTATUS(st));
            } else if (WIFSIGNALED(st)) {
                msg += "signal " + std::to_string(WTERMSIG(st));
            } else {
                msg += "status " + std::to_string(st);
            }
            msg += "\n";
            WriteFull(fd, msg.data(), msg.size());
        };

        // 1. A system binary (allowed label).
        tryExec("/system/bin/toybox", "toybox", "id");

        // 2. The same binary copied into the app data directory (app_data_file).
        Mkdirs(destDir);
        std::string copyPath = destDir + "/toybox";
        int in = open("/system/bin/toybox", O_RDONLY);
        if (in >= 0) {
            int out = open(copyPath.c_str(), O_CREAT | O_TRUNC | O_WRONLY, 0755);
            if (out >= 0) {
                char buf[65536];
                ssize_t n;
                while ((n = read(in, buf, sizeof(buf))) > 0) {
                    WriteFull(out, buf, static_cast<size_t>(n));
                }
                close(out);
                chmod(copyPath.c_str(), 0755);
            }
            close(in);
        }
        tryExec(copyPath.c_str(), "toybox", "id");
        std::string done = "== done\n";
        WriteFull(fd, done.data(), done.size());
        std::string trailer = std::string(kExitMarker) + "0\n";
        WriteFull(fd, trailer.data(), trailer.size());
        close(fd);
        return;
    }

    // Frame 2: the ELF image.
    std::string path = Materialize(fd, destDir, fileName, &err);
    if (path.empty()) {
        ReportError(fd, err);
        std::string trailer = std::string(kExitMarker) + "125\n";
        WriteFull(fd, trailer.data(), trailer.size());
        close(fd);
        return;
    }

    // argvJoined is '\n'-separated; argv[0] is the program name.
    std::vector<std::string> parts;
    size_t start = 0;
    while (start <= argvJoined.size()) {
        size_t nl = argvJoined.find('\n', start);
        if (nl == std::string::npos) {
            parts.push_back(argvJoined.substr(start));
            break;
        }
        parts.push_back(argvJoined.substr(start, nl - start));
        start = nl + 1;
    }
    if (parts.empty() || parts[0].empty()) parts[0] = fileName;

    std::vector<char*> argv;
    argv.push_back(const_cast<char*>(parts[0].c_str()));
    for (size_t i = 1; i < parts.size(); i++) argv.push_back(const_cast<char*>(parts[i].c_str()));
    argv.push_back(nullptr);

    // TMPDIR must live in the app sandbox: t.TempDir() and many tests use it.
    std::string tmpDir = destDir + "/tmp";
    Mkdirs(tmpDir);
    setenv("TMPDIR", tmpDir.c_str(), 1);

    {
        struct stat st;
        std::string diag = "apprun: uid=" + std::to_string(getuid());
        if (stat(path.c_str(), &st) == 0) {
            char buf[128];
            snprintf(buf, sizeof(buf), " mode=%o size=%lld", st.st_mode, (long long)st.st_size);
            diag += buf;
        } else {
            diag += std::string(" stat=") + strerror(errno);
        }
        if (access(path.c_str(), X_OK) == 0) {
            diag += " access(X_OK)=ok";
        } else {
            diag += std::string(" access(X_OK)=") + strerror(errno);
        }
        diag += "\n";
        WriteFull(fd, diag.data(), diag.size());
    }

    pid_t pid = fork();
    if (pid < 0) {
        ReportError(fd, std::string("fork failed: ") + strerror(errno));
        std::string trailer = std::string(kExitMarker) + "125\n";
        WriteFull(fd, trailer.data(), trailer.size());
        close(fd);
        return;
    }
    if (pid == 0) {
        // Child: the socket is stdout and stderr. stdin is /dev/null.
        int devnull = open("/dev/null", O_RDONLY);
        if (devnull >= 0) dup2(devnull, 0);
        dup2(fd, 1);
        dup2(fd, 2);
        execv(path.c_str(), argv.data());
        fprintf(stderr, "apprun: execv(%s) failed: %s\n", path.c_str(), strerror(errno));
        _exit(127);
    }

    int status = 0;
    while (waitpid(pid, &status, 0) < 0 && errno == EINTR) {
    }
    int code = 125;
    if (WIFEXITED(status)) {
        code = WEXITSTATUS(status);
    } else if (WIFSIGNALED(status)) {
        code = 128 + WTERMSIG(status);
    }
    std::string trailer = std::string(kExitMarker) + std::to_string(code) + "\n";
    WriteFull(fd, trailer.data(), trailer.size());
    close(fd);
}

struct WorkerArgs {
    std::string host;
    int port;
    std::string destDir;
    std::string fileName;
};

void* WorkerMain(void* p) {
    WorkerArgs* a = static_cast<WorkerArgs*>(p);
    RunWorker(a->host, a->port, a->destDir, a->fileName);
    delete a;
    return nullptr;
}

napi_value Run(napi_env env, napi_callback_info info) {
    size_t argc = 4;
    napi_value args[4];
    napi_get_cb_info(env, info, &argc, args, nullptr, nullptr);

    auto getStr = [&](size_t i) -> std::string {
        if (i >= argc) return "";
        size_t len = 0;
        napi_get_value_string_utf8(env, args[i], nullptr, 0, &len);
        std::string s(len, '\0');
        napi_get_value_string_utf8(env, args[i], s.data(), len + 1, &len);
        return s;
    };
    std::string host = getStr(0);
    int port = 0;
    if (argc > 1) napi_get_value_int32(env, args[1], &port);
    std::string destDir = getStr(2);
    std::string fileName = getStr(3);
    if (fileName.empty()) fileName = "apprun.test";
    if (destDir.empty()) destDir = "/data/storage/el2/base/files/apprun";
    if (host.empty()) host = "10.0.2.2";

    auto* wa = new WorkerArgs{host, port, destDir, fileName};
    pthread_t th;
    int rc = pthread_create(&th, nullptr, WorkerMain, wa);
    if (rc != 0) {
        delete wa;
        napi_value ret;
        napi_create_int32(env, rc, &ret);
        return ret;
    }
    pthread_detach(th);
    napi_value ret;
    napi_create_int32(env, 0, &ret);
    return ret;
}

// goprobe loads the packaged Go c-shared library and returns its JSON report.
// The app domain cannot exec a binary from its data directory, so running Go
// platform code there means loading it in-process.
napi_value GoProbeNapi(napi_env env, napi_callback_info info) {
    const char* err = nullptr;
    void* h = dlopen("libgoprobe.so", RTLD_NOW | RTLD_LOCAL);
    if (h == nullptr) {
        err = dlerror();
    }
    using probe_fn = char* (*)();
    probe_fn fn = h != nullptr ? reinterpret_cast<probe_fn>(dlsym(h, "GoProbe")) : nullptr;
    char* s = fn != nullptr ? fn() : nullptr;
    std::string out;
    if (s == nullptr) {
        out = std::string("{\"error\":\"") + (err != nullptr ? err : "GoProbe not found") + "\"}";
    } else {
        out = s;
    }
    napi_value ret;
    napi_create_string_utf8(env, out.c_str(), out.size(), &ret);
    return ret;
}

napi_value Init(napi_env env, napi_value exports) {
    napi_property_descriptor desc[] = {
        {"run", nullptr, Run, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"goprobe", nullptr, GoProbeNapi, nullptr, nullptr, nullptr, napi_default, nullptr},
    };
    napi_define_properties(env, exports, sizeof(desc) / sizeof(desc[0]), desc);
    return exports;
}

}  // namespace

static napi_module g_apprunModule = {
    .nm_version = 1,
    .nm_flags = 0,
    .nm_filename = nullptr,
    .nm_register_func = Init,
    .nm_modname = "apprun",
    .nm_priv = nullptr,
    .reserved = {0},
};

extern "C" __attribute__((constructor)) void RegisterApprunModule(void) {
    napi_module_register(&g_apprunModule);
}
