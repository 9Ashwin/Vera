// Package arch mechanically enforces Vera v2 architectural boundaries,
// dependency layering, single OTel provider ownership, and security invariants
// using Go's AST parser. Every exemption below is deliberate and carries its
// rationale; removing code from an exemption list is always safe, while adding
// to one requires an explicit architectural decision.
package arch

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const modulePrefix = "github.com/9Ashwin/vera/"

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate arch test file")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

// goFiles returns non-test .go files under dir (relative to root) as
// slash-separated paths relative to the repository root.
func goFiles(t *testing.T, root, dir string) []string {
	t.Helper()
	return collectGoFiles(t, root, dir, false)
}

// allGoFiles returns all .go files (including *_test.go) under dir as
// slash-separated paths relative to the repository root.
func allGoFiles(t *testing.T, root, dir string) []string {
	t.Helper()
	return collectGoFiles(t, root, dir, true)
}

func collectGoFiles(t *testing.T, root, dir string, includeTests bool) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") ||
			(!includeTests && strings.HasSuffix(p, "_test.go")) {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	if len(files) == 0 {
		t.Fatalf("expected at least one Go file under %s", dir)
	}
	slices.Sort(files)
	return files
}

func parseFile(t *testing.T, root, relPath string, mode parser.Mode) (*token.FileSet, *ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(root, relPath), nil, mode)
	if err != nil {
		t.Fatalf("parse %s: %v", relPath, err)
	}
	return fset, file
}

func fileImports(t *testing.T, root, relPath string) []string {
	t.Helper()
	_, file := parseFile(t, root, relPath, parser.ImportsOnly)
	result := make([]string, 0, len(file.Imports))
	for _, imp := range file.Imports {
		result = append(result, strings.Trim(imp.Path.Value, `"`))
	}
	return result
}

func isPackageOrChild(imp, packagePath string) bool {
	return imp == packagePath || strings.HasPrefix(imp, packagePath+"/")
}

// TestNoTwilightImports guarantees the retired twilight dependency never
// re-enters Go source imports or go.mod directives.
func TestNoTwilightImports(t *testing.T) {
	root := repoRoot(t)
	const retiredModule = "github.com/felinics/twilight"

	for _, dir := range []string{"cmd", "internal", "eval"} {
		for _, relPath := range allGoFiles(t, root, dir) {
			for _, imp := range fileImports(t, root, relPath) {
				if isPackageOrChild(imp, retiredModule) {
					t.Errorf("%s imports %s: retired felinics/twilight dependency is forbidden", relPath, imp)
				}
			}
		}
	}

	goModPath := filepath.Join(root, "go.mod")
	data, err := os.ReadFile(goModPath)
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	lineNo := 0
	for rawLine := range strings.SplitSeq(string(data), "\n") {
		lineNo++
		code, _, _ := strings.Cut(rawLine, "//")
		if strings.Contains(strings.ToLower(code), "felinics/twilight") {
			t.Errorf("go.mod:%d references felinics/twilight: retired dependency must not appear in require/replace directives", lineNo)
		}
	}
}

