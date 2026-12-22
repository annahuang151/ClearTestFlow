import { memo, useEffect, useMemo, useState } from 'react'
import { ReactFlow, ReactFlowProvider, Background, Controls, Handle, Position, MarkerType, useReactFlow } from '@xyflow/react'
import { ArrowLeft, Route, GitBranch, Check, Copy, Trash2, CircleAlert, Wand2, FileCode2, Play, CircleHelp, TriangleAlert, Server, ScrollText, MapPinOff } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { get, post, del, navigate, useToast, nodeSubtitle, useDataChanged } from '../lib.jsx'
import { TypeIcon } from '../components/common.jsx'
import { LAYERS, LAYER_ORDER, COL_W, ROW_H, useCopy, depths, runOrder, downstream } from './Maps.jsx'

/** Neighbours one step up and down of the given ids, plus the ids. */
function nearby(map, ids) {
  const out = new Set(ids)
  for (const e of map.edges) {
    if (ids.includes(e.source)) out.add(e.target)
    if (ids.includes(e.target)) out.add(e.source)
  }
  return out
}

const CodeNode = memo(function CodeNode({ data, selected }) {
  const { t } = useT()
  const n = data.node
  const L = LAYERS[n.layer] || LAYERS.logic
  const Icon = L.icon
  const nTests = (n.tests || []).length
  const dim = data.kind === 'changes' && !n.change
  return (
    <div className={`map-node ${selected ? 'selected' : ''} ${data.picked ? 'picked' : ''} ${dim ? 'context' : ''} ${n.change ? 'chg-' + n.change : ''}`}>
      <Handle type="target" position={Position.Left} />
      <button className="pick" title={data.picked ? t('map.unpick') : t('map.pick')} onClick={(e) => { e.stopPropagation(); data.onPick(n.id) }}>{data.picked && <Check size={12} strokeWidth={3} />}</button>
      <div className="ic" style={{ background: L.color }}><Icon size={17} /></div>
      <div style={{ minWidth: 0, flex: 1 }}>
        <div className="lbl ellipsis">{n.label}</div>
        {n.file && <div className={`sub ellipsis ${n.locationIssue ? 'bad' : ''}`}>{n.file}{n.line ? `:${n.line}` : ''}</div>}
        <div className="tags">
          {n.change && <span className={`pill chg ${n.change}`}>{t(`chg.${n.change}`)}</span>}
          {data.offSpec && <span className="pill failed">{t('map.offSpec')}</span>}
          {n.entry && <span className="pill entry">{t('map.entry')}</span>}
          {n.question && <span className="pill q"><CircleHelp size={10} />{t('map.question')}</span>}
          {n.conditions?.length > 0 && <span className="pill warn" title={n.conditions.join('\n')}><TriangleAlert size={10} />{t('map.cond')}</span>}
          {n.locationIssue && <span className="pill failed" title={t(`map.loc.${n.locationIssue}`)}><MapPinOff size={10} /></span>}
          {nTests > 0 ? <span className="pill"><Play size={9} />{nTests}</span> : <span className="pill faint">{t('map.viaUp')}</span>}
        </div>
      </div>
      <Handle type="source" position={Position.Right} />
    </div>
  )
})

const LaneNode = memo(function LaneNode({ data }) {
  const { t } = useT()
  const L = LAYERS[data.layer]
  const Icon = L.icon
  return <div className="map-lane" style={{ height: data.height }}><div className="map-lane-h"><Icon size={14} color={L.color} />{t(`layer.${data.layer}`)}</div></div>
})

const nodeTypes = { code: CodeNode, lane: LaneNode }

/** GIVEN / WHEN / THEN of one scenario. */
function Scenario({ s }) {
  const { t } = useT()
  return (
    <div className="scn">
      {s.name && <div className="small" style={{ fontWeight: 600 }}>{s.name}</div>}
      {['given', 'when', 'then'].map((k) => s[k] && <div key={k} className="small"><b className="gwt">{t(`map.${k}`)}</b>{s[k]}</div>)}
    </div>
  )
}

export default function MapView(props) {
  return <ReactFlowProvider><MapViewInner {...props} /></ReactFlowProvider>
}

