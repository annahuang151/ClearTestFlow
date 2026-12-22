import { useEffect, useRef, useState } from 'react'
import { Plus, Search, Upload, Sparkles, LayoutGrid, List, Copy, Trash2, Download, CircleAlert, Clock } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { get, post, del, navigate, timeAgo, fmtMs, colorFor, initials, download, useToast, useDataChanged } from '../lib.jsx'
import { StatusPill, Modal } from '../components/common.jsx'
import AiPanel from '../components/AiPanel.jsx'
import ImportReview from '../components/ImportReview.jsx'

export default function Flows() {
  const { t } = useT()
  const toast = useToast()
  const [flows, setFlows] = useState(null)
  const [q, setQ] = useState('')
  const [filter, setFilter] = useState('all')
  const [view, setView] = useState(localStorage.getItem('tf.flowsView') || 'board')
  const [ai, setAi] = useState(false)
  const [pending, setPending] = useState(null)
  const fileRef = useRef()

  const load = () => get('/api/flows').then(setFlows)
  useEffect(() => { load() }, [])
  useDataChanged(['flows', 'runs'], load)
  useEffect(() => { localStorage.setItem('tf.flowsView', view) }, [view])

  const statusOf = (f) => {
    const s = f.lastRun?.status
    return !s ? 'never' : s === 'passed' ? 'passing' : 'failing'
  }
  const tags = [...new Set((flows || []).flatMap((f) => f.tags || []))]
  const visible = (flows || []).filter((f) => {
    if (q && !(`${f.name} ${f.description}`.toLowerCase().includes(q.toLowerCase()))) return false
    if (filter === 'all') return true
    if (filter.startsWith('tag:')) return (f.tags || []).includes(filter.slice(4))
    return statusOf(f) === filter
  })
  const count = (k) => (flows || []).filter((f) => statusOf(f) === k).length

  async function newFlow() {
    const f = await post('/api/flows', { name: t('flows.newName') })
    navigate(`/flows/${f.id}`)
  }
  async function importFile(e) {
    const file = e.target.files[0]
    e.target.value = ''
    if (!file) return
    try {
      const data = JSON.parse(await file.text())
      const list = Array.isArray(data) ? data : [data]
      if (!list.length || list.some((f) => !Array.isArray(f?.nodes))) throw new Error(t('imp.bad'))
      setPending(list)
    } catch (err) { toast(err.message, 'error') }
  }
  async function confirmImport() {
    try {
      const out = await post('/api/flows/import', pending)
      toast(`${t('common.import')}: ${out.length}`)
      load()
    } catch (err) { toast(err.message, 'error') }
    setPending(null)
  }
  async function remove(f) {
    if (!confirm(t('common.confirmDelete', { name: f.name }))) return
    await del(`/api/flows/${f.id}`)
    load()
  }
  async function dup(f) { await post(`/api/flows/${f.id}/duplicate`); load() }
  async function exportFlow(f) { download(`${f.name}.cleartestflow.json`, await get(`/api/flows/${f.id}`)) }

  const lanes = [
    { key: 'never', title: t('flows.lane.never'), right: '' },
    { key: 'failing', title: t('flows.lane.failing'), right: '' },
    { key: 'passing', title: t('flows.lane.passing'), right: '' },
  ]

  return (
    <>
      <div className="topbar">
        <div><h1>{t('flows.title')}</h1><div className="sub">{t('flows.sub')}</div></div>
        <div className="grow" />
        <div className="searchbox" style={{ width: 230 }}><Search size={15} /><input className="input" placeholder={t('flows.find')} value={q} onChange={(e) => setQ(e.target.value)} /></div>
        <input ref={fileRef} type="file" accept=".json" hidden onChange={importFile} />
        <button className="btn" onClick={() => fileRef.current.click()}><Upload size={15} />{t('flows.importFile')}</button>
        <button className="btn" onClick={() => setAi(true)}><Sparkles size={15} />{t('flows.withAi')}</button>
        <button className="btn primary" onClick={newFlow}><Plus size={16} />{t('flows.new')}</button>
      </div>
      {pending && <ImportReview flows={pending} onCancel={() => setPending(null)} onConfirm={confirmImport} />}
      <div className="page">
        <div className="filters">
          {[['all', t('common.all'), (flows || []).length], ['failing', t('flows.lane.failing'), count('failing')],
            ['passing', t('flows.lane.passing'), count('passing')], ['never', t('status.never'), count('never')]].map(([k, l, n]) => (
            <button key={k} className={`chip ${filter === k ? 'on' : ''}`} onClick={() => setFilter(k)}>{l}<span className="n">{n}</span></button>
          ))}
          {tags.length > 0 && <span style={{ width: 1, height: 20, background: 'var(--border)', margin: '0 4px' }} />}
          {tags.map((tg) => <button key={tg} className={`chip ${filter === 'tag:' + tg ? 'on' : ''}`} onClick={() => setFilter(filter === 'tag:' + tg ? 'all' : 'tag:' + tg)}>#{tg}</button>)}
          <div className="grow" />
          <div className="seg">
            <button className={view === 'board' ? 'on' : ''} onClick={() => setView('board')}><LayoutGrid size={14} />{t('flows.board')}</button>
            <button className={view === 'list' ? 'on' : ''} onClick={() => setView('list')}><List size={14} />{t('flows.list')}</button>
          </div>
        </div>

        {flows && flows.length === 0 && (
          <div className="card empty"><div className="big">{t('flows.empty')}</div><div>{t('flows.emptyD')}</div>
            <div className="row" style={{ justifyContent: 'center', marginTop: 16 }}>
              <button className="btn primary" onClick={newFlow}><Plus size={16} />{t('flows.new')}</button>
              <button className="btn" onClick={() => setAi(true)}><Sparkles size={15} />{t('flows.withAi')}</button></div></div>
        )}

        {flows && flows.length > 0 && view === 'board' && (
          <div className="board">
            {lanes.map((lane) => {
              const items = visible.filter((f) => statusOf(f) === lane.key)
              return (
                <div key={lane.key} className={`lane ${lane.key === 'passing' ? 'passed' : ''}`}>
                  <div className="lane-h">{lane.title}<span className="n">{items.length}</span></div>
                  {items.map((f) => <FlowCard key={f.id} f={f} onDup={dup} onDel={remove} onExport={exportFlow} />)}
                  <button className="lane-add" onClick={newFlow}>{t('flows.addHere')}</button>
                </div>
              )
            })}
          </div>
        )}

        {flows && flows.length > 0 && view === 'list' && (
          <div className="card" style={{ overflow: 'hidden' }}>
            <table className="tbl">
              <thead><tr><th>{t('common.name')}</th><th>{t('runs.steps')}</th><th>{t('runs.result')}</th><th>{t('runs.when')}</th><th>{t('runs.duration')}</th><th /></tr></thead>
              <tbody>{visible.map((f) => (
                <tr key={f.id} className="click" onClick={() => navigate(`/flows/${f.id}`)}>
                  <td><div className="row"><span className="avatar" style={{ background: colorFor(f.name) }}>{initials(f.name)}</span><div><div style={{ fontWeight: 560 }}>{f.name}</div><div className="small muted ellipsis" style={{ maxWidth: 420 }}>{f.description}</div></div></div></td>
                  <td>{Math.max(0, f.nodeCount - 2)}</td>
                  <td><StatusPill status={f.lastRun?.status} /></td>
                  <td className="muted">{timeAgo(f.lastRun?.at, t)}</td>
                  <td className="muted">{fmtMs(f.lastRun?.durationMs)}</td>
                  <td onClick={(e) => e.stopPropagation()}><div className="row" style={{ justifyContent: 'flex-end' }}>
                    <button className="iconbtn" title={t('common.duplicate')} onClick={() => dup(f)}><Copy size={15} /></button>
                    <button className="iconbtn" title={t('common.export')} onClick={() => exportFlow(f)}><Download size={15} /></button>
                    <button className="iconbtn" title={t('common.delete')} onClick={() => remove(f)}><Trash2 size={15} /></button></div></td>
                </tr>))}</tbody>
            </table>
          </div>
        )}
      </div>
      {ai && <Modal title={t('ai.title')} icon={<Sparkles size={18} />} onClose={() => setAi(false)}><div style={{ minHeight: 420 }}><AiPanel compact /></div></Modal>}
    </>
  )
}

function FlowCard({ f, onDup, onDel, onExport }) {
  const { t } = useT()
  const failed = f.lastRun?.summary ? (f.lastRun.summary.failed || 0) + (f.lastRun.summary.error || 0) : 0
  return (
    <div className="fcard" onClick={() => navigate(`/flows/${f.id}`)}>
      <div className="t"><span className="avatar" style={{ background: colorFor(f.name) }}>{initials(f.name)}</span><span className="grow ellipsis">{f.name}</span>
        <span className="row" style={{ gap: 0 }} onClick={(e) => e.stopPropagation()}>
          <button className="iconbtn" style={{ width: 24, height: 24 }} title={t('common.duplicate')} onClick={() => onDup(f)}><Copy size={13} /></button>
          <button className="iconbtn" style={{ width: 24, height: 24 }} title={t('common.export')} onClick={() => onExport(f)}><Download size={13} /></button>
          <button className="iconbtn" style={{ width: 24, height: 24 }} title={t('common.delete')} onClick={() => onDel(f)}><Trash2 size={13} /></button>
        </span></div>
      {f.description && <div className="d">{f.description}</div>}
      {failed > 0 && <div className="note"><CircleAlert size={14} style={{ flexShrink: 0 }} />{t('flows.failNote', { n: failed })}</div>}
      <div className="meta">
        <span className="pill">{t('flows.steps', { n: Math.max(0, f.nodeCount - 2) })}</span>
        {f.lastRun && <span className={`pill ${f.lastRun.status}`}><Clock size={11} />{timeAgo(f.lastRun.at, t)}</span>}
        {f.lastRun?.durationMs != null && <span className="pill">{fmtMs(f.lastRun.durationMs)}</span>}
        {(f.tags || []).slice(0, 3).map((tg) => <span key={tg} className="small muted">#{tg}</span>)}
      </div>
    </div>
  )
}
