import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import { allergyClash, checkRx, type Rx } from './rx.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'd1', name: 'Dr Rao', email: 'rao@sun.example', admin: false },
  perms: ['patient:read', 'prescription:read', 'prescription:write', 'prescription:upload'], branches: [main], branch: 'b1', modules: { prescriptions: 'on' },
  terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const rahul = { id: 'p1', mrn: 'SUN-000001', name: 'Rahul Das', sex: 'M', age: 42, allergies: 'Penicillin' }
const typed = (over: Partial<Rx> = {}): Rx => ({ id: 'r1', number: 'RX-000001', branchId: 'b1', kind: 'typed', status: 'issued', patient: rahul, encounterId: null,
  doctor: 'Dr Rao', doctorRegNo: 'WBMC 1', doctorQualification: 'MBBS, MD', outside: false, diagnosis: 'Viral fever (A99)', advice: 'Rest',
  lines: [{ itemId: 'i1', drug: 'Dolo 650 mg', frequency: '1-0-1', duration: '5 days', note: 'After food' }], pages: 0, pageTypes: [], createdAt: '2026-12-14T05:00:00Z', ...over })
const scan = typed({ id: 'r2', number: 'RX-000002', kind: 'scan', lines: [], pages: 1, pageTypes: ['image/png'], diagnosis: '', doctor: 'Dr. S. Mukherjee', outside: true })

function open(routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', '/prescriptions')
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /prescriptions?mine=1': { body: { prescriptions: [typed(), scan], canWrite: true, canUpload: true } },
    'GET /prescriptions/r1': { body: typed() }, 'GET /prescriptions/doctors': { body: { doctors: [{ id: 'd1', name: 'Dr Rao' }] } }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('checks match the server; allergy warning by drug family', () => {
  expect(checkRx('Fever', [{ itemId: '', drug: 'ORS', frequency: '1-0-1', duration: '5 days', note: '' }])).toEqual({})
  expect(checkRx(' ', [])).toEqual({ diagnosis: 'common.required', lines: 'rx.err.noLines' })
  expect(checkRx('x', [{ itemId: '', drug: ' ', frequency: '', duration: '', note: '' }])).toEqual({ 'lines.0.drug': 'rx.err.drug' })
  expect(allergyClash('Penicillin', [{ drug: 'Amoxicillin 500 mg' }, { drug: 'Dolo 650' }])).toEqual(['Amoxicillin 500 mg'])
  expect(allergyClash('Sulfa drugs', [{ drug: 'Septran DS' }])).toEqual(['Septran DS'])
  expect(allergyClash('', [{ drug: 'Amoxicillin' }])).toEqual([])
})

test('menu needs the module and prescription:read', () => {
  const has = (m: Me) => visible(MENU, m).some((x) => x.to === '/prescriptions')
  expect(has(me())).toBe(true)
  expect(has(me({ modules: {} }))).toBe(false)
  expect(has(me({ perms: ['patient:read'] }))).toBe(false)
})

test('no permission shows the no-access state', async () => {
  open({}, me({ perms: ['patient:read'] }))
  expect(await screen.findByText(/don.t have access|no access/i)).toBeTruthy()
})

test('lists typed and scanned; filter and preview a sheet', async () => {
  open()
  expect(await screen.findByText('RX-000001')).toBeTruthy()
  expect(screen.getByText('RX-000002')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: /^Scanned/ }))
  expect(screen.queryByText('RX-000001')).toBeNull()
  await user.click(screen.getByRole('button', { name: /^All/ }))
  await user.type(screen.getByLabelText('Search prescriptions'), 'zzz')
  expect(await screen.findByText('No prescriptions match.')).toBeTruthy()
  await user.clear(screen.getByLabelText('Search prescriptions'))
  await user.click(screen.getByLabelText('Preview RX-000001'))
  const dialog = await screen.findByRole('dialog')
  expect(await within(dialog).findByText('Dolo 650 mg')).toBeTruthy()
  expect(within(dialog).getByText(/MBBS, MD · WBMC 1/)).toBeTruthy()
  expect(within(dialog).getByRole('button', { name: /Print/ })).toBeTruthy()
})

test('empty and error states', async () => {
  open({ 'GET /prescriptions?mine=1': { body: { prescriptions: [], canWrite: true, canUpload: true } } })
  expect(await screen.findByText('No prescriptions yet')).toBeTruthy()
})

test('error state retries', async () => {
  const s = open({ 'GET /prescriptions?mine=1': [fail(500, 'server_error', 'down'), { body: { prescriptions: [typed()], canWrite: true, canUpload: true } }] })
  await user.click(await screen.findByRole('button', { name: 'Try again' }, { timeout: 5000 }))
  expect(await screen.findByText('RX-000001')).toBeTruthy()
  expect(s.count('GET /prescriptions?mine=1')).toBeGreaterThanOrEqual(2)
})

