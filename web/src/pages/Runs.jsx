import { useEffect, useState } from 'react'
import { Search, Trash2 } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { get, del, navigate, fmtMs, timeAgo, colorFor, initials, useDataChanged } from '../lib.jsx'
import { StatusPill } from '../components/common.jsx'

export default function Runs() {
  const { t } = useT()
  const [runs, setRuns] = useState(null)
  const [q, setQ] = useState('')
  const [filter, setFilter] = useState('all')

  const load = () => get('/api/runs?limit=500').then(setRuns)
  useEffect(() => { load(); const id = setInterval(load, 5000); return () => clearInterval(id) }, [])
  useDataChanged(['runs'], load)

  const shown = (runs || []).filter((r) => (filter === 'all' || r.status === filter || (filter === 'failed' && r.status === 'error'))
    && (!q || `${r.flowName} ${r.envName}`.toLowerCase().includes(q.toLowerCase())))
  const count = (s) => (runs || []).filter((r) => r.status === s || (s === 'failed' && r.status === 'error')).length

  return (
    <>
      <div className="topbar">
        <div><h1>{t('runs.title')}</h1><div className="sub">{t('runs.sub')}</div></div>
        <div className="grow" />
        <div className="searchbox" style={{ width: 240 }}><Search size={15} /><input className="input" placeholder={t('common.search')} value={q} onChange={(e) => setQ(e.target.value)} /></div>
      </div>
      <div className="page">
        <div className="filters">
          {[['all', t('common.all'), (runs || []).length], ['running', t('status.running'), count('running')], ['failed', t('status.failed'), count('failed')],
            ['passed', t('status.passed'), count('passed')], ['stopped', t('status.stopped'), count('stopped')]].map(([k, l, n]) => (
            <button key={k} className={`chip ${filter === k ? 'on' : ''}`} onClick={() => setFilter(k)}>{l}<span className="n">{n}</span></button>
          ))}
        </div>
        <div className="card" style={{ overflow: 'hidden' }}>
          {runs && shown.length === 0 && <div className="empty">{t('runs.empty')}</div>}
          {shown.length > 0 && (
            <table className="tbl">
              <thead><tr><th>{t('runs.result')}</th><th>{t('runs.flow')}</th><th>{t('runs.env')}</th><th>{t('runs.steps')}</th><th>{t('runs.when')}</th><th>{t('runs.duration')}</th><th /></tr></thead>
              <tbody>{shown.map((r) => {
                const s = r.summary || {}
                const total = (s.passed || 0) + (s.failed || 0) + (s.error || 0) + (s.skipped || 0)
                return (
                  <tr key={r.id} className="click" onClick={() => navigate(`/runs/${r.id}`)}>
                    <td><StatusPill status={r.status} /></td>
                    <td><div className="row"><span className="avatar" style={{ background: colorFor(r.flowName || ''), width: 24, height: 24, fontSize: 10 }}>{initials(r.flowName || '')}</span><span style={{ fontWeight: 550 }}>{r.flowName}</span></div></td>
                    <td className="muted">{r.envName || '—'}</td>
                    <td style={{ minWidth: 160 }}>
                      {total > 0 && (
                        <div className="row" style={{ gap: 8 }}>
                          <div style={{ display: 'flex', height: 8, borderRadius: 99, overflow: 'hidden', width: 110, background: 'var(--sunken)' }}>
                            <div style={{ width: `${(s.passed / total) * 100}%`, background: 'var(--lime)' }} />
                            <div style={{ width: `${((s.failed + s.error) / total) * 100}%`, background: 'var(--red)' }} />
                          </div>
                          <span className="small muted">{s.passed}/{total}</span>
                        </div>
                      )}
                    </td>
                    <td className="muted" title={r.startedAt}>{timeAgo(r.startedAt, t)}</td>
                    <td className="muted">{fmtMs(r.durationMs)}</td>
                    <td onClick={(e) => e.stopPropagation()}><button className="iconbtn" onClick={async () => { await del(`/api/runs/${r.id}`); load() }}><Trash2 size={15} /></button></td>
                  </tr>
                )
              })}</tbody>
            </table>
          )}
        </div>
      </div>
    </>
  )
}
