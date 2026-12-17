package db

const (
	defaultPaginationLimit = 20
	maxPaginationLimit     = 1000
)

func normalizePagination(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = defaultPaginationLimit
	}
	if limit > maxPaginationLimit {
		limit = maxPaginationLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func normalizeUnboundedPagination(limit, offset, defaultLimit int) (int, int) {
	if limit <= 0 {
		limit = defaultLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}
