package toolinstall

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A daemon started by systemd, launchd or a desktop entry gets a bare
// environment: /usr/bin and little else. The owner's terminal knows the
// Android SDK, Maestro, Cargo, Go, Bun, Flutter and the rest because the
// login shell's profile sets them, so checks and agents that run fine by
// hand failed under the daemon ("maestro not in PATH", ANDROID_HOME empty).
// UseLoginEnv takes from the owner's login shell the PATH entries and the
// toolchain variables this process lacks, then adds the usual toolchain
// folders that exist on disk. It only adds: what the daemon already has
// stays as it is.

// toolchainVars are the variables toolchains are found by.
var toolchainVars = []string{
	"ANDROID_HOME", "ANDROID_SDK_ROOT", "ANDROID_NDK_HOME", "JAVA_HOME", "GOPATH", "GOROOT", "CARGO_HOME", "RUSTUP_HOME",
	"NVM_DIR", "PNPM_HOME", "BUN_INSTALL", "DENO_INSTALL", "VOLTA_HOME", "FLUTTER_ROOT", "PUB_CACHE", "PYENV_ROOT",
	"SDKMAN_DIR", "GRADLE_USER_HOME", "DOTNET_ROOT", "MAESTRO_HOME", "CHROME_PATH",
}

// toolchainDirs are folders, under the home folder, where toolchains put
// their programs; those that exist join PATH.
var toolchainDirs = []string{
	".local/bin", "go/bin", ".cargo/bin", ".bun/bin", ".deno/bin", ".maestro/bin", ".volta/bin", ".dotnet/tools",
	"flutter/bin", ".pub-cache/bin", ".npm-global/bin", ".yarn/bin", ".pyenv/bin", ".pyenv/shims",
	"Android/Sdk/platform-tools", "Android/Sdk/emulator", "Android/Sdk/cmdline-tools/latest/bin",
}

// loginEnv reads the environment of the owner's login shell; nil when it
// cannot (no shell, a shell that hangs, a non-Unix system).
func loginEnv(shell string) map[string]string {
	if shell == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	// Login and interactive: .profile, .zprofile and .bashrc/.zshrc are where
	// people set these. stdin is empty so nothing waits for input.
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", "env -0")
	cmd.Stdin = bytes.NewReader(nil)
	cmd.Env = append(os.Environ(), "BARNRAISE_LOGIN_ENV=1")
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return nil
	}
	env := map[string]string{}
	for kv := range bytes.SplitSeq(out, []byte{0}) {
		if k, v, ok := strings.Cut(string(kv), "="); ok && k != "" && !strings.ContainsAny(k, " \n") {
			env[k] = v
		}
	}
	return env
}

// mergePath appends to cur the entries of add it does not have.
func mergePath(cur string, add ...string) string {
	have := filepath.SplitList(cur)
	for _, d := range add {
		if d != "" && !slices.Contains(have, d) {
			have = append(have, d)
		}
	}
	return strings.Join(have, string(os.PathListSeparator))
}

// UseLoginEnv completes this process's environment from the owner's login
// shell and the usual toolchain folders (see above). It returns what it
// added, for the log.
func UseLoginEnv() []string {
	return useLoginEnv(os.Getenv("SHELL"), os.UserHomeDir, func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && st.IsDir()
	})
}

func useLoginEnv(shell string, home func() (string, error), isDir func(string) bool) []string {
	var added []string
	before := os.Getenv("PATH")
	if env := loginEnv(shell); env != nil {
		if p := env["PATH"]; p != "" {
			_ = os.Setenv("PATH", mergePath(os.Getenv("PATH"), filepath.SplitList(p)...))
		}
		for _, k := range toolchainVars {
			if v := env[k]; v != "" && os.Getenv(k) == "" {
				_ = os.Setenv(k, v)
				added = append(added, k)
			}
		}
	}
	if h, err := home(); err == nil {
		var dirs []string
		for _, d := range toolchainDirs {
			if p := filepath.Join(h, d); isDir(p) {
				dirs = append(dirs, p)
			}
		}
		_ = os.Setenv("PATH", mergePath(os.Getenv("PATH"), dirs...))
		// The Android SDK in its default place, when nothing named it.
		if sdk := filepath.Join(h, "Android", "Sdk"); isDir(sdk) {
			for _, k := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
				if os.Getenv(k) == "" {
					_ = os.Setenv(k, sdk)
					added = append(added, k)
				}
			}
		}
	}
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if !slices.Contains(filepath.SplitList(before), d) {
			added = append(added, d)
		}
	}
	return added
}
