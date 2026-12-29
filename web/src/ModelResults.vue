<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import ArtworkThumbnail from './ArtworkThumbnail.vue'
import HistoryStrip from './HistoryStrip.vue'
import NextCheck from './NextCheck.vue'
import { clockText, durationText, fullText, speed, tokenText } from './format'
import { benchmarkLabel, historySlots, judged, observationTime, phaseLabel, verdictLabel, verdictTone, type ConfigView } from './types'

const props = defineProps<{ view: ConfigView; busy: boolean }>()
const emit = defineEmits<{ open: [id: string, mode?: 'source'] }>()
const config = computed(() => props.view.config)
const drawing = computed(() => config.value.benchmark === 'drawing')
const latest = computed(() => props.view.latest)
const latestSpeed = computed(() => speed(latest.value))
const status = computed(() => latest.value ? verdictLabel[latest.value.verdict] : '待检测')
const tone = computed(() => latest.value ? verdictTone[latest.value.verdict] : 'muted')
const history = computed(() => props.view.history.filter(judged).reverse())
const passed = computed(() => history.value.filter(run => run.verdict === 'passed').length)
const rate = computed(() => history.value.length ? (100 * passed.value / history.value.length).toFixed(1) : undefined)
const artworks = computed(() => {
  const saved = history.value.filter(run => run.has_html)
  const { latest, extra_artwork } = props.view
  // Older servers only supplied the most recent unjudged document.
  const extra = extra_artwork ?? (latest?.has_html && !judged(latest) ? [latest] : [])
  return [...saved, ...extra].sort((a, b) => b.created_at - a.created_at)
})
const mode = ref<'gallery' | 'records'>()
const gallery = computed(() => !!artworks.value.length && mode.value !== 'records')
const hasUnjudged = computed(() => gallery.value && artworks.value.some(run => !judged(run)))
const filter = ref<'all' | 'passed' | 'failed' | 'other'>('all')
const filtered = computed(() => (gallery.value ? artworks.value : history.value).filter(run =>
  filter.value === 'all' || (filter.value === 'other' ? !judged(run) : run.verdict === filter.value)))
const pageSize = 10
const page = ref(0)
const pages = computed(() => Math.ceil(filtered.value.length / pageSize))
const rows = computed(() => filtered.value.slice(page.value * pageSize, (page.value + 1) * pageSize))
const selectedId = ref<string>()
watch(gallery, () => { filter.value = 'all'; page.value = 0 })
watch(hasUnjudged, available => {
  if (!available && filter.value === 'other') filter.value = 'all'
})
watch(filter, () => { page.value = 0 })
watch(pages, count => { page.value = Math.max(0, Math.min(page.value, count - 1)) })

function open(id: string, mode?: 'source'): void {
  if (props.busy) return
  selectedId.value = id
  emit('open', id, mode)
}
</script>

