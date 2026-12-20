package redis

import "time"

func SetAfterTagRename(s *CacheStore, fn func()) {
	s.afterTagRename = fn
}

func SetBeforeFlushDel(s *CacheStore, fn func()) {
	s.beforeFlushDel = fn
}

func SetClock(s *CacheStore, now func() time.Time) {
	s.now = now
}
