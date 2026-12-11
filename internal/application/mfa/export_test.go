package mfa

import "time"

// SetClockForTest replaces the attempt guard's clock.
func SetClockForTest(s *Service, now func() time.Time) {
	s.loginAttempts.now = now
}
