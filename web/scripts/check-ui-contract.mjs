#!/usr/bin/env node
// Mechanical UI token & primitive contract guard for Vera (inspired by memoh/scripts/check-ui-contract.mjs).
// Enforces:
//   1. Zero invalid `hsl(var(--...))` wrapping oklch tokens (hard fail, zero tolerance).
//   2. Zero new raw hex colors in packages/ui/src/components/ outside Avatar.tsx preset gradients.
//   3. Zero raw Tailwind rainbow palette classes (emerald/rose/amber/sky/indigo/...) or arbitrary [#hex] utility colors.
//   4. Zero legacy hardcoded rgba(16,27,30,...) borders/shadows.
//   5. Ratcheted `fixed inset-0` overlay count in web/src/ (prefer ModalDialog/FormDialogShell/ImageLightbox).

import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const WEB_DIR = path.resolve(__dirname, '..')
const REPO_ROOT = path.resolve(WEB_DIR, '..')
const UI_SRC_DIR = path.join(REPO_ROOT, 'packages', 'ui', 'src')
const UI_COMPONENTS_DIR = path.join(UI_SRC_DIR, 'components')
const WEB_SRC_DIR = path.join(WEB_DIR, 'src')

const OVERLAY_BASELINE = {
  'src/components/storefront/StorefrontShopView.tsx': 1,
  'src/components/storefront/WeComKFModal.tsx': 1,
  'src/components/storefront/StorefrontPolicyModal.tsx': 1,
  'src/components/storefront/StorefrontAuthModal.tsx': 1,
  'src/components/layout/DeskMobileNavDrawer.tsx': 2,
  'src/components/OnboardingWizard.tsx': 2,
  'src/components/workbench/WorkbenchDetailsDrawer.tsx': 1,
}

const RAW_HEX_ALLOWLIST = new Set(['Avatar.tsx'])

const RAINBOW_CLASS_RE =
  /\b(?:bg|text|border|ring|fill)-(?:emerald|rose|amber|teal|sky|blue|purple|violet|indigo|orange|cyan|green|yellow|red|pink|fuchsia|lime|slate)-/
const ARBITRARY_HEX_CLASS_RE = /\b(?:bg|text|border|ring)-\[#[0-9a-fA-F]{3,8}\]/
const LEGACY_RGBA_RE = /rgba\(16,\s*27,\s*30/

function walk(dir, exts) {
  const out = []
  if (!fs.existsSync(dir)) return out
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      out.push(...walk(full, exts))
    } else if (exts.some((ext) => entry.name.endsWith(ext))) {
      out.push(full)
    }
  }
  return out
}

const errors = []

// 1. Check invalid hsl(var(--...)) across packages/ui/src & web/src
for (const file of [...walk(UI_SRC_DIR, ['.ts', '.tsx', '.css']), ...walk(WEB_SRC_DIR, ['.ts', '.tsx', '.css'])]) {
  const text = fs.readFileSync(file, 'utf8')
  const rel = path.relative(REPO_ROOT, file)
  if (/\bhsl\(\s*var\(/i.test(text)) {
    errors.push(`${rel}: invalid hsl(var(--...)) wrapping oklch token`)
  }
}

// 2. Check raw hex literals in packages/ui/src/components/
for (const file of walk(UI_COMPONENTS_DIR, ['.ts', '.tsx'])) {
  const base = path.basename(file)
  if (RAW_HEX_ALLOWLIST.has(base)) continue
  const lines = fs.readFileSync(file, 'utf8').split(/\r?\n/)
  const rel = path.relative(REPO_ROOT, file)
  lines.forEach((line, idx) => {
    if (line.includes('ui-allow-hex')) return
    const match = line.match(/#[0-9a-fA-F]{3,8}\b/)
    if (match) {
      errors.push(`${rel}:${idx + 1}: raw hex color ${match[0]} in @vera/ui component (use tokens.css var)`)
    }
  })
}

// 3. Enforce semantic tokens (zero rainbow Tailwind palettes, arbitrary [#hex] classes, or legacy rgba(16,27,30))
for (const file of [...walk(UI_SRC_DIR, ['.ts', '.tsx']), ...walk(WEB_SRC_DIR, ['.ts', '.tsx'])]) {
  const rel = path.relative(REPO_ROOT, file)
  const lines = fs.readFileSync(file, 'utf8').split(/\r?\n/)
  lines.forEach((line, idx) => {
    if (line.includes('ui-allow-palette')) return
    const rainbow = line.match(RAINBOW_CLASS_RE)
    if (rainbow) {
      errors.push(`${rel}:${idx + 1}: raw Tailwind palette class '${rainbow[0]}...' (use semantic token or @vera/ui Badge)`)
    }
    const arbHex = line.match(ARBITRARY_HEX_CLASS_RE)
    if (arbHex) {
      errors.push(`${rel}:${idx + 1}: arbitrary hex class '${arbHex[0]}' (use tokens.css var)`)
    }
    if (LEGACY_RGBA_RE.test(line)) {
      errors.push(`${rel}:${idx + 1}: legacy rgba(16,27,30,...) color (use var(--border) or var(--muted-foreground))`)
    }
  })
}

// 4. Ratchet hand-rolled fixed inset-0 overlays in web/src/
for (const file of walk(WEB_SRC_DIR, ['.tsx'])) {
  const rel = path.relative(WEB_DIR, file).replaceAll(path.sep, '/')
  const lines = fs.readFileSync(file, 'utf8').split(/\r?\n/)
  let count = 0
  lines.forEach((line) => {
    if (line.includes('ui-allow-overlay')) return
    if (line.includes('fixed inset-0')) count++
  })
  const allowed = OVERLAY_BASELINE[rel] ?? 0
  if (count > allowed) {
    errors.push(
      `web/${rel}: found ${count} 'fixed inset-0' overlay(s) (ratchet ceiling ${allowed}); use ModalDialog/FormDialogShell/ImageLightbox from @vera/ui`,
    )
  }
}

if (errors.length > 0) {
  console.error('UI contract check failed:')
  for (const err of errors) console.error('  -', err)
  process.exit(1)
}
console.log(
  'UI contract check passed (0 invalid hsl(var()), 0 raw hex/rainbow palette classes, 0 legacy rgba borders, 0 new hand-rolled overlays).',
)
