package storefront

import "testing"

func TestTidyMessage(t *testing.T) {
	for in, want := range map[string]string{
		"password must be at least 8 characters": "Password must be at least 8 characters.",
		"  address not found ":                   "Address not found.",
		"Already a sentence.":                    "Already a sentence.",
		"too many attempts, try later!":          "Too many attempts, try later!",
		"żółw is not a valid name?":              "Żółw is not a valid name?",
		"":                                       "",
	} {
		if got := tidyMessage(in); got != want {
			t.Errorf("tidyMessage(%q) = %q, want %q", in, got, want)
		}
	}
}
