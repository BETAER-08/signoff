package validate

import (
	"context"
	"fmt"
	"sync"

	"github.com/BETAER-08/signoff/internal/mutate"
	"github.com/BETAER-08/signoff/internal/runner"
)

const (
	StatusKilled     = "killed"
	StatusBuildFail  = "build-fail"
	StatusEquivalent = "equivalent"
	StatusError      = "error"
)

type Outcome struct {
	Candidate mutate.Candidate `json:"candidate"`
	Status    string           `json:"status"`
	KilledBy  []string         `json:"killed_by"`
	TimedOut  bool             `json:"timed_out"`
	Err       string           `json:"error,omitempty"`
}

type Files struct {
	SolutionName string
	Solution     []byte
	TestName     string
	Test         []byte
}

func (f Files) With(code []byte) map[string][]byte {
	return map[string][]byte{
		f.SolutionName: code,
		f.TestName:     f.Test,
	}
}

func Classify(res runner.Result) string {
	switch {
	case res.BuildFailed:
		return StatusBuildFail
	case res.Passed:
		return StatusEquivalent
	default:
		return StatusKilled
	}
}

func Validate(ctx context.Context, t runner.Tester, files Files, cands []mutate.Candidate, workers int) []Outcome {
	if workers < 1 {
		workers = 1
	}
	out := make([]Outcome, len(cands))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				out[i] = One(ctx, t, files, cands[i])
			}
		}()
	}
	for i := range cands {
		if ctx.Err() != nil {
			out[i] = Outcome{Candidate: cands[i], Status: StatusError, Err: ctx.Err().Error()}
			continue
		}
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return out
}

func One(ctx context.Context, t runner.Tester, files Files, c mutate.Candidate) Outcome {
	code, _, err := mutate.Apply(files.Solution, []mutate.Candidate{c})
	if err != nil {
		return Outcome{Candidate: c, Status: StatusError, Err: err.Error()}
	}
	res, err := t.Test(ctx, files.With(code))
	if err != nil {
		return Outcome{Candidate: c, Status: StatusError, Err: fmt.Sprintf("test run: %v", err)}
	}
	o := Outcome{Candidate: c, Status: Classify(res), TimedOut: res.TimedOut}
	if o.Status == StatusKilled {
		o.KilledBy = res.Failed
	}
	return o
}

func Killed(outs []Outcome) []Outcome {
	var k []Outcome
	for _, o := range outs {
		if o.Status == StatusKilled {
			k = append(k, o)
		}
	}
	return k
}
