import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import { bpHigh, checkVitals, type Encounter, type Today } from './consult.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'd1', name: 'Dr Rao', email: 'rao@sun.example', admin: false }, perms: ['encounter:read', 'encounter:write'],
  branches: [main], branch: 'b1', modules: { emr: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const rahul = { id: 'p1', mrn: 'SUN-000001', name: 'Rahul Das', sex: 'M', age: 42, allergies: 'Penicillin' }
const visit = (over = {}) => ({ appointmentId: 'a1', patient: rahul, doctorId: 'd1', doctor: 'Dr Rao', startsAt: '2026-12-14T04:30:00Z', token: 1, status: 'with_doctor', encounter: null, ...over })
const today = (v = [visit()]): Today => ({ visits: v as Today['visits'], me: 'd1', canWrite: true })
const enc = (over: Partial<Encounter> = {}): Encounter => ({
  id: 'e1', appointmentId: 'a1', branchId: 'b1', status: 'open', rev: 1, version: 0, patient: rahul, doctor: 'Dr Rao',
  vitals: { bp: '', pulse: '', temp: '', spo2: '', weight: '' }, notes: { complaint: '', history: '', exam: '', plan: '' }, diagnoses: [],
  signedAt: null, signedBy: '', addenda: [], past: [], canEdit: true, canAddendum: false, createdAt: '2026-12-14T04:35:00Z', ...over })

function open(routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', '/consult')
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /encounters/today?mine=1': { body: today([visit({ encounter: { id: 'e1', status: 'open' } })]) }, 'GET /encounters/e1': { body: enc() }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('vitals checks match the server; high BP note', () => {
  expect(checkVitals({ bp: '120/80', pulse: '72', temp: '98.6', spo2: '98', weight: '70.5' })).toEqual({})
  expect(checkVitals({ bp: '', pulse: '', temp: '', spo2: '', weight: '' })).toEqual({})
  expect(checkVitals({ bp: '80/120', pulse: '72.5', temp: '120', spo2: '101', weight: '0' })).toEqual({
    'vitals.bp': 'consult.err.bp', 'vitals.pulse': 'consult.err.pulse', 'vitals.temp': 'consult.err.temp', 'vitals.spo2': 'consult.err.spo2', 'vitals.weight': 'consult.err.weight' })
  expect(bpHigh('150/95')).toBe(true)
  expect(bpHigh('120/80')).toBe(false)
})

test('menu: consultations need encounter:read and the emr module', () => {
  const at = (perms: string[], modules: Me['modules'] = { emr: 'on' }) => visible(MENU, { ...me(), perms, modules }).map((e) => e.to)
  expect(at(['encounter:read'])).toEqual(['/', '/consult'])
  expect(at(['encounter:read'], {})).toEqual(['/'])
  expect(ADMIN_PERMS).toContain('encounter:write')
})

test('no access without encounter:read', async () => {
  open({}, me({ perms: [] }))
  await screen.findByText('No access')
})

test('start a consultation for a called patient; one still waiting needs calling first', async () => {
  const s = open({
    'GET /encounters/today?mine=1': [{ body: today([visit(), visit({ appointmentId: 'a2', patient: { ...rahul, id: 'p2', name: 'Asha Sen', sex: 'F' }, status: 'checked_in', token: 2 })]) },
      { body: today([visit({ encounter: { id: 'e1', status: 'open' } })]) }],
    'POST /encounters': { status: 201, body: { id: 'e1' } },
  })
  await user.click(await screen.findByText('Start consultation'))
  expect(s.calls.find((c) => c.route === 'POST /encounters')?.body).toEqual({ appointmentId: 'a1' })
  expect(await screen.findByText('Allergy: Penicillin')).toBeTruthy()
})

