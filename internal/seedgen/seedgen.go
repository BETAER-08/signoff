package seedgen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/BETAER-08/signoff/internal/mutate"
	"github.com/BETAER-08/signoff/internal/runner"
	"github.com/BETAER-08/signoff/internal/seed"
	"github.com/BETAER-08/signoff/internal/validate"
)

const DefaultModel = "claude-opus-5-5"

type Files struct {
	Name     string `json:"name"`
	TaskMD   string `json:"task_md"`
	Solution string `json:"solution_go"`
	Test     string `json:"solution_test_go"`
}

type Generator interface {
	Generate(ctx context.Context, topic string) (Files, error)
}

var Schema = map[string]any{
	"type":                 "object",
	"additionalProperties": false,
	"required":             []string{"name", "task_md", "solution_go", "solution_test_go"},
	"properties": map[string]any{
		"name": map[string]any{
			"type":        "string",
			"description": "snake_case seed directory name and Go package name, lowercase letters, digits and underscores, starting with a letter, at most 40 characters",
		},
		"task_md": map[string]any{
			"type":        "string",
			"description": "Korean task statement in Markdown whose first line is '# <title>'",
		},
		"solution_go": map[string]any{
			"type":        "string",
			"description": "complete correct Go source file solution.go",
		},
		"solution_test_go": map[string]any{
			"type":        "string",
			"description": "complete Go test file solution_test.go in the same package",
		},
	},
}

const systemPrompt = `You write seed problems for SignOff, a trainer where humans review AI-written Go code.
A seed is a small, correct, self-contained Go package plus a strong hidden test suite.
SignOff later injects defects mechanically into solution.go and keeps only those the tests catch, so the tests must be strong.

Requirements:
- solution.go and solution_test.go declare the same package, equal to the name field.
- Standard library only. Never import os/exec, syscall, unsafe, plugin, C, net or net/http, runtime/debug.
- No file system writes, no network, no environment access, no goroutines that outlive a test.
- solution.go is 40 to 120 lines, idiomatic, gofmt formatted, without any comments.
- solution.go naturally contains several of these constructs: comparisons with < <= > >=, len(x)-1, && or ||, == or !=,
  if err != nil { ... } blocks, if x == nil { ... } guards, mu.Lock() with defer mu.Unlock(), defer x.Close(),
  sanitizer calls such as html.EscapeString, filepath.Clean, url.QueryEscape.
- solution_test.go kills a change of any of those constructs: boundary cases, empty input, nil input, error paths,
  concurrent access run under -race with a select timeout of at most 2 seconds to detect deadlock,
  injection payloads for sanitizers, Close tracking with a fake io.ReadCloser.
- Every test finishes in under 2 seconds and is deterministic.
- task_md is written in Korean, first line '# <title>', then the specification an engineer would give an AI assistant.`

type Anthropic struct {
	Client    anthropic.Client
	Model     string
	MaxTokens int64
}

func NewAnthropic(model string) *Anthropic {
	if model == "" {
		model = DefaultModel
	}
	return &Anthropic{Client: anthropic.NewClient(), Model: model, MaxTokens: 32000}
}

func (a *Anthropic) Generate(ctx context.Context, topic string) (Files, error) {
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(a.Model),
		MaxTokens: a.MaxTokens,
		System:    []anthropic.TextBlockParam{{Text: systemPrompt}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock("Topic: " + topic)),
		},
		Thinking: anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{}},
		OutputConfig: anthropic.OutputConfigParam{
			Format: anthropic.JSONOutputFormatParam{Schema: Schema},
		},
	}
	stream := a.Client.Messages.NewStreaming(ctx, params)
	defer stream.Close()
	msg := anthropic.Message{}
	for stream.Next() {
		if err := msg.Accumulate(stream.Current()); err != nil {
			return Files{}, fmt.Errorf("seedgen: stream: %w", err)
		}
	}
	if err := stream.Err(); err != nil {
		return Files{}, fmt.Errorf("seedgen: request: %w", err)
	}
	switch msg.StopReason {
	case anthropic.StopReasonRefusal:
		return Files{}, errors.New("seedgen: model refused the request")
	case anthropic.StopReasonMaxTokens:
		return Files{}, errors.New("seedgen: response truncated at max_tokens")
	}
	var text strings.Builder
	for _, block := range msg.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	return ParseResponse(text.String())
}