// TestSingleTracerProvider enforces that global OpenTelemetry TracerProvider
// and LoggerProvider registration happens exclusively through
// google.golang.org/adk/v2/telemetry's SetGlobalOtelProviders().
func TestSingleTracerProvider(t *testing.T) {
	root := repoRoot(t)
	forbiddenFuncs := []string{"SetTracerProvider", "SetLoggerProvider"}

	for _, dir := range []string{"cmd", "internal"} {
		for _, relPath := range goFiles(t, root, dir) {
			fset, file := parseFile(t, root, relPath, 0)

			otelAliases := map[string]bool{"otel": true}
			dotImported := false
			for _, imp := range file.Imports {
				impPath := strings.Trim(imp.Path.Value, `"`)
				if impPath != "go.opentelemetry.io/otel" && impPath != "go.opentelemetry.io/otel/log/global" {
					continue
				}
				switch {
				case imp.Name == nil:
					otelAliases[path.Base(impPath)] = true
				case imp.Name.Name == ".":
					dotImported = true
				case imp.Name.Name != "_":
					otelAliases[imp.Name.Name] = true
				}
			}

			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fn := call.Fun.(type) {
				case *ast.SelectorExpr:
					if !slices.Contains(forbiddenFuncs, fn.Sel.Name) {
						return true
					}
					if ident, ok := fn.X.(*ast.Ident); ok && otelAliases[ident.Name] {
						pos := fset.Position(call.Pos())
						t.Errorf("%s:%d calls %s.%s: register global OTel providers exclusively via adk/v2/telemetry SetGlobalOtelProviders()", relPath, pos.Line, ident.Name, fn.Sel.Name)
					}
				case *ast.Ident:
					if dotImported && slices.Contains(forbiddenFuncs, fn.Name) {
						pos := fset.Position(call.Pos())
						t.Errorf("%s:%d calls %s via dot-imported OTel package: register global OTel providers exclusively via adk/v2/telemetry SetGlobalOtelProviders()", relPath, pos.Line, fn.Name)
					}
				}
				return true
			})
		}
	}
}

// TestNoShellOrCodeExecutionInSupportCore prevents customer-facing runtime and
// tool packages from executing arbitrary OS processes or low-level syscalls.
func TestNoShellOrCodeExecutionInSupportCore(t *testing.T) {
	root := repoRoot(t)
	supportCoreDirs := []string{
		"internal/assistant",
		"internal/adkruntime",
		"internal/ecommerce",
		"internal/handoff",
		"internal/knowledge",
		"internal/memory",
		"internal/netguard",
		"internal/opspro",
		"internal/channel",
		"internal/turn",
		"internal/evalstudio",
	}

	// Narrowly scoped exemption: document ingestion uses Poppler's pdftotext as
	// an optional CJK PDF parser fallback with fixed binary and flags only.
	osExecExempt := map[string]string{
		"internal/knowledge/parser.go": "optional Poppler pdftotext fallback for uploaded CJK PDF extraction; fixed binary and flags only",
	}

	for _, dir := range supportCoreDirs {
		for _, relPath := range goFiles(t, root, dir) {
			importsOSExec := false
			for _, imp := range fileImports(t, root, relPath) {
				switch {
				case isPackageOrChild(imp, "syscall"):
					t.Errorf("%s imports %s: syscall is forbidden in customer-facing support core packages", relPath, imp)
				case isPackageOrChild(imp, "os/exec"):
					if _, ok := osExecExempt[relPath]; !ok {
						t.Errorf("%s imports %s: os/exec is forbidden in customer-facing support core packages", relPath, imp)
					} else {
						importsOSExec = true
					}
				}
			}

			if importsOSExec {
				verifyExemptPDFToTextExecOnly(t, root, relPath)
			}
		}
	}
}

func verifyExemptPDFToTextExecOnly(t *testing.T, root, relPath string) {
	t.Helper()
	fset, file := parseFile(t, root, relPath, 0)
	shellBinaries := []string{"sh", "bash", "zsh", "/bin/sh", "/bin/bash", "cmd", "cmd.exe", "powershell", "pwsh"}

	execAliases := map[string]bool{}
	for _, imp := range file.Imports {
		if strings.Trim(imp.Path.Value, `"`) != "os/exec" {
			continue
		}
		switch {
		case imp.Name == nil:
			execAliases["exec"] = true
		case imp.Name.Name == ".":
			t.Errorf("%s dot-imports os/exec: dot-importing os/exec is forbidden", relPath)
		case imp.Name.Name != "_":
			execAliases[imp.Name.Name] = true
		}
	}

	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		ident, ok := sel.X.(*ast.Ident)
		if !ok || !execAliases[ident.Name] {
			return true
		}

		pos := fset.Position(call.Pos())
		switch sel.Sel.Name {
		case "LookPath":
			if len(call.Args) != 1 {
				t.Errorf("%s:%d calls %s.LookPath with unexpected arguments", relPath, pos.Line, ident.Name)
				return true
			}
			lit, ok := stringLiteral(call.Args[0])
			if !ok || lit != "pdftotext" {
				t.Errorf("%s:%d calls %s.LookPath(%q): exempted file may only look up pdftotext", relPath, pos.Line, ident.Name, lit)
			}
		case "Command", "CommandContext":
			cmdArgIdx := 0
			if sel.Sel.Name == "CommandContext" {
				cmdArgIdx = 1
			}
			if len(call.Args) > cmdArgIdx {
				if lit, ok := stringLiteral(call.Args[cmdArgIdx]); ok && slices.Contains(shellBinaries, strings.ToLower(lit)) {
					t.Errorf("%s:%d invokes shell binary %q via %s.%s", relPath, pos.Line, lit, ident.Name, sel.Sel.Name)
				}
			}
		}
		return true
	})
}

