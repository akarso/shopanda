package media

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	domainDownload "github.com/akarso/shopanda/internal/domain/download"
	domainMedia "github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// AllowedMimeTypes lists the file types accepted for public media uploads.
// image/x-icon is a favicon: it is stored as-is and not thumbnailed.
// application/pdf (PR-1962c) is a document: stored as-is, not thumbnailed,
// served inline in a sandbox.
// SVG is not listed: sniffing never reports it. It is found by parsing
// (svgCandidate, svg.go) and stored sanitised (PR-1962b), not thumbnailed.
var AllowedMimeTypes = map[string]bool{
	"image/jpeg":      true,
	"image/png":       true,
	"image/gif":       true,
	"image/webp":      true,
	"image/x-icon":    true,
	"application/pdf": true,
}

// svgCandidate reports sniffed types an SVG can come in as: XML with a
// declaration, plain text (starting with <svg), or HTML (starting with a
// comment).
func svgCandidate(detected string) bool {
	base, _, _ := strings.Cut(detected, ";")
	switch base {
	case "text/xml", "text/plain", "text/html":
		return true
	default:
		return false
	}
}

// thumbnailMime reports types the image processor can decode and re-encode.
// ICO stays in AllowedMimeTypes so a favicon can be uploaded, but Resize
// cannot write image/x-icon.
func thumbnailMime(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}

// AllowedPrivateDownloadMimeTypes lists types accepted when UploadInput.PrivateDownload
// is set (grant targets under private/downloads/). Includes images plus PDF/ZIP.
var AllowedPrivateDownloadMimeTypes = map[string]bool{
	"image/jpeg":      true,
	"image/png":       true,
	"image/gif":       true,
	"image/webp":      true,
	"application/pdf": true,
	"application/zip": true,
}

// assetAttachmentCounter reports how many downloadable products reference an
// asset (PR-1074). Delete fails closed when nil (same as cart). Count is
// defense-in-depth; the assets row is deleted before the blob so RESTRICT
// wins if a join still exists.
type assetAttachmentCounter interface {
	CountByAssetID(ctx context.Context, assetID string) (int, error)
}

// assetGrantCounter reports how many DownloadGrant rows reference an asset
// (PR-1075). Distinct from product attachments so operators see which gate
// blocked the delete.
type assetGrantCounter interface {
	CountByAssetID(ctx context.Context, assetID string) (int, error)
}

// productImageUsage lists products whose featured image or gallery shows an
// asset, matched by id or URL (PR-2124). *postgres.ProductRepo implements it.
type productImageUsage interface {
	ListUsingImage(ctx context.Context, assetID, url string, limit int) ([]catalog.Product, error)
}

// productImagesListed is how many products the in-use error names.
const productImagesListed = 10

// assetUses lists where an asset is a store logo or favicon or a hero block
// image (PR-1918f3). *postgres.MediaUsageRepo implements it.
type assetUses interface {
	ListAssetUses(ctx context.Context, assetID, url string, limit int) ([]domainMedia.AssetUse, error)
}

// assetUsesListed is how many uses the in-use error names.
const assetUsesListed = 10

// TxStarter begins the transaction that wraps grant purge + live count +
// asset row delete (PR-1075). *sql.DB satisfies it.
type TxStarter interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

// grantTXBinder binds grant purge/count into the same TX as assets.Delete.
// *download.Service satisfies it when the postgres grant repo supports WithTx.
type grantTXBinder interface {
	CountByAssetID(ctx context.Context, assetID string) (int, error)
	DeleteExpiredOrRevokedByAssetID(ctx context.Context, assetID string) (int, error)
	BindsTx() bool
	WithTxRepository(tx *sql.Tx) domainDownload.Repository
}

