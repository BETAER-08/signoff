package paginate

import "errors"

const MaxSize = 100

var (
	ErrInvalidPage = errors.New("paginate: page must be >= 1")
	ErrInvalidSize = errors.New("paginate: size must be between 1 and 100")
)

type Page[T any] struct {
	Items      []T
	Page       int
	Size       int
	Total      int
	TotalPages int
	HasPrev    bool
	HasNext    bool
}

func Paginate[T any](items []T, page, size int) (Page[T], error) {
	if page < 1 {
		return Page[T]{}, ErrInvalidPage
	}
	if size < 1 || size > MaxSize {
		return Page[T]{}, ErrInvalidSize
	}
	total := len(items)
	totalPages := (total + size - 1) / size
	p := Page[T]{
		Page:       page,
		Size:       size,
		Total:      total,
		TotalPages: totalPages,
		HasPrev:    page > 1 && total > 0,
		HasNext:    page < totalPages,
	}
	start := (page - 1) * size
	if start >= total {
		p.Items = []T{}
		return p, nil
	}
	end := start + size
	if end > total {
		end = total
	}
	p.Items = make([]T, end-start)
	copy(p.Items, items[start:end])
	return p, nil
}

func Last[T any](items []T, size int) (Page[T], error) {
	if size < 1 || size > MaxSize {
		return Page[T]{}, ErrInvalidSize
	}
	pages := (len(items) + size - 1) / size
	if pages == 0 {
		pages = 1
	}
	return Paginate(items, pages, size)
}

func (p Page[T]) Range() (int, int) {
	if len(p.Items) == 0 {
		return 0, 0
	}
	first := (p.Page-1)*p.Size + 1
	return first, len(p.Items) - 1 + first
}
