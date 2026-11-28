import { cpSync, existsSync, mkdirSync, rmSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const rootDir = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const srcDir = resolve(rootDir, '..', 'docs', 'screenshots')
const dstDir = resolve(rootDir, 'public', 'screenshots')

if (!existsSync(srcDir)) {
  throw new Error(`Missing screenshots source directory: ${srcDir}`)
}

rmSync(dstDir, { recursive: true, force: true })
mkdirSync(dstDir, { recursive: true })
cpSync(srcDir, dstDir, { recursive: true })
console.log(`Synced screenshots: ${srcDir} -> ${dstDir}`)