// Service orchestrates media use cases.
type Service struct {
	storage          domainMedia.Storage
	assets           domainMedia.AssetRepository
	assetAttachments assetAttachmentCounter
	assetGrants      assetGrantCounter
	productImages    productImageUsage
	assetUses        assetUses
	txStarter        TxStarter
	bus              *event.Bus
	log              logger.Logger
	processor        domainMedia.ImageProcessor
	presets          []domainMedia.ThumbnailPreset
	webpEnabled      bool
	webpQuality      int
	maxFileBytes     int64 // 0 = no limit here (the HTTP body cap applies)
	maxPDFBytes      int64
}

// SetFileLimits holds each upload to its type's size (PR-1962c): a PDF to
// maxPDF, any other file to maxFile. Zero leaves that type unchecked.
func (s *Service) SetFileLimits(maxFile, maxPDF int64) {
	s.maxFileBytes = maxFile
	s.maxPDFBytes = maxPDF
}

// NewService creates a media application service.
func NewService(
	storage domainMedia.Storage,
	assets domainMedia.AssetRepository,
	bus *event.Bus,
	log logger.Logger,
) *Service {
	if storage == nil {
		panic("media.NewService: nil storage")
	}
	if assets == nil {
		panic("media.NewService: nil assets")
	}
	if bus == nil {
		panic("media.NewService: nil bus")
	}
	if log == nil {
		panic("media.NewService: nil log")
	}
	return &Service{storage: storage, assets: assets, bus: bus, log: log}
}

// SetImageProcessor configures optional thumbnail generation.
// When set, Upload will generate a resized thumbnail for each preset.
func (s *Service) SetImageProcessor(p domainMedia.ImageProcessor, presets []domainMedia.ThumbnailPreset) {
	s.processor = p
	s.presets = presets
}

// SetWebPConfig enables or disables automatic WebP variant generation.
func (s *Service) SetWebPConfig(enabled bool, quality int) {
	s.webpEnabled = enabled
	if quality <= 0 {
		quality = 80
	} else if quality > 100 {
		quality = 100
	}
	s.webpQuality = quality
}

// WithAssetAttachments wires the attachment counter required by Delete
// (PR-1074). Nil fails closed — Delete will not remove the blob. Production
// wiring always sets the downloadable file repo. AssetRepo.Delete still maps
// 23503 when a concurrent join appears after the count check.
func (s *Service) WithAssetAttachments(c assetAttachmentCounter) *Service {
	s.assetAttachments = c
	return s
}

// WithAssetGrants wires the DownloadGrant counter for Delete (PR-1075).
// Nil fails closed — Delete will not remove the blob (same as attachments).
// Production wiring always sets the grant repo. AssetRepo.Delete maps
// download_grants FK 23503 distinctly from attachments.
func (s *Service) WithAssetGrants(c assetGrantCounter) *Service {
	s.assetGrants = c
	return s
}

// WithProductImages wires the product image check of Delete (PR-2124).
// Nil fails closed — Delete refuses, like the attachment counter.
func (s *Service) WithProductImages(p productImageUsage) *Service {
	s.productImages = p
	return s
}

// WithAssetUses wires the store logo / favicon and hero block check of
// Delete (PR-1918f3). Nil fails closed — Delete refuses, like the product
// image check.
func (s *Service) WithAssetUses(u assetUses) *Service {
	s.assetUses = u
	return s
}

// WithTxStarter wires the transaction used by Delete for grant purge +
// live count + asset row delete. Without it (or without TX-capable repos),
// Delete counts live grants first so a rejected delete does not erase
// expired/revoked history.
func (s *Service) WithTxStarter(starter TxStarter) *Service {
	if s == nil {
		return nil
	}
	s.txStarter = starter
	return s
}

// UploadInput holds the parameters for an upload.
type UploadInput struct {
	Filename string
	File     io.Reader
	// PrivateDownload stores the object under media.PrivateDownloadsPrefix
	// (private/downloads/…) so S3 Save applies private, no-store Cache-Control
	// and skips public ACL. Prefer this for downloadable grant targets (PR-1077).
	PrivateDownload bool
}

