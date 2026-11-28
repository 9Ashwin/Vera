package evalstudio

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
)

// DatasetFixture represents a versioned evaluation dataset loaded from testdata/evals/*.json.
type DatasetFixture struct {
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Description string            `json:"description"`
	Cases       []CreateCaseInput `json:"cases"`
}

// LoadDatasetFixture reads and parses a JSON evaluation dataset fixture from path.
func LoadDatasetFixture(path string) (DatasetFixture, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return DatasetFixture{}, fmt.Errorf("read eval fixture %s: %w", path, err)
	}
	var fixture DatasetFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		return DatasetFixture{}, fmt.Errorf("parse eval fixture %s: %w", path, err)
	}
	if fixture.Name == "" || len(fixture.Cases) == 0 {
		return DatasetFixture{}, fmt.Errorf("eval fixture %s must define name and at least one case", path)
	}
	return fixture, nil
}

// SeedDatasetFromFixture idempotently upserts a DatasetFixture and all its cases into workspaceID.
func (s *Service) SeedDatasetFromFixture(ctx context.Context, workspaceID uuid.UUID, fixture DatasetFixture) error {
	version := fixture.Version
	if version == "" {
		version = "v1"
	}
	ds, err := s.queries.UpsertEvalDataset(ctx, sqlc.UpsertEvalDatasetParams{
		WorkspaceID: toPGUUID(workspaceID),
		Name:        fixture.Name,
		Version:     version,
		Description: fixture.Description,
	})
	if err != nil {
		return err
	}
	dsID := uuid.UUID(ds.ID.Bytes)
	for _, c := range fixture.Cases {
		if _, err := s.UpsertCase(ctx, workspaceID, dsID, c, nil); err != nil {
			return err
		}
	}
	return nil
}

// findTestdataFile walks up from the working directory to locate a relative file under testdata/.
func findTestdataFile(relPath string) (string, bool) {
	wd, err := os.Getwd()
	if err != nil {
		return "", false
	}
	dir := wd
	for range 5 {
		candidate := filepath.Join(dir, relPath)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", false
}
