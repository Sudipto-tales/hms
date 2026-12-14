import { useQuery, type QueryClient } from '@tanstack/react-query'
import type { Tone } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'

export type Status = 'ordered' | 'collected' | 'processing' | 'review' | 'released' | 'cancelled'
export type PatientBrief = { id: string; mrn: string; name: string; sex: string; age: number | null; allergies: string }
export type Item = {
  id: string; orderId: string; number: string; priority: 'routine' | 'urgent'; patient: PatientBrief; encounterId: string | null
  code: string; name: string; section: string; sample: string; status: Status; sampleNumber: string; collectedAt: string | null
  orderedBy: string; outside: boolean; note: string; orderedAt: string; updatedAt: string; cancelReason: string
  version: number; verified: boolean; abnormal: boolean; critical: boolean
}
export type Worklist = { items: Item[]; canWork: boolean; canOrder: boolean }
export type Label = { sample: string; kind: string; order: string; priority: string; patient: PatientBrief; tests: string[]; collectedAt: string }

export type Range = { sex: '' | 'F' | 'M'; ageFrom: string; ageTo: string; low: string; high: string; critLow: string; critHigh: string }
export type Param = { name: string; unit: string; kind: 'number' | 'text'; normal: string; ranges: Range[] }
export type Test = {
  id: string; code: string; name: string; section: string; sample: string; tariffId: string; tatHours: number; parameters: Param[]; active: boolean; updatedAt: string
}
export type Service = { id: string; code: string; name: string; pricePaise: number; active: boolean }
export type Catalogue = { tests: Test[]; services: Service[]; samples: string[] }
export type Orderable = { id: string; code: string; name: string; section: string; sample: string; pricePaise: number; priced: boolean }

/** demo pages-care LAB: the stages, their colour and the next step's button. Cancelled is ours. */
export const STAGES: Exclude<Status, 'cancelled'>[] = ['ordered', 'collected', 'processing', 'review', 'released']
export const TONE: Record<Status, Tone> = { ordered: 'amber', collected: 'sky', processing: 'violet', review: 'teal', released: 'emerald', cancelled: 'slate' }
export const SAMPLES = ['blood', 'serum', 'plasma', 'urine', 'stool', 'swab', 'sputum', 'fluid', 'other']
export const MAX_TESTS = 30
export const MAX_PARAMS = 40
export const MAX_RANGES = 12

export const useWorklist = () => useQuery({ queryKey: ['lab', 'worklist'], queryFn: () => hospital.get<Worklist>('/lab/worklist') })
export const useCatalogue = () => useQuery({ queryKey: ['lab', 'catalogue'], queryFn: () => hospital.get<Catalogue>('/lab/catalogue') })
export const useOrderable = () => useQuery({ queryKey: ['lab', 'tests'], queryFn: () => hospital.get<{ tests: Orderable[] }>('/lab/tests') })
export const useLabDoctors = (on: boolean) =>
  useQuery({ queryKey: ['lab', 'doctors'], queryFn: () => hospital.get<{ doctors: { id: string; name: string }[] }>('/lab/doctors'), enabled: on })
export const useOrdersOf = (by: 'patient' | 'encounter', id: string, on = true) =>
  useQuery({ queryKey: ['lab', by, id], queryFn: () => hospital.get<{ items: Item[] }>(`/lab/orders?${by}=${id}`), enabled: on })

/** demo renderLab: urgent first, then oldest first; finished and cancelled at the end. */
export function sortWork(items: Item[]) {
  const done = (x: Item) => (x.status === 'released' || x.status === 'cancelled' ? 1 : 0)
  return [...items].sort((a, b) => done(a) - done(b) || (b.priority === 'urgent' ? 1 : 0) - (a.priority === 'urgent' ? 1 : 0) || a.orderedAt.localeCompare(b.orderedAt))
}

