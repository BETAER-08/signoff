package score

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/BETAER-08/signoff/internal/model"
)

const (
	FullPoint      = 1.0
	LocationPoint  = 0.5
	FalsePenalty   = 0.5
	MaxMarks       = 200
	exactDPDefects = 12
)

var (
	ErrVerdict  = errors.New("score: verdict must be approve or reject")
	ErrMarkType = errors.New("score: unknown defect type")
	ErrMarkLine = errors.New("score: mark line out of range")
	ErrTooMany  = errors.New("score: too many marks")
)

func Normalize(marks []model.Mark, lines int) ([]model.Mark, error) {
	if len(marks) > MaxMarks {
		return nil, ErrTooMany
	}
	seen := map[model.Mark]bool{}
	out := make([]model.Mark, 0, len(marks))
	for _, m := range marks {
		if !model.ValidDefectType(m.Type) {
			return nil, fmt.Errorf("%w: %q", ErrMarkType, m.Type)
		}
		if m.Line < 1 || (lines > 0 && m.Line > lines) {
			return nil, fmt.Errorf("%w: %d", ErrMarkLine, m.Line)
		}
		if seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Type < out[j].Type
	})
	return out, nil
}

func InRange(d model.Defect, line int) bool {
	return line >= d.Line-1 && line <= d.EndLine+1
}

func points(d model.Defect, m model.Mark) float64 {
	if !InRange(d, m.Line) {
		return 0
	}
	if d.Type == m.Type {
		return FullPoint
	}
	return LocationPoint
}

func Score(defects []model.Defect, marks []model.Mark, verdict string) (model.Result, error) {
	if verdict != model.VerdictApprove && verdict != model.VerdictReject {
		return model.Result{}, ErrVerdict
	}
	assign := match(defects, marks)
	res := model.Result{
		Verdict:         verdict,
		ExpectedVerdict: model.VerdictApprove,
		MarkCount:       len(marks),
		Defects:         make([]model.DefectOutcome, len(defects)),
		FalsePositives:  []model.Mark{},
	}
	if len(defects) > 0 {
		res.ExpectedVerdict = model.VerdictReject
	}
	res.VerdictCorrect = verdict == res.ExpectedVerdict
	used := make([]bool, len(marks))
	allLocated := true
	for i, d := range defects {
		o := model.DefectOutcome{DefectID: d.ID, Type: d.Type, Line: d.Line, EndLine: d.EndLine, Outcome: model.OutcomeMissed}
		if j := assign[i]; j >= 0 {
			used[j] = true
			m := marks[j]
			o.MarkLine, o.MarkType = m.Line, m.Type
			p := points(d, m)
			res.HitPoints += p
			if p == FullPoint {
				o.Outcome = model.OutcomeHit
			} else {
				o.Outcome = model.OutcomeLocation
			}
		} else {
			allLocated = false
		}
		res.Defects[i] = o
	}
	for j, m := range marks {
		if !used[j] {
			res.FalsePositives = append(res.FalsePositives, m)
		}
	}
	res.Penalty = FalsePenalty * float64(len(res.FalsePositives))
	if len(defects) > 0 {
		res.Score = clamp((res.HitPoints - res.Penalty) / float64(len(defects)))
	} else {
		res.Score = clamp(1 - res.Penalty)
	}
	res.Score = math.Round(res.Score*10000) / 10000
	res.Status = model.StatusWA
	if res.VerdictCorrect && allLocated && len(res.FalsePositives) == 0 {
		res.Status = model.StatusAC
	}
	return res, nil
}

func clamp(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func weight(d model.Defect, m model.Mark) float64 {
	p := points(d, m)
	if p == 0 {
		return 0
	}
	return p + FalsePenalty
}

func match(defects []model.Defect, marks []model.Mark) []int {
	if len(defects) <= exactDPDefects {
		return matchDP(defects, marks)
	}
	return matchGreedy(defects, marks)
}

func matchDP(defects []model.Defect, marks []model.Mark) []int {
	n := len(defects)
	size := 1 << n
	neg := math.Inf(-1)
	dp := make([]float64, size)
	for i := range dp {
		dp[i] = neg
	}
	dp[0] = 0
	choice := make([][]int8, len(marks))
	for j, m := range marks {
		next := append([]float64(nil), dp...)
		ch := make([]int8, size)
		for i := range ch {
			ch[i] = -1
		}
		for mask := 0; mask < size; mask++ {
			if dp[mask] == neg {
				continue
			}
			for i := 0; i < n; i++ {
				if mask&(1<<i) != 0 {
					continue
				}
				w := weight(defects[i], m)
				if w == 0 {
					continue
				}
				nm := mask | 1<<i
				if v := dp[mask] + w; v > next[nm]+1e-9 {
					next[nm] = v
					ch[nm] = int8(i)
				}
			}
		}
		dp = next
		choice[j] = ch
	}
	best := 0
	for mask := 1; mask < size; mask++ {
		if dp[mask] > dp[best]+1e-9 {
			best = mask
		}
	}
	assign := make([]int, n)
	for i := range assign {
		assign[i] = -1
	}
	mask := best
	for j := len(marks) - 1; j >= 0; j-- {
		i := choice[j][mask]
		if i < 0 {
			continue
		}
		assign[i] = j
		mask &^= 1 << int(i)
	}
	return assign
}

func matchGreedy(defects []model.Defect, marks []model.Mark) []int {
	type pair struct {
		i, j int
		w    float64
	}
	var pairs []pair
	for i, d := range defects {
		for j, m := range marks {
			if w := weight(d, m); w > 0 {
				pairs = append(pairs, pair{i, j, w})
			}
		}
	}
	sort.SliceStable(pairs, func(a, b int) bool { return pairs[a].w > pairs[b].w })
	assign := make([]int, len(defects))
	for i := range assign {
		assign[i] = -1
	}
	usedMark := make([]bool, len(marks))
	for _, p := range pairs {
		if assign[p.i] >= 0 || usedMark[p.j] {
			continue
		}
		assign[p.i] = p.j
		usedMark[p.j] = true
	}
	return assign
}
