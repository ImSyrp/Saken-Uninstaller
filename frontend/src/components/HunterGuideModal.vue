<script lang="ts" setup>
import { computed } from 'vue'
import { Crosshair, MousePointerClick, ShieldAlert } from 'lucide-vue-next'
import BaseModal from './ui/BaseModal.vue'
import ModalHeader from './ui/ModalHeader.vue'
import { getMessages, type Locale } from '../i18n'

const props = defineProps<{
  open: boolean
  locale: Locale
}>()

const emit = defineEmits<{
  close: []
}>()

const t = computed(() => getMessages(props.locale))
</script>

<template>
  <BaseModal
    :open="open"
    max-width="2xl"
    :fixed-height="true"
    :padded="false"
    :close-on-backdrop="true"
    @close="emit('close')"
  >
    <ModalHeader
      :title="t.forced.hunterGuide.title"
      :subtitle="t.forced.hunterGuide.subtitle"
      :close-label="t.app.windowControls.close"
      @close="emit('close')"
    >
      <template #icon>
        <Crosshair class="w-4 h-4 text-emerald-400" />
      </template>
    </ModalHeader>

      <div class="flex-1 overflow-y-auto p-5 flex flex-col gap-4">
        <div class="flex flex-col gap-2">
          <div class="flex items-center gap-1.5 text-micro font-mono uppercase tracking-wider text-emerald-400">
            <MousePointerClick class="w-3.5 h-3.5" />
            <span>{{ t.forced.hunterGuide.howTitle }}</span>
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <article
              v-for="step in t.forced.hunterGuide.steps"
              :key="step.title"
              class="rounded-md border border-border bg-canvas p-3"
            >
              <h3 class="text-xs font-semibold text-zinc-100">{{ step.title }}</h3>
              <p class="text-xs text-zinc-400 mt-1 leading-relaxed">{{ step.desc }}</p>
            </article>
          </div>
        </div>

        <div class="flex flex-col gap-2">
          <div class="flex items-center gap-1.5 text-micro font-mono uppercase tracking-wider text-zinc-400">
            <ShieldAlert class="w-3.5 h-3.5 text-emerald-400" />
            <span>{{ t.forced.hunterGuide.actionsTitle }}</span>
          </div>
          <div class="rounded-md border border-border bg-canvas divide-y divide-border">
            <div
              v-for="item in t.forced.hunterGuide.actions"
              :key="item.name"
              class="px-3.5 py-2.5 flex items-baseline justify-between gap-4 text-xs"
            >
              <span class="font-medium text-zinc-100 shrink-0">{{ item.name }}</span>
              <span class="text-zinc-400 text-right">{{ item.desc }}</span>
            </div>
          </div>
        </div>
      </div>

      <div class="px-5 py-3 border-t border-border bg-surface flex justify-end">
        <button
          type="button"
          @click="emit('close')"
          class="px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors"
        >
          {{ t.forced.hunterGuide.close }}
        </button>
      </div>
  </BaseModal>
</template>
