import { useEffect, useState } from 'react'
import { KeyRound, Sparkles, Plug, FolderOpen, Copy } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { get, put, useToast } from '../lib.jsx'

export default function Settings({ lang, setLang, theme, setTheme }) {
  const { t } = useT()
  const toast = useToast()
  const [s, setS] = useState(null)
  const [key, setKey] = useState('')

  useEffect(() => { get('/api/settings').then(setS) }, [])
  async function save(patch) { setS(await put('/api/settings', patch)); toast(t('common.saved')) }
  const mcp = s?.mcpCommand || ''

  return (
    <>
      <div className="topbar"><div><h1>{t('set.title')}</h1><div className="sub">{t('set.sub')}</div></div></div>
      <div className="page col" style={{ gap: 16, maxWidth: 820 }}>
        <div className="card pad col" style={{ gap: 14 }}>
          <div className="row"><b className="grow">{t('set.language')}</b>
            <div className="seg"><button className={lang === 'zh-TW' ? 'on' : ''} onClick={() => setLang('zh-TW')}>繁體中文</button><button className={lang === 'en' ? 'on' : ''} onClick={() => setLang('en')}>English</button></div></div>
          <div className="row"><b className="grow">{t('set.theme')}</b>
            <div className="seg"><button className={theme === 'light' ? 'on' : ''} onClick={() => setTheme('light')}>{t('set.light')}</button><button className={theme === 'dark' ? 'on' : ''} onClick={() => setTheme('dark')}>{t('set.dark')}</button></div></div>
        </div>

        <div className="card pad col" style={{ gap: 12 }}>
          <div className="row"><div className="orb sm" /><div><h3>{t('set.ai')}</h3><div className="small muted">{t('set.aiD')}</div></div></div>
          {s && (
            <>
              <div className="field"><label>{t('set.key')}</label>
                <div className="row">
                  <input className="input code" type="password" autoComplete="off" placeholder={s.aiApiKeySet ? '••••••••••••' : 'sk-ant-…'} value={key} onChange={(e) => setKey(e.target.value)} />
                  <button className="btn primary" disabled={!key} onClick={() => { save({ aiApiKey: key }); setKey('') }}><KeyRound size={14} />{t('common.save')}</button>
                  {s.aiApiKeySet && <button className="btn danger" onClick={() => save({ clearAiKey: true })}>{t('set.clearKey')}</button>}
                </div>
                <div className="hint">{s.aiApiKeySet ? <span className="pill passed">{t('set.keySet')}</span> : s.aiKeyFromEnv ? <span className="pill passed">{t('set.keyEnv')}</span> : <span className="pill warn">{t('set.keyNone')}</span>}</div>
              </div>
              <div className="grid2">
                <div className="field"><label>{t('set.model')}</label>
                  <select className="select" value={s.aiModel} onChange={(e) => save({ aiModel: e.target.value })}>
                    {['claude-opus-5-5', 'claude-sonnet-5-5', 'claude-haiku-5-5'].map((m) => <option key={m}>{m}</option>)}</select></div>
                <div className="field"><label>{t('set.effort')}</label>
                  <select className="select" value={s.aiEffort} onChange={(e) => save({ aiEffort: e.target.value })}>
                    {['low', 'medium', 'high'].map((m) => <option key={m}>{m}</option>)}</select></div>
              </div>
            </>
          )}
        </div>

        <div className="card pad col" style={{ gap: 10 }}>
          <div className="row"><Plug size={18} /><h3>{t('set.mcp')}</h3></div>
          <div className="small muted">{t('set.mcpD')}</div>
          <div className="row"><pre className="json grow" style={{ margin: 0 }}>{mcp}</pre>
            <button className="btn icon" onClick={() => { navigator.clipboard.writeText(mcp); toast(t('common.copied')) }}><Copy size={15} /></button></div>
        </div>

        <div className="card pad col" style={{ gap: 6 }}>
          <div className="row"><FolderOpen size={18} /><h3>{t('set.data')}</h3></div>
          <div className="small muted">{t('set.dataD')}</div>
          <code>cleartestflow/data/</code>
        </div>
      </div>
    </>
  )
}
