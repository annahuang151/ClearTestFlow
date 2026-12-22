import { Plus, Trash2 } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { KVEditor } from './common.jsx'

const OPS = ['equals', 'notEquals', 'contains', 'notContains', 'greaterThan', 'lessThan', 'greaterOrEqual', 'lessOrEqual',
  'exists', 'notExists', 'isEmpty', 'isNotEmpty', 'matches', 'in']
const OP_LABEL = { equals: '=', notEquals: '≠', contains: 'contains', notContains: 'not contains', greaterThan: '>', lessThan: '<',
  greaterOrEqual: '≥', lessOrEqual: '≤', exists: 'exists', notExists: 'not exists', isEmpty: 'is empty', isNotEmpty: 'not empty',
  matches: 'regex', in: 'in list' }
const NO_EXPECTED = ['exists', 'notExists', 'isEmpty', 'isNotEmpty']
export const SOURCES = {
  http: ['status', 'body', 'header', 'time', 'text', 'cookie'],
  ui: ['text', 'visible', 'value', 'count', 'url', 'title', 'attribute'],
  db: ['rows', 'rowCount', 'affected'],
  assert: ['expr'], wait: ['expr'], setVar: ['expr'], log: ['expr'],
}
const NO_PATH = ['status', 'time', 'rowCount', 'affected', 'url', 'title', 'text_whole']
const PATH_PH = { body: 'data.items[0].id', header: 'Content-Type', cookie: 'session', rows: 'STATUS / rows[1].QTY', text: 'css (empty = target)',
  visible: 'css (empty = target)', value: 'css (empty = target)', count: '.row', attribute: 'href@a.link', expr: '{{orderId}}' }

const ROLES = ['button', 'link', 'textbox', 'checkbox', 'radio', 'combobox', 'listbox', 'option', 'heading', 'row', 'cell',
  'tab', 'menuitem', 'dialog', 'alert', 'status', 'img', 'navigation', 'searchbox', 'switch', 'spinbutton']
const UI_ACTIONS = [
  ['open', 'back', 'reload'], ['click', 'dblclick', 'hover', 'fill', 'type', 'press', 'select', 'check', 'uncheck', 'upload'],
  ['wait', 'waitUrl', 'assert', 'extract', 'download', 'screenshot'],
]
const ELEMENT_ACTIONS = ['click', 'dblclick', 'hover', 'fill', 'type', 'press', 'select', 'check', 'uncheck', 'upload', 'wait', 'extract', 'download']

export function AssertionEditor({ type, rows = [], onChange }) {
  const { t } = useT()
  const sources = SOURCES[type] || ['expr']
  const set = (i, p) => onChange(rows.map((r, j) => (j === i ? { ...r, ...p } : r)))
  return (
    <div className="col" style={{ gap: 6 }}>
      {rows.length === 0 && <div className="small muted">{t('as.none')}</div>}
      {rows.map((a, i) => (
        <div key={i} className="as-row">
          <select className="select" value={a.source} onChange={(e) => set(i, { source: e.target.value })}>
            {sources.map((s) => <option key={s} value={s}>{t(`src.${s}`)}</option>)}
          </select>
          <input className="input code" placeholder={PATH_PH[a.source] || ''} disabled={NO_PATH.includes(a.source)} value={a.path || ''} onChange={(e) => set(i, { path: e.target.value })} />
          <select className="select" value={a.op} onChange={(e) => set(i, { op: e.target.value })}>
            {OPS.map((o) => <option key={o} value={o}>{OP_LABEL[o]}</option>)}
          </select>
          <input className="input code" placeholder={t('as.expected')} disabled={NO_EXPECTED.includes(a.op)} value={a.expected ?? ''} onChange={(e) => set(i, { expected: e.target.value })} />
          <button className="iconbtn" onClick={() => onChange(rows.filter((_, j) => j !== i))}><Trash2 size={14} /></button>
        </div>
      ))}
      <button className="addline" onClick={() => onChange([...rows, { source: sources[0], path: '', op: 'equals', expected: '' }])}><Plus size={12} style={{ verticalAlign: -2 }} /> {t('as.add')}</button>
      {type === 'http' && <div className="small muted">{t('http.implicit')}</div>}
      {type === 'db' && <div className="small muted">{t('db.hint')}</div>}
    </div>
  )
}

