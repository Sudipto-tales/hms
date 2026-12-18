import type { en } from '../../../i18n/en.ts'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'

export type Topic = keyof (typeof en)['helper']['topics']

/** Where each answer leads, and the words people use for it. Page and permission come from the menu. */
export const TOPICS: Record<Topic, { to?: string; words: string }> = {
  addDoctor: { to: '/staff', words: 'add new doctor physician consultant hire' }, addStaff: { to: '/staff', words: 'add new employee staff user login password nurse reset' }, roles: { to: '/roles', words: 'role permission access allow right' },
  registerPatient: { to: '/patients', words: 'register new patient add mrn registration admission form' }, findPatient: { to: '/patients', words: 'find search look patient record history' }, book: { to: '/appointments', words: 'book appointment slot visit schedule reschedule' },
  queue: { to: '/appointments/queue', words: 'queue token check in call next waiting opd' }, consult: { to: '/consult', words: 'consultation notes diagnosis vitals encounter sign write' }, prescribe: { to: '/prescriptions', words: 'prescription prescribe medicine rx write drug' },
  labOrder: { to: '/lab', words: 'lab test order blood sample report result' }, radiology: { to: '/radiology', words: 'xray x-ray scan ct mri usg ultrasound imaging radiology report' }, bill: { to: '/billing', words: 'bill invoice make create charge payment collect receipt' },
  refund: { to: '/billing', words: 'refund cancel credit note wrong bill return money' }, closeDay: { to: '/billing', words: 'close day end cash count closing' }, paylink: { to: '/payments/links', words: 'payment link online upi send pay' }, report: { to: '/analytics', words: 'export revenue report analytics csv pdf excel sales income month' },
  admit: { to: '/beds', words: 'admit admission bed discharge transfer ward ipd' }, emergency: { to: '/emergency', words: 'emergency casualty triage accident er' }, dispense: { to: '/pharmacy/queue', words: 'dispense pharmacy medicine counter sale sell pos' },
  receive: { to: '/stock', words: 'receive stock grn supplier delivery purchase expiry transfer' }, askItems: { to: '/department', words: 'ask request items store indent department gloves' }, leave: { to: '/me/leave', words: 'apply leave holiday off my vacation sick' },
  approveLeave: { to: '/leave', words: 'approve reject leave request' }, punch: { to: '/me/attendance', words: 'attendance punch in out mark my shift swap' }, payslip: { to: '/me/payslips', words: 'payslip salary slip my pay' }, payroll: { to: '/payroll', words: 'payroll run process salary month publish' },
  prices: { to: '/settings', words: 'price tariff tax gst fee rate change service' }, letterhead: { to: '/settings', words: 'logo address letterhead name hospital details profile' }, audit: { to: '/audit', words: 'audit log who changed history deleted' },
  language: { words: 'language hindi bengali bangla english translate' }, storage: { words: 'download storage drive onedrive dropbox folder file save' },
}

const COMMON = new Set('a an the i do how to my is are of in on for can me what where we you it and or with'.split(' '))
// "doctors" finds "doctor": plurals and short endings are cut the same way on both sides.
const stem = (w: string) => (w.length > 4 ? w.replace(/(ing|es|s|ed)$/, '') : w)
const wordsOf = (s: string) => s.toLowerCase().split(/[^\p{L}\p{M}\p{N}-]+/u).filter((w) => w && !COMMON.has(w)).map(stem)

export type Answer = { topic: Topic; access: 'open' | 'role' | 'off' } | { page: string; label: string }

/** Best matches first. Everything it knows is in this file and the menu: no request, no patient data. */
export function answers(text: string, me: Me, say: (t: Topic) => string[], pageName: (label: (typeof MENU)[number]['label']) => string): Answer[] {
  const asked = wordsOf(text)
  if (!asked.length) return []
  const score = (known: string[]) => asked.reduce((n, w) => n + (known.includes(w) ? 2 : known.some((k) => w.length > 3 && k.startsWith(w)) ? 1 : 0), 0)
  const mine = visible(MENU, me)
  const topics = (Object.keys(TOPICS) as Topic[]).map((topic) => ({ topic, n: Math.max(score(wordsOf(TOPICS[topic].words)), score(wordsOf(say(topic)[0]!)) + 0.5) })).filter((x) => x.n >= 2).sort((a, b) => b.n - a.n)
  if (topics.length) return topics.slice(0, 3).map(({ topic }) => {
    const { to } = TOPICS[topic], entry = MENU.find((e) => e.to === to)
    return { topic, access: !to || mine.some((e) => e.to === to) ? 'open' : entry?.module && !(entry.module in me.modules) ? 'off' : 'role' }
  })
  return mine.map((e) => ({ page: e.to, label: pageName(e.label) })).filter((p) => score(wordsOf(p.label)) > 0).slice(0, 3)
}

/** Questions to start with: the first few this person can act on. */
export const starters = (me: Me) => {
  const mine = new Set(visible(MENU, me).map((e) => e.to))
  return (['addDoctor', 'registerPatient', 'queue', 'bill', 'dispense', 'report', 'receive', 'labOrder', 'approveLeave', 'leave', 'payslip', 'language'] as Topic[]).filter((x) => !TOPICS[x].to || mine.has(TOPICS[x].to)).slice(0, 4)
}
