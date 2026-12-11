package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	adminuserApp "github.com/akarso/shopanda/internal/application/adminuser"
	"github.com/akarso/shopanda/internal/domain/customer"
)

type fakeAdminCLIUsers struct {
	created     *adminuserApp.CreateInput
	disabled    string
	passwordFor string
	password    string
}

func (f *fakeAdminCLIUsers) Create(_ context.Context, in adminuserApp.CreateInput) (*customer.Customer, error) {
	f.created = &in
	return &customer.Customer{ID: "u-new", Email: strings.ToLower(in.Email), Role: in.Role}, nil
}

func (f *fakeAdminCLIUsers) DisableByEmail(_ context.Context, email string) (*customer.Customer, error) {
	f.disabled = email
	return &customer.Customer{ID: "u-2", Email: email, Status: customer.StatusDisabled}, nil
}

func (f *fakeAdminCLIUsers) SetPasswordByEmail(_ context.Context, email, pw string) error {
	f.passwordFor, f.password = email, pw
	return nil
}

func pipedPassword(input string) adminPasswordInput {
	return adminPasswordInput{stdin: strings.NewReader(input), prompts: &bytes.Buffer{}}
}

func ttyPassword(lines ...string) (adminPasswordInput, *bytes.Buffer) {
	prompts := &bytes.Buffer{}
	i := 0
	return adminPasswordInput{
		prompts:    prompts,
		isTerminal: true,
		readNoEcho: func() (string, error) {
			if i >= len(lines) {
				return "", errors.New("no more input")
			}
			i++
			return lines[i-1], nil
		},
	}, prompts
}

func TestAdminCreate_PasswordStdin(t *testing.T) {
	users := &fakeAdminCLIUsers{}
	var out bytes.Buffer
	c, err := adminCreate(context.Background(), &out, users, pipedPassword("s3cret-pass\nignored\n"),
		[]string{"--email", "Ops@Example.com", "--name", "Ada King Lovelace", "--password-stdin"})
	if err != nil {
		t.Fatalf("adminCreate: %v", err)
	}
	in := users.created
	if in == nil || in.Password != "s3cret-pass" || in.Role != customer.RoleAdmin || in.FirstName != "Ada" || in.LastName != "King Lovelace" {
		t.Fatalf("create input = %+v", in)
	}
	if c.ID != "u-new" || !strings.Contains(out.String(), "Created admin ops@example.com") {
		t.Fatalf("output = %q", out.String())
	}
	if strings.Contains(out.String(), "s3cret-pass") {
		t.Fatal("password echoed to output")
	}
}

func TestAdminCreate_NoTerminalNeedsPasswordStdin(t *testing.T) {
	users := &fakeAdminCLIUsers{}
	_, err := adminCreate(context.Background(), &bytes.Buffer{}, users, pipedPassword("pw\n"), []string{"--email", "a@example.com"})
	if err == nil || !strings.Contains(err.Error(), "--password-stdin") {
		t.Fatalf("err = %v, want hint to use --password-stdin", err)
	}
	if users.created != nil {
		t.Fatal("created without a password")
	}
}

func TestAdminCreate_RejectsPasswordFlag(t *testing.T) {
	_, err := adminCreate(context.Background(), &bytes.Buffer{}, &fakeAdminCLIUsers{}, pipedPassword(""), []string{"--email", "a@example.com", "--password", "x"})
	if err == nil {
		t.Fatal("expected --password flag to be refused")
	}
}

func TestAdminSetPassword_TerminalPromptsTwice(t *testing.T) {
	users := &fakeAdminCLIUsers{}
	pw, prompts := ttyPassword("longenough1", "longenough1")
	if _, err := adminSetPassword(context.Background(), &bytes.Buffer{}, users, pw, []string{"--email", "a@example.com"}); err != nil {
		t.Fatalf("adminSetPassword: %v", err)
	}
	if users.passwordFor != "a@example.com" || users.password != "longenough1" {
		t.Fatalf("set password = %q for %q", users.password, users.passwordFor)
	}
	if !strings.Contains(prompts.String(), "Password: ") || !strings.Contains(prompts.String(), "Repeat password: ") {
		t.Fatalf("prompts = %q", prompts.String())
	}
}

func TestAdminSetPassword_TerminalMismatch(t *testing.T) {
	users := &fakeAdminCLIUsers{}
	pw, _ := ttyPassword("longenough1", "different22")
	_, err := adminSetPassword(context.Background(), &bytes.Buffer{}, users, pw, []string{"--email", "a@example.com"})
	if err == nil || !strings.Contains(err.Error(), "do not match") {
		t.Fatalf("err = %v, want mismatch", err)
	}
	if users.passwordFor != "" {
		t.Fatal("password set despite mismatch")
	}
}

func TestAdminSetPassword_EmptyStdin(t *testing.T) {
	_, err := adminSetPassword(context.Background(), &bytes.Buffer{}, &fakeAdminCLIUsers{}, pipedPassword(""), []string{"--email", "a@example.com", "--password-stdin"})
	if err == nil || !strings.Contains(err.Error(), "empty password") {
		t.Fatalf("err = %v, want empty password", err)
	}
}

func TestAdminDisable(t *testing.T) {
	users := &fakeAdminCLIUsers{}
	var out bytes.Buffer
	if _, err := adminDisable(context.Background(), &out, users, []string{"--email", "m@example.com"}); err != nil {
		t.Fatalf("adminDisable: %v", err)
	}
	if users.disabled != "m@example.com" || !strings.Contains(out.String(), "Disabled admin m@example.com") {
		t.Fatalf("disabled = %q, out = %q", users.disabled, out.String())
	}
	if _, err := adminDisable(context.Background(), &out, users, nil); err == nil || !strings.Contains(err.Error(), "--email is required") {
		t.Fatalf("err = %v, want --email required", err)
	}
}