export function ExtractEditor({ type, rows = [], onChange }) {
  const { t } = useT()
  const sources = SOURCES[type] || ['expr']
  const set = (i, p) => onChange(rows.map((r, j) => (j === i ? { ...r, ...p } : r)))
  return (
    <div className="col" style={{ gap: 6 }}>
      {rows.length === 0 && <div className="small muted">{t('ex.none')}</div>}
      {rows.map((x, i) => (
        <div key={i} className="as-row ex">
          <input className="input code" placeholder={t('ex.name')} value={x.name || ''} onChange={(e) => set(i, { name: e.target.value.replace(/[^\w]/g, '') })} />
          <select className="select" value={x.source} onChange={(e) => set(i, { source: e.target.value })}>
            {sources.map((s) => <option key={s} value={s}>{t(`src.${s}`)}</option>)}
          </select>
          <input className="input code" placeholder={PATH_PH[x.source] || ''} disabled={NO_PATH.includes(x.source)} value={x.path || ''} onChange={(e) => set(i, { path: e.target.value })} />
          <button className="iconbtn" onClick={() => onChange(rows.filter((_, j) => j !== i))}><Trash2 size={14} /></button>
        </div>
      ))}
      <button className="addline" onClick={() => onChange([...rows, { name: '', source: sources[0], path: '' }])}><Plus size={12} style={{ verticalAlign: -2 }} /> {t('ex.add')}</button>
      <div className="small muted">{t('ex.hint')}</div>
    </div>
  )
}

function Field({ label, hint, children }) {
  return <div className="field"><label>{label}</label>{children}{hint && <div className="hint">{hint}</div>}</div>
}

