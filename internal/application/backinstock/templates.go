package backinstock

import (
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/templates"
)

// Template names. TemplateNotify is editable in admin (Email templates);
// TemplateConfirm carries a sign-up link and stays file/builtin-only like
// the other link templates.
const (
	TemplateNotify  = "back_in_stock"
	TemplateConfirm = "back_in_stock_confirm"
)

// RegisterTemplates adds the default back-in-stock templates built into the
// binary (templates/emails, PR-2237). Panics when one is missing or does not
// parse (a build error).
func RegisterTemplates(t *mail.Templates) {
	if err := mail.RegisterFS(t, templates.Emails, templates.EmailsDir, TemplateNotify, TemplateConfirm); err != nil {
		panic(err.Error())
	}
}
