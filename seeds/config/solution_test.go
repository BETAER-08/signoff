package config

import (
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

const sample = `
# service settings
name = signoff
port=8080

debug = true
  workers =  4
empty =
url = http://x/?a=b
`

func mustParse(t *testing.T, s string) *Config {
	t.Helper()
	c, err := Parse(strings.NewReader(s))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return c
}

func TestParseValues(t *testing.T) {
	c := mustParse(t, sample)
	want := map[string]string{
		"name":    "signoff",
		"port":    "8080",
		"debug":   "true",
		"workers": "4",
		"empty":   "",
		"url":     "http://x/?a=b",
	}
	for k, v := range want {
		got, err := c.Get(k)
		if err != nil || got != v {
			t.Errorf("Get(%q) = %q, %v; want %q", k, got, err, v)
		}
	}
	if got, want := c.Keys(), []string{"name", "port", "debug", "workers", "empty", "url"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Keys = %v, want %v", got, want)
	}
}

func TestParseSkipsOnlyBlankAndComments(t *testing.T) {
	c := mustParse(t, "#a=1\n\n   \n  # b = 2\nc=3\n")
	if got := c.Keys(); !reflect.DeepEqual(got, []string{"c"}) {
		t.Errorf("Keys = %v, want [c]", got)
	}
	if _, err := Parse(strings.NewReader("x\n")); !errors.Is(err, ErrSyntax) {
		t.Errorf("non-comment line without '=' must fail, got %v", err)
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		in   string
		want error
		line string
	}{
		{"a=1\nnovalue\n", ErrSyntax, "line 2"},
		{"a=1\n = 3\n", ErrSyntax, "line 2"},
		{"a=1\nb=2\na=3\n", ErrDuplicate, "line 3"},
	}
	for _, tc := range cases {
		c, err := Parse(strings.NewReader(tc.in))
		if !errors.Is(err, tc.want) || c != nil {
			t.Errorf("Parse(%q) = %v, %v; want %v", tc.in, c, err, tc.want)
			continue
		}
		if !strings.Contains(err.Error(), tc.line) {
			t.Errorf("error %q does not mention %s", err, tc.line)
		}
	}
}

func TestParseNilReader(t *testing.T) {
	c, err := Parse(nil)
	if !errors.Is(err, ErrNilReader) || c != nil {
		t.Fatalf("Parse(nil) = %v, %v", c, err)
	}
}

type failingReader struct{ n int }

var errDisk = errors.New("disk on fire")

func (f *failingReader) Read(p []byte) (int, error) {
	if f.n == 0 {
		f.n++
		return copy(p, "a=1\n"), nil
	}
	return 0, errDisk
}

func TestParseReadError(t *testing.T) {
	c, err := Parse(&failingReader{})
	if !errors.Is(err, errDisk) || c != nil {
		t.Fatalf("Parse(failing) = %v, %v; want wrapped errDisk", c, err)
	}
}

type trackingCloser struct {
	io.Reader
	closed int
}

func (t *trackingCloser) Close() error {
	t.closed++
	return nil
}

func TestLoadClosesFile(t *testing.T) {
	for _, body := range []string{"a=1\n", "broken\n"} {
		tc := &trackingCloser{Reader: strings.NewReader(body)}
		var gotName string
		open := func(name string) (io.ReadCloser, error) {
			gotName = name
			return tc, nil
		}
		_, _ = Load(open, "app.conf")
		if gotName != "app.conf" {
			t.Errorf("opened %q", gotName)
		}
		if tc.closed != 1 {
			t.Errorf("body %q: Close called %d times, want 1", body, tc.closed)
		}
	}
	tc := &trackingCloser{Reader: strings.NewReader("k = v\n")}
	c, err := Load(func(string) (io.ReadCloser, error) { return tc, nil }, "x")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if v, _ := c.Get("k"); v != "v" {
		t.Errorf("Get(k) = %q", v)
	}
}

func TestLoadOpenError(t *testing.T) {
	errOpen := errors.New("permission denied")
	c, err := Load(func(string) (io.ReadCloser, error) { return nil, errOpen }, "secret.conf")
	if !errors.Is(err, errOpen) || c != nil {
		t.Fatalf("Load = %v, %v; want wrapped errOpen", c, err)
	}
	if !strings.Contains(err.Error(), "secret.conf") {
		t.Errorf("error %q should name the file", err)
	}
}

func TestLoadNilOpener(t *testing.T) {
	c, err := Load(nil, "x")
	if !errors.Is(err, ErrNilReader) || c != nil {
		t.Fatalf("Load(nil) = %v, %v", c, err)
	}
}

func TestGetMissingAndNilConfig(t *testing.T) {
	c := mustParse(t, "a=1\n")
	if _, err := c.Get("b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(b) err = %v", err)
	}
	var nilCfg *Config
	if _, err := nilCfg.Get("a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("nil Get err = %v", err)
	}
	if k := nilCfg.Keys(); k != nil {
		t.Errorf("nil Keys = %v", k)
	}
}

func TestInt(t *testing.T) {
	c := mustParse(t, "port=8080\nneg=-3\nbad=12x\n")
	if n, err := c.Int("port"); err != nil || n != 8080 {
		t.Errorf("Int(port) = %d, %v", n, err)
	}
	if n, err := c.Int("neg"); err != nil || n != -3 {
		t.Errorf("Int(neg) = %d, %v", n, err)
	}
	if _, err := c.Int("bad"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("Int(bad) err = %v; want conversion error", err)
	}
	if _, err := c.Int("missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Int(missing) err = %v; want ErrNotFound", err)
	}
}

func TestBool(t *testing.T) {
	c := mustParse(t, "on=true\noff=0\nmaybe=perhaps\n")
	if b, err := c.Bool("on"); err != nil || !b {
		t.Errorf("Bool(on) = %v, %v", b, err)
	}
	if b, err := c.Bool("off"); err != nil || b {
		t.Errorf("Bool(off) = %v, %v", b, err)
	}
	if _, err := c.Bool("maybe"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("Bool(maybe) err = %v; want conversion error", err)
	}
	if _, err := c.Bool("missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Bool(missing) err = %v; want ErrNotFound", err)
	}
}

func TestIntRangeBoundaries(t *testing.T) {
	c := mustParse(t, "lo=1\nhi=10\nmid=5\nunder=0\nover=11\n")
	for _, k := range []string{"lo", "hi", "mid"} {
		if _, err := c.IntRange(k, 1, 10); err != nil {
			t.Errorf("IntRange(%s) err = %v", k, err)
		}
	}
	for _, k := range []string{"under", "over"} {
		if _, err := c.IntRange(k, 1, 10); !errors.Is(err, ErrRange) {
			t.Errorf("IntRange(%s) err = %v; want ErrRange", k, err)
		}
	}
	if _, err := c.IntRange("missing", 1, 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("IntRange(missing) err = %v", err)
	}
}

func TestKeysIsCopy(t *testing.T) {
	c := mustParse(t, "a=1\nb=2\n")
	k := c.Keys()
	k[0] = "zzz"
	if got := c.Keys(); got[0] != "a" {
		t.Errorf("Keys leaked internal slice: %v", got)
	}
}
