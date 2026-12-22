import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ReactFlow, ReactFlowProvider, Background, Controls, MiniMap, addEdge, useNodesState, useEdgesState, useReactFlow, MarkerType } from '@xyflow/react'
import { ArrowLeft, Play, Square, Save, Sparkles, Wand2, Monitor, Download, Search, Copy, Trash2, X, ChevronDown, ChevronUp, ExternalLink, Circle, Video, Settings2, PlayCircle } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { get, put, post, navigate, uid, defaultConfig, NODE_TYPES, useToast, download, fmtMs, subscribeRun, useDataChanged } from '../lib.jsx'
import { nodeTypes, RunState } from '../components/FlowNodes.jsx'
import { ConfigForm, AssertionEditor, ExtractEditor } from '../components/NodeForms.jsx'
import { StatusPill, Modal, Waterfall, StepDetail, KVEditor, TypeIcon } from '../components/common.jsx'
import AiPanel from '../components/AiPanel.jsx'

const PALETTE = [
  ['api', [['http']]],
  ['ui', [['ui', { action: 'open', url: '/' }, 'n.ui.open'], ['ui', { action: 'click', by: 'role', target: 'button', name: '' }, 'n.ui.click'],
    ['ui', { action: 'fill', by: 'label', target: '', value: '' }, 'n.ui.fill'], ['ui', { action: 'assert', by: 'css', target: '', assertions: [{ source: 'text', path: '', op: 'contains', expected: '' }] }, 'n.ui.assert']]],
  ['db', [['db']]],
  ['util', [['wait'], ['setVar'], ['assert'], ['log']]],
]
const EDGE_OPTS = { type: 'smoothstep', markerEnd: { type: MarkerType.ArrowClosed, width: 16, height: 16 } }

function cleanNodes(nodes) {
  return nodes.map(({ id, type, position, data }) => ({ id, type, position: { x: Math.round(position.x), y: Math.round(position.y) }, data }))
}
function cleanEdges(edges) { return edges.map(({ id, source, target }) => ({ id, source, target })) }

function orderOf(nodes, edges) {
  const byId = Object.fromEntries(nodes.map((n) => [n.id, n]))
  const out = {}
  const indeg = Object.fromEntries(nodes.map((n) => [n.id, 0]))
  for (const e of edges) if (byId[e.source] && byId[e.target]) { (out[e.source] ||= []).push(e.target); indeg[e.target]++ }
  const start = nodes.find((n) => n.type === 'start')
  const roots = start ? [start.id] : nodes.filter((n) => !indeg[n.id]).map((n) => n.id)
  const reach = new Set(); const st = [...roots]
  while (st.length) { const id = st.pop(); if (reach.has(id)) continue; reach.add(id); st.push(...(out[id] || [])) }
  const deg = {}; for (const id of reach) deg[id] = 0
  for (const [s, ts] of Object.entries(out)) if (reach.has(s)) for (const t of ts) deg[t]++
  const pos = (id) => [byId[id].position.y, byId[id].position.x]
  const cmp = (a, b) => pos(a)[0] - pos(b)[0] || pos(a)[1] - pos(b)[1]
  let ready = [...reach].filter((id) => deg[id] === 0).sort(cmp)
  const order = []
  while (ready.length) {
    const id = ready.shift(); order.push(id)
    for (const t of out[id] || []) if (--deg[t] === 0) { ready.push(t); ready.sort(cmp) }
  }
  return { order, unreachable: nodes.filter((n) => !reach.has(n.id)).map((n) => n.id) }
}

export default function Editor(props) {
  return <ReactFlowProvider><EditorInner {...props} /></ReactFlowProvider>
}

