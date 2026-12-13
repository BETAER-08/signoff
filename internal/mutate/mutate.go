package mutate

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/BETAER-08/signoff/internal/model"
)

type Edit struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
}

type Candidate struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Operator    string `json:"operator"`
	Edits       []Edit `json:"edits"`
	Line        int    `json:"line"`
	EndLine     int    `json:"end_line"`
	Original    string `json:"original"`
	Mutated     string `json:"mutated"`
	Description string `json:"description"`
}

type Span struct {
	Line    int
	EndLine int
}

var ErrOverlap = errors.New("mutate: overlapping edits")

var sanitizers = map[string]bool{
	"html.EscapeString":         true,
	"filepath.Clean":            true,
	"path.Clean":                true,
	"url.QueryEscape":           true,
	"url.PathEscape":            true,
	"template.HTMLEscapeString": true,
	"template.JSEscapeString":   true,
}

var swapOps = map[token.Token]token.Token{
	token.LSS:  token.LEQ,
	token.LEQ:  token.LSS,
	token.GTR:  token.GEQ,
	token.GEQ:  token.GTR,
	token.LAND: token.LOR,
	token.LOR:  token.LAND,
	token.EQL:  token.NEQ,
	token.NEQ:  token.EQL,
}

type generator struct {
	src     []byte
	fset    *token.FileSet
	file    *ast.File
	tf      *token.File
	imports map[string]*importInfo
	out     []Candidate
}

type importInfo struct {
	spec  *ast.ImportSpec
	decl  *ast.GenDecl
	name  string
	count int
}

func Generate(src []byte) ([]Candidate, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "solution.go", src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("mutate: parse: %w", err)
	}
	g := &generator{
		src:     src,
		fset:    fset,
		file:    f,
		tf:      fset.File(f.Pos()),
		imports: map[string]*importInfo{},
	}
	g.collectImports()
	for _, decl := range f.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		g.walkFunc(fd)
	}
	sort.SliceStable(g.out, func(i, j int) bool {
		a, b := g.out[i], g.out[j]
		if a.Edits[0].Start != b.Edits[0].Start {
			return a.Edits[0].Start < b.Edits[0].Start
		}
		if a.Operator != b.Operator {
			return a.Operator < b.Operator
		}
		return a.Edits[0].End < b.Edits[0].End
	})
	for i := range g.out {
		g.out[i].ID = fmt.Sprintf("m%03d", i+1)
	}
	return g.out, nil
}

func (g *generator) off(p token.Pos) int {
	return g.tf.Offset(p)
}

func (g *generator) text(n ast.Node) string {
	return string(g.src[g.off(n.Pos()):g.off(n.End())])
}

func (g *generator) collectImports() {
	for _, decl := range g.file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.IMPORT {
			continue
		}
		for _, s := range gd.Specs {
			spec := s.(*ast.ImportSpec)
			p, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				continue
			}
			name := path.Base(p)
			if spec.Name != nil {
				name = spec.Name.Name
			}
			g.imports[name] = &importInfo{spec: spec, decl: gd, name: name}
		}
	}
	ast.Inspect(g.file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok {
			if info, ok := g.imports[id.Name]; ok {
				info.count++
			}
		}
		return true
	})
}

func (g *generator) walkFunc(fd *ast.FuncDecl) {
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BinaryExpr:
			g.binary(x)
		case *ast.IfStmt:
			g.ifStmt(fd, x)
		case *ast.ExprStmt:
			g.exprStmt(x)
		case *ast.DeferStmt:
			g.deferStmt(x)
		case *ast.CallExpr:
			g.call(x)
		}
		return true
	})
}

