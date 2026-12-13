package gen

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/BETAER-08/signoff/internal/compose"
	"github.com/BETAER-08/signoff/internal/model"
	"github.com/BETAER-08/signoff/internal/mutate"
	"github.com/BETAER-08/signoff/internal/runner"
	"github.com/BETAER-08/signoff/internal/seed"
	"github.com/BETAER-08/signoff/internal/validate"
)

type Options struct {
	SeedsDir   string
	OutDir     string
	Variants   int
	MaxDefects int
	CleanRatio float64
	RandSeed   uint64
	Workers    int
	Tester     runner.Tester
	Log        io.Writer
	Now        time.Time
}

type SeedReport struct {
	Seed       string         `json:"seed"`
	Candidates int            `json:"candidates"`
	Killed     int            `json:"killed"`
	BuildFail  int            `json:"build_fail"`
	Equivalent int            `json:"equivalent"`
	Errors     int            `json:"errors"`
	KilledType map[string]int `json:"killed_by_type"`
	Compose    compose.Stats  `json:"compose"`
	Problems   []string       `json:"problems"`
}

type Report struct {
	Seeds      []SeedReport   `json:"seeds"`
	Problems   int            `json:"problems"`
	Clean      int            `json:"clean"`
	Candidates int            `json:"candidates"`
	Killed     int            `json:"killed"`
	Discarded  int            `json:"discarded"`
	BuildFail  int            `json:"build_fail"`
	Equivalent int            `json:"equivalent"`
	Errors     int            `json:"errors"`
	Rejected   int            `json:"compose_rejected"`
	KilledType map[string]int `json:"killed_by_type"`
	Elapsed    time.Duration  `json:"elapsed"`
}

func CleanAllocation(names []string, variants int, ratio float64, randSeed uint64) map[string]int {
	alloc := map[string]int{}
	if variants <= 0 || ratio <= 0 || len(names) == 0 {
		return alloc
	}
	total := int(math.Round(float64(variants*len(names)) * ratio))
	if total > len(names) {
		total = len(names)
	}
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	rng := compose.NewRand(randSeed, "__clean__")
	for _, i := range rng.Perm(len(sorted))[:total] {
		alloc[sorted[i]] = 1
	}
	return alloc
}

func Run(ctx context.Context, opts Options) (Report, error) {
	start := time.Now()
	rep := Report{KilledType: map[string]int{}}
	if opts.Log == nil {
		opts.Log = io.Discard
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now().UTC().Truncate(time.Second)
	}
	if opts.Variants < 1 {
		return rep, fmt.Errorf("gen: variants must be >= 1")
	}
	if opts.MaxDefects < 0 {
		return rep, fmt.Errorf("gen: max-defects must be >= 0")
	}
	if opts.CleanRatio < 0 || opts.CleanRatio > 1 {
		return rep, fmt.Errorf("gen: clean-ratio must be within [0,1]")
	}
	seeds, err := seed.LoadAll(opts.SeedsDir)
	if err != nil {
		return rep, err
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return rep, fmt.Errorf("gen: mkdir %s: %w", opts.OutDir, err)
	}
	names := make([]string, len(seeds))
	for i, s := range seeds {
		names[i] = s.Name
	}
	alloc := CleanAllocation(names, opts.Variants, opts.CleanRatio, opts.RandSeed)
	for _, s := range seeds {
		sr, err := runSeed(ctx, opts, s, alloc[s.Name])
		if err != nil {
			return rep, err
		}
		rep.Seeds = append(rep.Seeds, sr)
		rep.Problems += sr.Compose.Problems
		rep.Clean += sr.Compose.Clean
		rep.Candidates += sr.Candidates
		rep.Killed += sr.Killed
		rep.BuildFail += sr.BuildFail
		rep.Equivalent += sr.Equivalent
		rep.Errors += sr.Errors
		rep.Rejected += sr.Compose.Rejected + sr.Compose.BuildFail
		for k, v := range sr.KilledType {
			rep.KilledType[k] += v
		}
	}
	rep.Discarded = rep.BuildFail + rep.Equivalent + rep.Errors
	rep.Elapsed = time.Since(start)
	return rep, nil
}

func runSeed(ctx context.Context, opts Options, s compose.Seed, clean int) (SeedReport, error) {
	sr := SeedReport{Seed: s.Name, KilledType: map[string]int{}}
	base, err := opts.Tester.Test(ctx, s.Files.With(s.Files.Solution))
	if err != nil {
		return sr, fmt.Errorf("gen: seed %s baseline: %w", s.Name, err)
	}
	if !base.Passed {
		return sr, fmt.Errorf("gen: seed %s baseline does not pass go test -race (failed=%v build_failed=%v)\n%s", s.Name, base.Failed, base.BuildFailed, base.Output)
	}
	cands, err := mutate.Generate(s.Files.Solution)
	if err != nil {
		return sr, fmt.Errorf("gen: seed %s: %w", s.Name, err)
	}
	sr.Candidates = len(cands)
	fmt.Fprintf(opts.Log, "[%s] baseline ok, %d candidates\n", s.Name, len(cands))
	outs := validate.Validate(ctx, opts.Tester, s.Files, cands, opts.Workers)
	if ctx.Err() != nil {
		return sr, ctx.Err()
	}
	for _, o := range outs {
		switch o.Status {
		case validate.StatusKilled:
			sr.Killed++
			sr.KilledType[o.Candidate.Type]++
		case validate.StatusBuildFail:
			sr.BuildFail++
		case validate.StatusEquivalent:
			sr.Equivalent++
		default:
			sr.Errors++
		}
		fmt.Fprintf(opts.Log, "[%s] %s %-14s L%-3d %-11s %v\n", s.Name, o.Candidate.ID, o.Candidate.Type, o.Candidate.Line, o.Status, o.KilledBy)
	}
	probs, cst, err := compose.Compose(ctx, opts.Tester, s, validate.Killed(outs), compose.Options{
		Variants:   opts.Variants,
		Clean:      clean,
		MaxDefects: opts.MaxDefects,
		RandSeed:   opts.RandSeed,
		Now:        opts.Now,
	})
	if err != nil {
		return sr, err
	}
	sr.Compose = cst
	if err := removeStale(opts.OutDir, s.Name); err != nil {
		return sr, err
	}
	for _, p := range probs {
		if err := WriteProblem(opts.OutDir, p); err != nil {
			return sr, err
		}
		sr.Problems = append(sr.Problems, p.ID)
		fmt.Fprintf(opts.Log, "[%s] wrote %s (%d defects, %s)\n", s.Name, p.ID, len(p.Defects), p.Difficulty)
	}
	return sr, nil
}

func removeStale(dir, seedName string) error {
	matches, err := filepath.Glob(filepath.Join(dir, seedName+"-[0-9][0-9].json"))
	if err != nil {
		return err
	}
	for _, m := range matches {
		if err := os.Remove(m); err != nil {
			return fmt.Errorf("gen: remove %s: %w", m, err)
		}
	}
	return nil
}

func WriteProblem(dir string, p model.Problem) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".problem-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, filepath.Join(dir, p.ID+".json"))
}
