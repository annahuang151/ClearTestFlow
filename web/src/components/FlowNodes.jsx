import { createContext, memo, useContext } from 'react'
import { Handle, Position } from '@xyflow/react'
import { Play, Flag, EyeOff, Loader2 } from 'lucide-react'
import { useT } from '../i18n.jsx'
import { NODE_TYPES, nodeSubtitle, fmtMs } from '../lib.jsx'

export const RunState = createContext({})

const StepNode = memo(function StepNode({ id, type, data, selected }) {
  const { t } = useT()
  const results = useContext(RunState)
  const r = results[id]
  const st = r?.status || (r?.startTs ? 'running' : null)
  const m = NODE_TYPES[type] || NODE_TYPES.log
  const Icon = m.icon
  return (
    <div className={`tf-node ${selected ? 'selected' : ''} ${data.disabled ? 'disabled' : ''} ${st ? 'st-' + st : ''}`}>
      <Handle type="target" position={Position.Top} />
      <div className="ic" style={{ background: m.color }}><Icon size={19} /></div>
      <div style={{ minWidth: 0, flex: 1 }}>
        <div className="lbl ellipsis">{data.label || t(`n.${type}`)}</div>
        <div className="sub ellipsis">{nodeSubtitle(type, data.config)}</div>
      </div>
      {data.disabled && <EyeOff size={14} color="var(--muted)" />}
      {st && (
        <span className="st">
          <span className={`pill ${st}`} style={{ boxShadow: 'var(--shadow-sm)' }}>
            {st === 'running' ? <Loader2 size={11} className="spin" /> : <span className="dot" />}
            {t(`status.${st}`)}{r?.durationMs != null && st !== 'skipped' ? ` · ${fmtMs(r.durationMs)}` : ''}
          </span>
        </span>
      )}
      <Handle type="source" position={Position.Bottom} />
    </div>
  )
})

const TermNode = memo(function TermNode({ type, selected }) {
  const { t } = useT()
  return (
    <div className={`tf-term ${selected ? 'selected' : ''}`}>
      {type === 'start' && <><Play size={13} fill="currentColor" />{t('n.start')}<Handle type="source" position={Position.Bottom} /></>}
      {type === 'end' && <><Handle type="target" position={Position.Top} /><Flag size={13} />{t('n.end')}</>}
    </div>
  )
})

export const nodeTypes = {
  start: TermNode, end: TermNode, http: StepNode, ui: StepNode, db: StepNode,
  wait: StepNode, setVar: StepNode, assert: StepNode, log: StepNode,
}
