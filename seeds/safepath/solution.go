package safepath

import (
	"errors"
	"fmt"
	"html"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
)

var (
	ErrInvalidPath = errors.New("safepath: invalid path")
	ErrUnsafePath  = errors.New("safepath: path escapes base directory")
)

type Entry struct {
	Name string
	Size int64
	Dir  bool
}

func Join(base, userPath string) (string, error) {
	if base == "" || strings.ContainsRune(userPath, 0) {
		return "", ErrInvalidPath
	}
	cleanBase := filepath.Clean(base)
	rel := filepath.Clean("/" + userPath)
	full := filepath.Join(cleanBase, rel)
	prefix := cleanBase
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	if full != cleanBase && !strings.HasPrefix(full, prefix) {
		return "", ErrUnsafePath
	}
	return full, nil
}

func FormatSize(n int64) string {
	const unit = 1024
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func RenderListing(title string, entries []Entry) string {
	var b strings.Builder
	b.WriteString("<h1>")
	b.WriteString(html.EscapeString(title))
	b.WriteString("</h1>\n<ul>\n")
	if len(entries) == 0 {
		b.WriteString("<li>(empty)</li>\n")
	}
	for _, e := range entries {
		href := "/files?path=" + url.QueryEscape(e.Name)
		label := html.EscapeString(e.Name)
		if e.Dir {
			label += "/"
		}
		b.WriteString(`<li><a href="` + href + `">` + label + "</a>")
		if !e.Dir {
			b.WriteString(" <span>" + FormatSize(e.Size) + "</span>")
		}
		b.WriteString("</li>\n")
	}
	b.WriteString("</ul>\n")
	return b.String()
}
