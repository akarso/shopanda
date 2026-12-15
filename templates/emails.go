// Package templates holds files built into the binary: the default email
// templates (PR-2237). A templates/emails directory on disk still replaces
// them at startup.
package templates

import "embed"

// EmailsDir is the directory of Emails that holds the *.html templates.
const EmailsDir = "emails"

// Emails are the default email templates: <name>.html with the subject on
// the first line (<!-- Subject: … -->), and _layout.html.
//
//go:embed emails/*.html
var Emails embed.FS
