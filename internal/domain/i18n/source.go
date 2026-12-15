package i18n

import (
	"fmt"
	"sort"
	"strings"
)

// SourceChanges is what MergeSource changed in the source pack.
type SourceChanges struct {
	Added      []string // new msgids (or ones that switched plain ↔ plural)
	Removed    []string // msgids no longer used
	FillPlural []string // plural msgids whose forms are still the msgid
}

// MergeSource builds the source pack (en.yaml) from the msgids in use
// (PR-2233). An existing entry of the same kind keeps its text, so edited
// English stays. A new plain msgid is its own text; a new plural one gets
// one and other set to the msgid, to be filled in. A msgid used both with
// and without a count is an error naming both places.
func MergeSource(uses []Msgid, existing map[string]Message) (map[string]Message, SourceChanges, error) {
	kind := map[string]Msgid{}
	for _, u := range uses {
		if prev, ok := kind[u.ID]; ok && prev.Plural != u.Plural {
			plain, counted := prev, u
			if prev.Plural {
				plain, counted = u, prev
			}
			return nil, SourceChanges{}, fmt.Errorf("msgid %q is used with t at %s and with tn at %s: use one", u.ID, plain.Pos, counted.Pos)
		}
		if _, ok := kind[u.ID]; !ok {
			kind[u.ID] = u
		}
	}
	out := make(map[string]Message, len(kind))
	var ch SourceChanges
	for id, u := range kind {
		old, ok := existing[id]
		if ok && (len(old.Plural) > 0) == u.Plural {
			out[id] = old
		} else if u.Plural {
			out[id] = Message{Plural: map[string]string{"one": id, "other": id}}
			ch.Added = append(ch.Added, id)
		} else {
			out[id] = Message{Text: id}
			ch.Added = append(ch.Added, id)
		}
		if m := out[id]; u.Plural && m.Plural["other"] == id && strings.Contains(id, "{count}") {
			ch.FillPlural = append(ch.FillPlural, id)
		}
	}
	for id := range existing {
		if _, ok := kind[id]; !ok {
			ch.Removed = append(ch.Removed, id)
		}
	}
	sort.Strings(ch.Added)
	sort.Strings(ch.Removed)
	sort.Strings(ch.FillPlural)
	return out, ch, nil
}
