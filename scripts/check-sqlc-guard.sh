#!/usr/bin/env bash
# Mechanical guard: prevent hand-written DML/SELECT SQL from creeping back into Go service packages.
# All application queries belong in db/queries/*.sql or examples/sample-commerce/db/queries/*.sql
# and must be generated via `make sqlc`.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"

python3 - <<'PY'
import pathlib, re, sys

root = pathlib.Path(".")
pattern = re.compile(
    r'\.(?:Query|QueryRow|Exec)\([^)]*(?:`|")[\s\n]*(?:SELECT|INSERT|UPDATE|DELETE|WITH)\b',
    re.MULTILINE,
)

violations = []
for base in ("internal", "examples/sample-commerce"):
    base_path = root / base
    if not base_path.exists():
        continue
    for path in sorted(base_path.rglob("*.go")):
        rel = path.as_posix()
        if rel.startswith("internal/db/sqlc/") or rel.startswith("examples/sample-commerce/sqlc/"):
            continue
        if rel.endswith("_test.go"):
            continue
        text = path.read_text(encoding="utf-8")
        lines = text.splitlines()
        for m in pattern.finditer(text):
            line_no = text.count("\n", 0, m.start()) + 1
            prev_line = lines[line_no - 2] if line_no >= 2 else ""
            curr_line = lines[line_no - 1]
            if "sqlc:ignore" in prev_line or "sqlc:ignore" in curr_line:
                continue
            violations.append(f"{rel}:{line_no}: {curr_line.strip()}")

if violations:
    print("ERROR: Hand-written SQL detected outside sqlc query files:")
    for v in violations:
        print(" ", v)
    print("\nFix: Move the query to db/queries/*.sql (or examples/sample-commerce/db/queries/*.sql) and run 'make sqlc'.")
    print("     For extension-specific SQL (e.g. ParadeDB operators) that sqlc cannot parse, add '// sqlc:ignore <reason>' on the line above.")
    sys.exit(1)

print("sqlc guard OK: zero unauthorized raw SQL calls in service packages.")
PY
