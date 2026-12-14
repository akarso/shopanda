package backinstock_test

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/backinstock"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type memRepo struct {
	subs    map[string]*inventory.BackInStockSubscription
	order   []string
	inStock map[string]bool
}

func newMemRepo() *memRepo {
	return &memRepo{subs: map[string]*inventory.BackInStockSubscription{}, inStock: map[string]bool{}}
}

func (m *memRepo) CreateBackInStockSubscription(_ context.Context, s inventory.BackInStockSubscription) (*inventory.BackInStockSubscription, error) {
	for _, sid := range m.order {
		o := m.subs[sid]
		if o.ProductID == s.ProductID && o.Email == s.Email && (o.Status == inventory.SubscriptionPending || o.Status == inventory.SubscriptionConfirmed) {
			c := *o
			return &c, nil
		}
	}
	c := s
	m.subs[s.ID] = &c
	m.order = append(m.order, s.ID)
	return nil, nil
}
func (m *memRepo) FindBackInStockSubscription(_ context.Context, id string) (*inventory.BackInStockSubscription, error) {
	if s, ok := m.subs[id]; ok {
		c := *s
		return &c, nil
	}
	return nil, nil
}
func (m *memRepo) move(id string, from []inventory.SubscriptionStatus, to inventory.SubscriptionStatus) bool {
	s, ok := m.subs[id]
	if !ok {
		return false
	}
	for _, f := range from {
		if s.Status == f {
			s.Status = to
			return true
		}
	}
	return false
}
func (m *memRepo) ConfirmBackInStockSubscription(_ context.Context, id string, _ time.Time) (bool, error) {
	return m.move(id, []inventory.SubscriptionStatus{inventory.SubscriptionPending}, inventory.SubscriptionConfirmed), nil
}
func (m *memRepo) UnsubscribeBackInStock(_ context.Context, id string, _ time.Time) (bool, error) {
	return m.move(id, []inventory.SubscriptionStatus{inventory.SubscriptionPending, inventory.SubscriptionConfirmed}, inventory.SubscriptionUnsubscribed), nil
}
func (m *memRepo) ClaimBackInStockReady(_ context.Context, pid string, limit int, _ time.Time) ([]inventory.BackInStockSubscription, error) {
	var out []inventory.BackInStockSubscription
	for _, sid := range m.order {
		s := m.subs[sid]
		if len(out) >= limit || s.Status != inventory.SubscriptionConfirmed || !m.inStock[s.ProductID] || (pid != "" && s.ProductID != pid) {
			continue
		}
		s.Status = inventory.SubscriptionNotified
		out = append(out, *s)
	}
	return out, nil
}
func (m *memRepo) ReleaseBackInStockClaim(_ context.Context, id string) error {
	m.move(id, []inventory.SubscriptionStatus{inventory.SubscriptionNotified}, inventory.SubscriptionConfirmed)
	return nil
}
func (m *memRepo) CountBackInStockWaiting(_ context.Context, pid string) (inventory.BackInStockWaiting, error) {
	var w inventory.BackInStockWaiting
	for _, s := range m.subs {
		if s.ProductID != pid {
			continue
		}
		switch s.Status {
		case inventory.SubscriptionConfirmed:
			w.Confirmed++
		case inventory.SubscriptionPending:
			w.Pending++
		}
	}
	return w, nil
}
func (m *memRepo) CountBackInStockSince(_ context.Context, email string, _ time.Time) (int, error) {
	n := 0
	for _, s := range m.subs {
		if s.Email == email {
			n++
		}
	}
	return n, nil
}

type offers map[string]bool

func (o offers) BackInStockOffered(_ context.Context, pid string) (bool, error) { return o[pid], nil }

type products map[string]*catalog.Product

func (p products) FindByID(_ context.Context, id string) (*catalog.Product, error) { return p[id], nil }

type customers map[string]*customer.Customer

func (c customers) FindByID(_ context.Context, id string) (*customer.Customer, error) {
	return c[id], nil
}

type queue struct {
	jobs    []jobs.Job
	ids     map[string]bool
	failing bool
}

func (q *queue) Enqueue(_ context.Context, j jobs.Job) error {
	if q.failing {
		return errors.New("queue down")
	}
	if q.ids == nil {
		q.ids = map[string]bool{}
	}
	if q.ids[j.ID] {
		return apperror.Conflict("duplicate job")
	}
	q.ids[j.ID] = true
	q.jobs = append(q.jobs, j)
	return nil
}
func (q *queue) Dequeue(context.Context) (*jobs.Job, error)                        { return nil, nil }
func (q *queue) Complete(context.Context, string, int) error                       { return nil }
func (q *queue) Fail(context.Context, string, int, error) error                    { return nil }
func (q *queue) Requeue(context.Context, string, int, ...jobs.RequeueOption) error { return nil }

