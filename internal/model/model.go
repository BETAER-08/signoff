package model

import "time"

const (
	TypeOffByOne      = "off-by-one"
	TypeLogic         = "logic"
	TypeErrorHandling = "error-handling"
	TypeNilCheck      = "nil-check"
	TypeConcurrency   = "concurrency"
	TypeSecurity      = "security"
	TypeResource      = "resource"
)

const (
	VerdictApprove = "approve"
	VerdictReject  = "reject"
)

const (
	StatusAC = "AC"
	StatusWA = "WA"
)

const (
	OutcomeHit      = "hit"
	OutcomeLocation = "location"
	OutcomeMissed   = "missed"
)

var DefectTypes = []string{
	TypeOffByOne,
	TypeLogic,
	TypeErrorHandling,
	TypeNilCheck,
	TypeConcurrency,
	TypeSecurity,
	TypeResource,
}

func ValidDefectType(t string) bool {
	for _, v := range DefectTypes {
		if v == t {
			return true
		}
	}
	return false
}

type Defect struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Line        int      `json:"line"`
	EndLine     int      `json:"end_line"`
	Original    string   `json:"original"`
	Mutated     string   `json:"mutated"`
	Description string   `json:"description"`
	KilledBy    []string `json:"killed_by"`
}

type Problem struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Statement   string    `json:"statement"`
	Code        string    `json:"code"`
	Difficulty  string    `json:"difficulty"`
	SourceSeed  string    `json:"source_seed"`
	CreatedAt   time.Time `json:"created_at"`
	Defects     []Defect  `json:"defects"`
	HiddenTests string    `json:"hidden_tests"`
}

type PublicProblem struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Statement  string `json:"statement"`
	Code       string `json:"code"`
	Difficulty string `json:"difficulty"`
	SourceSeed string `json:"source_seed"`
}

func (p Problem) Public() PublicProblem {
	return PublicProblem{
		ID:         p.ID,
		Title:      p.Title,
		Statement:  p.Statement,
		Code:       p.Code,
		Difficulty: p.Difficulty,
		SourceSeed: p.SourceSeed,
	}
}

type Mark struct {
	Line int    `json:"line"`
	Type string `json:"type"`
}

type DefectOutcome struct {
	DefectID string `json:"defect_id"`
	Type     string `json:"type"`
	Line     int    `json:"line"`
	EndLine  int    `json:"end_line"`
	Outcome  string `json:"outcome"`
	MarkLine int    `json:"mark_line,omitempty"`
	MarkType string `json:"mark_type,omitempty"`
}

type Result struct {
	Status          string          `json:"status"`
	Score           float64         `json:"score"`
	Verdict         string          `json:"verdict"`
	ExpectedVerdict string          `json:"expected_verdict"`
	VerdictCorrect  bool            `json:"verdict_correct"`
	HitPoints       float64         `json:"hit_points"`
	Penalty         float64         `json:"penalty"`
	Defects         []DefectOutcome `json:"defects"`
	FalsePositives  []Mark          `json:"false_positives"`
	MarkCount       int             `json:"mark_count"`
}

type Submission struct {
	ID          string    `json:"id"`
	ProblemID   string    `json:"problem_id"`
	Marks       []Mark    `json:"marks"`
	Verdict     string    `json:"verdict"`
	SubmittedAt time.Time `json:"submitted_at"`
	Result      Result    `json:"result"`
}
