import { useEffect, useState } from 'react'
import { Route, GitBranch, MousePointerClick, Globe, Braces, Database, Cable, Flag, Copy, CircleHelp, ScrollText } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { get, navigate, timeAgo, useToast, useDataChanged } from '../lib.jsx'

export const LAYERS = {
  ui: { icon: MousePointerClick, color: '#9a72f0' },
  api: { icon: Globe, color: '#5d79ff' },
  logic: { icon: Braces, color: '#e2a23a' },
  db: { icon: Database, color: '#3fae6d' },
  external: { icon: Cable, color: '#4db3c2' },
  outcome: { icon: Flag, color: '#6f6f68' },
}
export const LAYER_ORDER = Object.keys(LAYERS)
export const COL_W = 278
export const ROW_H = 104

/** Copy text and confirm with a toast. */
export function useCopy() {
  const toast = useToast()
  const { t } = useT()
  return (text) => navigator.clipboard.writeText(text).then(() => toast(t('common.copied')))
}

/** Depth of each node = longest path from a node with no incoming edge. */
export function depths(nodes, edges) {
  const preds = Object.fromEntries(nodes.map((n) => [n.id, []]))
  for (const e of edges) preds[e.target]?.push(e.source)
  const memo = {}
  const d = (id, stack = new Set()) => {
    if (memo[id] != null) return memo[id]
    if (stack.has(id)) return 0
    stack.add(id)
    const v = 1 + Math.max(-1, ...preds[id].map((p) => d(p, stack)))
    stack.delete(id)
    memo[id] = v
    return v
  }
  nodes.forEach((n) => d(n.id))
  return memo
}

/** Selected ids in run order, same rule as the server. */
export function runOrder(map, ids) {
  const dep = depths(map.nodes, map.edges)
  const pos = Object.fromEntries(map.nodes.map((n, i) => [n.id, i]))
  return [...new Set(ids)].filter((i) => pos[i] != null).sort((a, b) => dep[a] - dep[b] || pos[a] - pos[b])
}

/** Ids reachable from a node following the edges. */
export function downstream(map, start) {
  const out = new Set(start)
  const queue = [...start]
  while (queue.length) {
    const id = queue.shift()
    for (const e of map.edges) if (e.source === id && !out.has(e.target)) { out.add(e.target); queue.push(e.target) }
  }
  return [...out]
}

export default function Maps() {
  const { t } = useT()
  const copy = useCopy()
  const [maps, setMaps] = useState(null)
  const [tab, setTab] = useState(localStorage.getItem('tf.mapsTab') || 'feature')
  useEffect(() => { get('/api/maps').then(setMaps) }, [])
  useDataChanged(['maps'], () => get('/api/maps').then(setMaps))
  useEffect(() => { localStorage.setItem('tf.mapsTab', tab) }, [tab])
  const list = (maps || []).filter((m) => m.kind === tab)
  const count = (k) => (maps || []).filter((m) => m.kind === k).length
  const prompt = t(`maps.prompt.${tab}`)

  return (
    <>
      <div className="topbar">
        <div><h1>{t('maps.title')}</h1><div className="sub">{t('maps.sub')}</div></div>
      </div>
      <div className="page">
        <div className="filters">
          <div className="seg map-tabs">
            <button className={tab === 'feature' ? 'on' : ''} onClick={() => setTab('feature')}><Route size={15} />{t('maps.tab.feature')}<span className="n">{count('feature')}</span></button>
            <button className={tab === 'changes' ? 'on' : ''} onClick={() => setTab('changes')}><GitBranch size={15} />{t('maps.tab.changes')}<span className="n">{count('changes')}</span></button>
          </div>
        </div>
        <div className="map-intro card pad">
          <div className="grow">
            <h3>{t(`maps.tab.${tab}`)}</h3>
            <div className="muted small">{t(`maps.tab.${tab}D`)}</div>
          </div>
          <div className="map-how">
            <div className="sec-label" style={{ marginTop: 0 }}>{t('maps.how')}</div>
            <div className="small muted">{t('maps.howD')}</div>
            <div className="prompt-box"><span className="grow">{prompt}</span><button className="iconbtn" title={t('common.copy')} onClick={() => copy(prompt)}><Copy size={14} /></button></div>
          </div>
        </div>
        {maps && list.length === 0 && <div className="card empty"><div className="big">{t('maps.empty')}</div></div>}
        <div className="map-grid">
          {list.map((m) => (
            <div key={m.id} className="fcard" onClick={() => navigate(`/maps/${m.id}`)}>
              <div className="t">{m.kind === 'changes' ? <GitBranch size={16} /> : <Route size={16} />}<span className="grow ellipsis">{m.name}</span></div>
              {m.description && <div className="d">{m.description}</div>}
              <div className="meta">
                <span className="pill">{t('maps.nodes', { n: m.nodeCount })}</span>
                {m.kind === 'changes' && <span className="pill warn">{t('maps.changed', { n: m.changed })}</span>}
                {m.questions > 0 && <span className="pill q"><CircleHelp size={11} />{t('maps.questions', { n: m.questions })}</span>}
                {m.hasSpec && <span className={`pill ${m.gaps ? 'failed' : 'passed'}`}><ScrollText size={11} />{m.gaps ? t('maps.gaps', { n: m.gaps }) : t('maps.specOk')}</span>}
                {m.branch && <span className="pill mono">{m.branch}</span>}
                <span className="small muted">{timeAgo(m.updatedAt, t)}</span>
              </div>
            </div>
          ))}
        </div>
      </div>
    </>
  )
}
