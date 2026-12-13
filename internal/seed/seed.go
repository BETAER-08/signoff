package seed

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BETAER-08/signoff/internal/compose"
	"github.com/BETAER-08/signoff/internal/validate"
)

const (
	TaskFile     = "task.md"
	SolutionFile = "solution.go"
	TestFile     = "solution_test.go"
)

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

func ValidName(name string) bool {
	return namePattern.MatchString(name)
}

func SplitTask(md string) (string, string) {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	lines := strings.SplitN(strings.TrimLeft(md, "\n"), "\n", 2)
	first := strings.TrimSpace(lines[0])
	if strings.HasPrefix(first, "# ") {
		body := ""
		if len(lines) > 1 {
			body = strings.TrimSpace(lines[1])
		}
		return strings.TrimSpace(strings.TrimPrefix(first, "# ")), body
	}
	return first, strings.TrimSpace(md)
}

func LoadOne(dir string) (compose.Seed, error) {
	name := filepath.Base(dir)
	if !ValidName(name) {
		return compose.Seed{}, fmt.Errorf("seed: invalid name %q", name)
	}
	task, err := os.ReadFile(filepath.Join(dir, TaskFile))
	if err != nil {
		return compose.Seed{}, fmt.Errorf("seed %s: %w", name, err)
	}
	sol, err := os.ReadFile(filepath.Join(dir, SolutionFile))
	if err != nil {
		return compose.Seed{}, fmt.Errorf("seed %s: %w", name, err)
	}
	test, err := os.ReadFile(filepath.Join(dir, TestFile))
	if err != nil {
		return compose.Seed{}, fmt.Errorf("seed %s: %w", name, err)
	}
	title, statement := SplitTask(string(task))
	if title == "" {
		title = name
	}
	return compose.Seed{
		Name:      name,
		Title:     title,
		Statement: statement,
		Files: validate.Files{
			SolutionName: SolutionFile,
			Solution:     sol,
			TestName:     TestFile,
			Test:         test,
		},
	}, nil
}

func LoadAll(root string) ([]compose.Seed, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("seed: read %s: %w", root, err)
	}
	var seeds []compose.Seed
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		s, err := LoadOne(filepath.Join(root, e.Name()))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		seeds = append(seeds, s)
	}
	sort.Slice(seeds, func(i, j int) bool { return seeds[i].Name < seeds[j].Name })
	if len(seeds) == 0 {
		return nil, fmt.Errorf("seed: no seeds in %s", root)
	}
	return seeds, nil
}