export function ConfigForm({ type, config: c, set, env }) {
  const { t } = useT()
  if (type === 'http') {
    return (
      <>
        <div className="row" style={{ gap: 6 }}>
          <select className="select" style={{ width: 104 }} value={c.method} onChange={(e) => set({ method: e.target.value })}>
            {['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'].map((m) => <option key={m}>{m}</option>)}
          </select>
          <input className="input code" value={c.url || ''} placeholder="/api/..." onChange={(e) => set({ url: e.target.value })} />
        </div>
        <div className="hint small muted">{t('http.urlHint')}</div>
        <div className="sec-label">{t('http.query')}</div>
        <KVEditor rows={c.query || []} onChange={(v) => set({ query: v })} />
        <div className="sec-label">{t('http.headers')}</div>
        <KVEditor rows={c.headers || []} onChange={(v) => set({ headers: v })} keyPh="Header" />
        <div className="sec-label">{t('http.body')}</div>
        <div className="seg">{['none', 'json', 'form', 'raw'].map((b) => <button key={b} className={c.bodyType === b ? 'on' : ''} onClick={() => set({ bodyType: b })}>{b}</button>)}</div>
        {(c.bodyType === 'json' || c.bodyType === 'raw') && <textarea className="textarea code" rows={8} value={c.body || ''} onChange={(e) => set({ body: e.target.value })} placeholder={c.bodyType === 'json' ? '{\n  "id": {{orderId}}\n}' : ''} />}
        {c.bodyType === 'form' && <KVEditor rows={c.form || []} onChange={(v) => set({ form: v })} />}
        <div className="grid2">
          <Field label={t('http.timeout')}><input className="input" type="number" value={c.timeoutMs ?? 30000} onChange={(e) => set({ timeoutMs: +e.target.value })} /></Field>
          <Field label={t('ed.retries')}><input className="input" type="number" min={0} max={10} value={c.retries ?? 0} onChange={(e) => set({ retries: +e.target.value })} /></Field>
        </div>
      </>
    )
  }
  if (type === 'ui') {
    const a = c.action || 'click'
    const element = ELEMENT_ACTIONS.includes(a) || (a === 'assert' && c.target)
    return (
      <>
        <Field label={t('ui.action')}>
          <select className="select" value={a} onChange={(e) => set({ action: e.target.value })}>
            {UI_ACTIONS.map((g, i) => <optgroup key={i} label={['Page', 'Element', 'Check / data'][i]}>{g.map((x) => <option key={x} value={x}>{x}</option>)}</optgroup>)}
          </select>
        </Field>
        {a === 'open' && <Field label={t('ui.url')} hint={t('ui.urlHint')}><input className="input code" value={c.url || ''} placeholder="/login" onChange={(e) => set({ url: e.target.value })} /></Field>}
        {a === 'waitUrl' && <Field label={t('ui.urlPattern')}><input className="input code" value={c.value || ''} placeholder="/orders" onChange={(e) => set({ value: e.target.value })} /></Field>}
        {(element || a === 'assert') && (
          <>
            <div className="grid2">
              <Field label={t('ui.findBy')}>
                <select className="select" value={c.by || 'css'} onChange={(e) => set({ by: e.target.value })}>
                  {['role', 'label', 'text', 'placeholder', 'testid', 'css', 'xpath'].map((b) => <option key={b}>{b}</option>)}
                </select>
              </Field>
              <Field label={t('ui.target')}>
                <input className="input code" list={c.by === 'role' ? 'roles' : undefined} value={c.target || ''} onChange={(e) => set({ target: e.target.value })}
                  placeholder={{ role: 'button', label: 'Email', text: 'Save', placeholder: 'Search…', testid: 'submit', css: '#id .cls', xpath: '//button' }[c.by || 'css']} />
                <datalist id="roles">{ROLES.map((r) => <option key={r} value={r} />)}</datalist>
              </Field>
            </div>
            {c.by === 'role' && <Field label={t('ui.roleName')}><input className="input" value={c.name || ''} onChange={(e) => set({ name: e.target.value })} /></Field>}
            <div className="grid2">
              <Field label={t('ui.nth')}><input className="input" type="number" value={c.nth ?? ''} onChange={(e) => set({ nth: e.target.value === '' ? '' : +e.target.value })} /></Field>
              <label className="row small" style={{ marginTop: 22 }}><input type="checkbox" checked={!!c.exact} onChange={(e) => set({ exact: e.target.checked })} />{t('ui.exact')}</label>
            </div>
          </>
        )}
        {['fill', 'type'].includes(a) && <Field label={t('ui.value')}><input className="input code" value={c.value || ''} onChange={(e) => set({ value: e.target.value })} /></Field>}
        {a === 'press' && <Field label={t('ui.key')}><input className="input code" value={c.value || ''} placeholder="Enter" onChange={(e) => set({ value: e.target.value })} /></Field>}
        {a === 'select' && <Field label={t('ui.option')}><input className="input code" value={c.value || ''} onChange={(e) => set({ value: e.target.value })} /></Field>}
        {a === 'upload' && <Field label={t('ui.file')}><input className="input code" value={c.value || ''} placeholder="C:\\files\\sample.xlsx" onChange={(e) => set({ value: e.target.value })} /></Field>}
        {a === 'wait' && <Field label={t('ui.state')}><select className="select" value={c.state || 'visible'} onChange={(e) => set({ state: e.target.value })}>{['visible', 'hidden', 'attached', 'detached'].map((s) => <option key={s}>{s}</option>)}</select></Field>}
        {a === 'extract' && <Field label={t('ui.attribute')}><input className="input code" value={c.attribute || ''} onChange={(e) => set({ attribute: e.target.value })} /></Field>}
        {['extract', 'download'].includes(a) && <Field label={t('ui.saveAs')}><input className="input code" value={c.saveAs || ''} onChange={(e) => set({ saveAs: e.target.value.replace(/[^\w]/g, '') })} /></Field>}
        <div className="grid2">
          <Field label={t('ui.timeout')}><input className="input" type="number" value={c.timeoutMs ?? ''} placeholder="10000" onChange={(e) => set({ timeoutMs: e.target.value === '' ? undefined : +e.target.value })} /></Field>
          <Field label={t('ed.retries')}><input className="input" type="number" min={0} max={10} value={c.retries ?? 0} onChange={(e) => set({ retries: +e.target.value })} /></Field>
        </div>
      </>
    )
  }
  if (type === 'db') {
    const dbs = env?.databases || []
    return (
      <>
        <Field label={t('db.connection')} hint={dbs.length ? null : t('db.noConn')}>
          <select className="select" value={c.connection || ''} onChange={(e) => set({ connection: e.target.value })}>
            <option value="">—</option>
            {dbs.map((d) => <option key={d.name} value={d.name}>{d.name} ({d.driver})</option>)}
            {c.connection && !dbs.some((d) => d.name === c.connection) && <option value={c.connection}>{c.connection} (?)</option>}
          </select>
        </Field>
        <Field label={t('db.sql')}><textarea className="textarea code" rows={10} value={c.sql || ''} onChange={(e) => set({ sql: e.target.value })} spellCheck={false} /></Field>
        <div className="field">
          <label className="row small"><input type="checkbox" checked={c.transaction !== false} onChange={(e) => set({ transaction: e.target.checked ? undefined : false })} />{t('db.tx')}</label>
          {c.transaction === false && <div className="hint">{t('db.noTxHint')}</div>}
        </div>
        <Field label={t('ed.retries')}><input className="input" type="number" min={0} max={10} value={c.retries ?? 0} onChange={(e) => set({ retries: +e.target.value })} /></Field>
      </>
    )
  }
  if (type === 'wait') return <Field label={t('wait.ms')}><input className="input" type="number" value={c.ms ?? 1000} onChange={(e) => set({ ms: +e.target.value })} /></Field>
  if (type === 'log') return <Field label={t('log.message')}><textarea className="textarea code" rows={3} value={c.message || ''} onChange={(e) => set({ message: e.target.value })} /></Field>
  if (type === 'setVar') return <><div className="sec-label">{t('setVar.vars')}</div><KVEditor rows={c.vars || []} toggle={false} onChange={(v) => set({ vars: v })} keyPh="name" /></>
  if (type === 'assert') return <AssertionEditor type="assert" rows={c.assertions || []} onChange={(v) => set({ assertions: v })} />
  return null
}
