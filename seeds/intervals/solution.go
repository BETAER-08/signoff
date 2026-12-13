package intervals

import (
	"errors"
	"sort"
)

var ErrInvalid = errors.New("intervals: start greater than end")

type Interval struct {
	Start int
	End   int
}

func Merge(in []Interval) ([]Interval, error) {
	if len(in) == 0 {
		return []Interval{}, nil
	}
	sorted := make([]Interval, len(in))
	copy(sorted, in)
	for _, iv := range sorted {
		if iv.Start > iv.End {
			return nil, ErrInvalid
		}
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Start != sorted[j].Start {
			return sorted[i].Start < sorted[j].Start
		}
		return sorted[i].End < sorted[j].End
	})
	out := []Interval{sorted[0]}
	for _, iv := range sorted[1:] {
		last := &out[len(out)-1]
		if iv.Start <= last.End {
			if iv.End > last.End {
				last.End = iv.End
			}
			continue
		}
		out = append(out, iv)
	}
	return out, nil
}

func Insert(merged []Interval, iv Interval) ([]Interval, error) {
	all := make([]Interval, 0, len(merged)+1)
	all = append(all, merged...)
	all = append(all, iv)
	return Merge(all)
}

func Covers(merged []Interval, x int) bool {
	i := sort.Search(len(merged), func(i int) bool {
		return merged[i].End >= x
	})
	return i < len(merged) && merged[i].Start <= x
}
