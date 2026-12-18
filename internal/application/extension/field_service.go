package extension

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/akarso/shopanda/internal/domain/catalog"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

var (
	// ErrFieldAlreadyExists indicates a duplicate field code.
	ErrFieldAlreadyExists = errors.New("extension field already exists")
	// ErrFieldNotFound indicates the field is not registered.
	ErrFieldNotFound = errors.New("extension field not found")
	// ErrFieldPluginOnly indicates a PluginOnlyWrite field definition cannot be changed or removed via the admin API.
	ErrFieldPluginOnly = errors.New("plugin-only extension field cannot be modified or deleted")
	// ErrFieldNotPluginOnly indicates Retire was called on an ordinary (non-plugin-only) field.
	ErrFieldNotPluginOnly = errors.New("extension field is not plugin-only")
	// ErrPurgeWhileActive indicates --purge-values was requested while the definition is
	// still active. Soft-delete first (omit --purge-values), then purge. This keeps a
	// restored-during-purge definition active instead of soft-deleting it again.
	ErrPurgeWhileActive = errors.New("field is active; soft-delete before purging values")
)

// RetireOptions controls FieldService.Retire.
type RetireOptions struct {
	// PurgeValues deletes extension_values for a soft-deleted plugin-only row only.
	// An active row with PurgeValues returns ErrPurgeWhileActive (soft-delete first).
	PurgeValues bool
	// Store performs the soft-delete and optional purge. Required.
	Store PluginOnlyRetireStore
}

// RetireResult is the outcome of retiring a plugin-only definition.
type RetireResult struct {
	Code         string
	ValuesPurged int64
	// PurgeOnly is true when the definition was already soft-deleted and this call only purged values.
	PurgeOnly bool
}

// FieldService coordinates extension field definitions between persistence and the in-process registry.
type FieldService struct {
	// mu serializes Create/Update/Delete/Retire with the reload's swap.
	// The reload reads the store outside mu (PR-1946); gen tells it whether
	// a local write ran since the read started, so a stale read cannot undo
	// that write.
	mu        sync.Mutex
	gen       atomic.Uint64
	registry  *Registry
	repo      domainext.FieldRepository
	languages OptionLanguages
}

// OptionLanguages lists the store languages enum option labels may use.
type OptionLanguages interface {
	Languages(ctx context.Context) ([]string, error)
}

// WithLanguages makes admin saves refuse enum option labels for a language
// no store offers (keeping ones the option already had) and spell each key
// as the store does (PR-1957). Without it, keys are kept.
func (s *FieldService) WithLanguages(l OptionLanguages) *FieldService {
	s.languages = l
	return s
}

// checkEnumOptions applies the select attribute option rules (PR-1948) to
// an enum field saved from the admin: values unique, texts at most 200
// characters, label languages from the stores. Plugin registrations do not
// pass here, so they behave as before.
func (s *FieldService) checkEnumOptions(ctx context.Context, field *domainext.ExtensionField, prev domainext.Validation) error {
	if field.Type != domainext.FieldTypeEnum {
		return nil
	}
	opts := enumAsAttributeOptions(field.Validation)
	if err := catalog.ValidateAttributeOptions(opts); err != nil {
		return domainext.ValidationErr("extension field " + field.Code + ": " + err.Error())
	}
	if s.languages == nil || !catalog.AttributeOptionsHaveLanguageLabels(opts) {
		return nil
	}
	langs, err := s.languages.Languages(ctx)
	if err != nil {
		return fmt.Errorf("extension field options: store languages: %w", err)
	}
	if err := catalog.ResolveOptionLanguages(opts, langs, enumAsAttributeOptions(prev)); err != nil {
		return domainext.ValidationErr("extension field " + field.Code + ": " + err.Error())
	}
	for _, o := range opts {
		if ol, ok := field.Validation.OptionLabels[o.Value]; ok {
			ol.Labels = o.Labels
			field.Validation.OptionLabels[o.Value] = ol
		}
	}
	return nil
}

// Languages are the store languages enum option labels may use; none
// without a language source.
func (s *FieldService) Languages(ctx context.Context) ([]string, error) {
	if s.languages == nil {
		return []string{}, nil
	}
	langs, err := s.languages.Languages(ctx)
	if err != nil {
		return nil, fmt.Errorf("extension option languages: %w", err)
	}
	if langs == nil {
		langs = []string{}
	}
	return langs, nil
}

func enumAsAttributeOptions(v domainext.Validation) []catalog.AttributeOption {
	out := make([]catalog.AttributeOption, len(v.Options))
	for i, value := range v.Options {
		ol := v.OptionLabels[value]
		out[i] = catalog.AttributeOption{Value: value, Label: ol.Label, Labels: ol.Labels}
	}
	return out
}

// NewFieldService creates a FieldService.
func NewFieldService(registry *Registry, repo domainext.FieldRepository) *FieldService {
	if registry == nil {
		panic("extension: registry must not be nil")
	}
	if repo == nil {
		panic("extension: field repository must not be nil")
	}
	return &FieldService{registry: registry, repo: repo}
}

