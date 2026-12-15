package i18nfs

import (
	"bytes"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/akarso/shopanda/internal/domain/i18n"
)

var pluralOrder = []string{"zero", "one", "two", "few", "many", "other"}

// MarshalPack writes a pack file: an optional header comment, language,
// then messages sorted by msgid with plural forms in CLDR order. Every
// string is double-quoted so msgids with ':' or '{' stay readable.
func MarshalPack(lang string, messages map[string]i18n.Message, header string) ([]byte, error) {
	str := func(s string) *yaml.Node {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s, Style: yaml.DoubleQuotedStyle}
	}
	msgs := &yaml.Node{Kind: yaml.MappingNode}
	ids := make([]string, 0, len(messages))
	for id := range messages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		m := messages[id]
		if len(m.Plural) == 0 {
			msgs.Content = append(msgs.Content, str(id), str(m.Text))
			continue
		}
		forms := &yaml.Node{Kind: yaml.MappingNode}
		for _, f := range pluralOrder {
			if text, ok := m.Plural[f]; ok {
				forms.Content = append(forms.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: f}, str(text))
			}
		}
		msgs.Content = append(msgs.Content, str(id), forms)
	}
	if len(msgs.Content) == 0 {
		msgs.Style = yaml.FlowStyle
	}
	doc := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Value: "language"}, {Kind: yaml.ScalarNode, Value: lang},
		{Kind: yaml.ScalarNode, Value: "messages"}, msgs,
	}}
	var buf bytes.Buffer
	for _, line := range strings.Split(strings.TrimSpace(header), "\n") {
		if strings.TrimSpace(header) != "" {
			buf.WriteString("# " + strings.TrimSpace(line) + "\n")
		}
	}
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
