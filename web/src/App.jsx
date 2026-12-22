import { useCallback, useEffect, useMemo, useState } from 'react'
import { LayoutDashboard, Workflow, Route as RouteIcon, History, Library, Server, Settings as SettingsIcon, PanelLeft, Moon, Sun, Languages, CircleAlert } from 'lucide-react'
import { I18n, makeT } from './i18n.jsx'
import { Toasts, get, put } from './lib.jsx'
import Dashboard from './pages/Dashboard.jsx'
import Flows from './pages/Flows.jsx'
import Editor from './pages/Editor.jsx'
import Runs from './pages/Runs.jsx'
import RunDetail from './pages/RunDetail.jsx'
import LibraryPage from './pages/Library.jsx'
import Environments from './pages/Environments.jsx'
import Settings from './pages/Settings.jsx'
import Maps from './pages/Maps.jsx'
import MapView from './pages/MapView.jsx'

function useHash() {
  const [hash, setHash] = useState(window.location.hash.slice(1) || '/')
  useEffect(() => {
    const on = () => setHash(window.location.hash.slice(1) || '/')
    window.addEventListener('hashchange', on)
    return () => window.removeEventListener('hashchange', on)
  }, [])
  return hash
}

export default function App() {
  const [lang, setLang] = useState(localStorage.getItem('tf.lang') || 'zh-TW')
  const [theme, setTheme] = useState(localStorage.getItem('tf.theme') || 'light')
  const [collapsed, setCollapsed] = useState(localStorage.getItem('tf.side') === '1')
  const [toasts, setToasts] = useState([])
  const [counts, setCounts] = useState({})
  const hash = useHash()
  const t = useMemo(() => makeT(lang), [lang])

  useEffect(() => { document.documentElement.dataset.theme = theme; localStorage.setItem('tf.theme', theme) }, [theme])
  useEffect(() => {
    localStorage.setItem('tf.lang', lang)
    document.documentElement.lang = lang === 'en' ? 'en' : 'zh-Hant'
  }, [lang])
  useEffect(() => { localStorage.setItem('tf.side', collapsed ? '1' : '0') }, [collapsed])
  useEffect(() => {
    const load = () => get('/api/stats').then(setCounts).catch(() => {})
    load()
    const id = setInterval(load, 15000)
    return () => clearInterval(id)
  }, [hash])

  const toast = useCallback((msg, kind = 'info') => {
    const id = Math.random()
    setToasts((x) => [...x, { id, msg, kind }])
    setTimeout(() => setToasts((x) => x.filter((y) => y.id !== id)), kind === 'error' ? 6000 : 2800)
  }, [])

  const changeLang = (l) => { setLang(l); put('/api/settings', { language: l }).catch(() => {}) }
  const parts = hash.split('?')[0].split('/').filter(Boolean)
  const route = parts[0] || 'dashboard'

  let page
  if (route === 'flows' && parts[1]) page = <Editor key={parts[1]} flowId={parts[1]} />
  else if (route === 'flows') page = <Flows />
  else if (route === 'maps' && parts[1]) page = <MapView key={parts[1]} mapId={parts[1]} />
  else if (route === 'maps') page = <Maps />
  else if (route === 'runs' && parts[1]) page = <RunDetail key={parts[1]} runId={parts[1]} />
  else if (route === 'runs') page = <Runs />
  else if (route === 'library') page = <LibraryPage />
  else if (route === 'environments') page = <Environments />
  else if (route === 'settings') page = <Settings lang={lang} setLang={changeLang} theme={theme} setTheme={setTheme} />
  else page = <Dashboard />

  const nav = [
    ['nav.workspace'],
    ['dashboard', LayoutDashboard, 'nav.dashboard'],
    ['maps', RouteIcon, 'nav.maps', counts.maps ? { n: counts.maps } : null],
    ['flows', Workflow, 'nav.flows', counts.failingFlows ? { n: counts.failingFlows, warn: true } : counts.flows ? { n: counts.flows } : null],
    ['runs', History, 'nav.runs', counts.running ? { n: counts.running } : null],
    ['nav.assets'],
    ['library', Library, 'nav.library', counts.library ? { n: counts.library } : null],
    ['environments', Server, 'nav.envs', counts.environments ? { n: counts.environments } : null],
  ]

  return (
    <I18n.Provider value={{ lang, t }}>
      <Toasts.Provider value={toast}>
        <div className="shell">
          <div className="frame">
            <aside className={`sidebar ${collapsed ? 'collapsed' : ''}`}>
              <div className="brand">
                <div className="brand-logo">
                  <svg width="20" height="20" viewBox="50 50 164 164" fill="none" aria-hidden="true"><path d="M84 84V132A40 40 0 0 0 124 172H172" style={{ stroke: 'var(--ink-text)' }} strokeWidth="18" /><circle cx="84" cy="84" r="26" fill="currentColor" /><circle cx="172" cy="172" r="34" fill="currentColor" /><path d="M156 173l11 11 22-24" stroke="#1f1f1d" strokeWidth="11" strokeLinecap="round" strokeLinejoin="round" /></svg>
                </div>
                {!collapsed && <span className="lbl">ClearTestFlow</span>}
                {!collapsed && <button className="iconbtn" style={{ marginLeft: 'auto' }} title={t('nav.collapse')} onClick={() => setCollapsed(true)}><PanelLeft size={17} /></button>}
              </div>
              {collapsed && <button className="nav-item" title="Expand" onClick={() => setCollapsed(false)}><PanelLeft size={18} /></button>}
              {nav.map((n) => n.length === 1
                ? (!collapsed && <div key={n[0]} className="nav-section">{t(n[0])}</div>)
                : (() => {
                  const [r, Icon, label, badge] = n
                  const active = route === r || (r === 'dashboard' && route === '')
                  return (
                    <button key={r} className={`nav-item ${active ? 'active' : ''}`} title={t(label)} onClick={() => { window.location.hash = '/' + r }}>
                      <Icon size={18} />
                      {!collapsed && <span className="lbl">{t(label)}</span>}
                      {!collapsed && badge && <span className="count" style={badge.warn ? { background: 'var(--red-soft)', color: 'var(--red)' } : null}>{badge.warn && <CircleAlert size={10} style={{ verticalAlign: -1, marginRight: 3 }} />}{badge.n}</span>}
                    </button>
                  )
                })())}
              <div className="spacer" />
              <button className="nav-item" title="Language" onClick={() => changeLang(lang === 'en' ? 'zh-TW' : 'en')}>
                <Languages size={18} />{!collapsed && <span className="lbl">{lang === 'en' ? '中文' : 'English'}</span>}
              </button>
              <button className="nav-item" title="Theme" onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}>
                {theme === 'dark' ? <Sun size={18} /> : <Moon size={18} />}{!collapsed && <span className="lbl">{theme === 'dark' ? t('set.light') : t('set.dark')}</span>}
              </button>
              <button className={`nav-item ${route === 'settings' ? 'active' : ''}`} title={t('nav.settings')} onClick={() => { window.location.hash = '/settings' }}>
                <SettingsIcon size={18} />{!collapsed && <span className="lbl">{t('nav.settings')}</span>}
              </button>
            </aside>
            <main className="main">{page}</main>
          </div>
        </div>
        <div className="toasts">{toasts.map((x) => <div key={x.id} className={`toast ${x.kind}`}>{x.msg}</div>)}</div>
      </Toasts.Provider>
    </I18n.Provider>
  )
}
