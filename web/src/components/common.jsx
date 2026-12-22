import { useEffect } from 'react'
import { X, Plus, Trash2, Check, CircleX, Image as ImageIcon } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { NODE_TYPES, BAR_GRADIENT, fmtMs } from '../lib.jsx'

export function StatusPill({ status, children }) {
  const { t } = useT()
  if (!status) return <span className="pill">{t('status.never')}</span>
  return <span className={`pill ${status}`}><span className="dot" />{children ?? t(`status.${status}`)}</span>
}

export function Modal({ title, onClose, children, footer, wide, icon }) {
  useEffect(() => {
    const k = (e) => e.key === 'Escape' && onClose?.()
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [onClose])
  return (
    <div className="modal-back" onMouseDown={(e) => e.target === e.currentTarget && onClose?.()}>
      <div className={`modal ${wide ? 'wide' : ''}`}>
        <div className="modal-h">{icon}<h2>{title}</h2><button className="iconbtn" onClick={onClose}><X size={18} /></button></div>
        <div className="modal-b">{children}</div>
        {footer && <div className="modal-f">{footer}</div>}
      </div>
    </div>
  )
}

export function KVEditor({ rows = [], onChange, keyPh = 'key', valPh = 'value', toggle = true, mono = true }) {
  const set = (i, patch) => onChange(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)))
  return (
    <div className="kv">
      {rows.map((r, i) => (
        <div key={i} className={`kv-row ${toggle ? '' : 'three'}`}>
          {toggle && <input type="checkbox" checked={r.enabled !== false} onChange={(e) => set(i, { enabled: e.target.checked })} />}
          <input className={`input ${mono ? 'code' : ''}`} placeholder={keyPh} value={r.key || ''} onChange={(e) => set(i, { key: e.target.value })} />
          <input className={`input ${mono ? 'code' : ''}`} placeholder={valPh} value={r.value ?? ''} onChange={(e) => set(i, { value: e.target.value })} />
          <button className="iconbtn" onClick={() => onChange(rows.filter((_, j) => j !== i))}><Trash2 size={14} /></button>
        </div>
      ))}
      <button className="addline" onClick={() => onChange([...rows, { key: '', value: '', enabled: true }])}><Plus size={12} style={{ verticalAlign: -2 }} /> {useT().t('common.add')}</button>
    </div>
  )
}

export function TypeIcon({ type, size = 30, radius = 9, iconSize = 16 }) {
  const m = NODE_TYPES[type] || NODE_TYPES.log
  const Icon = m.icon
  return <span className="ic" style={{ width: size, height: size, borderRadius: radius, background: m.color, color: '#fff', display: 'grid', placeItems: 'center', flexShrink: 0 }}><Icon size={iconSize} /></span>
}

export function JsonView({ value }) {
  if (value === undefined || value === null || value === '') return <pre className="json">—</pre>
  const text = typeof value === 'string' ? value : JSON.stringify(value, null, 2)
  return <pre className="json">{text}</pre>
}

export function Waterfall({ order, nodes, results, running, selected, onSelect, now }) {
  const { t } = useT()
  const list = order.map((id) => nodes[id]).filter((n) => n && !['start', 'end'].includes(n.type))
  const items = list.map((n) => ({ n, r: results[n.id] || {} }))
  const starts = items.map((x) => x.r.startTs).filter(Boolean)
  const t0 = starts.length ? Math.min(...starts) : null
  let tEnd = t0
  for (const { r } of items) if (r.startTs) tEnd = Math.max(tEnd, r.startTs + (r.durationMs || 0) / 1000)
  if (running && now && t0) tEnd = Math.max(tEnd, now)
  const span = t0 ? Math.max(0.2, tEnd - t0) : 1
  const ticks = [0, 0.25, 0.5, 0.75, 1]
  return (
    <div className="wf">
      <div />
      <div className="wf-axis">{ticks.map((p) => <span key={p} style={{ left: `${p * 100}%` }}>{fmtMs(Math.round(p * span * 1000))}</span>)}</div>
      <div />
      {items.map(({ n, r }) => {
        const st = r.status || (r.startTs ? 'running' : null)
        const left = r.startTs && t0 ? ((r.startTs - t0) / span) * 100 : 0
        const dur = r.durationMs != null ? r.durationMs / 1000 : (st === 'running' && now ? now - r.startTs : 0)
        const width = Math.max(0.8, (dur / span) * 100)
        return [
          <div key={n.id + 'l'} className={`wf-lbl ${selected === n.id ? 'on' : ''}`} onClick={() => onSelect?.(n.id)}>
            <TypeIcon type={n.type} size={24} radius={7} iconSize={13} />
            <span className="ellipsis grow">{n.data?.label}</span>
            {st && st !== 'running' && (st === 'passed' ? <Check size={14} color="var(--lime-ink)" /> : st === 'skipped' ? null : <CircleX size={14} color="var(--red)" />)}
          </div>,
          <div key={n.id + 't'} className="wf-track" onClick={() => onSelect?.(n.id)}>
            {(r.startTs || st === 'skipped') && (
              <div className={`wf-bar ${st || ''}`} style={{ left: st === 'skipped' ? 0 : `${left}%`, width: st === 'skipped' ? '100%' : `${Math.min(width, 100 - left)}%`, background: BAR_GRADIENT[n.type] }}>
                {st === 'skipped' ? t('status.skipped') + (r.reason ? ` · ${r.reason}` : '') : (width > 9 ? (n.data?.label || '') : '')}
                {r.screenshot && width > 14 && <ImageIcon size={12} />}
              </div>
            )}
          </div>,
          <div key={n.id + 'm'} className="wf-ms">{st === 'running' ? '…' : r.durationMs != null ? fmtMs(r.durationMs) : ''}</div>,
        ]
      })}
    </div>
  )
}

