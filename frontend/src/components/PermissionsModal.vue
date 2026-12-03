<script lang="ts" setup>
import { computed } from 'vue'
import { Check, Lock, ShieldAlert, ShieldCheck, User } from 'lucide-vue-next'
import { getMessages, type Locale } from '../i18n'
import BaseModal from './ui/BaseModal.vue'
import ModalHeader from './ui/ModalHeader.vue'
import SettingToggleRow from './ui/SettingToggleRow.vue'

const props = defineProps<{
  open: boolean
  locale: Locale
  isElevated: boolean
  reason: string
  alwaysRunAsAdmin: boolean
  elevating: boolean
  elevationError: string
}>()

const emit = defineEmits<{
  close: []
  elevate: []
  toggleAlwaysAdmin: [value: boolean]
}>()

const t = computed(() => getMessages(props.locale))
</script>

<template>
  <BaseModal
    :open="open"
    max-width="2xl"
    :fixed-height="true"
    :padded="false"
    :close-on-escape="!elevating"
    :close-on-backdrop="!elevating"
    @close="emit('close')"
  >
    <ModalHeader
      :title="t.elevation.hubTitle"
      :subtitle="t.elevation.hubSubtitle"
      :close-label="t.app.windowControls.close"
      :close-disabled="elevating"
      @close="emit('close')"
    >
      <template #icon>
        <ShieldCheck v-if="isElevated" class="w-4 h-4 text-accent-text" />
        <ShieldAlert v-else class="w-4 h-4 text-warning-text" />
      </template>
      <template #title-extra>
        <span
          class="font-mono text-badge px-2 py-0.5 rounded-full border"
          :class="
            isElevated
              ? 'border-accent/35 bg-accent/10 text-accent-text'
              : 'border-warning/35 bg-warning/10 text-warning-text'
          "
        >
          {{ isElevated ? t.badges.admin : t.badges.standard }}
        </span>
      </template>
    </ModalHeader>

    <div class="sk-table-scroll flex-1 min-h-0 overflow-y-auto p-5 flex flex-col gap-4">
      <!-- Current Mode Banner -->
      <div
        class="rounded-lg border p-3.5 flex items-start gap-3"
        :class="
          reason && !isElevated
            ? 'border-warning/40 bg-warning/10'
            : isElevated
              ? 'border-accent/35 bg-accent/10'
              : 'border-border bg-canvas'
        "
      >
        <ShieldAlert v-if="reason && !isElevated" class="w-4 h-4 text-warning-text mt-0.5 shrink-0" />
        <ShieldCheck v-else-if="isElevated" class="w-4 h-4 text-accent-text mt-0.5 shrink-0" />
        <User v-else class="w-4 h-4 text-zinc-400 mt-0.5 shrink-0" />
        <div class="min-w-0 flex-1">
          <div class="text-xs font-semibold text-zinc-100">
            {{ isElevated ? t.elevation.statusAdmin : t.elevation.statusStandard }}
          </div>
          <p class="text-xs text-zinc-300 leading-relaxed mt-0.5">
            {{
              reason && !isElevated
                ? reason
                : isElevated
                  ? t.elevation.statusAdminHint
                  : t.elevation.statusStandardHint
            }}
          </p>
        </div>
      </div>

      <div
        v-if="elevationError"
        role="alert"
        class="px-3.5 py-2.5 rounded-md border border-danger/35 bg-danger/10 text-xs font-mono text-danger-text"
      >
        {{ elevationError }}
      </div>

      <!-- Two-Column Standard vs Admin Capabilities Matrix -->
      <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
        <div class="rounded-lg border border-border bg-canvas p-4 flex flex-col gap-2.5">
          <div class="flex items-center gap-2">
            <User class="w-3.5 h-3.5 text-accent-text shrink-0" />
            <h3 class="text-micro font-mono uppercase tracking-wider text-zinc-300">
              {{ t.elevation.standardColTitle }}
            </h3>
          </div>
          <ul class="flex flex-col gap-2">
            <li
              v-for="(cap, idx) in t.elevation.standardCaps"
              :key="`std-${idx}`"
              class="flex items-start gap-2 text-xs text-zinc-300 leading-relaxed"
            >
              <Check class="w-3.5 h-3.5 text-accent-text mt-0.5 shrink-0" />
              <span>{{ cap }}</span>
            </li>
          </ul>
        </div>

        <div
          class="rounded-lg border p-4 flex flex-col gap-2.5"
          :class="isElevated ? 'border-accent/35 bg-canvas' : 'border-border bg-canvas'"
        >
          <div class="flex items-center gap-2">
            <ShieldCheck v-if="isElevated" class="w-3.5 h-3.5 text-accent-text shrink-0" />
            <Lock v-else class="w-3.5 h-3.5 text-warning-text shrink-0" />
            <h3 class="text-micro font-mono uppercase tracking-wider text-zinc-300">
              {{ t.elevation.adminColTitle }}
            </h3>
          </div>
          <ul class="flex flex-col gap-2">
            <li
              v-for="(cap, idx) in t.elevation.adminCaps"
              :key="`adm-${idx}`"
              class="flex items-start gap-2 text-xs leading-relaxed"
              :class="isElevated ? 'text-zinc-200' : 'text-zinc-400'"
            >
              <Check v-if="isElevated" class="w-3.5 h-3.5 text-accent-text mt-0.5 shrink-0" />
              <Lock v-else class="w-3.5 h-3.5 text-warning-text mt-0.5 shrink-0" />
              <span>{{ cap }}</span>
            </li>
          </ul>
        </div>
      </div>

      <!-- Startup Privilege Preference -->
      <div class="rounded-lg border border-border bg-canvas overflow-hidden">
        <SettingToggleRow
          :model-value="alwaysRunAsAdmin"
          :disabled="elevating"
          :title="t.elevation.alwaysAdminTitle"
          :description="t.elevation.alwaysAdminDesc"
          @update:model-value="emit('toggleAlwaysAdmin', $event)"
        />
      </div>
    </div>

    <div class="px-5 py-3.5 border-t border-border bg-canvas/50 flex items-center justify-end gap-2 shrink-0">
      <button
        type="button"
        :disabled="elevating"
        @click="emit('close')"
        class="px-3.5 h-9 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover disabled:opacity-50"
      >
        {{ isElevated ? t.elevation.closeBtn : t.elevation.continueStandardBtn }}
      </button>
      <button
        v-if="!isElevated"
        type="button"
        :disabled="elevating"
        @click="emit('elevate')"
        class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md border border-amber-500/45 bg-amber-500/20 text-xs font-semibold text-amber-200 hover:bg-amber-500/30 disabled:opacity-50"
      >
        <ShieldCheck class="w-3.5 h-3.5" />
        <span>{{ elevating ? t.elevation.elevating : t.elevation.confirmBtn }}</span>
      </button>
    </div>
  </BaseModal>
</template>
