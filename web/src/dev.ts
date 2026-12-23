import { configureMock } from '@tokenflux/tokenrouter-plugin-sdk/dev'
// dev.ts supplies in-memory configuration, diagnostic, and artwork responses
// for local page review. The fixtures include an expired subscription and a
// retained drawing so history and preview interactions can be checked without
// connecting a host or making paid model requests.
const configs = [
  { id: 1, group_id: 12, group_name: 'default', model: 'gpt-6-astra', benchmark: 'candy', prompt: '', base_url: 'https://relay.example.com/v1', protocol: 'responses', reasoning_effort: 'max', service_tier: '', enabled: true, schedule_enabled: true, interval_minutes: 60, next_run_at: Math.floor(Date.now() / 1000) + 1800, key_set: true, created_at: 0, updated_at: 0 },
  { id: 2, group_id: 12, group_name: 'default', model: 'gpt-6-astra', benchmark: 'drawing', prompt: '', base_url: 'https://relay.example.com/v1', protocol: 'responses', reasoning_effort: 'high', service_tier: 'priority', enabled: true, schedule_enabled: true, interval_minutes: 180, next_run_at: Math.floor(Date.now() / 1000) + 3600, key_set: true, created_at: 0, updated_at: 0 },
  { id: 3, group_id: 31, group_name: 'claude 专线', model: 'claude-fable-5-2', benchmark: 'candy', prompt: '', base_url: 'https://relay.example.com/v1', protocol: 'responses', reasoning_effort: 'xhigh', service_tier: '', enabled: true, schedule_enabled: false, interval_minutes: 60, next_run_at: 0, key_set: false, created_at: 0, updated_at: 0 },
] as const
const now = Math.floor(Date.now() / 1000)
function run(id: string, configId: number, verdict: string, minutes: number, extra: Record<string, unknown> = {}) {
  return { id, config_id: configId, group_id: 12, model: 'gpt-6-astra', benchmark: 'candy', status: verdict === 'passed' || verdict === 'failed' ? 'succeeded' : verdict === 'error' ? 'failed' : 'succeeded', verdict, phase: 'complete', has_html: false, created_at: now - minutes * 60, updated_at: now - minutes * 60, finished_at: now - minutes * 60, ...extra }
}
const history = [
  run('r1', 1, 'passed', 4, { duration_ms: 31000, first_token_ms: 820, input_tokens: 980, output_tokens: 640 }),
  run('r2', 1, 'passed', 64),
  run('r3', 1, 'failed', 124, { assessment_reason: '答案 20，与期望 21 不符' }),
  run('r4', 1, 'error', 184, { error_message: '模型接口余额或额度不足（HTTP 429）' }),
  run('r5', 1, 'unknown', 244, { error_message: '评价缺失或无法判定' }),
]
// A denser second history shows the strip filling up and the counts changing.
for (let index = 0; index < 22; index++) {
  history.push(run(`d${index}`, 1, index % 5 === 0 ? 'failed' : 'passed', 300 + index * 60))
}
const drawings = Array.from({ length: 60 }, (_, i) => run('art-' + i, 2,
  [3, 16, 35, 39, 55].includes(i) ? 'failed' : 'passed', 15 + i * 180, {
    benchmark: 'drawing', has_html: i < 9, duration_ms: 42100 + (i * 12345) % 17000,
    input_tokens: 172, output_tokens: 2940 + (i * 761) % 900,
  }))
