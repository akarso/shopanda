package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/application/wording"
	"github.com/akarso/shopanda/internal/domain/i18n"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// wordingMaxBody bounds a save request: one msgid and its forms.
const wordingMaxBody = 64 << 10

// WordingService is the merchant wording use case (PR-2239).
type WordingService interface {
	Languages(ctx context.Context) ([]string, error)
	List(ctx context.Context, lang string) (wording.Listing, error)
	Set(ctx context.Context, lang, msgid string, m i18n.Message) error
	Delete(ctx context.Context, lang, msgid string) error
}

// WordingAdminHandler serves the storefront wording endpoints (PR-2239):
// language pack texts per store language with the merchant's overrides.
type WordingAdminHandler struct {
	svc     WordingService
	auditor *adminapp.Auditor
}

// NewWordingAdminHandler creates a WordingAdminHandler.
func NewWordingAdminHandler(svc WordingService, auditor *adminapp.Auditor) *WordingAdminHandler {
	if svc == nil {
		panic("WordingAdminHandler: nil service")
	}
	if auditor == nil {
		panic("WordingAdminHandler: nil auditor")
	}
	return &WordingAdminHandler{svc: svc, auditor: auditor}
}

// wordingText is a text or plural forms, as stored in a pack.
type wordingText struct {
	Text  string            `json:"text,omitempty"`
	Forms map[string]string `json:"forms,omitempty"`
}

func toWordingText(m i18n.Message) wordingText {
	return wordingText{Text: m.Text, Forms: m.Plural}
}

type wordingMessage struct {
	Msgid      string       `json:"msgid"`
	Plural     bool         `json:"plural"`
	Translated bool         `json:"translated"`
	Pack       wordingText  `json:"pack"`
	Override   *wordingText `json:"override"`
}

type wordingListResponse struct {
	Language    string           `json:"language"`
	PluralForms []string         `json:"plural_forms"`
	Messages    []wordingMessage `json:"messages"`
}

type wordingPutRequest struct {
	Msgid string            `json:"msgid"`
	Text  string            `json:"text"`
	Forms map[string]string `json:"forms"`
}

func (h *WordingAdminHandler) audit(r *http.Request, action adminapp.AuditAction, lang, msgid string, err error) {
	result, errMsg := "success", ""
	if err != nil {
		result, errMsg = "error", err.Error()
	}
	h.auditor.LogAction(r.Context(), adminapp.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       action,
		ResourceType: "wording",
		ResourceID:   lang,
		Details:      mergeAuditDetails(map[string]interface{}{"msgid": msgid}, fullAdminScopeDetailsFromRequest(r)),
		Result:       result,
		Error:        errMsg,
	})
}

// Languages handles GET /api/v1/admin/wording: the store languages.
func (h *WordingAdminHandler) Languages() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		langs, err := h.svc.Languages(r.Context())
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		if langs == nil {
			langs = []string{}
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"languages": langs})
	}
}

// List handles GET /api/v1/admin/wording/{language}: every msgid with its
// pack text and override.
func (h *WordingAdminHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		listing, err := h.svc.List(r.Context(), r.PathValue("language"))
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		out := wordingListResponse{
			Language:    listing.Language,
			PluralForms: listing.PluralForms,
			Messages:    make([]wordingMessage, 0, len(listing.Entries)),
		}
		for _, e := range listing.Entries {
			m := wordingMessage{Msgid: e.Msgid, Plural: e.Plural, Translated: e.Translated, Pack: toWordingText(e.Pack)}
			if e.Override != nil {
				o := toWordingText(*e.Override)
				m.Override = &o
			}
			out.Messages = append(out.Messages, m)
		}
		httpshared.JSON(w, http.StatusOK, out)
	}
}

// Put handles PUT /api/v1/admin/wording/{language}: {msgid, text} for a
// plain msgid, {msgid, forms} for a plural one.
func (h *WordingAdminHandler) Put() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang := r.PathValue("language")
		var req wordingPutRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, wordingMaxBody)).Decode(&req); err != nil {
			httpshared.JSONError(w, apperror.Validation("invalid JSON body"))
			return
		}
		if strings.TrimSpace(req.Msgid) == "" {
			httpshared.JSONError(w, apperror.Validation("msgid is required"))
			return
		}
		if req.Text != "" && len(req.Forms) > 0 {
			httpshared.JSONError(w, apperror.Validation("give text or forms, not both"))
			return
		}
		err := h.svc.Set(r.Context(), lang, req.Msgid, i18n.Message{Text: req.Text, Plural: req.Forms})
		h.audit(r, adminapp.AuditWordingUpdate, lang, req.Msgid, err)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"language": lang, "msgid": req.Msgid})
	}
}

// Delete handles DELETE /api/v1/admin/wording/{language}?msgid=…: the pack
// text applies again.
func (h *WordingAdminHandler) Delete() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang := r.PathValue("language")
		msgid := r.URL.Query().Get("msgid")
		if strings.TrimSpace(msgid) == "" {
			httpshared.JSONError(w, apperror.Validation("msgid is required"))
			return
		}
		err := h.svc.Delete(r.Context(), lang, msgid)
		h.audit(r, adminapp.AuditWordingDelete, lang, msgid, err)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
