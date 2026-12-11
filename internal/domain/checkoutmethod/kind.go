package checkoutmethod

import "regexp"

type Kind string

const (
	KindShipping Kind = "shipping"
	KindPayment  Kind = "payment"
)

func (k Kind) IsValid() bool { return k == KindShipping || k == KindPayment }

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

func ValidCode(code string) bool { return codePattern.MatchString(code) }