test('draft: vitals checked before sending, then saved with rev and diagnoses', async () => {
  const s = open({
    'GET /icd10?q=hyper': { body: { codes: [{ code: 'I10', title: 'Essential (primary) hypertension' }] } },
    'PUT /encounters/e1': { body: { rev: 2 } },
  })
  const bp = await screen.findByPlaceholderText('120/80')
  await user.type(bp, 'high')
  await user.click(screen.getByText('Save draft'))
  expect(await screen.findByText('Write it as systolic/diastolic, e.g. 120/80.')).toBeTruthy()
  expect(s.calls.some((c) => c.route === 'PUT /encounters/e1')).toBe(false)
  await user.clear(bp)
  await user.type(bp, '150/95')
  expect(screen.getByText(/BP 150\/95 is above target/)).toBeTruthy()
  await user.type(screen.getByLabelText('Search ICD-10 code or name'), 'hyper')
  await user.click(await screen.findByText('Essential (primary) hypertension'))
  await user.type(screen.getByLabelText('Chief complaint'), 'Headache')
  await user.click(screen.getByText('Save draft'))
  await waitFor(() => expect(s.calls.find((c) => c.route === 'PUT /encounters/e1')?.body).toEqual({
    rev: 1, vitals: { bp: '150/95', pulse: '', temp: '', spo2: '', weight: '' }, notes: { complaint: 'Headache', history: '', exam: '', plan: '' },
    diagnoses: [{ code: 'I10', kind: 'provisional' }] }))
})

test('sign needs a diagnosis, asks to confirm, and a stale save shows the message', async () => {
  const s = open({
    'GET /encounters/e1': { body: enc({ diagnoses: [{ code: 'I10', title: 'Essential (primary) hypertension', kind: 'provisional' }] }) },
    'POST /encounters/e1/sign': [fail(409, 'stale', 'This consultation was saved elsewhere meanwhile. Reload and try again.'), { body: { version: 1 } }],
  })
  await user.click(await screen.findByText('Sign & complete'))
  const dialog = await screen.findByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Sign & complete' }))
  expect(await within(dialog).findByText('This consultation was saved elsewhere meanwhile. Reload and try again.')).toBeTruthy()
  await user.click(within(dialog).getByRole('button', { name: 'Sign & complete' }))
  await waitFor(() => expect(s.calls.filter((c) => c.route === 'POST /encounters/e1/sign')).toHaveLength(2))
})

