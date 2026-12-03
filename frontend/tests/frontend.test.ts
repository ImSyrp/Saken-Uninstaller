import assert from 'node:assert/strict'
import test from 'node:test'
import { en } from '../src/i18n/en.ts'
import { es } from '../src/i18n/es.ts'
import { ja } from '../src/i18n/ja.ts'
import { pt } from '../src/i18n/pt.ts'
import { ru } from '../src/i18n/ru.ts'
import { zh } from '../src/i18n/zh.ts'
import {
  localizeCacheGroup,
  localizeJunkCategory,
  localizeReason,
  localizeWindowsTool,
} from '../src/i18n/catalog.ts'
import { computeSmoothedEtaSeconds } from '../src/utils/eta.ts'
import { describeActionableError } from '../src/utils/errors.ts'
import {
  formatBytes,
  formatHeavySizeLabel,
  formatInstallDate,
  formatLocalHHMM,
  formatUnixDate,
} from '../src/utils/format.ts'
import { computeRangeSelection } from '../src/utils/selection.ts'
import { compileSearchMatcher } from '../src/utils/search.ts'
import {
  buildSanitizedDiagnosticReport,
  isBenignUnhandledRejection,
  loadWithRetry,
  sanitizeDiagnosticText,
} from '../src/utils/diagnostics.ts'
import {
  hasOpenModals,
  isTopModal,
  pushModal,
  removeModal,
  resetModalStack,
} from '../src/utils/modalStack.ts'

function flattenStrings(value: unknown, prefix = ''): Record<string, string> {
  const out: Record<string, string> = {}
  if (typeof value === 'string') {
    if (prefix) out[prefix] = value
    return out
  }
  if (Array.isArray(value)) {
    value.forEach((item, idx) => {
      Object.assign(out, flattenStrings(item, `${prefix}[${idx}]`))
    })
    return out
  }
  if (typeof value === 'object' && value !== null) {
    for (const [k, v] of Object.entries(value as Record<string, unknown>)) {
      const key = prefix ? `${prefix}.${k}` : k
      Object.assign(out, flattenStrings(v, key))
    }
  }
  return out
}