export function matches(x: Item, q: string) {
  const n = q.trim().toLowerCase()
  return !n || [x.patient.name, x.patient.mrn, x.name, x.code, x.number, x.sampleNumber].some((v) => v.toLowerCase().includes(n))
}

const blankRange = (): Range => ({ sex: '', ageFrom: '', ageTo: '', low: '', high: '', critLow: '', critHigh: '' })
export const blankParam = (): Param => ({ name: '', unit: '', kind: 'number', normal: '', ranges: [blankRange()] })
export { blankRange }

export type Form = { code: string; name: string; section: string; sample: string; tariffId: string; tatHours: string; active: boolean; parameters: Param[] }
export const formOf = (x: Test | null): Form => x
  ? { code: x.code, name: x.name, section: x.section, sample: x.sample, tariffId: x.tariffId, tatHours: String(x.tatHours), active: x.active,
      parameters: x.parameters.map((p) => ({ ...p, ranges: p.ranges.map((r) => ({ ...r })) })) }
  : { code: '', name: '', section: '', sample: 'blood', tariffId: '', tatHours: '24', active: true, parameters: [blankParam()] }

const NUM = /^-?[0-9]{1,7}(\.[0-9]{1,4})?$/
const AGE = /^([0-9]{1,4})([dmy])$/
const ageDays = (s: string) => {
  const m = AGE.exec(s)
  if (!m) return null
  const days = Number(m[1]) * { d: 1, m: 30.4375, y: 365.25 }[m[2] as 'd' | 'm' | 'y']
  return days <= 150 * 365.25 ? days : null
}

/** The same rules as the server, keyed as its fields; values are i18n keys. */
export function checkTest(f: Form) {
  const bad: Record<string, string> = {}
  if (!/^[A-Z0-9][A-Z0-9-]{0,19}$/.test(f.code.trim().toUpperCase())) bad.code = 'lab.err.code'
  if (!f.name.trim()) bad.name = 'common.required'
  if (!f.section.trim()) bad.section = 'common.required'
  if (!SAMPLES.includes(f.sample)) bad.sample = 'lab.err.sample'
  if (!f.tariffId) bad.tariffId = 'lab.err.service'
  const h = Number(f.tatHours)
  if (!Number.isInteger(h) || h < 1 || h > 720) bad.tatHours = 'lab.err.hours'
  if (!f.parameters.length) bad.parameters = 'lab.err.noParams'
  const seen = new Set<string>()
  f.parameters.forEach((p, i) => {
    const k = `parameters.${i}.`
    const name = p.name.trim().toLowerCase()
    if (!name) bad[k + 'name'] = 'common.required'
    else if (seen.has(name)) bad[k + 'name'] = 'lab.err.sameName'
    seen.add(name)
    if (p.kind === 'text') return
    p.ranges.forEach((r, j) => {
      const rk = `${k}ranges.${j}.`
      const ages = [r.ageFrom, r.ageTo].map((a) => a.replace(/\s/g, '').toLowerCase())
      ages.forEach((a, n) => { if (a && ageDays(a) === null) bad[rk + (n ? 'ageTo' : 'ageFrom')] = 'lab.err.age' })
      const [from, to] = ages.map(ageDays)
      if (from != null && to != null && from >= to) bad[rk + 'ageTo'] = 'lab.err.ageOrder'
      const v: Record<string, number> = {}
      for (const n of ['low', 'high', 'critLow', 'critHigh'] as const) {
        const s = r[n].trim()
        if (!s) continue
        if (!NUM.test(s)) bad[rk + n] = 'lab.err.number'
        else v[n] = Number(s)
      }
      if (v.low === undefined && v.high === undefined && !bad[rk + 'low'] && !bad[rk + 'high']) bad[rk + 'low'] = 'lab.err.lowOrHigh'
      else if (v.low !== undefined && v.high !== undefined && v.low > v.high) bad[rk + 'high'] = 'lab.err.highBelow'
      else if (v.critLow !== undefined && v.low !== undefined && v.critLow > v.low) bad[rk + 'critLow'] = 'lab.err.critLow'
      else if (v.critHigh !== undefined && v.high !== undefined && v.critHigh < v.high) bad[rk + 'critHigh'] = 'lab.err.critHigh'
    })
  })
  return bad
}

