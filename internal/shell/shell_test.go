package shell

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/fazaimron27/envbind/internal/binding"
)

func TestDetect(t *testing.T) {
	cases := map[string]Dialect{
		"/usr/bin/bash": POSIX, "/bin/zsh": POSIX, "/bin/sh": POSIX,
		"/usr/bin/fish": Fish, "fish": Fish,
	}
	for path, want := range cases {
		got, err := Detect(path)
		if err != nil || got != want {
			t.Errorf("Detect(%q) = %v, %v; want %v", path, got, err, want)
		}
	}
	if _, err := Detect("/usr/bin/tcsh"); err == nil {
		t.Error("want error for tcsh")
	}
}

func TestRenderFormats(t *testing.T) {
	vars := map[string]string{
		"B": "it's a test",
		"A": `back\slash and "quotes"`,
		"C": "line1\nline2",
	}
	posix, err := Render(POSIX, vars)
	if err != nil {
		t.Fatal(err)
	}
	wantPOSIX := "export A='back\\slash and \"quotes\"'\n" +
		"export B='it'\\''s a test'\n" +
		"export C='line1\nline2'\n"
	if posix != wantPOSIX {
		t.Fatalf("posix:\n%q\nwant:\n%q", posix, wantPOSIX)
	}
	fish, err := Render(Fish, vars)
	if err != nil {
		t.Fatal(err)
	}
	wantFish := "set -gx A 'back\\\\slash and \"quotes\"'\n" +
		"set -gx B 'it\\'s a test'\n" +
		"set -gx C 'line1\nline2'\n"
	if fish != wantFish {
		t.Fatalf("fish:\n%q\nwant:\n%q", fish, wantFish)
	}
}

func TestRenderRejectsInvalidKey(t *testing.T) {
	_, err := Render(POSIX, map[string]string{"bad-key": "v"})
	if !errors.Is(err, binding.ErrInvalidKey) {
		t.Fatalf("err = %v, want ErrInvalidKey", err)
	}
}

func TestPOSIXEvalRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	out, err := Render(POSIX, map[string]string{"A": "hello 'world'", "B": "x=y z"})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", `eval "$(cat)"; printf '%s|%s' "$A" "$B"`)
	cmd.Stdin = strings.NewReader(out)
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v: %s", err, got)
	}
	if string(got) != "hello 'world'|x=y z" {
		t.Fatalf("got %q", got)
	}
}

func TestFishSourceRoundTrip(t *testing.T) {
	if _, err := os.Stat("/usr/bin/fish"); err != nil {
		t.Skip("no fish")
	}
	out, err := Render(Fish, map[string]string{"A": "hello 'world'", "B": `back\slash`})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/usr/bin/fish", "-c", `source; printf '%s|%s' $A $B`)
	cmd.Stdin = strings.NewReader(out)
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fish: %v: %s", err, got)
	}
	if string(got) != `hello 'world'|back\slash` {
		t.Fatalf("got %q", got)
	}
}

func FuzzQuotePOSIX(f *testing.F) {
	f.Add("plain")
	f.Add("it's a 'test'")
	f.Add("line1\nline2")
	f.Add(`back\slash`)
	f.Fuzz(func(t *testing.T, s string) {
		q := QuotePOSIX(s)
		if len(q) < 2 || q[0] != '\'' || q[len(q)-1] != '\'' {
			t.Fatalf("not single quoted: %q", q)
		}
		inner := q[1 : len(q)-1]
		for _, part := range strings.Split(inner, `'\''`) {
			if strings.Contains(part, "'") {
				t.Fatalf("unescaped quote in %q", q)
			}
		}
	})
}

func FuzzQuoteFish(f *testing.F) {
	f.Add("plain")
	f.Add("it's a 'test'")
	f.Add(`back\slash`)
	f.Fuzz(func(t *testing.T, s string) {
		q := QuoteFish(s)
		if len(q) < 2 || q[0] != '\'' || q[len(q)-1] != '\'' {
			t.Fatalf("not single quoted: %q", q)
		}
		inner := q[1 : len(q)-1]
		for i := 0; i < len(inner); i++ {
			switch inner[i] {
			case '\'':
				t.Fatalf("unescaped quote in %q", q)
			case '\\':
				if i+1 >= len(inner) || (inner[i+1] != '\\' && inner[i+1] != '\'') {
					t.Fatalf("bad escape in %q", q)
				}
				i++
			}
		}
	})
}