function extractPlaceholders(value: string): string[] {
  return [...value.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map((m) => m[1]).sort()
}

test('formatBytes formats sizes across units accurately', () => {
  assert.equal(formatBytes(0), '0 B')
  assert.equal(formatBytes(-42), '0 B')
  assert.equal(formatBytes(512), '512 B')
  assert.equal(formatBytes(1024), '1.00 KB')
  assert.equal(formatBytes(150 * 1024), '150 KB')
  assert.equal(formatBytes(5 * 1024 * 1024), '5.00 MB')
  assert.equal(formatBytes(3.01 * 1024 * 1024 * 1024), '3.01 GB')
})

test('formatInstallDate, formatUnixDate, formatLocalHHMM, and formatHeavySizeLabel handle valid and fallback inputs', () => {
  assert.equal(formatInstallDate('20261127'), '2026-11-27')
  assert.equal(formatInstallDate('2026-11-27'), '2026-11-27')
  assert.equal(formatInstallDate(''), '—')

  assert.equal(formatUnixDate(0, 'en'), '—')
  assert.equal(formatUnixDate(-10, 'en'), '—')
  assert.match(formatUnixDate(1784259467, 'en'), /2026/)

  assert.equal(formatLocalHHMM(new Date(2026, 10, 27, 9, 5)), '09:05')
  assert.equal(formatHeavySizeLabel(1024, 'Heavy >', 'Off'), 'Heavy > 1 GB')
  assert.equal(formatHeavySizeLabel(500, 'Heavy >', 'Off'), 'Heavy > 500 MB')
  assert.equal(formatHeavySizeLabel(0, 'Heavy >', 'Off'), 'Off')
})

test('computeSmoothedEtaSeconds suppresses noisy early estimates and smooths later ones', () => {
  assert.equal(
    computeSmoothedEtaSeconds({
      elapsedMs: 1200,
      totalEstimatedBytes: 1000,
      freedBytes: 500,
      totalCount: 4,
      completedCount: 2,
      previousEtaSeconds: null,
    }),
    null
  )

  assert.equal(
    computeSmoothedEtaSeconds({
      elapsedMs: 3000,
      totalEstimatedBytes: 1000,
      freedBytes: 40,
      totalCount: 10,
      completedCount: 1,
      previousEtaSeconds: null,
    }),
    null
  )

  assert.equal(
    computeSmoothedEtaSeconds({
      elapsedMs: 4000,
      totalEstimatedBytes: 1000,
      freedBytes: 500,
      totalCount: 2,
      completedCount: 1,
      previousEtaSeconds: null,
    }),
    4
  )

  // Falls back to item counts when totalEstimatedBytes is 0 and blends with previous ETA.
  const smoothed = computeSmoothedEtaSeconds({
    elapsedMs: 4000,
    totalEstimatedBytes: 0,
    freedBytes: 0,
    totalCount: 4,
    completedCount: 1,
    previousEtaSeconds: 20,
  })
  assert.equal(smoothed, 18)

  assert.equal(
    computeSmoothedEtaSeconds({
      elapsedMs: 500000,
      totalEstimatedBytes: 1000,
      freedBytes: 50,
      totalCount: 10,
      completedCount: 1,
      previousEtaSeconds: null,
    }),
    3600
  )
})

test('computeRangeSelection supports single toggle, forward/backward Shift+Click, and skips unselectable items', () => {
  const ordered = ['a', 'b', 'c', 'd', 'e']

  // Single click selects 'b' and sets anchor='b'.
  const r1 = computeRangeSelection(new Set(), ordered, 'b', null, false)
  assert.deepEqual([...r1.next], ['b'])
  assert.equal(r1.anchorId, 'b')

  // Forward Shift+Click to 'd' selects 'b', 'd' (skipping disabled 'c') while keeping anchor='b'.
  const r2 = computeRangeSelection(r1.next, ordered, 'd', r1.anchorId, true, (id) => id !== 'c')
  assert.deepEqual([...r2.next].sort(), ['b', 'd'])
  assert.equal(r2.anchorId, 'b')

  // Backward Shift+Click to 'a' selects 'a'..'b' from original anchor 'b'.
  const r3 = computeRangeSelection(r1.next, ordered, 'a', r1.anchorId, true)
  assert.deepEqual([...r3.next].sort(), ['a', 'b'])

  // Clicking an unselectable item leaves selection unchanged.
  const r4 = computeRangeSelection(r2.next, ordered, 'c', r2.anchorId, false, (id) => id !== 'c')
  assert.deepEqual([...r4.next].sort(), ['b', 'd'])
  assert.equal(r4.anchorId, 'b')
})

test('All supported translations share identical keys, non-empty values, and matching placeholders', () => {
  const locales = [
    ['es', es],
    ['pt', pt],
    ['zh', zh],
    ['ja', ja],
    ['ru', ru],
  ] as const

  const flatEn = flattenStrings(en)
  const enKeys = Object.keys(flatEn).sort()
  assert.ok(enKeys.length >= 1200, `Expected full translation tree, got ${enKeys.length} keys`)

  for (const key of enKeys) {
    assert.ok(flatEn[key].length > 0, `Empty EN string at ${key}`)
  }

  for (const [code, dict] of locales) {
    const flatLocale = flattenStrings(dict)
    assert.deepEqual(Object.keys(flatLocale).sort(), enKeys, `Key mismatch in ${code}`)
    for (const key of enKeys) {
      assert.ok(flatLocale[key].length > 0, `Empty ${code.toUpperCase()} string at ${key}`)
      assert.deepEqual(
        extractPlaceholders(flatEn[key]),
        extractPlaceholders(flatLocale[key]),
        `Mismatched placeholders in ${code.toUpperCase()} at ${key}`
      )
    }
  }
})

test('catalog helpers localize backend junk, dev caches, browsers, tools, and reasons across ES, PT, ZH, JA, RU', () => {
  for (const [code, dict] of [
    ['es', es],
    ['pt', pt],
    ['zh', zh],
    ['ja', ja],
    ['ru', ru],
  ] as const) {
    const junk = localizeJunkCategory(dict, {
      id: 'user_temp',
      name: 'User Temporary Files',
      description: 'Temporary files and installer leftovers in %TEMP%',
    })
    assert.equal(junk.name, dict.catalog.junk.user_temp.name, `Unexpected junk name in ${code}`)

    const dev = localizeJunkCategory(dict, {
      id: 'dev_npm',
      name: 'npm Package Cache',
      description: 'Downloaded Node.js tarballs and HTTP metadata in npm-cache',
    })
    assert.equal(dev.name, dict.catalog.devCaches.dev_npm.name, `Unexpected dev cache name in ${code}`)
    assert.equal(
      localizeCacheGroup(dict, 'gaming'),
      dict.catalog.cacheGroups.gaming,
      `Unexpected gaming group in ${code}`
    )

    const orphanedBrowser = localizeJunkCategory(dict, {
      id: 'browser_chrome_cache',
      name: 'Web & GPU Cache',
      description: 'Orphaned',
      browserName: 'Google Chrome',
      orphaned: true,
    })
    assert.equal(orphanedBrowser.name, dict.catalog.browsers.cache.name)
    assert.ok(orphanedBrowser.description.includes('Google Chrome'))

    const tool = localizeWindowsTool(dict, {
      id: 'taskmgr',
      name: 'Task Manager',
      description: 'desc',
      category: 'Diagnostics',
    })
    assert.equal(tool.name, dict.catalog.windowsTools.taskmgr.name)
    assert.equal(tool.category, dict.catalog.windowsToolCategories.Diagnostics)

    const reason = localizeReason(dict, 'Orphaned Registry key — missing path on disk: C:\\Ghost')
    assert.ok(reason.includes('C:\\Ghost'), `Missing path placeholder in ${code} reason`)
    assert.notEqual(reason, 'Orphaned Registry key — missing path on disk: C:\\Ghost')
  }

  assert.equal(
    localizeReason(es, 'Orphaned Registry key — missing path on disk: C:\\Ghost'),
    'Clave de Registro huérfana — ruta faltante en disco: C:\\Ghost'
  )
  assert.equal(localizeReason(es, 'Custom backend note'), 'Custom backend note')
})

test('modalStack enforces LIFO top-modal Escape semantics', () => {
  resetModalStack()
  assert.equal(hasOpenModals(), false)

  const modalA = Symbol('options')
  const modalB = Symbol('confirm')
  const modalC = Symbol('progress')

  pushModal(modalA)
  assert.equal(hasOpenModals(), true)
  assert.equal(isTopModal(modalA), true)

  pushModal(modalB)
  assert.equal(isTopModal(modalA), false)
  assert.equal(isTopModal(modalB), true)

  pushModal(modalC)
  assert.equal(isTopModal(modalC), true)

  // Removing a middle modal leaves top modal unchanged.
  removeModal(modalB)
  assert.equal(isTopModal(modalC), true)

  // Pushing an existing modal promotes it to the top cleanly.
  pushModal(modalA)
  assert.equal(isTopModal(modalA), true)
  assert.equal(isTopModal(modalC), false)

  removeModal(modalA)
  assert.equal(isTopModal(modalC), true)

  removeModal(modalC)
  assert.equal(hasOpenModals(), false)
})

test('describeActionableError classifies Windows permissions, file locks, winget, and network failures', () => {
  const perm = describeActionableError('Remove C:\\Windows\\Temp\\a.tmp: Access is denied.', en.errors)
  assert.equal(perm.category, 'permission')
  assert.equal(perm.suggestElevate, true)
  assert.equal(perm.title, en.errors.permissionTitle)

  const locked = describeActionableError('The process cannot access the file because it is being used by another process.', en.errors)
  assert.equal(locked.category, 'locked')
  assert.equal(locked.suggestElevate, false)
  assert.equal(locked.title, en.errors.lockedTitle)

  const winget = describeActionableError('winget exited with status 1', en.errors)
  assert.equal(winget.category, 'winget')
  assert.equal(winget.title, en.errors.wingetTitle)

  const net = describeActionableError('Get "https://api.github.com": dial tcp: i/o timeout', en.errors)
  assert.equal(net.category, 'network')
  assert.equal(net.title, en.errors.networkTitle)

  const fallback = describeActionableError('Unexpected registry format', es.errors)
  assert.equal(fallback.category, 'generic')
  assert.equal(fallback.suggestElevate, false)
  assert.equal(fallback.title, es.errors.genericTitle)
})

test('compileSearchMatcher supports plain substring, case-insensitive Regex, and invalid pattern errors', () => {
  const empty = compileSearchMatcher('   ', true)
  assert.equal(empty.error, '')
  assert.equal(empty.match('Anything'), true)

  const plain = compileSearchMatcher('contoso', false)
  assert.equal(plain.error, '')
  assert.equal(plain.match('Contoso Studio', 'App'), true)
  assert.equal(plain.match('Other App'), false)

  const validRe = compileSearchMatcher('^(mcafee|norton)\\s+.*$', true)
  assert.equal(validRe.error, '')
  assert.equal(validRe.match('McAfee WebAdvisor'), true)
  assert.equal(validRe.match('7-Zip'), false)

  const invalidRe = compileSearchMatcher('[unclosed', true)
  assert.ok(invalidRe.error.length > 0)
  assert.equal(invalidRe.match('Anything'), false)
})

test('diagnostics utility redacts user paths, UNC shares, and emails and retries async loaders', async () => {
  const dirty =
    'Failed opening C:\\Users\\Jane Doe\\AppData\\Local\\Temp\\file.txt and D:/Users/alice/test or \\\\fileserver\\share\\doc.log by dev@example.com'
  const clean = sanitizeDiagnosticText(dirty)
  assert.ok(!clean.includes('Jane Doe'))
  assert.ok(!clean.includes('alice'))
  assert.ok(!clean.includes('fileserver'))
  assert.ok(!clean.includes('dev@example.com'))
  assert.ok(clean.includes('C:\\Users\\<redacted>'))
  assert.ok(clean.includes('D:/Users/<redacted>'))
  assert.ok(clean.includes('\\\\<redacted>\\<share>'))
  assert.ok(clean.includes('<redacted-email>'))

  const report = buildSanitizedDiagnosticReport({
    version: '1.0.0',
    os: 'windows',
    arch: 'amd64',
    isElevated: true,
    locale: 'en',
    activeTab: 'uninstaller',
    error: {
      title: 'TypeError',
      message: 'Cannot read C:\\Users\\testuser\\Desktop\\file.json',
      source: 'component-render',
      occurredAt: '2026-12-02T00:00:00.000Z',
    },
  })
  assert.ok(report.includes('Version: v1.0.0'))
  assert.ok(report.includes('Privileges: Admin (UAC)'))
  assert.ok(!report.includes('testuser'))

  assert.equal(isBenignUnhandledRejection('cancelled'), true)
  assert.equal(isBenignUnhandledRejection(new Error('ChunkLoadError: failed')), false)

  let attempts = 0
  const ok = await loadWithRetry(async () => {
    attempts += 1
    if (attempts === 1) throw new Error('transient')
    return 'loaded'
  }, 1, 0)
  assert.equal(ok, 'loaded')
  assert.equal(attempts, 2)

  await assert.rejects(
    () => loadWithRetry(async () => Promise.reject(new Error('fatal')), 1, 0),
    /fatal/
  )
})
