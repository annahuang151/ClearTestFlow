import { useEffect, useMemo, useState } from 'react'
import { ArrowLeft, RotateCcw, Workflow, Timer, CheckCircle2, CircleX, SkipForward, Server } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { get, post, navigate, fmtMs, useToast, useDataChanged } from '../lib.jsx'
import { StatusPill, Waterfall, StepDetail, JsonView, TypeIcon } from '../components/common.jsx'

function orderFrom(flow) {
  const nodes = flow?.nodes || []
  const byId = Object.fromEntries(nodes.map((n) => [n.id, n]))
  const out = {}
  for (const e of flow?.edges || []) (out[e.source] ||= []).push(e.target)
  const start = nodes.find((n) => n.type === 'start')
  const seen = new Set(); const order = []
  const visit = (id) => {
    if (!id || seen.has(id) || !byId[id]) return
    seen.add(id); order.push(id)
    ;(out[id] || []).sort((a, b) => byId[a].position.y - byId[b].position.y).forEach(visit)
  }
  visit(start?.id)
  nodes.filter((n) => !seen.has(n.id)).sort((a, b) => a.position.y - b.position.y).forEach((n) => order.push(n.id))
  return order
}

export default function RunDetail({ runId }) {
  const { t } = useT()
  const toast = useToast()
  const [run, setRun] = useState(null)
  const [sel, setSel] = useState(null)

  useEffect(() => {
    let timer
    const load = () => get(`/api/runs/${runId}`).then((r) => {
      setRun(r)
      if (r.status === 'running') timer = setTimeout(load, 1500)
    }).catch((e) => toast(e.message, 'error'))
    load()
    return () => clearTimeout(timer)
  }, [runId])
  useDataChanged(['runs'], () => get(`/api/runs/${runId}`).then(setRun).catch(() => {}))

  const nodes = useMemo(() => Object.fromEntries((run?.flow?.nodes || []).map((n) => [n.id, n])), [run])
  const order = useMemo(() => orderFrom(run?.flow), [run])
  useEffect(() => {
    if (!run || sel) return
    const bad = order.find((id) => ['failed', 'error'].includes(run.results?.[id]?.status))
    setSel(bad || order.find((id) => !['start', 'end'].includes(nodes[id]?.type)))
  }, [run])

  if (!run) return <div className="page"><div className="empty">{t('common.loading')}</div></div>
  const s = run.summary || {}

  async function rerun() {
    const r = await post(`/api/flows/${run.flowId}/run`, { envId: run.envId, headed: run.options?.headed })
    navigate(`/runs/${r.runId}`)
  }

  return (
    <>
      <div className="topbar">
        <button className="iconbtn" onClick={() => history.length > 1 ? history.back() : navigate('/runs')}><ArrowLeft size={18} /></button>
        <div>
          <h1 className="row" style={{ gap: 10 }}>{run.flowName}<StatusPill status={run.status} /></h1>
          <div className="sub">{run.startedAt?.replace('T', ' ')} · {run.envName || t('ed.noEnv')}</div>
        </div>
        <div className="grow" />
        <button className="btn" onClick={() => navigate(`/flows/${run.flowId}`)}><Workflow size={15} />{t('runs.openFlow')}</button>
        <button className="btn primary" onClick={rerun} disabled={run.status === 'running'}><RotateCcw size={15} />{t('runs.rerun')}</button>
      </div>
      <div className="page">
        <div className="card stats">
          <Mini icon={Timer} label={t('runs.duration')} value={fmtMs(run.durationMs)} />
          <Mini icon={CheckCircle2} label={t('status.passed')} value={s.passed ?? '—'} color="var(--lime-ink)" />
          <Mini icon={CircleX} label={`${t('status.failed')} / ${t('status.error')}`} value={s.failed != null ? (s.failed || 0) + (s.error || 0) : '—'} color="var(--red)" />
          <Mini icon={SkipForward} label={t('status.skipped')} value={s.skipped ?? '—'} />
        </div>
        {run.error && <div className="card pad" style={{ marginTop: 16 }}><div className="sec-label">{t('run.error')}</div><JsonView value={run.error} /></div>}

        <div style={{ display: 'grid', gridTemplateColumns: 'minmax(0,1.35fr) minmax(360px,1fr)', gap: 16, marginTop: 16, alignItems: 'start' }}>
          <div className="col" style={{ gap: 16 }}>
            <div className="card" style={{ padding: '14px 4px 8px' }}>
              <div className="sec-h" style={{ padding: '0 16px', marginBottom: 4 }}><h2 style={{ fontSize: 16 }}>{t('run.timeline')}</h2></div>
              <Waterfall order={order} nodes={nodes} results={run.results || {}} running={run.status === 'running'} selected={sel} onSelect={setSel} />
            </div>
            {run.video && (
              <div className="card pad">
                <div className="sec-label" style={{ marginBottom: 10 }}>{t('run.video')}</div>
                <video src={`/api/runs/${run.id}/files/${run.video}`} controls style={{ width: '100%', borderRadius: 12, background: '#000' }} />
              </div>
            )}
            {run.variables && Object.keys(run.variables).length > 0 && (
              <div className="card pad"><div className="sec-label" style={{ marginBottom: 10 }}>{t('runs.vars')}</div><JsonView value={run.variables} /></div>
            )}
          </div>
          <div className="card pad" style={{ position: 'sticky', top: 0 }}>
            {sel && nodes[sel] ? (
              <>
                <div className="row" style={{ marginBottom: 14 }}><TypeIcon type={nodes[sel].type} size={34} radius={11} iconSize={17} /><div className="grow"><b>{nodes[sel].data?.label}</b><div className="small muted">{t(`n.${nodes[sel].type}`)}</div></div></div>
                <StepDetail node={nodes[sel]} result={run.results?.[sel]} runId={run.id} />
              </>
            ) : <div className="muted">{t('run.noDetail')}</div>}
          </div>
        </div>
      </div>
    </>
  )
}

function Mini({ icon: Icon, label, value, color }) {
  return (
    <div className="stat">
      <div className="stat-ic" style={color ? { background: color } : null}><Icon size={19} /></div>
      <div><div className="stat-l">{label}</div><div className="stat-v">{value}</div></div>
    </div>
  )
}
