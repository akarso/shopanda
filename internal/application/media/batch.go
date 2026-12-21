package media

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	domainMedia "github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// maxAssetIDRunes caps one id in a batch (ids are UUIDs today; older rows
// are plain text).
const maxAssetIDRunes = 64

// DeleteMany deletes many unused files (PR-1918f3). It first checks every
// file the way Delete does (it exists, no downloadable product, product
// image, store logo / favicon, hero block or live download grant uses it);
// if any fails, it returns *domainMedia.BatchRefusedError naming each one
// and deletes nothing. Then it deletes them one by one through Delete,
// which checks again. A file that fails there (it came into use in between,
// or its row could not be removed) does not stop the others: the result is
// *domainMedia.BatchIncompleteError with the deleted ids. Files cannot be
// deleted in one transaction because their blobs are removed one by one.
// It returns the deleted ids, trimmed, in the order given.
func (s *Service) DeleteMany(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, apperror.Validation("select at least one file")
	}
	if len(ids) > domainMedia.MaxDeleteBatch {
		return nil, apperror.Validation(fmt.Sprintf("delete at most %d files at once", domainMedia.MaxDeleteBatch))
	}
	clean := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	var refused []domainMedia.BatchRowError
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || utf8.RuneCountInString(id) > maxAssetIDRunes {
			refused = append(refused, domainMedia.BatchRowError{AssetID: id, Message: "invalid file id"})
			continue
		}
		if _, dup := seen[id]; dup {
			refused = append(refused, domainMedia.BatchRowError{AssetID: id, Message: "file listed twice"})
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(refused) == 0 {
		for _, id := range clean {
			msg, err := s.unusedProblem(ctx, id)
			if err != nil {
				return nil, err
			}
			if msg != "" {
				refused = append(refused, domainMedia.BatchRowError{AssetID: id, Message: msg})
			}
		}
	}
	if len(refused) > 0 {
		return nil, &domainMedia.BatchRefusedError{Rows: refused}
	}

	deleted := make([]string, 0, len(clean))
	var failed []domainMedia.BatchRowError
	for _, id := range clean {
		if err := s.Delete(ctx, id); err != nil {
			failed = append(failed, domainMedia.BatchRowError{AssetID: id, Message: rowMessage(err)})
			continue
		}
		deleted = append(deleted, id)
	}
	if len(failed) > 0 {
		return deleted, &domainMedia.BatchIncompleteError{Deleted: deleted, Rows: failed}
	}
	return deleted, nil
}

// unusedProblem runs Delete's checks without deleting: "" when the file can
// go, else the reason. A failed lookup is an error.
func (s *Service) unusedProblem(ctx context.Context, id string) (string, error) {
	asset, err := s.assets.FindByID(ctx, id)
	if err != nil {
		return "", err
	}
	if asset == nil {
		return "file not found", nil
	}
	if err := s.checkInUse(ctx, asset); err != nil {
		if msg, ok := refusal(err); ok {
			return msg, nil
		}
		return "", err
	}
	if s.assetGrants == nil {
		return "", apperror.Internal("media: asset grant counter is not configured")
	}
	gn, err := s.assetGrants.CountByAssetID(ctx, asset.ID)
	if err != nil {
		return "", fmt.Errorf("media: count asset grants: %w", err)
	}
	if gn > 0 {
		return "asset is referenced by a download grant", nil
	}
	return "", nil
}

// refusal is the message of a check that refused the file (a validation or
// conflict app error).
func refusal(err error) (string, bool) {
	var ae *apperror.Error
	if errors.As(err, &ae) && (ae.Code == apperror.CodeValidation || ae.Code == apperror.CodeConflict) {
		return ae.Message, true
	}
	return "", false
}

// rowMessage is the message to show for a file Delete failed on: the
// refusal, else a generic one (other details stay in the log).
func rowMessage(err error) string {
	if msg, ok := refusal(err); ok {
		return msg
	}
	return "could not be deleted"
}
