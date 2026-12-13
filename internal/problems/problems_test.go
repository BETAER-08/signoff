package problems

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/BETAER-08/signoff/internal/model"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, p model.Problem) {
		b, _ := json.Marshal(p)
		os.WriteFile(filepath.Join(dir, name), b, 0o644)
	}
	write("b.json", model.Problem{ID: "b", Code: "x\n"})
	write("a.json", model.Problem{ID: "a", Code: "y\n"})
	write(".tmp.json", model.Problem{ID: "hidden", Code: "z"})
	write("empty.json", model.Problem{ID: "", Code: "z"})
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	r, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Len() != 2 || r.All()[0].ID != "a" {
		t.Errorf("loaded = %+v", r.All())
	}
	if _, ok := r.Get("b"); !ok {
		t.Errorf("Get(b) missing")
	}
	if _, ok := r.Get("hidden"); ok {
		t.Errorf("dotfile loaded")
	}
	os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{"), 0o644)
	if _, err := Load(dir); err == nil {
		t.Errorf("malformed json accepted")
	}
	if _, err := New([]model.Problem{{ID: "x"}, {ID: "x"}}); err == nil {
		t.Errorf("duplicate ids accepted")
	}
}

func TestLineCount(t *testing.T) {
	cases := map[string]int{"": 0, "a": 1, "a\n": 1, "a\nb": 2, "a\nb\n": 2, "\n\n": 2}
	for in, want := range cases {
		if got := LineCount(in); got != want {
			t.Errorf("LineCount(%q) = %d, want %d", in, got, want)
		}
	}
}