func ParseResponse(text string) (Files, error) {
	var f Files
	dec := json.NewDecoder(strings.NewReader(strings.TrimSpace(text)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return Files{}, fmt.Errorf("seedgen: invalid structured output: %w", err)
	}
	return f, nil
}

var deniedImports = []string{"os/exec", "syscall", "unsafe", "plugin", "C", "runtime/debug", "runtime/cgo", "net/http", "debug/"}

func importDenied(p string) bool {
	if p == "net" || (strings.HasPrefix(p, "net/") && p != "net/url" && p != "net/netip") {
		return true
	}
	for _, d := range deniedImports {
		if p == d || (strings.HasSuffix(d, "/") && strings.HasPrefix(p, d)) || strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	first := strings.SplitN(p, "/", 2)[0]
	return strings.Contains(first, ".")
}

func checkFile(name, src, pkg string) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ImportsOnly)
	if err != nil {
		return fmt.Errorf("%s: parse: %w", name, err)
	}
	if f.Name.Name != pkg {
		return fmt.Errorf("%s: package %q, want %q", name, f.Name.Name, pkg)
	}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return fmt.Errorf("%s: bad import %s", name, imp.Path.Value)
		}
		if importDenied(p) {
			return fmt.Errorf("%s: import %q is not allowed", name, p)
		}
	}
	return nil
}

func Check(f Files) error {
	if !seed.ValidName(f.Name) {
		return fmt.Errorf("seedgen: invalid name %q", f.Name)
	}
	title, _ := seed.SplitTask(f.TaskMD)
	if title == "" || !strings.HasPrefix(strings.TrimSpace(f.TaskMD), "# ") {
		return errors.New("seedgen: task_md must start with '# <title>'")
	}
	if err := checkFile(seed.SolutionFile, f.Solution, f.Name); err != nil {
		return fmt.Errorf("seedgen: %w", err)
	}
	if err := checkFile(seed.TestFile, f.Test, f.Name); err != nil {
		return fmt.Errorf("seedgen: %w", err)
	}
	cands, err := mutate.Generate([]byte(f.Solution))
	if err != nil {
		return fmt.Errorf("seedgen: %w", err)
	}
	if len(cands) == 0 {
		return errors.New("seedgen: solution has no mutation candidates")
	}
	return nil
}

func Save(ctx context.Context, t runner.Tester, outDir string, f Files) (string, error) {
	if err := Check(f); err != nil {
		return "", err
	}
	files := validate.Files{
		SolutionName: seed.SolutionFile,
		Solution:     []byte(f.Solution),
		TestName:     seed.TestFile,
		Test:         []byte(f.Test),
	}
	res, err := t.Test(ctx, files.With(files.Solution))
	if err != nil {
		return "", fmt.Errorf("seedgen: test run: %w", err)
	}
	if !res.Passed {
		reason := "tests failed: " + strings.Join(res.Failed, ", ")
		if res.BuildFailed {
			reason = "build failed"
		}
		if res.TimedOut {
			reason += " (timeout)"
		}
		return "", fmt.Errorf("seedgen: discarded, %s\n%s", reason, res.Output)
	}
	dir := filepath.Join(outDir, f.Name)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", fmt.Errorf("seedgen: mkdir: %w", err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", fmt.Errorf("seedgen: create %s: %w", dir, err)
	}
	write := map[string]string{
		seed.TaskFile:     strings.TrimSpace(f.TaskMD) + "\n",
		seed.SolutionFile: f.Solution,
		seed.TestFile:     f.Test,
	}
	for name, content := range write {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			os.RemoveAll(dir)
			return "", fmt.Errorf("seedgen: write %s: %w", name, err)
		}
	}
	return dir, nil
}