export const bodyOf = (f: Form) => ({
  code: f.code.trim().toUpperCase(), name: f.name.trim(), section: f.section.trim(), sample: f.sample, tariffId: f.tariffId, tatHours: Number(f.tatHours), active: f.active,
  parameters: f.parameters.map((p) => ({
    name: p.name.trim(), unit: p.unit.trim(), kind: p.kind, normal: p.kind === 'text' ? p.normal.trim() : '',
    ranges: p.kind === 'text' ? [] : p.ranges.map((r) => ({ ...r, ageFrom: r.ageFrom.replace(/\s/g, '').toLowerCase(), ageTo: r.ageTo.replace(/\s/g, '').toLowerCase(),
      low: r.low.trim(), high: r.high.trim(), critLow: r.critLow.trim(), critHigh: r.critHigh.trim() })),
  })),
})

/** "13–17 g/dL · F 12–15" : a short view of a parameter's ranges for the list. */
export function rangeText(p: Param) {
  if (p.kind === 'text') return p.normal
  return p.ranges.map((r) => {
    const who = [r.sex, r.ageFrom && `≥${r.ageFrom}`, r.ageTo && `<${r.ageTo}`].filter(Boolean).join(' ')
    const span = r.low && r.high ? `${r.low}–${r.high}` : r.low ? `≥${r.low}` : `≤${r.high}`
    return who ? `${who} ${span}` : span
  }).join(' · ')
}

// Code 128 bar and space widths, values 0–105; 106 is the stop.
const C128 = ('212222 222122 222221 121223 121322 131222 122213 122312 132212 221213 221312 231212 112232 122132 122231 113222 123122 123221 223211 221132 ' +
  '221231 213212 223112 312131 311222 321122 321221 312212 322112 322211 212123 212321 232121 111323 131123 131321 112313 132113 132311 211313 231113 231311 ' +
  '112133 112331 132131 113123 113321 133121 313121 211331 231131 213113 213311 213131 311123 311321 331121 312113 312311 332111 314111 221411 431111 111224 ' +
  '111422 121124 121421 141122 141221 112214 112412 122114 122411 142112 142211 241211 221114 413111 241112 134111 111242 121142 121241 114212 124112 124211 ' +
  '411212 421112 421211 212141 214121 412121 111143 111341 131141 114113 114311 411113 411311 113141 114131 311141 411131 211412 211214 211232 2331112').split(' ')
export const CODE128 = C128

/** Code 128 set B (printable ASCII): the values with start and checksum, and the bar widths left to right. */
export function code128(text: string) {
  if (!/^[\x20-\x7e]{1,40}$/.test(text)) throw new Error('code128: printable ASCII only')
  const values = [104, ...[...text].map((c) => c.charCodeAt(0) - 32)]
  const check = values.reduce((sum, v, i) => sum + v * (i || 1), 0) % 103
  values.push(check, 106)
  return { values, widths: values.flatMap((v) => [...C128[v]].map(Number)) }
}

export const refreshLab = (qc: QueryClient) => {
  void qc.invalidateQueries({ queryKey: ['lab'] })
  void qc.invalidateQueries({ queryKey: ['billing'] })
}

/** Labels of the tubes of collected tests, one per sample, from worklist rows. */
export function labelsOf(items: Item[]): Label[] {
  const by = new Map<string, Label>()
  for (const x of items) {
    if (!x.sampleNumber || !x.collectedAt) continue
    const l = by.get(x.sampleNumber) ?? { sample: x.sampleNumber, kind: x.sample, order: x.number, priority: x.priority, patient: x.patient, tests: [], collectedAt: x.collectedAt }
    l.tests.push(x.code)
    by.set(x.sampleNumber, l)
  }
  return [...by.values()]
}


