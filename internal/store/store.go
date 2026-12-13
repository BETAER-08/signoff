package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/BETAER-08/signoff/internal/model"
)

type Store interface {
	Append(s model.Submission) error
	List() ([]model.Submission, error)
	ByProblem(problemID string) ([]model.Submission, error)
	Close() error
}

type JSONL struct {
	mu   sync.Mutex
	path string
	f    *os.File
}

func OpenJSONL(path string) (*JSONL, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("store: mkdir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	return &JSONL{path: path, f: f}, nil
}

func (s *JSONL) Append(sub model.Submission) error {
	data, err := json.Marshal(sub)
	if err != nil {
		return fmt.Errorf("store: marshal: %w", err)
	}
	data = append(data, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return errors.New("store: closed")
	}
	if _, err := s.f.Write(data); err != nil {
		return fmt.Errorf("store: write: %w", err)
	}
	if err := s.f.Sync(); err != nil {
		return fmt.Errorf("store: sync: %w", err)
	}
	return nil
}

func (s *JSONL) List() ([]model.Submission, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return readAll(s.path)
}

func (s *JSONL) ByProblem(problemID string) ([]model.Submission, error) {
	all, err := s.List()
	if err != nil {
		return nil, err
	}
	var out []model.Submission
	for _, sub := range all {
		if sub.ProblemID == problemID {
			out = append(out, sub)
		}
	}
	return out, nil
}

func (s *JSONL) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return nil
	}
	err := s.f.Close()
	s.f = nil
	return err
}

func readAll(path string) ([]model.Submission, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	defer f.Close()
	var out []model.Submission
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var sub model.Submission
		if err := json.Unmarshal(line, &sub); err != nil {
			continue
		}
		out = append(out, sub)
	}
	if err := sc.Err(); err != nil {
		return out, fmt.Errorf("store: scan: %w", err)
	}
	return out, nil
}

type Memory struct {
	mu   sync.Mutex
	subs []model.Submission
}

func NewMemory() *Memory {
	return &Memory{}
}

func (m *Memory) Append(s model.Submission) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.subs = append(m.subs, s)
	return nil
}

func (m *Memory) List() ([]model.Submission, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]model.Submission(nil), m.subs...), nil
}

func (m *Memory) ByProblem(problemID string) ([]model.Submission, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []model.Submission
	for _, s := range m.subs {
		if s.ProblemID == problemID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *Memory) Close() error {
	return nil
}
