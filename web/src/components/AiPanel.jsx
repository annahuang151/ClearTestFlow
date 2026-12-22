import { useEffect, useState } from 'react'
import { Sparkles, ArrowUp, X, Wand2, KeyRound } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { get, post, navigate, useToast } from '../lib.jsx'
import { TypeIcon } from './common.jsx'

export default function AiPanel({ flow, envId: envIdProp, onApply, onClose, compact }) {
  const { t, lang } = useT()
  const toast = useToast()
  const [prompt, setPrompt] = useState('')
  const [envs, setEnvs] = useState([])
  const [envId, setEnvId] = useState(envIdProp || '')
  const [dbName, setDbName] = useState('')
  const [busy, setBusy] = useState(false)
  const [draft, setDraft] = useState(null)
  const [mode, setMode] = useState('replace')
  const [settings, setSettings] = useState(null)
  const editing = !!flow

  useEffect(() => {
    get('/api/environments').then((e) => { setEnvs(e); if (!envId && e[0]) setEnvId(e[0].id) })
    get('/api/settings').then(setSettings)
  }, [])
  useEffect(() => { if (envIdProp) setEnvId(envIdProp) }, [envIdProp])
  const env = envs.find((e) => e.id === envId)
  const hasKey = settings && (settings.aiApiKeySet || settings.aiKeyFromEnv)

  async function generate(text) {
    const p = (text ?? prompt).trim()
    if (!p) return
    setPrompt(p)
    setBusy(true)
    setDraft(null)
    try {
      const d = await post('/api/ai/generate', { prompt: p, envId, dbName, language: lang, flow: editing ? flow : null })
      setDraft(d)
    } catch (e) { toast(e.message, 'error') }
    setBusy(false)
  }

  async function apply() {
    if (onApply) { onApply(draft, editing ? mode : 'replace'); setDraft(null); setPrompt(''); return }
    const f = await post('/api/flows', { name: draft.name, description: draft.description, nodes: draft.nodes, edges: draft.edges,
      settings: { stopOnFail: true, dbMode: 'commit', screenshots: 'every', video: true }, defaultEnvId: envId, tags: ['ai'] })
    navigate(`/flows/${f.id}`)
  }

  const suggestions = [t('ai.s1'), t('ai.s2'), t('ai.s3')]

  return (
    <div className="col" style={{ gap: 14, height: '100%' }}>
      {onClose && <div className="row"><Sparkles size={17} /><b className="grow">{t('ai.title')}</b><button className="iconbtn" onClick={onClose}><X size={17} /></button></div>}
      {!draft && (
        <div className="ai-card" style={{ paddingTop: compact ? 0 : 6 }}>
          <div className={`orb ${busy ? 'busy' : ''}`} />
          <div className="ai-title">{busy ? t('ai.generating') : <>{t('ai.welcome')}<br /><span>{editing ? t('ai.modify') : t('ai.ask')}</span></>}</div>
          {settings && !hasKey && (
            <button className="btn sm" onClick={() => navigate('/settings')}><KeyRound size={14} />{t('ai.noKey')}</button>
          )}
          {!busy && (
            <div className="suggest">
              <div className="small muted" style={{ margin: '4px 2px' }}>{t('ai.suggest')}</div>
              {suggestions.map((s) => <button key={s} onClick={() => setPrompt(s)}><Wand2 size={14} />{s}</button>)}
            </div>
          )}
        </div>
      )}
      {draft && (
        <div className="col" style={{ gap: 10, flex: 1, minHeight: 0, overflow: 'auto' }}>
          <div className="row"><b className="grow">{draft.name}</b><span className="pill">{draft.steps.length} steps</span></div>
          {draft.description && <div className="small muted">{draft.description}</div>}
          {draft.steps.map((s, i) => (
            <div key={i} className="draft-step">
              <TypeIcon type={s.type} size={28} />
              <div className="grow" style={{ minWidth: 0 }}><div className="ellipsis" style={{ fontWeight: 550 }}>{s.label}</div>
                <div className="small muted mono ellipsis">{s.type === 'http' ? `${s.config.method} ${s.config.url}` : s.type === 'ui' ? `${s.config.action} ${s.config.target || s.config.url || ''}` : s.type === 'db' ? (s.config.sql || '').slice(0, 50) : ''}</div></div>
            </div>
          ))}
          {draft.notes && <div><div className="sec-label" style={{ marginBottom: 6 }}>{t('ai.notes')}</div><div className="notes">{draft.notes}</div></div>}
          {draft.usage && <div className="small muted">{t('ai.tokens', { i: draft.usage.input, o: draft.usage.output })}</div>}
          {editing && (
            <div className="seg"><button className={mode === 'replace' ? 'on' : ''} onClick={() => setMode('replace')}>{t('ai.mode.replace')}</button>
              <button className={mode === 'append' ? 'on' : ''} onClick={() => setMode('append')}>{t('ai.mode.append')}</button></div>
          )}
          <div className="row"><button className="btn primary" onClick={apply}><Sparkles size={15} />{editing ? t('ai.applyDraft') : t('ai.createFlow')}</button>
            <button className="btn" onClick={() => setDraft(null)}>{t('ai.discard')}</button></div>
        </div>
      )}
      {!draft && (
        <div className="col" style={{ gap: 8, marginTop: 'auto' }}>
          <div className="row" style={{ gap: 6 }}>
            <select className="select sm" value={envId} onChange={(e) => { setEnvId(e.target.value); setDbName('') }} title={t('ai.useEnv')}>
              <option value="">{t('ed.noEnv')}</option>
              {envs.map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
            </select>
            <select className="select sm" value={dbName} onChange={(e) => setDbName(e.target.value)} title={t('ai.useDb')}>
              <option value="">{t('ai.useDb')}: {t('common.none')}</option>
              {(env?.databases || []).map((d) => <option key={d.name} value={d.name}>{t('ai.useDb')}: {d.name}</option>)}
            </select>
          </div>
          <div className="ask">
            <textarea placeholder={t('ai.placeholder')} value={prompt} disabled={busy} onChange={(e) => setPrompt(e.target.value)}
              onKeyDown={(e) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) generate() }} rows={3} />
            <div className="row"><span className="small muted grow">Ctrl + Enter</span>
              <button className="btn primary sm" disabled={busy || !prompt.trim()} onClick={() => generate()}><ArrowUp size={14} />{t('ai.generate')}</button></div>
          </div>
          {!compact && <div className="small muted" style={{ textAlign: 'center' }}>{t('ai.mcp')}</div>}
        </div>
      )}
    </div>
  )
}
