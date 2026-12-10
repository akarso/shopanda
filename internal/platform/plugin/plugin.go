package plugin

import (
	"context"
	"fmt"
	"sync"

	assetsapp "github.com/akarso/shopanda/internal/application/assets"
	exportctxapp "github.com/akarso/shopanda/internal/application/exportctx"
	"github.com/akarso/shopanda/internal/application/extension"
	hooksapp "github.com/akarso/shopanda/internal/application/hooks"
	importctxapp "github.com/akarso/shopanda/internal/application/importctx"
	slotsapp "github.com/akarso/shopanda/internal/application/slots"
	"github.com/akarso/shopanda/internal/domain/cache"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/cli"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/pkg/extapi"
	"github.com/akarso/shopanda/pkg/integrationhttp"
)

// Plugin defines the contract for extending the system.
// Plugins register behavior during Init and are then invoked by the system.
type Plugin interface {
	// Name returns a unique identifier for the plugin.
	Name() string

	// Init initializes the plugin. Called once at startup.
	// The plugin should use the provided App to register event handlers,
	// pipeline steps, or other extensions.
	// Returning an error disables the plugin without crashing the system.
	Init(app *App) error
}

// App provides the system facilities available to plugins during initialization.
type App struct {
	Logger    logger.Logger
	Bus       *event.Bus
	Config    *config.Config
	Bootstrap *Bootstrap

	// PluginMigrateMode controls Migrator handling in InitAllContext.
	// Default (zero) is PluginMigrateApply. Short-lived CLIs use PluginMigrateVerify.
	PluginMigrateMode PluginMigrateMode

	// initCtx is the boot context for the current Init call (set by InitAllContext).
	initCtx   context.Context
	initCtxMu sync.RWMutex

	// currentPlugin names the plugin whose Init is currently running (set by
	// InitAllContext), so RecordNeeds can attribute a declared capability to
	// the plugin that asked for it (see AssertNeedsMet's error message).
	currentPlugin   string
	currentPluginMu sync.RWMutex

	pricingSteps     []pricingStepRegistration
	checkoutSteps    []checkoutStepRegistration
	compositionSteps map[string][]any

	searchProvider   search.SearchEngine
	cache            cache.Cache
	queue            jobs.Queue // plugin-registered backend (RegisterQueue)
	boundQueue       jobs.Queue // composition-root bind for Integration.Enqueue
	queueBoundHooks  []QueueBoundHook
	requeuedHooks    []RequeuedHook
	paymentRegistry  *payment.ProviderRegistry
	shippingRegistry *shipping.ProviderRegistry
	paymentOwnersMu  sync.RWMutex
	paymentOwners    map[string]string // payment method code -> registering plugin
	mediaStorage     media.Storage     // plugin-registered backend (RegisterMediaStorage)
	boundMedia       media.Storage     // composition-root bind after resolve
	taxCalculator    tax.Calculator
	mailSender       mail.Mailer

	taxIdentifierTypes   *store.TaxIdentifierTypeRegistry
	taxIdentifierTypesMu sync.Mutex

	configRegistry *ConfigRegistry

	permissionRegistry   *rbac.Registry
	permissionRegistryMu sync.Mutex

	adminRoutes  []AdminRoute
	publicRoutes []PublicRoute
	cliRegistry  *cli.Registry

	extensionRegistry   *extension.Registry
	extensionRegistryMu sync.Mutex
	warnedUnowned       map[string]struct{} // guarded by extensionRegistryMu

	hookRegistry   *hooksapp.Registry
	hookRegistryMu sync.Mutex

	slotRegistry   *slotsapp.Registry
	slotRegistryMu sync.Mutex

	assetRegistry   *assetsapp.Registry
	assetRegistryMu sync.Mutex

	importRegistry   *importctxapp.Registry
	importRegistryMu sync.Mutex

	exportRegistry   *exportctxapp.Registry
	exportRegistryMu sync.Mutex

	promotionEvaluators   *promotion.EvaluatorRegistry
	promotionEvaluatorsMu sync.RWMutex

	integrationIdempotency   integrationhttp.IdempotencyStore
	integrationIdempotencyMu sync.Mutex

	integrationOrderStatus   extapi.IntegrationOrderStatusUpdater
	integrationOrderStatusMu sync.Mutex

	integrationShipmentStatus   extapi.IntegrationShipmentStatusUpdater
	integrationShipmentStatusMu sync.Mutex

	integrationStockSync   extapi.IntegrationStockSyncer
	integrationStockSyncMu sync.Mutex

	syncJobs []SyncJobRegistration

	servicePorts *servicePorts
}

