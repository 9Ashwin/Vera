package adkruntime

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/adk/v2/artifact"
	"google.golang.org/genai"

	"github.com/9Ashwin/vera/internal/db/sqlc"
)

const userArtifactPrefix = "user:"

// PGArtifactService is a native pgx/sqlc PostgreSQL implementation of ADK's artifact.Service.
type PGArtifactService struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

var _ artifact.Service = (*PGArtifactService)(nil)

// NewPGArtifactService creates a PostgreSQL-backed ADK artifact.Service.
func NewPGArtifactService(pool *pgxpool.Pool) *PGArtifactService {
	return &PGArtifactService{
		pool:    pool,
		queries: sqlc.New(pool),
	}
}

func resolveArtifactScope(sessionID, fileName string) (effectiveSessionID string, userScoped bool) {
	if strings.HasPrefix(fileName, userArtifactPrefix) {
		return "", true
	}
	return sessionID, false
}

func validateSafeArtifactFileName(name string) error {
	if strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		return fmt.Errorf("invalid artifact filename %q: path traversal and separators are forbidden", name)
	}
	return nil
}

// Save stores a new monotonically increasing version (starting at 0) of an artifact.
func (s *PGArtifactService) Save(ctx context.Context, req *artifact.SaveRequest) (*artifact.SaveResponse, error) {
	if req == nil {
		return nil, errors.New("adkruntime: save artifact request is nil")
	}
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("request validation failed: %w", err)
	}
	if err := validateSafeArtifactFileName(req.FileName); err != nil {
		return nil, err
	}

	effectiveSessionID, _ := resolveArtifactScope(req.SessionID, req.FileName)

	var mimeType string
	var payload []byte
	switch {
	case req.Part.InlineData != nil:
		mimeType = cmp.Or(req.Part.InlineData.MIMEType, "application/octet-stream")
		payload = append([]byte(nil), req.Part.InlineData.Data...)
	case req.Part.Text != "":
		mimeType = "text/plain"
		payload = []byte(req.Part.Text)
	default:
		return nil, errors.New("invalid save request: Part.InlineData or Part.Text has to be set")
	}

	metaMap := make(map[string]any, len(req.CustomMetadata))
	for k, v := range req.CustomMetadata {
		metaMap[k] = fmt.Sprint(v)
	}
	metaJSON, err := marshalStateMap(metaMap)
	if err != nil {
		return nil, fmt.Errorf("adkruntime: marshal artifact metadata: %w", err)
	}

	const maxAttempts = 5
	for attempt := range maxAttempts {
		ver, txErr := s.insertNextVersion(ctx, req.AppName, req.UserID, effectiveSessionID, req.FileName, mimeType, payload, metaJSON)
		if txErr == nil {
			return &artifact.SaveResponse{Version: ver}, nil
		}
		if pgErr, ok := errors.AsType[*pgconn.PgError](txErr); ok && pgErr.Code == "23505" && attempt < maxAttempts-1 {
			continue
		}
		return nil, txErr
	}
	return nil, errors.New("adkruntime: exceeded retries saving artifact version")
}