func stringLiteral(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	v, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return v, true
}

// TestLayerBoundaries enforces acyclic clean layering across internal/.
func TestLayerBoundaries(t *testing.T) {
	root := repoRoot(t)

	rules := []struct {
		name      string
		dirs      []string
		forbidden []string
	}{
		{
			name: "leaf_utilities",
			dirs: []string{
				"internal/redact",
				"internal/modelcatalog",
				"internal/embedpolicy",
				"internal/netguard",
				"internal/coord",
			},
			forbidden: []string{
				"internal/boot",
				"internal/server",
				"internal/handlers",
				"internal/assistant",
				"internal/adkruntime",
				"internal/channel",
				"internal/db",
			},
		},
		{
			name: "provision",
			dirs: []string{
				"internal/provision",
			},
			forbidden: []string{
				"internal/boot",
				"internal/server",
				"internal/handlers",
			},
		},
		{
			name: "runtime_foundation",
			dirs: []string{
				"internal/adkruntime",
				"internal/channel",
				"internal/embedchannel",
				"internal/runtimefence",
				"internal/telemetry",
			},
			forbidden: []string{
				"internal/boot",
				"internal/server",
				"internal/handlers",
			},
		},
		{
			name: "assistant",
			dirs: []string{
				"internal/assistant",
			},
			forbidden: []string{
				"internal/boot",
				"internal/server",
				"internal/handlers",
			},
		},
		{
			name: "turn",
			dirs: []string{
				"internal/turn",
			},
			forbidden: []string{
				"internal/boot",
				"internal/server",
				"internal/handlers",
			},
		},
		{
			name: "evalstudio",
			dirs: []string{
				"internal/evalstudio",
			},
			forbidden: []string{
				"internal/boot",
				"internal/server",
				"internal/handlers",
			},
		},
		{
			name: "handlers",
			dirs: []string{
				"internal/handlers",
			},
			forbidden: []string{
				"internal/boot",
			},
		},
	}

	for _, rule := range rules {
		t.Run(rule.name, func(t *testing.T) {
			for _, dir := range rule.dirs {
				for _, relPath := range allGoFiles(t, root, dir) {
					for _, imp := range fileImports(t, root, relPath) {
						for _, forb := range rule.forbidden {
							if isPackageOrChild(imp, modulePrefix+forb) {
								t.Errorf("%s imports %s: %s must not depend on %s", relPath, imp, dir, forb)
							}
						}
					}
				}
			}
		})
	}
}

// TestNoDirectSQLInRuntimeServicePackages ensures all SQL access in core runtime
// service packages flows through generated internal/db/sqlc queries rather than
// hand-written Exec/Query/QueryRow/SendBatch calls.
func TestNoDirectSQLInRuntimeServicePackages(t *testing.T) {
	root := repoRoot(t)
	dirs := []string{
		"internal/adkruntime",
		"internal/runtimefence",
		"internal/channel",
		"internal/embedchannel",
	}
	forbiddenMethods := []string{"Exec", "Query", "QueryRow", "SendBatch"}

	for _, dir := range dirs {
		for _, relPath := range goFiles(t, root, dir) {
			fset, file := parseFile(t, root, relPath, 0)
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if slices.Contains(forbiddenMethods, sel.Sel.Name) {
					pos := fset.Position(call.Pos())
					t.Errorf("%s:%d calls .%s(...): direct SQL is forbidden in runtime service packages; use internal/db/sqlc", relPath, pos.Line, sel.Sel.Name)
				}
				return true
			})
		}
	}
}