export function StepDetail({ node, result, runId }) {
  const { t } = useT()
  if (!result) return <div className="muted small">{t('run.noDetail')}</div>
  const d = result.detail || {}
  const file = (p) => `/api/runs/${runId}/files/${p}`
  return (
    <div className="col" style={{ gap: 12 }}>
      <div className="row wrap">
        <StatusPill status={result.status} />
        {result.durationMs != null && <span className="pill">{fmtMs(result.durationMs)}</span>}
        {result.attempt > 1 && <span className="pill warn">{t('run.attempt', { n: result.attempt })}</span>}
      </div>
      {result.error && <div className="assert-item bad"><CircleX size={15} color="var(--red)" style={{ flexShrink: 0, marginTop: 1 }} /><span className="mono">{result.error}</span></div>}
      {result.reason && <div className="muted small">{t('run.reason')}: {result.reason}</div>}
      {result.assertions?.length > 0 && (
        <div className="col" style={{ gap: 6 }}>
          <div className="sec-label">{t('run.checks')}</div>
          <div className="assert-list">
            {result.assertions.map((a, i) => (
              <div key={i} className={`assert-item ${a.passed ? '' : 'bad'}`}>
                {a.passed ? <Check size={15} color="var(--lime-ink)" style={{ flexShrink: 0, marginTop: 1 }} /> : <CircleX size={15} color="var(--red)" style={{ flexShrink: 0, marginTop: 1 }} />}
                <span className="mono">{t(`src.${a.source}`)}{a.path ? ` ${a.path}` : ''} <b>{a.op}</b> {a.op === 'extract' ? '' : JSON.stringify(a.expected)}{a.implicit ? ' (auto)' : ''}<br /><span className="muted">→ {typeof a.actual === 'string' ? a.actual : JSON.stringify(a.actual)}</span></span>
              </div>
            ))}
          </div>
        </div>
      )}
      {result.extracted && <div className="col" style={{ gap: 6 }}><div className="sec-label">{t('run.saved')}</div><JsonView value={result.extracted} /></div>}
      {result.screenshot && (
        <div className="col" style={{ gap: 6 }}>
          <div className="sec-label">{t('run.screenshot')}</div>
          <a href={file(result.screenshot)} target="_blank" rel="noreferrer"><img className="shot" src={file(result.screenshot)} alt="" /></a>
        </div>
      )}
      {node?.type === 'http' && d.request && (
        <>
          <div className="sec-label">{t('run.request')}</div>
          <div className="mono small"><span className={`method ${d.request.method}`}>{d.request.method}</span> {d.request.url}</div>
          {d.request.body != null && <JsonView value={d.request.body} />}
          <div className="sec-label">{t('run.response')} <span className={`pill ${d.response.status < 400 ? 'passed' : 'failed'}`}>{d.response.status} {d.response.reason}</span><span className="pill">{fmtMs(d.response.timeMs)}</span></div>
          <JsonView value={d.response.body} />
          <details><summary className="small muted" style={{ cursor: 'pointer' }}>Headers</summary><JsonView value={{ request: d.request.headers, response: d.response.headers }} /></details>
        </>
      )}
      {node?.type === 'db' && d.sql && (
        <>
          <JsonView value={d.sql} />
          {(d.resultSets || []).map((rs, i) => (
            <div key={i} style={{ overflow: 'auto', border: '1px solid var(--border)', borderRadius: 10, maxHeight: 280 }}>
              <table className="tbl small"><thead><tr>{rs.columns.map((c) => <th key={c}>{c}</th>)}</tr></thead>
                <tbody>{rs.rows.slice(0, 50).map((row, j) => <tr key={j}>{rs.columns.map((c) => <td key={c} className="mono">{row[c] === null ? <span className="muted">NULL</span> : String(row[c])}</td>)}</tr>)}</tbody></table>
            </div>
          ))}
          {d.affected >= 0 && <div className="small muted">affected: {d.affected}</div>}
        </>
      )}
      {node?.type === 'ui' && (
        <>
          {d.url && <div className="small mono">→ {d.url}</div>}
          {d.download && <a className="btn sm" href={file(d.download)} target="_blank" rel="noreferrer">{t('run.download')}</a>}
        </>
      )}
      {['setVar', 'log', 'wait'].includes(node?.type) && Object.keys(d).length > 0 && <JsonView value={d} />}
    </div>
  )
}
