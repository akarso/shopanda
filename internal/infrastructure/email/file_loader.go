package email

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/akarso/shopanda/internal/domain/mail"
)

// FileLoader loads email templates from the filesystem.
// It looks for {dir}/{name}.html and reads:
//   - the subject from the first line (as an HTML comment: <!-- Subject: ... -->)
//   - the remaining lines as the body HTML
type FileLoader struct {
	dir string
}

// NewFileLoader returns a loader that reads templates from dir.
func NewFileLoader(dir string) *FileLoader {
	return &FileLoader{dir: dir}
}

// Dir returns the directory this loader reads templates from.
func (f *FileLoader) Dir() string {
	return f.dir
}

// Load reads {dir}/{name}.html and extracts the subject line and body.
// Returns mail.ErrTemplateNotFound when the file does not exist.
func (f *FileLoader) Load(name string) (subject, body string, err error) {
	path := filepath.Join(f.dir, name+".html")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", "", fmt.Errorf("%w: %s", mail.ErrTemplateNotFound, name)
		}
		return "", "", fmt.Errorf("email: read template %s: %w", name, err)
	}

	content := string(data)
	subject, body = parseTemplate(content)
	if subject == "" {
		return "", "", fmt.Errorf("email: template %s: missing subject line (expected <!-- Subject: ... -->)", name)
	}

	return subject, body, nil
}

// parseTemplate splits template content into subject and body
// (mail.SplitSubject):
//
//	<!-- Subject: Order {{.Data.OrderID}} — Confirmation -->
func parseTemplate(content string) (subject, body string) {
	subject, body, _ = mail.SplitSubject(content)
	return subject, body
}
