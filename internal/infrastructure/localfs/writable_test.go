package localfs_test

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckWritable_CreatesMissingBase(t *testing.T) {
	base := filepath.Join(t.TempDir(), "public", "media")
	s := mustLocal(t, base, "/media")
	if err := s.CheckWritable(); err != nil {
		t.Fatalf("CheckWritable: %v", err)
	}
	if fi, err := os.Stat(base); err != nil || !fi.IsDir() {
		t.Fatalf("base not created: %v", err)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("probe file left behind: %v", entries)
	}
}

func TestCheckWritable_ReadOnlyParentNamesPathAndUser(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	ro := t.TempDir()
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o755) })

	cases := map[string]string{
		"missing base under read-only dir": filepath.Join(ro, "public", "media"),
		"existing read-only base":          ro,
	}
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	for name, base := range cases {
		t.Run(name, func(t *testing.T) {
			s := mustLocal(t, base, "/media")
			err := s.CheckWritable()
			if err == nil {
				t.Fatal("CheckWritable: want error for read-only directory")
			}
			msg := err.Error()
			abs, _ := filepath.Abs(base)
			if !strings.Contains(msg, abs) {
				t.Errorf("error %q does not name path %q", msg, abs)
			}
			if !strings.Contains(msg, u.Username) {
				t.Errorf("error %q does not name user %q", msg, u.Username)
			}
		})
	}
}
