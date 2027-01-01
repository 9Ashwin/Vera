package adkruntime

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/skilltoolset"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
)

const safeSkillSystemInstruction = `You can use specialized customer-support Operating Procedure 'skills' to handle domain workflows accurately.

Each skill contains a SKILL.md playbook and optional reference documents under references/ or assets/.
Follow these rules strictly:
1. When a skill matches the customer's request, follow it carefully — if the matching playbook is already provided in [Preloaded Active Service SOP], follow it directly without calling load_skill again; otherwise call load_skill with name="<SKILL_NAME>" before executing policy-sensitive actions.
2. Follow the loaded procedure step by step in order.
3. Use load_skill_resource only to read supporting reference documents (such as references/* or assets/*). Never attempt to execute scripts or shell commands.`

var validSkillNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// SkillRecord represents a dynamic workspace-editable SOP playbook (e.g. from PG workspace_skills).
type SkillRecord struct {
	Slug        string
	Name        string
	Description string
	Content     string
	Enabled     bool
}

// WorkspaceSkillProvider supplies enabled dynamic skills for a workspace without coupling
// internal/adkruntime directly to a specific workspace repository implementation.
type WorkspaceSkillProvider interface {
	ListEnabledSkills(ctx context.Context, workspaceID string) ([]SkillRecord, error)
}

// WorkspaceSkillProviderFunc adapts a plain function to WorkspaceSkillProvider.
type WorkspaceSkillProviderFunc func(ctx context.Context, workspaceID string) ([]SkillRecord, error)

// ListEnabledSkills implements WorkspaceSkillProvider.
func (fn WorkspaceSkillProviderFunc) ListEnabledSkills(ctx context.Context, workspaceID string) ([]SkillRecord, error) {
	return fn(ctx, workspaceID)
}

// MergedSkillSourceConfig configures MergedSkillSource.
type MergedSkillSourceConfig struct {
	EmbeddedFS  fs.FS
	WorkspaceID string
	Provider    WorkspaceSkillProvider
}

type resolvedSkill struct {
	frontmatter  *skill.Frontmatter
	instructions string
	fromEmbedded bool
}

// MergedSkillSource implements ADK's skill.Source by merging embedded SKILL.md playbooks
// with dynamic workspace skills (dynamic workspace records take precedence on matching slugs).
// It enforces strict name/path validation and never exposes shell/bash/code-execution scripts or tools.
type MergedSkillSource struct {
	embeddedFS  fs.FS
	workspaceID string
	provider    WorkspaceSkillProvider
}

var _ skill.Source = (*MergedSkillSource)(nil)

// NewMergedSkillSource creates a MergedSkillSource from embedded fs.FS and/or dynamic workspace skills.
func NewMergedSkillSource(cfg MergedSkillSourceConfig) *MergedSkillSource {
	return &MergedSkillSource{
		embeddedFS:  cfg.EmbeddedFS,
		workspaceID: strings.TrimSpace(cfg.WorkspaceID),
		provider:    cfg.Provider,
	}
}

// NewSkillToolset constructs an ADK skilltoolset.SkillToolset with Vera's safe, non-executing
// system instructions.
func NewSkillToolset(ctx context.Context, src skill.Source) (tool.Toolset, error) {
	if src == nil {
		return nil, errors.New("adkruntime: skill source is nil")
	}
	return skilltoolset.New(ctx, skilltoolset.Config{
		Source:            src,
		Name:              "vera_skills",
		SystemInstruction: safeSkillSystemInstruction,
	})
}

// ValidateSkillName enforces Vera's strict skill identifier redline and rejects path traversal.
func ValidateSkillName(name string) error {
	if name == "" || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("%w: %q", skill.ErrInvalidSkillName, name)
	}
	if !validSkillNameRe.MatchString(name) {
		return fmt.Errorf("%w: %q must match %s", skill.ErrInvalidSkillName, name, validSkillNameRe.String())
	}
	return nil
}

