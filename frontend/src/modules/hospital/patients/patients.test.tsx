import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import { blank, check, formOf, idOk, mobileOk, todayIn, type List, type Patient } from './patients.ts'
import { cardOf, cardUrl, decodeCard } from './card.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main], branch: 'b1',
  modules: { patients: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const row = { id: 'p1', mrn: 'SUN-000001', name: 'Test Patient One', sex: 'M' as const, age: 34, phone: '3210', homeBranchId: 'b1', registered: '2026-12-01T10:00:00Z', insurance: 'Star Health', consent: true }
const list: List = { patients: [row, { ...row, id: 'p2', mrn: 'SUN-000002', name: 'Test Patient Two', sex: 'F', insurance: '', consent: false }], canRegister: true }
const patient: Patient = { id: 'p1', mrn: 'SUN-000001', name: 'Test Patient One', dob: '1990-05-04', age: 36, sex: 'M', blood: 'B+', phone: '+919876543210', address: '1 Test Street',
  allergies: 'Penicillin', chronic: '', homeBranchId: 'b1', registered: '2026-12-01T10:00:00Z', version: 3, idProof: { kind: 'aadhaar', last4: '0123' },
  kin: { name: 'Test Kin', relation: 'Wife', phone: '+919000000001' }, insurance: { payer: 'Star Health', policy: 'SH-1' },
  consents: [{ purpose: 'care', grantedAt: '2026-12-01T10:00:00Z', withdrawnAt: null }], canEdit: true }

const LIST = 'GET /patients?q=&filter=all'
function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    [LIST]: { body: list }, 'GET /patients/counts': { body: { total: 2, thisMonth: 2, insured: 1, noConsent: 1 } }, 'GET /patients/p1': { body: patient }, 'GET /patients/p1/card': { body: { token: 'k1.TOKEN' } }, 'GET /patients/duplicates?phone=9876543210': { body: { matches: [] } }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('checks match the server rules', () => {
  expect(mobileOk('98765 43210')).toBe(true)
  expect(mobileOk('+91-9876543210')).toBe(true)
  expect(mobileOk('5876543210')).toBe(false)
  expect(idOk('aadhaar', '2345 6789 0123')).toBe(true)
  expect(idOk('aadhaar', '1345 6789 0123')).toBe(false)
  expect(idOk('voter', 'abc1234567')).toBe(true)
  expect(idOk('passport', 'A123456')).toBe(false)
  const today = todayIn(new Date('2026-12-13T20:00:00Z'))
  expect(today).toBe('2026-12-14')
  expect(check(blank, today)).toEqual({ name: 'patients.err.required', phone: 'patients.err.required', sex: 'patients.err.required' })
  expect(check({ ...blank, name: 'A', phone: '12', sex: 'F', dob: '2030-01-01', idType: 'aadhaar', idNumber: '12', kinPhone: '1', policy: 'X' }, today))
    .toEqual({ phone: 'patients.err.phone', dob: 'patients.err.dob', idNumber: 'patients.err.id', kinPhone: 'patients.err.phone', kinName: 'patients.err.kinName', payer: 'patients.err.payer' })
  const f = formOf(patient)
  expect(check(f, today, true)).toEqual({})
  expect(f.idNumber).toBe('')
})

test('menu: patients need patient:read and the module', () => {
  const at = (perms: string[], modules: Me['modules'] = { patients: 'on' }) => visible(MENU, { ...me(), user: { ...me().user, admin: false }, perms, modules }).map((e) => e.to)
  expect(at(['patient:read'])).toEqual(['/', '/patients'])
  expect(at(['patient:create'])).toEqual(['/'])
  expect(at(['patient:read'], {})).toEqual(['/'])
})

test('no access without patient:read, and no register form without patient:create', async () => {
  open('/patients', {}, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: [] }))
  await screen.findByText('No access')
})

test('register page needs patient:create', async () => {
  open('/patients/new', {}, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: ['patient:read'] }))
  await screen.findByText('No access')
})

