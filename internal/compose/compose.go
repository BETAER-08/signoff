package compose

import (
	"context"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"github.com/BETAER-08/signoff/internal/model"
	"github.com/BETAER-08/signoff/internal/mutate"
	"github.com/BETAER-08/signoff/internal/runner"
	"github.com/BETAER-08/signoff/internal/validate"
)

type Seed struct {
	Name      string
	Title     string
	Statement string
	Files     validate.Files
}

type Options struct {
	Variants   int
	Clean      int
	MaxDefects int
	RandSeed   uint64
	Attempts   int
	LineGap    int
	Now        time.Time
}

type Stats struct {
	Problems  int `json:"problems"`
	Clean     int `json:"clean"`
	Rejected  int `json:"rejected"`
	BuildFail int `json:"build_fail"`
	Duplicate int `json:"duplicate"`
	Shortfall int `json:"shortfall"`
}

var typeWeight = map[string]int{
	model.TypeOffByOne:      2,
	model.TypeLogic:         1,
	model.TypeErrorHandling: 1,
	model.TypeNilCheck:      1,
	model.TypeConcurrency:   3,
	model.TypeSecurity:      3,
	model.TypeResource:      2,
}

func Difficulty(defects []model.Defect) string {
	if len(defects) == 0 {
		return "medium"
	}
	pts := 0
	for _, d := range defects {
		pts += typeWeight[d.Type]
	}
	pts += len(defects) - 1
	switch {
	case pts <= 2:
		return "easy"
	case pts <= 4:
		return "medium"
	default:
		return "hard"
	}
}

func NewRand(seed uint64, name string) *rand.Rand {
	h := fnv.New64a()
	h.Write([]byte(name))
	return rand.New(rand.NewPCG(seed, h.Sum64()))
}

func Compose(ctx context.Context, t runner.Tester, s Seed, killed []validate.Outcome, opts Options) ([]model.Problem, Stats, error) {
	var st Stats
	if opts.Attempts <= 0 {
		opts.Attempts = 30
	}
	if opts.LineGap <= 0 {
		opts.LineGap = 2
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now().UTC()
	}
	rng := NewRand(opts.RandSeed, s.Name)
	clean := opts.Clean
	if clean > 1 {
		clean = 1
	}
	if clean > opts.Variants {
		clean = opts.Variants
	}
	maxK := opts.MaxDefects
	if maxK > len(killed) {
		maxK = len(killed)
	}
	if maxK < 1 {
		clean = min(1, opts.Variants)
	}
	slots := make([]bool, opts.Variants)
	if clean > 0 {
		slots[rng.IntN(opts.Variants)] = true
	}
	seen := map[string]bool{}
	var problems []model.Problem
	for i, isClean := range slots {
		if ctx.Err() != nil {
			return problems, st, ctx.Err()
		}
		id := fmt.Sprintf("%s-%02d", s.Name, len(problems)+1)
		if isClean {
			problems = append(problems, build(id, s, string(s.Files.Solution), nil, nil, nil, opts.Now))
			st.Clean++
			continue
		}
		if maxK < 1 {
			st.Shortfall++
			continue
		}
		made := false
		for a := 0; a < opts.Attempts && !made; a++ {
			k := 1 + rng.IntN(maxK)
			picked := pick(rng, killed, k, opts.LineGap)
			sig := signature(picked)
			if seen[sig] {
				st.Duplicate++
				continue
			}
			seen[sig] = true
			cands := make([]mutate.Candidate, len(picked))
			for j, o := range picked {
				cands[j] = o.Candidate
			}
			code, spans, err := mutate.Apply(s.Files.Solution, cands)
			if err != nil {
				st.Rejected++
				continue
			}
			res, err := t.Test(ctx, s.Files.With(code))
			if err != nil {
				return problems, st, fmt.Errorf("compose %s variant %d: %w", s.Name, i+1, err)
			}
			switch validate.Classify(res) {
			case validate.StatusBuildFail:
				st.BuildFail++
				continue
			case validate.StatusEquivalent:
				st.Rejected++
				continue
			}
			problems = append(problems, build(id, s, string(code), picked, spans, res.Failed, opts.Now))
			made = true
		}
		if !made {
			st.Shortfall++
		}
	}
	for i := range problems {
		problems[i].ID = fmt.Sprintf("%s-%02d", s.Name, i+1)
	}
	st.Problems = len(problems)
	return problems, st, nil
}

func pick(rng *rand.Rand, killed []validate.Outcome, k, gap int) []validate.Outcome {
	var picked []validate.Outcome
	for _, idx := range rng.Perm(len(killed)) {
		c := killed[idx]
		ok := true
		for _, p := range picked {
			if mutate.Conflicts(c.Candidate, p.Candidate, gap) {
				ok = false
				break
			}
		}
		if ok {
			picked = append(picked, c)
			if len(picked) == k {
				break
			}
		}
	}
	sort.Slice(picked, func(i, j int) bool {
		return picked[i].Candidate.Edits[0].Start < picked[j].Candidate.Edits[0].Start
	})
	return picked
}

func signature(picked []validate.Outcome) string {
	ids := make([]string, len(picked))
	for i, p := range picked {
		ids[i] = p.Candidate.ID
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

func build(id string, s Seed, code string, picked []validate.Outcome, spans []mutate.Span, composedFail []string, now time.Time) model.Problem {
	defects := make([]model.Defect, 0, len(picked))
	for j, o := range picked {
		killedBy := o.KilledBy
		if len(killedBy) == 0 {
			killedBy = composedFail
		}
		defects = append(defects, model.Defect{
			Type:        o.Candidate.Type,
			Line:        spans[j].Line,
			EndLine:     spans[j].EndLine,
			Original:    o.Candidate.Original,
			Mutated:     o.Candidate.Mutated,
			Description: o.Candidate.Description,
			KilledBy:    append([]string(nil), killedBy...),
		})
	}
	sort.SliceStable(defects, func(a, b int) bool { return defects[a].Line < defects[b].Line })
	for j := range defects {
		defects[j].ID = fmt.Sprintf("d%d", j+1)
	}
	return model.Problem{
		ID:          id,
		Title:       s.Title,
		Statement:   s.Statement,
		Code:        code,
		Difficulty:  Difficulty(defects),
		SourceSeed:  s.Name,
		CreatedAt:   now,
		Defects:     defects,
		HiddenTests: string(s.Files.Test),
	}
}