function EditorInner({ flowId }) {
  const { t } = useT()
  const toast = useToast()
  const rf = useReactFlow()
  const [flow, setFlow] = useState(null)
  const [nodes, setNodes, onNodesChange] = useNodesState([])
  const [edges, setEdges, onEdgesChange] = useEdgesState([])
  const [dirty, setDirty] = useState(false)
  const [envs, setEnvs] = useState([])
  const [envId, setEnvId] = useState('')
  const [selId, setSelId] = useState(null)
  const [tab, setTab] = useState('config')
  const [headed, setHeaded] = useState(false)
  const [run, setRun] = useState(null) // {id, status, order, results, logs, done}
  const [drawer, setDrawer] = useState('timeline')
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [aiOpen, setAiOpen] = useState(false)
  const [recordOpen, setRecordOpen] = useState(false)
  const [palTab, setPalTab] = useState('steps')
  const [lib, setLib] = useState([])
  const [libQ, setLibQ] = useState('')
  const [now, setNow] = useState(null)
  const esRef = useRef(null)
  const wrapRef = useRef(null)

  useEffect(() => {
    Promise.all([get(`/api/flows/${flowId}`), get('/api/environments')]).then(([f, e]) => {
      setFlow(f)
      setNodes(f.nodes || [])
      setEdges((f.edges || []).map((x) => ({ ...x, ...EDGE_OPTS })))
      setEnvs(e)
      setEnvId(f.defaultEnvId && e.some((x) => x.id === f.defaultEnvId) ? f.defaultEnvId : (e[0]?.id || ''))
      setTimeout(() => rf.fitView({ padding: 0.25, maxZoom: 1 }), 50)
      if (f.lastRun?.runId) loadRun(f.lastRun.runId, false)
    }).catch((err) => toast(err.message, 'error'))
    get('/api/library').then(setLib)
    return () => esRef.current?.close()
  }, [flowId])

  useEffect(() => {
    const warn = (e) => { if (dirty) { e.preventDefault(); e.returnValue = '' } }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  useEffect(() => {
    if (!run || run.done) { setNow(null); return }
    const id = setInterval(() => setNow(Date.now() / 1000), 200)
    return () => clearInterval(id)
  }, [run?.id, run?.done])

  const env = envs.find((e) => e.id === envId)
  const sel = nodes.find((n) => n.id === selId)
  const nodeMap = useMemo(() => Object.fromEntries(nodes.map((n) => [n.id, n])), [nodes])
  const touch = () => setDirty(true)

  const onNodesChangeD = useCallback((ch) => { onNodesChange(ch); if (ch.some((c) => c.type !== 'select' && c.type !== 'dimensions')) setDirty(true) }, [onNodesChange])
  const onEdgesChangeD = useCallback((ch) => { onEdgesChange(ch); if (ch.some((c) => c.type !== 'select')) setDirty(true) }, [onEdgesChange])
  const onConnect = useCallback((c) => { setEdges((es) => addEdge({ ...c, id: uid('e'), ...EDGE_OPTS }, es)); setDirty(true) }, [setEdges])

  function updateNode(id, patch) {
    setNodes((ns) => ns.map((n) => (n.id === id ? { ...n, data: { ...n.data, ...patch } } : n)))
    touch()
  }
  function updateConfig(id, patch) {
    setNodes((ns) => ns.map((n) => (n.id === id ? { ...n, data: { ...n.data, config: { ...(n.data.config || {}), ...patch } } } : n)))
    touch()
  }

  async function save(silent) {
    const body = { ...flow, nodes: cleanNodes(nodes), edges: cleanEdges(edges), defaultEnvId: envId }
    const f = await put(`/api/flows/${flowId}`, body)
    setFlow(f)
    setDirty(false)
    if (!silent) toast(t('common.saved'))
    return f
  }

  useEffect(() => {
    const k = (e) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') { e.preventDefault(); save() }
      if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); startRun() }
    }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  })

  function addNode(type, preset, labelKey, position) {
    const id = uid('n')
    const config = { ...defaultConfig(type), ...(preset || {}) }
    const label = labelKey ? t(labelKey) : t(`n.${type}`)
    let pos = position
    const anchor = sel && sel.type !== 'end' ? sel : null
    let newEdges = null
    if (!pos) {
      const { order } = orderOf(nodes, edges)
      const after = anchor || nodeMap[order.filter((x) => nodeMap[x]?.type !== 'end').slice(-1)[0]]
      if (after) {
        pos = { x: after.position.x, y: after.position.y + 120 }
        const outs = edges.filter((e) => e.source === after.id)
        const shift = new Set()
        const walk = (nid) => { if (shift.has(nid)) return; shift.add(nid); edges.filter((e) => e.source === nid).forEach((e) => walk(e.target)) }
        outs.forEach((e) => walk(e.target))
        setNodes((ns) => ns.map((n) => (shift.has(n.id) ? { ...n, position: { ...n.position, y: n.position.y + 120 } } : n)))
        newEdges = [...edges.filter((e) => e.source !== after.id), { id: uid('e'), source: after.id, target: id, ...EDGE_OPTS },
          ...outs.map((e) => ({ id: uid('e'), source: id, target: e.target, ...EDGE_OPTS }))]
      } else pos = { x: 0, y: 0 }
    }
    setNodes((ns) => [...ns.map((n) => ({ ...n, selected: false })), { id, type, position: pos, data: { label, config }, selected: true }])
    if (newEdges) setEdges(newEdges)
    setSelId(id)
    setTab('config')
    touch()
    return id
  }

  async function addFromLibrary(item, position) {
    const cfg = await get(`/api/library/${item.id}/node-config?envId=${envId}`)
    const id = addNode('http', cfg, null, position)
    updateNode(id, { label: item.name || `${item.method} ${item.path}` })
  }

  function onDragStart(e, payload) {
    e.dataTransfer.setData('application/cleartestflow', JSON.stringify(payload))
    e.dataTransfer.effectAllowed = 'move'
  }
  function onDrop(e) {
    e.preventDefault()
    const raw = e.dataTransfer.getData('application/cleartestflow')
    if (!raw) return
    const p = JSON.parse(raw)
    const pos = rf.screenToFlowPosition({ x: e.clientX - 134, y: e.clientY - 28 })
    if (p.lib) addFromLibrary(p.lib, pos)
    else addNode(p.type, p.preset, p.labelKey, pos)
  }

  function removeSel() {
    if (!sel || sel.type === 'start') return
    const ins = edges.filter((e) => e.target === sel.id).map((e) => e.source)
    const outs = edges.filter((e) => e.source === sel.id).map((e) => e.target)
    const bridge = ins.length === 1 && outs.length === 1 ? [{ id: uid('e'), source: ins[0], target: outs[0], ...EDGE_OPTS }] : []
    setEdges((es) => [...es.filter((e) => e.source !== sel.id && e.target !== sel.id), ...bridge])
    setNodes((ns) => ns.filter((n) => n.id !== sel.id))
    setSelId(null)
    touch()
  }
  function duplicateSel() {
    if (!sel || ['start', 'end'].includes(sel.type)) return
    const id = addNode(sel.type, JSON.parse(JSON.stringify(sel.data.config || {})))
    updateNode(id, { label: `${sel.data.label} (2)` })
  }

  function tidy() {
    const { order, unreachable } = orderOf(nodes, edges)
    const pos = {}
    order.forEach((id, i) => { pos[id] = { x: 0, y: i * 120 } })
    unreachable.forEach((id, i) => { pos[id] = { x: 360, y: i * 120 } })
    setNodes((ns) => ns.map((n) => ({ ...n, position: pos[n.id] || n.position })))
    touch()
    setTimeout(() => rf.fitView({ padding: 0.25, maxZoom: 1, duration: 300 }), 30)
  }

  function applyDraft(draft, mode) {
    if (mode === 'append') {
      const { order } = orderOf(nodes, edges)
      const end = nodes.find((n) => n.type === 'end')
      const lastStep = order.filter((id) => nodeMap[id]?.type !== 'end').slice(-1)[0]
      const last = nodeMap[lastStep]
      const steps = draft.nodes.filter((n) => !['start', 'end'].includes(n.type))
      const baseY = last ? last.position.y : 0
      const x = last ? last.position.x : 0
      const added = steps.map((n, i) => ({ ...n, position: { x, y: baseY + 120 * (i + 1) } }))
      const chain = [last?.id, ...added.map((n) => n.id), end?.id].filter(Boolean)
      const newEdges = edges.filter((e) => !(e.source === last?.id && e.target === end?.id))
      for (let i = 0; i < chain.length - 1; i++) newEdges.push({ id: uid('e'), source: chain[i], target: chain[i + 1], ...EDGE_OPTS })
      setNodes((ns) => [...ns.map((n) => (n.id === end?.id ? { ...n, position: { x, y: baseY + 120 * (added.length + 1) } } : n)), ...added])
      setEdges(newEdges)
    } else {
      setNodes(draft.nodes)
      setEdges(draft.edges.map((e) => ({ ...e, ...EDGE_OPTS })))
      if (!flow.description && draft.description) setFlow((f) => ({ ...f, description: draft.description }))
      if ((flow.name === t('flows.newName') || !flow.name) && draft.name) setFlow((f) => ({ ...f, name: draft.name }))
    }
    touch()
    setAiOpen(false)
    setTimeout(() => rf.fitView({ padding: 0.25, maxZoom: 1, duration: 300 }), 60)
  }

  function applyRecording(recNodes) {
    const draft = { nodes: recNodes.map((n) => ({ ...n, id: uid('n') })) }
    applyDraft({ nodes: draft.nodes }, 'append')
  }

  // ---------- run ----------
  async function loadRun(runId, open = true) {
    const r = await get(`/api/runs/${runId}`).catch(() => null)
    if (!r) return
    const ord = r.flow ? orderOf(r.flow.nodes || [], r.flow.edges || []).order : []
    setRun({ id: r.id, status: r.status, order: ord, results: r.results || {}, logs: [], done: r.status !== 'running', durationMs: r.durationMs, video: r.video })
    if (r.status === 'running') subscribe(r.id)
    if (open) setDrawerOpen(true)
  }

  function subscribe(runId) {
    esRef.current?.close()
    const sub = subscribeRun(runId, (evt) => {
      setRun((r) => {
        if (!r || r.id !== runId) return r
        const results = { ...r.results }
        let { order, logs, status, done, durationMs, video } = r
        if (evt.type === 'run_start') { order = evt.order; Object.keys(results).forEach((k) => delete results[k]) }
        if (evt.type === 'node_start') results[evt.nodeId] = { startTs: evt.ts, status: null, attempt: evt.attempt }
        if (evt.type === 'node_end') results[evt.nodeId] = { ...evt, startTs: evt.startTs || results[evt.nodeId]?.startTs }
        if (evt.type === 'log') logs = [...logs, evt]
        if (evt.type === 'node_retry') logs = [...logs, { level: 'warn', ts: evt.ts, msg: `retry ${nodeMap[evt.nodeId]?.data?.label}: ${evt.error}` }]
        if (evt.type === 'run_end') { status = evt.status; done = true; durationMs = evt.durationMs; video = evt.video }
        return { ...r, results, order, logs, status, done, durationMs, video }
      })
      if (evt.type === 'run_end') {
        sub.close()
        setFlow((f) => ({ ...f, lastRun: { runId, status: evt.status } }))
        toast(`${t('status.' + evt.status)} · ${fmtMs(evt.durationMs)}`, evt.status === 'passed' ? 'info' : 'error')
      }
    })
    esRef.current = sub
  }

  // The AI (through MCP) may change or run this flow from another process.
  useDataChanged(['flows'], async () => {
    if (dirty) return
    const f = await get(`/api/flows/${flowId}`).catch(() => null)
    if (!f || f.version === flow?.version) return
    setFlow(f)
    setNodes(f.nodes || [])
    setEdges((f.edges || []).map((x) => ({ ...x, ...EDGE_OPTS })))
  })
  useDataChanged(['runs'], async () => {
    if (run && !run.done) return
    const [latest] = await get(`/api/runs?flowId=${flowId}&limit=1`).catch(() => [])
    if (latest && latest.status === 'running' && latest.id !== run?.id) loadRun(latest.id)
  })

  async function startRun(onlyNodes) {
    if (run && !run.done) return
    try {
      if (dirty) await save(true)
      const { runId } = await post(`/api/flows/${flowId}/run`, { envId, headed, onlyNodes })
      const { order } = orderOf(nodes, edges)
      setRun({ id: runId, status: 'running', order, results: {}, logs: [], done: false })
      setDrawerOpen(true)
      setDrawer('timeline')
      subscribe(runId)
    } catch (e) { toast(e.message, 'error') }
  }
  async function stopRun() { if (run) await post(`/api/runs/${run.id}/stop`) }

  // variables known at the selected node
  const varHints = useMemo(() => {
    const out = []
    for (const v of env?.variables || []) if (v.key) out.push(`{{env.${v.key}}}`)
    for (const s of env?.secretNames || []) out.push(`{{secret.${s}}}`)
    for (const v of flow?.variables || []) if (v.key) out.push(`{{${v.key}}}`)
    for (const n of nodes) {
      const c = n.data?.config || {}
      for (const x of c.extract || []) if (x.name) out.push(`{{${x.name}}}`)
      if (c.saveAs) out.push(`{{${c.saveAs}}}`)
      for (const v of c.vars || []) if (v.key) out.push(`{{${v.key}}}`)
    }
    return [...new Set(out), '{{$uuid}}', '{{$timestamp}}', '{{$now(%Y-%m-%d)}}', '{{$randomInt(1,100)}}', '{{$randomString(8)}}']
  }, [env, nodes, flow])

  if (!flow) return <div className="page"><div className="empty">{t('common.loading')}</div></div>

  const running = run && !run.done
  const libShown = lib.filter((x) => !libQ || `${x.method} ${x.path} ${x.name}`.toLowerCase().includes(libQ.toLowerCase()))
  const runResults = run?.results || {}

  return (
    <div className="editor">
      <div className="ed-top">
        <button className="iconbtn" onClick={() => { if (!dirty || confirm(t('ed.unsavedLeave'))) navigate('/flows') }}><ArrowLeft size={18} /></button>
        <input className="ed-name" value={flow.name} onChange={(e) => { setFlow({ ...flow, name: e.target.value }); touch() }} />
        {dirty && <span className="pill warn"><Circle size={7} fill="currentColor" />{t('ed.saveFirst')}</span>}
        {flow.lastRun && !dirty && <StatusPill status={flow.lastRun.status} />}
        <div className="grow" />
        <select className="select sm" style={{ width: 190 }} value={envId} onChange={(e) => { setEnvId(e.target.value); touch() }} title={t('ed.env')}>
          <option value="">{t('ed.noEnv')}</option>
          {envs.map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
        </select>
        <label className="chip" title={t('ed.headed')} style={headed ? { background: 'var(--purple-soft)', borderColor: 'transparent', color: 'var(--purple)' } : null}>
          <input type="checkbox" hidden checked={headed} onChange={(e) => setHeaded(e.target.checked)} /><Monitor size={14} />{t('ed.headed')}
        </label>
        <button className="btn" onClick={() => setRecordOpen(true)} title={t('ed.recordUi')}><Video size={15} /></button>
        <button className="btn" onClick={() => download(`${flow.name}.cleartestflow.json`, { ...flow, nodes: cleanNodes(nodes), edges: cleanEdges(edges) })} title={t('common.export')}><Download size={15} /></button>
        <button className="btn" onClick={() => setAiOpen((x) => !x)}><Sparkles size={15} />{t('ed.ai')}</button>
        <button className="btn" onClick={() => save()} disabled={!dirty}><Save size={15} />{t('common.save')}</button>
        {running
          ? <button className="btn danger" onClick={stopRun}><Square size={14} fill="currentColor" />{t('common.stop')}</button>
          : <button className="btn primary" onClick={() => startRun()} title="Ctrl+Enter"><Play size={14} fill="currentColor" />{t('ed.run')}</button>}
      </div>

      <div className="ed-body">
        <div className="palette">
          <div className="tabs" style={{ padding: '0 8px' }}>
            <button className={palTab === 'steps' ? 'on' : ''} onClick={() => setPalTab('steps')}>{t('ed.palette')}</button>
            <button className={palTab === 'lib' ? 'on' : ''} onClick={() => setPalTab('lib')}>{t('ed.fromLib')} <span className="badge">{lib.length}</span></button>
          </div>
          <div className="scroll">
            {palTab === 'steps' && (
              <>
                <div className="small muted" style={{ margin: '8px 4px 0' }}>{t('ed.paletteHint')}</div>
                {PALETTE.map(([g, items]) => (
                  <div key={g}>
                    <div className="pal-group">{t(`ed.g.${g}`)}</div>
                    {items.map(([type, preset, labelKey], i) => (
                      <div key={i} className="pal-item" draggable onDragStart={(e) => onDragStart(e, { type, preset, labelKey })} onClick={() => addNode(type, preset, labelKey)}>
                        <span className="ic" style={{ background: NODE_TYPES[type].soft, color: NODE_TYPES[type].color }}>{(() => { const I = NODE_TYPES[type].icon; return <I size={16} /> })()}</span>
                        <div style={{ minWidth: 0 }}><div className="nm">{labelKey ? t(labelKey) : t(`n.${type}`)}</div><div className="ds ellipsis">{t(`n.${type}.d`)}</div></div>
                      </div>
                    ))}
                  </div>
                ))}
                <div className="pal-group">{t('ed.recordUi')}</div>
                <button className="btn sm" style={{ width: '100%' }} onClick={() => setRecordOpen(true)}><Video size={14} />{t('ed.recordUi')}</button>
              </>
            )}
            {palTab === 'lib' && (
              <>
                <div className="searchbox" style={{ margin: '10px 0' }}><Search size={14} /><input className="input sm" value={libQ} onChange={(e) => setLibQ(e.target.value)} placeholder={t('common.search')} /></div>
                {lib.length === 0 && <div className="small muted">{t('ed.libEmpty')}</div>}
                {libShown.map((x) => (
                  <div key={x.id} className="pal-item" draggable onDragStart={(e) => onDragStart(e, { lib: x })} onClick={() => addFromLibrary(x)} title={x.sampleUrl}>
                    <span className={`method ${x.method}`} style={{ minWidth: 46 }}>{x.method}</span>
                    <div style={{ minWidth: 0 }}><div className="nm ellipsis mono" style={{ fontSize: 12 }}>{x.path}</div><div className="ds ellipsis">{x.host}</div></div>
                  </div>
                ))}
              </>
            )}
          </div>
        </div>

        <div className="canvas-wrap" ref={wrapRef} onDragOver={(e) => { e.preventDefault(); e.dataTransfer.dropEffect = 'move' }} onDrop={onDrop}>
          <RunState.Provider value={runResults}>
            <ReactFlow nodes={nodes} edges={edges.map((e) => (running && runResults[e.source]?.status === 'passed' && runResults[e.target] && !runResults[e.target].status ? { ...e, animated: true } : e))}
              nodeTypes={nodeTypes} onNodesChange={onNodesChangeD} onEdgesChange={onEdgesChangeD} onConnect={onConnect}
              onNodeClick={(_, n) => { setSelId(n.id); if (runResults[n.id] && run?.done && runResults[n.id].status !== 'passed') setTab('result') }}
              onPaneClick={() => setSelId(null)} deleteKeyCode={['Delete']} fitView minZoom={0.2} maxZoom={1.6}
              defaultEdgeOptions={EDGE_OPTS} proOptions={{ hideAttribution: true }} snapToGrid snapGrid={[10, 10]}>
              <Background gap={22} size={1.4} color="var(--border-strong)" />
              <Controls showInteractive={false} position="bottom-left" style={{ marginBottom: drawerOpen && run ? 300 : 14 }} />
              <MiniMap pannable zoomable nodeColor={(n) => NODE_TYPES[n.type]?.color || '#999'} nodeBorderRadius={8} style={{ marginBottom: drawerOpen && run ? 300 : 14 }} maskColor="rgba(120,120,110,.12)" />
            </ReactFlow>
          </RunState.Provider>
          <div className="canvas-tools">
            <button className="btn sm" onClick={tidy}><Wand2 size={13} />{t('ed.layout')}</button>
            <button className="btn sm" onClick={() => rf.fitView({ padding: 0.25, maxZoom: 1, duration: 300 })}>{t('ed.fit')}</button>
          </div>

          {run && (
            <div className="drawer" style={{ height: drawerOpen ? 290 : 42 }}>
              <div className="drawer-h">
                <b>{t('run.console')}</b>
                <StatusPill status={run.status} />
                {run.durationMs != null && <span className="pill">{fmtMs(run.durationMs)}</span>}
                <div className="seg" style={{ marginLeft: 8 }}>
                  <button className={drawer === 'timeline' ? 'on' : ''} onClick={() => { setDrawer('timeline'); setDrawerOpen(true) }}>{t('run.timeline')}</button>
                  <button className={drawer === 'log' ? 'on' : ''} onClick={() => { setDrawer('log'); setDrawerOpen(true) }}>{t('run.log')}{run.logs.length ? ` · ${run.logs.length}` : ''}</button>
                </div>
                <div className="grow" />
                <a className="btn sm ghost" href={`#/runs/${run.id}`}><ExternalLink size={13} />{t('run.openFull')}</a>
                <button className="iconbtn" onClick={() => setDrawerOpen((x) => !x)}>{drawerOpen ? <ChevronDown size={17} /> : <ChevronUp size={17} />}</button>
              </div>
              {drawerOpen && (
                <div className="drawer-b">
                  {drawer === 'timeline' && <Waterfall order={run.order} nodes={nodeMap} results={runResults} running={!run.done} now={now} selected={selId}
                    onSelect={(id) => { setSelId(id); setTab('result'); setNodes((ns) => ns.map((n) => ({ ...n, selected: n.id === id }))) }} />}
                  {drawer === 'log' && (
                    <div style={{ padding: '6px 0' }}>
                      {run.logs.length === 0 && <div className="small muted" style={{ padding: 14 }}>—</div>}
                      {run.logs.map((l, i) => <div key={i} className={`logline ${l.level}`}><span className="tm">{l.ts ? new Date(l.ts * 1000).toLocaleTimeString() : ''}</span><span>{l.msg}</span></div>)}
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
          {aiOpen && <div className="ai-drawer"><div style={{ padding: 18, height: '100%' }}><AiPanel flow={{ ...flow, nodes: cleanNodes(nodes), edges: cleanEdges(edges) }} envId={envId} onApply={applyDraft} onClose={() => setAiOpen(false)} compact /></div></div>}
        </div>

        <div className="inspector">
          {!sel && <FlowSettings flow={flow} setFlow={(f) => { setFlow(f); touch() }} t={t} nodes={nodes} />}
          {sel && ['start', 'end'].includes(sel.type) && (
            <div className="insp-b"><div className="empty"><TypeIcon type={sel.type} size={44} radius={14} iconSize={20} /><div className="big">{t(`n.${sel.type}`)}</div><div className="small">{t('ed.noSelectionD')}</div></div></div>
          )}
          {sel && !['start', 'end'].includes(sel.type) && (
            <>
              <div className="insp-h">
                <TypeIcon type={sel.type} size={34} radius={11} iconSize={17} />
                <input className="input" style={{ fontWeight: 600 }} value={sel.data.label || ''} onChange={(e) => updateNode(sel.id, { label: e.target.value })} />
                <button className="iconbtn" title={t('ed.dupStep')} onClick={duplicateSel}><Copy size={15} /></button>
                <button className="iconbtn" title={t('ed.deleteStep')} onClick={removeSel}><Trash2 size={15} /></button>
                <button className="iconbtn" onClick={() => setSelId(null)}><X size={16} /></button>
              </div>
              <div className="tabs">
                <button className={tab === 'config' ? 'on' : ''} onClick={() => setTab('config')}>{t('ed.tab.config')}</button>
                {!['wait', 'setVar', 'log', 'assert'].includes(sel.type) && <button className={tab === 'assert' ? 'on' : ''} onClick={() => setTab('assert')}>{t('ed.tab.assert')} <span className="badge">{(sel.data.config?.assertions || []).length}</span></button>}
                {['http', 'db', 'ui'].includes(sel.type) && <button className={tab === 'extract' ? 'on' : ''} onClick={() => setTab('extract')}>{t('ed.tab.extract')} <span className="badge">{(sel.data.config?.extract || []).length}</span></button>}
                <button className={tab === 'result' ? 'on' : ''} onClick={() => setTab('result')}>{t('ed.tab.result')} {runResults[sel.id]?.status && <span className={`pill ${runResults[sel.id].status}`} style={{ height: 16, padding: '0 6px' }}>{runResults[sel.id].status === 'passed' ? '✓' : '!'}</span>}</button>
              </div>
              <div className="insp-b">
                {tab === 'config' && (
                  <>
                    <ConfigForm type={sel.type} config={sel.data.config || {}} set={(p) => updateConfig(sel.id, p)} env={env} />
                    <div className="grid2">
                      <div className="field"><label>{t('ed.onFail')}</label>
                        <select className="select" value={sel.data.onFail || 'stop'} onChange={(e) => updateNode(sel.id, { onFail: e.target.value })}>
                          <option value="stop">{t('ed.onFail.stop')}</option><option value="continue">{t('ed.onFail.continue')}</option></select></div>
                      <label className="row small" style={{ marginTop: 22 }}><input type="checkbox" checked={!!sel.data.disabled} onChange={(e) => updateNode(sel.id, { disabled: e.target.checked })} />{t('ed.disabled')}</label>
                    </div>
                    <button className="btn sm" onClick={() => startRun([sel.id])} disabled={running}><PlayCircle size={14} />{t('ed.runOnly')}</button>
                  </>
                )}
                {tab === 'assert' && <AssertionEditor type={sel.type} rows={sel.data.config?.assertions || []} onChange={(v) => updateConfig(sel.id, { assertions: v })} />}
                {tab === 'extract' && <ExtractEditor type={sel.type} rows={sel.data.config?.extract || []} onChange={(v) => updateConfig(sel.id, { extract: v })} />}
                {tab === 'result' && (run ? <StepDetail node={sel} result={runResults[sel.id]} runId={run.id} /> : <div className="small muted">{t('run.idle')}</div>)}
                {tab !== 'result' && (
                  <div className="col" style={{ gap: 6, marginTop: 6 }}>
                    <div className="sec-label">{t('ed.vars')}</div>
                    <div className="vars-hint">{varHints.map((v) => <code key={v} title={t('common.copy')} onClick={() => { navigator.clipboard.writeText(v); toast(`${t('common.copied')} ${v}`) }}>{v}</code>)}</div>
                  </div>
                )}
              </div>
            </>
          )}
        </div>
      </div>
      {recordOpen && <RecordUi onClose={() => setRecordOpen(false)} env={env} onDone={(ns) => { applyRecording(ns); setRecordOpen(false) }} />}
    </div>
  )
}

function FlowSettings({ flow, setFlow, t, nodes }) {
  const s = flow.settings || {}
  const setS = (p) => setFlow({ ...flow, settings: { ...s, ...p } })
  const hasNonDb = nodes.some((n) => ['ui', 'http'].includes(n.type))
  return (
    <>
      <div className="insp-h"><Settings2 size={18} /><b>{t('ed.settings')}</b></div>
      <div className="insp-b">
        <div className="field"><label>{t('ed.desc')}</label><textarea className="textarea" rows={3} value={flow.description || ''} onChange={(e) => setFlow({ ...flow, description: e.target.value })} /></div>
        <div className="field"><label>Tags</label><input className="input" value={(flow.tags || []).join(', ')} onChange={(e) => setFlow({ ...flow, tags: e.target.value.split(',').map((x) => x.trim()).filter(Boolean) })} /></div>
        <label className="row"><input type="checkbox" checked={s.stopOnFail !== false} onChange={(e) => setS({ stopOnFail: e.target.checked })} />{t('ed.stopOnFail')}</label>
        <div className="field"><label>{t('ed.dbMode')}</label>
          <select className="select" value={s.dbMode || 'commit'} onChange={(e) => setS({ dbMode: e.target.value })}>
            <option value="commit">{t('ed.dbMode.commit')}</option><option value="rollback">{t('ed.dbMode.rollback')}</option></select>
          {s.dbMode === 'rollback' && hasNonDb && <div className="notes small">{t('ed.dbRollbackWarn')}</div>}
        </div>
        <div className="grid2">
          <div className="field"><label>{t('ed.screens')}</label>
            <select className="select" value={s.screenshots || 'every'} onChange={(e) => setS({ screenshots: e.target.value })}>
              {['every', 'failure', 'never'].map((x) => <option key={x} value={x}>{t(`ed.screens.${x}`)}</option>)}</select></div>
          <div className="field"><label>{t('ed.uiTimeout')}</label><input className="input" type="number" value={s.uiTimeoutMs || 10000} onChange={(e) => setS({ uiTimeoutMs: +e.target.value })} /></div>
        </div>
        <label className="row"><input type="checkbox" checked={s.video !== false} onChange={(e) => setS({ video: e.target.checked })} />{t('ed.video')}</label>
        <div className="sec-label">{t('ed.flowVars')}</div>
        <KVEditor rows={flow.variables || []} toggle={false} onChange={(v) => setFlow({ ...flow, variables: v })} keyPh="name" />
        <div className="empty" style={{ padding: '24px 6px' }}><div className="big" style={{ fontSize: 14 }}>{t('ed.noSelection')}</div><div className="small">{t('ed.noSelectionD')}</div></div>
      </div>
    </>
  )
}

function RecordUi({ onClose, onDone, env }) {
  const { t } = useT()
  const toast = useToast()
  const base = env?.variables?.find((v) => v.key === 'uiUrl')?.value || env?.variables?.find((v) => v.key === 'baseUrl')?.value || 'https://'
  const [url, setUrl] = useState(base)
  const [rec, setRec] = useState(null)
  const [result, setResult] = useState(null)

  useEffect(() => {
    if (!rec) return
    const id = setInterval(async () => {
      const s = await get(`/api/record/${rec}`)
      if (s.status === 'done') { clearInterval(id); setRec(null); setResult(s); if (s.error) toast(s.error, 'error') }
    }, 1000)
    return () => clearInterval(id)
  }, [rec])

  async function start() {
    const r = await post('/api/record/start', { mode: 'ui', url })
    setRec(r.id)
    setResult(null)
  }
  const base0 = (env?.variables?.find((v) => v.key === 'uiUrl')?.value || env?.variables?.find((v) => v.key === 'baseUrl')?.value || '').replace(/\/$/, '')
  const relNodes = (result?.nodes || []).map((n) => (n.data.config.action === 'open' && base0 && n.data.config.url?.startsWith(base0)
    ? { ...n, data: { ...n.data, config: { ...n.data.config, url: n.data.config.url.slice(base0.length) || '/' } } } : n))

  return (
    <Modal title={t('ed.recordUi')} icon={<Video size={18} />} onClose={onClose}
      footer={result?.nodes?.length ? <><button className="btn" onClick={onClose}>{t('common.cancel')}</button><button className="btn primary" onClick={() => onDone(relNodes)}>{t('ai.applyDraft')}</button></> : null}>
      <div className="col" style={{ gap: 12 }}>
        <div className="small muted">{t('ed.recordUiD')}</div>
        <div className="field"><label>{t('ed.recordUrl')}</label><input className="input code" value={url} onChange={(e) => setUrl(e.target.value)} disabled={!!rec} /></div>
        {!rec && <button className="btn primary" onClick={start} style={{ alignSelf: 'flex-start' }}><Video size={15} />{t('ed.startRecord')}</button>}
        {rec && <div className="banner"><span className="live-dot" />{t('ed.recording')}<div className="grow" /><button className="btn sm" onClick={() => post(`/api/record/${rec}/stop`)}>{t('common.stop')}</button></div>}
        {result?.nodes && (
          <>
            <div className="sec-label">{t('ed.recorded', { n: result.nodes.length })}</div>
            {relNodes.map((n, i) => <div key={i} className="draft-step"><TypeIcon type="ui" size={28} /><div className="grow" style={{ minWidth: 0 }}><div className="ellipsis">{n.data.label}</div></div></div>)}
            {result.skipped?.length > 0 && <details><summary className="small muted">{t('ed.skippedLines', { n: result.skipped.length })}</summary><pre className="json">{result.skipped.join('\n')}</pre></details>}
          </>
        )}
      </div>
    </Modal>
  )
}
