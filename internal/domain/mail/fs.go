package mail

import (
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// SplitSubject splits an email template file into its subject, from a first
// line <!-- Subject: … -->, and the body after it. ok is false without a
// subject line; body is then the whole content.
func SplitSubject(content string) (subject, body string, ok bool) {
	const prefix = "<!-- Subject:"
	const suffix = "-->"
	first, rest, _ := strings.Cut(content, "\n")
	first = strings.TrimSpace(first)
	if strings.HasPrefix(first, prefix) && strings.HasSuffix(first, suffix) {
		subject = strings.TrimSpace(first[len(prefix) : len(first)-len(suffix)])
		return subject, strings.TrimLeft(rest, "\r\n"), subject != ""
	}
	return "", content, false
}

// RegisterFS registers <dir>/<name>.html from fsys for each name as a builtin
// template (the embedded defaults, PR-2237). Every file is parsed before the
// registry changes.
func RegisterFS(t *Templates, fsys fs.FS, dir string, names ...string) error {
	entries := make(map[string]FileEntry, len(names))
	for _, name := range names {
		data, err := fs.ReadFile(fsys, path.Join(dir, name+".html"))
		if err != nil {
			return fmt.Errorf("mail: default template %s: %w", name, err)
		}
		subject, body, ok := SplitSubject(string(data))
		if !ok {
			return fmt.Errorf("mail: default template %s: missing subject line", name)
		}
		parts, err := ParseNamed(name, subject, body)
		if err != nil {
			return err
		}
		entries[name] = FileEntry{Parts: parts, Subject: subject, Body: body}
	}
	return t.putAll(entries, OriginBuiltin)
}