test('list: failed then rows with masked phones, a consent flag and search', async () => {
  const s = open('/patients', { [LIST]: [fail(500, 'server_error'), { body: list }], 'GET /patients?q=3210&filter=all': { body: { ...list, patients: [row] } } })
  await user.click(await screen.findByText('Try again'))
  expect(await screen.findByText('Test Patient Two')).toBeTruthy()
  expect(screen.getAllByText('•••• 3210')).toHaveLength(2)
  expect(screen.getByText('No consent')).toBeTruthy()
  expect(within(screen.getAllByText('Consent missing')[0].closest('div')!.parentElement!).getByText('1')).toBeTruthy()
  expect(screen.getByRole('link', { name: /Register patient/ }).getAttribute('href')).toBe('/patients/new')
  await user.type(screen.getByRole('searchbox'), '3210')
  await waitFor(() => expect(screen.queryByText('Test Patient Two')).toBeNull())
  expect(s.count('GET /patients?q=3210&filter=all')).toBe(1)
})

test('one letter asks for more', async () => {
  open('/patients', { 'GET /patients?q=a&filter=all': { body: { ...list, patients: [], short: true } } })
  await user.type(await screen.findByRole('searchbox'), 'a')
  await screen.findByText('Type at least 2 letters or digits.')
})

test('empty list', async () => {
  open('/patients', { [LIST]: { body: { ...list, patients: [] } } })
  await screen.findByText('No patients yet. Register the first one.')
})

test('profile: details, and withdrawing consent sends once', async () => {
  let release = () => {}
  const s = open('/patients', { 'DELETE /patients/p1/consents/care': () => new Promise((r) => { release = () => r({ body: { saved: true } }) }) })
  await user.click(await screen.findByText('Test Patient One'))
  const dlg = await screen.findByRole('dialog', { name: /Test Patient One/ })
  await within(dlg).findByText('Aadhaar •••• 0123')
  expect(within(dlg).getAllByText('Penicillin')).toHaveLength(2) // details and the back of the card
  const rows = within(dlg).getAllByRole('button', { name: 'Withdraw' })
  await user.click(rows[0])
  await waitFor(() => expect((rows[0] as HTMLButtonElement).disabled).toBe(true))
  await user.click(rows[0])
  release()
  await waitFor(() => expect(s.count('DELETE /patients/p1/consents/care')).toBe(1))
})

test('register: errors under fields, nothing sent until fixed', async () => {
  const s = open('/patients/new')
  const btn = await screen.findByRole('button', { name: 'Register' })
  await user.click(btn)
  expect(screen.getAllByText('This is required.')).toHaveLength(3)
  expect(screen.getByText('Consent is needed to register.')).toBeTruthy()
  await user.type(screen.getByLabelText(/Mobile number/), '12345')
  await user.click(btn)
  expect(screen.getByText('Enter a 10-digit mobile number.')).toBeTruthy()
  expect(s.count('POST /patients')).toBe(0)
})

test('register: a duplicate keeps the typed data and "Register anyway" sends once with the same key', async () => {
  let release = () => {}
  const s = open('/patients/new', {
    'GET /patients/duplicates?phone=9876543210': { body: { matches: [{ id: 'p1', mrn: 'SUN-000001', name: 'Test Patient One', age: 36, sex: 'M' }] } },
    'POST /patients': [fail(409, 'duplicate', 'This patient may already be registered.'), () => new Promise((r) => { release = () => r({ status: 201, body: { id: 'p9', mrn: 'SUN-000009' } }) })],
  })
  await user.type(await screen.findByLabelText(/Full name/), 'Test Patient One')
  await user.type(screen.getByLabelText(/Mobile number/), '9876543210')
  fireEvent.change(screen.getByLabelText(/^Sex/), { target: { value: 'M' } })
  fireEvent.change(screen.getByLabelText(/ID proof/), { target: { value: 'aadhaar' } })
  await user.type(screen.getByLabelText(/ID number/), '234567890123')
  await user.click(screen.getByLabelText(/accepted the privacy notice/))
  await screen.findByText(/Possible duplicate/)
  await user.click(screen.getByRole('button', { name: 'Register' }))
  const anyway = await screen.findByRole('button', { name: 'Register anyway' })
  expect((screen.getByLabelText(/Full name/) as HTMLInputElement).value).toBe('Test Patient One')
  await user.click(anyway)
  await user.click(anyway)
  release()
  await waitFor(() => expect(s.count('POST /patients')).toBe(2))
  const [first, second] = s.calls.filter((c) => c.route === 'POST /patients').map((c) => c.body)
  expect(second.key).toBe(first.key)
  expect(first.confirmDuplicate).toBe(false)
  expect(second).toMatchObject({ confirmDuplicate: true, name: 'Test Patient One', phone: '9876543210', sex: 'M', idType: 'aadhaar', idNumber: '234567890123', consent: { care: true, share: true, marketing: false } })
  await screen.findByText('Test Patient Two')
})

