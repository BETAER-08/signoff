package compose

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/BETAER-08/signoff/internal/model"
	"github.com/BETAER-08/signoff/internal/mutate"
	"github.com/BETAER-08/signoff/internal/runner"
	"github.com/BETAER-08/signoff/internal/testutil"
	"github.com/BETAER-08/signoff/internal/validate"
)

const src = `package p

func A(x int) bool {
	return x < 10
}

func B(x int) bool {
	return x > 0
}

func C(x, y int) bool {
	return x == y
}

func D(x, y bool) bool {
	return x && y
}
`

func setup(t *testing.T) (Seed, []validate.Outcome) {
	t.Helper()
	cands, err := mutate.Generate([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	s := Seed{
		Name:      "demo",
		Title:     "Demo",
		Statement: "stmt",
		Files:     validate.Files{SolutionName: "solution.go", Solution: []byte(src), TestName: "solution_test.go", Test: []byte("package p\n")},
	}
	outs := make([]validate.Outcome, len(cands))
	for i, c := range cands {
		outs[i] = validate.Outcome{Candidate: c, Status: validate.StatusKilled, KilledBy: []string{"Test" + c.ID}}
	}
	return s, outs
}

func killAll() *testutil.FakeTester {
	return &testutil.FakeTester{Fn: func(files map[string][]byte) runner.Result {
		if bytes.Equal(files["solution.go"], []byte(src)) {
			return runner.Result{Passed: true}
		}
		return runner.Result{Failed: []string{"TestX"}}
	}}
}

var now = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func TestComposeDeterministicAndValid(t *testing.T) {
	s, outs := setup(t)
	opts := Options{Variants: 4, Clean: 1, MaxDefects: 3, RandSeed: 7, Now: now}
	a, sa, err := Compose(context.Background(), killAll(), s, outs, opts)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Compose(context.Background(), killAll(), s, outs, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("not deterministic")
	}
	if sa.Problems != 4 || sa.Clean != 1 || len(a) != 4 {
		t.Fatalf("stats = %+v", sa)
	}
	clean := 0
	for i, p := range a {
		if p.ID != "demo-0"+string(rune('1'+i)) {
			t.Errorf("id = %s", p.ID)
		}
		if p.HiddenTests != "package p\n" || p.Title != "Demo" || p.SourceSeed != "demo" || !p.CreatedAt.Equal(now) {
			t.Errorf("metadata = %+v", p)
		}
		if len(p.Defects) == 0 {
			clean++
			if p.Code != src || p.Difficulty != "medium" {
				t.Errorf("clean problem altered")
			}
			continue
		}
		if len(p.Defects) > 3 {
			t.Errorf("too many defects")
		}
		lines := strings.Split(p.Code, "\n")
		for j, d := range p.Defects {
			if j > 0 && p.Defects[j-1].Line+2 >= d.Line {
				t.Errorf("defects too close: %+v", p.Defects)
			}
			if !strings.Contains(lines[d.Line-1], strings.TrimSpace(d.Mutated)) {
				t.Errorf("line %d %q does not contain mutated %q", d.Line, lines[d.Line-1], d.Mutated)
			}
			if len(d.KilledBy) == 0 || d.ID == "" {
				t.Errorf("defect metadata = %+v", d)
			}
		}
	}
	if clean != 1 {
		t.Errorf("clean = %d", clean)
	}
	c, _, _ := Compose(context.Background(), killAll(), s, outs, Options{Variants: 4, Clean: 1, MaxDefects: 3, RandSeed: 8, Now: now})
	if reflect.DeepEqual(a, c) {
		t.Errorf("different seeds produced identical sets")
	}
}

func TestComposeRejectsEquivalentCombination(t *testing.T) {
	s, outs := setup(t)
	ft := &testutil.FakeTester{Fn: func(files map[string][]byte) runner.Result { return runner.Result{Passed: true} }}
	ps, st, err := Compose(context.Background(), ft, s, outs, Options{Variants: 2, MaxDefects: 2, RandSeed: 1, Attempts: 5, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 0 || st.Shortfall != 2 || st.Rejected == 0 {
		t.Errorf("problems=%d stats=%+v", len(ps), st)
	}
}

func TestComposeNoKilledFallsBackToClean(t *testing.T) {
	s, _ := setup(t)
	ps, st, err := Compose(context.Background(), killAll(), s, nil, Options{Variants: 3, MaxDefects: 3, RandSeed: 1, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || st.Clean != 1 || st.Shortfall != 2 || len(ps[0].Defects) != 0 {
		t.Errorf("problems=%+v stats=%+v", ps, st)
	}
}

func TestDifficulty(t *testing.T) {
	cases := []struct {
		types []string
		want  string
	}{
		{nil, "medium"},
		{[]string{model.TypeLogic}, "easy"},
		{[]string{model.TypeOffByOne}, "easy"},
		{[]string{model.TypeConcurrency}, "medium"},
		{[]string{model.TypeLogic, model.TypeOffByOne}, "medium"},
		{[]string{model.TypeSecurity, model.TypeConcurrency}, "hard"},
	}
	for _, tc := range cases {
		var ds []model.Defect
		for _, ty := range tc.types {
			ds = append(ds, model.Defect{Type: ty})
		}
		if got := Difficulty(ds); got != tc.want {
			t.Errorf("Difficulty(%v) = %s, want %s", tc.types, got, tc.want)
		}
	}
}
