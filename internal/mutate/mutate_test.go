package mutate

import (
	"errors"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/BETAER-08/signoff/internal/model"
)

const sample = `package sample

import (
	"html"
	"net/url"
	"os"
	"sync"
)

type S struct {
	mu sync.Mutex
	n  int
}

func (s *S) Inc(xs []int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s == nil {
		return 0
	}
	for i := 0; i < len(xs); i++ {
		if xs[i] > 0 && xs[i] != 7 {
			s.n++
		}
	}
	return xs[len(xs)-1]
}

func Read(p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	return nil
}

func Only(p string) error {
	err := os.Remove(p)
	if err != nil {
		return err
	}
	return nil
}

func Render(a, b string) string {
	return html.EscapeString(a) + url.QueryEscape(b) + html.EscapeString(b)
}
`

func gen(t *testing.T, src string) []Candidate {
	t.Helper()
	c, err := Generate([]byte(src))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	return c
}

func byOperator(cs []Candidate) map[string][]Candidate {
	m := map[string][]Candidate{}
	for _, c := range cs {
		m[c.Operator] = append(m[c.Operator], c)
	}
	return m
}

func mustCompile(t *testing.T, src []byte) {
	t.Helper()
	if _, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0); err != nil {
		t.Fatalf("mutated source does not parse: %v\n%s", err, src)
	}
}

func TestGenerateFindsAllOperators(t *testing.T) {
	cs := gen(t, sample)
	ops := byOperator(cs)
	want := map[string]string{
		"remove-lock":         model.TypeConcurrency,
		"remove-defer-unlock": model.TypeConcurrency,
		"remove-nil-guard":    model.TypeNilCheck,
		"swap<":               model.TypeOffByOne,
		"swap>":               model.TypeOffByOne,
		"swap&&":              model.TypeLogic,
		"swap!=":              model.TypeLogic,
		"len-minus-one":       model.TypeOffByOne,
		"remove-err-check":    model.TypeErrorHandling,
		"remove-defer-close":  model.TypeResource,
		"remove-sanitizer":    model.TypeSecurity,
	}
	for op, typ := range want {
		got, ok := ops[op]
		if !ok {
			t.Errorf("operator %s not generated", op)
			continue
		}
		for _, c := range got {
			if c.Type != typ {
				t.Errorf("%s type = %s, want %s", op, c.Type, typ)
			}
		}
	}
	for i, c := range cs {
		if c.ID == "" || (i > 0 && cs[i-1].Edits[0].Start > c.Edits[0].Start) {
			t.Fatalf("candidates not sorted or missing id at %d", i)
		}
	}
	if len(ops["remove-sanitizer"]) != 3 {
		t.Errorf("sanitizers = %d, want 3", len(ops["remove-sanitizer"]))
	}
}

func TestGenerateDeterministic(t *testing.T) {
	a := gen(t, sample)
	b := gen(t, sample)
	if len(a) != len(b) {
		t.Fatalf("len differs")
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Edits[0] != b[i].Edits[0] {
			t.Fatalf("candidate %d differs", i)
		}
	}
}

func TestEveryCandidateParses(t *testing.T) {
	for _, c := range gen(t, sample) {
		out, _, err := Apply([]byte(sample), []Candidate{c})
		if err != nil {
			t.Fatalf("%s: %v", c.ID, err)
		}
		if string(out) == sample {
			t.Errorf("%s produced no change", c.ID)
		}
		mustCompile(t, out)
	}
}

func TestErrCheckReplacementWhenErrUnused(t *testing.T) {
	ops := byOperator(gen(t, sample))
	var read, only *Candidate
	for i, c := range ops["remove-err-check"] {
		switch c.Line {
		case 31:
			read = &ops["remove-err-check"][i]
		case 40:
			only = &ops["remove-err-check"][i]
		}
	}
	if read == nil || only == nil {
		t.Fatalf("err checks not found: %+v", ops["remove-err-check"])
	}
	if read.Edits[0].Text != "\t_ = err\n" || only.Edits[0].Text != "\t_ = err\n" {
		t.Errorf("unused err must become `_ = err`: %q %q", read.Edits[0].Text, only.Edits[0].Text)
	}
	src := `package p

func f() (int, error) { return 0, nil }

func g() error {
	n, err := f()
	if err != nil {
		return err
	}
	if n > 0 {
		return err
	}
	return nil
}
`
	for _, c := range byOperator(gen(t, src))["remove-err-check"] {
		if c.Edits[0].Text != "" {
			t.Errorf("err used elsewhere must be removed entirely, got %q", c.Edits[0].Text)
		}
		if c.Line != 7 || c.EndLine != 9 {
			t.Errorf("span = %d-%d, want 7-9", c.Line, c.EndLine)
		}
		if c.Original != "if err != nil {\n\treturn err\n}" || c.Mutated != "" {
			t.Errorf("original/mutated = %q / %q", c.Original, c.Mutated)
		}
	}
}