// TestSingleWidgetSDKSource ensures vera-widget.js has a single canonical source
// embedded in internal/handlers/widgetsdk without duplicate public JS or inline HTML/JS copies.
func TestSingleWidgetSDKSource(t *testing.T) {
	root := repoRoot(t)
	canonical := filepath.Join(root, "internal", "handlers", "widgetsdk", "vera-widget.js")
	if _, err := os.Stat(canonical); err != nil {
		t.Fatalf("missing canonical widget SDK at %s: %v", canonical, err)
	}
	duplicate := filepath.Join(root, "web", "public", "vera-widget.js")
	if _, err := os.Stat(duplicate); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("duplicate widget SDK at %s must not exist (single source is internal/handlers/widgetsdk/vera-widget.js)", duplicate)
	}
	suiteData, err := os.ReadFile(filepath.Join(root, "internal", "handlers", "workspace_suite.go"))
	if err != nil {
		t.Fatalf("read workspace_suite.go: %v", err)
	}
	if strings.Contains(string(suiteData), "__VERA_WIDGET_DEFAULTS__") {
		t.Fatal("workspace_suite.go must not inline duplicate widget SDK JS; serve widgetsdk.Script")
	}
}

// TestNoMilestoneNaming prevents development phase/milestone, priority, or internal
// iteration version labels (e.g. phase2, phase4, p0_p1_p2, v2/v3/v6) from appearing
// in code/query filenames or Go symbols. Historical db/migrations filenames stay immutable,
// and external protocol versions require an explicit entry in externalProtocolExempt.
func TestNoMilestoneNaming(t *testing.T) {
	root := repoRoot(t)
	fileMilestoneRe := regexp.MustCompile(`(?i)(^|[_-])(phase\d+|p\d+[_-]p\d+|v[2-9])([_.-]|$)`)
	symMilestoneRe := regexp.MustCompile(`(?:(?i)(?:phase\d+|p0p1p2|p0_p1|[_-]v[2-9]))|(?:V[2-9](?:$|[A-Z_]))`)
	externalProtocolExempt := map[string]string{
		"internal/channel/feishu.go:parseNativeV2Event": "external Feishu webhook schema 2.0",
		"internal/channel/feishu.go:convertV2Event":     "external Feishu webhook schema 2.0",
	}

	for _, dir := range []string{"cmd", "internal", "db/queries"} {
		absDir := filepath.Join(root, filepath.FromSlash(dir))
		err := filepath.WalkDir(absDir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			rel, relErr := filepath.Rel(root, p)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			if fileMilestoneRe.MatchString(path.Base(rel)) {
				t.Errorf("%s uses milestone/iteration naming in filename; name files by business domain instead", rel)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}

	isDisallowedSym := func(relPath, name string) bool {
		if _, exempt := externalProtocolExempt[relPath+":"+name]; exempt {
			return false
		}
		return symMilestoneRe.MatchString(name)
	}

	for _, dir := range []string{"cmd", "internal"} {
		for _, relPath := range allGoFiles(t, root, dir) {
			if strings.HasPrefix(relPath, "internal/db/sqlc/") {
				continue
			}
			fset, file := parseFile(t, root, relPath, 0)
			for _, decl := range file.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					if isDisallowedSym(relPath, d.Name.Name) {
						pos := fset.Position(d.Pos())
						t.Errorf("%s:%d defines func %s using milestone/iteration naming; use domain naming instead", relPath, pos.Line, d.Name.Name)
					}
				case *ast.GenDecl:
					for _, spec := range d.Specs {
						ts, ok := spec.(*ast.TypeSpec)
						if !ok {
							continue
						}
						if isDisallowedSym(relPath, ts.Name.Name) {
							pos := fset.Position(ts.Pos())
							t.Errorf("%s:%d defines type %s using milestone/iteration naming; use domain naming instead", relPath, pos.Line, ts.Name.Name)
						}
						st, ok := ts.Type.(*ast.StructType)
						if !ok || st.Fields == nil {
							continue
						}
						for _, field := range st.Fields.List {
							for _, ident := range field.Names {
								if isDisallowedSym(relPath, ident.Name) {
									pos := fset.Position(ident.Pos())
									t.Errorf("%s:%d defines field %s using milestone/iteration naming; use domain naming instead", relPath, pos.Line, ident.Name)
								}
							}
						}
					}
				}
			}
		}
	}
}

