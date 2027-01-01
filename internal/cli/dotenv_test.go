package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportExportDotenv(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, ".env")
	if err := os.WriteFile(file, []byte("API_KEY='secret value'\nexport DB_URL=\"postgres://x/y\"\n# c\nB=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deps, stdout, stderr := testDeps()
	if code := Run([]string{"import", "--dotenv", file, "dev"}, deps); code != 0 {
		t.Fatalf("import code = %d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "imported 3 keys into dev") {
		t.Fatalf("import stdout = %q", stdout.String())
	}
	got, err := deps.Store.Load(t.Context(), "dev")
	if err != nil || got.Keys["API_KEY"] != "secret value" || got.Keys["DB_URL"] != "postgres://x/y" || got.Keys["B"] != "1" {
		t.Fatalf("stored = %+v err=%v", got, err)
	}
	stdout.Reset()
	if code := Run([]string{"export", "--format", "dotenv", "dev"}, deps); code != 0 {
		t.Fatalf("export code = %d stderr=%q", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "export API_KEY='secret value'\n") || !strings.Contains(out, "export DB_URL='postgres://x/y'\n") {
		t.Fatalf("export dotenv = %q", out)
	}
	stdout.Reset()
	if code := Run([]string{"export", "--format=json", "dev"}, deps); code != 0 {
		t.Fatalf("export json code = %d", code)
	}
	if !strings.Contains(stdout.String(), `"API_KEY": "secret value"`) {
		t.Fatalf("export json = %q", stdout.String())
	}
}

func TestImportUsesDefaultBindingAndValidates(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.env")
	_ = os.WriteFile(good, []byte("A=1\n"), 0o600)
	deps, stdout, stderr := testDeps()
	deps.Config.DefaultBinding = "dev"
	if code := Run([]string{"import", "--dotenv=" + good}, deps); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "into dev") {
		t.Fatalf("stdout=%q", stdout.String())
	}
	bad := filepath.Join(dir, "bad.env")
	_ = os.WriteFile(bad, []byte("bad-key=x\n"), 0o600)
	if code := Run([]string{"import", "--dotenv", bad, "dev"}, deps); code != 1 {
		t.Fatalf("bad key code = %d", code)
	}
	if code := Run([]string{"import", "dev"}, deps); code != 2 {
		t.Fatalf("missing flag code = %d", code)
	}
	if code := Run([]string{"import", "--dotenv", filepath.Join(dir, "nope"), "dev"}, deps); code != 1 {
		t.Fatalf("missing file code = %d", code)
	}
	if code := Run([]string{"export", "--format", "yaml", "dev"}, deps); code != 2 {
		t.Fatalf("bad format code = %d", code)
	}
	if code := Run([]string{"export", "nope"}, deps); code != 1 {
		t.Fatalf("missing binding code = %d", code)
	}
}