func (g *generator) binary(be *ast.BinaryExpr) {
	if repl, ok := swapOps[be.Op]; ok {
		typ := model.TypeLogic
		switch be.Op {
		case token.LSS, token.LEQ, token.GTR, token.GEQ:
			typ = model.TypeOffByOne
		}
		start := g.off(be.OpPos)
		g.add(typ, "swap"+be.Op.String(), []Edit{{Start: start, End: start + len(be.Op.String()), Text: repl.String()}},
			fmt.Sprintf("연산자 `%s` 를 `%s` 로 변경", be.Op, repl))
	}
	if be.Op == token.SUB {
		call, ok := be.X.(*ast.CallExpr)
		lit, okLit := be.Y.(*ast.BasicLit)
		if ok && okLit && lit.Kind == token.INT && lit.Value == "1" {
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "len" && len(call.Args) == 1 {
				g.add(model.TypeOffByOne, "len-minus-one", []Edit{{Start: g.off(call.End()), End: g.off(be.End()), Text: ""}},
					fmt.Sprintf("`%s` 를 `%s` 로 변경", g.text(be), g.text(call)))
			}
		}
	}
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func (g *generator) ifStmt(fd *ast.FuncDecl, is *ast.IfStmt) {
	if is.Init != nil || is.Else != nil {
		return
	}
	be, ok := is.Cond.(*ast.BinaryExpr)
	if !ok || !isIdent(be.Y, "nil") {
		return
	}
	start, end, ok := g.lineRange(is.Pos(), is.End())
	if !ok {
		return
	}
	switch {
	case be.Op == token.NEQ && isIdent(be.X, "err"):
		text := ""
		if !g.errUsedOutside(fd, is) {
			text = g.indent(start) + "_ = err\n"
		}
		g.add(model.TypeErrorHandling, "remove-err-check", []Edit{{Start: start, End: end, Text: text}},
			"`if err != nil { ... }` 에러 처리 블록 제거")
	case be.Op == token.EQL && !isIdent(be.X, "err"):
		g.add(model.TypeNilCheck, "remove-nil-guard", []Edit{{Start: start, End: end, Text: ""}},
			fmt.Sprintf("`if %s == nil { ... }` nil 가드 제거", g.text(be.X)))
	}
}

func (g *generator) errUsedOutside(fd *ast.FuncDecl, is *ast.IfStmt) bool {
	lhs := map[*ast.Ident]bool{}
	ast.Inspect(fd, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, e := range x.Lhs {
				if id, ok := e.(*ast.Ident); ok {
					lhs[id] = true
				}
			}
		case *ast.ValueSpec:
			for _, id := range x.Names {
				lhs[id] = true
			}
		}
		return true
	})
	used := false
	ast.Inspect(fd, func(n ast.Node) bool {
		if n == ast.Node(is) {
			return false
		}
		id, ok := n.(*ast.Ident)
		if ok && id.Name == "err" && !lhs[id] {
			used = true
		}
		return !used
	})
	if fd.Type.Results != nil {
		for _, f := range fd.Type.Results.List {
			for _, n := range f.Names {
				if n.Name == "err" {
					return true
				}
			}
		}
	}
	return used
}

func selectorCall(e ast.Expr) (*ast.SelectorExpr, bool) {
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return nil, false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return sel, ok
}

func (g *generator) exprStmt(es *ast.ExprStmt) {
	sel, ok := selectorCall(es.X)
	if !ok {
		return
	}
	if sel.Sel.Name != "Lock" && sel.Sel.Name != "RLock" {
		return
	}
	start, end, ok := g.lineRange(es.Pos(), es.End())
	if !ok {
		return
	}
	g.add(model.TypeConcurrency, "remove-lock", []Edit{{Start: start, End: end, Text: ""}},
		fmt.Sprintf("`%s` 호출 제거", g.text(es.X)))
}

func (g *generator) deferStmt(ds *ast.DeferStmt) {
	sel, ok := selectorCall(ds.Call)
	if !ok {
		return
	}
	var typ, op string
	switch sel.Sel.Name {
	case "Unlock", "RUnlock":
		typ, op = model.TypeConcurrency, "remove-defer-unlock"
	case "Close":
		typ, op = model.TypeResource, "remove-defer-close"
	default:
		return
	}
	start, end, ok := g.lineRange(ds.Pos(), ds.End())
	if !ok {
		return
	}
	g.add(typ, op, []Edit{{Start: start, End: end, Text: ""}},
		fmt.Sprintf("`defer %s` 제거", g.text(ds.Call)))
}

func (g *generator) call(ce *ast.CallExpr) {
	sel, ok := ce.Fun.(*ast.SelectorExpr)
	if !ok || len(ce.Args) != 1 || ce.Ellipsis.IsValid() {
		return
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return
	}
	info, ok := g.imports[pkg.Name]
	if !ok {
		return
	}
	key := pkg.Name + "." + sel.Sel.Name
	if !sanitizers[key] {
		return
	}
	arg := g.text(ce.Args[0])
	edits := []Edit{{Start: g.off(ce.Pos()), End: g.off(ce.End()), Text: arg}}
	if info.count == 1 {
		imp, ok := g.importRemoval(info)
		if !ok {
			return
		}
		edits = append(edits, imp)
	}
	g.add(model.TypeSecurity, "remove-sanitizer", edits,
		fmt.Sprintf("sanitizer `%s` 를 인자 `%s` 로 대체", g.text(ce), arg))
}

func (g *generator) importRemoval(info *importInfo) (Edit, bool) {
	if info.decl.Lparen.IsValid() && len(info.decl.Specs) > 1 {
		start, end, ok := g.lineRange(info.spec.Pos(), info.spec.End())
		return Edit{Start: start, End: end}, ok
	}
	start, end, ok := g.lineRange(info.decl.Pos(), info.decl.End())
	return Edit{Start: start, End: end}, ok
}