// UploadResult holds the result of an upload.
type UploadResult struct {
	Asset      domainMedia.Asset
	URL        string
	Thumbnails map[string]string // preset name → public URL
	// SVGRemoved is how many elements and attributes were left out of an
	// SVG; Sanitized is true for an SVG (PR-1962b).
	Sanitized  bool
	SVGRemoved int
}

// AssetView represents an asset plus resolved public URLs.
type AssetView struct {
	Asset      domainMedia.Asset
	URL        string
	Thumbnails map[string]string
}

// sniffSize is the number of bytes read for MIME detection.
const sniffSize = 512

// countingReader wraps an io.Reader and counts bytes read.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// Upload stores a file and creates an asset record.
// When an ImageProcessor is configured, thumbnails are generated for each preset.
func (s *Service) Upload(ctx context.Context, input UploadInput) (*UploadResult, error) {
	// Sniff actual MIME type from file content instead of trusting client header.
	buf := make([]byte, sniffSize)
	n, err := io.ReadAtLeast(input.File, buf, 1)
	if err != nil {
		return nil, apperror.Validation("unable to read file content")
	}
	detected := http.DetectContentType(buf[:n])
	allowed := AllowedMimeTypes
	if input.PrivateDownload {
		allowed = AllowedPrivateDownloadMimeTypes
	}
	maybeSVG := !input.PrivateDownload && svgCandidate(detected)
	if !allowed[detected] && !maybeSVG {
		return nil, apperror.Validation(fmt.Sprintf("unsupported file type: %s", detected))
	}

	// Buffer entire file: needed for both storage save and thumbnail generation.
	var fileBuf bytes.Buffer
	fileBuf.Write(buf[:n])
	if _, err := io.Copy(&fileBuf, input.File); err != nil {
		return nil, apperror.Validation("unable to read file content")
	}
	fileBytes := fileBuf.Bytes()

	// Sanitize filename: strip directory components, reject traversal attempts.
	safeFilename := filepath.Base(input.Filename)
	if safeFilename == "." || safeFilename == ".." || strings.ContainsAny(safeFilename, "/\\") {
		return nil, apperror.Validation("invalid filename")
	}

	var svg *svgResult
	if maybeSVG {
		if len(fileBytes) > MaxSVGBytes {
			return nil, apperror.Validation(fmt.Sprintf("SVG files may be at most %d bytes", MaxSVGBytes))
		}
		clean, svgErr := sanitizeSVG(fileBytes)
		if errors.Is(svgErr, errNotSVG) {
			return nil, apperror.Validation(fmt.Sprintf("unsupported file type: %s", detected))
		}
		if svgErr != nil {
			return nil, apperror.Validation(svgErr.Error())
		}
		svg = &clean
		detected = "image/svg+xml"
		fileBytes = clean.Data
		safeFilename = strings.TrimSuffix(safeFilename, filepath.Ext(safeFilename)) + ".svg"
	} else if ext := strings.ToLower(filepath.Ext(safeFilename)); ext == ".svg" || ext == ".svgz" {
		// Served by extension: a non-SVG named .svg would be sent as SVG.
		return nil, apperror.Validation("the file is named " + ext + " but is not an SVG image")
	} else if detected == "application/pdf" {
		// Served by extension: a PDF keeps a .pdf name (PR-1962c).
		safeFilename = strings.TrimSuffix(safeFilename, filepath.Ext(safeFilename)) + ".pdf"
	} else if ext == ".pdf" {
		return nil, apperror.Validation("the file is named .pdf but is not a PDF")
	}
	fileSize := int64(len(fileBytes))
	if detected == "application/pdf" && s.maxPDFBytes > 0 && fileSize > s.maxPDFBytes {
		return nil, apperror.Validation(fmt.Sprintf("PDF files may be at most %d bytes", s.maxPDFBytes))
	}
	if detected != "application/pdf" && s.maxFileBytes > 0 && fileSize > s.maxFileBytes {
		return nil, apperror.Validation(fmt.Sprintf("file exceeds maximum upload size of %d bytes", s.maxFileBytes))
	}

	assetID := id.New()
	dir := "uploads/" + assetID
	if input.PrivateDownload {
		dir = domainMedia.PrivateDownloadsPrefix + assetID
	}
	path := dir + "/" + safeFilename

	if err := s.storage.Save(path, bytes.NewReader(fileBytes)); err != nil {
		return nil, fmt.Errorf("media: save file: %w", err)
	}

	// Generate thumbnails when a processor is configured. Private PDF/ZIP and
	// ICO favicons are stored as-is; the processor cannot re-encode them.
	thumbPaths := make(map[string]string)
	if s.processor != nil && len(s.presets) > 0 && thumbnailMime(detected) {
		webpConvert := s.webpEnabled && (detected == "image/jpeg" || detected == "image/png")
		for _, preset := range s.presets {
			thumbPath := dir + "/" + preset.Name + "/" + safeFilename
			resized, resizeErr := s.processor.Resize(bytes.NewReader(fileBytes), domainMedia.ResizeOpts{
				Width:    preset.Width,
				Height:   preset.Height,
				Fit:      preset.Fit,
				MimeType: detected,
			})
			if resizeErr != nil {
				s.log.Warn("media: thumbnail generation failed", map[string]interface{}{
					"preset": preset.Name,
					"error":  resizeErr.Error(),
				})
				continue
			}

			// Buffer resized bytes so the reader can be consumed by storage.Save.
			var resizedBuf bytes.Buffer
			if _, copyErr := io.Copy(&resizedBuf, resized); copyErr != nil {
				s.log.Warn("media: thumbnail buffer failed", map[string]interface{}{
					"preset": preset.Name,
					"error":  copyErr.Error(),
				})
				continue
			}
			resizedBytes := resizedBuf.Bytes()

			if saveErr := s.storage.Save(thumbPath, bytes.NewReader(resizedBytes)); saveErr != nil {
				s.log.Warn("media: thumbnail save failed", map[string]interface{}{
					"preset": preset.Name,
					"error":  saveErr.Error(),
				})
				continue
			}
			thumbPaths[preset.Name] = thumbPath

			// Generate WebP variant alongside the original-format thumbnail.
			if webpConvert {
				webpName := webpFilename(safeFilename)
				if webpName == safeFilename {
					// Skip — source already has .webp extension; paths would collide.
					continue
				}
				webpPath := dir + "/" + preset.Name + "/" + webpName
				webpData, webpErr := s.processor.Resize(bytes.NewReader(fileBytes), domainMedia.ResizeOpts{
					Width:    preset.Width,
					Height:   preset.Height,
					Fit:      preset.Fit,
					Quality:  s.webpQuality,
					MimeType: "image/webp",
				})
				if webpErr != nil {
					s.log.Warn("media: webp conversion failed", map[string]interface{}{
						"preset": preset.Name,
						"error":  webpErr.Error(),
					})
				} else if saveErr := s.storage.Save(webpPath, webpData); saveErr != nil {
					s.log.Warn("media: webp save failed", map[string]interface{}{
						"preset": preset.Name,
						"error":  saveErr.Error(),
					})
				} else {
					thumbPaths[preset.Name+"_webp"] = webpPath
				}
			}
		}
	}

	asset, err := domainMedia.NewAsset(assetID, path, safeFilename, detected, fileSize)
	if err != nil {
		if delErr := s.storage.Delete(path); delErr != nil {
			s.log.Error("media: rollback delete failed", delErr, map[string]interface{}{"path": path})
		}
		for tName, tPath := range thumbPaths {
			if delErr := s.storage.Delete(tPath); delErr != nil {
				s.log.Error("media: rollback thumbnail delete failed", delErr, map[string]interface{}{"preset": tName, "path": tPath})
			}
		}
		return nil, fmt.Errorf("media: create asset: %w", err)
	}
	asset.Thumbnails = thumbPaths
	if thumbnailMime(detected) {
		recordImageSize(&asset, fileBytes)
	}
	if svg != nil && svg.Width > 0 { // svgSize gives both sides or neither
		asset.Meta[MetaWidth] = svg.Width // NewAsset makes the map
		asset.Meta[MetaHeight] = svg.Height
	}

	if err := s.assets.Save(ctx, &asset); err != nil {
		if delErr := s.storage.Delete(path); delErr != nil {
			s.log.Error("media: rollback delete failed", delErr, map[string]interface{}{"path": path})
		}
		for tName, tPath := range thumbPaths {
			if delErr := s.storage.Delete(tPath); delErr != nil {
				s.log.Error("media: rollback thumbnail delete failed", delErr, map[string]interface{}{"preset": tName, "path": tPath})
			}
		}
		return nil, fmt.Errorf("media: persist asset: %w", err)
	}

	s.log.Info("media.asset.uploaded", map[string]interface{}{
		"asset_id": asset.ID,
		"path":     asset.Path,
		"filename": asset.Filename,
		"size":     asset.Size,
	})

	if pubErr := s.bus.Publish(ctx, event.New(domainMedia.EventAssetUploaded, "media.service", domainMedia.AssetEventData{
		AssetID:  asset.ID,
		Path:     asset.Path,
		Filename: asset.Filename,
		MimeType: asset.MimeType,
	})); pubErr != nil {
		s.log.Warn("media: publish event failed", map[string]interface{}{
			"event":    domainMedia.EventAssetUploaded,
			"asset_id": asset.ID,
			"error":    pubErr.Error(),
		})
	}

	// Build thumbnail URLs from stored paths.
	thumbURLs := make(map[string]string, len(thumbPaths))
	for name, tp := range thumbPaths {
		thumbURLs[name] = s.storage.URL(tp)
	}

	res := &UploadResult{
		Asset:      asset,
		URL:        s.storage.URL(asset.Path),
		Thumbnails: thumbURLs,
	}
	if svg != nil {
		res.Sanitized = true
		res.SVGRemoved = svg.Removed
	}
	return res, nil
}