// List returns registered fields matching filter.
func (s *FieldService) List(filter ListFilter) []domainext.ExtensionField {
	return s.registry.List(filter)
}

// Get returns a field when visible to the caller.
func (s *FieldService) Get(code string, includePrivate bool) (domainext.ExtensionField, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return domainext.ExtensionField{}, domainext.ValidationErr("extension field code must not be empty")
	}
	field, ok := s.registry.Get(code)
	if !ok {
		return domainext.ExtensionField{}, ErrFieldNotFound
	}
	if field.Visibility == domainext.VisibilityPrivate && !includePrivate {
		return domainext.ExtensionField{}, ErrFieldNotFound
	}
	return field, nil
}

// Create validates, persists, and registers a new field definition.
func (s *FieldService) Create(ctx context.Context, def domainext.FieldDef) (domainext.ExtensionField, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.gen.Add(1) // runs before Unlock: see FieldService.gen
	field, err := domainext.NewExtensionField(def)
	if err != nil {
		return domainext.ExtensionField{}, err
	}
	if _, ok := s.registry.Get(field.Code); ok {
		return domainext.ExtensionField{}, ErrFieldAlreadyExists
	}
	if err := s.checkEnumOptions(ctx, &field, domainext.Validation{}); err != nil {
		return domainext.ExtensionField{}, err
	}
	if err := s.repo.Create(ctx, field); err != nil {
		if apperror.Is(err, apperror.CodeConflict) {
			return domainext.ExtensionField{}, ErrFieldAlreadyExists
		}
		return domainext.ExtensionField{}, err
	}
	if err := s.registry.registerPersisted(field); err != nil {
		return domainext.ExtensionField{}, mapRegisterError(err)
	}
	return field, nil
}

// Update validates, persists, and replaces a field definition.
func (s *FieldService) Update(ctx context.Context, code string, def domainext.FieldDef) (domainext.ExtensionField, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return domainext.ExtensionField{}, domainext.ValidationErr("extension field code must not be empty")
	}
	def.Code = code
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.gen.Add(1) // runs before Unlock: see FieldService.gen
	if err := s.guardPluginOnly(ctx, code); err != nil {
		return domainext.ExtensionField{}, err
	}
	field, err := domainext.NewExtensionField(def)
	if err != nil {
		return domainext.ExtensionField{}, err
	}
	prev, ok := s.registry.Get(code)
	if !ok {
		stored, err := s.repo.FindByCode(ctx, code)
		if err != nil {
			if apperror.Is(err, apperror.CodeNotFound) {
				return domainext.ExtensionField{}, ErrFieldNotFound
			}
			return domainext.ExtensionField{}, err
		}
		prev = stored
	}
	if err := s.checkEnumOptions(ctx, &field, prev.Validation); err != nil {
		return domainext.ExtensionField{}, err
	}
	// Refuse before persisting so the store and the registry cannot diverge.
	if err := s.registry.ValidateReplace(field); err != nil {
		if errors.Is(err, ErrPluginOnlyImmutable) {
			return domainext.ExtensionField{}, ErrFieldPluginOnly
		}
		if !errors.Is(err, ErrNotRegistered) {
			return domainext.ExtensionField{}, err
		}
	}
	if err := s.repo.Save(ctx, field); err != nil {
		if apperror.Is(err, apperror.CodePluginOnlyFieldImmutable) {
			return domainext.ExtensionField{}, ErrFieldPluginOnly
		}
		return domainext.ExtensionField{}, err
	}
	if err := s.registry.Replace(field); err != nil {
		if !errors.Is(err, ErrNotRegistered) {
			return domainext.ExtensionField{}, err
		}
		if err := s.registry.registerPersisted(field); err != nil {
			return domainext.ExtensionField{}, mapRegisterError(err)
		}
	}
	return field, nil
}

