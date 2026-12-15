// Package i18nfs reads language pack files (PR-2231): YAML with language and
// messages, one file per language, named <language>.yaml.
package i18nfs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/akarso/shopanda/internal/domain/i18n"
)

type packFile struct {
	Language string    `yaml:"language"`
	Messages yaml.Node `yaml:"messages"`
}

// ParsePack reads one pack file. source names it in errors; its base name
// without .yaml must be the pack's language (pl.yaml, pl-PL.yaml). Errors
// wrap i18n.ErrInvalidPack and name the file and the message.
func ParsePack(source string, data []byte) (i18n.Pack, error) {
	var f packFile
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return i18n.Pack{}, fmt.Errorf("%w %s: %v", i18n.ErrInvalidPack, source, err)
	}
	lang := strings.TrimSpace(f.Language)
	if lang == "" {
		return i18n.Pack{}, fmt.Errorf("%w %s: language is required", i18n.ErrInvalidPack, source)
	}
	name := strings.TrimSuffix(path.Base(filepath.ToSlash(source)), ".yaml")
	if !strings.EqualFold(name, lang) {
		return i18n.Pack{}, fmt.Errorf("%w %s: file name %s does not match language %q", i18n.ErrInvalidPack, source, path.Base(filepath.ToSlash(source)), lang)
	}
	messages, err := parseMessages(&f.Messages)
	if err != nil {
		return i18n.Pack{}, fmt.Errorf("%w %s: %v", i18n.ErrInvalidPack, source, err)
	}
	return i18n.NewPack(source, lang, messages)
}

func parseMessages(node *yaml.Node) (map[string]i18n.Message, error) {
	out := map[string]i18n.Message{}
	if node.Kind == 0 {
		return out, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, errors.New("messages must be a mapping of msgid to text")
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		msgid := node.Content[i].Value
		if _, dup := out[msgid]; dup {
			return nil, fmt.Errorf("message %q is listed twice", msgid)
		}
		m, err := parseMessage(node.Content[i+1])
		if err != nil {
			return nil, fmt.Errorf("message %q: %v", msgid, err)
		}
		out[msgid] = m
	}
	return out, nil
}

func parseMessage(v *yaml.Node) (i18n.Message, error) {
	switch v.Kind {
	case yaml.ScalarNode:
		return i18n.Message{Text: v.Value}, nil
	case yaml.MappingNode:
		forms := map[string]string{}
		for i := 0; i+1 < len(v.Content); i += 2 {
			form, text := v.Content[i].Value, v.Content[i+1]
			if text.Kind != yaml.ScalarNode {
				return i18n.Message{}, fmt.Errorf("plural form %q must be a string", form)
			}
			if _, dup := forms[form]; dup {
				return i18n.Message{}, fmt.Errorf("plural form %q is listed twice", form)
			}
			forms[form] = text.Value
		}
		return i18n.Message{Plural: forms}, nil
	default:
		return i18n.Message{}, errors.New("must be a string or plural forms (one, few, many, other, …)")
	}
}

// LoadDir reads every *.yaml in dir (not subdirectories), sorted by name.
// A missing directory or an invalid pack is an error.
func LoadDir(dir string) ([]i18n.Pack, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("i18n packs dir %s: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("i18n packs dir %s: not a directory", dir)
	}
	return loadFS(os.DirFS(dir), ".", func(name string) string { return filepath.Join(dir, name) })
}

// LoadFS reads every *.yaml in dir of fsys (the core packs embedded in the
// binary), sorted by name.
func LoadFS(fsys fs.FS, dir string) ([]i18n.Pack, error) {
	return loadFS(fsys, dir, func(name string) string { return path.Join(dir, name) })
}

func loadFS(fsys fs.FS, dir string, source func(string) string) ([]i18n.Pack, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("i18n packs %s: %w", source(""), err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".yaml") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	packs := make([]i18n.Pack, 0, len(names))
	for _, name := range names {
		data, err := fs.ReadFile(fsys, path.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("i18n pack %s: %w", source(name), err)
		}
		p, err := ParsePack(source(name), data)
		if err != nil {
			return nil, err
		}
		packs = append(packs, p)
	}
	return packs, nil
}