func (g *generator) lineRange(from, to token.Pos) (int, int, bool) {
	start := g.off(from)
	end := g.off(to)
	ls := bytes.LastIndexByte(g.src[:start], '\n') + 1
	if len(bytes.TrimSpace(g.src[ls:start])) != 0 {
		return 0, 0, false
	}
	le := bytes.IndexByte(g.src[end:], '\n')
	if le < 0 {
		le = len(g.src)
	} else {
		le = end + le + 1
	}
	if len(bytes.TrimSpace(g.src[end:le])) != 0 {
		return 0, 0, false
	}
	return ls, le, true
}

func (g *generator) indent(lineStart int) string {
	i := lineStart
	for i < len(g.src) && (g.src[i] == ' ' || g.src[i] == '\t') {
		i++
	}
	return string(g.src[lineStart:i])
}

func (g *generator) add(typ, op string, edits []Edit, desc string) {
	p := edits[0]
	ls := bytes.LastIndexByte(g.src[:p.Start], '\n') + 1
	last := p.End
	if last > p.Start && g.src[last-1] == '\n' {
		last--
	}
	le := bytes.IndexByte(g.src[last:], '\n')
	if le < 0 {
		le = len(g.src)
	} else {
		le += last
	}
	orig := string(g.src[ls:le])
	tail := p.End
	if tail > le {
		tail = le
	}
	mut := string(g.src[ls:p.Start]) + p.Text + string(g.src[tail:le])
	endLine := lineAt(g.src, last)
	if last == p.Start {
		endLine = lineAt(g.src, p.Start)
	}
	g.out = append(g.out, Candidate{
		Type:        typ,
		Operator:    op,
		Edits:       edits,
		Line:        lineAt(g.src, p.Start),
		EndLine:     endLine,
		Original:    dedent(orig),
		Mutated:     dedent(strings.TrimRight(mut, "\n")),
		Description: desc,
	})
}

func lineAt(b []byte, off int) int {
	if off > len(b) {
		off = len(b)
	}
	return 1 + bytes.Count(b[:off], []byte{'\n'})
}

func dedent(s string) string {
	lines := strings.Split(s, "\n")
	min := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := len(l) - len(strings.TrimLeft(l, " \t"))
		if min < 0 || n < min {
			min = n
		}
	}
	if min <= 0 {
		return s
	}
	for i, l := range lines {
		if len(l) >= min {
			lines[i] = l[min:]
		} else {
			lines[i] = strings.TrimLeft(l, " \t")
		}
	}
	return strings.Join(lines, "\n")
}

type indexedEdit struct {
	Edit
	cand    int
	primary bool
}

func Apply(src []byte, cands []Candidate) ([]byte, []Span, error) {
	var all []indexedEdit
	for i, c := range cands {
		for j, e := range c.Edits {
			if e.Start < 0 || e.End > len(src) || e.Start > e.End {
				return nil, nil, fmt.Errorf("mutate: edit out of range in %s", c.ID)
			}
			all = append(all, indexedEdit{Edit: e, cand: i, primary: j == 0})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Start != all[j].Start {
			return all[i].Start < all[j].Start
		}
		return all[i].End < all[j].End
	})
	for i := 1; i < len(all); i++ {
		if all[i].Start < all[i-1].End || (all[i].Start == all[i-1].Start && all[i].Start == all[i-1].End) {
			return nil, nil, ErrOverlap
		}
	}
	var out bytes.Buffer
	out.Grow(len(src))
	type pos struct {
		start, length int
		wholeLine     bool
	}
	prim := make([]pos, len(cands))
	cur := 0
	for _, e := range all {
		out.Write(src[cur:e.Start])
		if e.primary {
			whole := (e.Start == 0 || src[e.Start-1] == '\n') && e.End > e.Start && src[e.End-1] == '\n'
			prim[e.cand] = pos{start: out.Len(), length: len(e.Text), wholeLine: whole}
		}
		out.WriteString(e.Text)
		cur = e.End
	}
	out.Write(src[cur:])
	res := out.Bytes()
	total := lineAt(res, len(res))
	if len(res) > 0 && res[len(res)-1] == '\n' {
		total--
	}
	if total < 1 {
		total = 1
	}
	spans := make([]Span, len(cands))
	for i, p := range prim {
		if p.length > 0 {
			end := p.start + p.length - 1
			spans[i] = Span{Line: lineAt(res, p.start), EndLine: lineAt(res, end)}
			continue
		}
		l := lineAt(res, p.start)
		if !p.wholeLine {
			spans[i] = Span{Line: l, EndLine: l}
			continue
		}
		if l > total {
			l = total
		}
		first := l - 1
		if first < 1 {
			first = 1
		}
		spans[i] = Span{Line: first, EndLine: l}
	}
	return res, spans, nil
}

func Conflicts(a, b Candidate, lineGap int) bool {
	for _, x := range a.Edits {
		for _, y := range b.Edits {
			if x.Start < y.End && y.Start < x.End {
				return true
			}
			if x.Start == y.Start {
				return true
			}
		}
	}
	return a.Line-lineGap <= b.EndLine && b.Line-lineGap <= a.EndLine
}
