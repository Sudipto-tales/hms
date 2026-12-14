import { useQuery } from '@tanstack/react-query'
import type { Tone } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'

export type Kind = 'medicine' | 'consumable' | 'reagent' | 'linen' | 'other'
export type Schedule = 'none' | 'otc' | 'g' | 'h' | 'h1' | 'x'
export type Unit = { name: string; perBase: number }
export type Item = {
  id: string; code: string; name: string; kind: Kind; generic: string; manufacturer: string; form: string; strength: string; hsn: string
  gstBp: number; schedule: Schedule; barcode: string; baseUnit: string; batchTracked: boolean; chargeable: boolean; categoryId: string | null
  active: boolean; version: number; units: Unit[]
}
export type List = { items: Item[]; more: boolean; canEdit: boolean; counts: { active: number; medicines: number; rx: number; inactive: number } }
export type Category = { id: string; name: string }
export type Filter = 'all' | 'rx' | 'otc' | Kind | 'inactive'

export const KINDS: Kind[] = ['medicine', 'consumable', 'reagent', 'linen', 'other']
export const SCHEDULES: Exclude<Schedule, 'none'>[] = ['otc', 'g', 'h', 'h1', 'x']
/** GST 2.0 slabs, as the server allows them. */
export const GST = [0, 500, 1800, 4000]
/** demo pages-shop SCH: the schedule badges. */
export const SCH: Record<Schedule, Tone> = { none: 'slate', otc: 'slate', g: 'sky', h: 'amber', h1: 'rose', x: 'rose' }

export function queryOf(q: string, f: Filter) {
  const p = new URLSearchParams()
  if (q.trim()) p.set('q', q.trim())
  if (f === 'rx' || f === 'otc') p.set('rx', f)
  else if (f === 'inactive') p.set('status', 'inactive')
  else if (f !== 'all') p.set('kind', f)
  const s = p.toString()
  return s ? `?${s}` : ''
}

export const useItems = (q: string, f: Filter) =>
  useQuery({ queryKey: ['items', 'list', q, f], queryFn: () => hospital.get<List>(`/items${queryOf(q, f)}`), placeholderData: (old) => old })
export const useCategories = () => useQuery({ queryKey: ['items', 'categories'], queryFn: () => hospital.get<{ categories: Category[] }>('/items/categories') })

/** "1 strip = 10 tablet · 1 box = 100 tablet" */
export const packsOf = (x: Pick<Item, 'units' | 'baseUnit'>) => x.units.map((u) => `1 ${u.name} = ${u.perBase} ${x.baseUnit}`).join(' · ')

export type Form = {
  code: string; name: string; kind: Kind; generic: string; manufacturer: string; form: string; strength: string; hsn: string; gst: string
  schedule: Schedule; barcode: string; baseUnit: string; batchTracked: boolean; chargeable: boolean; categoryId: string
  units: { name: string; perBase: string }[]
}
/** The CSV has two pack columns, so the server keeps at most two. */
export const MAX_UNITS = 2

export const formOf = (x: Item | null): Form => x
  ? { code: x.code, name: x.name, kind: x.kind, generic: x.generic, manufacturer: x.manufacturer, form: x.form, strength: x.strength, hsn: x.hsn,
      gst: String(x.gstBp), schedule: x.schedule, barcode: x.barcode, baseUnit: x.baseUnit, batchTracked: x.batchTracked, chargeable: x.chargeable,
      categoryId: x.categoryId ?? '', units: x.units.map((u) => ({ name: u.name, perBase: String(u.perBase) })) }
  : { code: '', name: '', kind: 'medicine', generic: '', manufacturer: '', form: '', strength: '', hsn: '', gst: '500', schedule: 'otc', barcode: '',
      baseUnit: 'tablet', batchTracked: true, chargeable: true, categoryId: '', units: [] }

/** The same rules as the server; values are i18n keys. */
export function checkForm(f: Form) {
  const bad: Record<string, string> = {}
  if (!/^[A-Z0-9-]{1,20}$/.test(f.code.trim().toUpperCase())) bad.code = 'items.err.code'
  if (!f.name.trim()) bad.name = 'common.required'
  if (f.hsn.trim() && !/^([0-9]{4}|[0-9]{6}|[0-9]{8})$/.test(f.hsn.trim())) bad.hsn = 'items.err.hsn'
  if (!GST.includes(Number(f.gst))) bad.gstBp = 'items.err.gst'
  if (f.kind === 'medicine' && !SCHEDULES.includes(f.schedule as never)) bad.schedule = 'items.err.schedule'
  if (f.barcode.trim() && !/^[0-9A-Za-z-]{4,40}$/.test(f.barcode.trim())) bad.barcode = 'items.err.barcode'
  if ([...f.baseUnit.trim()].length > 20) bad.baseUnit = 'items.err.unitName'
  const seen = new Set([f.baseUnit.trim().toLowerCase() || 'unit'])
  for (const u of f.units) {
    const n = u.name.trim(), size = Number(u.perBase)
    if (!n || [...n].length > 20) bad.units = 'items.err.unitName'
    else if (!Number.isInteger(size) || size < 2 || size > 100000) bad.units = 'items.err.unitSize'
    else if (seen.has(n.toLowerCase())) bad.units = 'items.err.unitSame'
    if (bad.units) break
    seen.add(n.toLowerCase())
  }
  return bad
}

export const bodyOf = (f: Form) => ({
  code: f.code.trim().toUpperCase(), name: f.name.trim(), kind: f.kind, generic: f.generic.trim(), manufacturer: f.manufacturer.trim(), form: f.form.trim(),
  strength: f.strength.trim(), hsn: f.hsn.trim(), gstBp: Number(f.gst), schedule: f.kind === 'medicine' ? f.schedule : 'none', barcode: f.barcode.trim(),
  baseUnit: f.baseUnit.trim(), batchTracked: f.batchTracked, chargeable: f.chargeable, categoryId: f.categoryId,
  units: f.units.map((u) => ({ name: u.name.trim(), perBase: Number(u.perBase) })),
})
