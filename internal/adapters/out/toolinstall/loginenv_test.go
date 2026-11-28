package toolinstall

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The daemon gets the login shell's PATH entries and toolchain variables
// it lacks, and the toolchain folders that exist; what it had stays.
func TestUseLoginEnvAddsWhatTheLoginShellKnows(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{".maestro/bin", "Android/Sdk/emulator", "Android/Sdk/platform-tools"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	shell := filepath.Join(t.TempDir(), "fakesh")
	script := "#!/bin/sh\nprintf 'PATH=/opt/login/bin:/usr/bin\\0JAVA_HOME=/opt/jdk\\0HOME=/x\\0'\n"
	if err := os.WriteFile(shell, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("JAVA_HOME", "")
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "/already/set")
	added := useLoginEnv(shell, func() (string, error) { return home, nil }, func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && st.IsDir()
	})
	path := filepath.SplitList(os.Getenv("PATH"))
	if path[0] != "/usr/bin" || path[1] != "/bin" {
		t.Fatalf("what the daemon had comes first: %v", path)
	}
	for _, want := range []string{"/opt/login/bin", filepath.Join(home, ".maestro/bin"), filepath.Join(home, "Android/Sdk/emulator")} {
		if !slices.Contains(path, want) {
			t.Errorf("PATH lacks %s: %v", want, path)
		}
	}
	if os.Getenv("JAVA_HOME") != "/opt/jdk" || os.Getenv("ANDROID_HOME") != filepath.Join(home, "Android/Sdk") || os.Getenv("ANDROID_SDK_ROOT") != "/already/set" {
		t.Fatalf("vars: JAVA_HOME=%s ANDROID_HOME=%s ANDROID_SDK_ROOT=%s", os.Getenv("JAVA_HOME"), os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT"))
	}
	if !strings.Contains(strings.Join(added, " "), "JAVA_HOME") {
		t.Fatalf("added %v", added)
	}
}
