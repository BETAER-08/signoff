package stats

import (
	"math"
	"sort"

	"github.com/BETAER-08/signoff/internal/model"
)

type TypeStat struct {
	Type         string  `json:"type"`
	Total        int     `json:"total"`
	Located      int     `json:"located"`
	TypeCorrect  int     `json:"type_correct"`
	DetectRate   float64 `json:"detect_rate"`
	TypeAccuracy float64 `json:"type_accuracy"`
}

type ProblemStat struct {
	ProblemID  string  `json:"problem_id"`
	Attempts   int     `json:"attempts"`
	Solved     bool    `json:"solved"`
	BestScore  float64 `json:"best_score"`
	LastStatus string  `json:"last_status"`
}

type Summary struct {
	Submissions     int                    `json:"submissions"`
	Accepted        int                    `json:"accepted"`
	ACRate          float64                `json:"ac_rate"`
	AvgScore        float64                `json:"avg_score"`
	VerdictAccuracy float64                `json:"verdict_accuracy"`
	Marks           int                    `json:"marks"`
	FalsePositives  int                    `json:"false_positives"`
	FPRate          float64                `json:"fp_rate"`
	ProblemsTotal   int                    `json:"problems_total"`
	ProblemsSolved  int                    `json:"problems_solved"`
	Types           []TypeStat             `json:"types"`
	Weakest         string                 `json:"weakest,omitempty"`
	Problems        map[string]ProblemStat `json:"problems"`
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return math.Round(float64(a)/float64(b)*10000) / 10000
}

func Compute(subs []model.Submission, problemIDs []string) Summary {
	s := Summary{Problems: map[string]ProblemStat{}, ProblemsTotal: len(problemIDs)}
	for _, id := range problemIDs {
		s.Problems[id] = ProblemStat{ProblemID: id}
	}
	types := map[string]*TypeStat{}
	for _, t := range model.DefectTypes {
		types[t] = &TypeStat{Type: t}
	}
	sorted := append([]model.Submission(nil), subs...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].SubmittedAt.Before(sorted[j].SubmittedAt) })
	scoreSum := 0.0
	verdictOK := 0
	for _, sub := range sorted {
		r := sub.Result
		s.Submissions++
		scoreSum += r.Score
		if r.Status == model.StatusAC {
			s.Accepted++
		}
		if r.VerdictCorrect {
			verdictOK++
		}
		s.Marks += r.MarkCount
		s.FalsePositives += len(r.FalsePositives)
		for _, d := range r.Defects {
			ts, ok := types[d.Type]
			if !ok {
				ts = &TypeStat{Type: d.Type}
				types[d.Type] = ts
			}
			ts.Total++
			if d.Outcome == model.OutcomeHit || d.Outcome == model.OutcomeLocation {
				ts.Located++
			}
			if d.Outcome == model.OutcomeHit {
				ts.TypeCorrect++
			}
		}
		ps := s.Problems[sub.ProblemID]
		ps.ProblemID = sub.ProblemID
		ps.Attempts++
		if r.Status == model.StatusAC {
			ps.Solved = true
		}
		if r.Score > ps.BestScore {
			ps.BestScore = r.Score
		}
		ps.LastStatus = r.Status
		s.Problems[sub.ProblemID] = ps
	}
	s.ACRate = ratio(s.Accepted, s.Submissions)
	s.VerdictAccuracy = ratio(verdictOK, s.Submissions)
	s.FPRate = ratio(s.FalsePositives, s.Marks)
	if s.Submissions > 0 {
		s.AvgScore = math.Round(scoreSum/float64(s.Submissions)*10000) / 10000
	}
	for _, id := range problemIDs {
		if s.Problems[id].Solved {
			s.ProblemsSolved++
		}
	}
	weakRate := 2.0
	keys := make([]string, 0, len(types))
	for k := range types {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	order := map[string]int{}
	for i, t := range model.DefectTypes {
		order[t] = i
	}
	sort.SliceStable(keys, func(i, j int) bool {
		oi, iok := order[keys[i]]
		oj, jok := order[keys[j]]
		if iok && jok {
			return oi < oj
		}
		return iok
	})
	for _, k := range keys {
		ts := types[k]
		ts.DetectRate = ratio(ts.Located, ts.Total)
		ts.TypeAccuracy = ratio(ts.TypeCorrect, ts.Located)
		s.Types = append(s.Types, *ts)
		if ts.Total > 0 && ts.DetectRate < weakRate {
			weakRate = ts.DetectRate
			s.Weakest = ts.Type
		}
	}
	return s
}
