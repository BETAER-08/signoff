package problems

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BETAER-08/signoff/internal/model"
)

type Repo struct {
	list []model.Problem
	byID map[string]int
}

func New(ps []model.Problem) (*Repo, error) {
	r := &Repo{byID: map[string]int{}}
	sorted := append([]model.Problem(nil), ps...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	for i, p := range sorted {
		if p.ID == "" {
			return nil, fmt.Errorf("problems: empty id")
		}
		if _, dup := r.byID[p.ID]; dup {
			return nil, fmt.Errorf("problems: duplicate id %q", p.ID)
		}
		r.byID[p.ID] = i
	}
	r.list = sorted
	return r, nil
}

func Load(dir string) (*Repo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("problems: read %s: %w", dir, err)
	}
	var ps []model.Problem
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || filepath.Ext(name) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("problems: read %s: %w", name, err)
		}
		var p model.Problem
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, fmt.Errorf("problems: parse %s: %w", name, err)
		}
		if p.ID == "" || p.Code == "" {
			continue
		}
		ps = append(ps, p)
	}
	return New(ps)
}

func (r *Repo) All() []model.Problem {
	return append([]model.Problem(nil), r.list...)
}

func (r *Repo) Get(id string) (model.Problem, bool) {
	i, ok := r.byID[id]
	if !ok {
		return model.Problem{}, false
	}
	return r.list[i], true
}

func (r *Repo) Len() int {
	return len(r.list)
}

func LineCount(code string) int {
	if code == "" {
		return 0
	}
	n := strings.Count(code, "\n")
	if !strings.HasSuffix(code, "\n") {
		n++
	}
	return n
}
