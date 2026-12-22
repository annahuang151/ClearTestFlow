import { TriangleAlert } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { Modal } from './common.jsx'

/** Returns what a step would send or run. */
function describe(node) {
  const c = node.data?.config || {}
  if (node.type === 'http') {
    const rows = [...(c.headers || []), ...(c.query || []), ...(c.form || [])].map((r) => `${r.key}: ${r.value ?? ''}`)
    return [`${c.method || 'GET'} ${c.url || ''}`, ...rows, c.body].filter(Boolean).join('\n')
  }
  if (node.type === 'db') return `[${c.connection || '?'}]\n${c.sql || ''}`
  if (node.type === 'ui') return [c.action, c.url || c.target, c.name, c.value].filter(Boolean).join('  ')
  return JSON.stringify(c)
}

/** Shows every step of the flows in a file; nothing is saved until the person confirms. */
export default function ImportReview({ flows, onCancel, onConfirm }) {
  const { t } = useT()
  const secrets = [...new Set([...JSON.stringify(flows).matchAll(/\{\{\s*secret\.([^}\s]+)\s*\}\}/g)].map((m) => m[1]))]
  return (
    <Modal wide title={t('imp.title')} icon={<TriangleAlert size={18} color="var(--red)" />} onClose={onCancel}
      footer={<><button className="btn" onClick={onCancel}>{t('common.cancel')}</button><button className="btn primary" onClick={onConfirm}>{t('common.import')}</button></>}>
      <div className="small" style={{ marginBottom: 12 }}>{t('imp.warn')}</div>
      {secrets.length > 0 && <div className="small" style={{ marginBottom: 12 }}><b>{t('imp.secrets')}</b> <span className="mono">{secrets.join(', ')}</span></div>}
      {flows.map((f, i) => (
        <div key={i} style={{ marginBottom: 18 }}>
          <b>{f.name || '—'}</b>
          {f.nodes.filter((n) => !['start', 'end'].includes(n.type)).map((n, j) => (
            <div key={n.id || j} style={{ marginTop: 10 }}>
              <div className="small"><span className="badge">{n.type}</span> {n.data?.label}</div>
              <pre className="mono small" style={{ margin: '4px 0 0', padding: '8px 10px', borderRadius: 8, background: 'var(--sunken)', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{describe(n)}</pre>
            </div>
          ))}
        </div>
      ))}
    </Modal>
  )
}