// TestFileLineBudgets enforces default line-count ceilings (<=750 Go, <=800 Web TS/TSX)
// with ratchet-only ceilings for existing oversized legacy files so they can only shrink.
func TestFileLineBudgets(t *testing.T) {
	const (
		defaultMaxGoLines  = 750
		defaultMaxWebLines = 800
	)

	// Ratchet-only legacy Go files (no new exemptions allowed; shrink-only).
	legacyGoLineBudgets := map[string]int{
		"internal/adkruntime/guardrail_plugin.go": 780,
		"internal/adkruntime/session_service.go":  957,
		"internal/assistant/engine.go":            1119,
		"internal/assistant/loop.go":              875,
		"internal/auth/service.go":                818,
		"internal/boot/boot.go":                   887,
		"internal/channel/feishu.go":              1112,
		"internal/channel/im_manager.go":          964,
		"internal/evalstudio/rsi.go":              938,
		"internal/memory/service.go":              897,
	}

	// Ratchet-only legacy Web TS/TSX files (zero exemption for decomposed pages).
	legacyWebLineBudgets := map[string]int{
		"web/src/lib/api.ts":                  1529,
		"web/src/lib/types.ts":                1359,
		"web/src/pages/DeskKnowledgePage.tsx": 1163,
	}

	root := repoRoot(t)

	checkBudgetTree := func(
		roots []string,
		defaultMax int,
		legacy map[string]int,
		include func(rel string) bool,
	) {
		seenLegacy := make(map[string]bool, len(legacy))
		for _, dir := range roots {
			absDir := filepath.Join(root, filepath.FromSlash(dir))
			err := filepath.WalkDir(absDir, func(path string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if d.IsDir() {
					return nil
				}
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				rel = filepath.ToSlash(rel)
				if !include(rel) {
					return nil
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				lines := bytes.Count(data, []byte{'\n'})
				if maxLines, ok := legacy[rel]; ok {
					seenLegacy[rel] = true
					if lines <= defaultMax {
						t.Errorf("%s shrunk to %d lines (<= %d): remove stale entry from legacy budget map", rel, lines, defaultMax)
					} else if lines > maxLines {
						t.Errorf("%s grew to %d lines (legacy ratchet ceiling %d)", rel, lines, maxLines)
					}
					return nil
				}
				if lines > defaultMax {
					t.Errorf("%s has %d lines, exceeding default budget %d", rel, lines, defaultMax)
				}
				return nil
			})
			if err != nil {
				t.Fatalf("walk %s: %v", dir, err)
			}
		}
		for rel := range legacy {
			if !seenLegacy[rel] {
				t.Errorf("legacy budget entry %s no longer exists: remove stale entry", rel)
			}
		}
	}

	checkBudgetTree(
		[]string{"cmd", "internal"},
		defaultMaxGoLines,
		legacyGoLineBudgets,
		func(rel string) bool {
			return strings.HasSuffix(rel, ".go") &&
				!strings.HasSuffix(rel, "_test.go") &&
				!strings.HasSuffix(rel, ".sql.go") &&
				!strings.HasPrefix(rel, "internal/db/sqlc/")
		},
	)

	checkBudgetTree(
		[]string{"web/src"},
		defaultMaxWebLines,
		legacyWebLineBudgets,
		func(rel string) bool {
			return (strings.HasSuffix(rel, ".ts") || strings.HasSuffix(rel, ".tsx")) &&
				!strings.HasSuffix(rel, ".d.ts")
		},
	)
}
