package services

const ambiguousCalibreFileMatch = -1

// Earlier verified rows in this run are visible to later rows. Other runs
// see the same hashes only once the sync completes.
type calibreSyncFileMatches map[string]int64

func combineCalibreFileMatches(first, second int64) int64 {
	switch {
	case first == 0:
		return second
	case second == 0 || first == second:
		return first
	default:
		return ambiguousCalibreFileMatch
	}
}

func (m calibreSyncFileMatches) record(bookID int64, representative string, additional []string) {
	m[representative] = combineCalibreFileMatches(m[representative], bookID)
	for _, hash := range additional {
		m[hash] = combineCalibreFileMatches(m[hash], bookID)
	}
}

func (m calibreSyncFileMatches) match(representative string, additional []string) int64 {
	bookID := m[representative]
	for _, hash := range additional {
		bookID = combineCalibreFileMatches(bookID, m[hash])
	}
	return bookID
}
