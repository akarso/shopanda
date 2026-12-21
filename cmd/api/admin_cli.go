package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	adminApp "github.com/akarso/shopanda/internal/application/admin"
	adminuserApp "github.com/akarso/shopanda/internal/application/adminuser"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/db"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// Admin account commands (PR-1969). Passwords never come from a flag or an
// environment variable: an interactive no-echo prompt on a terminal, or one
// line on stdin with --password-stdin.

const (
	adminCreateUsage      = "usage: admin:create --email <email> [--name <name>] [--password-stdin]"
	adminDisableUsage     = "usage: admin:disable --email <email>"
	adminSetPasswordUsage = "usage: admin:set-password --email <email> [--password-stdin]"
)

// adminCLIUsers is the admin user service surface the commands need.
type adminCLIUsers interface {
	Create(ctx context.Context, in adminuserApp.CreateInput) (*customer.Customer, error)
	DisableByEmail(ctx context.Context, email string) (*customer.Customer, error)
	SetPasswordByEmail(ctx context.Context, email, newPassword string) error
}

// adminPasswordInput reads a password from stdin. On a terminal it prompts
// twice without echo; otherwise only --password-stdin is accepted.
type adminPasswordInput struct {
	stdin      io.Reader
	prompts    io.Writer
	isTerminal bool
	// readNoEcho reads one line from the terminal with echo off.
	readNoEcho func() (string, error)
}

func stdinPasswordInput() adminPasswordInput {
	fd := int(os.Stdin.Fd())
	reader := bufio.NewReader(os.Stdin)
	return adminPasswordInput{
		stdin:      reader,
		prompts:    os.Stderr,
		isTerminal: isTerminal(fd),
		readNoEcho: func() (string, error) { return readLineNoEcho(fd, reader) },
	}
}

func (p adminPasswordInput) read(fromStdin bool) (string, error) {
	if fromStdin {
		line, err := readOneLine(p.stdin)
		if err != nil {
			return "", fmt.Errorf("read password from stdin: %w", err)
		}
		if line == "" {
			return "", errors.New("empty password on stdin")
		}
		return line, nil
	}
	if !p.isTerminal {
		return "", errors.New("stdin is not a terminal: pipe the password and pass --password-stdin")
	}
	fmt.Fprint(p.prompts, "Password: ")
	first, err := p.readNoEcho()
	fmt.Fprintln(p.prompts)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	fmt.Fprint(p.prompts, "Repeat password: ")
	second, err := p.readNoEcho()
	fmt.Fprintln(p.prompts)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	if first != second {
		return "", errors.New("passwords do not match")
	}
	return first, nil
}

// readOneLine returns the first line without its line ending.
func readOneLine(r io.Reader) (string, error) {
	br, ok := r.(*bufio.Reader)
	if !ok {
		br = bufio.NewReader(r)
	}
	line, err := br.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

type adminCLIFlags struct {
	email         string
	name          string
	passwordStdin bool
}

func parseAdminCLIFlags(cmd, usage string, args []string, withName, withPassword bool) (adminCLIFlags, error) {
	var f adminCLIFlags
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&f.email, "email", "", "")
	if withName {
		fs.StringVar(&f.name, "name", "", "")
	}
	if withPassword {
		fs.BoolVar(&f.passwordStdin, "password-stdin", false, "")
	}
	if err := fs.Parse(args); err != nil {
		return f, fmt.Errorf("%s: %v (%s)", cmd, err, usage)
	}
	if fs.NArg() > 0 {
		return f, fmt.Errorf("%s: unexpected argument %q (%s)", cmd, fs.Arg(0), usage)
	}
	f.email = strings.TrimSpace(f.email)
	if f.email == "" {
		return f, fmt.Errorf("%s: --email is required (%s)", cmd, usage)
	}
	return f, nil
}

// splitAdminName turns "Ada King Lovelace" into "Ada", "King Lovelace".
func splitAdminName(name string) (string, string) {
	name = strings.TrimSpace(name)
	first, last, _ := strings.Cut(name, " ")
	return first, strings.TrimSpace(last)
}