// Context returns the boot context for the current Init call.
// Plugins that dial external services should honor this context (or a child timeout).
// Outside InitAllContext it returns context.Background().
func (a *App) Context() context.Context {
	if a == nil {
		return context.Background()
	}
	a.initCtxMu.RLock()
	defer a.initCtxMu.RUnlock()
	if a.initCtx == nil {
		return context.Background()
	}
	return a.initCtx
}

func (a *App) setInitContext(ctx context.Context) {
	if a == nil {
		return
	}
	a.initCtxMu.Lock()
	a.initCtx = ctx
	a.initCtxMu.Unlock()
}

// CurrentPluginName returns the name of the plugin whose Init is currently
// running, or "" outside of Init (e.g. before InitAllContext starts, after
// it finishes, or when RecordNeeds is called directly in a test).
func (a *App) CurrentPluginName() string {
	if a == nil {
		return ""
	}
	a.currentPluginMu.RLock()
	defer a.currentPluginMu.RUnlock()
	return a.currentPlugin
}

func (a *App) setCurrentPluginName(name string) {
	if a == nil {
		return
	}
	a.currentPluginMu.Lock()
	a.currentPlugin = name
	a.currentPluginMu.Unlock()
}

// RegisterCompositionStep registers a composition pipeline step.
// Pipeline names: "pdp" (product detail), "plp" (product listing).
// The step must implement the appropriate composition.Step[T].
func (a *App) RegisterCompositionStep(pipeline string, step any) {
	if pipeline == "" {
		panic("plugin: composition pipeline name must not be empty")
	}
	if step == nil {
		panic("plugin: composition step must not be nil")
	}
	if a.compositionSteps == nil {
		a.compositionSteps = make(map[string][]any)
	}
	a.compositionSteps[pipeline] = append(a.compositionSteps[pipeline], step)
}

// CompositionSteps returns a copy of the registered composition steps for a pipeline.
func (a *App) CompositionSteps(pipeline string) []any {
	if a.compositionSteps == nil {
		return nil
	}
	s := a.compositionSteps[pipeline]
	if s == nil {
		return nil
	}
	return append([]any(nil), s...)
}

// SetPermissionRegistry wires the app-owned RBAC permission registry before InitAll.
func (a *App) SetPermissionRegistry(registry *rbac.Registry) {
	if registry == nil {
		panic("plugin: permission registry must not be nil")
	}
	a.permissionRegistryMu.Lock()
	defer a.permissionRegistryMu.Unlock()
	if a.permissionRegistry != nil && a.permissionRegistry != registry {
		panic("plugin: permission registry already set")
	}
	a.permissionRegistry = registry
}

// PermissionRegistry returns the app-owned permission registry, if set.
func (a *App) PermissionRegistry() *rbac.Registry {
	a.permissionRegistryMu.Lock()
	defer a.permissionRegistryMu.Unlock()
	return a.permissionRegistry
}

// RegisterPermission registers a plugin-defined permission and the roles
// that are granted it. Requires SetPermissionRegistry before Init.
func (a *App) RegisterPermission(perm rbac.Permission, roles ...identity.Role) error {
	reg := a.PermissionRegistry()
	if reg == nil {
		return fmt.Errorf("plugin: permission registry not configured")
	}
	return reg.Register(perm, roles...)
}

// FreezePermissionRegistry seals plugin permission registration after InitAll.
func (a *App) FreezePermissionRegistry() {
	if reg := a.PermissionRegistry(); reg != nil {
		reg.Freeze()
	}
}

// RegisterConfig registers admin-editable settings for this plugin.
func (a *App) RegisterConfig(def ConfigDefinition) error {
	if a.configRegistry == nil {
		a.configRegistry = NewConfigRegistry()
	}
	return a.configRegistry.Register(def)
}
