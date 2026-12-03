import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { system } from '../wailsjs/go/models'

const mocks = vi.hoisted(() => ({
  ListDriveVolumes: vi.fn(),
  ListMovedApps: vi.fn(),
  PreviewAppMove: vi.fn(),
  MoveAppFolder: vi.fn(),
  RestoreMovedApp: vi.fn(),
  CancelAppMove: vi.fn(),
  RemoveMovedAppRecord: vi.fn(),
  BrowseTargetFolder: vi.fn(),
  RevealInExplorer: vi.fn(),
  GetScheduledTasksReport: vi.fn(),
  SetScheduledTaskEnabled: vi.fn(),
  DeleteScheduledTask: vi.fn(),
  GetContextMenuItems: vi.fn(),
  SetContextMenuItemEnabled: vi.fn(),
  RemoveContextMenuItem: vi.fn(),
  OpenRegistryKey: vi.fn(),
  GetAutoPilotState: vi.fn(),
  SaveAutoPilotConfig: vi.fn(),
  PauseAutoPilotTask: vi.fn(),
  StopAutoPilotRun: vi.fn(),
  DeleteAutoPilotTask: vi.fn(),
  RunAutoPilotNow: vi.fn(),
  ClearAutoPilotHistory: vi.fn(),
}))

vi.mock('../wailsjs/go/main/App', () => mocks)
vi.mock('../wailsjs/runtime/runtime', () => ({
  EventsOn: vi.fn(() => () => {}),
}))

import AppMoverModal from '../src/components/uninstaller/AppMoverModal.vue'
import ScheduledTasksPanel from '../src/components/startup/ScheduledTasksPanel.vue'
import ContextMenuPanel from '../src/components/startup/ContextMenuPanel.vue'
import AutoPilotPanel from '../src/components/quickclean/AutoPilotPanel.vue'

