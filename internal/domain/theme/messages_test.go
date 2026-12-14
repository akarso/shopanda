package theme

import "testing"

func TestStorefrontConfig_Message(t *testing.T) {
	c := StorefrontConfig{Messages: map[string]string{
		"password must be at least 8 characters": "Hasło musi mieć co najmniej 8 znaków.",
		"  Email Is Required. ":                  "Podaj adres e-mail.",
		"empty value":                            "  ",
	}}
	for _, tc := range []struct {
		in   string
		want string
		ok   bool
	}{
		{"password must be at least 8 characters", "Hasło musi mieć co najmniej 8 znaków.", true},
		{"Password must be at least 8 characters.", "Hasło musi mieć co najmniej 8 znaków.", true},
		{"email is required", "Podaj adres e-mail.", true},
		{"empty value", "", false},
		{"password must be at least 10 characters", "", false},
		{"", "", false},
	} {
		got, ok := c.Message(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("Message(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := (StorefrontConfig{}).Message("anything"); ok {
		t.Fatal("no messages must not match")
	}
}
