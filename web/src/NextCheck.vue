<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import type { Config } from './types'
import { fullText } from './format'

// Isolate the one-second clock from the artwork frames and list rendering.
const props = defineProps<{ config: Config }>()
const now = ref(Math.floor(Date.now() / 1000))
const timer = setInterval(() => { now.value = Math.floor(Date.now() / 1000) }, 1000)
onBeforeUnmount(() => clearInterval(timer))
const countdown = computed(() => {
  if (!props.config.schedule_enabled) return '仅手动'
  const delta = props.config.next_run_at - now.value
  if (delta <= 0) return '等待调度'
  const parts = [Math.floor(delta / 60) % 60, delta % 60]
  if (delta >= 3600) parts.unshift(Math.floor(delta / 3600))
  return parts.map(part => String(part).padStart(2, '0')).join(':')
})
</script>

<template>
  <b class="in-next" :title="config.schedule_enabled ? fullText(config.next_run_at) : undefined">
    {{ config.schedule_enabled ? '下一轮' : '检测方式' }} {{ countdown }}
  </b>
</template>