func (s *PGArtifactService) insertNextVersion(
	ctx context.Context,
	appName, userID, sessionID, fileName, mimeType string,
	payload []byte,
	metaJSON json.RawMessage,
) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("adkruntime: begin save artifact tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	txq := s.queries.WithTx(tx)

	maxVer, err := txq.GetMaxADKArtifactVersion(ctx, sqlc.GetMaxADKArtifactVersionParams{
		AppName:   appName,
		UserID:    userID,
		SessionID: sessionID,
		Filename:  fileName,
	})
	if err != nil {
		return 0, fmt.Errorf("adkruntime: get max artifact version: %w", err)
	}
	nextVer := maxVer + 1

	row, err := txq.InsertADKArtifact(ctx, sqlc.InsertADKArtifactParams{
		AppName:        appName,
		UserID:         userID,
		SessionID:      sessionID,
		Filename:       fileName,
		Version:        nextVer,
		MimeType:       mimeType,
		Payload:        payload,
		CustomMetadata: metaJSON,
	})
	if err != nil {
		return 0, fmt.Errorf("adkruntime: insert artifact: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("adkruntime: commit artifact: %w", err)
	}
	return row.Version, nil
}

// Load retrieves a specific version or the latest version of an artifact.
func (s *PGArtifactService) Load(ctx context.Context, req *artifact.LoadRequest) (*artifact.LoadResponse, error) {
	if req == nil {
		return nil, errors.New("adkruntime: load artifact request is nil")
	}
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("request validation failed: %w", err)
	}
	if err := validateSafeArtifactFileName(req.FileName); err != nil {
		return nil, err
	}

	effectiveSessionID, _ := resolveArtifactScope(req.SessionID, req.FileName)

	var row sqlc.AdkArtifact
	var err error
	if req.Version != nil {
		row, err = s.queries.GetADKArtifactByVersion(ctx, sqlc.GetADKArtifactByVersionParams{
			AppName:   req.AppName,
			UserID:    req.UserID,
			SessionID: effectiveSessionID,
			Filename:  req.FileName,
			Version:   *req.Version,
		})
	} else {
		row, err = s.queries.GetLatestADKArtifact(ctx, sqlc.GetLatestADKArtifactParams{
			AppName:   req.AppName,
			UserID:    req.UserID,
			SessionID: effectiveSessionID,
			Filename:  req.FileName,
		})
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("artifact %q not found: %w", req.FileName, fs.ErrNotExist)
		}
		return nil, fmt.Errorf("adkruntime: load artifact: %w", err)
	}

	return &artifact.LoadResponse{Part: artifactRowToPart(row)}, nil
}

func artifactRowToPart(row sqlc.AdkArtifact) *genai.Part {
	if row.MimeType == "text/plain" {
		return genai.NewPartFromText(string(row.Payload))
	}
	data := append([]byte(nil), row.Payload...)
	return genai.NewPartFromBytes(data, cmp.Or(row.MimeType, "application/octet-stream"))
}

// Delete removes one version or all versions of an artifact idempotently.
func (s *PGArtifactService) Delete(ctx context.Context, req *artifact.DeleteRequest) error {
	if req == nil {
		return errors.New("adkruntime: delete artifact request is nil")
	}
	if err := req.Validate(); err != nil {
		return fmt.Errorf("request validation failed: %w", err)
	}
	if err := validateSafeArtifactFileName(req.FileName); err != nil {
		return err
	}

	effectiveSessionID, _ := resolveArtifactScope(req.SessionID, req.FileName)
	if req.Version != nil {
		_, err := s.queries.DeleteADKArtifactVersion(ctx, sqlc.DeleteADKArtifactVersionParams{
			AppName:   req.AppName,
			UserID:    req.UserID,
			SessionID: effectiveSessionID,
			Filename:  req.FileName,
			Version:   *req.Version,
		})
		if err != nil {
			return fmt.Errorf("adkruntime: delete artifact version: %w", err)
		}
		return nil
	}

	_, err := s.queries.DeleteADKArtifactAllVersions(ctx, sqlc.DeleteADKArtifactAllVersionsParams{
		AppName:   req.AppName,
		UserID:    req.UserID,
		SessionID: effectiveSessionID,
		Filename:  req.FileName,
	})
	if err != nil {
		return fmt.Errorf("adkruntime: delete artifact versions: %w", err)
	}
	return nil
}

// List returns distinct session-scoped and user-scoped artifact filenames visible in the session.
func (s *PGArtifactService) List(ctx context.Context, req *artifact.ListRequest) (*artifact.ListResponse, error) {
	if req == nil {
		return nil, errors.New("adkruntime: list artifacts request is nil")
	}
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("request validation failed: %w", err)
	}

	names, err := s.queries.ListADKArtifactFilenames(ctx, sqlc.ListADKArtifactFilenamesParams{
		AppName:   req.AppName,
		UserID:    req.UserID,
		SessionID: req.SessionID,
	})
	if err != nil {
		return nil, fmt.Errorf("adkruntime: list artifacts: %w", err)
	}
	return &artifact.ListResponse{FileNames: names}, nil
}