function MapViewInner({ mapId }) {
  const { t } = useT()
  const toast = useToast()
  const copy = useCopy()
  const rf = useReactFlow()
  const [map, setMap] = useState(null)
  const [err, setErr] = useState('')
  const [sel, setSel] = useState(null)
  const [picked, setPicked] = useState([])
  const [withSetup, setWithSetup] = useState(true)
  const [withQuestions, setWithQuestions] = useState(false)
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [view, setView] = useState(null)

  const load = () => get(`/api/maps/${mapId}`).then((m) => {
    setMap(m)
    setView((v) => v ?? (m.kind === 'changes' && m.nodes.length > 16 ? 'near' : 'all'))
  }).catch((e) => setErr(e.message))
  useEffect(() => { load() }, [mapId])
  useDataChanged(['maps'], load)

  const toggle = (id) => setPicked((p) => (p.includes(id) ? p.filter((x) => x !== id) : [...p, id]))
  const byId = useMemo(() => Object.fromEntries((map?.nodes || []).map((n) => [n.id, n])), [map])
  const changedIds = useMemo(() => (map?.nodes || []).filter((n) => n.change).map((n) => n.id), [map])
  const offSpec = useMemo(() => new Set(map?.gaps?.changesWithoutRequirement || []), [map])

  const visible = useMemo(() => {
    if (!map) return new Set()
    if (view === 'near') return nearby(map, changedIds)
    if (view && view !== 'all' && byId[view]) return new Set(downstream(map, [view]))
    return new Set(map.nodes.map((n) => n.id))
  }, [map, view, changedIds, byId])

  useEffect(() => {
    if (!map) return
    const id = setTimeout(() => rf.fitView({ padding: 0.08, maxZoom: 1 }), 80)
    return () => clearTimeout(id)
  }, [map, view, rf])

  const layout = useMemo(() => {
    if (!map) return { pos: {}, lanes: [] }
    const vNodes = map.nodes.filter((n) => visible.has(n.id))
    const vEdges = map.edges.filter((e) => visible.has(e.source) && visible.has(e.target))
    const dep = depths(vNodes, vEdges)
    const cols = LAYER_ORDER.filter((l) => vNodes.some((n) => n.layer === l))
    const pos = {}
    let maxY = 0
    for (const [ci, layer] of cols.entries()) {
      let lastY = -Infinity
      const inCol = vNodes.filter((n) => n.layer === layer).sort((a, b) => dep[a.id] - dep[b.id])
      for (const n of inCol) {
        const y = Math.max(dep[n.id] * ROW_H, lastY + ROW_H)
        pos[n.id] = { x: ci * COL_W, y }
        lastY = y
        maxY = Math.max(maxY, y)
      }
    }
    const lanes = cols.map((layer, ci) => ({
      id: `lane-${layer}`, type: 'lane', position: { x: ci * COL_W - 12, y: -52 }, draggable: false, selectable: false,
      zIndex: -1, data: { layer, height: maxY + ROW_H + 30 },
    }))
    return { pos, lanes }
  }, [map, visible])

  const nodes = useMemo(() => {
    if (!map) return []
    return [...layout.lanes, ...map.nodes.filter((n) => visible.has(n.id)).map((n) => ({
      id: n.id, type: 'code', position: layout.pos[n.id], selected: sel === n.id, draggable: false,
      data: { node: n, kind: map.kind, picked: picked.includes(n.id), onPick: toggle, offSpec: offSpec.has(n.id) },
    }))]
  }, [map, layout, picked, sel, visible, offSpec])

  const edges = useMemo(() => (map?.edges || []).filter((e) => visible.has(e.source) && visible.has(e.target)).map((e, i) => {
    const on = picked.includes(e.source) && picked.includes(e.target)
    return {
      id: `e${i}`, source: e.source, target: e.target, label: e.label || undefined, type: 'smoothstep',
      className: on ? 'on' : '', markerEnd: { type: MarkerType.ArrowClosed, width: 15, height: 15, color: on ? '#3d7a1d' : undefined },
      labelBgPadding: [6, 3], labelBgBorderRadius: 6, labelStyle: { fontSize: 11, fontWeight: 560 },
    }
  }), [map, picked, visible])

  const order = useMemo(() => (map ? runOrder(map, picked) : []), [map, picked])
  const qPicked = order.filter((id) => byId[id]?.question)
  const runIds = order.filter((id) => withQuestions || !byId[id]?.question)
  const setupsUsed = (() => {
    if (!map || !withSetup) return []
    const ids = []
    for (const id of runIds) for (const s of byId[id]?.needs || []) if (!ids.includes(s)) ids.push(s)
    return (map.setups || []).filter((s) => ids.includes(s.id))
  })()
  const stepCount = setupsUsed.reduce((a, s) => a + s.steps.length, 0) + runIds.reduce((a, id) => a + (byId[id]?.tests || []).length, 0)
  const untested = runIds.filter((id) => !(byId[id]?.tests || []).length).map((id) => byId[id].label)
  const conditions = [...new Set(runIds.flatMap((id) => byId[id]?.conditions || []))]

  async function createFlow() {
    setBusy(true)
    try {
      const r = await post(`/api/maps/${map.id}/to-flow`, { nodes: order, name, withSetup, withQuestions })
      toast(t('map.created'))
      navigate(`/flows/${r.flow.id}`)
    } catch (e) { toast(e.message, 'error') } finally { setBusy(false) }
  }
  async function createEnv() {
    try {
      await post(`/api/maps/${map.id}/create-env`)
      toast(t('map.envCreated'))
      load()
    } catch (e) { toast(e.message, 'error') }
  }
  async function remove() {
    if (!confirm(t('common.confirmDelete', { name: map.name }))) return
    await del(`/api/maps/${map.id}`)
    navigate('/maps')
  }
  const select = (id) => { if (!visible.has(id)) setView('all'); setSel(id) }

  if (err) return <div className="page"><div className="card empty">{err}</div></div>
  if (!map) return <div className="page muted">{t('common.loading')}</div>
  const src = map.source || {}
  const fr = map.freshness
  const node = sel && byId[sel]
  const questions = map.nodes.filter((n) => n.question)
  const locBad = map.nodes.filter((n) => n.locationIssue)
  const entries = map.nodes.filter((n) => n.entry)
  const reqs = map.spec?.requirements || []
  const reqById = Object.fromEntries(reqs.map((r) => [r.id, r]))
  const nodesOfReq = (rid) => map.nodes.filter((n) => (n.requirements || []).includes(rid))
  const gap = map.gaps || {}
  const env = map.environment
  const chip = (id) => byId[id] && <button key={id} className="chip sm" onClick={() => select(id)}>{byId[id].label}</button>

  return (
    <div className="editor">
      <div className="ed-top">
        <button className="iconbtn" onClick={() => { localStorage.setItem('tf.mapsTab', map.kind); navigate('/maps') }}><ArrowLeft size={18} /></button>
        <span className={`pill ${map.kind === 'changes' ? 'warn' : ''}`}>{map.kind === 'changes' ? <GitBranch size={12} /> : <Route size={12} />}{t(`maps.tab.${map.kind}`)}</span>
        <b style={{ fontSize: 16 }}>{map.name}</b>
        {src.branch && <span className="pill mono">{src.branch}{src.base ? ` ← ${src.base}` : ''}</span>}
        <div className="grow" />
        <button className="btn sm ghost danger" onClick={remove}><Trash2 size={14} />{t('common.delete')}</button>
      </div>
      {fr?.stale && <div className="map-stale"><CircleAlert size={15} />{t('map.stale', { old: (src.commit || '').slice(0, 7), now: fr.head.slice(0, 7) })}</div>}
      <div className="ed-body">
        <div className="canvas-wrap">
          <ReactFlow nodes={nodes} edges={edges} nodeTypes={nodeTypes} fitView fitViewOptions={{ padding: 0.08, maxZoom: 1 }}
            minZoom={0.2} maxZoom={1.6} nodesConnectable={false} edgesFocusable={false} proOptions={{ hideAttribution: true }}
            onNodeClick={(_, n) => n.type === 'code' && setSel(n.id)} onPaneClick={() => setSel(null)}>
            <Background gap={22} size={1.4} color="var(--border-strong)" />
            <Controls showInteractive={false} position="bottom-left" />
          </ReactFlow>
          <div className="canvas-tools">
            <select className="select sm map-view" value={view || 'all'} onChange={(e) => setView(e.target.value)}>
              <option value="all">{t('map.view.all', { n: map.nodes.length })}</option>
              {changedIds.length > 0 && <option value="near">{t('map.view.near')}</option>}
              {entries.map((n) => <option key={n.id} value={n.id}>{t('map.view.entry', { name: n.label })}</option>)}
            </select>
            {visible.size < map.nodes.length && <span className="pill">{t('map.showing', { n: visible.size, total: map.nodes.length })}</span>}
            {map.kind === 'changes' && <>
              <button className="btn sm" onClick={() => setPicked(changedIds)}>{t('map.pickChanged')}</button>
              <button className="btn sm" onClick={() => setPicked(downstream(map, changedIds))}>{t('map.pickChangedDown')}</button>
            </>}
            <button className="btn sm" onClick={() => setPicked(map.nodes.filter((n) => visible.has(n.id) && (n.tests || []).length && !n.question).map((n) => n.id))}>{t('map.pickTestable')}</button>
            {picked.length > 0 && <button className="btn sm ghost" onClick={() => setPicked([])}>{t('map.clear')}</button>}
            <button className="btn sm" onClick={() => rf.fitView({ padding: 0.08, maxZoom: 1, duration: 300 })}><Wand2 size={13} />{t('ed.fit')}</button>
          </div>
          <div className="map-legend">
            {map.kind === 'changes'
              ? <>{['added', 'modified', 'removed'].map((c) => <span key={c} className={`pill chg ${c}`}>{t(`chg.${c}`)}</span>)}<span className="pill faint">{t('map.legend.context')}</span></>
              : <span className="small muted">{t('map.legend.feature')}</span>}
          </div>
        </div>

        <div className="inspector">
          <div className="insp-b">
            {node ? (
              <>
                <div className="row"><span className="ic" style={{ width: 30, height: 30, borderRadius: 9, background: LAYERS[node.layer].color, color: '#fff', display: 'grid', placeItems: 'center' }}>{(() => { const I = LAYERS[node.layer].icon; return <I size={16} /> })()}</span>
                  <div className="grow"><div style={{ fontWeight: 620 }}>{node.label}</div><div className="small muted">{t(`layer.${node.layer}`)}{node.entry ? ` · ${t('map.entry')}` : ''}</div></div></div>
                {node.detail && <div className="small">{node.detail}</div>}
                {node.change && <div className={`chg-note ${node.change}`}><b>{t(`chg.${node.change}`)}</b>{node.changeNote ? ` · ${node.changeNote}` : ''}</div>}
                {offSpec.has(node.id) && <div className="chg-note removed">{t('map.offSpecD')}</div>}
                {node.question && <div className="q-note"><CircleHelp size={15} style={{ flexShrink: 0, marginTop: 1 }} /><div><b>{t('map.question')}</b> · {node.question}<div className="small muted" style={{ marginTop: 4 }}>{t('map.questionNodeD')}</div></div></div>}
                {node.file && <>
                  <div className="sec-label">{t('map.where')}</div>
                  <div className="prompt-box mono"><FileCode2 size={14} /><span className="grow ellipsis">{node.file}{node.line ? `:${node.line}` : ''}</span><button className="iconbtn" onClick={() => copy(`${node.file}${node.line ? ':' + node.line : ''}`)}><Copy size={13} /></button></div>
                  {node.locationIssue && <div className="chg-note removed small">{t(`map.loc.${node.locationIssue}`)}</div>}
                </>}
                {(node.requirements || []).length > 0 && <>
                  <div className="sec-label">{t('map.linkedReq')}</div>
                  {node.requirements.map((rid) => reqById[rid] && (
                    <div key={rid} className="req"><div className="small"><span className="mono muted">{rid}</span> <b>{reqById[rid].title}</b></div>{(reqById[rid].scenarios || []).map((s, i) => <Scenario key={i} s={s} />)}</div>
                  ))}
                </>}
                {(node.conditions || []).length > 0 && <>
                  <div className="sec-label">{t('map.conditions')}</div>
                  {node.conditions.map((c, i) => <div key={i} className="small cond"><TriangleAlert size={13} style={{ flexShrink: 0, marginTop: 2 }} />{c}</div>)}
                </>}
                {(node.needs || []).length > 0 && <>
                  <div className="sec-label">{t('map.needs')}</div>
                  <div className="row wrap">{node.needs.map((s) => <span key={s} className="pill">{(map.setups || []).find((x) => x.id === s)?.label || s}</span>)}</div>
                </>}
                <div className="sec-label">{t('map.howTest')}</div>
                {(node.tests || []).length === 0 && <div className="small muted">{t('map.viaUpD')}</div>}
                {(node.tests || []).map((s, i) => (
                  <div key={i} className="map-step"><TypeIcon type={s.type} size={24} radius={7} iconSize={13} /><div className="grow"><div className="small" style={{ fontWeight: 560 }}>{s.label}</div><div className="small muted mono ellipsis">{nodeSubtitle(s.type, s.config)}</div></div></div>
                ))}
                <div className="row wrap" style={{ marginTop: 4 }}>
                  <button className={`btn sm ${picked.includes(node.id) ? '' : 'lime'}`} onClick={() => toggle(node.id)}>{picked.includes(node.id) ? t('map.unpick') : t('map.pick')}</button>
                  <button className="btn sm" onClick={() => setPicked(downstream(map, [node.id]))}>{t('map.fromHere')}</button>
                  <button className="btn sm" onClick={() => setPicked([node.id])}>{t('map.onlyThis')}</button>
                </div>
              </>
            ) : (
              <>
                <div className="sec-label" style={{ marginTop: 0 }}>{t('map.overview')}</div>
                {map.description && <div className="small">{map.description}</div>}
                <div className="map-src small">
                  {src.feature && <><span className="muted">{t('map.feature')}</span><span>{src.feature}</span></>}
                  {src.branch && <><span className="muted">{t('map.branch')}</span><span className="mono">{src.branch}</span></>}
                  {src.base && <><span className="muted">{t('map.base')}</span><span className="mono">{src.base}</span></>}
                  {src.commit && <><span className="muted">{t('map.commit')}</span><span className="mono">{src.commit.slice(0, 10)}</span></>}
                  {src.repoPath && <><span className="muted">{t('map.repo')}</span><span className="mono ellipsis" title={src.repoPath}>{src.repoPath}</span></>}
                </div>

                {locBad.length > 0 && <div className="chg-note removed small"><b>{t('map.locProblems', { n: locBad.length })}</b><div className="row wrap" style={{ marginTop: 6 }}>{locBad.map((n) => chip(n.id))}</div></div>}

                {map.spec && <>
                  <div className="sec-label"><ScrollText size={13} />{t('map.spec')}</div>
                  {map.spec.source && <div className="small mono muted ellipsis" title={map.spec.source}>{map.spec.source}</div>}
                  {(gap.requirementsWithoutCode || []).length > 0 && <div className="gap bad"><b>{t('map.gap.noCode', { n: gap.requirementsWithoutCode.length })}</b><div className="small muted">{t('map.gap.noCodeD')}</div>{gap.requirementsWithoutCode.map((rid) => <div key={rid} className="small">· <span className="mono">{rid}</span> {reqById[rid]?.title}</div>)}</div>}
                  {(gap.changesWithoutRequirement || []).length > 0 && <div className="gap warn"><b>{t('map.gap.noSpec', { n: gap.changesWithoutRequirement.length })}</b><div className="small muted">{t('map.gap.noSpecD')}</div><div className="row wrap" style={{ marginTop: 4 }}>{gap.changesWithoutRequirement.map(chip)}</div></div>}
                  {!(gap.requirementsWithoutCode || []).length && !(gap.changesWithoutRequirement || []).length && <div className="gap ok">{t('map.gap.none')}</div>}
                  {reqs.map((r) => (
                    <details key={r.id} className="req">
                      <summary className="small">{r.change && <span className={`pill chg ${r.change}`}>{t(`chg.${r.change}`)}</span>} <span className="mono muted">{r.id}</span> <b>{r.title}</b> <span className="muted nowrap">· {t('map.nodesN', { n: nodesOfReq(r.id).length })}</span></summary>
                      {r.text && <div className="small" style={{ margin: '6px 0' }}>{r.text}</div>}
                      {(r.scenarios || []).map((s, i) => <Scenario key={i} s={s} />)}
                      <div className="row wrap" style={{ marginTop: 6 }}>{nodesOfReq(r.id).map((n) => chip(n.id))}</div>
                    </details>
                  ))}
                </>}

                {questions.length > 0 && <>
                  <div className="sec-label"><CircleHelp size={13} />{t('map.questionsT', { n: questions.length })}
                    <button className="btn sm ghost" style={{ marginLeft: 'auto' }} onClick={() => copy(questions.map((n) => `- ${n.label}: ${n.question}${n.file ? ` (${n.file}${n.line ? ':' + n.line : ''})` : ''}`).join('\n'))}><Copy size={12} />{t('map.copyList')}</button></div>
                  <div className="small muted">{t('map.questionsD')}</div>
                  {questions.map((n) => <div key={n.id} className="q-item" onClick={() => select(n.id)}><b>{n.label}</b><div className="small">{n.question}</div></div>)}
                </>}

                <div className="sec-label"><Server size={13} />{t('map.env')}</div>
                {map.envName ? <div className="row wrap small"><span className="muted">{t('map.envUse')}</span><a className="pill" href="#/environments">{map.envName}</a></div>
                  : env ? <>
                    <div className="small">{t('map.envWill', { name: env.name || map.name })}</div>
                    <div className="small muted mono">{[...(env.variables || []).map((v) => `${v.key}=${v.value}`), ...(env.databases || []).map((d) => `db ${d.name} (${d.driver})`)].join(' · ')}</div>
                    <button className="btn sm" style={{ alignSelf: 'flex-start' }} onClick={createEnv}><Server size={13} />{t('map.envCreate')}</button>
                  </> : <div className="small muted">{t('map.envNone')}</div>}
                {(env?.secrets || []).length > 0 && <div className="small"><span className="muted">{t('map.envSecrets')}</span>{env.secrets.map((s) => <div key={s.name}>· <span className="mono">{s.name}</span>{s.hint ? <span className="muted"> — {s.hint}</span> : null}</div>)}</div>}

                {(src.files || []).length > 0 && <>
                  <div className="sec-label">{t('map.files')}</div>
                  {src.files.map((f) => (
                    <div key={f.path} className="map-file">
                      <div className="row"><span className={`pill chg ${f.change || 'modified'}`}>{t(`chg.${f.change || 'modified'}`)}</span><span className="mono small ellipsis grow" title={f.path}>{f.path}</span></div>
                      <div className="row wrap">{(f.nodes || []).length ? f.nodes.map(chip) : <span className="small muted">{t('map.noNode')}</span>}</div>
                    </div>
                  ))}
                </>}
                {(map.setups || []).length > 0 && <>
                  <div className="sec-label">{t('map.setups')}</div>
                  {map.setups.map((s) => <div key={s.id} className="small">· {s.label} <span className="muted">({s.steps.length})</span></div>)}
                </>}
                {map.notes && <><div className="sec-label">{t('map.notes')}</div><div className="notes">{map.notes}</div></>}
                <div className="small muted" style={{ marginTop: 6 }}>{t('map.clickNode')}</div>
              </>
            )}
          </div>

          <div className="map-tray">
            {order.length === 0 ? <div className="small muted">{t('map.trayEmpty')}</div> : (
              <>
                <div className="row"><b>{t('map.selected', { n: order.length })}</b><span className="small muted">· {t('map.willMake', { n: stepCount })}</span></div>
                <div className="map-order">
                  {setupsUsed.map((s) => <span key={s.id} className="pill">{s.label}</span>)}
                  {order.map((id) => <span key={id} className={`pill ${(byId[id].question && !withQuestions) || !(byId[id].tests || []).length ? 'faint' : 'passed'}`} onClick={() => setSel(id)}>{byId[id].question && <CircleHelp size={10} />}{byId[id].label}</span>)}
                </div>
                {untested.length > 0 && <div className="small muted">{t('map.noTests')} {untested.join(', ')}</div>}
                {conditions.length > 0 && <div className="small cond-box"><b>{t('map.trayConditions')}</b>{conditions.map((c, i) => <div key={i}>· {c}</div>)}</div>}
                {(map.setups || []).length > 0 && <label className="row small"><input type="checkbox" checked={withSetup} onChange={(e) => setWithSetup(e.target.checked)} />{t('map.withSetup')}</label>}
                {qPicked.length > 0 && <label className="row small"><input type="checkbox" checked={withQuestions} onChange={(e) => setWithQuestions(e.target.checked)} />{t('map.withQuestions', { n: qPicked.length })}</label>}
                <input className="input sm" placeholder={t('map.flowName')} value={name} onChange={(e) => setName(e.target.value)} />
                <button className="btn primary" disabled={busy || stepCount === 0} onClick={createFlow}><Play size={14} />{t('map.create')}</button>
              </>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}
