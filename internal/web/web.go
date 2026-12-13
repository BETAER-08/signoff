package web

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"time"

	"github.com/BETAER-08/signoff/internal/model"
	"github.com/BETAER-08/signoff/internal/problems"
	"github.com/BETAER-08/signoff/internal/score"
	"github.com/BETAER-08/signoff/internal/stats"
	"github.com/BETAER-08/signoff/internal/store"
)

//go:embed static
var staticFiles embed.FS

const maxBody = 64 << 10

const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"

type Server struct {
	repo   *problems.Repo
	store  store.Store
	now    func() time.Time
	newID  func() string
	logger *log.Logger
}

func New(repo *problems.Repo, st store.Store, logger *log.Logger) *Server {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &Server{
		repo:   repo,
		store:  st,
		now:    func() time.Time { return time.Now().UTC() },
		newID:  randomID,
		logger: logger,
	}
}

func randomID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(b[:])
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/types", s.handleTypes)
	mux.HandleFunc("GET /api/problems", s.handleList)
	mux.HandleFunc("GET /api/problems/{id}", s.handleGet)
	mux.HandleFunc("POST /api/problems/{id}/submit", s.handleSubmit)
	mux.HandleFunc("GET /api/stats", s.handleStats)
	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServerFS(sub))
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

type apiError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}

type listItem struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Difficulty string  `json:"difficulty"`
	SourceSeed string  `json:"source_seed"`
	Lines      int     `json:"lines"`
	Attempts   int     `json:"attempts"`
	Solved     bool    `json:"solved"`
	BestScore  float64 `json:"best_score"`
}

func (s *Server) problemIDs() []string {
	all := s.repo.All()
	ids := make([]string, len(all))
	for i, p := range all {
		ids[i] = p.ID
	}
	return ids
}

func (s *Server) summary() (stats.Summary, error) {
	subs, err := s.store.List()
	if err != nil {
		return stats.Summary{}, err
	}
	return stats.Compute(subs, s.problemIDs()), nil
}

func (s *Server) handleTypes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"types": model.DefectTypes})
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	sum, err := s.summary()
	if err != nil {
		s.logger.Printf("list: %v", err)
		writeErr(w, http.StatusInternalServerError, "storage error")
		return
	}
	items := []listItem{}
	for _, p := range s.repo.All() {
		ps := sum.Problems[p.ID]
		items = append(items, listItem{
			ID:         p.ID,
			Title:      p.Title,
			Difficulty: p.Difficulty,
			SourceSeed: p.SourceSeed,
			Lines:      problems.LineCount(p.Code),
			Attempts:   ps.Attempts,
			Solved:     ps.Solved,
			BestScore:  ps.BestScore,
		})
	}
	writeJSON(w, http.StatusOK, items)
}

type problemView struct {
	model.PublicProblem
	Lines    int  `json:"lines"`
	Attempts int  `json:"attempts"`
	Solved   bool `json:"solved"`
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	p, ok := s.repo.Get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "problem not found")
		return
	}
	subs, err := s.store.ByProblem(p.ID)
	if err != nil {
		s.logger.Printf("get: %v", err)
		writeErr(w, http.StatusInternalServerError, "storage error")
		return
	}
	v := problemView{PublicProblem: p.Public(), Lines: problems.LineCount(p.Code), Attempts: len(subs)}
	for _, sub := range subs {
		if sub.Result.Status == model.StatusAC {
			v.Solved = true
		}
	}
	writeJSON(w, http.StatusOK, v)
}

type submitRequest struct {
	Marks   []model.Mark `json:"marks"`
	Verdict string       `json:"verdict"`
}

type submitResponse struct {
	SubmissionID string         `json:"submission_id"`
	Result       model.Result   `json:"result"`
	Defects      []model.Defect `json:"defects"`
	HiddenTests  string         `json:"hidden_tests"`
}

func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return u.Host == r.Host
}

func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "cross-origin request rejected")
		return
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		writeErr(w, http.StatusUnsupportedMediaType, "content-type must be application/json")
		return
	}
	p, ok := s.repo.Get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "problem not found")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req submitRequest
	if err := dec.Decode(&req); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if dec.More() {
		writeErr(w, http.StatusBadRequest, "trailing data")
		return
	}
	marks, err := score.Normalize(req.Marks, problems.LineCount(p.Code))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := score.Score(p.Defects, marks, req.Verdict)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	sub := model.Submission{
		ID:          s.newID(),
		ProblemID:   p.ID,
		Marks:       marks,
		Verdict:     req.Verdict,
		SubmittedAt: s.now(),
		Result:      res,
	}
	if err := s.store.Append(sub); err != nil {
		s.logger.Printf("submit: %v", err)
		writeErr(w, http.StatusInternalServerError, "storage error")
		return
	}
	defects := p.Defects
	if defects == nil {
		defects = []model.Defect{}
	}
	writeJSON(w, http.StatusOK, submitResponse{
		SubmissionID: sub.ID,
		Result:       res,
		Defects:      defects,
		HiddenTests:  p.HiddenTests,
	})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	sum, err := s.summary()
	if err != nil {
		s.logger.Printf("stats: %v", err)
		writeErr(w, http.StatusInternalServerError, "storage error")
		return
	}
	writeJSON(w, http.StatusOK, sum)
}
