package localfs

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
)

// CheckWritable creates basePath when missing and proves the process can
// write there (create and remove a probe file). Call at startup so a
// permission problem stops the process instead of failing the first upload.
func (s *Storage) CheckWritable() error {
	abs, err := filepath.Abs(s.basePath)
	if err != nil {
		abs = s.basePath
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return notWritable(abs, err)
	}
	f, err := os.CreateTemp(abs, ".shopanda-write-check-*")
	if err != nil {
		return notWritable(abs, err)
	}
	name := f.Name()
	closeErr := f.Close()
	removeErr := os.Remove(name)
	if closeErr != nil {
		return notWritable(abs, closeErr)
	}
	if removeErr != nil {
		return notWritable(abs, removeErr)
	}
	return nil
}

func notWritable(abs string, err error) error {
	return fmt.Errorf("localfs: media.local.base_path %s is not writable by user %s (create it or chown it to that user, or set SHOPANDA_MEDIA_LOCAL_BASE_PATH): %w", abs, processUser(), err)
}

func processUser() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return "uid " + strconv.Itoa(os.Getuid())
}