// List returns a page of assets with resolved public URLs.
func (s *Service) List(ctx context.Context, f domainMedia.ListFilter) ([]AssetView, error) {
	assets, err := s.assets.List(ctx, f)
	if err != nil {
		return nil, err
	}
	views := make([]AssetView, 0, len(assets))
	for i := range assets {
		views = append(views, s.assetView(assets[i]))
	}
	return views, nil
}

// PublicImageURL returns the permanent public URL for an image asset id.
// Private-download / private-blob assets are rejected (site branding must be
// public), and so are public files that are not images, such as a PDF
// (PR-1962c).
func (s *Service) PublicImageURL(ctx context.Context, assetID string) (string, error) {
	assetID = strings.TrimSpace(assetID)
	if assetID == "" {
		return "", apperror.Validation("media asset id must not be empty")
	}
	asset, err := s.assets.FindByID(ctx, assetID)
	if err != nil {
		return "", err
	}
	if asset == nil {
		return "", apperror.Validation("media asset not found")
	}
	if domainMedia.IsPrivatePath(asset.Path) {
		return "", apperror.Validation("media asset is not publicly addressable")
	}
	if !strings.HasPrefix(asset.MimeType, "image/") {
		return "", apperror.Validation("media asset is not an image")
	}
	return s.storage.URL(asset.Path), nil
}