func (q *queue) ofType(t string) []jobs.Job {
	var out []jobs.Job
	for _, j := range q.jobs {
		if j.Type == t {
			out = append(out, j)
		}
	}
	return out
}

type overrideSrc map[string][2]string

func (o overrideSrc) Get(_ context.Context, _, name, _ string) (string, string, error) {
	if v, ok := o[name]; ok {
		return v[0], v[1], nil
	}
	return "", "", nil
}

type fixture struct {
	svc  *backinstock.Service
	repo *memRepo
	q    *queue
	now  time.Time
}

func newFixture(t *testing.T, opts ...func(*backinstock.Config)) *fixture {
	t.Helper()
	tpl := mail.NewTemplates()
	backinstock.RegisterTemplates(tpl)
	f := &fixture{repo: newMemRepo(), q: &queue{}, now: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)}
	cfg := backinstock.Config{
		Repo:      f.repo,
		Offers:    offers{"p1": true},
		Products:  products{"p1": {ID: "p1", Name: "Blue Mug", Slug: "blue-mug", Status: catalog.StatusActive}},
		Customers: customers{"c1": {ID: "c1", Email: "Ada@Example.test"}},
		Queue:     f.q,
		Templates: tpl,
		StoreURL:  "https://shop.example",
		Secret:    "s3cret",
		Log:       logger.New("error"),
		Now:       func() time.Time { return f.now },
	}
	for _, o := range opts {
		o(&cfg)
	}
	f.svc = backinstock.New(cfg)
	return f
}

var tokenRE = regexp.MustCompile(`token=([^"&<]+)`)

func linkToken(t *testing.T, body, path string) string {
	t.Helper()
	i := strings.Index(body, path)
	if i < 0 {
		t.Fatalf("no %s link in %s", path, body)
	}
	m := tokenRE.FindStringSubmatch(body[i:])
	if m == nil {
		t.Fatalf("no token after %s", path)
	}
	tok, err := url.QueryUnescape(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestSubscribe_GuestDoubleOptIn(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.Subscribe(ctx, backinstock.SubscribeInput{ProductID: "p1", Email: "guest@example.test"}); !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("no consent: err = %v, want validation", err)
	}
	status, err := f.svc.Subscribe(ctx, backinstock.SubscribeInput{ProductID: "p1", Email: " Guest@Example.test ", Consent: true, ConsentText: "Email me once."})
	if err != nil || status != inventory.SubscriptionPending {
		t.Fatalf("subscribe = %q, %v", status, err)
	}
	emails := f.q.ofType(backinstock.JobTypeEmailSend)
	if len(emails) != 1 || emails[0].Payload["to"] != "guest@example.test" {
		t.Fatalf("confirmation emails = %+v", emails)
	}
	body := emails[0].Payload["body"].(string)
	confirmTok := linkToken(t, body, "/back-in-stock/confirm")

	// Second sign-up while pending: no second email.
	if status, _ := f.svc.Subscribe(ctx, backinstock.SubscribeInput{ProductID: "p1", Email: "guest@example.test", Consent: true}); status != inventory.SubscriptionPending {
		t.Fatalf("repeat status = %q", status)
	}
	if n := len(f.q.ofType(backinstock.JobTypeEmailSend)); n != 1 {
		t.Fatalf("repeat sent %d emails", n)
	}
	if err := f.svc.Confirm(ctx, confirmTok+"x"); err == nil {
		t.Fatal("tampered token accepted")
	}
	if err := f.svc.Confirm(ctx, confirmTok); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if err := f.svc.Confirm(ctx, confirmTok); err != nil {
		t.Fatalf("confirm twice: %v", err)
	}
	if w, _ := f.svc.Waiting(ctx, "p1"); w.Confirmed != 1 {
		t.Fatalf("waiting = %+v", w)
	}
	if len(f.q.ofType(backinstock.NotifyJobType)) == 0 {
		t.Fatal("confirm should queue a notify job")
	}
}

func TestConfirm_Expired(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.Subscribe(ctx, backinstock.SubscribeInput{ProductID: "p1", Email: "g@example.test", Consent: true}); err != nil {
		t.Fatal(err)
	}
	tok := linkToken(t, f.q.ofType(backinstock.JobTypeEmailSend)[0].Payload["body"].(string), "/back-in-stock/confirm")
	f.now = f.now.Add(backinstock.ConfirmTokenTTL + time.Minute)
	if err := f.svc.Confirm(ctx, tok); err == nil {
		t.Fatal("expired token accepted")
	}
}

func TestSubscribe_SignedInOneClickAndRules(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	status, err := f.svc.Subscribe(ctx, backinstock.SubscribeInput{ProductID: "p1", CustomerID: "c1"})
	if err != nil || status != inventory.SubscriptionConfirmed {
		t.Fatalf("signed in = %q, %v", status, err)
	}
	if n := len(f.q.ofType(backinstock.JobTypeEmailSend)); n != 0 {
		t.Fatalf("signed in sent %d confirmation emails", n)
	}
	if _, err := f.svc.Subscribe(ctx, backinstock.SubscribeInput{ProductID: "p2", Email: "x@example.test", Consent: true}); !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("unknown product: %v", err)
	}
	f2 := newFixture(t, func(c *backinstock.Config) { c.Offers = offers{} })
	if _, err := f2.svc.Subscribe(ctx, backinstock.SubscribeInput{ProductID: "p1", Email: "x@example.test", Consent: true}); !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("not offered: %v", err)
	}
	f3 := newFixture(t)
	for i := 0; i < backinstock.MaxSignupsPerHour; i++ {
		f3.repo.subs[string(rune('a'+i))] = &inventory.BackInStockSubscription{ID: string(rune('a' + i)), Email: "spam@example.test", Status: inventory.SubscriptionNotified}
	}
	if _, err := f3.svc.Subscribe(ctx, backinstock.SubscribeInput{ProductID: "p1", Email: "spam@example.test", Consent: true}); !apperror.Is(err, apperror.CodeRateLimited) {
		t.Fatalf("rate limit: %v", err)
	}
}

