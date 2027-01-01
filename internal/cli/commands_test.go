package cli

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/fazaimron27/envbind/internal/store"
)

func TestRunEnvSetListDelete(t *testing.T) {
	deps, stdout, stderr := testDeps()
	if code := Run([]string{"stash", "dev", "API_KEY=secret"}, deps); code != 0 {
		t.Fatalf("set code = %d, stderr = %q", code, stderr.String())
	}
	if strings.Contains(stdout.String()+stderr.String(), "secret") {
		t.Fatalf("secret leaked into output")
	}
	if code := Run([]string{"vault"}, deps); code != 0 || !strings.Contains(stdout.String(), "dev") {
		t.Fatalf("list code = %d out = %q", code, stdout.String())
	}
	if code := Run([]string{"burn", "dev"}, deps); code != 0 {
		t.Fatalf("delete code = %d stderr = %q", code, stderr.String())
	}
	stdout.Reset()
	if code := Run([]string{"vault"}, deps); code != 0 || strings.Contains(stdout.String(), "dev") {
		t.Fatalf("list after delete code = %d out = %q", code, stdout.String())
	}
}

func TestRunEnvUnset(t *testing.T) {
	deps, _, stderr := testDeps()
	if code := Run([]string{"stash", "dev", "A=1", "B=2"}, deps); code != 0 {
		t.Fatalf("set code = %d stderr=%q", code, stderr.String())
	}
	if code := Run([]string{"drop", "dev", "A"}, deps); code != 0 {
		t.Fatalf("unset code = %d stderr=%q", code, stderr.String())
	}
	env, err := deps.Store.Load(t.Context(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := env.Keys["A"]; ok || env.Keys["B"] != "2" {
		t.Fatalf("vars = %v", env.Keys)
	}
}

func TestRunInjectsEnvAndPropagatesExit(t *testing.T) {
	deps, _, stderr := testDeps()
	var got *exec.Cmd
	deps.Spawn = func(c *exec.Cmd) error { got = c; return nil }
	if code := Run([]string{"stash", "dev", "A=1"}, deps); code != 0 {
		t.Fatalf("set failed: %s", stderr.String())
	}
	if code := Run([]string{"exec", "dev", "--", "printenv", "A"}, deps); code != 0 {
		t.Fatalf("run code = %d stderr = %q", code, stderr.String())
	}
	if got == nil {
		t.Fatal("spawn not called")
	}
	if !strings.Contains(strings.Join(got.Env, "\n"), "A=1") {
		t.Fatalf("env missing A=1")
	}
	if len(got.Args) != 2 || got.Args[0] != "printenv" || got.Args[1] != "A" {
		t.Fatalf("args = %v", got.Args)
	}
}

func TestRunShellUsesGetenvSHELLAndFallback(t *testing.T) {
	deps, _, _ := testDeps()
	_ = Run([]string{"stash", "dev", "A=1"}, deps)
	var got *exec.Cmd
	deps.Spawn = func(c *exec.Cmd) error { got = c; return nil }
	deps.Getenv = func(string) string { return "/bin/bash" }
	if code := Run([]string{"deploy", "dev"}, deps); code != 0 {
		t.Fatalf("shell code = %d", code)
	}
	if got.Path != "/bin/bash" || !contains(got.Args, "-i") {
		t.Fatalf("path=%q args=%v", got.Path, got.Args)
	}
	if !contains(got.Env, "A=1") {
		t.Fatalf("env missing A=1")
	}
	deps.Getenv = func(string) string { return "" }
	if code := Run([]string{"deploy", "dev"}, deps); code != 0 {
		t.Fatalf("fallback shell code = %d", code)
	}
	if got.Path != "/bin/sh" {
		t.Fatalf("fallback path = %q", got.Path)
	}
}

func TestRunMissingProfile(t *testing.T) {
	deps, _, stderr := testDeps()
	called := false
	deps.Spawn = func(*exec.Cmd) error { called = true; return nil }
	if code := Run([]string{"exec", "nope", "--", "true"}, deps); code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	if called {
		t.Fatal("spawn called for missing binding")
	}
	if !strings.Contains(stderr.String(), "not found") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

type fakeExitErr int

func (e fakeExitErr) Error() string { return "exit" }
func (e fakeExitErr) ExitCode() int { return int(e) }

func TestRunShellPropagatesExitCode(t *testing.T) {
	deps, _, _ := testDeps()
	_ = Run([]string{"stash", "dev", "A=1"}, deps)
	deps.Spawn = func(*exec.Cmd) error { return fakeExitErr(7) }
	if code := Run([]string{"deploy", "dev"}, deps); code != 7 {
		t.Fatalf("code = %d, want 7", code)
	}
	if code := Run([]string{"exec", "dev", "--", "true"}, deps); code != 7 {
		t.Fatalf("run code = %d, want 7", code)
	}
	rerr := errors.New("boom")
	deps.Spawn = func(*exec.Cmd) error { return rerr }
	if code := Run([]string{"exec", "dev", "--", "true"}, deps); code != 1 {
		t.Fatalf("generic error code = %d, want 1", code)
	}
	_ = store.ErrNotFound
}

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

func TestRunInjectsIntoRealShell(t *testing.T) {
	cases := []struct {
		name string
		cmd  []string
		bin  string
	}{
		{"sh", []string{"sh", "-c", `printf %s "$DEMO_VAR"`}, "sh"},
		{"fish", []string{"fish", "-c", `printf %s "$DEMO_VAR"`}, "fish"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := exec.LookPath(c.bin); err != nil {
				t.Skip(c.bin + " not installed")
			}
			deps, stdout, stderr := testDeps()
			deps.Spawn = func(cmd *exec.Cmd) error { return cmd.Run() }
			if code := Run([]string{"stash", "dev", "DEMO_VAR=hello world"}, deps); code != 0 {
				t.Fatalf("set failed: %s", stderr.String())
			}
			args := append([]string{"exec", "dev", "--"}, c.cmd...)
			if code := Run(args, deps); code != 0 {
				t.Fatalf("run code = %d stderr = %q", code, stderr.String())
			}
			if stdout.String() != "hello world" {
				t.Fatalf("stdout = %q, want %q", stdout.String(), "hello world")
			}
		})
	}
}

func TestExportPrintsShellCode(t *testing.T) {
	deps, stdout, stderr := testDeps()
	if code := Run([]string{"stash", "dev", "API_KEY=it's secret"}, deps); code != 0 {
		t.Fatalf("set code = %d stderr=%q", code, stderr.String())
	}
	deps.Getenv = func(k string) string {
		if k == "SHELL" {
			return "/usr/bin/fish"
		}
		return ""
	}
	stdout.Reset()
	if code := Run([]string{"arm", "dev"}, deps); code != 0 {
		t.Fatalf("export code = %d stderr=%q", code, stderr.String())
	}
	want := "set -gx API_KEY 'it\\'s secret'\n"
	if stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
}

func TestExportUnknownShell(t *testing.T) {
	deps, _, stderr := testDeps()
	_ = Run([]string{"stash", "dev", "A=1"}, deps)
	if code := Run([]string{"arm", "--shell", "/usr/bin/tcsh", "dev"}, deps); code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "unsupported shell") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestDefaultBindingUsedWhenNameOmitted(t *testing.T) {
	deps, stdout, stderr := testDeps()
	deps.Config.DefaultBinding = "dev"
	if code := Run([]string{"stash", "dev", "A=1"}, deps); code != 0 {
		t.Fatalf("stash failed: %s", stderr.String())
	}
	var got *exec.Cmd
	deps.Spawn = func(c *exec.Cmd) error { got = c; return nil }
	if code := Run([]string{"exec", "--", "printenv", "A"}, deps); code != 0 {
		t.Fatalf("exec code = %d stderr = %q", code, stderr.String())
	}
	if got == nil || !contains(got.Env, "A=1") {
		t.Fatalf("default env not injected: %v", got)
	}
	deps.Getenv = func(k string) string {
		if k == "SHELL" {
			return "/usr/bin/bash"
		}
		return ""
	}
	stdout.Reset()
	if code := Run([]string{"arm"}, deps); code != 0 {
		t.Fatalf("arm code = %d stderr = %q", code, stderr.String())
	}
	if stdout.String() != "export A='1'\n" {
		t.Fatalf("arm stdout = %q", stdout.String())
	}
	if code := Run([]string{"deploy"}, deps); code != 0 {
		t.Fatalf("deploy code = %d stderr = %q", code, stderr.String())
	}
}

func TestConfigSetGetShowInit(t *testing.T) {
	deps, stdout, stderr := testDeps()
	path := t.TempDir() + "/config.json"
	deps.Getenv = func(k string) string {
		if k == "ENVBIND_CONFIG" {
			return path
		}
		return ""
	}
	if code := Run([]string{"config", "set", "default_binding", "dev"}, deps); code != 0 {
		t.Fatalf("set code = %d stderr = %q", code, stderr.String())
	}
	stdout.Reset()
	if code := Run([]string{"config", "get", "default_binding"}, deps); code != 0 || strings.TrimSpace(stdout.String()) != "dev" {
		t.Fatalf("get code = %d out = %q", code, stdout.String())
	}
	stdout.Reset()
	if code := Run([]string{"config", "show"}, deps); code != 0 || !strings.Contains(stdout.String(), `"default_binding": "dev"`) {
		t.Fatalf("show code = %d out = %q", code, stdout.String())
	}
	if code := Run([]string{"config", "init"}, deps); code != 1 {
		t.Fatalf("init over existing code = %d, want 1", code)
	}
	if code := Run([]string{"config", "set", "bogus", "x"}, deps); code != 2 {
		t.Fatalf("unknown key code = %d, want 2", code)
	}
}

func TestConfigInitWritesDefaults(t *testing.T) {
	deps, stdout, stderr := testDeps()
	path := t.TempDir() + "/nested/config.json"
	deps.Getenv = func(k string) string {
		if k == "ENVBIND_CONFIG" {
			return path
		}
		return ""
	}
	if code := Run([]string{"config", "init"}, deps); code != 0 {
		t.Fatalf("init code = %d stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), path) {
		t.Fatalf("stdout = %q", stdout.String())
	}
	stdout.Reset()
	if code := Run([]string{"config", "get", "keyring_service"}, deps); code != 0 || strings.TrimSpace(stdout.String()) != "envbind" {
		t.Fatalf("keyring_service = %q", stdout.String())
	}
}

func TestDropMissingKeyFails(t *testing.T) {
	deps, _, stderr := testDeps()
	_ = Run([]string{"stash", "dev", "A=1"}, deps)
	if code := Run([]string{"drop", "dev", "B"}, deps); code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), `key "B" not found in "dev"`) {
		t.Fatalf("stderr = %q", stderr.String())
	}
	b, _ := deps.Store.Load(t.Context(), "dev")
	if b.Keys["A"] != "1" {
		t.Fatalf("binding changed: %+v", b)
	}
}

func TestStashRejectsInvalidKeyEagerly(t *testing.T) {
	deps, _, stderr := testDeps()
	if code := Run([]string{"stash", "dev", "bad-key=x"}, deps); code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "invalid key name") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if names, _ := deps.Store.List(t.Context()); len(names) != 0 {
		t.Fatalf("store not empty: %v", names)
	}
}

