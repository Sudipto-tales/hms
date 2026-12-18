import { Table2 } from 'lucide-react'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { niceMax } from '../lib/scale.ts'
import { IconButton } from './Button.tsx'

export type Series = { name: string; color: 'sky' | 'amber' }
export type Group = { label: string; full?: string; values: number[] }

// Checked for colour blindness and contrast on both the light and the dark card.
const FILL = { sky: 'bg-[#0284c7]', amber: 'bg-[#d97706]' }

/** Columns side by side per group, with a tooltip on hover or focus, and the same figures as a table. */
export function Bars({ label, series, groups, show, axis = show, by }: { label: string; series: Series[]; groups: Group[]; show: (n: number) => string; axis?: (n: number) => string; by?: string }) {
  const { t } = useTranslation()
  const [table, setTable] = useState(false)
  const id = useId()
  const top = niceMax(Math.max(0, ...groups.flatMap((g) => g.values)))
  const every = Math.ceil(groups.length / 8)
  return (
    <figure className="p-4" aria-labelledby={id}>
      <figcaption className="mb-3 flex items-center gap-4 text-xs text-slate-600 dark:text-slate-300">
        <span id={id} className="sr-only">{label}</span>
        {series.length > 1 && series.map((s) => <span key={s.name} className="inline-flex items-center gap-1.5"><span className={`h-2.5 w-2.5 rounded-sm ${FILL[s.color]}`} />{s.name}</span>)}
        <span className="flex-1" />
        <IconButton icon={Table2} label={t('home.asTable')} aria-pressed={table} onClick={() => setTable(!table)} />
      </figcaption>
      {table ? (
        <div className="thin-scroll max-h-56 overflow-auto"><table className="w-full text-sm">
          <thead className="text-left text-[11px] uppercase tracking-wider text-slate-500"><tr><th scope="col" className="py-1.5 font-semibold">{by ?? t('home.day')}</th>{series.map((s) => <th key={s.name} scope="col" className="py-1.5 text-right font-semibold">{s.name}</th>)}</tr></thead>
          <tbody className="divide-y divide-slate-100 dark:divide-slate-800">{groups.map((g) => <tr key={g.full ?? g.label}><th scope="row" className="py-1.5 text-left font-medium">{g.full ?? g.label}</th>{g.values.map((v, i) => <td key={series[i]!.name} className="py-1.5 text-right tabular-nums">{show(v)}</td>)}</tr>)}</tbody>
        </table></div>
      ) : (
        <div className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2">
          <div className="flex h-44 flex-col justify-between text-right text-[11px] tabular-nums text-slate-500" aria-hidden="true"><span className="-mt-2">{axis(top)}</span><span>{axis(top / 2)}</span><span className="-mb-2">{axis(0)}</span></div>
          <div className="relative h-44">
            {['top-0', 'top-1/2', 'bottom-0'].map((c) => <span key={c} className={`absolute inset-x-0 h-px bg-slate-200 dark:bg-slate-700 ${c}`} />)}
            <ul className="absolute inset-0 flex">
              {groups.map((g, at) => (
                <li key={g.full ?? g.label} tabIndex={0} aria-label={`${g.full ?? g.label}: ${g.values.map((v, i) => `${series[i]!.name} ${show(v)}`).join(', ')}`}
                  className="group relative flex h-full flex-1 items-end justify-center gap-0.5 rounded outline-none hover:bg-slate-100/60 focus-visible:ring-2 focus-visible:ring-teal-500 dark:hover:bg-slate-800/60">
                  {g.values.map((v, i) => <span key={series[i]!.name} className={`w-full max-w-[20px] rounded-t ${FILL[series[i]!.color]}`} style={{ height: `${Math.max(0, v) / top * 100}%` }} />)}
                  <span aria-hidden="true" className={`pointer-events-none absolute bottom-full z-10 mb-1 hidden whitespace-nowrap rounded-lg bg-slate-900 px-2.5 py-1.5 text-left text-xs text-white shadow-lg group-hover:block group-focus-visible:block dark:bg-slate-700 ${at < groups.length / 2 ? 'left-0' : 'right-0'}`}>
                    <span className="block font-semibold">{g.full ?? g.label}</span>
                    {g.values.map((v, i) => <span key={series[i]!.name} className="block tabular-nums">{series[i]!.name}: {show(v)}</span>)}
                  </span>
                </li>
              ))}
            </ul>
          </div>
          <span />
          <div className="mt-1.5 flex text-center text-[11px] text-slate-500" aria-hidden="true">{groups.map((g, i) => <span key={g.full ?? g.label} className="flex-1 truncate">{(groups.length - 1 - i) % every === 0 ? g.label : ''}</span>)}</div>
        </div>
      )}
    </figure>
  )
}