// Delete removes an asset row first, then its stored files.
//
// Order is intentional (PR-1074 review): delete the assets row before the
// blob. ON DELETE RESTRICT on downloadable_files rejects the row delete when
// still attached; an orphan blob after a failed storage delete is recoverable.
// A missing join after a successful blob-first delete is not.
func (s *Service) Delete(ctx context.Context, assetID string) error {
	asset, err := s.assets.FindByID(ctx, assetID)
	if err != nil {
		return err
	}
	if asset == nil {
		return apperror.NotFound("asset not found")
	}

	if err := s.checkInUse(ctx, asset); err != nil {
		return err
	}
	if s.assetGrants == nil {
		return apperror.Internal("media: asset grant counter is not configured")
	}
	// Purge + live count + asset row delete: one TX when possible so a
	// live-grant rejection rolls back the expired/revoked purge.
	if err := s.deleteAssetRowPurgingGrants(ctx, asset.ID); err != nil {
		return err
	}

	// Unlisting is complete once the assets row is gone. Blob/thumbnail
	// storage errors are logged; do not 500 a successful unlist (orphan
	// blobs are recoverable). Always publish EventAssetDeleted after the
	// row delete so listeners see the asset as gone.
	if err := s.storage.Delete(asset.Path); err != nil {
		s.log.Warn("media: blob delete failed after asset row removed", map[string]interface{}{
			"asset_id": asset.ID,
			"path":     asset.Path,
			"error":    err.Error(),
		})
	}
	for name, path := range asset.Thumbnails {
		if err := s.storage.Delete(path); err != nil {
			s.log.Warn("media: thumbnail delete failed", map[string]interface{}{
				"asset_id": asset.ID,
				"preset":   name,
				"path":     path,
				"error":    err.Error(),
			})
		}
	}

	s.log.Info("media.asset.deleted", map[string]interface{}{
		"asset_id": asset.ID,
		"path":     asset.Path,
		"filename": asset.Filename,
	})

	if pubErr := s.bus.Publish(ctx, event.New(domainMedia.EventAssetDeleted, "media.service", domainMedia.AssetEventData{
		AssetID:  asset.ID,
		Path:     asset.Path,
		Filename: asset.Filename,
		MimeType: asset.MimeType,
	})); pubErr != nil {
		s.log.Warn("media: publish event failed", map[string]interface{}{
			"event":    domainMedia.EventAssetDeleted,
			"asset_id": asset.ID,
			"error":    pubErr.Error(),
		})
	}

	return nil
}

