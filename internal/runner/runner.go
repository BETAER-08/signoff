package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Result struct {
	BuildFailed bool          `json:"build_failed"`
	Passed      bool          `json:"passed"`
	TimedOut    bool          `json:"timed_out"`
	Failed      []string      `json:"failed"`
	Output      string        `json:"output"`
	Duration    time.Duration `json:"duration"`
}

type Tester interface {
	Test(ctx context.Context, files map[string][]byte) (Result, error)
}

type GoTester struct {
	GoBin       string
	Timeout     time.Duration
	Race        bool
	BuildBudget time.Duration
	TempRoot    string
	ModulePath  string
}

func NewGoTester(timeout time.Duration) (*GoTester, error) {
	bin, err := exec.LookPath("go")
	if err != nil {
		return nil, fmt.Errorf("runner: go toolchain not found: %w", err)
	}
	return &GoTester{
		GoBin:       bin,
		Timeout:     timeout,
		Race:        true,
		BuildBudget: 120 * time.Second,
		ModulePath:  "signoffcheck",
	}, nil
}

type event struct {
	Action      string `json:"Action"`
	Package     string `json:"Package"`
	Test        string `json:"Test"`
	Output      string `json:"Output"`
	FailedBuild string `json:"FailedBuild"`
}

const maxOutput = 64 << 10

func (g *GoTester) Test(ctx context.Context, files map[string][]byte) (Result, error) {
	dir, err := os.MkdirTemp(g.TempRoot, "signoff-run-")
	if err != nil {
		return Result{}, fmt.Errorf("runner: temp dir: %w", err)
	}
	defer os.RemoveAll(dir)
	mod := fmt.Sprintf("module %s\n\ngo 1.24\n", g.ModulePath)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o600); err != nil {
		return Result{}, fmt.Errorf("runner: write go.mod: %w", err)
	}
	for name, data := range files {
		if name != filepath.Base(name) || !strings.HasSuffix(name, ".go") {
			return Result{}, fmt.Errorf("runner: invalid file name %q", name)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return Result{}, fmt.Errorf("runner: write %s: %w", name, err)
		}
	}
	args := []string{"test"}
	if g.Race {
		args = append(args, "-race")
	}
	args = append(args, "-count=1", "-timeout", g.Timeout.String(), "-json", ".")
	runCtx, cancel := context.WithTimeout(ctx, g.Timeout+g.BuildBudget)
	defer cancel()
	cmd := exec.CommandContext(runCtx, g.GoBin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off", "CGO_ENABLED=1")
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	start := time.Now()
	runErr := cmd.Run()
	res := Parse(stdout.Bytes(), stderr.Bytes())
	res.Duration = time.Since(start)
	if runCtx.Err() != nil && ctx.Err() == nil {
		res.TimedOut = true
		res.Passed = false
		if len(res.Failed) == 0 && !res.BuildFailed {
			res.Failed = []string{"(timeout)"}
		}
		return res, nil
	}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	if runErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(runErr, &exitErr) {
			return res, fmt.Errorf("runner: go test: %w", runErr)
		}
		res.Passed = false
		if !res.BuildFailed && len(res.Failed) == 0 {
			res.Failed = []string{"(package)"}
		}
	}
	return res, nil
}

func Parse(stdout, stderr []byte) Result {
	var res Result
	state := map[string]string{}
	var order []string
	var out strings.Builder
	sawTest := false
	pkgPass := false
	sc := bufio.NewScanner(bytes.NewReader(stdout))
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		line := sc.Bytes()
		var ev event
		if err := json.Unmarshal(line, &ev); err != nil || ev.Action == "" {
			appendLimited(&out, string(line)+"\n")
			continue
		}
		switch ev.Action {
		case "build-fail":
			res.BuildFailed = true
		case "build-output":
			appendLimited(&out, ev.Output)
		case "output":
			appendLimited(&out, ev.Output)
			if strings.Contains(ev.Output, "panic: test timed out") {
				res.TimedOut = true
			}
		}
		if ev.FailedBuild != "" {
			res.BuildFailed = true
		}
		if ev.Test == "" {
			if ev.Action == "pass" {
				pkgPass = true
			}
			continue
		}
		sawTest = true
		if _, ok := state[ev.Test]; !ok {
			order = append(order, ev.Test)
		}
		switch ev.Action {
		case "run":
			if _, ok := state[ev.Test]; !ok {
				state[ev.Test] = "run"
			}
		case "pass", "fail", "skip":
			state[ev.Test] = ev.Action
		default:
			if _, ok := state[ev.Test]; !ok {
				state[ev.Test] = "run"
			}
		}
	}
	appendLimited(&out, string(stderr))
	res.Output = out.String()
	if !sawTest && !pkgPass && (len(bytes.TrimSpace(stderr)) > 0 || res.BuildFailed) {
		res.BuildFailed = true
	}
	if res.BuildFailed {
		return res
	}
	var failed []string
	for _, name := range order {
		if s := state[name]; s == "fail" || (s == "run" && !pkgPass) {
			failed = append(failed, name)
		}
	}
	res.Failed = leaves(failed)
	res.Passed = pkgPass && len(res.Failed) == 0
	return res
}

func leaves(names []string) []string {
	var out []string
	for _, n := range names {
		parent := false
		for _, m := range names {
			if m != n && strings.HasPrefix(m, n+"/") {
				parent = true
				break
			}
		}
		if !parent {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func appendLimited(b *strings.Builder, s string) {
	if b.Len() >= maxOutput {
		return
	}
	if b.Len()+len(s) > maxOutput {
		s = s[:maxOutput-b.Len()]
	}
	b.WriteString(s)
}
