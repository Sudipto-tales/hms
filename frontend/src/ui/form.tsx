import { useId, type ComponentProps, type ReactNode } from 'react'

type Shared = { label: string; error?: string; hint?: ReactNode; full?: boolean; mono?: boolean }
type Control = { id: string; className: string; 'aria-invalid': boolean; 'aria-describedby': string | undefined }

function Wrap({ label, error, hint, full, mono, required, children }: Shared & { required?: boolean; children: (c: Control) => ReactNode }) {
  const id = useId()
  const described = [hint && `${id}-hint`, error && `${id}-err`].filter(Boolean).join(' ') || undefined
  return (
    <div className={full ? 'sm:col-span-2' : ''}>
      <label htmlFor={id} className="mb-1.5 block text-[13px] font-medium text-slate-700 dark:text-slate-300">
        {label}{required && <span className="text-rose-500" aria-hidden> *</span>}
      </label>
      {children({ id, className: `field ${mono ? 'font-mono' : ''} ${error ? 'invalid' : ''}`, 'aria-invalid': !!error, 'aria-describedby': described })}
      {hint && <span id={`${id}-hint`} className="mt-1 block text-[11px] text-slate-500 dark:text-slate-400">{hint}</span>}
      {error && <span id={`${id}-err`} className="mt-1 block text-xs font-medium text-rose-600 dark:text-rose-400">{error}</span>}
    </div>
  )
}

export function Field({ label, error, hint, full, mono, ...rest }: Shared & ComponentProps<'input'>) {
  return <Wrap {...{ label, error, hint, full, mono }} required={rest.required}>{(c) => <input type="text" {...rest} {...c} />}</Wrap>
}

export function TextArea({ label, error, hint, full, mono, ...rest }: Shared & ComponentProps<'textarea'>) {
  return <Wrap {...{ label, error, hint, full, mono }} required={rest.required}>{(c) => <textarea rows={3} {...rest} {...c} />}</Wrap>
}

export function Select({ label, error, hint, full, mono, options, ...rest }: Shared & ComponentProps<'select'> & { options: [value: string, label: string][] }) {
  return (
    <Wrap {...{ label, error, hint, full, mono }} required={rest.required}>
      {(c) => <select {...rest} {...c}>{options.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</select>}
    </Wrap>
  )
}

export function Switch({ on, onChange, label, disabled }: { on: boolean; onChange: (on: boolean) => void; label: string; disabled?: boolean }) {
  return <button type="button" role="switch" className="switch" aria-checked={on} aria-label={label} disabled={disabled} onClick={() => onChange(!on)} />
}

type SegProps<V extends string> = { label: string; options: [value: V, label: ReactNode, count?: number][]; value: V; onChange: (v: V) => void }

export function Segmented<V extends string>({ label, options, value, onChange }: SegProps<V>) {
  return (
    <div className="inline-flex rounded-xl bg-slate-100 p-1 dark:bg-slate-800" role="group" aria-label={label}>
      {options.map(([v, l, n]) => (
        <button key={v} type="button" aria-pressed={v === value} onClick={() => onChange(v)} className={`vt ${v === value ? 'active' : ''} inline-flex items-center gap-1 rounded-lg px-3 py-1.5 text-xs font-semibold transition`}>
          {l}{n != null && <span className="text-slate-400">{n}</span>}
        </button>
      ))}
    </div>
  )
}
