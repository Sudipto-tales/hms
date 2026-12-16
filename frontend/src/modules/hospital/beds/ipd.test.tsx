import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import type { Board, Ward } from './beds.ts'
import { checkSummary, needsSummary, stayDays, type Admission, type AdmissionDetail } from './ipd.ts'
import { byPriority, checkRegister, triKey, type ERBoard, type Visit } from '../emergency/er.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main], branch: 'b1',
  modules: { ipd: 'on', emergency: 'on', patients: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const bed = (code: string, status = 'available') => ({ id: `bed-${code}`, code, status, blockReason: '', active: true })
const wardB = { id: 'w1', name: 'Ward B', kind: 'general', floor: '', tariffId: 't1', pricePaise: 150000, active: true, beds: [bed('B-1'), bed('B-2', 'occupied')] } as Ward
const icu = { id: 'w2', name: 'ICU', kind: 'icu', floor: '', tariffId: 't2', pricePaise: 600000, active: true, beds: [bed('ICU-1')] } as Ward
const board: Board = { branch: main, wards: [wardB, icu], kinds: ['general', 'icu'], canSetUp: true, canBoard: true }
const rahul = { id: 'p1', mrn: 'SUN-000001', name: 'Rahul Das', sex: 'M', age: 42, allergies: '', temporary: false }
const adm: Admission = { id: 'a1', number: 'IP-000001', patient: rahul, bedId: 'bed-B-2', bed: 'B-2', ward: 'Ward B', doctorId: 'd1', doctor: 'Dr Rao', reason: 'Pneumonia',
  status: 'admitted', dischargeKind: null, admittedAt: '2026-12-10T04:30:00Z', advisedAt: null, dischargedAt: null, days: 4, version: 1 }
const doctors = [{ id: 'd1', name: 'Dr Rao', specialty: 'General Medicine' }]
const list = { branch: main, admitted: [adm], discharged: [], doctors, canSign: true }
const detail = (over: Partial<AdmissionDetail> = {}): AdmissionDetail => ({ admission: adm, stays: [{ bed: 'B-2', ward: 'Ward B', from: adm.admittedAt, to: null, reason: 'Admitted' }],
  bedDays: [{ day: '2026-12-10', ward: 'Ward B', pricePaise: 150000 }, { day: '2026-12-11', ward: 'Ward B', pricePaise: 150000 }], bedTotalPaise: 300000,
  summary: null, versions: 0, canSign: true, letterhead: { LegalName: 'Sun Hospital Pvt Ltd', RegNo: '', Phone: '', Email: '', Address: 'Kolkata' }, ...over })

function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /beds': { body: board }, 'GET /admissions?branch=b1': { body: list }, 'GET /admissions/a1': { body: detail() }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('rules match the server', () => {
  expect(checkSummary({ diagnosis: ' ', changeReason: '' }, 0)).toEqual({ diagnosis: 'dis.err.diagnosis' })
  expect(checkSummary({ diagnosis: 'Pneumonia', changeReason: 'x' }, 1)).toEqual({ changeReason: 'dis.err.reason' })
  expect(checkSummary({ diagnosis: 'Pneumonia', changeReason: '' }, 0)).toEqual({})
  expect([needsSummary('recovered'), needsSummary('referred'), needsSummary('lama'), needsSummary('died')]).toEqual([true, true, false, false])
  expect(stayDays('2026-12-10T04:30:00Z', '2026-12-10T12:00:00Z')).toBe(1)
  expect(stayDays('2026-12-10T04:30:00Z', '2026-12-13T05:00:00Z')).toBe(3)
  // 20:00 UTC on the 10th is already the 11th in India.
  expect(stayDays('2026-12-10T20:00:00Z', '2026-12-12T05:00:00Z')).toBe(1)
  expect(checkRegister({ complaint: 'a', age: '300', known: false, patientId: '' })).toEqual({ complaint: 'er.err.complaint', age: 'er.err.age' })
  expect(checkRegister({ complaint: 'Fall', age: '', known: false, patientId: '' })).toEqual({})
  expect(checkRegister({ complaint: 'Fall', age: '', known: true, patientId: '' })).toEqual({ patientId: 'er.err.patient' })
  const v = (triage: number, at: string) => ({ triage, arrivedAt: at }) as Visit
  expect([v(3, '09:00'), v(1, '10:00'), v(3, '08:00')].sort(byPriority).map((x) => `${x.triage}@${x.arrivedAt}`)).toEqual(['1@10:00', '3@08:00', '3@09:00'])
  expect([triKey(1), triKey('5'), triKey(9)]).toEqual(['er.tri.p1', 'er.tri.p5', 'er.tri.p5'])
})