<template>
  <div class="in-dashboard">
    <section class="in-trend" aria-label="模型检测历史">
      <div class="in-timeline">
        <h2>监测模型 <span>{{ config.model }}</span></h2>
        <p>{{ config.schedule_enabled ? '每 ' + config.interval_minutes + ' 分钟自动检测一次' : '由管理员手动检测' }}，记录{{ drawing ? '画图作品与评价' : '糖果题的回答与判定' }}。</p>
        <HistoryStrip :runs="view.history" :selected="selectedId" @select="open" />
        <div class="in-legend">
          <span><i class="in-swatch in-passed"/>满血</span>
          <span><i class="in-swatch in-failed"/>降智</span>
          <span v-if="history.length < historySlots"><i class="in-swatch in-vacant"/>暂无数据</span>
          <span v-if="history.length" class="in-hint">从旧到新，点击查看详情</span>
        </div>
      </div>
      <div class="in-recent">
        <strong :class="tone">{{ status }}</strong>
        <div>
          <time :title="fullText(observationTime(latest))">最新 {{ latest ? fullText(observationTime(latest)).slice(5, 16) : '—' }}</time>
          <NextCheck :config="config" />
        </div>
      </div>
    </section>

    <section class="in-stats" aria-label="检测概览">
      <div class="in-stat">
        <h2><svg class="in-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M2 12h5l3-8 4 16 3-8h5"/></svg>最近检测状态</h2>
        <strong :class="tone">{{ status }}</strong>
        <p v-if="!latest">等待首次检测</p>
        <p v-else-if="view.active">{{ phaseLabel[latest.phase] || '正在检测' }}</p>
        <p v-else-if="latest.error_code === 'output_truncated'">上游达到 Token 上限，输出被截断</p>
        <p v-else-if="latest.error_code === 'output_incomplete'">上游响应未正常结束</p>
        <p v-else-if="latest.error_code === 'html_incomplete'">未生成完整 HTML</p>
        <p v-else-if="latest.error_code === 'output_filtered'">上游内容过滤中止了生成</p>
        <p v-else-if="latest.error_code === 'html_too_large' || latest.error_code === 'generation_too_large'">作品或响应超出大小上限</p>
        <p v-else-if="!judged(latest)">本次未计入通过率</p>
        <p v-else>{{ benchmarkLabel[config.benchmark] }}测试 · {{ clockText(observationTime(latest)) }}</p>
      </div>
      <div class="in-stat">
        <h2><svg class="in-icon" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="m8 12 3 3 5-6"/></svg>{{ history.length ? '近 ' + history.length + ' 次通过率' : '通过率' }}</h2>
        <strong class="in-percent">{{ rate ?? '—' }}<small v-if="rate">%</small></strong>
        <p>满血 {{ passed }} 次，降智 {{ history.length - passed }} 次</p>
      </div>
      <div class="in-stat">
        <h2><svg class="in-icon" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="14" r="8"/><path d="M10 2h4m-2 4V2m6 6 2-2m-8 8 3-4"/></svg>最近一轮耗时</h2>
        <strong>{{ latest?.duration_ms != null ? (latest.duration_ms / 1000).toFixed(1) : '—' }}<small v-if="latest?.duration_ms != null">秒</small></strong>
        <p>{{ latest?.first_token_ms != null ? '首字耗时 ' + durationText(latest.first_token_ms) : latest?.duration_ms != null ? '模型响应总耗时' : '暂无耗时数据' }}</p>
      </div>
      <div class="in-stat">
        <h2><svg class="in-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M3 18a10 10 0 1 1 18 0zM12 14l5-6"/><circle cx="12" cy="14" r="1"/></svg>最近一轮输出速度</h2>
        <strong>{{ latestSpeed ?? '—' }}<small v-if="latestSpeed">TPS</small></strong>
        <p>{{ latest?.output_tokens != null ? '输出 ' + latest.output_tokens.toLocaleString() + ' tokens' : '暂无输出数据' }}</p>
      </div>
    </section>

    <div class="in-results-layout">
      <section class="in-library" aria-label="检测结果">
        <div class="in-library-head">
          <div>
            <h2>检测记录</h2>
            <p class="in-library-note">{{ gallery ? '点击作品放大预览，点「代码」查看源码。' : '按时间倒序排列，点击记录查看当次详情。' }}</p>
          </div>
          <div class="in-tools">
            <div v-if="artworks.length" role="group" aria-label="切换结果视图" class="in-switch">
              <button type="button" :aria-pressed="gallery" @click="mode = 'gallery'">作品 {{ artworks.length }}</button>
              <button type="button" :aria-pressed="!gallery" @click="mode = 'records'">有效记录 {{ history.length }}</button>
            </div>
            <select v-model="filter" class="in-select" aria-label="筛选结论">
              <option value="all">全部结论</option>
              <option value="passed">满血</option>
              <option value="failed">降智</option>
              <option v-if="hasUnjudged" value="other">无明确结论</option>
            </select>
          </div>
        </div>
        <div v-if="!filtered.length" class="in-empty">
          <b>{{ filter === 'all' ? '暂无有效记录' : '没有符合条件的记录' }}</b>
          <button v-if="filter !== 'all'" class="in-link" type="button" @click="filter = 'all'">清除筛选</button>
        </div>
        <div v-else-if="gallery" class="in-gallery">
          <article v-for="entry in filtered" :key="entry.id" class="in-piece">
            <div class="in-frame">
              <button type="button" class="in-canvas" :disabled="busy"
                :aria-label="'预览 ' + fullText(observationTime(entry)) + ' 的作品'" @click="open(entry.id)">
                <ArtworkThumbnail :run-id="entry.id" :title="config.model + ' 的作品'" />
              </button>
              <span class="in-pill" :class="verdictTone[entry.verdict]">{{ verdictLabel[entry.verdict] }}</span>
              <button type="button" class="in-code" :disabled="busy" :aria-label="'查看源码 ' + fullText(observationTime(entry))" @click="open(entry.id, 'source')">
                代码
              </button>
            </div>
            <div class="in-piece-info">
              <time :title="fullText(observationTime(entry))">{{ fullText(observationTime(entry)).slice(5, 16) }}</time>
              <span v-if="entry.duration_ms != null">{{ (entry.duration_ms / 1000).toFixed(1) }} 秒</span>
              <span v-if="entry.output_tokens != null" class="in-tokens">{{ entry.output_tokens.toLocaleString() }} tok</span>
              <span v-if="speed(entry)" class="in-tps">{{ speed(entry) }} TPS</span>
            </div>
          </article>
        </div>
        <div v-else class="in-records">
          <div class="in-record-head" aria-hidden="true">
            <span>完成时间</span><span>结论</span><span>耗时</span><span class="in-usage">Token（输入 / 输出）</span>
            <span class="in-speed">平均输出速度</span><span>操作</span>
          </div>
          <button v-for="entry in rows" :key="entry.id" type="button" class="in-record" :disabled="busy" @click="open(entry.id)">
            <time>{{ fullText(observationTime(entry)).slice(5) }}</time>
            <span class="in-pill" :class="verdictTone[entry.verdict]">{{ verdictLabel[entry.verdict] }}</span>
            <span>{{ durationText(entry.duration_ms) }}</span>
            <span class="in-usage">{{ tokenText(entry) }}</span>
            <span class="in-speed">{{ speed(entry) != null ? speed(entry) + ' TPS' : '—' }}</span>
            <span class="in-link">{{ entry.has_html ? '预览' : '详情' }}<svg class="in-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="m9 6 6 6-6 6"/></svg></span>
          </button>
          <div v-if="pages > 1" class="in-pagination">
            <span>共 {{ filtered.length }} 条</span>
            <button type="button" :disabled="!page" @click="page--">上一页</button>
            <span aria-live="polite">{{ page + 1 }} / {{ pages }}</span>
            <button type="button" :disabled="page + 1 >= pages" @click="page++">下一页</button>
          </div>
        </div>
      </section>
      <aside class="in-aside">
        <section>
          <h2>监测配置</h2>
          <dl class="in-spec">
            <div><dt>监测模型</dt><dd>{{ config.model }}</dd></div>
            <div><dt>测试类型</dt><dd>{{ benchmarkLabel[config.benchmark] }}</dd></div>
            <div><dt>推理强度</dt><dd>{{ config.reasoning_effort || '默认' }}</dd></div>
            <div><dt>请求协议</dt><dd>{{ config.protocol === 'responses' ? 'Responses' : 'Chat Completions' }}</dd></div>
          </dl>
        </section>
        <section>
          <h2>监测说明</h2>
          <dl class="in-notes">
            <div><dt>任务</dt><dd>{{ drawing ? '模型根据提示词生成 HTML 作品，再交由 Manxue 评价。' : '模型回答糖果题，由 Manxue 核对答案。' }}</dd></div>
            <div><dt>判定</dt><dd>色块表示最近 60 次有效结论。执行异常和无法判定的记录不计入通过率。</dd></div>
            <div><dt>速度</dt><dd>用输出 Token 数除以本次耗时（秒），得到平均输出速度 TPS。</dd></div>
            <div v-if="drawing"><dt>作品</dt><dd>每项测试保留最近 10 份 HTML。早期作品清理后仍可查看检测记录。</dd></div>
          </dl>
        </section>
      </aside>
    </div>
  </div>
</template>