// checkInUse refuses an asset that a downloadable product, a product image,
// a store logo or favicon, or a hero block uses (live download grants are
// counted by Delete inside its transaction).
func (s *Service) checkInUse(ctx context.Context, asset *domainMedia.Asset) error {
	if s.assetAttachments == nil {
		return apperror.Internal("media: asset attachment counter is not configured")
	}
	n, err := s.assetAttachments.CountByAssetID(ctx, asset.ID)
	if err != nil {
		return fmt.Errorf("media: count asset attachments: %w", err)
	}
	if n > 0 {
		return apperror.Validation("asset is still attached to a downloadable product")
	}
	if err := s.checkProductImages(ctx, asset); err != nil {
		return err
	}
	return s.checkAssetUses(ctx, asset)
}

// checkProductImages refuses to delete an asset that products still show as
// featured or gallery image, naming up to productImagesListed of them. A
// product saved with the asset after this check keeps a broken image (no
// lock; same as before PR-2124).
func (s *Service) checkProductImages(ctx context.Context, asset *domainMedia.Asset) error {
	if s.productImages == nil {
		return apperror.Internal("media: product image check is not configured")
	}
	products, err := s.productImages.ListUsingImage(ctx, asset.ID, s.storage.URL(asset.Path), productImagesListed+1)
	if err != nil {
		return fmt.Errorf("media: list products using image: %w", err)
	}
	if len(products) == 0 {
		return nil
	}
	more := len(products) > productImagesListed
	if more {
		products = products[:productImagesListed]
	}
	names := make([]string, len(products))
	for i, p := range products {
		names[i] = fmt.Sprintf("%s (%s)", p.Name, p.Slug)
	}
	list := strings.Join(names, ", ")
	if more {
		list += " and more"
	}
	return apperror.Conflict("media file is used as a product image: " + list + "; remove it from those products first")
}

// useLabels names each kind of use in the in-use error.
var useLabels = map[domainMedia.AssetUseKind]string{
	domainMedia.UseStoreLogo:       "store logo",
	domainMedia.UseStoreFavicon:    "store favicon",
	domainMedia.UseHeroBlock:       "hero block",
	domainMedia.UseProductDocument: "product document",
}

