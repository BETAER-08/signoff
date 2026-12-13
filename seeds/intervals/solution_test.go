package intervals

import (
	"errors"
	"reflect"
	"testing"
)

type iv = Interval

func TestMergeTable(t *testing.T) {
	cases := []struct {
		name string
		in   []Interval
		want []Interval
	}{
		{"empty", []Interval{}, []Interval{}},
		{"nil", nil, []Interval{}},
		{"single", []Interval{{1, 2}}, []Interval{{1, 2}}},
		{"disjoint sorted", []Interval{{1, 2}, {4, 5}}, []Interval{{1, 2}, {4, 5}}},
		{"disjoint unsorted", []Interval{{8, 9}, {1, 2}, {4, 5}}, []Interval{{1, 2}, {4, 5}, {8, 9}}},
		{"overlap", []Interval{{1, 4}, {2, 6}}, []Interval{{1, 6}}},
		{"touching", []Interval{{1, 3}, {3, 5}}, []Interval{{1, 5}}},
		{"adjacent not touching", []Interval{{1, 3}, {4, 5}}, []Interval{{1, 3}, {4, 5}}},
		{"contained", []Interval{{1, 10}, {2, 3}, {4, 8}}, []Interval{{1, 10}}},
		{"contained later", []Interval{{2, 3}, {1, 10}}, []Interval{{1, 10}}},
		{"same start", []Interval{{1, 5}, {1, 2}, {1, 9}}, []Interval{{1, 9}}},
		{"point intervals", []Interval{{4, 4}, {4, 4}, {6, 6}}, []Interval{{4, 4}, {6, 6}}},
		{"point touching", []Interval{{1, 4}, {4, 4}}, []Interval{{1, 4}}},
		{"negative", []Interval{{-5, -1}, {-2, 3}, {10, 12}}, []Interval{{-5, 3}, {10, 12}}},
		{"chain", []Interval{{5, 7}, {1, 2}, {2, 3}, {3, 5}, {9, 9}}, []Interval{{1, 7}, {9, 9}}},
		{"same start shorter second", []Interval{{3, 4}, {1, 8}, {3, 9}}, []Interval{{1, 9}}},
		{"long tail", []Interval{{10, 11}, {0, 1}, {2, 3}, {6, 7}, {4, 5}, {8, 9}}, []Interval{{0, 1}, {2, 3}, {4, 5}, {6, 7}, {8, 9}, {10, 11}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Merge(tc.in)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got == nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Merge(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestMergeSortsByStartThenEnd(t *testing.T) {
	in := []Interval{{20, 21}, {5, 6}, {5, 5}, {1, 1}, {30, 40}, {12, 12}}
	got, err := Merge(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []Interval{{1, 1}, {5, 6}, {12, 12}, {20, 21}, {30, 40}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Merge = %v, want %v", got, want)
	}
}

func TestMergeDoesNotMutateInput(t *testing.T) {
	in := []Interval{{5, 8}, {1, 3}, {2, 6}}
	orig := append([]Interval(nil), in...)
	if _, err := Merge(in); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, orig) {
		t.Errorf("input mutated: %v", in)
	}
}

func TestMergeInvalid(t *testing.T) {
	got, err := Merge([]Interval{{1, 2}, {5, 3}})
	if !errors.Is(err, ErrInvalid) || got != nil {
		t.Errorf("Merge invalid = %v, %v", got, err)
	}
}

func TestInsert(t *testing.T) {
	base := []Interval{{1, 2}, {6, 9}}
	got, err := Insert(base, iv{3, 5})
	if err != nil || !reflect.DeepEqual(got, []Interval{{1, 2}, {3, 5}, {6, 9}}) {
		t.Errorf("Insert gap = %v, %v", got, err)
	}
	got, err = Insert(base, iv{2, 6})
	if err != nil || !reflect.DeepEqual(got, []Interval{{1, 9}}) {
		t.Errorf("Insert bridge = %v, %v", got, err)
	}
	if !reflect.DeepEqual(base, []Interval{{1, 2}, {6, 9}}) {
		t.Errorf("Insert mutated input: %v", base)
	}
	if _, err := Insert(base, iv{9, 1}); !errors.Is(err, ErrInvalid) {
		t.Errorf("Insert invalid err = %v", err)
	}
	got, err = Insert(nil, iv{4, 4})
	if err != nil || !reflect.DeepEqual(got, []Interval{{4, 4}}) {
		t.Errorf("Insert into nil = %v, %v", got, err)
	}
}

func TestCovers(t *testing.T) {
	merged := []Interval{{1, 3}, {7, 7}, {10, 20}}
	in := []int{1, 2, 3, 7, 10, 15, 20}
	out := []int{-1, 0, 4, 6, 8, 9, 21, 100}
	for _, x := range in {
		if !Covers(merged, x) {
			t.Errorf("Covers(%d) = false, want true", x)
		}
	}
	for _, x := range out {
		if Covers(merged, x) {
			t.Errorf("Covers(%d) = true, want false", x)
		}
	}
	if Covers(nil, 0) {
		t.Errorf("Covers(nil) = true")
	}
}
