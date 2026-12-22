import { useEffect, useRef, useState } from 'react'
import { Upload, Radio, Search, Trash2, X, Info } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { get, post, put, del, useToast, useDataChanged } from '../lib.jsx'
import { Modal, JsonView, KVEditor } from '../components/common.jsx'

export default function LibraryPage() {
  const { t } = useT()
  const toast = useToast()
  const [items, setItems] = useState(null)
  const [q, setQ] = useState('')
  const [host, setHost] = useState('all')
  const [sel, setSel] = useState(null)
  const [checked, setChecked] = useState(new Set())
  const [capture, setCapture] = useState(false)
  const [hostFilter, setHostFilter] = useState('')
  const fileRef = useRef()

  const load = () => get('/api/library').then(setItems)
  useEffect(() => { load() }, [])
  useDataChanged(['library'], load)

  const hosts = [...new Set((items || []).map((x) => x.host))]
  const shown = (items || []).filter((x) => (host === 'all' || x.host === host) && (!q || `${x.method} ${x.path} ${x.name}`.toLowerCase().includes(q.toLowerCase())))
  const groups = {}
  for (const x of shown) (groups[`${x.host} · ${x.group || '/'}`] ||= []).push(x)

  async function importHar(e) {
    const f = e.target.files[0]
    e.target.value = ''
    if (!f) return
    const fd = new FormData()
    fd.append('file', f)
    fd.append('hostFilter', hostFilter)
    try {
      const r = await post('/api/library/import-har', fd)
      toast(t('lib.imported', r))
      load()
    } catch (err) { toast(err.message, 'error') }
  }
  async function removeChecked() {
    await post('/api/library/delete-many', { ids: [...checked] })
    setChecked(new Set())
    load()
  }
  const toggle = (id) => setChecked((s) => { const n = new Set(s); n.has(id) ? n.delete(id) : n.add(id); return n })

  return (
    <>
      <div className="topbar">
        <div><h1>{t('lib.title')}</h1><div className="sub">{t('lib.sub')}</div></div>
        <div className="grow" />
        <div className="searchbox" style={{ width: 240 }}><Search size={15} /><input className="input" placeholder={t('common.search')} value={q} onChange={(e) => setQ(e.target.value)} /></div>
        <input type="file" hidden ref={fileRef} accept=".har,.json" onChange={importHar} />
        <button className="btn" onClick={() => fileRef.current.click()}><Upload size={15} />{t('lib.importHar')}</button>
        <button className="btn primary" onClick={() => setCapture(true)}><Radio size={15} />{t('lib.capture')}</button>
      </div>
      <div className="page">
        <div className="filters">
          <button className={`chip ${host === 'all' ? 'on' : ''}`} onClick={() => setHost('all')}>{t('common.all')}<span className="n">{(items || []).length}</span></button>
          {hosts.map((h) => <button key={h} className={`chip ${host === h ? 'on' : ''}`} onClick={() => setHost(h)}>{h}<span className="n">{items.filter((x) => x.host === h).length}</span></button>)}
          <div className="grow" />
          {checked.size > 0 && <><span className="small muted">{t('lib.selected', { n: checked.size })}</span><button className="btn sm danger" onClick={removeChecked}><Trash2 size={13} />{t('lib.deleteSel')}</button></>}
        </div>
        {items && items.length === 0 && (
          <div className="card empty"><div className="big">{t('lib.empty')}</div><div>{t('lib.emptyD')}</div>
            <div className="row" style={{ justifyContent: 'center', marginTop: 16 }}>
              <button className="btn" onClick={() => fileRef.current.click()}><Upload size={15} />{t('lib.importHar')}</button>
              <button className="btn primary" onClick={() => setCapture(true)}><Radio size={15} />{t('lib.capture')}</button></div></div>
        )}
        <div className="col" style={{ gap: 16 }}>
          {Object.entries(groups).map(([g, list]) => (
            <div key={g} className="card" style={{ overflow: 'hidden' }}>
              <div className="row" style={{ padding: '12px 16px 4px' }}><b>{g}</b><span className="pill">{list.length}</span></div>
              <table className="tbl">
                <tbody>{list.map((x) => (
                  <tr key={x.id} className="click" onClick={() => setSel(x)}>
                    <td style={{ width: 30 }} onClick={(e) => { e.stopPropagation(); toggle(x.id) }}><input type="checkbox" readOnly checked={checked.has(x.id)} /></td>
                    <td style={{ width: 80 }}><span className={`method ${x.method}`}>{x.method}</span></td>
                    <td><span className="mono">{x.path}</span>{x.name && <span className="small muted"> · {x.name}</span>}</td>
                    <td style={{ width: 90 }}>{x.status && <span className={`pill ${x.status < 400 ? 'passed' : 'failed'}`}>{x.status}</span>}</td>
                    <td style={{ width: 110 }} className="small muted">{x.contentType}</td>
                    <td style={{ width: 70 }} className="small muted">×{x.count || 1}</td>
                  </tr>))}</tbody>
              </table>
            </div>
          ))}
        </div>
        <div className="small muted row" style={{ marginTop: 14 }}><Info size={14} />{t('lib.howHar')}</div>
      </div>
      {sel && <Detail item={sel} onClose={() => setSel(null)} onSaved={() => { load(); setSel(null) }} onDelete={async () => { await del(`/api/library/${sel.id}`); setSel(null); load() }} />}
      {capture && <Capture onClose={() => setCapture(false)} hostFilter={hostFilter} setHostFilter={setHostFilter} onDone={(r) => { toast(t('lib.imported', r)); load(); setCapture(false) }} />}
    </>
  )
}

