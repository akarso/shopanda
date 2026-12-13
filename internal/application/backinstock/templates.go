package backinstock

import "github.com/akarso/shopanda/internal/domain/mail"

// Template names. TemplateNotify is editable in admin (Email templates);
// TemplateConfirm carries a sign-up link and stays file/builtin-only like
// the other link templates.
const (
	TemplateNotify  = "back_in_stock"
	TemplateConfirm = "back_in_stock_confirm"
)

// RegisterTemplates adds the builtin back-in-stock templates.
func RegisterTemplates(t *mail.Templates) {
	t.Register(TemplateNotify,
		"{{.Data.ProductName}} is back in stock",
		"<h1>Good news</h1>"+
			"<p><strong>{{.Data.ProductName}}</strong> is available again.</p>"+
			"<p><a href=\"{{.Data.ProductURL}}\">See the product</a></p>"+
			"<p style=\"color: #999999; font-size: 13px; margin-top: 24px;\">"+
			"You asked us to tell you once. <a href=\"{{.Data.UnsubscribeURL}}\">Unsubscribe</a></p>")
	t.Register(TemplateConfirm,
		"Confirm your back-in-stock alert",
		"<h1>Confirm your alert</h1>"+
			"<p>Please confirm that you want one email when <strong>{{.Data.ProductName}}</strong> is back in stock.</p>"+
			"<p><a href=\"{{.Data.ConfirmURL}}\">Confirm the alert</a></p>"+
			"<p>This link expires in <strong>{{.Data.ExpiresIn}}</strong>.</p>"+
			"<p style=\"color: #999999; font-size: 13px; margin-top: 24px;\">"+
			"If you did not ask for this, ignore this email. <a href=\"{{.Data.UnsubscribeURL}}\">Cancel</a></p>")
}
