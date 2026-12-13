package config

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

var (
	ErrNilReader = errors.New("config: nil reader")
	ErrSyntax    = errors.New("config: syntax error")
	ErrDuplicate = errors.New("config: duplicate key")
	ErrNotFound  = errors.New("config: key not found")
	ErrRange     = errors.New("config: value out of range")
)

type Opener func(name string) (io.ReadCloser, error)

type Config struct {
	values map[string]string
	order  []string
}

func Parse(r io.Reader) (*Config, error) {
	if r == nil {
		return nil, ErrNilReader
	}
	cfg := &Config{values: map[string]string{}}
	sc := bufio.NewScanner(r)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("%w: line %d: missing '='", ErrSyntax, lineNo)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return nil, fmt.Errorf("%w: line %d: empty key", ErrSyntax, lineNo)
		}
		if _, dup := cfg.values[key]; dup {
			return nil, fmt.Errorf("%w: %q at line %d", ErrDuplicate, key, lineNo)
		}
		cfg.values[key] = strings.TrimSpace(value)
		cfg.order = append(cfg.order, key)
	}
	err := sc.Err()
	if err != nil {
		return nil, fmt.Errorf("config: read: %w", err)
	}
	return cfg, nil
}

func Load(open Opener, name string) (*Config, error) {
	if open == nil {
		return nil, ErrNilReader
	}
	rc, err := open(name)
	if err != nil {
		return nil, fmt.Errorf("config: open %s: %w", name, err)
	}
	defer rc.Close()
	return Parse(rc)
}

func (c *Config) Get(key string) (string, error) {
	if c == nil {
		return "", ErrNotFound
	}
	v, ok := c.values[key]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrNotFound, key)
	}
	return v, nil
}

func (c *Config) Int(key string) (int, error) {
	v, err := c.Get(key)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("config: %q is not an integer: %w", key, err)
	}
	return n, nil
}

func (c *Config) Bool(key string) (bool, error) {
	v, err := c.Get(key)
	if err != nil {
		return false, err
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("config: %q is not a boolean: %w", key, err)
	}
	return b, nil
}

func (c *Config) IntRange(key string, min, max int) (int, error) {
	n, err := c.Int(key)
	if err != nil {
		return 0, err
	}
	if n < min || n > max {
		return 0, fmt.Errorf("%w: %q=%d not in [%d,%d]", ErrRange, key, n, min, max)
	}
	return n, nil
}

func (c *Config) Keys() []string {
	if c == nil {
		return nil
	}
	return append([]string(nil), c.order...)
}
