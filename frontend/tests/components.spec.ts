import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import BaseModal from '../src/components/ui/BaseModal.vue'
import FilterPillBar from '../src/components/ui/FilterPillBar.vue'
import ToastBanner from '../src/components/ui/ToastBanner.vue'
import ViewToolbar from '../src/components/ui/ViewToolbar.vue'
import GuideModal from '../src/components/GuideModal.vue'
import AboutModal from '../src/components/AboutModal.vue'
import UninstallerDetailsTable from '../src/components/uninstaller/UninstallerDetailsTable.vue'
import UninstallerFiltersPopover from '../src/components/uninstaller/UninstallerFiltersPopover.vue'
import { system } from '../wailsjs/go/models'

const __dirname = path.dirname(fileURLToPath(import.meta.url))

describe('UI Primitives & Core Modals', () => {
  beforeEach(() => {
    document.documentElement.classList.add('dark')
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('BaseModal enforces role="dialog", fixedHeight classes, backdrop close, and LIFO Escape stack', async () => {
    const outer = mount(BaseModal, {
      attachTo: document.body,
      props: { open: true, fixedHeight: true, closeOnBackdrop: true, maxWidth: '3xl' },
      slots: { default: '<div class="outer-body">Outer</div>' },
    })
    const inner = mount(BaseModal, {
      attachTo: document.body,
      props: { open: true, maxWidth: 'sm' },
      slots: { default: '<div class="inner-body">Inner</div>' },
    })

    const dialogs = document.querySelectorAll('[role="dialog"]')
    expect(dialogs.length).toBe(2)
    expect(outer.find('[role="dialog"]').classes()).toContain('h-[610px]')
    expect(outer.find('[role="dialog"]').attributes('aria-modal')).toBe('true')

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    expect(inner.emitted('close')?.length).toBe(1)
    expect(outer.emitted('close')).toBeUndefined()

    await inner.setProps({ open: false })
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    expect(outer.emitted('close')?.length).toBe(1)

    await outer.find('.fixed.inset-0').trigger('click')
    expect(outer.emitted('close')?.length).toBe(2)

    inner.unmount()
    outer.unmount()
  })

  it('ToastBanner auto-dismisses after duration, pauses countdown on hover, and supports close button', async () => {
    vi.useFakeTimers()
    const wrapper = mount(ToastBanner, {
      props: { message: 'Saved successfully', duration: 2500, closeLabel: 'Close toast' },
    })

    expect(wrapper.text()).toContain('Saved successfully')
    await vi.advanceTimersByTimeAsync(2000)
    await wrapper.find('[role="status"]').trigger('mouseenter')
    await vi.advanceTimersByTimeAsync(3000)
    expect(wrapper.find('[role="status"]').exists()).toBe(true)
    expect(wrapper.emitted('dismiss')).toBeUndefined()

    await wrapper.find('[role="status"]').trigger('mouseleave')
    await vi.advanceTimersByTimeAsync(2500)
    expect(wrapper.emitted('dismiss')?.length).toBe(1)
    expect(wrapper.find('[role="status"]').exists()).toBe(false)

    await wrapper.setProps({ message: 'Second toast' })
    expect(wrapper.find('button[aria-label="Close toast"]').exists()).toBe(true)
    await wrapper.find('button[aria-label="Close toast"]').trigger('click')
    expect(wrapper.emitted('dismiss')?.length).toBe(2)
    expect(wrapper.find('[role="status"]').exists()).toBe(false)

    wrapper.unmount()
  })

  it('FilterPillBar prevents stretching via self-start and ViewToolbar separates search/actions from filters row', async () => {
    const pills = mount(FilterPillBar, {
      props: {
        modelValue: 'all',
        ariaLabel: 'Filters',
        options: [
          { id: 'all', label: 'All', count: 12 },
          { id: 'safe', label: 'Safe', count: 4 },
        ],
      },
    })

    expect(pills.find('[role="tablist"]').classes()).toContain('self-start')
    const tabs = pills.findAll('[role="tab"]')
    expect(tabs[0].attributes('aria-selected')).toBe('true')
    expect(tabs[1].attributes('aria-selected')).toBe('false')
    await tabs[1].trigger('click')
    expect(pills.emitted('update:modelValue')?.[0]).toEqual(['safe'])

    const toolbar = mount(ViewToolbar, {
      slots: {
        search: '<input data-test="search-input" />',
        actions: '<button data-test="action-btn">Refresh</button>',
        filters: '<div data-test="filter-row">Filters</div>',
      },
    })
    const rows = toolbar.element.children
    expect(rows.length).toBe(2)
    expect(rows[0].querySelector('[data-test="search-input"]')).not.toBeNull()
    expect(rows[0].querySelector('[data-test="action-btn"]')).not.toBeNull()
    expect(rows[1].querySelector('[data-test="filter-row"]')).not.toBeNull()

    pills.unmount()
    toolbar.unmount()
  })

  it('GuideModal renders 14 topics, filters by category/query, and clears search on first Escape before closing', async () => {
    const wrapper = mount(GuideModal, {
      attachTo: document.body,
      props: { open: true, locale: 'en' },
    })

    expect(wrapper.findAll('article').length).toBe(14)

    const categoryTabs = wrapper.findAll('[role="tab"]')
    const autoPilotTab = categoryTabs.find((b) => b.text().includes('Auto-Pilot'))
    expect(autoPilotTab).toBeDefined()
    await autoPilotTab!.trigger('click')
    expect(wrapper.findAll('article').length).toBe(3)

    const searchInput = wrapper.find('input')
    await searchInput.setValue('Preview (No Delete)')
    expect(wrapper.findAll('article').length).toBe(1)

    await searchInput.trigger('keydown', { key: 'Escape' })
    expect((searchInput.element as HTMLInputElement).value).toBe('')
    expect(wrapper.emitted('close')).toBeUndefined()

    await searchInput.setValue('zzzz_nonexistent_topic')
    expect(wrapper.findAll('article').length).toBe(0)
    expect(wrapper.text()).toContain('No guide topics match your search.')

    wrapper.unmount()
  })

  it('UninstallerDetailsTable & UninstallerFiltersPopover handle selection, sorting, and secondary filters', async () => {
    const apps = [
      system.InstalledApp.createFrom({
        id: 'app-1',
        name: 'Alpha App',
        publisher: 'Acme',
        version: '1.0.0',
        sizeBytes: 500_000_000,
        source: 'registry',
        arch: '64-bit',
        hasQuietUninstall: true,
        isOrphaned: false,
      }),
      system.InstalledApp.createFrom({
        id: 'app-2',
        name: 'Beta Orphan',
        publisher: 'Beta Co',
        version: '2.1.0',
        sizeBytes: 0,
        source: 'winget',
        arch: '32-bit',
        hasQuietUninstall: false,
        isOrphaned: true,
      }),
    ]

    const table = mount(UninstallerDetailsTable, {
      props: {
        apps,
        selectedIds: new Set(['app-1']),
        allFilteredSelected: false,
        someFilteredSelected: true,
        sortBy: 'name',
        sortDir: 'asc',
        hasCustomColWidths: false,
        customTableWidthPx: 880,
        colStyle: () => ({ flex: '1 1 auto' }),
        locale: 'en',
        showSmallIcons: false,
        showLabels: true,
        heavyThresholdBytes: 1024 * 1024 * 1024,
        busy: false,
      },
    })

    const rows = table.findAll('article[data-app-row]')
    expect(rows.length).toBe(2)
    expect(rows[0].classes()).toContain('sk-row-selected')

    const headerButtons = table.findAll('.sticky button')
    const sizeSortBtn = headerButtons.find((b) => b.text().includes('Size'))
    expect(sizeSortBtn).toBeDefined()
    await sizeSortBtn!.trigger('click')
    expect(table.emitted('sort')?.[0]).toEqual(['size'])

    const popover = mount(UninstallerFiltersPopover, {
      props: {
        open: true,
        locale: 'en',
        filterPill: 'all',
        searchBy: 'all',
        searchByOptions: [{ value: 'all', label: 'All Fields' }],
        showHiddenSystem: false,
        hasCustomColWidths: true,
        hasActiveSecondaryFilters: false,
        counts: { games: 2, packages: 3, signed: 4, unsigned: 1, bundleware: 1 },
      },
    })

    const bundleBtn = popover.findAll('button').find((b) => b.text().includes('Bundleware'))
    expect(bundleBtn).toBeDefined()
    await bundleBtn!.trigger('click')
    expect(popover.emitted('update:filterPill')?.[0]).toEqual(['bundleware'])

    table.unmount()
    popover.unmount()
  })

  it('supports Dark & Light theme switching cleanly and enforces Light-Mode WCAG AA contrast bridges', () => {
    const cssPath = path.resolve(__dirname, '../src/style.css')
    const css = fs.readFileSync(cssPath, 'utf8')

    expect(css).toContain('html:not(.dark) .text-emerald-400')
    expect(css).toContain('html:not(.dark) .text-amber-400')
    expect(css).toContain('html:not(.dark) .text-red-400')
    expect(css).toContain('html:not(.dark) .text-sky-400')
    expect(css).toContain('html:not(.dark) .text-violet-400')

    const toast = mount(ToastBanner, {
      props: { message: 'Theme check', duration: 0 },
    })
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(toast.find('[role="status"]').classes()).toContain('bg-surface/95')

    document.documentElement.classList.remove('dark')
    expect(document.documentElement.classList.contains('dark')).toBe(false)
    expect(toast.find('[role="status"]').exists()).toBe(true)

    toast.unmount()
  })

  it('prevents hardcoded dark zinc utility classes across all Vue components', () => {
    const componentsRoot = path.resolve(__dirname, '../src/components')
    const offenders: string[] = []
    const forbidden = /\b(bg-zinc-(700|800|900|950)|border-zinc-(700|800))\b/

    function walk(dir: string) {
      for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        const full = path.join(dir, entry.name)
        if (entry.isDirectory()) {
          walk(full)
        } else if (entry.isFile() && entry.name.endsWith('.vue')) {
          const content = fs.readFileSync(full, 'utf8')
          if (forbidden.test(content)) {
            offenders.push(path.relative(componentsRoot, full))
          }
        }
      }
    }

    walk(componentsRoot)
    expect(offenders).toEqual([])
  })

  it('AboutModal renders and copies sanitized diagnostics without crashing', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    })

    const wrapper = mount(AboutModal, {
      attachTo: document.body,
      props: {
        open: true,
        locale: 'en',
        version: '1.0.0',
        os: 'windows',
        arch: 'amd64',
        isElevated: false,
      },
    })

    const copyBtn = document.querySelector('[data-test="copy-diagnostics-btn"]') as HTMLButtonElement | null
    expect(copyBtn).not.toBeNull()
    copyBtn!.click()
    await Promise.resolve()

    expect(writeText).toHaveBeenCalledTimes(1)
    const copiedText = writeText.mock.calls[0][0] as string
    expect(copiedText).toContain('Version: v1.0.0')
    expect(copiedText).toContain('Platform: windows (amd64)')

    wrapper.unmount()
  })
})
