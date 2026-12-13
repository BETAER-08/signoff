package safepath

import (
	"errors"
	"strings"
	"testing"
)

func TestJoinClampsTraversal(t *testing.T) {
	cases := []struct {
		base, in, want string
	}{
		{"/srv/data", "report.txt", "/srv/data/report.txt"},
		{"/srv/data", "a/b/../c.txt", "/srv/data/a/c.txt"},
		{"/srv/data", "../../etc/passwd", "/srv/data/etc/passwd"},
		{"/srv/data", "/etc/passwd", "/srv/data/etc/passwd"},
		{"/srv/data", "a/../../../../x", "/srv/data/x"},
		{"/srv/data", "..", "/srv/data"},
		{"/srv/data", "", "/srv/data"},
		{"/srv/data", ".", "/srv/data"},
		{"/srv/data", "a//b///c", "/srv/data/a/b/c"},
		{"/srv/data/", "x", "/srv/data/x"},
		{"/srv/./data", "x", "/srv/data/x"},
		{"/srv/data/../data", "y", "/srv/data/y"},
		{"/", "../etc", "/etc"},
	}
	for _, tc := range cases {
		got, err := Join(tc.base, tc.in)
		if err != nil || got != tc.want {
			t.Errorf("Join(%q, %q) = %q, %v; want %q", tc.base, tc.in, got, err, tc.want)
		}
	}
}

func TestJoinNeverEscapes(t *testing.T) {
	inputs := []string{"../", "../../", "..\\..", "./../..", "a/../../b", "/../../../", "....//x", "%2e%2e/x"}
	for _, in := range inputs {
		got, err := Join("/srv/data", in)
		if err != nil {
			t.Errorf("Join(%q) err = %v", in, err)
			continue
		}
		if got != "/srv/data" && !strings.HasPrefix(got, "/srv/data/") {
			t.Errorf("Join(%q) = %q escapes base", in, got)
		}
	}
}

func TestJoinInvalid(t *testing.T) {
	if _, err := Join("", "x"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("empty base err = %v", err)
	}
	if _, err := Join("/srv", "a\x00b"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("NUL err = %v", err)
	}
	if _, err := Join("/srv", "plain"); err != nil {
		t.Errorf("plain err = %v", err)
	}
}

func TestFormatSize(t *testing.T) {
	cases := map[int64]string{
		0:                  "0 B",
		1:                  "1 B",
		1023:               "1023 B",
		1024:               "1.0 KiB",
		1536:               "1.5 KiB",
		1024*1024 - 1:      "1024.0 KiB",
		1024 * 1024:        "1.0 MiB",
		5 * 1024 * 1024:    "5.0 MiB",
		1024 * 1024 * 1024: "1.0 GiB",
	}
	for n, want := range cases {
		if got := FormatSize(n); got != want {
			t.Errorf("FormatSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestRenderListingEscapesTitle(t *testing.T) {
	out := RenderListing(`<script>alert(1)</script> & "q"`, nil)
	if strings.Contains(out, "<script>") {
		t.Fatalf("title not escaped: %s", out)
	}
	if !strings.Contains(out, "<h1>&lt;script&gt;alert(1)&lt;/script&gt; &amp; &#34;q&#34;</h1>") {
		t.Errorf("unexpected title rendering: %s", out)
	}
	if !strings.Contains(out, "<li>(empty)</li>") {
		t.Errorf("empty marker missing: %s", out)
	}
}

func TestRenderListingEscapesNames(t *testing.T) {
	out := RenderListing("files", []Entry{
		{Name: `"><img src=x onerror=alert(1)>`, Size: 10},
		{Name: "a&b <c>", Dir: true},
	})
	if strings.Contains(out, "<img") || strings.Contains(out, `"><`) {
		t.Fatalf("name injection: %s", out)
	}
	if strings.Contains(out, "(empty)") {
		t.Errorf("non-empty listing shows empty marker")
	}
	wantHref := `href="/files?path=%22%3E%3Cimg+src%3Dx+onerror%3Dalert%281%29%3E"`
	if !strings.Contains(out, wantHref) {
		t.Errorf("href not query-escaped, want %s in %s", wantHref, out)
	}
	if !strings.Contains(out, `>a&amp;b &lt;c&gt;/</a>`) {
		t.Errorf("dir label wrong: %s", out)
	}
	if !strings.Contains(out, `href="/files?path=a%26b+%3Cc%3E"`) {
		t.Errorf("dir href wrong: %s", out)
	}
}

func TestRenderListingFormat(t *testing.T) {
	out := RenderListing("docs", []Entry{
		{Name: "big.bin", Size: 2048},
		{Name: "sub", Dir: true},
	})
	want := "<h1>docs</h1>\n<ul>\n" +
		`<li><a href="/files?path=big.bin">big.bin</a> <span>2.0 KiB</span></li>` + "\n" +
		`<li><a href="/files?path=sub">sub/</a></li>` + "\n" +
		"</ul>\n"
	if out != want {
		t.Errorf("RenderListing =\n%s\nwant\n%s", out, want)
	}
}