export type Flag = '' | 'L' | 'H' | 'LL' | 'HH' | 'A'
export type Line = { name: string; unit: string; kind: 'number' | 'text'; value: string; flag: Flag; ref: string; low: string; high: string; critLow: string; critHigh: string; normal: string }
export type Version = {
  id: string; version: number; lines: Line[]; remark: string; reason: string; abnormal: boolean; critical: boolean
  enteredBy: string; enteredAt: string; verifiedBy: string; verifiedAt: string | null
}
export type ResultView = { item: Item; lines: Line[]; versions: Version[]; canEnter: boolean; canVerify: boolean }
export type ReportTest = {
  code: string; name: string; section: string; sample: string; sampleNumber: string; status: Status; lines: Line[]; remark: string
  version: number; reason: string; verifiedBy: string; verifiedAt: string | null
}
export type Report = {
  hospital: { name: string; legalName: string; regNo: string; phone: string; email: string; address: string }
  number: string; patient: PatientBrief; orderedBy: string; orderedAt: string; collectedAt: string | null; tests: ReportTest[]; pending: number; link?: string
}
export type Critical = { resultId: string; itemId: string; number: string; patient: PatientBrief; test: string; lines: Line[]; orderedBy: string; status: Status; at: string }

export const useResult = (id: string) => useQuery({ queryKey: ['lab', 'result', id], queryFn: () => hospital.get<ResultView>(`/lab/items/${id}/result`) })
export const useReport = (order: string) => useQuery({ queryKey: ['lab', 'report', order], queryFn: () => hospital.get<Report>(`/lab/orders/${order}/report`) })
export const useCriticals = (on: boolean) =>
  useQuery({ queryKey: ['lab', 'critical'], queryFn: () => hospital.get<{ criticals: Critical[]; canAck: boolean }>('/lab/critical'), enabled: on })

export const FLAG_TONE: Record<Exclude<Flag, ''>, Tone> = { L: 'amber', H: 'amber', LL: 'rose', HH: 'rose', A: 'amber' }

/** The server's judge: below or above the critical limits is LL or HH, outside normal L or H, a text not the normal answer A. */
export function judge(l: Line, value: string): Flag {
  const v = value.trim()
  if (l.kind === 'text') return l.normal && v && v.toLowerCase() !== l.normal.toLowerCase() ? 'A' : ''
  if (!NUM.test(v)) return ''
  const n = Number(v)
  const lim = (s: string) => (NUM.test(s) ? Number(s) : null)
  const [cl, ch, lo, hi] = [lim(l.critLow), lim(l.critHigh), lim(l.low), lim(l.high)]
  if (cl !== null && n < cl) return 'LL'
  if (ch !== null && n > ch) return 'HH'
  if (lo !== null && n < lo) return 'L'
  if (hi !== null && n > hi) return 'H'
  return ''
}

/** Each value as the server checks it, keyed values.N; values are i18n keys. */
export function checkValues(lines: Line[], values: string[]) {
  const bad: Record<string, string> = {}
  lines.forEach((l, i) => {
    const v = (values[i] ?? '').trim()
    if (!v) bad[`values.${i}`] = 'lab.err.value'
    else if (l.kind === 'number' && !NUM.test(v)) bad[`values.${i}`] = 'lab.err.number'
    else if ([...v].length > 60) bad[`values.${i}`] = 'lab.err.long'
  })
  return bad
}

/** The patient's link carries its token after #, which never reaches a server. */
export const tokenOf = (hash: string) => decodeURIComponent(hash.replace(/^#/, '')).trim()

/** wa.me opens WhatsApp on this phone with the message ready; no number lets the person pick the chat. */
export const waLink = (phone: string, text: string) => `https://wa.me/${phone ? `91${phone.replace(/\D/g, '').slice(-10)}` : ''}?text=${encodeURIComponent(text)}`
