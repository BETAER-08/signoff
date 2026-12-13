package gen

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BETAER-08/signoff/internal/model"
	"github.com/BETAER-08/signoff/internal/problems"
	"github.com/BETAER-08/signoff/internal/runner"
	"github.com/BETAER-08/signoff/internal/testutil"
)

const seedSrc = `package demo

func Clamp(x, lo, hi int) int {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

func Last(xs []int) int {
	return xs[len(xs)-1]
}
`

func writeSeed(t *testing.T, root, name, src string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"task.md":          "# Demo " + name + "\n\nClamp it.\n",
		"solution.go":      src,
		"solution_test.go": "package demo\n",
	}
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func fake(src string) *testutil.FakeTester {
	return &testutil.FakeTester{Fn: func(files map[string][]byte) runner.Result {
		code := files["solution.go"]
		if bytes.Equal(code, []byte(src)) {
			return runner.Result{Passed: true}
		}
		if bytes.Contains(code, []byte("x >= hi")) {
			return runner.Result{Passed: true}
		}
		return runner.Result{Failed: []string{"TestDemo"}}
	}}
}

func TestCleanAllocation(t *testing.T) {
	names := []string{"a", "b", "c", "d", "e"}
	a := CleanAllocation(names, 3, 0.2, 42)
	if len(a) != 3 {
		t.Errorf("alloc = %v, want 3 seeds", a)
	}
	if b := CleanAllocation(names, 3, 0.2, 42); len(b) != len(a) {
		t.Errorf("not deterministic")
	} else {
		for k := range a {
			if b[k] != 1 {
				t.Errorf("not deterministic: %v vs %v", a, b)
			}
		}
	}
	if c := CleanAllocation(names, 3, 1, 1); len(c) != 5 {
		t.Errorf("ratio 1 = %v", c)
	}
	if d := CleanAllocation(names, 3, 0, 1); len(d) != 0 {
		t.Errorf("ratio 0 = %v", d)
	}
}

func TestRunWritesProblems(t *testing.T) {
	root := t.TempDir()
	seeds := filepath.Join(root, "seeds")
	out := filepath.Join(root, "problems")
	writeSeed(t, seeds, "alpha", seedSrc)
	writeSeed(t, seeds, "beta", seedSrc)
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(out, "alpha-09.json")
	os.WriteFile(stale, []byte("{}"), 0o644)
	keep := filepath.Join(out, "other-01.json")
	os.WriteFile(keep, []byte("{}"), 0o644)
	now := time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC)
	rep, err := Run(context.Background(), Options{
		SeedsDir: seeds, OutDir: out, Variants: 3, MaxDefects: 2, CleanRatio: 0.2, RandSeed: 42, Workers: 2, Tester: fake(seedSrc), Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Candidates != 6 || rep.Killed != 4 || rep.Equivalent != 2 || rep.Discarded != 2 || rep.Problems != 6 || rep.Clean != 1 {
		t.Errorf("report = %+v", rep)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale problem not removed")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("unrelated file removed")
	}
	os.Remove(keep)
	repo, err := problems.Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if repo.Len() != 6 {
		t.Fatalf("loaded %d problems", repo.Len())
	}
	for _, p := range repo.All() {
		if !strings.HasPrefix(p.Title, "Demo ") || p.Statement != "Clamp it." || !p.CreatedAt.Equal(now) {
			t.Errorf("problem metadata = %+v", p)
		}
		for _, d := range p.Defects {
			if d.Type == "" || d.Line < 1 || len(d.KilledBy) == 0 {
				t.Errorf("defect = %+v", d)
			}
		}
	}
	data, _ := os.ReadFile(filepath.Join(out, "alpha-01.json"))
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"id", "title", "statement", "code", "difficulty", "source_seed", "created_at", "defects", "hidden_tests"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("field %s missing", k)
		}
	}
}

func TestRunBaselineMustPass(t *testing.T) {
	root := t.TempDir()
	writeSeed(t, root, "bad", seedSrc)
	ft := &testutil.FakeTester{Fn: func(map[string][]byte) runner.Result { return runner.Result{Failed: []string{"TestDemo"}} }}
	_, err := Run(context.Background(), Options{SeedsDir: root, OutDir: filepath.Join(root, "out"), Variants: 1, Tester: ft})
	if err == nil || !strings.Contains(err.Error(), "baseline") {
		t.Errorf("err = %v", err)
	}
}

func TestRunOptionValidation(t *testing.T) {
	bad := []Options{
		{Variants: 0},
		{Variants: 1, MaxDefects: -1},
		{Variants: 1, CleanRatio: 1.5},
	}
	for _, o := range bad {
		if _, err := Run(context.Background(), o); err == nil {
			t.Errorf("options %+v accepted", o)
		}
	}
}

func TestRunRealSeedIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	tester, err := runner.NewGoTester(20 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tester.Race = false
	root := t.TempDir()
	dir := filepath.Join(root, "seeds", "clamp")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "task.md"), []byte("# Clamp\n\nclamp\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "solution.go"), []byte(strings.Replace(seedSrc, "package demo", "package clamp", 1)), 0o644)
	test := "package clamp\n\nimport \"testing\"\n\nfunc TestClamp(t *testing.T) {\n\tif Clamp(5, 0, 10) != 5 || Clamp(-1, 0, 10) != 0 || Clamp(11, 0, 10) != 10 || Clamp(0, 0, 10) != 0 {\n\t\tt.Fatal(\"clamp\")\n\t}\n\tif Last([]int{1, 2, 3}) != 3 {\n\t\tt.Fatal(\"last\")\n\t}\n}\n"
	os.WriteFile(filepath.Join(dir, "solution_test.go"), []byte(test), 0o644)
	rep, err := Run(context.Background(), Options{
		SeedsDir: filepath.Join(root, "seeds"), OutDir: filepath.Join(root, "problems"), Variants: 2, MaxDefects: 2, RandSeed: 1, Workers: 4, Tester: tester,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Candidates != 3 || rep.Equivalent != 2 || rep.Killed != 1 || rep.Problems != 1 || rep.Seeds[0].Compose.Shortfall != 1 {
		t.Errorf("report = %+v", rep)
	}
	repo, err := problems.Load(filepath.Join(root, "problems"))
	if err != nil || repo.Len() != 1 {
		t.Fatalf("load = %v", err)
	}
	for _, p := range repo.All() {
		for _, d := range p.Defects {
			if d.Type != model.TypeOffByOne || !strings.Contains(strings.Split(p.Code, "\n")[d.Line-1], strings.TrimSpace(d.Mutated)) {
				t.Errorf("defect %+v not at its line in\n%s", d, p.Code)
			}
		}
	}
}