func TestArmAcceptsShellFlagAfterName(t *testing.T) {
	deps, stdout, stderr := testDeps()
	_ = Run([]string{"stash", "dev", "A=1"}, deps)
	if code := Run([]string{"arm", "dev", "--shell", "/usr/bin/fish"}, deps); code != 0 {
		t.Fatalf("arm code = %d stderr = %q", code, stderr.String())
	}
	if stdout.String() != "set -gx A '1'\n" {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestDropRejectsInvalidKeyName(t *testing.T) {
	deps, _, stderr := testDeps()
	_ = Run([]string{"stash", "dev", "A=1"}, deps)
	if code := Run([]string{"drop", "dev", "bad-key"}, deps); code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "invalid key name") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestArmRejectsEmptyShellFlag(t *testing.T) {
	deps, _, stderr := testDeps()
	_ = Run([]string{"stash", "dev", "A=1"}, deps)
	if code := Run([]string{"arm", "dev", "--shell="}, deps); code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "--shell needs a path") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestExecRejectsFlagLikeName(t *testing.T) {
	deps, _, stderr := testDeps()
	if code := Run([]string{"exec", "-x", "true"}, deps); code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "usage: envbind exec") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestDirenvIgnoresConfiguredShell(t *testing.T) {
	deps, stdout, stderr := testDeps()
	deps.Config.Shell = "/usr/bin/fish"
	deps.Config.DefaultBinding = "dev"
	_ = Run([]string{"stash", "dev", "A=1"}, deps)
	deps.Getenv = func(k string) string {
		if k == "SHELL" {
			return "/usr/bin/fish"
		}
		return ""
	}
	if code := Run([]string{"direnv", "dev"}, deps); code != 0 {
		t.Fatalf("code = %d stderr = %q", code, stderr.String())
	}
	if stdout.String() != "export A='1'\n" {
		t.Fatalf("stdout = %q, want POSIX export", stdout.String())
	}
	stdout.Reset()
	if code := Run([]string{"direnv"}, deps); code != 0 || stdout.String() != "export A='1'\n" {
		t.Fatalf("default binding: code=%d out=%q", code, stdout.String())
	}
}

func TestDirenvErrors(t *testing.T) {
	deps, _, stderr := testDeps()
	if code := Run([]string{"direnv", "a", "b"}, deps); code != 2 {
		t.Fatalf("too many args code = %d", code)
	}
	if code := Run([]string{"direnv", "-x"}, deps); code != 2 {
		t.Fatalf("flag arg code = %d", code)
	}
	if code := Run([]string{"direnv", "nope"}, deps); code != 1 {
		t.Fatalf("missing binding code = %d", code)
	}
	if !strings.Contains(stderr.String(), "not found") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestSyncUsageInHelp(t *testing.T) {
	deps, stdout, _ := testDeps()
	if code := Run([]string{"--help"}, deps); code != 0 || !strings.Contains(stdout.String(), "sync") {
		t.Fatalf("help missing sync: code=%d out=%q", code, stdout.String())
	}
}
