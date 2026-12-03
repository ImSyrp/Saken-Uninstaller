<script lang="ts" setup>
import { useId } from 'vue'

const uid = useId()
const ids = {
  whiteS: `saken-white-${uid}`,
  emeraldS: `saken-emerald-${uid}`,
  fold: `saken-fold-${uid}`,
  lowerClip: `saken-clip-${uid}`,
}
</script>

<template>
  <svg viewBox="0 0 512 512" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
    <defs>
      <linearGradient :id="ids.whiteS" x1="112" y1="108" x2="266" y2="292" gradientUnits="userSpaceOnUse">
        <stop offset="0%" stop-color="#FFFFFF" />
        <stop offset="100%" stop-color="#E5EBF1" />
      </linearGradient>
      <linearGradient :id="ids.emeraldS" x1="396" y1="224" x2="128" y2="408" gradientUnits="userSpaceOnUse">
        <stop offset="0%" stop-color="#34D399" />
        <stop offset="55%" stop-color="#10B981" />
        <stop offset="100%" stop-color="#059669" />
      </linearGradient>
      <radialGradient :id="ids.fold" cx="352" cy="322" r="112" gradientUnits="userSpaceOnUse">
        <stop offset="0%" stop-color="#022C22" stop-opacity="0.42" />
        <stop offset="55%" stop-color="#047857" stop-opacity="0.16" />
        <stop offset="100%" stop-color="#10B981" stop-opacity="0" />
      </radialGradient>
      <clipPath :id="ids.lowerClip">
        <path
          d="M260 224 H342 L396 278 V316 A142 92 0 0 1 112 316 H180 A74 24 0 0 0 328 316 V306 L314 292 H260 Z"
        />
      </clipPath>
    </defs>

    <rect x="16" y="16" width="480" height="480" rx="112" fill="#000000" />
    <rect x="18" y="18" width="476" height="476" rx="110" stroke="#1A1A1E" stroke-width="4" />

    <path
      d="M166 108 H266 V176 H194 L180 190 V210 L194 224 H246 V292 H166 L112 238 V162 Z"
      :fill="`url(#${ids.whiteS})`"
    />

    <path
      d="M260 224 H342 L396 278 V316 A142 92 0 0 1 112 316 H180 A74 24 0 0 0 328 316 V306 L314 292 H260 Z"
      :fill="`url(#${ids.emeraldS})`"
    />
    <rect
      x="220"
      y="210"
      width="196"
      height="210"
      :fill="`url(#${ids.fold})`"
      :clip-path="`url(#${ids.lowerClip})`"
    />

    <rect x="262" y="150" width="26" height="26" rx="4" fill="#F8FAFC" />
    <rect x="284" y="102" width="24" height="24" rx="4" fill="#F8FAFC" />
    <rect x="302" y="138" width="42" height="42" rx="5" fill="#FFFFFF" />
    <rect x="322" y="196" width="32" height="32" rx="4" fill="#F1F5F9" />

    <rect x="324" y="88" width="24" height="24" rx="4" fill="#34D399" />
    <rect x="358" y="114" width="32" height="32" rx="4" fill="#34D399" />
    <rect x="358" y="160" width="26" height="26" rx="4" fill="#F8FAFC" />
    <rect x="368" y="198" width="24" height="24" rx="4" fill="#34D399" />

    <rect x="386" y="76" width="16" height="16" rx="3" fill="#10B981" />
    <rect x="400" y="96" width="18" height="18" rx="3" fill="#10B981" />
    <rect x="404" y="128" width="20" height="20" rx="3" fill="#34D399" />
    <rect x="394" y="162" width="24" height="24" rx="4" fill="#10B981" />
  </svg>
</template>