func adminCreate(ctx context.Context, w io.Writer, users adminCLIUsers, pw adminPasswordInput, args []string) (*customer.Customer, error) {
	f, err := parseAdminCLIFlags("admin:create", adminCreateUsage, args, true, true)
	if err != nil {
		return nil, err
	}
	secret, err := pw.read(f.passwordStdin)
	if err != nil {
		return nil, fmt.Errorf("admin:create: %w", err)
	}
	first, last := splitAdminName(f.name)
	c, err := users.Create(ctx, adminuserApp.CreateInput{
		Email: f.email, Password: secret, FirstName: first, LastName: last, Role: customer.RoleAdmin,
	})
	if err != nil {
		return nil, fmt.Errorf("admin:create: %w", err)
	}
	return c, writeSuccessLinef(w, "Created admin %s (id %s).\n", c.Email, c.ID)
}

func adminDisable(ctx context.Context, w io.Writer, users adminCLIUsers, args []string) (*customer.Customer, error) {
	f, err := parseAdminCLIFlags("admin:disable", adminDisableUsage, args, false, false)
	if err != nil {
		return nil, err
	}
	c, err := users.DisableByEmail(ctx, f.email)
	if err != nil {
		return nil, fmt.Errorf("admin:disable: %w", err)
	}
	return c, writeSuccessLinef(w, "Disabled admin %s; its sessions are ended.\n", c.Email)
}

func adminSetPassword(ctx context.Context, w io.Writer, users adminCLIUsers, pw adminPasswordInput, args []string) (string, error) {
	f, err := parseAdminCLIFlags("admin:set-password", adminSetPasswordUsage, args, false, true)
	if err != nil {
		return "", err
	}
	secret, err := pw.read(f.passwordStdin)
	if err != nil {
		return f.email, fmt.Errorf("admin:set-password: %w", err)
	}
	if err := users.SetPasswordByEmail(ctx, f.email, secret); err != nil {
		return f.email, fmt.Errorf("admin:set-password: %w", err)
	}
	return f.email, writeSuccessLinef(w, "Password set for %s; older sessions are ended.\n", strings.ToLower(f.email))
}

func openAdminCLIUsers(cfg *config.Config) (*adminuserApp.Service, *sql.DB, error) {
	conn, err := db.Open(config.DatabaseDSN(cfg))
	if err != nil {
		return nil, nil, fmt.Errorf("database: %w", err)
	}
	repo, err := postgres.NewCustomerRepo(conn)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	return adminuserApp.NewService(repo), conn, nil
}

func adminAuditID(c *customer.Customer, fallback string) string {
	if c != nil {
		return c.ID
	}
	return strings.ToLower(strings.TrimSpace(fallback))
}

// runAdminCreate handles `app admin:create`.
func runAdminCreate(w io.Writer, cfg *config.Config, log logger.Logger, args []string) error {
	// A usage error is not an admin action: no database, no audit entry.
	if _, err := parseAdminCLIFlags("admin:create", adminCreateUsage, args, true, true); err != nil {
		return err
	}
	users, conn, err := openAdminCLIUsers(cfg)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx := context.Background()
	c, cmdErr := adminCreate(ctx, w, users, stdinPasswordInput(), args)
	auditCLIActionDetails(ctx, conn, log, adminApp.AuditAdminUserCreate, "admin_user", adminAuditID(c, ""), map[string]interface{}{"via": "cli", "role": string(customer.RoleAdmin)}, cmdErr)
	return cmdErr
}

// runAdminDisable handles `app admin:disable`.
func runAdminDisable(w io.Writer, cfg *config.Config, log logger.Logger, args []string) error {
	if _, err := parseAdminCLIFlags("admin:disable", adminDisableUsage, args, false, false); err != nil {
		return err
	}
	users, conn, err := openAdminCLIUsers(cfg)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx := context.Background()
	c, cmdErr := adminDisable(ctx, w, users, args)
	auditCLIActionDetails(ctx, conn, log, adminApp.AuditAdminUserUpdate, "admin_user", adminAuditID(c, ""), map[string]interface{}{"via": "cli", "status": string(customer.StatusDisabled)}, cmdErr)
	return cmdErr
}

// runAdminSetPassword handles `app admin:set-password`.
func runAdminSetPassword(w io.Writer, cfg *config.Config, log logger.Logger, args []string) error {
	if _, err := parseAdminCLIFlags("admin:set-password", adminSetPasswordUsage, args, false, true); err != nil {
		return err
	}
	users, conn, err := openAdminCLIUsers(cfg)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx := context.Background()
	email, cmdErr := adminSetPassword(ctx, w, users, stdinPasswordInput(), args)
	auditCLIActionDetails(ctx, conn, log, adminApp.AuditAdminUserResetPassword, "admin_user", adminAuditID(nil, email), map[string]interface{}{"via": "cli"}, cmdErr)
	return cmdErr
}
