// Package backinstock runs back-in-stock reminders (PR-1984): a shopper
// asks for one email about a product with no stock; when the product has
// stock again the email goes out through the job queue.
package backinstock

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// JobTypeEmailSend matches notification.JobTypeEmailSend (kept local so
// this package does not import the notification service).
const JobTypeEmailSend = "email.send"

// MaxSignupsPerHour caps sign-ups per email address in one hour.
const MaxSignupsPerHour = 5

// claimBatch is how many subscriptions one claim marks notified.
const claimBatch = 50

// maxClaimRounds bounds one NotifyReady run; the scheduled scan picks up
// the rest.
const maxClaimRounds = 20

// OfferChecker tells whether a product offers the reminder
// (appinventory.StockRules).
type OfferChecker interface {
	BackInStockOffered(ctx context.Context, productID string) (bool, error)
}

// ProductReader loads a product (catalog.ProductRepository).
type ProductReader interface {
	FindByID(ctx context.Context, id string) (*catalog.Product, error)
}

// CustomerReader loads a customer (customer.CustomerRepository).
type CustomerReader interface {
	FindByID(ctx context.Context, id string) (*customer.Customer, error)
}

// Brand fills store name, address and logo for emails of one store.
type Brand interface {
	BrandStoreEmailData(ctx context.Context, storeID, storeURL string) mail.EmailData
}

// Config wires a Service. Repo, Offers, Products, Queue, Templates and Log
// are required. StoreURL must be an absolute http(s) URL for links to work.
type Config struct {
	Repo      inventory.BackInStockRepository
	Offers    OfferChecker
	Products  ProductReader
	Customers CustomerReader
	Queue     jobs.Queue
	Templates *mail.Templates
	Layout    mail.Layout
	Overrides mail.OverrideSource
	// ResolveStore returns the store id and its language for a sign-up's
	// store; an empty or unknown id resolves to the default store. Nil uses
	// the builtin/file template and no store branding.
	ResolveStore func(ctx context.Context, storeID string) (resolvedID, locale string, err error)
	Brand        Brand
	StoreURL     string
	Secret       string
	Log          logger.Logger
	Now          func() time.Time
}

// Service handles sign-up, confirmation, unsubscribe and sending.
type Service struct {
	cfg    Config
	tokens tokenSigner
}

