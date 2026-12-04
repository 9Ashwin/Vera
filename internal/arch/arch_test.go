// Package arch mechanically enforces Vera v2 architectural boundaries,
// dependency layering, single OTel provider ownership, and security invariants
// using Go's AST parser. Every exemption below is deliberate and carries its
// rationale; removing code from an exemption list is always safe, while adding
// to one requires an explicit architectural decision.
package arch

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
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
		"internal/opspro",
		"internal/channel",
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
			name: "core_v2_foundation",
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

// TestNoDirectSQLInV2ServicePackages ensures all SQL access in v2 service
// packages flows through generated internal/db/sqlc queries rather than
// hand-written Exec/Query/QueryRow/SendBatch calls.
func TestNoDirectSQLInV2ServicePackages(t *testing.T) {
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
					t.Errorf("%s:%d calls .%s(...): direct SQL is forbidden in v2 service packages; use internal/db/sqlc", relPath, pos.Line, sel.Sel.Name)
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
	phase4Data, err := os.ReadFile(filepath.Join(root, "internal", "handlers", "phase4.go"))
	if err != nil {
		t.Fatalf("read phase4.go: %v", err)
	}
	if strings.Contains(string(phase4Data), "__VERA_WIDGET_DEFAULTS__") {
		t.Fatal("phase4.go must not inline duplicate widget SDK JS; serve widgetsdk.Script")
	}
}
