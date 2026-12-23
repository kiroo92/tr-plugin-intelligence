import type { Run } from './types'

// The reported duration includes the initial wait for the model response.
export function speed(run?: Run): string | undefined {
  if (!run?.duration_ms || run.output_tokens == null) return
  return (run.output_tokens * 1000 / run.duration_ms).toFixed(1)
}

function pad(value: number): string {
  return String(value).padStart(2, '0')
}

export function clockText(seconds?: number): string {
  if (!seconds) return '—'
  const date = new Date(seconds * 1000)
  const today = new Date()
  const time = `${pad(date.getHours())}:${pad(date.getMinutes())}`
  if (date.toDateString() === today.toDateString()) return `今天 ${time}`
  return `${date.getMonth() + 1} 月 ${date.getDate()} 日 ${time}`
}

export function fullText(seconds?: number): string {
  if (!seconds) return '—'
  const date = new Date(seconds * 1000)
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ` +
    `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

export function relativeText(seconds?: number): string {
  if (!seconds) return ''
  const minutes = Math.max(0, Math.round((Date.now() / 1000 - seconds) / 60))
  if (minutes < 1) return '刚刚'
  if (minutes < 60) return `${minutes} 分钟前`
  const hours = Math.round(minutes / 60)
  if (hours < 24) return `${hours} 小时前`
  return `${Math.round(hours / 24)} 天前`
}

export function durationText(ms?: number): string {
  if (ms == null) return '—'
  if (ms < 1000) return `${ms} ms`
  if (ms < 60000) return `${(ms / 1000).toFixed(1)} s`
  const seconds = Math.round(ms / 1000)
  return `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒`
}

export function tokenText(run: Run): string {
  if (run.input_tokens == null && run.output_tokens == null) return '—'
  return `${run.input_tokens ?? '—'} / ${run.output_tokens ?? '—'}`
}