test('edit: sends the version, a stale save says so and keeps the form', async () => {
  const s = open('/patients/p1/edit', { 'PUT /patients/p1': fail(409, 'stale', 'Someone else changed this record. Reload it and try again.') })
  const name = await screen.findByLabelText(/Full name/)
  expect((name as HTMLInputElement).value).toBe('Test Patient One')
  expect(screen.queryByText('After saving')).toBeNull()
  await user.type(name, ' Jr')
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  await screen.findByText('Someone else changed this record. Reload it and try again.')
  expect((screen.getByLabelText(/Full name/) as HTMLInputElement).value).toBe('Test Patient One Jr')
  expect(s.calls.find((c) => c.route === 'PUT /patients/p1')?.body).toMatchObject({ version: 3, name: 'Test Patient One Jr', idType: 'aadhaar', idNumber: '' })
})

test('card link: details ride in the fragment, the token after "~"', () => {
  const d = cardOf({ ...patient, name: 'Tést Pätient' }, { hospital: 'Sun Hospital', branch: 'Main' })
  expect(d).toMatchObject({ n: 'Tést Pätient', m: 'SUN-000001', ph: '•••• 3210', b: 'B+', al: 'Penicillin', e: 'Test Kin', br: 'Main' })
  const url = cardUrl(d, 'k1.TOKEN', 'https://sun.example')
  expect(url.startsWith('https://sun.example/card#')).toBe(true)
  expect(url).not.toContain('9876543210')
  expect(decodeCard(url.slice(url.indexOf('#')))).toEqual({ card: d, token: 'k1.TOKEN' })
  expect(decodeCard('#nonsense')).toBeNull()
  expect(decodeCard('')).toBeNull()
})

test('profile shows the health card, and ?open= opens a record', async () => {
  open('/patients?open=p1')
  const dlg = await screen.findByRole('dialog', { name: /Test Patient One/ })
  const card = await within(dlg).findByRole('button', { name: /Health card of Test Patient One/ })
  expect(within(dlg).getByRole('img', { name: /QR code/ }).innerHTML).toContain('<svg')
  await user.click(card)
  expect(card.className).toContain('flip')
})

test('card page: a bad link says so; staff signed in can open the record', async () => {
  window.history.replaceState(null, '', '/card#broken')
  server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': fail(401, 'not_signed_in') })
  const { unmount } = render(<HospitalApp />)
  await screen.findByText('Card not found')
  unmount()
  const d = cardOf(patient, { hospital: 'Sun Hospital', branch: 'Main' })
  const url = cardUrl(d, 'k1.TOKEN', '')
  const s = open(url, { 'GET /patients/by-card?t=k1.TOKEN': { body: { id: 'p1' } } })
  await user.click(await screen.findByRole('button', { name: 'Open record' }))
  await screen.findByRole('dialog', { name: /Test Patient One/ })
  expect(s.count('GET /patients/by-card?t=k1.TOKEN')).toBe(1)
})

