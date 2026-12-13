package main

import (
	"database/sql"

	"github.com/akarso/shopanda/internal/application/backinstock"
	inventoryApp "github.com/akarso/shopanda/internal/application/inventory"
	"github.com/akarso/shopanda/internal/application/storeidentity"
	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/jwt"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// backInStockDeps are the shared parts both processes already built.
type backInStockDeps struct {
	Conn      *sql.DB
	Cfg       *config.Config
	Log       logger.Logger
	Queue     jobs.Queue
	Templates *mail.Templates
	Layout    mail.Layout
	Stores    store.StoreRepository
	Brand     storeidentity.EmailBrandSource
}

// newBackInStockService wires the back-in-stock alerts (PR-1984). Links are
// signed with the JWT secret key material (same as MFA).
func newBackInStockService(d backInStockDeps) (*backinstock.Service, *postgres.BackInStockRepo, error) {
	repo, err := postgres.NewBackInStockRepo(d.Conn)
	if err != nil {
		return nil, nil, err
	}
	settings, err := postgres.NewProductStockSettingsRepo(d.Conn)
	if err != nil {
		return nil, nil, err
	}
	products, err := postgres.NewProductRepo(d.Conn)
	if err != nil {
		return nil, nil, err
	}
	customers, err := postgres.NewCustomerRepo(d.Conn)
	if err != nil {
		return nil, nil, err
	}
	emailTemplates, err := postgres.NewEmailTemplateRepo(d.Conn)
	if err != nil {
		return nil, nil, err
	}
	key, err := jwt.ParseSecret(d.Cfg.Auth.JWTSecret)
	if err != nil {
		return nil, nil, err
	}
	svc := backinstock.New(backinstock.Config{
		Repo:         repo,
		Offers:       inventoryApp.NewStockRules(postgres.NewConfigRepo(d.Conn), settings),
		Products:     products,
		Customers:    customers,
		Queue:        d.Queue,
		Templates:    d.Templates,
		Layout:       d.Layout,
		Overrides:    mail.RepoOverrideSource{Repo: emailTemplates},
		ResolveStore: defaultStoreIDAndLocale(d.Stores),
		Brand:        d.Brand,
		StoreURL:     d.Cfg.Server.PublicBaseURL,
		Secret:       string(key),
		Log:          d.Log,
	})
	return svc, repo, nil
}