function Detail({ item, onClose, onSaved, onDelete }) {
  const { t } = useT()
  const [x, setX] = useState(item)
  return (
    <Modal wide title={<span className="row"><span className={`method ${x.method}`}>{x.method}</span><span className="mono">{x.path}</span></span>} onClose={onClose}
      footer={<><button className="btn danger" onClick={onDelete}><Trash2 size={14} />{t('common.delete')}</button><div className="grow" />
        <button className="btn" onClick={onClose}>{t('common.cancel')}</button><button className="btn primary" onClick={async () => { await put(`/api/library/${x.id}`, x); onSaved() }}>{t('common.save')}</button></>}>
      <div className="col" style={{ gap: 12 }}>
        <div className="grid2">
          <div className="field"><label>{t('common.name')}</label><input className="input" value={x.name || ''} onChange={(e) => setX({ ...x, name: e.target.value })} /></div>
          <div className="field"><label>{t('lib.group')}</label><input className="input" value={x.group || ''} onChange={(e) => setX({ ...x, group: e.target.value })} /></div>
        </div>
        <div className="small muted mono" style={{ wordBreak: 'break-all' }}>{x.sampleUrl}</div>
        <div className="sec-label">{t('http.headers')}</div>
        <KVEditor rows={x.headers || []} onChange={(v) => setX({ ...x, headers: v })} />
        {x.bodyType !== 'none' && <><div className="sec-label">{t('http.body')} · {x.bodyType}</div>
          {x.bodyType === 'form' ? <KVEditor rows={x.form || []} onChange={(v) => setX({ ...x, form: v })} /> : <textarea className="textarea code" rows={6} value={x.body || ''} onChange={(e) => setX({ ...x, body: e.target.value })} />}</>}
        <div className="sec-label">{t('lib.sample')} {x.status && <span className="pill">{x.status}</span>}</div>
        <JsonView value={x.responseSample} />
      </div>
    </Modal>
  )
}

function Capture({ onClose, onDone, hostFilter, setHostFilter }) {
  const { t } = useT()
  const toast = useToast()
  const [url, setUrl] = useState('http://')
  const [rec, setRec] = useState(null)
  useEffect(() => {
    get('/api/environments').then((e) => { const b = e[0]?.variables?.find((v) => v.key === 'uiUrl' || v.key === 'baseUrl')?.value; if (b) setUrl(b) })
  }, [])
  useEffect(() => {
    if (!rec) return
    const id = setInterval(async () => {
      const s = await get(`/api/record/${rec}`)
      if (s.status === 'done') { clearInterval(id); setRec(null); s.error ? toast(s.error, 'error') : onDone(s) }
    }, 1000)
    return () => clearInterval(id)
  }, [rec])
  return (
    <Modal title={t('lib.capture')} icon={<Radio size={18} />} onClose={onClose}>
      <div className="col" style={{ gap: 12 }}>
        <div className="small muted">{t('lib.captureD')}</div>
        <div className="field"><label>URL</label><input className="input code" value={url} onChange={(e) => setUrl(e.target.value)} disabled={!!rec} /></div>
        <div className="field"><label>{t('lib.hostFilter')}</label><input className="input code" placeholder="localhost:5170, api.example.com" value={hostFilter} onChange={(e) => setHostFilter(e.target.value)} disabled={!!rec} /></div>
        {!rec ? <button className="btn primary" style={{ alignSelf: 'flex-start' }} onClick={async () => setRec((await post('/api/record/start', { mode: 'har', url, hostFilter })).id)}><Radio size={15} />{t('lib.capture')}</button>
          : <div className="banner"><span className="live-dot" />{t('lib.capturing')}<div className="grow" /><button className="btn sm primary" onClick={() => post(`/api/record/${rec}/stop`)}>{t('lib.finish')}</button></div>}
      </div>
    </Modal>
  )
}