test('files: upload once while sending, view and remove', async () => {
  let release = () => {}
  const file = { id: 'f1', name: 'old-report.pdf', type: 'application/pdf', size: 2048, uploadedAt: '2026-12-02T10:00:00Z' }
  const s = open('/patients?open=p1', {
    'GET /patients/p1/files': [{ body: { files: [] } }, { body: { files: [file] } }],
    'POST /patients/p1/files?name=old-report.pdf': () => new Promise((r) => { release = () => r({ status: 201, body: file }) }),
    'GET /patients/p1/files/f1': { body: { url: 'https://files.example/x' } },
    'DELETE /patients/p1/files/f1': { body: { saved: true } },
  })
  const dlg = await screen.findByRole('dialog', { name: /Test Patient One/ })
  await user.click(within(dlg).getByRole('button', { name: 'Files' }))
  await within(dlg).findByText('No files yet.')
  const pick = within(dlg).getByLabelText('Choose a file')
  const pdf = new File(['%PDF-1.4'], 'old-report.pdf', { type: 'application/pdf' })
  await user.upload(pick, pdf)
  await waitFor(() => expect((within(dlg).getByRole('button', { name: /Add a file/ }) as HTMLButtonElement).disabled).toBe(true))
  release()
  await within(dlg).findByText('old-report.pdf')
  expect(s.count('POST /patients/p1/files?name=old-report.pdf')).toBe(1)
  const opened = vi.spyOn(window, 'open').mockImplementation(() => null)
  await user.click(within(dlg).getByRole('button', { name: 'View' }))
  await waitFor(() => expect(opened).toHaveBeenCalledWith('https://files.example/x', '_blank', 'noopener'))
  await user.click(within(dlg).getByRole('button', { name: 'Remove' }))
  await waitFor(() => expect(s.count('DELETE /patients/p1/files/f1')).toBe(1))
})

test('record: the Lab tab lists the patient’s tests; it needs the lab module and lab:read', async () => {
  const labItem = { id: 'x1', orderId: 'o1', number: 'LAB-000001', priority: 'routine', patient: row, encounterId: null, code: 'CBC', name: 'Complete Blood Count', section: 'Haematology',
    sample: 'blood', status: 'review', sampleNumber: 'S00000001', collectedAt: null, orderedBy: 'Dr Rao', outside: false, note: '', orderedAt: '2026-12-14T04:00:00Z', updatedAt: '',
    cancelReason: '', version: 1, verified: false, abnormal: true, critical: true }
  const s = open('/patients?open=p1', { 'GET /lab/orders?patient=p1': { body: { items: [labItem] } } }, me({ modules: { patients: 'on', lab: 'on' } }))
  const dlg = await screen.findByRole('dialog', { name: /Test Patient One/ })
  await user.click(within(dlg).getByRole('button', { name: 'Lab' }))
  expect(await within(dlg).findByText('Complete Blood Count')).toBeTruthy()
  expect(within(dlg).getByText('Awaiting verification')).toBeTruthy()
  expect(within(dlg).queryByText('Critical')).toBeNull() // not verified yet: no flag outside the lab
  expect(s.calls.some((c) => c.route === 'GET /lab/orders?patient=p1')).toBe(true)
})

test('record: no Lab tab without the lab module', async () => {
  open('/patients?open=p1')
  const dlg = await screen.findByRole('dialog', { name: /Test Patient One/ })
  await within(dlg).findByRole('button', { name: /Health card of Test Patient One/ })
  expect(within(dlg).queryByRole('button', { name: 'Lab' })).toBeNull()
})

test('record: the Imaging tab lists the patient’s studies', async () => {
  const st = { id: 's1', number: 'RAD-000001', patient: row, encounterId: null, modality: 'ct', study: 'Head', contrast: false, priority: 'routine', slotAt: '2026-12-14T10:30:00Z',
    room: '', note: '', status: 'reported', orderedBy: 'Dr Rao', outside: false, cancelReason: '', orderedAt: '', updatedAt: '', critical: true, version: 1 }
  open('/patients?open=p1', { 'GET /radiology/orders?patient=p1': { body: { orders: [st] } } }, me({ modules: { patients: 'on', radiology: 'on' } }))
  const dlg = await screen.findByRole('dialog', { name: /Test Patient One/ })
  await user.click(within(dlg).getByRole('button', { name: 'Imaging' }))
  expect(await within(dlg).findByText('CT · Head')).toBeTruthy()
  expect(within(dlg).getByText('Reported')).toBeTruthy()
  expect(within(dlg).getByLabelText('View report of Head')).toBeTruthy()
})