// Versions returns all stored version numbers for an artifact, or wraps fs.ErrNotExist if absent.
func (s *PGArtifactService) Versions(ctx context.Context, req *artifact.VersionsRequest) (*artifact.VersionsResponse, error) {
	if req == nil {
		return nil, errors.New("adkruntime: artifact versions request is nil")
	}
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("request validation failed: %w", err)
	}
	if err := validateSafeArtifactFileName(req.FileName); err != nil {
		return nil, err
	}

	effectiveSessionID, _ := resolveArtifactScope(req.SessionID, req.FileName)
	versions, err := s.queries.ListADKArtifactVersions(ctx, sqlc.ListADKArtifactVersionsParams{
		AppName:   req.AppName,
		UserID:    req.UserID,
		SessionID: effectiveSessionID,
		Filename:  req.FileName,
	})
	if err != nil {
		return nil, fmt.Errorf("adkruntime: list artifact versions: %w", err)
	}
	if len(versions) == 0 {
		return nil, fmt.Errorf("artifact %q not found: %w", req.FileName, fs.ErrNotExist)
	}
	return &artifact.VersionsResponse{Versions: versions}, nil
}

// GetArtifactVersion retrieves metadata for a specific or latest version of an artifact.
func (s *PGArtifactService) GetArtifactVersion(ctx context.Context, req *artifact.GetArtifactVersionRequest) (*artifact.GetArtifactVersionResponse, error) {
	if req == nil {
		return nil, errors.New("adkruntime: get artifact version request is nil")
	}
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("request validation failed: %w", err)
	}
	if err := validateSafeArtifactFileName(req.FileName); err != nil {
		return nil, err
	}

	effectiveSessionID, userScoped := resolveArtifactScope(req.SessionID, req.FileName)

	var (
		version   int64
		mimeType  string
		rawMeta   json.RawMessage
		createdAt pgtype.Timestamptz
		err       error
	)
	if req.Version != nil {
		row, gErr := s.queries.GetADKArtifactVersionMeta(ctx, sqlc.GetADKArtifactVersionMetaParams{
			AppName:   req.AppName,
			UserID:    req.UserID,
			SessionID: effectiveSessionID,
			Filename:  req.FileName,
			Version:   *req.Version,
		})
		err = gErr
		version = row.Version
		mimeType = row.MimeType
		rawMeta = row.CustomMetadata
		createdAt = row.CreatedAt
	} else {
		row, gErr := s.queries.GetLatestADKArtifactVersionMeta(ctx, sqlc.GetLatestADKArtifactVersionMetaParams{
			AppName:   req.AppName,
			UserID:    req.UserID,
			SessionID: effectiveSessionID,
			Filename:  req.FileName,
		})
		err = gErr
		version = row.Version
		mimeType = row.MimeType
		rawMeta = row.CustomMetadata
		createdAt = row.CreatedAt
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("artifact %q not found: %w", req.FileName, fs.ErrNotExist)
		}
		return nil, fmt.Errorf("adkruntime: get artifact version metadata: %w", err)
	}

	customMeta, err := unmarshalStateMap(rawMeta)
	if err != nil {
		return nil, fmt.Errorf("adkruntime: decode artifact custom metadata: %w", err)
	}
	// Ensure values are strings per ADK's ArtifactVersion contract.
	for k, v := range customMeta {
		customMeta[k] = fmt.Sprint(v)
	}

	var canonicalURI string
	if userScoped {
		canonicalURI = fmt.Sprintf(
			"postgres://apps/%s/users/%s/artifacts/%s/versions/%d",
			url.PathEscape(req.AppName),
			url.PathEscape(req.UserID),
			url.PathEscape(req.FileName),
			version,
		)
	} else {
		canonicalURI = fmt.Sprintf(
			"postgres://apps/%s/users/%s/sessions/%s/artifacts/%s/versions/%d",
			url.PathEscape(req.AppName),
			url.PathEscape(req.UserID),
			url.PathEscape(req.SessionID),
			url.PathEscape(req.FileName),
			version,
		)
	}

	return &artifact.GetArtifactVersionResponse{
		ArtifactVersion: &artifact.ArtifactVersion{
			Version:        version,
			CanonicalURI:   canonicalURI,
			CustomMetadata: customMeta,
			CreateTime:     createdAt.Time.UTC(),
			MimeType:       mimeType,
		},
	}, nil
}