test('menu: emergency needs its module and emergency:manage', () => {
  const at = (perms: string[], modules: Me['modules']) => visible(MENU, { ...me(), user: { ...me().user, admin: false }, perms, modules }).map((e) => e.to)
  expect(at(['emergency:manage'], { emergency: 'on' })).toContain('/emergency')
  expect(at(['emergency:manage'], {})).not.toContain('/emergency')
  expect(at(['bed:manage'], { emergency: 'on' })).not.toContain('/emergency')
})

test('board shows who is in a bed; admit sends once with the chosen bed', async () => {
  let release = () => {}
  const s = open('/beds', { 'POST /admissions': () => new Promise((r) => { release = () => r({ status: 201, body: { id: 'a2', number: 'IP-000002' } }) }),
    'GET /patients?q=Amit&filter=all': { body: { patients: [{ id: 'p2', mrn: 'SUN-000002', name: 'Amit Sen', sex: 'M', age: 30, phone: '1234' }] } } })
  expect(await screen.findByText('Rahul')).toBeTruthy()
  await user.click(screen.getByText('B-1'))
  await user.click(await screen.findByRole('button', { name: 'Admit here' }))
  const form = await screen.findByRole('dialog', { name: 'Admit patient' })
  const ok = within(form).getByRole('button', { name: 'Admit' })
  await user.click(ok)
  expect(within(form).getByText('Choose the patient.')).toBeTruthy()
  expect(within(form).getByText('Say why they are admitted.')).toBeTruthy()
  await user.type(within(form).getByRole('searchbox'), 'Amit')
  await user.click(await within(form).findByText('Amit Sen'))
  await user.type(within(form).getByLabelText(/Reason for admission/), 'Dengue')
  await user.click(ok)
  await user.click(ok)
  release()
  await waitFor(() => expect(s.count('POST /admissions')).toBe(1))
  const sent = s.calls.find((c) => c.route === 'POST /admissions')!.body
  expect(sent).toMatchObject({ patientId: 'p2', bedId: 'bed-B-1', doctorId: 'd1', reason: 'Dengue', erVisitId: '' })
  expect(sent.key).toMatch(/^[0-9a-f-]{36}$/)
})

test('occupied bed: stay details; discharge home waits for a signed summary', async () => {
  const s = open('/beds', { 'POST /admissions/a1/summary': { status: 201, body: { version: 1 } } })
  await user.click(await screen.findByText('Rahul'))
  const view = await screen.findByRole('dialog', { name: /B-2 · Ward B/ })
  expect(within(view).getByText('₹3,000')).toBeTruthy()
  await user.click(within(view).getByRole('button', { name: 'Discharge' }))
  const dis = await screen.findByRole('dialog', { name: /Discharge Rahul Das/ })
  expect(within(dis).getByText(/needs a signed discharge summary/)).toBeTruthy()
  await user.click(within(dis).getByRole('button', { name: 'Discharge' }))
  expect(s.count('POST /admissions/a1/discharge')).toBe(0)
  await user.click(within(dis).getByRole('button', { name: 'Write summary' }))
  const sum = await screen.findByRole('dialog', { name: 'Discharge summary' })
  await user.click(within(sum).getByRole('button', { name: 'Sign summary' }))
  await waitFor(() => expect(s.count('POST /admissions/a1/summary')).toBe(1))
  expect(s.calls.find((c) => c.route === 'POST /admissions/a1/summary')!.body).toMatchObject({ diagnosis: 'Pneumonia', versions: 0 })
})

