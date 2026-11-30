package ext

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteSkills(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "skills")
	os.MkdirAll(filepath.Join(dir, "gone"), 0o755)
	os.WriteFile(filepath.Join(dir, "gone", "SKILL.md"), []byte("an old skill"), 0o644)
	if err := WriteSkills(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "github-issues", "SKILL.md"))
	if err != nil || !strings.HasPrefix(string(b), "---\nname: github-issues\n") {
		t.Fatalf("the shipped skill is written: %v\n%s", err, b)
	}
	if _, err := os.Stat(filepath.Join(dir, "gone")); !os.IsNotExist(err) {
		t.Fatalf("a skill the binary no longer ships is removed: %v", err)
	}
}
