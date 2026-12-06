import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const webRoot = path.resolve(__dirname, '..')
const localesDir = path.join(webRoot, 'src', 'i18n', 'locales')

function flatten(obj, prefix = '', out = {}) {
  for (const [k, v] of Object.entries(obj)) {
    const full = prefix ? `${prefix}.${k}` : k
    if (typeof v === 'string') {
      out[full] = v
    } else if (v && typeof v === 'object' && !Array.isArray(v)) {
      flatten(v, full, out)
    } else {
      throw new Error(`Invalid locale entry at ${full}: expected string or nested object`)
    }
  }
  return out
}

function extractPlaceholders(str) {
  return [...str.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort()
}

const en = flatten(JSON.parse(fs.readFileSync(path.join(localesDir, 'en.json'), 'utf8')))
const zh = flatten(JSON.parse(fs.readFileSync(path.join(localesDir, 'zh.json'), 'utf8')))

let failed = false

const enKeys = new Set(Object.keys(en))
const zhKeys = new Set(Object.keys(zh))

const missingInZh = [...enKeys].filter((k) => !zhKeys.has(k))
const extraInZh = [...zhKeys].filter((k) => !enKeys.has(k))

if (missingInZh.length > 0) {
  console.error('Keys missing in zh.json:', missingInZh)
  failed = true
}
if (extraInZh.length > 0) {
  console.error('Extra keys only in zh.json:', extraInZh)
  failed = true
}

for (const key of enKeys) {
  if (!zhKeys.has(key)) continue
  const pEn = extractPlaceholders(en[key]).join(',')
  const pZh = extractPlaceholders(zh[key]).join(',')
  if (pEn !== pZh) {
    console.error(`Placeholder mismatch for "${key}": en=[${pEn}] zh=[${pZh}]`)
    failed = true
  }
}

// Ratchet guard: pages & components already migrated to @/i18n must never regress with hardcoded CJK.
const cjkRe = /[\u4e00-\u9fff]/
const allowLineRe = /(简体中文|keywords:|kw:|\/\/|^\s*\*)/
const lockedZeroCJKFiles = [
  'src/pages/DeskEvalsPage.tsx',
  'src/pages/DeskTicketsPage.tsx',
  'src/pages/DeskMetricsPage.tsx',
  'src/pages/DeskApprovalsPage.tsx',
  'src/pages/DeskLayout.tsx',
  'src/pages/DeskLoginPage.tsx',
  'src/pages/DeskInvitePage.tsx',
  'src/pages/DeskRuntimePage.tsx',
  'src/pages/VisitorChatPage.tsx',
  'src/components/AgentProfilesPanel.tsx',
  'src/components/WorkspaceSkillsPanel.tsx',
]

for (const rel of lockedZeroCJKFiles) {
  const full = path.join(webRoot, rel)
  if (!fs.existsSync(full)) continue
  const lines = fs.readFileSync(full, 'utf8').split('\n')
  lines.forEach((line, idx) => {
    if (cjkRe.test(line) && !allowLineRe.test(line)) {
      console.error(`i18n regression (hardcoded CJK in locked file): ${rel}:${idx + 1}: ${line.trim().slice(0, 100)}`)
      failed = true
    }
  })
}

function walkSourceFiles(dir) {
  const out = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      out.push(...walkSourceFiles(full))
    } else if (entry.isFile() && (entry.name.endsWith('.ts') || entry.name.endsWith('.tsx'))) {
      out.push(full)
    }
  }
  return out
}

// Optional strict check: report any hardcoded CJK literals across all components/pages when --strict is passed
const strict = process.argv.includes('--strict')
if (strict) {
  const scanDirs = [path.join(webRoot, 'src', 'components'), path.join(webRoot, 'src', 'pages')]
  let leaks = 0
  for (const dir of scanDirs) {
    for (const full of walkSourceFiles(dir)) {
      const lines = fs.readFileSync(full, 'utf8').split('\n')
      lines.forEach((line, idx) => {
        if (cjkRe.test(line) && !allowLineRe.test(line)) {
          console.error(`Hardcoded CJK: ${path.relative(webRoot, full)}:${idx + 1}: ${line.trim().slice(0, 100)}`)
          leaks++
        }
      })
    }
  }
  if (leaks > 0) {
    console.error(`Total hardcoded CJK lines: ${leaks}`)
    failed = true
  }
}

if (failed) {
  process.exit(1)
}
console.log(`i18n check OK: ${enKeys.size} keys verified across en.json & zh.json${strict ? ' (0 CJK leaks)' : ''}`)
