package locale

import "testing"

func TestFormatter_FileSize(t *testing.T) {
	en, pl := New("en-US"), New("pl-PL")
	for _, c := range []struct {
		bytes  int64
		en, pl string
	}{
		{0, "1\u00a0KB", "1\u00a0KB"},
		{511, "1\u00a0KB", "1\u00a0KB"},
		{1536, "2\u00a0KB", "2\u00a0KB"},
		{250 * 1024, "250\u00a0KB", "250\u00a0KB"},
		{1023 * 1024, "1,023\u00a0KB", "1023\u00a0KB"},
		{1024*1024 - 1, "1\u00a0MB", "1\u00a0MB"},
		{1024 * 1024, "1\u00a0MB", "1\u00a0MB"},
		{1258291, "1.2\u00a0MB", "1,2\u00a0MB"},
		{20 << 20, "20\u00a0MB", "20\u00a0MB"},
	} {
		if got := en.FileSize(c.bytes); got != c.en {
			t.Errorf("en FileSize(%d) = %q, want %q", c.bytes, got, c.en)
		}
		if got := pl.FileSize(c.bytes); got != c.pl {
			t.Errorf("pl FileSize(%d) = %q, want %q", c.bytes, got, c.pl)
		}
	}
}