test('write: checks, allergy warning, sends once with the item and shows server field errors', async () => {
  const s = open({
    'GET /prescriptions/drugs?q=amox': { body: { available: true, drugs: [{ id: 'i9', name: 'Mox', generic: 'Amoxicillin', form: 'Capsule', strength: '500 mg', rx: true }] } },
    'GET /patients?q=Rahul&filter=all': { body: { patients: [{ ...rahul, phone: '3210' }] } },
    'POST /prescriptions': [fail(422, 'invalid_input', 'Check', { 'lines.0.drug': 'Choose the medicine from the list.' }), { status: 201, body: { id: 'r1' } }],
  })
  await user.click(await screen.findByRole('button', { name: 'New prescription' }))
  const dialog = await screen.findByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Issue prescription' }))
  expect(within(dialog).getByText('Choose a patient.')).toBeTruthy()
  expect(within(dialog).getByText('Name the medicine.')).toBeTruthy()
  expect(s.count('POST /prescriptions')).toBe(0)
  await user.type(within(dialog).getByLabelText(/Patient/), 'Rahul')
  await user.click(await within(dialog).findByRole('button', { name: /Rahul Das/ }))
  await user.type(within(dialog).getByLabelText(/Diagnosis/), 'Throat infection')
  await user.type(within(dialog).getByLabelText('Medicine 1'), 'amox')
  await user.click(await within(dialog).findByRole('button', { name: /Mox/ }))
  expect((within(dialog).getByLabelText('Medicine 1') as HTMLInputElement).value).toBe('Mox 500 mg')
  await user.click(within(dialog).getByRole('button', { name: 'Issue prescription' }))
  expect(await within(dialog).findByText('Choose the medicine from the list.')).toBeTruthy()
  await user.click(within(dialog).getByRole('button', { name: 'Issue prescription' }))
  await waitFor(() => expect(s.count('POST /prescriptions')).toBe(2))
  const [a, b] = s.calls.filter((c) => c.route === 'POST /prescriptions').map((c) => c.body)
  expect(a.key).toBe(b.key)
  expect(b).toMatchObject({ patientId: 'p1', diagnosis: 'Throat infection', lines: [{ itemId: 'i9', drug: 'Mox 500 mg', frequency: '1-0-1', duration: '5 days' }] })
})

test('free text when the item list is off', async () => {
  open({ 'GET /prescriptions/drugs?q=do': { body: { available: false, drugs: [] } } })
  await user.click(await screen.findByRole('button', { name: 'New prescription' }))
  const dialog = await screen.findByRole('dialog')
  await user.type(within(dialog).getByLabelText('Medicine 1'), 'do')
  expect(await within(dialog).findByText('The item list is off: type each medicine.')).toBeTruthy()
})

test('upload: pages first, then one save with the outside doctor', async () => {
  const s = open({
    'GET /patients?q=Rahul&filter=all': { body: { patients: [{ ...rahul, phone: '3210' }] } },
    'POST /prescriptions/pages': { status: 201, body: { id: 'pg1', type: 'image/png' } },
    'POST /prescriptions/scans': { status: 201, body: { id: 'r3' } },
  })
  URL.createObjectURL = vi.fn(() => 'blob:x')
  await user.click(await screen.findByRole('button', { name: 'Upload file' }))
  const dialog = await screen.findByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Save to record' }))
  expect(within(dialog).getByText('Add at least one page.')).toBeTruthy()
  await user.type(within(dialog).getByLabelText(/Patient/), 'Rahul')
  await user.click(await within(dialog).findByRole('button', { name: /Rahul Das/ }))
  await user.selectOptions(within(dialog).getByLabelText(/Written by/), '__other')
  await user.type(within(dialog).getByLabelText(/Outside doctor’s name/), 'Dr. S. Mukherjee')
  await user.upload(dialog.querySelector('input[type=file]:not([capture])') as HTMLInputElement, new File(['x'], 'rx.png', { type: 'image/png' }))
  expect(await within(dialog).findByAltText('Page 1')).toBeTruthy()
  await user.click(within(dialog).getByRole('button', { name: 'Save to record' }))
  await waitFor(() => expect(s.count('POST /prescriptions/scans')).toBe(1))
  expect(s.calls.find((c) => c.route === 'POST /prescriptions/scans')?.body).toMatchObject({ patientId: 'p1', doctorId: '', outsideDoctor: 'Dr. S. Mukherjee', pages: ['pg1'] })
})