// ValidateSkillResourcePath validates a relative skill resource path, rejecting traversal,
// absolute paths, backslashes, and any executable scripts/ subtree.
func ValidateSkillResourcePath(rel string) (string, error) {
	if rel == "" {
		return "", nil
	}
	if strings.Contains(rel, `\`) || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("%w: %q", skill.ErrInvalidResourcePath, rel)
	}
	for seg := range strings.SplitSeq(rel, "/") {
		if seg == ".." || seg == "." || seg == "" {
			return "", fmt.Errorf("%w: path traversal not allowed in %q", skill.ErrInvalidResourcePath, rel)
		}
	}
	cleaned := path.Clean(rel)
	if cleaned == "." {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: %q", skill.ErrInvalidResourcePath, rel)
	}
	if isForbiddenSkillResource(cleaned) {
		return "", fmt.Errorf("%w: executable scripts are forbidden (%q)", skill.ErrInvalidResourcePath, rel)
	}
	return cleaned, nil
}

func isForbiddenSkillResource(cleanedPath string) bool {
	lower := strings.ToLower(cleanedPath)
	if lower == "scripts" || strings.HasPrefix(lower, "scripts/") {
		return true
	}
	for _, ext := range []string{".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".py", ".rb", ".pl", ".exe"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// ListFrontmatters returns sorted frontmatters across embedded and dynamic workspace skills.
func (s *MergedSkillSource) ListFrontmatters(ctx context.Context) ([]*skill.Frontmatter, error) {
	catalog, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*skill.Frontmatter, 0, len(catalog))
	for _, entry := range catalog {
		out = append(out, cloneFrontmatter(entry.frontmatter))
	}
	slices.SortFunc(out, func(a, b *skill.Frontmatter) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

// LoadFrontmatter returns the frontmatter for one skill by validated name.
func (s *MergedSkillSource) LoadFrontmatter(ctx context.Context, name string) (*skill.Frontmatter, error) {
	if err := ValidateSkillName(name); err != nil {
		return nil, err
	}
	catalog, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	entry, ok := catalog[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	return cloneFrontmatter(entry.frontmatter), nil
}

// LoadInstructions returns the markdown instruction body for one skill by validated name.
func (s *MergedSkillSource) LoadInstructions(ctx context.Context, name string) (string, error) {
	if err := ValidateSkillName(name); err != nil {
		return "", err
	}
	catalog, err := s.loadCatalog(ctx)
	if err != nil {
		return "", err
	}
	entry, ok := catalog[name]
	if !ok {
		return "", fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	return entry.instructions, nil
}

// ListResources returns non-executable resource paths inside an embedded skill directory.
// Workspace DB skills only store markdown instructions and have no filesystem resources.
func (s *MergedSkillSource) ListResources(ctx context.Context, name, subpath string) ([]string, error) {
	if err := ValidateSkillName(name); err != nil {
		return nil, err
	}
	cleanedSub, err := ValidateSkillResourcePath(subpath)
	if err != nil {
		return nil, err
	}

	catalog, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	entry, ok := catalog[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	if !entry.fromEmbedded || s.embeddedFS == nil {
		return []string{}, nil
	}

	root := name
	if cleanedSub != "" {
		root = path.Join(name, cleanedSub)
	}
	info, statErr := fs.Stat(s.embeddedFS, root)
	if statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			return []string{}, nil
		}
		return nil, fmt.Errorf("adkruntime: stat skill resources %q: %w", root, statErr)
	}
	if !info.IsDir() {
		return []string{}, nil
	}

	var resources []string
	walkErr := fs.WalkDir(s.embeddedFS, root, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		rel := strings.TrimPrefix(p, name+"/")
		if p == name {
			return nil
		}
		if d.IsDir() {
			if isForbiddenSkillResource(rel) {
				return fs.SkipDir
			}
			return nil
		}
		if rel == "SKILL.md" || isForbiddenSkillResource(rel) {
			return nil
		}
		resources = append(resources, rel)
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("adkruntime: walk skill resources: %w", walkErr)
	}
	slices.Sort(resources)
	return resources, nil
}

// LoadResource opens a safe, non-executable resource within an embedded skill directory.
func (s *MergedSkillSource) LoadResource(ctx context.Context, name, resourcePath string) (io.ReadCloser, error) {
	if err := ValidateSkillName(name); err != nil {
		return nil, err
	}
	if strings.TrimSpace(resourcePath) == "" {
		return nil, fmt.Errorf("%w: empty resource path", skill.ErrInvalidResourcePath)
	}
	cleanedPath, err := ValidateSkillResourcePath(resourcePath)
	if err != nil {
		return nil, err
	}
	if cleanedPath == "" || cleanedPath == "SKILL.md" {
		return nil, fmt.Errorf("%w: %q", skill.ErrInvalidResourcePath, resourcePath)
	}

	catalog, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	entry, ok := catalog[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	if !entry.fromEmbedded || s.embeddedFS == nil {
		return nil, fmt.Errorf("%w: %q", skill.ErrResourceNotFound, resourcePath)
	}

	f, openErr := s.embeddedFS.Open(path.Join(name, cleanedPath))
	if openErr != nil {
		if errors.Is(openErr, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %q", skill.ErrResourceNotFound, resourcePath)
		}
		return nil, fmt.Errorf("adkruntime: open skill resource: %w", openErr)
	}
	return f, nil
}

// OverlaySkillSource wraps a base skill.Source with validated in-memory SkillRecord overrides
// so candidate SKILL.md mutations can be evaluated in isolation without mutating PostgreSQL.
type OverlaySkillSource struct {
	base      skill.Source
	overrides map[string]resolvedSkill
}

var _ skill.Source = (*OverlaySkillSource)(nil)

// NewOverlaySkillSource creates an immutable in-memory skill overlay over base.
// Invalid slugs or disabled records are ignored; all overrides reject executable script resources.
func NewOverlaySkillSource(base skill.Source, overrides map[string]SkillRecord) skill.Source {
	if len(overrides) == 0 {
		return base
	}
	resolved := make(map[string]resolvedSkill, len(overrides))
	for rawSlug, rec := range overrides {
		slug := strings.TrimSpace(rawSlug)
		if err := ValidateSkillName(slug); err != nil {
			continue
		}
		if rec.Slug == "" {
			rec.Slug = slug
		}
		if strings.TrimSpace(rec.Content) == "" {
			continue
		}
		fm, body := parseDynamicSkillRecord(slug, rec)
		fm.AllowedTools = filterSafeAllowedTools(fm.AllowedTools)
		resolved[slug] = resolvedSkill{
			frontmatter:  fm,
			instructions: strings.TrimSpace(body),
			fromEmbedded: false,
		}
	}
	if len(resolved) == 0 {
		return base
	}
	return &OverlaySkillSource{
		base:      base,
		overrides: resolved,
	}
}

// ListFrontmatters returns merged sorted frontmatters with in-memory overrides taking precedence.
func (s *OverlaySkillSource) ListFrontmatters(ctx context.Context) ([]*skill.Frontmatter, error) {
	merged := make(map[string]*skill.Frontmatter)
	if s.base != nil {
		baseFMs, err := s.base.ListFrontmatters(ctx)
		if err != nil {
			return nil, err
		}
		for _, fm := range baseFMs {
			if fm != nil {
				merged[fm.Name] = cloneFrontmatter(fm)
			}
		}
	}
	for slug, ov := range s.overrides {
		merged[slug] = cloneFrontmatter(ov.frontmatter)
	}
	out := make([]*skill.Frontmatter, 0, len(merged))
	for _, fm := range merged {
		out = append(out, fm)
	}
	slices.SortFunc(out, func(a, b *skill.Frontmatter) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

// LoadFrontmatter returns the overridden frontmatter if present, otherwise delegates to base.
func (s *OverlaySkillSource) LoadFrontmatter(ctx context.Context, name string) (*skill.Frontmatter, error) {
	if err := ValidateSkillName(name); err != nil {
		return nil, err
	}
	if ov, ok := s.overrides[name]; ok {
		return cloneFrontmatter(ov.frontmatter), nil
	}
	if s.base == nil {
		return nil, fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	return s.base.LoadFrontmatter(ctx, name)
}

// LoadInstructions returns the overridden markdown body if present, otherwise delegates to base.
func (s *OverlaySkillSource) LoadInstructions(ctx context.Context, name string) (string, error) {
	if err := ValidateSkillName(name); err != nil {
		return "", err
	}
	if ov, ok := s.overrides[name]; ok {
		return ov.instructions, nil
	}
	if s.base == nil {
		return "", fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	return s.base.LoadInstructions(ctx, name)
}

// ListResources returns empty resources for overridden skills or delegates to base.
func (s *OverlaySkillSource) ListResources(ctx context.Context, name, subpath string) ([]string, error) {
	if err := ValidateSkillName(name); err != nil {
		return nil, err
	}
	if _, err := ValidateSkillResourcePath(subpath); err != nil {
		return nil, err
	}
	if _, ok := s.overrides[name]; ok {
		return []string{}, nil
	}
	if s.base == nil {
		return nil, fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	return s.base.ListResources(ctx, name, subpath)
}

// LoadResource blocks resource lookup on in-memory overrides and delegates non-overridden skills to base.
func (s *OverlaySkillSource) LoadResource(ctx context.Context, name, resourcePath string) (io.ReadCloser, error) {
	if err := ValidateSkillName(name); err != nil {
		return nil, err
	}
	cleanedPath, err := ValidateSkillResourcePath(resourcePath)
	if err != nil {
		return nil, err
	}
	if cleanedPath == "" || cleanedPath == "SKILL.md" {
		return nil, fmt.Errorf("%w: %q", skill.ErrInvalidResourcePath, resourcePath)
	}
	if _, ok := s.overrides[name]; ok {
		return nil, fmt.Errorf("%w: %q", skill.ErrResourceNotFound, resourcePath)
	}
	if s.base == nil {
		return nil, fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	return s.base.LoadResource(ctx, name, resourcePath)
}

// FilteredSkillSource wraps a base skill.Source and exposes only skills whose normalized
// slug appears in allowedSlugs. Non-allowed slugs return skill.ErrSkillNotFound.
type FilteredSkillSource struct {
	base    skill.Source
	allowed map[string]bool
}

var _ skill.Source = (*FilteredSkillSource)(nil)

// NewFilteredSkillSource restricts base to allowedSlugs.
// An empty list is unrestricted. A nonempty list with no valid names grants nothing.
func NewFilteredSkillSource(base skill.Source, allowedSlugs []string) skill.Source {
	if base == nil || len(allowedSlugs) == 0 {
		return base
	}
	allowed := make(map[string]bool, len(allowedSlugs))
	for _, raw := range allowedSlugs {
		slug := strings.ToLower(strings.TrimSpace(raw))
		if slug == "" || ValidateSkillName(slug) != nil {
			continue
		}
		allowed[slug] = true
	}
	return &FilteredSkillSource{
		base:    base,
		allowed: allowed,
	}
}

func (s *FilteredSkillSource) isAllowed(name string) bool {
	return s.allowed[strings.ToLower(strings.TrimSpace(name))]
}

// ListFrontmatters returns only allowlisted skill frontmatters from base.
func (s *FilteredSkillSource) ListFrontmatters(ctx context.Context) ([]*skill.Frontmatter, error) {
	all, err := s.base.ListFrontmatters(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*skill.Frontmatter, 0, len(all))
	for _, fm := range all {
		if fm != nil && s.isAllowed(fm.Name) {
			out = append(out, cloneFrontmatter(fm))
		}
	}
	return out, nil
}

// LoadFrontmatter returns the frontmatter for name if allowlisted, otherwise skill.ErrSkillNotFound.
func (s *FilteredSkillSource) LoadFrontmatter(ctx context.Context, name string) (*skill.Frontmatter, error) {
	if err := ValidateSkillName(name); err != nil {
		return nil, err
	}
	if !s.isAllowed(name) {
		return nil, fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	return s.base.LoadFrontmatter(ctx, name)
}

// LoadInstructions returns markdown instructions for name if allowlisted, otherwise skill.ErrSkillNotFound.
func (s *FilteredSkillSource) LoadInstructions(ctx context.Context, name string) (string, error) {
	if err := ValidateSkillName(name); err != nil {
		return "", err
	}
	if !s.isAllowed(name) {
		return "", fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	return s.base.LoadInstructions(ctx, name)
}

// ListResources returns skill resources for name if allowlisted, otherwise skill.ErrSkillNotFound.
func (s *FilteredSkillSource) ListResources(ctx context.Context, name, subpath string) ([]string, error) {
	if err := ValidateSkillName(name); err != nil {
		return nil, err
	}
	if _, err := ValidateSkillResourcePath(subpath); err != nil {
		return nil, err
	}
	if !s.isAllowed(name) {
		return nil, fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	return s.base.ListResources(ctx, name, subpath)
}

// LoadResource opens a skill resource for name if allowlisted, otherwise skill.ErrSkillNotFound.
func (s *FilteredSkillSource) LoadResource(ctx context.Context, name, resourcePath string) (io.ReadCloser, error) {
	if err := ValidateSkillName(name); err != nil {
		return nil, err
	}
	cleanedPath, err := ValidateSkillResourcePath(resourcePath)
	if err != nil {
		return nil, err
	}
	if cleanedPath == "" || cleanedPath == "SKILL.md" {
		return nil, fmt.Errorf("%w: %q", skill.ErrInvalidResourcePath, resourcePath)
	}
	if !s.isAllowed(name) {
		return nil, fmt.Errorf("%w: %q", skill.ErrSkillNotFound, name)
	}
	return s.base.LoadResource(ctx, name, resourcePath)
}

func (s *MergedSkillSource) loadCatalog(ctx context.Context) (map[string]resolvedSkill, error) {
	catalog := make(map[string]resolvedSkill)

	if s.embeddedFS != nil {
		entries, err := fs.ReadDir(s.embeddedFS, ".")
		if err != nil {
			return nil, fmt.Errorf("adkruntime: read embedded skills dir: %w", err)
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			dirName := entry.Name()
			if err := ValidateSkillName(dirName); err != nil {
				continue
			}
			raw, readErr := fs.ReadFile(s.embeddedFS, path.Join(dirName, "SKILL.md"))
			if readErr != nil {
				if errors.Is(readErr, fs.ErrNotExist) {
					continue
				}
				return nil, fmt.Errorf("adkruntime: read embedded skill %q: %w", dirName, readErr)
			}
			fm, body, parseErr := skill.ParseBytes(raw)
			if parseErr != nil {
				return nil, fmt.Errorf("adkruntime: parse embedded skill %q: %w", dirName, parseErr)
			}
			if fm.Name != dirName {
				return nil, fmt.Errorf("%w: embedded skill dir %q != frontmatter name %q", skill.ErrInvalidFrontmatter, dirName, fm.Name)
			}
			fm.AllowedTools = filterSafeAllowedTools(fm.AllowedTools)
			catalog[dirName] = resolvedSkill{
				frontmatter:  fm,
				instructions: strings.TrimSpace(body),
				fromEmbedded: true,
			}
		}
	}

	if s.provider != nil {
		records, err := s.provider.ListEnabledSkills(ctx, s.workspaceID)
		if err != nil {
			return nil, fmt.Errorf("adkruntime: list workspace skills: %w", err)
		}
		for _, rec := range records {
			slug := strings.TrimSpace(rec.Slug)
			if !rec.Enabled {
				// A workspace can explicitly disable a built-in playbook.
				delete(catalog, slug)
				continue
			}
			if err := ValidateSkillName(slug); err != nil {
				continue
			}
			// Seeding copies the built-in body into the workspace. Keep its read-only
			// references until the workspace replaces those instructions.
			builtin := catalog[slug]
			fm, body := parseDynamicSkillRecord(slug, rec)
			fm.AllowedTools = filterSafeAllowedTools(fm.AllowedTools)
			catalog[slug] = resolvedSkill{
				frontmatter:  fm,
				instructions: strings.TrimSpace(body),
				fromEmbedded: builtin.fromEmbedded && builtin.instructions == strings.TrimSpace(body),
			}
		}
	}

	return catalog, nil
}

func parseDynamicSkillRecord(slug string, rec SkillRecord) (*skill.Frontmatter, string) {
	rawContent := strings.TrimSpace(rec.Content)
	if strings.HasPrefix(rawContent, "---\n") || strings.HasPrefix(rawContent, "---\r\n") {
		if fm, body, err := skill.ParseBytes([]byte(rawContent)); err == nil {
			fm.Name = slug
			if fm.Description == "" {
				fm.Description = cmp.Or(strings.TrimSpace(rec.Description), strings.TrimSpace(rec.Name), slug)
			}
			return fm, body
		}
	}
	desc := cmp.Or(strings.TrimSpace(rec.Description), strings.TrimSpace(rec.Name), slug)
	return &skill.Frontmatter{
		Name:        slug,
		Description: desc,
	}, rawContent
}

func filterSafeAllowedTools(tools []string) []string {
	if len(tools) == 0 {
		return nil
	}
	safe := make([]string, 0, len(tools))
	for _, t := range tools {
		trimmed := strings.TrimSpace(t)
		if trimmed == "" || IsForbiddenToolName(trimmed) {
			continue
		}
		safe = append(safe, trimmed)
	}
	return safe
}

func cloneFrontmatter(fm *skill.Frontmatter) *skill.Frontmatter {
	if fm == nil {
		return nil
	}
	cp := *fm
	cp.AllowedTools = slices.Clone(fm.AllowedTools)
	if fm.Metadata != nil {
		cp.Metadata = make(map[string]string, len(fm.Metadata))
		for k, v := range fm.Metadata {
			cp.Metadata[k] = v
		}
	}
	return &cp
}