// New returns a Service.
func New(cfg Config) *Service {
	if cfg.Repo == nil || cfg.Offers == nil || cfg.Products == nil || cfg.Queue == nil || cfg.Templates == nil || cfg.Log == nil {
		panic("backinstock.New: repo, offers, products, queue, templates and log are required")
	}
	if strings.TrimSpace(cfg.Secret) == "" {
		panic("backinstock.New: secret is required")
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	cfg.StoreURL = strings.TrimRight(strings.TrimSpace(cfg.StoreURL), "/")
	return &Service{cfg: cfg, tokens: newTokenSigner(cfg.Secret)}
}

// SubscribeInput is one sign-up. CustomerID set means a signed-in shopper:
// the account email is used and no confirmation is needed. A guest gives
// Email and must accept ConsentText. StoreID and Language are the store
// and page language of the sign-up; its emails use them.
type SubscribeInput struct {
	ProductID   string
	CustomerID  string
	StoreID     string
	Language    string
	Email       string
	Consent     bool
	ConsentText string
}

// Offered reports whether the product offers the reminder. Errors count as
// not offered.
func (s *Service) Offered(ctx context.Context, productID string) bool {
	ok, err := s.cfg.Offers.BackInStockOffered(ctx, productID)
	return err == nil && ok
}

// Subscribe records a sign-up and returns its status: confirmed (signed-in,
// or already confirmed) or pending (a guest must click the emailed link).
func (s *Service) Subscribe(ctx context.Context, in SubscribeInput) (inventory.SubscriptionStatus, error) {
	product, err := s.cfg.Products.FindByID(ctx, strings.TrimSpace(in.ProductID))
	if err != nil {
		return "", err
	}
	if product == nil || product.Status != catalog.StatusActive {
		return "", apperror.NotFound("product not found")
	}
	offered, err := s.cfg.Offers.BackInStockOffered(ctx, product.ID)
	if err != nil {
		return "", err
	}
	if !offered {
		return "", apperror.Validation("Back-in-stock alerts are not available for this product.")
	}
	now := s.cfg.Now()
	sub := inventory.BackInStockSubscription{
		ID:        id.New(),
		ProductID: product.ID,
		StoreID:   strings.TrimSpace(in.StoreID),
		Language:  translation.PrimaryLanguage(in.Language),
		Status:    inventory.SubscriptionPending,
		CreatedAt: now,
	}
	if in.CustomerID != "" {
		if s.cfg.Customers == nil {
			return "", apperror.Unavailable("customer lookup is not configured")
		}
		cust, err := s.cfg.Customers.FindByID(ctx, in.CustomerID)
		if err != nil {
			return "", err
		}
		if cust == nil {
			return "", apperror.Unauthorized("sign in again")
		}
		email, err := inventory.NormalizeSubscriptionEmail(cust.Email)
		if err != nil {
			return "", apperror.Validation(err.Error())
		}
		sub.Email, sub.CustomerID = email, cust.ID
		sub.Status = inventory.SubscriptionConfirmed
		sub.ConfirmedAt = &now
		sub.ConsentText = "Signed-in request from the product page."
	} else {
		email, err := inventory.NormalizeSubscriptionEmail(in.Email)
		if err != nil {
			return "", apperror.Validation(err.Error())
		}
		if !in.Consent {
			return "", apperror.Validation("Please agree to receive the email.")
		}
		sub.Email = email
		sub.ConsentText = truncate(strings.TrimSpace(in.ConsentText), inventory.MaxConsentTextLen)
	}
	n, err := s.cfg.Repo.CountBackInStockSince(ctx, sub.Email, now.Add(-time.Hour))
	if err != nil {
		return "", err
	}
	if n >= MaxSignupsPerHour {
		return "", apperror.RateLimited("Too many alert requests for this address. Try again later.")
	}
	existing, err := s.cfg.Repo.CreateBackInStockSubscription(ctx, sub)
	if err != nil {
		return "", err
	}
	if existing != nil {
		if existing.Status == inventory.SubscriptionPending && sub.Status == inventory.SubscriptionConfirmed {
			if _, err := s.cfg.Repo.ConfirmBackInStockSubscription(ctx, existing.ID, now); err != nil {
				return "", err
			}
			s.enqueueNotify(ctx, product.ID)
			return inventory.SubscriptionConfirmed, nil
		}
		// No new confirmation email for an open sign-up (no resend loop).
		return existing.Status, nil
	}
	if sub.Status == inventory.SubscriptionConfirmed {
		s.enqueueNotify(ctx, product.ID)
		return sub.Status, nil
	}
	if err := s.sendConfirmation(ctx, sub, product); err != nil {
		// Close the row so the shopper can sign up again.
		if _, uerr := s.cfg.Repo.UnsubscribeBackInStock(context.WithoutCancel(ctx), sub.ID, now); uerr != nil {
			s.cfg.Log.Error("back_in_stock.close_failed", uerr, map[string]interface{}{"subscription_id": sub.ID})
		}
		return "", err
	}
	return sub.Status, nil
}

// Confirm handles the guest's confirmation link. Confirming twice is fine.
func (s *Service) Confirm(ctx context.Context, token string) error {
	subID, err := s.tokens.verify(token, purposeConfirm, s.cfg.Now())
	if err != nil {
		return apperror.Validation("This link is invalid or has expired.")
	}
	ok, err := s.cfg.Repo.ConfirmBackInStockSubscription(ctx, subID, s.cfg.Now())
	if err != nil {
		return err
	}
	sub, err := s.cfg.Repo.FindBackInStockSubscription(ctx, subID)
	if err != nil {
		return err
	}
	if sub == nil {
		return apperror.Validation("This link is invalid or has expired.")
	}
	if !ok && sub.Status != inventory.SubscriptionConfirmed && sub.Status != inventory.SubscriptionNotified {
		return apperror.Validation("This alert was cancelled.")
	}
	// The product may already be back: send without waiting for the scan.
	s.enqueueNotify(ctx, sub.ProductID)
	return nil
}

// Unsubscribe handles the link in an email. Unsubscribing twice is fine.
func (s *Service) Unsubscribe(ctx context.Context, token string) error {
	subID, err := s.tokens.verify(token, purposeUnsubscribe, s.cfg.Now())
	if err != nil {
		return apperror.Validation("This link is invalid.")
	}
	if _, err := s.cfg.Repo.UnsubscribeBackInStock(ctx, subID, s.cfg.Now()); err != nil {
		return err
	}
	sub, err := s.cfg.Repo.FindBackInStockSubscription(ctx, subID)
	if err != nil {
		return err
	}
	if sub == nil {
		return apperror.Validation("This link is invalid.")
	}
	return nil
}

// Waiting counts a product's open subscriptions (admin).
func (s *Service) Waiting(ctx context.Context, productID string) (inventory.BackInStockWaiting, error) {
	return s.cfg.Repo.CountBackInStockWaiting(ctx, productID)
}

// NotifyReady sends one email per confirmed subscription whose product has
// stock again (productID "" = every product). Each subscription is claimed
// (marked notified) before its email is queued under a stable job id, so a
// rerun never sends twice; a queue failure puts the claim back.
func (s *Service) NotifyReady(ctx context.Context, productID string) (int, error) {
	base, err := absoluteStoreURL(s.cfg.StoreURL)
	if err != nil {
		return 0, err
	}
	products := map[string]*catalog.Product{}
	sent := 0
	var firstErr error
	for round := 0; round < maxClaimRounds; round++ {
		claimed, err := s.cfg.Repo.ClaimBackInStockReady(ctx, productID, claimBatch, s.cfg.Now())
		if err != nil {
			return sent, err
		}
		for _, sub := range claimed {
			if err := s.sendNotify(ctx, sub, base, products); err != nil {
				s.cfg.Log.Error("back_in_stock.notify_failed", err, map[string]interface{}{
					"subscription_id": sub.ID, "product_id": sub.ProductID,
				})
				if rerr := s.cfg.Repo.ReleaseBackInStockClaim(context.WithoutCancel(ctx), sub.ID); rerr != nil {
					s.cfg.Log.Error("back_in_stock.release_failed", rerr, map[string]interface{}{"subscription_id": sub.ID})
				}
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			sent++
		}
		if len(claimed) < claimBatch || firstErr != nil {
			break
		}
	}
	if sent > 0 {
		s.cfg.Log.Info("back_in_stock.notified", map[string]interface{}{"product_id": productID, "sent": sent})
	}
	return sent, firstErr
}

func (s *Service) sendNotify(ctx context.Context, sub inventory.BackInStockSubscription, base string, cache map[string]*catalog.Product) error {
	product, ok := cache[sub.ProductID]
	if !ok {
		p, err := s.cfg.Products.FindByID(ctx, sub.ProductID)
		if err != nil {
			return err
		}
		cache[sub.ProductID] = p
		product = p
	}
	if product == nil {
		return fmt.Errorf("back in stock: product %s not found", sub.ProductID)
	}
	unsubscribeURL := base + "/back-in-stock/unsubscribe?token=" + url.QueryEscape(s.tokens.sign(sub.ID, purposeUnsubscribe, time.Time{}))
	msg, err := s.render(ctx, TemplateNotify, sub, base, map[string]interface{}{
		"ProductName":    product.Name,
		"ProductURL":     base + "/products/" + url.PathEscape(product.Slug),
		"UnsubscribeURL": unsubscribeURL,
	})
	if err != nil {
		return err
	}
	// An edited template must still let the shopper leave.
	if !strings.Contains(msg.Body, unsubscribeURL) && !strings.Contains(msg.Body, strings.ReplaceAll(unsubscribeURL, "&", "&amp;")) {
		msg.Body += `<p style="color: #999999; font-size: 13px;"><a href="` + htmlAttr(unsubscribeURL) + `">Unsubscribe</a></p>`
	}
	return s.enqueueEmail(ctx, msg, stableJobID("back_in_stock.notify:"+sub.ID))
}

func (s *Service) sendConfirmation(ctx context.Context, sub inventory.BackInStockSubscription, product *catalog.Product) error {
	base, err := absoluteStoreURL(s.cfg.StoreURL)
	if err != nil {
		return err
	}
	confirmURL := base + "/back-in-stock/confirm?token=" + url.QueryEscape(s.tokens.sign(sub.ID, purposeConfirm, s.cfg.Now().Add(ConfirmTokenTTL)))
	unsubscribeURL := base + "/back-in-stock/unsubscribe?token=" + url.QueryEscape(s.tokens.sign(sub.ID, purposeUnsubscribe, time.Time{}))
	msg, err := s.render(ctx, TemplateConfirm, sub, base, map[string]interface{}{
		"ProductName":    product.Name,
		"ConfirmURL":     confirmURL,
		"UnsubscribeURL": unsubscribeURL,
		"ExpiresIn":      ConfirmTokenTTL,
	})
	if err != nil {
		return err
	}
	return s.enqueueEmail(ctx, msg, stableJobID("back_in_stock.confirm:"+sub.ID))
}

// render uses the sign-up's store (the default store when it has none or
// it was deleted) and the sign-up's language, else that store's language.
func (s *Service) render(ctx context.Context, name string, sub inventory.BackInStockSubscription, base string, data map[string]interface{}) (mail.Message, error) {
	storeID, locale := "", ""
	if s.cfg.ResolveStore != nil {
		var err error
		storeID, locale, err = s.cfg.ResolveStore(ctx, sub.StoreID)
		if err != nil {
			return mail.Message{}, fmt.Errorf("back in stock: resolve store: %w", err)
		}
	}
	if lang := translation.PrimaryLanguage(sub.Language); lang != "" {
		locale = lang
	}
	ed := mail.EmailData{StoreURL: base}
	if s.cfg.Brand != nil {
		ed = s.cfg.Brand.BrandStoreEmailData(ctx, storeID, base)
		ed.StoreURL = base
	}
	// A link lifetime is worded in the email's language (PR-2237).
	if ttl, ok := data["ExpiresIn"].(time.Duration); ok {
		data["ExpiresIn"] = s.cfg.Templates.Tn(locale, "{count} hour", int(ttl/time.Hour))
	}
	ed.Data = data
	res, err := mail.RenderWithOverrides(ctx, s.cfg.Templates, s.cfg.Overrides, storeID, name, locale, sub.Email, ed)
	if err != nil {
		return mail.Message{}, fmt.Errorf("back in stock: render %s: %w", name, err)
	}
	msg, err := mail.ApplyLayout(s.cfg.Layout, res.Message, ed)
	if err != nil {
		return mail.Message{}, fmt.Errorf("back in stock: layout %s: %w", name, err)
	}
	return msg, nil
}

func (s *Service) enqueueEmail(ctx context.Context, msg mail.Message, jobID string) error {
	job, err := jobs.NewJob(jobID, JobTypeEmailSend, map[string]interface{}{
		"to":      msg.To,
		"subject": msg.Subject,
		"body":    msg.Body,
	})
	if err != nil {
		return err
	}
	if err := s.cfg.Queue.Enqueue(ctx, job); err != nil {
		if apperror.Is(err, apperror.CodeConflict) {
			return nil // already queued under this id
		}
		return err
	}
	return nil
}

func (s *Service) enqueueNotify(ctx context.Context, productID string) {
	enqueueNotify(ctx, s.cfg.Queue, s.cfg.Log, productID)
}

// stableJobID is a UUID v5-shaped id from key (same scheme as cart recovery).
func stableJobID(key string) string {
	sum := sha1.Sum([]byte("shopanda.email." + key))
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

func absoluteStoreURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if raw == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("back in stock: server.public_base_url must be an absolute http(s) URL")
	}
	return strings.TrimRight(raw, "/"), nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func htmlAttr(s string) string {
	return strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;").Replace(s)
}
