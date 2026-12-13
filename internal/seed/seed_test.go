package seed

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSplitTask(t *testing.T) {
	title, body := SplitTask("\r\n# 제목\r\n\r\n본문 1\r\n본문 2\r\n")
	if title != "제목" || body != "본문 1\n본문 2" {
		t.Errorf("SplitTask = %q, %q", title, body)
	}
	title, body = SplitTask("no heading\nbody")
	if title != "no heading" || body != "no heading\nbody" {
		t.Errorf("SplitTask plain = %q, %q", title, body)
	}
}

func TestValidName(t *testing.T) {
	for _, n := range []string{"lru", "config_2", "a"} {
		if !ValidName(n) {
			t.Errorf("%q should be valid", n)
		}
	}
	for _, n := range []string{"", "1abc", "../x", "A", "has-dash", "a b"} {
		if ValidName(n) {
			t.Errorf("%q should be invalid", n)
		}
	}
}

func TestLoadAll(t *testing.T) {
	root := t.TempDir()
	mk := func(name string, files ...string) {
		dir := filepath.Join(root, name)
		os.MkdirAll(dir, 0o755)
		for _, f := range files {
			os.WriteFile(filepath.Join(dir, f), []byte("# T "+name+"\n\nbody\n"), 0o644)
		}
	}
	mk("zeta", TaskFile, SolutionFile, TestFile)
	mk("alpha", TaskFile, SolutionFile, TestFile)
	mk("partial", TaskFile)
	os.WriteFile(filepath.Join(root, "README"), []byte("x"), 0o644)
	seeds, err := LoadAll(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(seeds) != 2 || seeds[0].Name != "alpha" || seeds[1].Name != "zeta" || seeds[0].Title != "T alpha" {
		t.Errorf("seeds = %+v", seeds)
	}
	if seeds[0].Files.SolutionName != SolutionFile || seeds[0].Files.TestName != TestFile {
		t.Errorf("files = %+v", seeds[0].Files)
	}
	mk("Bad", TaskFile, SolutionFile, TestFile)
	if _, err := LoadAll(root); err == nil {
		t.Errorf("invalid seed name accepted")
	}
	if _, err := LoadAll(t.TempDir()); err == nil {
		t.Errorf("empty dir accepted")
	}
}