test('signed: read-only, version history, addendum sent once with a key', async () => {
  const signed = enc({ status: 'signed', version: 1, canEdit: false, canAddendum: true, signedAt: '2026-12-14T05:00:00Z', signedBy: 'Dr Rao',
    vitals: { bp: '150/95', pulse: '82', temp: '', spo2: '', weight: '' }, diagnoses: [{ code: 'I10', title: 'Essential (primary) hypertension', kind: 'provisional' }] })
  const s = open({ 'GET /encounters/e1': { body: signed }, 'POST /encounters/e1/addenda': { status: 201, body: { version: 2 } } })
  expect(await screen.findByText('Signed · v1')).toBeTruthy()
  expect((screen.getByPlaceholderText('120/80') as HTMLInputElement).disabled).toBe(true)
  expect(screen.queryByText('Save draft')).toBeNull()
  expect(screen.queryByLabelText('Remove I10')).toBeNull()
  await user.click(screen.getByText('Add addendum'))
  const dialog = await screen.findByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Add addendum' }))
  expect(within(dialog).getByText('This is required.')).toBeTruthy()
  await user.type(within(dialog).getByLabelText(/^Addendum/), 'Dose adjusted')
  await user.click(within(dialog).getByRole('button', { name: 'Add addendum' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  const sent = s.calls.filter((c) => c.route === 'POST /encounters/e1/addenda')
  expect(sent).toHaveLength(1)
  expect(sent[0].body.body).toBe('Dose adjusted')
  expect(sent[0].body.key).toMatch(/^[0-9a-f-]{36}$/)
})

test('another doctor reads only; empty and failed states', async () => {
  open({
    'GET /encounters/today?mine=1': [fail(500, 'server_error'), { body: today([visit({ encounter: { id: 'e1', status: 'open' } })]) }],
    'GET /encounters/e1': { body: enc({ canEdit: false, doctor: 'Dr Sen' }) },
  })
  await user.click(await screen.findByText('Try again'))
  expect(await screen.findByText('Only Dr Sen can write this consultation. You are reading it.')).toBeTruthy()
})

test('nobody checked in yet', async () => {
  open({ 'GET /encounters/today?mine=1': { body: today([]) } })
  expect(await screen.findByText('No encounters')).toBeTruthy()
})

test('order lab tests from the consultation: the visit’s tests listed, the order carries the encounter', async () => {
  const labItem = { id: 'x1', orderId: 'o1', number: 'LAB-000001', priority: 'routine', patient: rahul, encounterId: 'e1', code: 'TSH', name: 'Thyroid TSH', section: 'Biochemistry',
    sample: 'serum', status: 'ordered', sampleNumber: '', collectedAt: null, orderedBy: 'Dr Rao', outside: false, note: '', orderedAt: '', updatedAt: '', cancelReason: '' }
  const s = open({
    'GET /lab/orders?encounter=e1': { body: { items: [labItem] } },
    'GET /lab/tests': { body: { tests: [{ id: 't1', code: 'CBC', name: 'Complete Blood Count', section: 'Haematology', sample: 'blood', pricePaise: 0, priced: true }] } },
    'POST /lab/orders': { status: 201, body: { id: 'o2', number: 'LAB-000002' } },
  }, me({ perms: ['encounter:read', 'encounter:write', 'lab:order', 'lab:read'], modules: { emr: 'on', lab: 'on' } }))
  expect(await screen.findByText('Thyroid TSH')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'Order lab test' }))
  const dialog = screen.getByRole('dialog')
  expect(within(dialog).queryByText('Asked by')).toBeNull()
  await user.click(await within(dialog).findByRole('checkbox'))
  await user.selectOptions(within(dialog).getByLabelText(/^Priority/), 'urgent')
  await user.click(within(dialog).getByRole('button', { name: 'Place order' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(s.calls.find((c) => c.route === 'POST /lab/orders')?.body).toMatchObject({ patientId: 'p1', encounterId: 'e1', tests: ['t1'], priority: 'urgent', doctorId: '', outsideDoctor: '' })
})

test('no lab module: no lab button in the consultation', async () => {
  open({}, me({ perms: ['encounter:read', 'encounter:write', 'lab:order', 'lab:read'] }))
  await screen.findByText('Allergy: Penicillin')
  expect(screen.queryByRole('button', { name: 'Order lab test' })).toBeNull()
})

test('order imaging from the consultation: the order carries the encounter, the visit’s studies are listed', async () => {
  const st = { id: 's1', number: 'RAD-000001', patient: rahul, encounterId: 'e1', modality: 'xray', study: 'Chest PA', contrast: false, priority: 'routine', slotAt: '2026-12-14T10:30:00Z',
    room: '', note: '', status: 'scheduled', orderedBy: 'Dr Rao', outside: false, cancelReason: '', orderedAt: '', updatedAt: '', critical: false, version: 0 }
  const s = open({
    'GET /radiology/orders?encounter=e1': { body: { orders: [st] } },
    'GET /radiology/form': { body: { services: [], doctors: [], billing: false, rooms: { xray: 'X-Ray room', ct: '', mri: '', usg: '', other: '' } } },
    'POST /radiology/orders': { status: 201, body: { id: 's2', number: 'RAD-000002' } },
  }, me({ perms: ['encounter:read', 'encounter:write', 'rad:order', 'rad:read'], modules: { emr: 'on', radiology: 'on' } }))
  expect(await screen.findByText('Imaging of this visit')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'Order imaging' }))
  const dialog = screen.getByRole('dialog')
  expect(within(dialog).queryByText('Asked by')).toBeNull()
  await user.type(await within(dialog).findByLabelText(/^Body part/), 'Knee AP')
  await user.click(within(dialog).getByRole('button', { name: 'Schedule' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(s.calls.find((c) => c.route === 'POST /radiology/orders')?.body).toMatchObject({ patientId: 'p1', encounterId: 'e1', study: 'Knee AP', tariffId: '' })
})