const unjudged = run('art-9', 2, 'unknown', 650, {
  benchmark: 'drawing', has_html: true, duration_ms: 52700, error_message: '评价超时，无法判定',
})
// expired models a permanent gateway rejection before generation. It stays in
// administrator diagnostics while the last valid quality conclusion remains visible.
const expired = run('expired', 1, 'error', 1, {
  error_code: 'subscription_expired',
  error_message: '检测 Key 所属订阅已过期，请续订或更换可用 Key（HTTP 403）',
})
// Small self-contained drawing fixtures for the gallery and HTML sandbox.
function artwork(index: number): string {
  const [sky, light, far, hill, ink, frame] = [
    ['#77d4e7','#fff7bf','#87c8c6','#4e9d99','#173957','#e74f32'],
    ['#ff9a75','#ffe9ae','#e89c72','#b46066','#5c3451','#16b7bf'],
    ['#253668','#eccef7','#706aa6','#47437b','#172045','#ffc251'],
    ['#9adbc2','#fff7c2','#77ba98','#418977','#1d4850','#f68236'],
    ['#8da5e7','#ffe5c6','#9da5d9','#596cad','#233368','#ef4974'],
  ][index % 5]
  const wheel = (x: number) => `<g transform="translate(${x} 264)">
    <circle r="58" fill="#ffffff44" stroke-width="8"/><circle r="52" stroke="white" stroke-width="3"/>
    <g class="spin" stroke-width="1.4">${Array.from({ length: 10 }, (_, i) => `<path d="M0 -52V52" transform="rotate(${i * 18})"/>`).join('')}</g></g>`
  return `<!doctype html><html><head><meta charset="utf-8"><style>
    body{margin:0;background:${sky};display:grid;place-items:center;height:100vh}
    svg{display:block;width:100%;height:100%}.spin{animation:roll 2s linear infinite}
    @keyframes roll{to{transform:rotate(360deg)}}@media(prefers-reduced-motion:reduce){.spin{animation:none}}
  </style></head><body><svg viewBox="0 0 480 360" preserveAspectRatio="xMidYMid slice" xmlns="http://www.w3.org/2000/svg">
    <defs><linearGradient id="sky" x2="0" y2="1"><stop stop-color="${sky}"/><stop offset="1" stop-color="${light}"/></linearGradient></defs>
    <path fill="url(#sky)" d="M0 0h480v360H0z"/><circle cx="${index % 2 ? 91 : 381}" cy="86" r="44" fill="${light}"/>
    <path fill="white" opacity=".79" d="M12 83q0-10 22-11 11-30 37-12 27-7 27 14 21 1 22 9zM347 143q3-14 22-13 24-32 50-1 26-3 30 14z"/>
    <g transform="translate(${-index * 24} 0)"><path fill="${far}" d="M0 222 81 138l89 87 52-44 31 21 92-83 93 98 90-70 79 76 62-72 85 81v59H0z"/>
    <path fill="${hill}" d="M0 188q75 2 134 47t190-5 150-9 179 1 110 0v80H0z"/></g>
    <path fill="${sky}" d="M0 250h480v70H0z"/><path d="M0 260h110m-75 12h124m185-2h110m-77 9h103" stroke="white" stroke-width="3" opacity=".6"/>
    <path fill="${light}" d="M0 299h480v61H0z"/><ellipse cx="246" cy="326" rx="181" ry="9" fill="${ink}" opacity=".2"/>
    <g stroke="${ink}" fill="none" stroke-width="4" stroke-linejoin="round" stroke-linecap="round">
      ${wheel(157)}${wheel(343)}
      <path stroke="${frame}" stroke-width="8" d="m157 264 53-69 32 69h-85m85 0 73-72h-105m133 72-37-95h22"/>
      <path stroke-width="8" d="M210 195l-8-21m-16 4h38m84-6-5-8h23q14 2 6 18"/><circle cx="242" cy="264" r="13" fill="${frame}"/>
      <path stroke-width="6" d="m242 264 20-21h11"/><path d="m211 156 40 45 4 33 21 4q3 9-30 5l-8-34-48-38" fill="#ffac42"/>
      <path fill="#fffdf4" d="M102 114q43 6 77-5t54 18q14-8 12-46c1-46 66-47 64 0l-34 22q1 42-25 68-62 43-148-57Z"/>
      <path fill="#ffaf3d" d="M276 84q48-4 110 20-79 46-110-20Z"/><path d="m280 88 100 16" stroke-width="2"/>
      <circle cx="287" cy="73" r="4" fill="${ink}"/><path d="M246 62q17-40 58-8l12 9-71 4Z" fill="${frame}"/>
      <path d="M239 115q-28-24-69-28l15 12-30 6q44-1 88 24l23 2 5-14Z" fill="${frame}"/>
      <path d="M171 128q43-11 74 11t73 20q-5 8-15 8-66 14-132-39Z" fill="#e9f4f5"/>
      <path d="M70 121h48m-78 11h58m-26 11h40" stroke="white" stroke-width="3"/>
    </g></svg></body></html>`
}

const allRuns = [...history, ...drawings, expired, unjudged].sort((a, b) => b.created_at - a.created_at)
const views = configs.map(config => {
  const runs = allRuns.filter(entry => entry.config_id === config.id)
  const valid = runs.filter(entry => ['passed', 'failed'].includes(entry.verdict))
  return {
    config, latest: runs[0], latest_judged: valid[0], history: valid.slice().reverse(),
    extra_artwork: runs.filter(entry => entry.has_html && !valid.includes(entry)),
    pass_rate: valid.length ? Math.floor(100 * valid.filter(entry => entry.verdict === 'passed').length / valid.length) : undefined,
    judged: valid.length, active: false, rate_multiplier: config.group_id === 31 ? 1.35 : 1,
  }
})
configureMock(async (method, path) => {
  if (path === '/admin/configs') return { enabled: true, master_key_set: true, configs: views }
  if (path === '/admin/settings') return { enabled: true, master_key_set: true }
  if (path === '/admin/groups') return { groups: [
    { id: 12, name: 'default', rate_multiplier: 1, models: [
      { id: 'gpt-6-astra', name: 'GPT-6 Astra' },
      { id: 'claude-fable-5-2', name: 'Claude Fable 5.2' },
      { id: 'claude-sonnet-5-5', name: 'Claude Sonnet 5.5' },
    ] },
    { id: 31, name: 'claude 专线', rate_multiplier: 1.35, models: [
      { id: 'claude-fable-5-2', name: 'Claude Fable 5.2' },
    ] },
  ] }
  if (path === '/tests') return { groups: [{ id: 12, name: 'default', rate_multiplier: 1, configs: views.slice(0, 2) }] }
  if (/^\/admin\/configs\/\d+\/runs$/.test(path)) {
    const configId = Number(path.split('/')[3])
    return { runs: allRuns.filter(entry => entry.config_id === configId) }
  }
  if (path.startsWith('/admin/runs/') || path.startsWith('/runs/')) {
    const id = path.split('/').at(-1)
    const selected = allRuns.find(entry => entry.id === id)
    if (!selected) throw new Error('找不到检测记录')
    const run = selected.config_id === 1 && ['passed', 'failed'].includes(selected.verdict)
      ? { ...selected, question: '有 4 种颜色的糖果，至少取出多少颗才能保证有 6 颗同色？', answer: selected.verdict === 'passed' ? '21 颗' : '20 颗' }
      : selected
    return { run, html: selected.has_html ? artwork(Number(selected.id.slice(4))) : '' }
  }
  if (method === 'POST' || method === 'PUT' || method === 'DELETE') return { saved: true }
  return {}
})
