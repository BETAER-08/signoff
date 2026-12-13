package score

import (
	"errors"
	"testing"

	"github.com/BETAER-08/signoff/internal/model"
)

var defects = []model.Defect{
	{ID: "d1", Type: model.TypeOffByOne, Line: 10, EndLine: 10},
	{ID: "d2", Type: model.TypeErrorHandling, Line: 20, EndLine: 22},
}

func mustScore(t *testing.T, ds []model.Defect, ms []model.Mark, v string) model.Result {
	t.Helper()
	r, err := Score(ds, ms, v)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPerfectAC(t *testing.T) {
	r := mustScore(t, defects, []model.Mark{{Line: 10, Type: model.TypeOffByOne}, {Line: 21, Type: model.TypeErrorHandling}}, model.VerdictReject)
	if r.Status != model.StatusAC || r.Score != 1 || r.HitPoints != 2 || r.Penalty != 0 {
		t.Errorf("result = %+v", r)
	}
	for _, d := range r.Defects {
		if d.Outcome != model.OutcomeHit {
			t.Errorf("outcome = %+v", d)
		}
	}
}

func TestToleranceWindow(t *testing.T) {
	for _, line := range []int{9, 11} {
		r := mustScore(t, defects[:1], []model.Mark{{Line: line, Type: model.TypeOffByOne}}, model.VerdictReject)
		if r.Defects[0].Outcome != model.OutcomeHit {
			t.Errorf("line %d should hit: %+v", line, r)
		}
	}
	for _, line := range []int{19, 23} {
		r := mustScore(t, defects[1:], []model.Mark{{Line: line, Type: model.TypeErrorHandling}}, model.VerdictReject)
		if r.Defects[0].Outcome != model.OutcomeHit {
			t.Errorf("multi-line defect line %d should hit", line)
		}
	}
	r := mustScore(t, defects[:1], []model.Mark{{Line: 12, Type: model.TypeOffByOne}}, model.VerdictReject)
	if r.Defects[0].Outcome != model.OutcomeMissed || len(r.FalsePositives) != 1 || r.Score != 0 {
		t.Errorf("line 12 must miss: %+v", r)
	}
}

func TestLocationOnlyHalfPoint(t *testing.T) {
	r := mustScore(t, defects, []model.Mark{{Line: 10, Type: model.TypeLogic}, {Line: 20, Type: model.TypeErrorHandling}}, model.VerdictReject)
	if r.Score != 0.75 || r.Status != model.StatusAC || r.Defects[0].Outcome != model.OutcomeLocation {
		t.Errorf("result = %+v", r)
	}
}

func TestFalsePositivePenaltyAndClamp(t *testing.T) {
	r := mustScore(t, defects, []model.Mark{{Line: 10, Type: model.TypeOffByOne}, {Line: 50, Type: model.TypeLogic}}, model.VerdictReject)
	if r.Score != 0.25 || r.Status != model.StatusWA || len(r.FalsePositives) != 1 || r.Penalty != 0.5 {
		t.Errorf("result = %+v", r)
	}
	r = mustScore(t, defects, []model.Mark{{Line: 40, Type: model.TypeLogic}, {Line: 50, Type: model.TypeLogic}, {Line: 60, Type: model.TypeLogic}}, model.VerdictReject)
	if r.Score != 0 {
		t.Errorf("score must clamp to 0: %+v", r)
	}
}

func TestVerdictWrongIsWA(t *testing.T) {
	r := mustScore(t, defects, []model.Mark{{Line: 10, Type: model.TypeOffByOne}, {Line: 21, Type: model.TypeErrorHandling}}, model.VerdictApprove)
	if r.Status != model.StatusWA || r.VerdictCorrect || r.Score != 1 {
		t.Errorf("result = %+v", r)
	}
}

func TestMissedDefectIsWA(t *testing.T) {
	r := mustScore(t, defects, []model.Mark{{Line: 10, Type: model.TypeOffByOne}}, model.VerdictReject)
	if r.Status != model.StatusWA || r.Score != 0.5 || r.Defects[1].Outcome != model.OutcomeMissed {
		t.Errorf("result = %+v", r)
	}
}

func TestCleanProblem(t *testing.T) {
	r := mustScore(t, nil, nil, model.VerdictApprove)
	if r.Status != model.StatusAC || r.Score != 1 || r.ExpectedVerdict != model.VerdictApprove {
		t.Errorf("clean approve = %+v", r)
	}
	r = mustScore(t, nil, []model.Mark{{Line: 3, Type: model.TypeLogic}}, model.VerdictReject)
	if r.Status != model.StatusWA || r.Score != 0.5 {
		t.Errorf("clean reject with fp = %+v", r)
	}
}

func TestOptimalMatching(t *testing.T) {
	ds := []model.Defect{
		{ID: "a", Type: model.TypeLogic, Line: 10, EndLine: 10},
		{ID: "b", Type: model.TypeNilCheck, Line: 12, EndLine: 12},
	}
	ms := []model.Mark{{Line: 11, Type: model.TypeNilCheck}, {Line: 9, Type: model.TypeLogic}}
	r := mustScore(t, ds, ms, model.VerdictReject)
	if r.Score != 1 || r.Status != model.StatusAC {
		t.Errorf("optimal matching failed: %+v", r)
	}
	ms = []model.Mark{{Line: 11, Type: model.TypeLogic}, {Line: 11, Type: model.TypeNilCheck}}
	r = mustScore(t, ds, ms, model.VerdictReject)
	if r.Score != 1 || len(r.FalsePositives) != 0 {
		t.Errorf("one line two marks: %+v", r)
	}
	ms = []model.Mark{{Line: 11, Type: model.TypeLogic}}
	r = mustScore(t, ds, ms, model.VerdictReject)
	if r.Score != 0.5 || r.Defects[0].Outcome != model.OutcomeHit || r.Defects[1].Outcome != model.OutcomeMissed {
		t.Errorf("single mark must be used once: %+v", r)
	}
}

func TestGreedyMatchesLargeDefectSets(t *testing.T) {
	var ds []model.Defect
	var ms []model.Mark
	for i := 0; i < exactDPDefects+3; i++ {
		ds = append(ds, model.Defect{ID: "d", Type: model.TypeLogic, Line: i*10 + 1, EndLine: i*10 + 1})
		ms = append(ms, model.Mark{Line: i*10 + 1, Type: model.TypeLogic})
	}
	r := mustScore(t, ds, ms, model.VerdictReject)
	if r.Score != 1 || r.Status != model.StatusAC {
		t.Errorf("greedy result = %+v", r)
	}
}

func TestErrors(t *testing.T) {
	if _, err := Score(nil, nil, "lgtm"); !errors.Is(err, ErrVerdict) {
		t.Errorf("verdict err = %v", err)
	}
	if _, err := Normalize([]model.Mark{{Line: 1, Type: "typo"}}, 10); !errors.Is(err, ErrMarkType) {
		t.Errorf("type err = %v", err)
	}
	if _, err := Normalize([]model.Mark{{Line: 11, Type: model.TypeLogic}}, 10); !errors.Is(err, ErrMarkLine) {
		t.Errorf("line err = %v", err)
	}
	if _, err := Normalize([]model.Mark{{Line: 0, Type: model.TypeLogic}}, 10); !errors.Is(err, ErrMarkLine) {
		t.Errorf("zero line err = %v", err)
	}
	if _, err := Normalize(make([]model.Mark, MaxMarks+1), 10); !errors.Is(err, ErrTooMany) {
		t.Errorf("too many err = %v", err)
	}
	ms, err := Normalize([]model.Mark{{Line: 5, Type: model.TypeLogic}, {Line: 2, Type: model.TypeLogic}, {Line: 5, Type: model.TypeLogic}}, 10)
	if err != nil || len(ms) != 2 || ms[0].Line != 2 {
		t.Errorf("normalize = %v, %v", ms, err)
	}
}
