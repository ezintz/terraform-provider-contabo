package contabo

// PageSize is how many elements a list call asks for at a time.
const PageSize int64 = 100

// All walks a paged list to its end. fetch gets the page number, counted from
// 1, and the page size, and returns that page's elements with the pagination
// block of the answer.
func All[T any](fetch func(page, size *int64) ([]T, PaginationMeta, error)) ([]T, error) {
	all := []T{}
	size := PageSize
	for page := int64(1); ; page++ {
		items, meta, err := fetch(&page, &size)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		// The empty page is checked as well as the count: an element deleted
		// while the walk is running can leave the last page empty.
		if len(items) == 0 || page >= int64(meta.TotalPages) {
			return all, nil
		}
	}
}
