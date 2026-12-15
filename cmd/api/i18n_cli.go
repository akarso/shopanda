package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/infrastructure/i18nfs"
)

// Defaults for i18n extract, relative to the repository root.
const (
	i18nDefaultTemplates = "themes/default/templates,templates/emails"
	i18nDefaultJS        = "themes/default/static/js"
	i18nDefaultGo        = "internal,cmd"
	i18nDefaultSource    = "i18n/packs/en.yaml"
)

const i18nUsage = `Usage:
  shopanda i18n extract [-templates dirs] [-js dirs] [-go dirs] [-out file]
      Write every msgid used by t / tn (templates), t / tn (JS) and T / Tn (Go)
      to the source pack (default ` + i18nDefaultSource + `). Kept entries keep their text.
      dirs are comma-separated; "" skips that kind.
  shopanda i18n check [-source file] [-strict] <pack.yaml>
      Compare a pack with the source pack: missing and unused messages
      (warnings), wrong placeholders and plural forms (errors). Exits non-zero
      on errors, or on any problem with -strict.
Needs no config or database. See docs/guides/LANGUAGE_PACKS.md.`

// runI18n is the language pack tooling (PR-2233).
func runI18n(w io.Writer, args []string) error {
	if len(args) == 0 {
		fmt.Fprintln(w, i18nUsage)
		return errors.New("i18n: missing subcommand (extract or check)")
	}
	switch args[0] {
	case "extract":
		return runI18nExtract(w, args[1:])
	case "check":
		return runI18nCheck(w, args[1:])
	case "-h", "--help", "help":
		fmt.Fprintln(w, i18nUsage)
		return nil
	default:
		return fmt.Errorf("i18n: unknown subcommand %q (extract or check)", args[0])
	}
}

// dirList splits a -templates/-js/-go value. A default directory that does
// not exist is skipped (a fork without that part); a given one must exist.
func dirList(value, def string) []string {
	var out []string
	for _, d := range strings.Split(value, ",") {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		if value == def {
			if _, err := os.Stat(d); err != nil {
				continue // a default directory this checkout does not have
			}
		}
		out = append(out, d)
	}
	return out
}

func runI18nExtract(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("i18n extract", flag.ContinueOnError)
	fs.SetOutput(w)
	templates := fs.String("templates", i18nDefaultTemplates, "template directories")
	js := fs.String("js", i18nDefaultJS, "JS directories")
	goDirs := fs.String("go", i18nDefaultGo, "Go directories")
	out := fs.String("out", i18nDefaultSource, "source pack to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	res, err := i18nfs.Extract(i18nfs.ExtractOptions{
		TemplateDirs: dirList(*templates, i18nDefaultTemplates),
		JSDirs:       dirList(*js, i18nDefaultJS),
		GoDirs:       dirList(*goDirs, i18nDefaultGo),
	})
	if err != nil {
		return err
	}
	existing := map[string]i18n.Message{}
	if data, err := os.ReadFile(*out); err == nil {
		pack, err := i18nfs.ParsePack(*out, data)
		if err != nil {
			return fmt.Errorf("i18n extract: %w", err)
		}
		existing = pack.Messages
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("i18n extract: %w", err)
	}
	messages, changes, err := i18n.MergeSource(res.Msgids, existing)
	if err != nil {
		return fmt.Errorf("i18n extract: %w", err)
	}
	data, err := i18nfs.MarshalPack("en", messages, "Source pack: every msgid in use. Written by `shopanda i18n extract`;\nedit the English text and plural forms, not the keys.")
	if err != nil {
		return fmt.Errorf("i18n extract: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return fmt.Errorf("i18n extract: %w", err)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		return fmt.Errorf("i18n extract: %w", err)
	}
	fmt.Fprintf(w, "i18n extract: %d msgids (%d added, %d removed) -> %s\n", len(messages), len(changes.Added), len(changes.Removed), *out)
	for _, warning := range res.Warnings {
		fmt.Fprintf(w, "warning: %s\n", warning)
	}
	for _, id := range changes.FillPlural {
		fmt.Fprintf(w, "fill in the plural forms: %q\n", id)
	}
	return nil
}

func runI18nCheck(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("i18n check", flag.ContinueOnError)
	fs.SetOutput(w)
	source := fs.String("source", i18nDefaultSource, "source pack")
	strict := fs.Bool("strict", false, "fail on warnings too")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("i18n check: usage: shopanda i18n check [-source file] [-strict] <pack.yaml>")
	}
	load := func(path string) (i18n.Pack, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return i18n.Pack{}, fmt.Errorf("i18n check: %w", err)
		}
		pack, err := i18nfs.ParsePack(path, data)
		if err != nil {
			return i18n.Pack{}, fmt.Errorf("i18n check: %w", err)
		}
		return pack, nil
	}
	src, err := load(*source)
	if err != nil {
		return err
	}
	pack, err := load(fs.Arg(0))
	if err != nil {
		return err
	}
	problems := i18n.Check(src, pack)
	errorsN := 0
	for _, p := range problems {
		fmt.Fprintln(w, p.String())
		if p.Severity == i18n.Error {
			errorsN++
		}
	}
	fmt.Fprintf(w, "i18n check %s: %d of %d messages translated, %d errors, %d warnings\n",
		fs.Arg(0), translated(src, pack), len(src.Messages), errorsN, len(problems)-errorsN)
	if errorsN > 0 || (*strict && len(problems) > 0) {
		return fmt.Errorf("i18n check: %s has problems", fs.Arg(0))
	}
	return nil
}

func translated(src, pack i18n.Pack) int {
	n := 0
	for id := range src.Messages {
		if _, ok := pack.Messages[id]; ok {
			n++
		}
	}
	return n
}
