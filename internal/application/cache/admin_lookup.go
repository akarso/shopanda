package cache

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/domain/cache"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

const (
	// KeySearchLimit is how many keys one key search returns (PR-1906c2).
	KeySearchLimit = 50
	// MinKeySearchPrefix and MaxKeySearchPrefix bound the searched prefix,
	// in characters: a shorter one would match most of the cache.
	MinKeySearchPrefix = 3
	MaxKeySearchPrefix = 512
	// CountLimit caps a prefix count: a count of CountLimit means that
	// many or more.
	CountLimit = 10000
)

// countTimeout bounds a count; past it the count is unknown (a var for
// tests).
var countTimeout = 1500 * time.Millisecond

// KeyList is the GET /admin/cache/keys payload. Supported is false when
// the backend cannot list keys (the key is then typed). More is true
// when there may be keys beyond the ones listed.
type KeyList struct {
	Supported bool     `json:"supported"`
	Keys      []string `json:"keys"`
	More      bool     `json:"more"`
}

// ListKeys lists stored keys starting with prefix (literal, untrimmed, as
// keys are stored), through the backend's optional cache.KeyLister.
func (s *AdminService) ListKeys(ctx context.Context, prefix string) (KeyList, error) {
	if n := utf8.RuneCountInString(prefix); n < MinKeySearchPrefix || n > MaxKeySearchPrefix {
		return KeyList{}, apperror.Validation("prefix must be 3 to 512 characters")
	}
	lister, ok := s.backend.(cache.KeyLister)
	if !ok {
		return KeyList{Keys: []string{}}, nil
	}
	keys, more, err := lister.ListKeys(ctx, prefix, KeySearchLimit)
	if err != nil {
		return KeyList{}, err
	}
	return KeyList{Supported: true, Keys: keys, More: more}, nil
}

// CountResult is the GET /admin/cache/count payload. Known is false when
// the backend cannot count the selector cheaply or ran out of time.
// AtLeast marks a capped prefix count; Approximate one that may include
// expired entries.
type CountResult struct {
	Known       bool  `json:"known"`
	Count       int64 `json:"count"`
	AtLeast     bool  `json:"at_least,omitempty"`
	Approximate bool  `json:"approximate,omitempty"`
}

// Count says how many entries clearing a tag or prefix would remove,
// where the backend offers cache.TagCounter / cache.PrefixCounter.
func (s *AdminService) Count(ctx context.Context, req ClearRequest) (CountResult, error) {
	mode, target, err := req.Normalize()
	if err != nil {
		return CountResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, countTimeout)
	defer cancel()
	var res CountResult
	switch mode {
	case ClearTag:
		counter, ok := s.backend.(cache.TagCounter)
		if !ok {
			return CountResult{}, nil
		}
		res.Count, res.Approximate, err = counter.CountTag(ctx, target)
	case ClearPrefix:
		counter, ok := s.backend.(cache.PrefixCounter)
		if !ok {
			return CountResult{}, nil
		}
		res.Count, err = counter.CountPrefix(ctx, target, CountLimit)
		res.AtLeast = res.Count >= CountLimit
	default:
		return CountResult{}, nil
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return CountResult{}, nil
	}
	if err != nil {
		return CountResult{}, err
	}
	res.Known = true
	return res, nil
}
