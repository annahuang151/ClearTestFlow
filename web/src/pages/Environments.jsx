import { useEffect, useState } from 'react'
import { Plus, Trash2, Database, PlugZap, Save, Lock } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { get, post, put, del, useToast, useDataChanged } from '../lib.jsx'
import { KVEditor } from '../components/common.jsx'

const COLORS = ['#8BD46B', '#5d79ff', '#9a72f0', '#e2a23a', '#e3685a', '#4db3c2', '#1f1f1d']

export default function Environments() {
  const { t } = useT()
  const toast = useToast()
  const [envs, setEnvs] = useState(null)
  const [selId, setSelId] = useState(null)
  const [draft, setDraft] = useState(null)
  const [tests, setTests] = useState({})

  const load = async (keep) => {
    const e = await get('/api/environments')
    setEnvs(e)
    const id = keep || selId || e[0]?.id
    setSelId(id)
    const cur = e.find((x) => x.id === id)
    setDraft(cur ? toDraft(cur) : null)
  }
  useEffect(() => { load() }, [])
  useDataChanged(['environments'], () => get('/api/environments').then(setEnvs))
  const toDraft = (e) => ({ ...e, secrets: (e.secretNames || []).map((n) => ({ key: n, value: null })) })

  function pick(e) { setSelId(e.id); setDraft(toDraft(e)); setTests({}) }
  async function create() {
    const e = await post('/api/environments', { name: t('env.new'), color: COLORS[(envs?.length || 0) % COLORS.length], variables: [{ key: 'baseUrl', value: 'http://localhost:8080' }], databases: [], secrets: [] })
    await load(e.id)
  }
  async function save() {
    const body = { ...draft, secrets: draft.secrets.filter((s) => s.key).map((s) => ({ name: s.key, value: s.value })) }
    await put(`/api/environments/${draft.id}`, body)
    toast(t('common.saved'))
    load(draft.id)
  }
  async function remove() {
    if (!confirm(t('common.confirmDelete', { name: draft.name }))) return
    await del(`/api/environments/${draft.id}`)
    setSelId(null)
    load(null)
  }
  async function testDb(i) {
    setTests((x) => ({ ...x, [i]: { busy: true } }))
    const r = await post(`/api/environments/${draft.id}/test-db`, { database: draft.databases[i] })
    setTests((x) => ({ ...x, [i]: r }))
  }
  const setDb = (i, p) => setDraft({ ...draft, databases: draft.databases.map((d, j) => (j === i ? { ...d, ...p } : d)) })

  return (
    <>
      <div className="topbar">
        <div><h1>{t('env.title')}</h1><div className="sub">{t('env.sub')}</div></div>
        <div className="grow" />
        <button className="btn primary" onClick={create}><Plus size={16} />{t('env.new')}</button>
      </div>
      <div className="page">
        {envs && envs.length === 0 && <div className="card empty"><div className="big">{t('env.empty')}</div></div>}
        {envs && envs.length > 0 && (
          <div className="split">
            <div className="col" style={{ gap: 4 }}>
              {envs.map((e) => (
                <div key={e.id} className={`list-item ${selId === e.id ? 'on' : ''}`} onClick={() => pick(e)}>
                  <span className="env-dot" style={{ background: e.color || '#999' }} />
                  <div className="grow"><div style={{ fontWeight: 560 }}>{e.name}</div>
                    <div className="small muted ellipsis">{e.variables?.find((v) => v.key === 'baseUrl')?.value || ''}</div></div>
                  {e.databases?.length > 0 && <span className="pill"><Database size={11} />{e.databases.length}</span>}
                </div>
              ))}
            </div>
            {draft && (
              <div className="card pad col" style={{ gap: 16 }}>
                <div className="row">
                  <input className="input" style={{ fontSize: 16, fontWeight: 620, maxWidth: 360 }} value={draft.name} onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
                  <div className="row" style={{ gap: 5 }}>{COLORS.map((c) => <span key={c} className="env-dot" onClick={() => setDraft({ ...draft, color: c })} style={{ background: c, width: 18, height: 18, cursor: 'pointer', outline: draft.color === c ? '2px solid var(--text)' : 'none', outlineOffset: 2 }} />)}</div>
                  <div className="grow" />
                  <button className="btn danger" onClick={remove}><Trash2 size={14} />{t('common.delete')}</button>
                  <button className="btn primary" onClick={save}><Save size={15} />{t('common.save')}</button>
                </div>

                <section className="col" style={{ gap: 8 }}>
                  <div className="sec-label">{t('env.vars')}</div>
                  <div className="small muted">{t('env.varsD')}</div>
                  <KVEditor rows={draft.variables || []} toggle={false} onChange={(v) => setDraft({ ...draft, variables: v })} keyPh="baseUrl" valPh="http://localhost:8080" />
                </section>

                <section className="col" style={{ gap: 8 }}>
                  <div className="sec-label"><Lock size={13} />{t('env.secrets')}</div>
                  <div className="small muted">{t('env.secretsD')}</div>
                  <div className="kv">
                    {draft.secrets.map((s, i) => (
                      <div key={i} className="kv-row three">
                        <input className="input code" placeholder="password" value={s.key} onChange={(e) => setDraft({ ...draft, secrets: draft.secrets.map((x, j) => (j === i ? { ...x, key: e.target.value } : x)) })} />
                        <input className="input code" type="password" autoComplete="new-password" placeholder={s.value === null ? t('env.secretKeep') : ''} value={s.value ?? ''}
                          onChange={(e) => setDraft({ ...draft, secrets: draft.secrets.map((x, j) => (j === i ? { ...x, value: e.target.value } : x)) })} />
                        <button className="iconbtn" onClick={() => setDraft({ ...draft, secrets: draft.secrets.filter((_, j) => j !== i) })}><Trash2 size={14} /></button>
                      </div>
                    ))}
                    <button className="addline" onClick={() => setDraft({ ...draft, secrets: [...draft.secrets, { key: '', value: '' }] })}><Plus size={12} style={{ verticalAlign: -2 }} /> {t('common.add')}</button>
                  </div>
                </section>

                <section className="col" style={{ gap: 8 }}>
                  <div className="sec-label"><Database size={13} />{t('env.dbs')}</div>
                  {(draft.databases || []).map((d, i) => (
                    <div key={i} className="db-card">
                      <div className="grid2">
                        <div className="field"><label>{t('common.name')}</label><input className="input code" value={d.name || ''} onChange={(e) => setDb(i, { name: e.target.value })} /></div>
                        <div className="field"><label>{t('env.driver')}</label>
                          <select className="select" value={d.driver || 'sqlite'} onChange={(e) => setDb(i, { driver: e.target.value })}>
                            <option value="mssql">SQL Server</option><option value="postgres">PostgreSQL</option><option value="sqlite">SQLite</option></select></div>
                      </div>
                      {d.driver === 'sqlite' ? (
                        <div className="field"><label>{t('env.path')}</label><input className="input code" value={d.path || ''} onChange={(e) => setDb(i, { path: e.target.value })} placeholder="C:\\data\\app.db" title={t('env.pathHint')} /></div>
                      ) : (
                        <>
                          <div className="grid2">
                            <div className="field"><label>{t('env.server')}</label><input className="input code" value={d.server || ''} placeholder={d.driver === 'mssql' ? 'localhost\\SQLEXPRESS' : 'localhost'} onChange={(e) => setDb(i, { server: e.target.value })} /></div>
                            <div className="field"><label>{t('env.database')}</label><input className="input code" value={d.database || ''} onChange={(e) => setDb(i, { database: e.target.value })} /></div>
                          </div>
                          <div className="grid2">
                            {d.driver === 'mssql' ? (
                              <div className="field"><label>{t('env.auth')}</label>
                                <select className="select" value={d.auth || 'windows'} onChange={(e) => setDb(i, { auth: e.target.value })}>
                                  <option value="windows">{t('env.auth.windows')}</option><option value="sql">{t('env.auth.sql')}</option></select></div>
                            ) : <div className="field"><label>{t('env.port')}</label><input className="input" value={d.port || ''} placeholder="5432" onChange={(e) => setDb(i, { port: e.target.value })} /></div>}
                            {(d.driver !== 'mssql' || d.auth === 'sql') && <div className="field"><label>{t('env.user')}</label><input className="input code" value={d.user || ''} onChange={(e) => setDb(i, { user: e.target.value })} /></div>}
                          </div>
                          {(d.driver !== 'mssql' || d.auth === 'sql') && (
                            <div className="field"><label>{t('env.pwSecret')}</label>
                              <select className="select" value={d.passwordSecret || ''} onChange={(e) => setDb(i, { passwordSecret: e.target.value })}>
                                <option value="">—</option>{draft.secrets.filter((s) => s.key).map((s) => <option key={s.key} value={s.key}>{s.key}</option>)}</select></div>
                          )}
                          <details><summary className="small muted" style={{ cursor: 'pointer' }}>{t('env.connStr')} / {t('env.options')}</summary>
                            <div className="col" style={{ gap: 8, marginTop: 8 }}>
                              <input className="input code" value={d.connectionString || ''} placeholder={t('env.connStr')} onChange={(e) => setDb(i, { connectionString: e.target.value })} />
                              {d.driver === 'mssql' && <input className="input code" value={d.options || ''} placeholder="Encrypt=no" onChange={(e) => setDb(i, { options: e.target.value })} />}
                            </div></details>
                        </>
                      )}
                      <div className="row">
                        <button className="btn sm" onClick={() => testDb(i)} disabled={tests[i]?.busy}><PlugZap size={13} />{t('common.test')}</button>
                        {tests[i] && !tests[i].busy && (tests[i].ok ? <span className="pill passed">{t('env.testOk', { ms: tests[i].ms })}</span> : <span className="small" style={{ color: 'var(--red)' }}>{tests[i].error}</span>)}
                        <div className="grow" />
                        <button className="iconbtn" onClick={() => setDraft({ ...draft, databases: draft.databases.filter((_, j) => j !== i) })}><Trash2 size={14} /></button>
                      </div>
                    </div>
                  ))}
                  <button className="addline" onClick={() => setDraft({ ...draft, databases: [...(draft.databases || []), { name: `db${(draft.databases || []).length + 1}`, driver: 'mssql', server: 'localhost', auth: 'windows' }] })}><Plus size={12} style={{ verticalAlign: -2 }} /> {t('env.addDb')}</button>
                </section>
              </div>
            )}
          </div>
        )}
      </div>
    </>
  )
}
