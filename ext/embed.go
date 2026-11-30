// Package ext embeds the pi extension that every driver job loads with `-e`,
// and the skills it offers pi. `driver serve` writes both under
// ~/.driver/ext/ on each start so the files on disk always match the
// running binary.
package ext

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed driver.ts
var DriverTS []byte

//go:embed skills
var skills embed.FS

func WriteSkills(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return fs.WalkDir(skills, "skills", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel("skills", path)
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := skills.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
}