describe('Critical Panels & Modals (AppMover, Tasks ACL, Win11 ContextMenu, Auto-Pilot)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('AppMoverModal displays anticheat + removable drive warnings and lets user remove broken junction records', async () => {
    vi.useFakeTimers()
    mocks.ListDriveVolumes.mockResolvedValue([
      {
        letter: 'C:',
        rootPath: 'C:\\',
        label: 'OS',
        driveType: 'fixed',
        fileSystem: 'NTFS',
        totalBytes: 500e9,
        freeBytes: 80e9,
        supportsJunction: true,
      },
      {
        letter: 'D:',
        rootPath: 'D:\\',
        label: 'USB',
        driveType: 'removable',
        fileSystem: 'NTFS',
        totalBytes: 500e9,
        freeBytes: 300e9,
        supportsJunction: true,
      },
    ])
    mocks.ListMovedApps.mockResolvedValue([
      {
        id: 'moved-broken',
        appName: 'Broken Game',
        originalPath: 'C:\\Games\\BrokenGame',
        targetPath: 'D:\\SakenMovedApps\\BrokenGame',
        sizeBytes: 1200000,
        movedAt: '2026-12-01T10:00:00Z',
        junctionHealthy: false,
      },
    ])
    mocks.PreviewAppMove.mockResolvedValue({
      canMove: true,
      sourcePath: 'C:\\Riot Games\\VALORANT',
      targetPath: 'D:\\SakenMovedApps\\VALORANT',
      sizeBytes: 35e9,
      fileCount: 720,
      freeBytesDest: 300e9,
      needsAdmin: true,
      warnings: ['anticheat', 'removable_drive'],
    })
    mocks.RemoveMovedAppRecord.mockResolvedValue(undefined)

    const appItem = system.InstalledApp.createFrom({
      id: 'val-1',
      name: 'VALORANT',
      openLocation: 'C:\\Riot Games\\VALORANT',
      installLocation: 'C:\\Riot Games\\VALORANT',
      sizeBytes: 35e9,
    })

    const wrapper = mount(AppMoverModal, {
      attachTo: document.body,
      props: {
        open: true,
        locale: 'en',
        apps: [appItem],
        initialApp: appItem,
        isElevated: true,
      },
    })

    await flushPromises()
    await vi.advanceTimersByTimeAsync(250)
    await flushPromises()

    expect(wrapper.text()).toContain('Kernel anti-cheat detected inside this folder')
    expect(wrapper.text()).toContain('Selected destination is on a removable drive')

    const movedTab = wrapper.findAll('[role="tab"]').find((el) => el.text().includes('Moved Apps'))
    expect(movedTab).toBeDefined()
    await movedTab!.trigger('click')
    await flushPromises()

    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('Remove Record'))
    expect(removeBtn).toBeDefined()
    await removeBtn!.trigger('click')
    await flushPromises()

    expect(mocks.RemoveMovedAppRecord).toHaveBeenCalledWith('moved-broken')
    wrapper.unmount()
  })

  it('ScheduledTasksPanel shows amber ACL banner with UAC trigger when non-elevated & tasks skipped', async () => {
    mocks.GetScheduledTasksReport.mockResolvedValue({
      tasks: [
        {
          id: 't1',
          name: 'SampleUpdater',
          taskPath: '\\SampleUpdater',
          triggerSummary: 'Logon',
          enabled: true,
          isOrphaned: false,
          safety: 'safe',
        },
      ],
      skippedByAcl: 4,
    })

    const nonElev = mount(ScheduledTasksPanel, {
      props: { locale: 'en', isElevated: false },
    })
    await flushPromises()

    expect(nonElev.text()).toContain('4 protected system task(s) skipped')
    const uacBtn = nonElev.findAll('button').find((b) => b.text().includes('Restart as Admin'))
    expect(uacBtn).toBeDefined()
    await uacBtn!.trigger('click')
    expect(nonElev.emitted('requireAdmin')?.length).toBe(1)

    const elev = mount(ScheduledTasksPanel, {
      props: { locale: 'en', isElevated: true },
    })
    await flushPromises()
    expect(elev.text()).not.toContain('protected system task(s) skipped')

    nonElev.unmount()
    elev.unmount()
  })

  it('ContextMenuPanel filters Win11 PackagedCOM items and blocks destructive delete on them', async () => {
    mocks.GetContextMenuItems.mockResolvedValue([
      {
        id: 'classic-1',
        name: '7-Zip Shell Extension',
        scope: 'file',
        kind: 'shell',
        registryKey: 'HKCU\\Software\\Classes\\*\\shell\\7zip',
        enabled: true,
        isOrphaned: false,
        safety: 'safe',
      },
      {
        id: 'win11-notepad',
        name: 'Edit in Notepad',
        scope: 'win11',
        kind: 'win11',
        registryKey: 'HKLM\\SOFTWARE\\Classes\\PackagedCom\\Package\\Microsoft.WindowsNotepad',
        clsid: '{CA6CC9F1-867A-481E-951E-A28C5E4F01EA}',
        enabled: true,
        isOrphaned: false,
        safety: 'safe',
      },
    ])

    const wrapper = mount(ContextMenuPanel, {
      props: { locale: 'en', isElevated: false },
    })
    await flushPromises()

    const win11Tab = wrapper.findAll('[role="tab"]').find((el) => el.text().includes('Win11 Apps'))
    expect(win11Tab).toBeDefined()
    await win11Tab!.trigger('click')

    expect(wrapper.text()).toContain('Edit in Notepad')
    expect(wrapper.text()).not.toContain('7-Zip Shell Extension')
    const removeButtons = wrapper.findAll('button[title="Backup .reg & Remove"]')
    expect(removeButtons.length).toBe(0)

    wrapper.unmount()
  })

  it('AutoPilotPanel renders drift banner, Pause/Delete controls, and auto-dismissing Save toast', async () => {
    vi.useFakeTimers()
    const baseState = {
      config: {
        enabled: true,
        paused: false,
        mode: 'audit',
        frequency: 'weekly',
        dayOfWeek: 0,
        dayOfMonth: 1,
        timeOfDay: '10:00',
        includeSystemTemp: true,
        includeObsoleteInstallers: true,
        skipOnBattery: true,
        minReclaimMB: 100,
      },
      taskInstalled: false,
      taskEnabled: false,
      taskRunning: false,
      taskName: 'SakenAutoPilot',
      taskDrift: 'missing_externally',
      nextRunTime: '',
      exePath: 'C:\\Saken\\saken.exe',
      exePathMismatch: false,
      recentRuns: [],
      totalLifetimeFreed: 0,
    }
    mocks.GetAutoPilotState.mockResolvedValue(baseState)
    mocks.SaveAutoPilotConfig.mockResolvedValue({
      ...baseState,
      taskInstalled: true,
      taskEnabled: true,
      taskDrift: '',
    })

    const wrapper = mount(AutoPilotPanel, {
      props: { locale: 'en', active: true },
    })
    await flushPromises()

    expect(wrapper.text()).toContain('Preview (No Delete)')
    expect(wrapper.text()).toContain('Run Now')
    expect(wrapper.text()).toContain('Pause')
    expect(wrapper.text()).toContain('Delete Task')
    expect(wrapper.text()).toContain('SakenAutoPilot was deleted outside Saken Uninstaller')

    const recreateBtn = wrapper.findAll('button').find((b) => b.text().includes('Recreate Task'))
    expect(recreateBtn).toBeDefined()
    await recreateBtn!.trigger('click')
    await flushPromises()

    expect(mocks.SaveAutoPilotConfig).toHaveBeenCalled()
    expect(wrapper.find('[role="status"]').text()).toContain('synchronized with Windows Task Scheduler')

    await vi.advanceTimersByTimeAsync(4000)
    expect(wrapper.find('[role="status"]').exists()).toBe(false)

    wrapper.unmount()
  })
})