test('discharge against advice goes without a summary and shows a stale error', async () => {
  const s = open('/beds', { 'POST /admissions/a1/discharge': [fail(409, 'stale', 'Someone else changed this meanwhile.'), { body: { saved: true, noPrice: ['ICU'] } }] })
  await user.click(await screen.findByText('Rahul'))
  await user.click(within(await screen.findByRole('dialog', { name: /B-2/ })).getByRole('button', { name: 'Discharge' }))
  const dis = await screen.findByRole('dialog', { name: /Discharge Rahul Das/ })
  await user.selectOptions(within(dis).getByLabelText('Discharge type'), 'lama')
  await user.click(within(dis).getByRole('button', { name: 'Discharge' }))
  expect(await within(dis).findByText('Someone else changed this meanwhile.')).toBeTruthy()
  await user.click(within(dis).getByRole('button', { name: 'Discharge' }))
  await waitFor(() => expect(s.count('POST /admissions/a1/discharge')).toBe(2))
  expect(s.calls.filter((c) => c.route === 'POST /admissions/a1/discharge').at(-1)!.body).toEqual({ kind: 'lama', version: 1 })
  expect(await screen.findByText('Some bed-days weren’t charged: no price')).toBeTruthy()
})

test('printed summary lists bed-days per ward', async () => {
  const signed = { version: 2, diagnosis: 'Pneumonia', course: 'IV antibiotics', procedures: '', condition: 'Stable', medications: '', advice: 'Rest', followUp: '',
    changeReason: 'X-ray report', signedBy: 'Dr Rao', signedAt: '2026-12-12T06:00:00Z' }
  open('/beds', { 'GET /admissions/a1': { body: detail({ summary: signed, versions: 2 }) } })
  await user.click(await screen.findByText('Rahul'))
  await user.click(within(await screen.findByRole('dialog', { name: /B-2/ })).getByRole('button', { name: 'Print summary' }))
  const sheet = await screen.findByRole('dialog', { name: /Discharge summary/ })
  expect(within(sheet).getByText('Sun Hospital Pvt Ltd')).toBeTruthy()
  expect(within(sheet).getByText('(amended, version 2)')).toBeTruthy()
  expect(within(sheet).getByText('2 days')).toBeTruthy()
})

const visit = (over: Partial<Visit> = {}): Visit => ({ id: 'v1', number: 'ER-000001', patient: { ...rahul, id: 't1', mrn: 'SUN-000009', name: 'Unknown male (~30)', temporary: true },
  arrival: 'ambulance', triage: 1, complaint: 'Road accident', vitals: 'BP 90/60', mlc: true, status: 'waiting', bayId: null, bay: '', doctorId: null, doctor: '', note: '',
  arrivedAt: '2026-12-14T05:00:00Z', closedAt: null, ...over })
const er = (over: Partial<ERBoard> = {}): ERBoard => ({ branch: main, active: [visit(), visit({ id: 'v2', number: 'ER-000002', triage: 4, mlc: false, complaint: 'Sprain',
  patient: { ...rahul, id: 'p3', name: 'Sita Roy', sex: 'F', temporary: false }, status: 'treating', bayId: 'bay1', bay: 'Bay 1', doctorId: 'd1', doctor: 'Dr Rao' })],
  closed: [], bays: [{ id: 'bay1', name: 'Bay 1', active: true }, { id: 'bay2', name: 'Bay 2', active: true }], doctors, oncallId: 'd1', oncall: 'Dr Rao',
  doorToDoctorMin: 7, canAdmit: true, canRegister: true, canMerge: true, ...over })

test('emergency board: priority order, bays, quick registration of an unknown patient alerts on-call', async () => {
  const s = open('/emergency', { 'GET /er?branch=b1': [fail(500, 'x'), { body: er() }], 'POST /er': { status: 201, body: { id: 'v3', number: 'ER-000003', alerted: true } } })
  await user.click(await screen.findByText('Try again'))
  const rows = (await screen.findAllByText(/^P[1-5]$/)).map((x) => x.textContent)
  expect(rows).toEqual(['P1', 'P4'])
  expect(screen.getByText('2 active cases')).toBeTruthy()
  expect(screen.getByText('7 min')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: /Quick registration/ }))
  const form = await screen.findByRole('dialog', { name: 'Quick emergency registration' })
  await user.selectOptions(within(form).getByLabelText('Triage level'), '2')
  expect(within(form).getByText(/Dr Rao \(on call\) gets an alert/)).toBeTruthy()
  await user.click(within(form).getByRole('button', { name: 'Register & triage' }))
  expect(within(form).getByText('Enter the chief complaint.')).toBeTruthy()
  await user.type(within(form).getByLabelText(/Chief complaint/), 'Chest pain')
  await user.click(within(form).getByRole('button', { name: 'Register & triage' }))
  await waitFor(() => expect(s.count('POST /er')).toBe(1))
  expect(s.calls.find((c) => c.route === 'POST /er')!.body).toMatchObject({ branchId: 'b1', name: '', sex: 'M', age: 30, triage: 2, complaint: 'Chest pain', arrival: 'walk_in', mlc: false })
  expect(await screen.findByText('On-call doctor alerted')).toBeTruthy()
})

