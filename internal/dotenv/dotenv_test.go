package dotenv

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	in := `
# comment
A=1
export B=two
C="line1\nline2 \"quoted\" \\ done"
D='single '\''quote'\'''
E=has=equals=here
F=value with spaces # trailing comment
empty=
`
	got, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"A": "1", "B": "two", "C": "line1\nline2 \"quoted\" \\ done",
		"D": `single 'quote'`, "E": "has=equals=here", "F": "value with spaces", "empty": "",
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %q, want %q", k, got[k], w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("len = %d, want %d (%v)", len(got), len(want), got)
	}
}

func TestParseErrors(t *testing.T) {
	for _, in := range []string{"NOEQUALS\n", "=v\n", "A=1\nA=2\n", "A=\"unterminated\n", "A='unterminated\n", "A=\"x\" trailing\n"} {
		if _, err := Parse(strings.NewReader(in)); err == nil {
			t.Errorf("Parse(%q) succeeded, want error", in)
		}
	}
}

func TestFormatRoundTrip(t *testing.T) {
	in := map[string]string{"B": "it's a test", "A": "x=y z", "C": "line1\nline2"}
	out := Format(in)
	if !strings.Contains(out, "export A='x=y z'\n") || !strings.Contains(out, `export B='it'\''s a test'`+"\n") {
		t.Fatalf("format = %q", out)
	}
	back, err := Parse(strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range in {
		if back[k] != v {
			t.Errorf("roundtrip %s = %q, want %q", k, back[k], v)
		}
	}
}