func TestSanitizerImportRemoval(t *testing.T) {
	var single []Candidate
	for _, c := range byOperator(gen(t, sample))["remove-sanitizer"] {
		if strings.Contains(c.Description, "url.QueryEscape") {
			single = append(single, c)
		} else if len(c.Edits) != 1 {
			t.Errorf("html has two uses, must not remove import: %+v", c)
		}
	}
	if len(single) != 1 || len(single[0].Edits) != 2 {
		t.Fatalf("url.QueryEscape candidate must also remove import: %+v", single)
	}
	out, _, err := Apply([]byte(sample), single)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), `"net/url"`) || !strings.Contains(string(out), "+ b +") {
		t.Errorf("unexpected output:\n%s", out)
	}
	mustCompile(t, out)
}

func TestNilGuardSkipsErrAndElse(t *testing.T) {
	src := `package p

func f(x *int, err error) int {
	if err == nil {
		return 1
	}
	if x == nil {
		return 2
	} else {
		return 3
	}
}
`
	if got := byOperator(gen(t, src))["remove-nil-guard"]; len(got) != 0 {
		t.Errorf("unexpected nil guards: %+v", got)
	}
}

func TestApplyLineSpans(t *testing.T) {
	cs := gen(t, sample)
	ops := byOperator(cs)
	lock := ops["remove-lock"][0]
	ltOp := ops["swap<"][0]
	nilGuard := ops["remove-nil-guard"][0]
	out, spans, err := Apply([]byte(sample), []Candidate{lock, nilGuard, ltOp})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(out), "\n")
	if lines[15] != "\tdefer s.mu.Unlock()" {
		t.Fatalf("line 16 = %q", lines[15])
	}
	if spans[0] != (Span{Line: 15, EndLine: 16}) {
		t.Errorf("lock span = %+v", spans[0])
	}
	if spans[1] != (Span{Line: 16, EndLine: 17}) {
		t.Errorf("nil guard span = %+v", spans[1])
	}
	if !strings.Contains(lines[spans[2].Line-1], "i <= len(xs)") {
		t.Errorf("swap span line %d = %q", spans[2].Line, lines[spans[2].Line-1])
	}
	mustCompile(t, out)
}

func TestApplyOverlap(t *testing.T) {
	src := []byte("package p\n\nvar x = 1 < 2\n")
	a := Candidate{ID: "a", Edits: []Edit{{Start: 20, End: 21, Text: "<="}}}
	b := Candidate{ID: "b", Edits: []Edit{{Start: 20, End: 22, Text: ""}}}
	if _, _, err := Apply(src, []Candidate{a, b}); !errors.Is(err, ErrOverlap) {
		t.Errorf("err = %v, want ErrOverlap", err)
	}
	bad := Candidate{ID: "c", Edits: []Edit{{Start: 5, End: 500}}}
	if _, _, err := Apply(src, []Candidate{bad}); err == nil {
		t.Errorf("out of range edit accepted")
	}
}

func TestConflicts(t *testing.T) {
	a := Candidate{Line: 10, EndLine: 12, Edits: []Edit{{Start: 100, End: 110}}}
	near := Candidate{Line: 14, EndLine: 14, Edits: []Edit{{Start: 200, End: 201}}}
	far := Candidate{Line: 15, EndLine: 15, Edits: []Edit{{Start: 300, End: 301}}}
	overlap := Candidate{Line: 40, EndLine: 40, Edits: []Edit{{Start: 105, End: 106}}}
	if !Conflicts(a, near, 2) {
		t.Errorf("near lines must conflict")
	}
	if Conflicts(a, far, 2) {
		t.Errorf("far lines must not conflict")
	}
	if !Conflicts(a, overlap, 2) {
		t.Errorf("overlapping bytes must conflict")
	}
}

func TestGenerateParseError(t *testing.T) {
	if _, err := Generate([]byte("package")); err == nil {
		t.Errorf("expected parse error")
	}
}

func TestApplyInlineDeletionSpan(t *testing.T) {
	src := "package p\n\nfunc L(xs []int) int {\n\treturn xs[len(xs)-1]\n}\n"
	c := byOperator(gen(t, src))["len-minus-one"]
	if len(c) != 1 {
		t.Fatalf("len-minus-one = %+v", c)
	}
	out, spans, err := Apply([]byte(src), c)
	if err != nil {
		t.Fatal(err)
	}
	if spans[0] != (Span{Line: 4, EndLine: 4}) || !strings.Contains(string(out), "xs[len(xs)]") {
		t.Errorf("span = %+v out=%s", spans[0], out)
	}
	if c[0].Original != "return xs[len(xs)-1]" || c[0].Mutated != "return xs[len(xs)]" {
		t.Errorf("snippets = %q / %q", c[0].Original, c[0].Mutated)
	}
}
