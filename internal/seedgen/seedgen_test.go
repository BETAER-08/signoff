package seedgen

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BETAER-08/signoff/internal/runner"
	"github.com/BETAER-08/signoff/internal/testutil"
)

func valid() Files {
	return Files{
		Name:     "clamp",
		TaskMD:   "# Clamp\n\n값을 범위로 제한한다.",
		Solution: "package clamp\n\nfunc Clamp(x, lo, hi int) int {\n\tif x < lo {\n\t\treturn lo\n\t}\n\treturn x\n}\n",
		Test:     "package clamp\n\nimport \"testing\"\n\nfunc TestClamp(t *testing.T) {}\n",
	}
}

func TestParseResponse(t *testing.T) {
	b, _ := json.Marshal(valid())
	f, err := ParseResponse("  " + string(b) + "\n")
	if err != nil || f != valid() {
		t.Errorf("ParseResponse = %+v, %v", f, err)
	}
	if _, err := ParseResponse(`{"name":"x","extra":1}`); err == nil {
		t.Errorf("unknown field accepted")
	}
	if _, err := ParseResponse("not json"); err == nil {
		t.Errorf("garbage accepted")
	}
}

func TestCheck(t *testing.T) {
	if err := Check(valid()); err != nil {
		t.Fatalf("valid rejected: %v", err)
	}
	mut := func(f func(*Files)) Files {
		v := valid()
		f(&v)
		return v
	}
	bad := map[string]Files{
		"name":         mut(func(f *Files) { f.Name = "../evil" }),
		"title":        mut(func(f *Files) { f.TaskMD = "no heading" }),
		"package":      mut(func(f *Files) { f.Test = "package other\n" }),
		"exec":         mut(func(f *Files) { f.Solution = "package clamp\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n" }),
		"net/http":     mut(func(f *Files) { f.Test = "package clamp\n\nimport _ \"net/http\"\n" }),
		"net":          mut(func(f *Files) { f.Test = "package clamp\n\nimport _ \"net\"\n" }),
		"unsafe":       mut(func(f *Files) { f.Test = "package clamp\n\nimport _ \"unsafe\"\n" }),
		"cgo":          mut(func(f *Files) { f.Solution = "package clamp\n\nimport \"C\"\n" }),
		"third party":  mut(func(f *Files) { f.Solution = "package clamp\n\nimport _ \"github.com/x/y\"\n" }),
		"syntax":       mut(func(f *Files) { f.Solution = "package clamp\n\nfunc {" }),
		"no mutations": mut(func(f *Files) { f.Solution = "package clamp\n\nfunc Id(x int) int { return x }\n" }),
	}
	for name, f := range bad {
		if err := Check(f); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := mut(func(f *Files) {
		f.Solution = "package clamp\n\nimport (\n\t\"net/url\"\n)\n\nfunc E(s string) string {\n\tif s == \"\" {\n\t\treturn \"\"\n\t}\n\treturn url.QueryEscape(s)\n}\n"
	})
	if err := Check(ok); err != nil {
		t.Errorf("net/url rejected: %v", err)
	}
}

func TestSave(t *testing.T) {
	out := t.TempDir()
	pass := &testutil.FakeTester{Fn: func(map[string][]byte) runner.Result { return runner.Result{Passed: true} }}
	dir, err := Save(context.Background(), pass, out, valid())
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(out, "clamp") {
		t.Errorf("dir = %s", dir)
	}
	for _, f := range []string{"task.md", "solution.go", "solution_test.go"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s missing", f)
		}
	}
	if _, err := Save(context.Background(), pass, out, valid()); err == nil {
		t.Errorf("overwrite of existing seed allowed")
	}
	fail := &testutil.FakeTester{Fn: func(map[string][]byte) runner.Result {
		return runner.Result{Failed: []string{"TestClamp"}, TimedOut: true}
	}}
	out2 := t.TempDir()
	_, err = Save(context.Background(), fail, out2, valid())
	if err == nil || !strings.Contains(err.Error(), "TestClamp") || !strings.Contains(err.Error(), "timeout") {
		t.Errorf("failing seed err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(out2, "clamp")); !os.IsNotExist(err) {
		t.Errorf("failing seed was written")
	}
	build := &testutil.FakeTester{Fn: func(map[string][]byte) runner.Result { return runner.Result{BuildFailed: true} }}
	if _, err := Save(context.Background(), build, out2, valid()); err == nil || !strings.Contains(err.Error(), "build failed") {
		t.Errorf("build failure err = %v", err)
	}
}

func TestSchemaShape(t *testing.T) {
	if Schema["additionalProperties"] != false {
		t.Errorf("schema must forbid extra properties")
	}
	req := Schema["required"].([]string)
	props := Schema["properties"].(map[string]any)
	if len(req) != len(props) {
		t.Errorf("all properties must be required for structured output")
	}
	if NewAnthropic("").Model != DefaultModel {
		t.Errorf("default model not applied")
	}
}