// Delete soft-deletes a persisted field and removes it from the registry.
func (s *FieldService) Delete(ctx context.Context, code string) error {
	code = strings.TrimSpace(code)
	if code == "" {
		return domainext.ValidationErr("extension field code must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.gen.Add(1) // runs before Unlock: see FieldService.gen
	if err := s.guardPluginOnly(ctx, code); err != nil {
		return err
	}
	if err := s.repo.SoftDelete(ctx, code); err != nil {
		if apperror.Is(err, apperror.CodePluginOnlyFieldImmutable) {
			return ErrFieldPluginOnly
		}
		return err
	}
	s.registry.Remove(code)
	return nil
}

// Retire soft-deletes a plugin-only definition (operator CLI) and removes it from
// the registry after the store commits. Admin Delete continues to refuse plugin-only fields.
// When PurgeValues is set and the active row is already gone, a soft-deleted
// plugin-only row may still be purged (retry after a failed earlier purge).
func (s *FieldService) Retire(ctx context.Context, code string, opts RetireOptions) (RetireResult, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return RetireResult{}, domainext.ValidationErr("extension field code must not be empty")
	}
	if opts.Store == nil {
		return RetireResult{}, domainext.ValidationErr("retire store is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.gen.Add(1) // runs before Unlock: see FieldService.gen

	stored, err := s.repo.FindByCode(ctx, code)
	if err != nil && !apperror.Is(err, apperror.CodeNotFound) {
		return RetireResult{}, err
	}

	result := RetireResult{Code: code}
	switch {
	case err == nil && !stored.Access.PluginOnlyWrite:
		return RetireResult{}, ErrFieldNotPluginOnly
	case err == nil && opts.PurgeValues:
		// Leave the active definition alone. A restore mid-purge must not be
		// undone by a --purge-values re-run that soft-deletes again.
		return RetireResult{}, ErrPurgeWhileActive
	case err == nil:
		if _, retireErr := opts.Store.RetireActive(ctx, code, false); retireErr != nil {
			return RetireResult{}, mapRetireStoreError(retireErr)
		}
	case opts.PurgeValues:
		n, purgeErr := opts.Store.PurgeIfSoftDeletedPluginOnly(ctx, code)
		result.ValuesPurged = n
		result.PurgeOnly = true
		if purgeErr != nil {
			if errors.Is(purgeErr, domainext.ErrPurgeIncomplete) {
				// Soft-deleted row still present; drop any stale in-memory entry.
				s.registry.Remove(code)
				return result, purgeErr
			}
			if errors.Is(purgeErr, domainext.ErrPurgeDefinitionRestored) || errors.Is(purgeErr, domainext.ErrPurgeDefinitionMissing) {
				// DB row is active again or gone — do not drop a restored in-memory def.
				return result, purgeErr
			}
			mapped := mapRetireStoreError(purgeErr)
			if errors.Is(mapped, ErrFieldNotFound) {
				// Race: Save restored between FindByCode(not found) and assert.
				active, findErr := s.repo.FindByCode(ctx, code)
				if findErr == nil {
					if active.Access.PluginOnlyWrite {
						return result, ErrPurgeWhileActive
					}
					return result, ErrFieldNotPluginOnly
				}
				if !apperror.Is(findErr, apperror.CodeNotFound) {
					// Re-read failed for a reason other than missing — keep ValuesPurged.
					return result, findErr
				}
				// Still missing (e.g. soft-deleted non-plugin-only mid-batch): keep ValuesPurged.
				return result, mapped
			}
			return RetireResult{}, mapped
		}
	default:
		return RetireResult{}, ErrFieldNotFound
	}

	s.registry.Remove(code)
	return result, nil
}

// FieldReloadInterval is how often RunReload re-reads field definitions, so a
// change made by another process applies here within this time (D13).
const FieldReloadInterval = 30 * time.Second

// RunReload re-reads persisted field definitions every interval until ctx is
// done and reconciles the registry: new ones are registered, changed ones
// replaced, deleted ones removed. Definitions registered in plugin code are
// left as they are. Each read has a deadline of one interval (PR-1946). A
// failed or timed-out read logs a warning and keeps the registry. Callers
// run it in its own goroutine.
func (s *FieldService) RunReload(ctx context.Context, interval time.Duration, log logger.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.reload(ctx, interval); err != nil && ctx.Err() == nil && log != nil {
				log.Warn("extension.field_reload.failed", map[string]interface{}{
					"error": err.Error(),
				})
			}
		}
	}
}

// reload reads the definitions with a deadline and outside s.mu, so a hung
// read cannot block field writes. The result is applied only if no local
// write ran since the read started; otherwise it is dropped and the next
// tick reads again.
func (s *FieldService) reload(ctx context.Context, timeout time.Duration) error {
	gen := s.gen.Load()
	readCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	fields, err := s.repo.ListActive(readCtx, "")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gen.Load() != gen {
		return nil
	}
	s.registry.reconcilePersisted(fields)
	return nil
}

func mapRetireStoreError(err error) error {
	if apperror.Is(err, apperror.CodeNotFound) {
		return ErrFieldNotFound
	}
	if apperror.Is(err, apperror.CodeValidation) {
		return ErrFieldNotPluginOnly
	}
	return err
}

// guardPluginOnly stops the definition API from lifting the write guard
// (flip flag off, write, flip back) or deleting the field.
func (s *FieldService) guardPluginOnly(ctx context.Context, code string) error {
	if existing, ok := s.registry.Get(code); ok && existing.Access.PluginOnlyWrite {
		return ErrFieldPluginOnly
	}
	// The persisted row wins when this instance's registry has drifted.
	// Fail closed: only NotFound means "no stored plugin-only row".
	stored, err := s.repo.FindByCode(ctx, code)
	if err != nil {
		if apperror.Is(err, apperror.CodeNotFound) {
			return nil
		}
		return err
	}
	if stored.Access.PluginOnlyWrite {
		return ErrFieldPluginOnly
	}
	return nil
}

func mapRegisterError(err error) error {
	if errors.Is(err, ErrAlreadyRegistered) {
		return ErrFieldAlreadyExists
	}
	return err
}
