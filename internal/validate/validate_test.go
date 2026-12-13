package validate

import (
	"bytes"
	"context"
	"reflect"
	"testing"

	"github.com/BETAER-08/signoff/internal/mutate"
	"github.com/BETAER-08/signoff/internal/runner"
	"github.com/BETAER-08/signoff/internal/testutil"
)

const src = "package p\n\nfunc F(a, b int) bool {\n\treturn a < b && b > 0\n}\n"

func fake() *testutil.FakeTester {
	return &testutil.FakeTester{Fn: func(files map[string][]byte) runner.Result {
		code := files["solution.go"]
		switch {
		case bytes.Contains(code, []byte("||")):
			return runner.Result{BuildFailed: true}
		case bytes.Contains(code, []byte("a <= b")):
			return runner.Result{Passed: true}
		case bytes.Equal(code, []byte(src)):
			return runner.Result{Passed: true}
		default:
			return runner.Result{Failed: []string{"TestF"}}
		}
	}}
}

func files() Files {
	return Files{SolutionName: "solution.go", Solution: []byte(src), TestName: "solution_test.go", Test: []byte("package p\n")}
}

func TestValidateClassifies(t *testing.T) {
	cands, err := mutate.Generate([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 3 {
		t.Fatalf("candidates = %d", len(cands))
	}
	ft := fake()
	outs := Validate(context.Background(), ft, files(), cands, 3)
	got := map[string]string{}
	for _, o := range outs {
		got[o.Candidate.Operator] = o.Status
	}
	want := map[string]string{"swap<": StatusEquivalent, "swap&&": StatusBuildFail, "swap>": StatusKilled}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("statuses = %v, want %v", got, want)
	}
	k := Killed(outs)
	if len(k) != 1 || !reflect.DeepEqual(k[0].KilledBy, []string{"TestF"}) {
		t.Errorf("killed = %+v", k)
	}
	if ft.Calls != 3 {
		t.Errorf("calls = %d", ft.Calls)
	}
	for i := range outs {
		if outs[i].Candidate.ID != cands[i].ID {
			t.Errorf("order not preserved at %d", i)
		}
	}
}

func TestValidateCanceled(t *testing.T) {
	cands, _ := mutate.Generate([]byte(src))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, o := range Validate(ctx, fake(), files(), cands, 2) {
		if o.Status != StatusError {
			t.Errorf("status = %s, want error", o.Status)
		}
	}
}

func TestClassify(t *testing.T) {
	if Classify(runner.Result{BuildFailed: true, Passed: true}) != StatusBuildFail {
		t.Error("build fail precedence")
	}
	if Classify(runner.Result{Passed: true}) != StatusEquivalent {
		t.Error("pass is equivalent")
	}
	if Classify(runner.Result{Failed: []string{"x"}}) != StatusKilled {
		t.Error("fail is killed")
	}
}