test('emergency: assign takes only a free bay; a referral needs a note', async () => {
  const s = open('/emergency', { 'GET /er?branch=b1': { body: er() }, 'POST /er/v1/assign': { body: { saved: true } }, 'POST /er/v2/close': { body: { saved: true } } })
  await user.click(await screen.findByRole('button', { name: 'Assign bay' }))
  const a = await screen.findByRole('dialog', { name: /Assign Unknown male/ })
  expect(within(a).getAllByRole('option').map((o) => o.textContent)).toContain('Bay 2')
  expect(within(a).queryByRole('option', { name: 'Bay 1' })).toBeNull()
  await user.click(within(a).getByRole('button', { name: 'Assign bay' }))
  await waitFor(() => expect(s.calls.find((c) => c.route === 'POST /er/v1/assign')?.body).toEqual({ bayId: 'bay2', doctorId: 'd1' }))
  await user.click(screen.getAllByRole('button', { name: 'Discharge' })[0])
  const out = await screen.findByRole('dialog', { name: /Close Sita Roy/ })
  await user.selectOptions(within(out).getByLabelText('Outcome'), 'referred')
  await user.click(within(out).getByRole('button', { name: 'Discharge' }))
  expect(within(out).getByText('Say where they were referred.')).toBeTruthy()
  expect(s.count('POST /er/v2/close')).toBe(0)
  await user.type(within(out).getByLabelText(/Note/), 'SSKM')
  await user.click(within(out).getByRole('button', { name: 'Discharge' }))
  await waitFor(() => expect(s.calls.find((c) => c.route === 'POST /er/v2/close')?.body).toEqual({ outcome: 'referred', note: 'SSKM' }))
})

test('emergency without permission shows no access', async () => {
  open('/emergency', {}, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: ['bed:manage'] }))
  await screen.findByText('No access')
})

test('items used from the bed board go to that patient, from that ward’s stock', async () => {
  const place = { branchId: 'b1', branch: 'Main', active: true, can: ['item:use'] }
  const s = open('/beds', {
    'GET /department/usages?patient=p1': { body: { usages: [{ id: 'x1', number: 'USE-000001', placeId: 's2', patientId: 'p1', patient: 'Rahul Das', mrn: rahul.mrn, note: '', by: 'Mita', at: '2026-12-11T07:00:00Z',
      reversed: false, reverseReason: '', lines: [{ item: 'Gauze', unit: 'piece', qty: 3, chargePaise: 900 }] }] } },
    'GET /department/places': { body: { places: [{ ...place, id: 's1', name: 'ICU', kind: 'ward' }, { ...place, id: 's2', name: 'ward b', kind: 'ward' }] } },
    'GET /department/shelf?place=s2&q=glo': { body: { items: [{ id: 'i1', code: 'GLOVE', name: 'Gloves', strength: '', baseUnit: 'piece', units: [], chargeable: true, qty: 20 }] } },
    'POST /department/usages': { status: 201, body: { id: 'x2', number: 'USE-000002', chargedPaise: 1050, unpriced: [] } },
  }, me({ modules: { ipd: 'on', patients: 'on', department_use: 'on' } }))
  await user.click(await screen.findByText('Rahul'))
  expect(await screen.findByText('Gauze × 3')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'Use items' }))
  await user.type(await screen.findByLabelText('Find an item'), 'glo')
  await user.click(await screen.findByRole('button', { name: /Gloves/ }))
  await user.click(screen.getByRole('button', { name: 'Save use' }))
  await waitFor(() => expect(s.calls.find((c) => c.route === 'POST /department/usages')?.body).toMatchObject({ placeId: 's2', patientId: 'p1', lines: [{ itemId: 'i1', qty: 1 }] }))
})
