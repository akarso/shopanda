package media

import "fmt"

// GridSort is a sortable column of the media library grid (PR-1918f3).
type GridSort string

const (
	SortCreatedAt GridSort = "created_at"
	SortFilename  GridSort = "filename"
	SortSize      GridSort = "size"
)

// ParseGridSort reads "column" or "-column" (descending); "" is the newest
// first.
func ParseGridSort(s string) (GridSort, bool, error) {
	if s == "" {
		return SortCreatedAt, true, nil
	}
	desc := s[0] == '-'
	if desc {
		s = s[1:]
	}
	switch GridSort(s) {
	case SortCreatedAt, SortFilename, SortSize:
		return GridSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be created_at, filename or size (prefix - for descending)")
}

// TypeGroup is a group of file types in the media library filter.
type TypeGroup string

const (
	TypeImage TypeGroup = "image" // image/*, the favicon included
	TypePDF   TypeGroup = "pdf"
	TypeZIP   TypeGroup = "zip"
)

// ValidTypeGroup reports whether g is a known group.
func ValidTypeGroup(g TypeGroup) bool {
	switch g {
	case TypeImage, TypePDF, TypeZIP:
		return true
	}
	return false
}

// MaxDeleteBatch caps one batch delete: each file is checked and its blobs
// removed one by one.
const MaxDeleteBatch = 100

// BatchRowError names a file a batch delete refused or could not delete.
type BatchRowError struct {
	AssetID string
	Message string
}

// BatchRefusedError is returned when one or more files are missing or in
// use. Nothing was deleted.
type BatchRefusedError struct {
	Rows []BatchRowError
}

func (e *BatchRefusedError) Error() string {
	if len(e.Rows) == 1 {
		return "1 file could not be deleted; nothing was deleted"
	}
	return fmt.Sprintf("%d files could not be deleted; nothing was deleted", len(e.Rows))
}

// BatchIncompleteError is returned when every file passed the checks but
// some failed while deleting (for example a product started using one in
// between). Deleted lists the files that went.
type BatchIncompleteError struct {
	Deleted []string
	Rows    []BatchRowError
}

func (e *BatchIncompleteError) Error() string {
	return fmt.Sprintf("%d of %d files deleted; the others could not be deleted", len(e.Deleted), len(e.Deleted)+len(e.Rows))
}
