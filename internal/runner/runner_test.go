package runner

import (
	"context"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParsePassAndFail(t *testing.T) {
	out := `{"Action":"start","Package":"p"}
{"Action":"run","Package":"p","Test":"TestA"}
{"Action":"output","Package":"p","Test":"TestA","Output":"=== RUN   TestA\n"}
{"Action":"pass","Package":"p","Test":"TestA"}
{"Action":"run","Package":"p","Test":"TestB"}
{"Action":"run","Package":"p","Test":"TestB/sub1"}
{"Action":"fail","Package":"p","Test":"TestB/sub1"}
{"Action":"run","Package":"p","Test":"TestB/sub2"}
{"Action":"pass","Package":"p","Test":"TestB/sub2"}
{"Action":"fail","Package":"p","Test":"TestB"}
{"Action":"run","Package":"p","Test":"TestC"}
{"Action":"fail","Package":"p","Test":"TestC"}
{"Action":"fail","Package":"p"}
`
	r := Parse([]byte(out), nil)
	if r.BuildFailed || r.Passed {
		t.Fatalf("unexpected %+v", r)
	}
	if want := []string{"TestB/sub1", "TestC"}; !reflect.DeepEqual(r.Failed, want) {
		t.Errorf("Failed = %v, want %v", r.Failed, want)
	}
	ok := Parse([]byte(`{"Action":"run","Package":"p","Test":"TestA"}
{"Action":"pass","Package":"p","Test":"TestA"}
{"Action":"pass","Package":"p"}
`), nil)
	if !ok.Passed || len(ok.Failed) != 0 {
		t.Errorf("pass parse = %+v", ok)
	}
}

func TestParseCrashMarksRunningTest(t *testing.T) {
	out := `{"Action":"run","Package":"p","Test":"TestA"}
{"Action":"pass","Package":"p","Test":"TestA"}
{"Action":"run","Package":"p","Test":"TestCrash"}
{"Action":"output","Package":"p","Test":"TestCrash","Output":"fatal error: sync: unlock of unlocked mutex\n"}
{"Action":"fail","Package":"p"}
`
	r := Parse([]byte(out), nil)
	if r.Passed || !reflect.DeepEqual(r.Failed, []string{"TestCrash"}) {
		t.Errorf("crash parse = %+v", r)
	}
}

func TestParseBuildFail(t *testing.T) {
	out := `{"ImportPath":"p","Action":"build-output","Output":"./x.go:3:1: syntax error\n"}
{"ImportPath":"p","Action":"build-fail"}
{"Action":"fail","Package":"p","FailedBuild":"p"}
`
	r := Parse([]byte(out), nil)
	if !r.BuildFailed || r.Passed {
		t.Errorf("build fail parse = %+v", r)
	}
	r = Parse(nil, []byte("# p\n./x.go:1: undefined: y\n"))
	if !r.BuildFailed {
		t.Errorf("stderr-only output must be build failure: %+v", r)
	}
}

func TestParseTimeout(t *testing.T) {
	out := `{"Action":"run","Package":"p","Test":"TestSlow"}
{"Action":"output","Package":"p","Test":"TestSlow","Output":"panic: test timed out after 1s\n"}
{"Action":"fail","Package":"p","Test":"TestSlow"}
{"Action":"fail","Package":"p"}
`
	r := Parse([]byte(out), nil)
	if !r.TimedOut || !reflect.DeepEqual(r.Failed, []string{"TestSlow"}) {
		t.Errorf("timeout parse = %+v", r)
	}
}

func TestParseLimitsOutput(t *testing.T) {
	big := strings.Repeat("x", maxOutput*2)
	r := Parse([]byte(big), nil)
	if len(r.Output) > maxOutput {
		t.Errorf("output not limited: %d", len(r.Output))
	}
}

const pkgSrc = "package p\n\nfunc Add(a, b int) int { return a + b }\n"

func realTester(t *testing.T, timeout time.Duration) *GoTester {
	t.Helper()
	if testing.Short() {
		t.Skip("short mode")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	g, err := NewGoTester(timeout)
	if err != nil {
		t.Fatal(err)
	}
	g.Race = false
	return g
}

func TestGoTesterIntegration(t *testing.T) {
	g := realTester(t, 20*time.Second)
	ctx := context.Background()
	cases := []struct {
		name  string
		src   string
		test  string
		check func(Result) bool
	}{
		{"pass", pkgSrc, "package p\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n",
			func(r Result) bool { return r.Passed && !r.BuildFailed }},
		{"fail", "package p\n\nfunc Add(a, b int) int { return a - b }\n", "package p\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n",
			func(r Result) bool { return !r.Passed && reflect.DeepEqual(r.Failed, []string{"TestAdd"}) }},
		{"build", "package p\n\nfunc Add(a, b int) int { return a + }\n", "package p\n",
			func(r Result) bool { return r.BuildFailed && !r.Passed }},
		{"panic", pkgSrc, "package p\n\nimport \"testing\"\n\nfunc TestBoom(t *testing.T) {\n\tvar m map[string]int\n\tm[\"x\"] = Add(1, 1)\n}\n",
			func(r Result) bool { return !r.Passed && reflect.DeepEqual(r.Failed, []string{"TestBoom"}) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, err := g.Test(ctx, map[string][]byte{"solution.go": []byte(tc.src), "solution_test.go": []byte(tc.test)})
			if err != nil {
				t.Fatal(err)
			}
			if !tc.check(r) {
				t.Errorf("unexpected result %+v", r)
			}
		})
	}
}

func TestGoTesterTimeout(t *testing.T) {
	g := realTester(t, time.Second)
	test := "package p\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestSlow(t *testing.T) {\n\ttime.Sleep(5 * time.Second)\n}\n"
	r, err := g.Test(context.Background(), map[string][]byte{"solution.go": []byte(pkgSrc), "solution_test.go": []byte(test)})
	if err != nil {
		t.Fatal(err)
	}
	if r.Passed || !r.TimedOut {
		t.Errorf("timeout not detected: %+v", r)
	}
}

func TestGoTesterRejectsBadNames(t *testing.T) {
	g := &GoTester{GoBin: "go", Timeout: time.Second}
	if _, err := g.Test(context.Background(), map[string][]byte{"../evil.go": nil}); err == nil {
		t.Errorf("path traversal file name accepted")
	}
	if _, err := g.Test(context.Background(), map[string][]byte{"x.txt": nil}); err == nil {
		t.Errorf("non-go file accepted")
	}
}
