package paginate

import (
	"errors"
	"reflect"
	"testing"
)

func seq(n int) []int {
	s := make([]int, n)
	for i := range s {
		s[i] = i + 1
	}
	return s
}

func TestPaginateTable(t *testing.T) {
	cases := []struct {
		name  string
		n     int
		page  int
		size  int
		items []int
		pages int
		prev  bool
		next  bool
		first int
		last  int
	}{
		{"first page", 25, 1, 10, seq(10), 3, false, true, 1, 10},
		{"middle page", 25, 2, 10, []int{11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, 3, true, true, 11, 20},
		{"last partial", 25, 3, 10, []int{21, 22, 23, 24, 25}, 3, true, false, 21, 25},
		{"exact multiple last", 20, 2, 10, []int{11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, 2, true, false, 11, 20},
		{"beyond end", 20, 3, 10, []int{}, 2, true, false, 0, 0},
		{"far beyond", 5, 9, 2, []int{}, 3, true, false, 0, 0},
		{"single item", 1, 1, 1, []int{1}, 1, false, false, 1, 1},
		{"size equals total", 7, 1, 7, seq(7), 1, false, false, 1, 7},
		{"size one second", 3, 2, 1, []int{2}, 3, true, true, 2, 2},
		{"empty first", 0, 1, 10, []int{}, 0, false, false, 0, 0},
		{"empty second", 0, 2, 10, []int{}, 0, false, false, 0, 0},
		{"max size", 150, 2, 100, seq(150)[100:], 2, true, false, 101, 150},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Paginate(seq(tc.n), tc.page, tc.size)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if !reflect.DeepEqual(p.Items, tc.items) {
				t.Errorf("Items = %v, want %v", p.Items, tc.items)
			}
			if p.TotalPages != tc.pages || p.Total != tc.n || p.Page != tc.page || p.Size != tc.size {
				t.Errorf("meta = %+v", p)
			}
			if p.HasPrev != tc.prev || p.HasNext != tc.next {
				t.Errorf("HasPrev=%v HasNext=%v, want %v %v", p.HasPrev, p.HasNext, tc.prev, tc.next)
			}
			f, l := p.Range()
			if f != tc.first || l != tc.last {
				t.Errorf("Range = %d,%d want %d,%d", f, l, tc.first, tc.last)
			}
		})
	}
}

func TestPaginateInvalid(t *testing.T) {
	for _, page := range []int{0, -1} {
		if _, err := Paginate(seq(5), page, 2); !errors.Is(err, ErrInvalidPage) {
			t.Errorf("page %d err = %v", page, err)
		}
	}
	for _, size := range []int{0, -5, MaxSize + 1, 1000} {
		if _, err := Paginate(seq(5), 1, size); !errors.Is(err, ErrInvalidSize) {
			t.Errorf("size %d err = %v", size, err)
		}
	}
	if _, err := Paginate(seq(5), 1, 1); err != nil {
		t.Errorf("size 1 err = %v", err)
	}
	if _, err := Paginate(seq(500), 1, MaxSize); err != nil {
		t.Errorf("size MaxSize err = %v", err)
	}
}

func TestPaginateCopies(t *testing.T) {
	src := seq(6)
	p, err := Paginate(src, 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	p.Items[0] = 99
	if src[0] != 1 {
		t.Errorf("Items aliases the input slice")
	}
	if cap(p.Items) != 3 {
		t.Errorf("cap(Items) = %d, want 3", cap(p.Items))
	}
}

func TestPaginateNilItems(t *testing.T) {
	p, err := Paginate[string](nil, 1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if p.Items == nil || len(p.Items) != 0 || p.HasNext || p.HasPrev || p.TotalPages != 0 {
		t.Errorf("nil input page = %+v", p)
	}
}

func TestLast(t *testing.T) {
	p, err := Last(seq(25), 10)
	if err != nil {
		t.Fatal(err)
	}
	if p.Page != 3 || !reflect.DeepEqual(p.Items, []int{21, 22, 23, 24, 25}) || p.HasNext || !p.HasPrev {
		t.Errorf("Last = %+v", p)
	}
	p, err = Last(seq(30), 10)
	if err != nil || p.Page != 3 || len(p.Items) != 10 {
		t.Errorf("Last exact = %+v, %v", p, err)
	}
	p, err = Last([]int{}, 10)
	if err != nil || p.Page != 1 || len(p.Items) != 0 || p.HasPrev {
		t.Errorf("Last empty = %+v, %v", p, err)
	}
	if _, err := Last(seq(3), 0); !errors.Is(err, ErrInvalidSize) {
		t.Errorf("Last size 0 err = %v", err)
	}
	if _, err := Last(seq(3), MaxSize+1); !errors.Is(err, ErrInvalidSize) {
		t.Errorf("Last size 101 err = %v", err)
	}
	if p, err := Last(seq(3), MaxSize); err != nil || len(p.Items) != 3 {
		t.Errorf("Last size MaxSize = %+v, %v", p, err)
	}
}