// checkAssetUses refuses to delete an asset that a store shows as its logo
// or favicon, a hero block shows as its image, or a product lists as a
// document (PR-1962c2), naming up to
// assetUsesListed of them. Without it the logo would silently go (the
// site identity row keeps ON DELETE SET NULL) and the hero would lose its
// image.
func (s *Service) checkAssetUses(ctx context.Context, asset *domainMedia.Asset) error {
	if s.assetUses == nil {
		return apperror.Internal("media: asset use check is not configured")
	}
	uses, err := s.assetUses.ListAssetUses(ctx, asset.ID, s.storage.URL(asset.Path), assetUsesListed+1)
	if err != nil {
		return fmt.Errorf("media: list asset uses: %w", err)
	}
	if len(uses) == 0 {
		return nil
	}
	more := len(uses) > assetUsesListed
	if more {
		uses = uses[:assetUsesListed]
	}
	names := make([]string, len(uses))
	for i, u := range uses {
		names[i] = fmt.Sprintf("%s (%s)", useLabels[u.Kind], u.Name)
	}
	list := strings.Join(names, ", ")
	if more {
		list += " and more"
	}
	return apperror.Conflict("media file is in use: " + list + "; choose another file there first")
}

// deleteAssetRowPurgingGrants removes expired/revoked grant rows then the
// assets row. Preferred path: one TX (purge → live count → delete) so a
// live-grant rejection rolls the purge back. Fallback (no TX wiring): count
// live first so rejected deletes never erase grant history.
func (s *Service) deleteAssetRowPurgingGrants(ctx context.Context, assetID string) error {
	binder, canBind := s.assetGrants.(grantTXBinder)
	assetsTX, assetsBind := s.assets.(interface {
		WithTx(tx *sql.Tx) domainMedia.AssetRepository
	})
	if s.txStarter != nil && canBind && binder.BindsTx() && assetsBind {
		tx, err := s.txStarter.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("media: begin tx: %w", err)
		}
		defer tx.Rollback()

		grants := binder.WithTxRepository(tx)
		if grants == nil {
			return apperror.Internal("media: grant repository missing after WithTx")
		}
		if _, err := grants.DeleteExpiredOrRevokedByAssetID(ctx, assetID); err != nil {
			return fmt.Errorf("media: purge expired/revoked grants: %w", err)
		}
		gn, err := grants.CountByAssetID(ctx, assetID)
		if err != nil {
			return fmt.Errorf("media: count asset grants: %w", err)
		}
		if gn > 0 {
			return apperror.Validation("asset is referenced by a download grant")
		}
		if err := assetsTX.WithTx(tx).Delete(ctx, assetID); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("media: commit asset delete: %w", err)
		}
		return nil
	}

	// Fallback: refuse before purge when live grants exist.
	gn, err := s.assetGrants.CountByAssetID(ctx, assetID)
	if err != nil {
		return fmt.Errorf("media: count asset grants: %w", err)
	}
	if gn > 0 {
		return apperror.Validation("asset is referenced by a download grant")
	}
	if purger, ok := s.assetGrants.(interface {
		DeleteExpiredOrRevokedByAssetID(ctx context.Context, assetID string) (int, error)
	}); ok {
		if _, err := purger.DeleteExpiredOrRevokedByAssetID(ctx, assetID); err != nil {
			return fmt.Errorf("media: purge expired/revoked grants: %w", err)
		}
	}
	return s.assets.Delete(ctx, assetID)
}

func (s *Service) assetView(asset domainMedia.Asset) AssetView {
	thumbURLs := make(map[string]string, len(asset.Thumbnails))
	for name, path := range asset.Thumbnails {
		thumbURLs[name] = s.storage.URL(path)
	}
	return AssetView{
		Asset:      asset,
		URL:        s.storage.URL(asset.Path),
		Thumbnails: thumbURLs,
	}
}

// webpFilename replaces the file extension with .webp.
func webpFilename(filename string) string {
	ext := filepath.Ext(filename)
	if ext == "" {
		return filename + ".webp"
	}
	return filename[:len(filename)-len(ext)] + ".webp"
}
