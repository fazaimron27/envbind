package cli

import (
	"os/exec"
	"strings"
	"testing"
)

func runShellEval(t *testing.T, shellPath string, args []string, code string, script string) string {
	t.Helper()
	cmd := exec.Command(shellPath, append(args, script)...)
	cmd.Stdin = strings.NewReader(code)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v: %s", shellPath, script, err, out)
	}
	return string(out)
}

func TestArmAndDirenvOutputInRealShells(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	deps, stdout, stderr := testDeps()
	if code := Run([]string{"stash", "dev", "A=hello world", "B=it's ok"}, deps); code != 0 {
		t.Fatalf("stash failed: %s", stderr.String())
	}

	// Bash: eval arm output.
	stdout.Reset()
	if code := Run([]string{"arm", "dev"}, deps); code != 0 {
		t.Fatalf("arm code=%d stderr=%q", code, stderr.String())
	}
	got := runShellEval(t, bash, []string{"-c"}, stdout.String(), `eval "$(cat)"; printf '%s|%s' "$A" "$B"`)
	if got != "hello world|it's ok" {
		t.Fatalf("bash arm eval = %q", got)
	}

	// direnv helper always emits POSIX even when configured shell is fish.
	deps.Config.Shell = "/usr/bin/fish"
	stdout.Reset()
	if code := Run([]string{"direnv", "dev"}, deps); code != 0 {
		t.Fatalf("direnv code=%d stderr=%q", code, stderr.String())
	}
	got = runShellEval(t, bash, []string{"-c"}, stdout.String(), `eval "$(cat)"; printf '%s|%s' "$A" "$B"`)
	if got != "hello world|it's ok" {
		t.Fatalf("bash direnv eval = %q", got)
	}

	// Fish: source arm output.
	fish, err := exec.LookPath("fish")
	if err != nil {
		t.Skip("fish not installed")
	}
	stdout.Reset()
	if code := Run([]string{"arm", "--shell", fish, "dev"}, deps); code != 0 {
		t.Fatalf("arm fish code=%d stderr=%q", code, stderr.String())
	}
	got = runShellEval(t, fish, []string{"-c"}, stdout.String(), `source; printf '%s|%s' $A $B`)
	if got != "hello world|it's ok" {
		t.Fatalf("fish arm source = %q", got)
	}
}
