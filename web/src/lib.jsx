import { createContext, useContext, useEffect, useRef } from 'react'
import { Globe, MousePointerClick, Database, Timer, Variable, Scale, ScrollText, Play, Flag } from 'lucide-react'

async function formToJson(fd) {
  const out = {}
  for (const [k, v] of fd.entries()) out[k] = v instanceof Blob ? { name: v.name, text: await v.text() } : v
  return out
}

// In the ClearTestFlow window the API runs in-process (window.tfCall); a dev build in a browser uses fetch.
export async function api(method, path, body) {
  if (body instanceof FormData) body = await formToJson(body)
  let status, text
  if (window.tfCall) {
    const r = await window.tfCall(method, path, body === undefined ? '' : JSON.stringify(body))
    status = r.status
    text = r.body
  } else {
    const opts = { method, headers: {} }
    if (body !== undefined) { opts.body = JSON.stringify(body); opts.headers['Content-Type'] = 'application/json' }
    const r = await fetch(path, opts)
    status = r.status
    text = await r.text()
  }
  let data = null
  try { data = text ? JSON.parse(text) : null } catch { data = text }
  if (status >= 400) throw new Error((data && data.detail) || (typeof data === 'string' && data) || `HTTP ${status}`)
  return data
}
export const get = (p) => api('GET', p)
export const post = (p, b) => api('POST', p, b ?? {})
export const put = (p, b) => api('PUT', p, b)
export const del = (p) => api('DELETE', p)

// Follows a run's events (also runs started by the AI in another process). Returns { close }.
export function subscribeRun(runId, onEvent) {
  let from = 0, stopped = false, timer = null
  const tick = async () => {
    if (stopped) return
    try {
      const { events, done } = await get(`/api/runs/${runId}/events?from=${from}`)
      from += events.length
      for (const e of events) { if (!stopped) onEvent(e) }
      if (done && !events.length) return
    } catch { /* keep polling */ }
    if (!stopped) timer = setTimeout(tick, 400)
  }
  tick()
  return { close: () => { stopped = true; clearTimeout(timer) } }
}

// Calls fn when data of the given kinds changes on disk (saved here, in another window or by the AI).
const changeListeners = new Set()
window.__tfChanged = (kinds) => { for (const l of changeListeners) l(kinds) }
export function useDataChanged(kinds, fn) {
  const ref = useRef(fn)
  ref.current = fn
  useEffect(() => {
    const l = (changed) => { if (changed.some((k) => kinds.includes(k))) ref.current(changed) }
    changeListeners.add(l)
    return () => changeListeners.delete(l)
  }, [kinds.join(',')])
}

export const NODE_TYPES = {
  start: { icon: Play, color: '#1f1f1d', soft: '#1f1f1d', group: 'flow' },
  end: { icon: Flag, color: '#1f1f1d', soft: '#1f1f1d', group: 'flow' },
  http: { icon: Globe, color: '#5d79ff', soft: 'var(--blue-soft)', group: 'api' },
  ui: { icon: MousePointerClick, color: '#9a72f0', soft: 'var(--purple-soft)', group: 'ui' },
  db: { icon: Database, color: '#3fae6d', soft: 'var(--green-soft)', group: 'db' },
  wait: { icon: Timer, color: '#e2a23a', soft: 'var(--amber-soft)', group: 'util' },
  setVar: { icon: Variable, color: '#e2a23a', soft: 'var(--amber-soft)', group: 'util' },
  assert: { icon: Scale, color: '#e2a23a', soft: 'var(--amber-soft)', group: 'util' },
  log: { icon: ScrollText, color: '#9b9b92', soft: 'var(--sunken)', group: 'util' },
}

export const BAR_GRADIENT = {
  http: 'linear-gradient(90deg,#8ea2ff,#5d79ff)', ui: 'linear-gradient(90deg,#bba0fa,#9a72f0)',
  db: 'linear-gradient(90deg,#8fd9a8,#3fae6d)', wait: 'linear-gradient(90deg,#f6cf86,#e2a23a)',
  setVar: 'linear-gradient(90deg,#f6cf86,#e2a23a)', assert: 'linear-gradient(90deg,#f6cf86,#e2a23a)',
  log: 'linear-gradient(90deg,#cfcfc6,#9b9b92)',
}

export function defaultConfig(type) {
  switch (type) {
    case 'http': return { method: 'GET', url: '/', headers: [], query: [], bodyType: 'none', body: '', form: [], assertions: [], extract: [] }
    case 'ui': return { action: 'click', by: 'role', target: 'button', name: '', value: '', assertions: [], extract: [] }
    case 'db': return { connection: '', sql: 'SELECT 1 AS ok', assertions: [], extract: [] }
    case 'wait': return { ms: 1000 }
    case 'setVar': return { vars: [{ key: '', value: '' }] }
    case 'assert': return { assertions: [{ source: 'expr', path: '{{}}', op: 'equals', expected: '' }] }
    case 'log': return { message: '' }
    default: return {}
  }
}

export function nodeSubtitle(type, c = {}) {
  if (type === 'http') return `${c.method || 'GET'} ${c.url || ''}`
  if (type === 'ui') {
    if (c.action === 'open') return `open ${c.url || ''}`
    const tgt = c.by === 'role' ? `${c.target}${c.name ? ` "${c.name}"` : ''}` : (c.target || '')
    return `${c.action || ''}${tgt ? ' · ' + tgt : ''}`
  }
  if (type === 'db') return `${c.connection || '?'} · ${(c.sql || '').replace(/\s+/g, ' ').slice(0, 40)}`
  if (type === 'wait') return `${c.ms || 0} ms`
  if (type === 'setVar') return (c.vars || []).map((v) => v.key).filter(Boolean).join(', ')
  if (type === 'assert') return `${(c.assertions || []).length} check(s)`
  if (type === 'log') return (c.message || '').slice(0, 40)
  return ''
}

export function fmtMs(ms) {
  if (ms == null) return '—'
  if (ms < 1000) return `${ms} ms`
  if (ms < 60000) return `${(ms / 1000).toFixed(ms < 10000 ? 2 : 1)} s`
  return `${Math.floor(ms / 60000)}m ${Math.round((ms % 60000) / 1000)}s`
}

export function timeAgo(iso, t) {
  if (!iso) return t('common.never')
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000)
  if (s < 45) return t('common.justNow')
  const units = [[86400, 'd'], [3600, 'h'], [60, 'm']]
  for (const [n, u] of units) if (s >= n) return t('common.ago', { n: `${Math.floor(s / n)}${u}` })
  return t('common.justNow')
}

export const uid = (p = 'n') => `${p}_${Date.now().toString(16)}${Math.random().toString(16).slice(2, 7)}`

export function initials(name = '') {
  const w = name.replace(/[^\p{L}\p{N} ]/gu, ' ').trim().split(/\s+/)
  return ((w[0]?.[0] || '?') + (w[1]?.[0] || '')).toUpperCase()
}
const PALETTE = ['#e38b6d', '#6d8be3', '#59b37f', '#b07ae3', '#e3b34d', '#4db3c2', '#d76d9b', '#7f8c8d']
export function colorFor(s = '') {
  let h = 0
  for (const ch of s) h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return PALETTE[h % PALETTE.length]
}

export const Toasts = createContext(() => {})
export const useToast = () => useContext(Toasts)

export function download(name, data) {
  const blob = new Blob([typeof data === 'string' ? data : JSON.stringify(data, null, 2)], { type: 'application/json' })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

export function navigate(path) { window.location.hash = path }
