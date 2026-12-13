package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/BETAER-08/signoff/internal/model"
)

func sub(id, problem string) model.Submission {
	return model.Submission{
		ID:          id,
		ProblemID:   problem,
		Marks:       []model.Mark{{Line: 3, Type: model.TypeLogic}},
		Verdict:     model.VerdictReject,
		SubmittedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Result:      model.Result{Status: model.StatusAC, Score: 1},
	}
}

func testStore(t *testing.T, s Store) {
	t.Helper()
	if all, err := s.List(); err != nil || len(all) != 0 {
		t.Fatalf("empty List = %v, %v", all, err)
	}
	for i := 0; i < 3; i++ {
		if err := s.Append(sub(fmt.Sprint(i), []string{"a", "b", "a"}[i])); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.List()
	if err != nil || len(all) != 3 || all[2].ID != "2" || all[0].Marks[0].Line != 3 {
		t.Fatalf("List = %+v, %v", all, err)
	}
	a, err := s.ByProblem("a")
	if err != nil || len(a) != 2 {
		t.Fatalf("ByProblem = %v, %v", a, err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := s.Append(sub(fmt.Sprintf("c%d", i), "c")); err != nil {
				t.Error(err)
			}
			if _, err := s.List(); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	c, _ := s.ByProblem("c")
	if len(c) != 20 {
		t.Errorf("concurrent appends = %d", len(c))
	}
}

func TestJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "submissions.jsonl")
	s, err := OpenJSONL(path)
	if err != nil {
		t.Fatal(err)
	}
	testStore(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(sub("x", "a")); err == nil {
		t.Errorf("append after close succeeded")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("{broken\n\n")
	f.Close()
	s2, err := OpenJSONL(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	all, err := s2.List()
	if err != nil || len(all) != 23 {
		t.Errorf("reopen List = %d, %v", len(all), err)
	}
	if err := s2.Append(sub("y", "a")); err != nil {
		t.Fatal(err)
	}
	a, _ := s2.ByProblem("a")
	if len(a) != 3 {
		t.Errorf("append-only reopen = %d", len(a))
	}
}

func TestMemory(t *testing.T) {
	m := NewMemory()
	testStore(t, m)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}
