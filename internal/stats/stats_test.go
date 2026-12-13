package stats

import (
	"testing"
	"time"

	"github.com/BETAER-08/signoff/internal/model"
)

func TestCompute(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	subs := []model.Submission{
		{ProblemID: "a", SubmittedAt: t0.Add(2 * time.Minute), Result: model.Result{Status: model.StatusAC, Score: 1, VerdictCorrect: true, MarkCount: 1,
			Defects: []model.DefectOutcome{{Type: model.TypeLogic, Outcome: model.OutcomeHit}}}},
		{ProblemID: "a", SubmittedAt: t0, Result: model.Result{Status: model.StatusWA, Score: 0, VerdictCorrect: false, MarkCount: 2,
			FalsePositives: []model.Mark{{Line: 1, Type: model.TypeLogic}, {Line: 2, Type: model.TypeLogic}},
			Defects:        []model.DefectOutcome{{Type: model.TypeLogic, Outcome: model.OutcomeMissed}}}},
		{ProblemID: "b", SubmittedAt: t0.Add(time.Minute), Result: model.Result{Status: model.StatusWA, Score: 0.5, VerdictCorrect: true, MarkCount: 1,
			Defects: []model.DefectOutcome{{Type: model.TypeSecurity, Outcome: model.OutcomeLocation}, {Type: model.TypeConcurrency, Outcome: model.OutcomeMissed}}}},
	}
	s := Compute(subs, []string{"a", "b", "c"})
	if s.Submissions != 3 || s.Accepted != 1 || s.ACRate != 0.3333 || s.AvgScore != 0.5 || s.VerdictAccuracy != 0.6667 {
		t.Errorf("summary = %+v", s)
	}
	if s.Marks != 4 || s.FalsePositives != 2 || s.FPRate != 0.5 {
		t.Errorf("fp = %+v", s)
	}
	if s.ProblemsTotal != 3 || s.ProblemsSolved != 1 {
		t.Errorf("problems = %+v", s)
	}
	pa := s.Problems["a"]
	if pa.Attempts != 2 || !pa.Solved || pa.BestScore != 1 || pa.LastStatus != model.StatusAC {
		t.Errorf("problem a = %+v", pa)
	}
	if len(s.Types) != len(model.DefectTypes) || s.Types[0].Type != model.TypeOffByOne {
		t.Errorf("types order = %+v", s.Types)
	}
	for _, ts := range s.Types {
		switch ts.Type {
		case model.TypeLogic:
			if ts.Total != 2 || ts.Located != 1 || ts.DetectRate != 0.5 || ts.TypeAccuracy != 1 {
				t.Errorf("logic = %+v", ts)
			}
		case model.TypeSecurity:
			if ts.DetectRate != 1 || ts.TypeAccuracy != 0 {
				t.Errorf("security = %+v", ts)
			}
		}
	}
	if s.Weakest != model.TypeConcurrency {
		t.Errorf("weakest = %s", s.Weakest)
	}
	empty := Compute(nil, nil)
	if empty.ACRate != 0 || empty.Weakest != "" || empty.FPRate != 0 {
		t.Errorf("empty = %+v", empty)
	}
}