func TestNotifyReady_OncePerSubscription(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.Subscribe(ctx, backinstock.SubscribeInput{ProductID: "p1", CustomerID: "c1"}); err != nil {
		t.Fatal(err)
	}
	if sent, _ := f.svc.NotifyReady(ctx, ""); sent != 0 {
		t.Fatalf("no stock: sent %d", sent)
	}
	f.repo.inStock["p1"] = true
	f.q.failing = true
	if _, err := f.svc.NotifyReady(ctx, "p1"); err == nil {
		t.Fatal("queue down: want error")
	}
	if w, _ := f.svc.Waiting(ctx, "p1"); w.Confirmed != 1 {
		t.Fatalf("claim not released: %+v", w)
	}
	f.q.failing = false
	if sent, err := f.svc.NotifyReady(ctx, "p1"); err != nil || sent != 1 {
		t.Fatalf("sent = %d, %v", sent, err)
	}
	if sent, _ := f.svc.NotifyReady(ctx, ""); sent != 0 {
		t.Fatalf("second run sent %d", sent)
	}
	emails := f.q.ofType(backinstock.JobTypeEmailSend)
	if len(emails) != 1 {
		t.Fatalf("emails = %d", len(emails))
	}
	body := emails[0].Payload["body"].(string)
	if emails[0].Payload["to"] != "ada@example.test" || !strings.Contains(body, "https://shop.example/products/blue-mug") {
		t.Fatalf("email = %+v", emails[0].Payload)
	}
	unsub := linkToken(t, body, "/back-in-stock/unsubscribe")
	if err := f.svc.Unsubscribe(ctx, unsub); err != nil {
		t.Fatalf("unsubscribe after notify: %v", err)
	}
}

func TestNotify_EditedTemplateKeepsUnsubscribe(t *testing.T) {
	f := newFixture(t, func(c *backinstock.Config) {
		c.Overrides = overrideSrc{backinstock.TemplateNotify: {"Back!", "<p>{{.Data.ProductName}} is back</p>"}}
		c.ResolveStore = func(context.Context, string) (string, string, error) { return "store-1", "en", nil }
	})
	ctx := context.Background()
	if _, err := f.svc.Subscribe(ctx, backinstock.SubscribeInput{ProductID: "p1", CustomerID: "c1"}); err != nil {
		t.Fatal(err)
	}
	f.repo.inStock["p1"] = true
	if _, err := f.svc.NotifyReady(ctx, ""); err != nil {
		t.Fatal(err)
	}
	body := f.q.ofType(backinstock.JobTypeEmailSend)[0].Payload["body"].(string)
	if !strings.Contains(body, "Blue Mug is back") || !strings.Contains(body, "/back-in-stock/unsubscribe?token=") {
		t.Fatalf("body = %s", body)
	}
}

func TestStockSubscriber_QueuesOnlyWhenWaiting(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	sub := backinstock.NewStockSubscriber(f.repo, f.q, logger.New("error"))
	evt := inventoryEvent("p1")
	if err := sub.HandleStockUpdated(ctx, evt); err != nil {
		t.Fatal(err)
	}
	if n := len(f.q.ofType(backinstock.NotifyJobType)); n != 0 {
		t.Fatalf("nobody waiting: queued %d", n)
	}
	if _, err := f.svc.Subscribe(ctx, backinstock.SubscribeInput{ProductID: "p1", CustomerID: "c1"}); err != nil {
		t.Fatal(err)
	}
	before := len(f.q.ofType(backinstock.NotifyJobType))
	if err := sub.HandleStockUpdated(ctx, evt); err != nil {
		t.Fatal(err)
	}
	if n := len(f.q.ofType(backinstock.NotifyJobType)); n != before+1 {
		t.Fatalf("waiting: queued %d, want %d", n, before+1)
	}
}
