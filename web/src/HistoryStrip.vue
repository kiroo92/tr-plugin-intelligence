<script setup lang="ts">
import { computed, ref } from 'vue'
import { fullText, durationText } from './format'
import { historySlots, judged, observationTime, verdictLabel, verdictTone, type Run } from './types'

const props = defineProps<{ runs: Run[]; selected?: string }>()
const emit = defineEmits<{ select: [id: string] }>()

// /tests and /admin/configs supply oldest first. Keep a single tab stop even
// for a full history and let arrow keys move along the time axis.
const ordered = computed(() => props.runs.filter(judged).slice(-historySlots))
const emptySlots = computed(() => historySlots - ordered.value.length)
const hovered = ref<Run>()
const focused = ref<string>()
const tabStop = computed(() => ordered.value.find(run => run.id === (focused.value ?? props.selected)) ?? ordered.value.at(-1))
const strip = ref<HTMLElement>()
const position = ref(0)

function show(run: Run, event: Event): void {
  const slot = event.currentTarget as HTMLElement
  if (event.type === 'focus') focused.value = run.id
  position.value = slot.offsetLeft + slot.offsetWidth / 2
  hovered.value = run
}

function move(event: KeyboardEvent, index: number): void {
  const last = ordered.value.length - 1
  const target = { ArrowLeft: Math.max(0, index - 1), ArrowRight: Math.min(last, index + 1), Home: 0, End: last }[event.key]
  if (target == null) return
  event.preventDefault()
  strip.value?.querySelectorAll('button')[target]?.focus()
}
</script>

<template>
  <div class="in-history-wrap" @mouseleave="hovered = undefined" @keydown.esc="hovered = undefined">
    <div ref="strip" class="in-strip" role="group" aria-label="检测历史，左右方向键切换，回车查看">
      <span v-for="slot in emptySlots" :key="`empty-${slot}`" class="in-slot" aria-hidden="true" />
      <button
        v-for="(run, index) in ordered" :key="run.id" type="button" class="in-slot"
        :class="verdictTone[run.verdict]" :tabindex="tabStop?.id === run.id ? 0 : -1"
        :aria-label="`${fullText(observationTime(run))} ${verdictLabel[run.verdict]}，查看记录`"
        :aria-current="selected === run.id ? 'true' : undefined"
        @mouseenter="show(run, $event)" @focus="show(run, $event)" @blur="hovered = undefined; focused = undefined"
        @keydown="move($event, index)" @click="hovered = undefined; emit('select', run.id)"
      />
    </div>
    <div v-if="hovered" class="in-hover" role="tooltip" :style="{ '--slot-x': `${position}px` }">
      <div class="in-hover-head">
        <strong>{{ fullText(observationTime(hovered)) }}</strong>
        <span class="in-pill" :class="verdictTone[hovered.verdict]">{{ verdictLabel[hovered.verdict] }}</span>
      </div>
      <div v-if="hovered.duration_ms != null || hovered.assessment_reason" class="in-hover-body">
        <span v-if="hovered.duration_ms != null">耗时 {{ durationText(hovered.duration_ms) }}</span>
        <span v-if="hovered.assessment_reason">{{ hovered.assessment_reason }}</span>
      </div>
    </div>
  </div>
</template>
