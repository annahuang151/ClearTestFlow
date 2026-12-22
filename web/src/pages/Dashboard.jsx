import { useEffect, useState } from 'react'
import { Workflow, Activity, Gauge, Timer, ArrowUpRight, Plus, Server, Library, Play, BarChart3, Globe, MousePointerClick, Database } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { get, post, navigate, fmtMs, colorFor, initials, useDataChanged } from '../lib.jsx'
import AiPanel from '../components/AiPanel.jsx'

export default function Dashboard() {
  const { t } = useT()
  const [stats, setStats] = useState(null)
  const [flows, setFlows] = useState([])
  const [runs, setRuns] = useState([])

  useEffect(() => {
    const load = () => {
      get('/api/stats').then(setStats)
      get('/api/flows').then(setFlows)
      get('/api/runs?limit=600').then(setRuns)
    }
    load()
    const id = setInterval(load, 8000)
    return () => clearInterval(id)
  }, [])
  useDataChanged(['flows', 'runs', 'maps', 'library', 'environments'], () => {
    get('/api/stats').then(setStats)
    get('/api/flows').then(setFlows)
    get('/api/runs?limit=600').then(setRuns)
  })

  const byFlow = {}
  for (const r of runs) (byFlow[r.flowId] ||= []).push(r)
  const steps = [
    { key: 'env', done: (stats?.environments || 0) > 0, go: '/environments', icon: Server },
    { key: 'lib', done: (stats?.library || 0) > 0, go: '/library', icon: Library },
    { key: 'flow', done: flows.some((f) => !(f.tags || []).includes('demo')), go: '/flows', icon: Workflow },
    { key: 'run', done: runs.length > 0, go: '/runs', icon: Play },
  ]
  const firstOpen = steps.find((s) => !s.done)

  async function newFlow() {
    const f = await post('/api/flows', { name: t('flows.newName') })
    navigate(`/flows/${f.id}`)
  }

  return (
    <>
      <div className="topbar">
        <div><h1>{t('dash.title')}</h1><div className="sub">{t('dash.sub')}</div></div>
        <div className="grow" />
        {stats?.running > 0 && <span className="pill running"><span className="dot" />{stats.running} {t('dash.runningNow')}</span>}
        <button className="btn primary" onClick={newFlow}><Plus size={16} />{t('flows.new')}</button>
      </div>
      <div className="page">
        <div className="card stats">
          <Stat icon={Workflow} label={t('dash.flows')} value={stats?.flows ?? '—'}
            pill={stats ? (stats.failingFlows ? <span className="pill failed">{t('dash.failing', { n: stats.failingFlows })}</span> : stats.flows ? <span className="pill passed">{t('dash.allGood')}</span> : null) : null} />
          <Stat icon={Activity} label={t('dash.runsToday')} value={stats?.runsToday ?? '—'} sub={stats ? `${stats.runsWeek} / 7d` : ''} />
          <Stat icon={Gauge} label={t('dash.passRate')} value={stats?.passRate != null ? `${stats.passRate}%` : '—'}
            pill={stats?.passRate != null ? <span className={`pill ${stats.passRate >= 90 ? 'passed' : stats.passRate >= 60 ? 'warn' : 'failed'}`}>{stats.passRate >= 90 ? 'OK' : stats.passRate >= 60 ? '!' : '!!'}</span> : null} />
          <Stat icon={Timer} label={t('dash.avg')} value={stats?.avgMs != null ? fmtMs(stats.avgMs) : '—'} />
        </div>

        <div className="dash-grid">
          <div className="card pad dash-wide">
            <div className="sec-h"><h2>{t('dash.activity')}</h2><span className="small muted">{t('dash.activitySub')}</span>
              <button className="btn sm" onClick={() => navigate('/runs')}><ArrowUpRight size={14} />{t('common.viewAll')}</button></div>
            {flows.length === 0 ? <div className="empty">{t('dash.noData')}</div> : (
              <div className="activity">
                {flows.slice(0, 8).map((f) => {
                  const list = (byFlow[f.id] || []).slice(0, 20).reverse()
                  const cells = Array.from({ length: 20 }, (_, i) => list[i - (20 - list.length)])
                  return [
                    <div key={f.id + 'a'} className="act-flow" onClick={() => navigate(`/flows/${f.id}`)}>
                      <span className="act-ic" style={{ background: colorFor(f.name) + '22', color: colorFor(f.name) }}><b className="small">{initials(f.name)}</b></span>
                      <div style={{ minWidth: 0 }}><div className="ellipsis" style={{ fontWeight: 560, fontSize: 13 }}>{f.name}</div>
                        <div className="small muted">{t('flows.steps', { n: Math.max(0, f.nodeCount - 2) })}</div></div>
                    </div>,
                    <div key={f.id + 'b'} className="act-cells">
                      {cells.map((r, i) => <div key={i} className={`act-cell ${r?.status || ''}`} title={r ? `${r.status} · ${r.startedAt} · ${fmtMs(r.durationMs)}` : ''}
                        onClick={() => r && navigate(`/runs/${r.id}`)} />)}
                    </div>,
                  ]
                })}
              </div>
            )}
          </div>

          <div className="card pad">
            <div className="sec-h"><h2>{t('dash.next')}</h2></div>
            <div className="col" style={{ gap: 10 }}>
              {steps.map((s) => (
                <div key={s.key} className={`steps-card ${s === firstOpen ? 'hot' : ''} ${s.done ? 'done' : ''}`} onClick={() => navigate(s.go)}>
                  <div className="t"><s.icon size={16} />{t(`dash.step.${s.key}`)}{s === firstOpen && <span className="tag-dark">{t('dash.doFirst')}</span>}{s.done && <span className="pill passed" style={{ marginLeft: 'auto' }}>✓</span>}</div>
                  <div className="small muted">{t(`dash.step.${s.key}D`)}</div>
                </div>
              ))}
            </div>
          </div>

          <div className="card pad">
            <div className="sec-h"><h2>{t('dash.detected')}</h2></div>
            <div className="grid2">
              <Tile icon={Library} color="#5d79ff" value={stats?.library ?? 0} label={t('dash.libItems')} go="/library" />
              <Tile icon={Server} color="#3fae6d" value={stats?.environments ?? 0} label={t('dash.envCount')} go="/environments" />
              <Tile icon={BarChart3} color="#e2a23a" value={stats?.runsWeek ?? 0} label={t('dash.runsWeek')} go="/runs" />
              <Tile icon={Workflow} color="#9a72f0" value={stats?.flows ?? 0} label={t('dash.flows')} go="/flows" />
            </div>
            <div className="row" style={{ marginTop: 14, gap: 6, justifyContent: 'center' }}>
              {[Globe, MousePointerClick, Database].map((I, i) => <span key={i} className="pill"><I size={12} />{['API', 'UI', 'SQL'][i]}</span>)}
            </div>
          </div>

          <div className="card pad"><AiPanel /></div>
        </div>
      </div>
    </>
  )
}

function Stat({ icon: Icon, label, value, pill, sub }) {
  return (
    <div className="stat">
      <div className="stat-ic"><Icon size={19} /></div>
      <div><div className="stat-l">{label}</div><div className="stat-v">{value}{sub && <small>{sub}</small>}</div></div>
      {pill}
    </div>
  )
}

function Tile({ icon: Icon, color, value, label, go }) {
  return (
    <div className="steps-card" style={{ alignItems: 'center', textAlign: 'center', padding: '16px 10px' }} onClick={() => navigate(go)}>
      <span className="act-ic" style={{ background: color + '22', color, width: 38, height: 38, borderRadius: 12 }}><Icon size={18} /></span>
      <div style={{ fontSize: 20, fontWeight: 640 }}>{value}</div>
      <div className="small muted">{label}</div>
    </div>
  )
}
