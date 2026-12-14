import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import { checkOrder, checkSign, nextSlot, slotOf, sortStudies, type Detail, type Sheet, type Study, type Worklist } from './rad.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main], branch: 'b1',
  modules: { radiology: 'on', billing: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const rahul = { id: 'p1', mrn: 'MRN-000001', name: 'Rahul Test', sex: 'M', age: 40, allergies: '' }
const study = (over: Partial<Study> = {}): Study => ({ id: 's1', number: 'RAD-000001', patient: rahul, encounterId: null, modality: 'xray', study: 'Chest PA', contrast: false,
  priority: 'routine', slotAt: '2026-12-21T10:30:00Z', room: 'X-Ray room', note: '', status: 'scheduled', orderedBy: 'Dr Rao', outside: false, cancelReason: '',
  orderedAt: '2026-12-21T04:00:00Z', updatedAt: '', critical: false, version: 0, ...over })
const work: Worklist = { orders: [study(), study({ id: 's2', number: 'RAD-000002', modality: 'ct', study: 'Head', status: 'scanning', priority: 'urgent' })], canWork: true, canReport: true, canOrder: true }
const report = { id: 'r1', version: 1, findings: 'Opacity right lower zone.', impression: 'Pneumonia.', critical: false, reason: '', signedBy: 'Dr Ray', signedAt: '2026-12-21T12:00:00Z' }
const detail = (over: Partial<Detail> = {}): Detail => ({ order: study({ status: 'awaiting_report' }), images: [{ id: 'i1', type: 'image/png', uploadedBy: 'Tech', uploadedAt: '' }], reports: [],
  canWork: true, canReport: true, ...over })
const sheet: Sheet = { hospital: { name: 'Sun Hospital', legalName: '', regNo: '', phone: '', email: '', address: '' }, order: study({ status: 'reported' }),
  report: { ...report, version: 2, reason: 'Compared with old film' }, versions: 2, images: 1, link: 'http://sun.localhost:5173/imaging#k1.abc', firstSigned: '' }

function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /radiology/worklist': { body: work }, 'GET /radiology/critical': { body: { criticals: [], canAck: true } },
    'GET /radiology/form': { body: { services: [{ id: 't1', code: 'XRCHEST', name: 'X-Ray Chest', pricePaise: 45000 }], doctors: [{ id: 'd1', name: 'Dr Rao' }], billing: true,
      rooms: { xray: 'X-Ray room', ct: 'CT suite', mri: 'MRI bay', usg: 'USG room', other: '' } } }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('order and report checks match the server', () => {
  const now = new Date('2026-12-21T09:00:00')
  const f = { modality: 'xray' as const, study: ' ', tariffId: '', contrast: false, priority: 'routine' as const, slot: '', room: '', note: '' }
  expect(checkOrder(f, true, now)).toEqual({ study: 'common.required', tariffId: 'rad.err.service', slotAt: 'rad.err.slot' })
  expect(checkOrder({ ...f, study: 'Chest', slot: '2027-06-01T10:00' }, false, now)).toEqual({ slotAt: 'rad.err.slotRange' })
  expect(checkOrder({ ...f, study: 'Chest', tariffId: 't1', slot: '2026-12-21T16:00' }, true, now)).toEqual({})
  expect(checkSign({ findings: '', impression: '', critical: false, reason: '' }, true)).toEqual({ findings: 'rad.err.findings', impression: 'rad.err.impression', reason: 'rad.err.reason' })
  expect(nextSlot(new Date('2026-12-21T09:07:30'))).toBe('2026-12-21T09:15')
  expect(nextSlot(new Date('2026-12-21T09:59:00'))).toBe('2026-12-21T10:00')
  expect(slotOf('2026-12-21T16:00')).toBe(new Date('2026-12-21T16:00').toISOString())
  expect(sortStudies([study({ id: 'a', status: 'reported' }), study({ id: 'b' }), study({ id: 'c', priority: 'urgent', slotAt: '2026-12-22T00:00:00Z' })]).map((x) => x.id)).toEqual(['c', 'b', 'a'])
})

test('menu: radiology needs rad:read and the module', () => {
  const at = (perms: string[], modules: Me['modules'] = { radiology: 'on' }) => visible(MENU, { ...me(), user: { ...me().user, admin: false }, perms, modules }).map((e) => e.to)
  expect(at(['rad:read'])).toEqual(['/', '/radiology'])
  expect(at(['rad:order'])).toEqual(['/'])
  expect(at(['rad:read'], {})).toEqual(['/'])
})

test('no access without rad:read', async () => {
  open('/radiology', {}, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: [] }))
  await screen.findByText('No access')
})

test('worklist: failed then loaded; urgent first; modality filter; start scan sends one POST', async () => {
  let posts = 0
  open('/radiology', {
    'GET /radiology/worklist': [fail(500, 'server_error'), { body: work }, { body: work }],
    'POST /radiology/orders/s1/start': async () => { posts++; await new Promise((r) => setTimeout(r, 50)); return { status: 204 } },
  })
  await user.click(await screen.findByText('Try again'))
  const rows = await screen.findAllByRole('row')
  expect(rows[1].textContent).toContain('Head')
  expect(screen.getAllByText('In use')).toHaveLength(1)
  await user.click(screen.getByRole('button', { name: 'MRI' }))
  expect(screen.getByText('No studies.')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'All' }))
  await user.dblClick(screen.getByText('Start scan'))
  await waitFor(() => expect(posts).toBe(1))
})

test('empty worklist, and a viewer gets no buttons', async () => {
  open('/radiology', { 'GET /radiology/worklist': { body: { orders: [], canWork: false, canReport: false, canOrder: false } } },
    me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: ['rad:read'] }))
  expect(await screen.findByText('No imaging orders yet')).toBeTruthy()
  expect(screen.queryByText('New imaging order')).toBeNull()
})

test('desk order: checks first, then one POST with the slot as an instant and the service', async () => {
  const s = open('/radiology', {
    'GET /patients?q=Rahul&filter=all': { body: { patients: [{ ...rahul, phone: '3210' }] } },
    'POST /radiology/orders': { status: 201, body: { id: 's9', number: 'RAD-000009' } },
  })
  await user.click(await screen.findByText('New imaging order'))
  const dialog = screen.getByRole('dialog')
  await within(dialog).findByLabelText(/^Body part/)
  await user.click(within(dialog).getByRole('button', { name: 'Schedule' }))
  expect(within(dialog).getByText('Choose the service it is billed as.')).toBeTruthy()
  expect(s.calls.some((c) => c.route === 'POST /radiology/orders')).toBe(false)
  await user.type(within(dialog).getByPlaceholderText('Search by name, mobile or MRN'), 'Rahul')
  await user.click(await within(dialog).findByText('Rahul Test'))
  await user.selectOptions(within(dialog).getByLabelText(/^Modality/), 'usg')
  await user.type(within(dialog).getByLabelText(/^Body part/), 'Whole abdomen')
  await user.selectOptions(within(dialog).getByLabelText(/^Billed as/), 't1')
  await user.dblClick(within(dialog).getByRole('button', { name: 'Schedule' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  const sent = s.calls.filter((c) => c.route === 'POST /radiology/orders').map((c) => c.body)
  expect(sent).toHaveLength(1)
  expect(sent[0]).toMatchObject({ patientId: 'p1', modality: 'usg', study: 'Whole abdomen', tariffId: 't1', encounterId: '', doctorId: '', contrast: false })
  expect(sent[0].slotAt).toMatch(/Z$/)
})

test('sign a critical report: findings needed; the doctor is alerted', async () => {
  const s = open('/radiology', {
    'GET /radiology/worklist': { body: { ...work, orders: [study({ status: 'awaiting_report' })] } },
    'GET /radiology/orders/s1': { body: detail() },
    'POST /radiology/orders/s1/report': { body: { version: 1, alerted: true, sent: true } },
  })
  await user.click(await screen.findByText('Write report'))
  const dialog = await screen.findByRole('dialog')
  await user.click(await within(dialog).findByRole('button', { name: 'Sign report' }))
  expect(within(dialog).getByText('Describe the findings.')).toBeTruthy()
  await user.type(within(dialog).getByLabelText(/^Findings/), 'Large pneumothorax right.')
  await user.type(within(dialog).getByLabelText(/^Impression/), 'Tension pneumothorax.')
  await user.click(within(dialog).getByLabelText(/Critical finding/))
  await user.click(within(dialog).getByRole('button', { name: 'Sign report' }))
  expect(await screen.findByText('Dr Rao is alerted now.')).toBeTruthy()
  expect(s.calls.find((c) => c.route === 'POST /radiology/orders/s1/report')?.body).toEqual({ version: 0, findings: 'Large pneumothorax right.', impression: 'Tension pneumothorax.', critical: true, reason: '' })
})

test('addendum needs a reason; images open by a fresh link', async () => {
  const s = open('/radiology', {
    'GET /radiology/worklist': { body: { ...work, orders: [study({ status: 'reported', version: 1 })] } },
    'GET /radiology/orders/s1': { body: detail({ order: study({ status: 'reported' }), reports: [report] }) },
    'GET /radiology/images/i1': { body: { url: 'https://files.example/i1' } },
    'POST /radiology/orders/s1/report': { body: { version: 2, alerted: false, sent: false } },
  })
  const win = vi.spyOn(window, 'open').mockImplementation(() => null)
  await user.click(await screen.findByLabelText('Open Chest PA'))
  const dialog = await screen.findByRole('dialog')
  expect(await within(dialog).findByText('Pneumonia.')).toBeTruthy()
  await user.click(within(dialog).getByText('Image 1'))
  await waitFor(() => expect(win).toHaveBeenCalledWith('https://files.example/i1', '_blank', 'noopener,noreferrer'))
  await user.click(within(dialog).getByText('Add addendum'))
  await user.click(within(dialog).getByRole('button', { name: 'Sign new version' }))
  expect(within(dialog).getByText('Say why the signed report changes.')).toBeTruthy()
  await user.type(within(dialog).getByLabelText(/^Why does the signed report change/), 'Compared with old film')
  await user.click(within(dialog).getByRole('button', { name: 'Sign new version' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(s.calls.find((c) => c.route === 'POST /radiology/orders/s1/report')?.body).toMatchObject({ version: 1, reason: 'Compared with old film', findings: 'Opacity right lower zone.' })
})

test('the printed report shows the newest version and shares the link', async () => {
  open('/radiology', {
    'GET /radiology/worklist': { body: { ...work, orders: [study({ status: 'reported', version: 2 })] } },
    'GET /radiology/orders/s1/report': { body: sheet },
  })
  await user.click(await screen.findByText('View'))
  const dialog = await screen.findByRole('dialog')
  expect(await within(dialog).findByText('Amended report (version 2): Compared with old film')).toBeTruthy()
  expect(decodeURIComponent(within(dialog).getByText('Share on WhatsApp').closest('a')!.getAttribute('href')!)).toContain('/imaging#k1.abc')
})

test('critical card: acknowledge once', async () => {
  let acks = 0
  open('/radiology', {
    'GET /radiology/critical': [{ body: { canAck: true, criticals: [{ reportId: 'r1', order: study({ status: 'reported', critical: true }), impression: 'Tension pneumothorax.', at: '' }] } },
      { body: { canAck: true, criticals: [] } }],
    'POST /radiology/reports/r1/ack': async () => { acks++; await new Promise((r) => setTimeout(r, 50)); return { status: 204 } },
  })
  expect(await screen.findByText('Critical imaging findings')).toBeTruthy()
  await user.dblClick(screen.getByRole('button', { name: 'Acknowledge' }))
  await waitFor(() => expect(screen.queryByText('Critical imaging findings')).toBeNull())
  expect(acks).toBe(1)
})

test('patient link page: token in the body; a bad link explains', async () => {
  window.history.replaceState(null, '', '/imaging#k1.abc')
  const s = server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'POST /radiology/report': { body: { ...sheet, link: undefined } } })
  const { unmount } = render(<HospitalApp />)
  expect(await screen.findByText('Pneumonia.')).toBeTruthy()
  expect(s.calls.find((c) => c.route === 'POST /radiology/report')?.body).toEqual({ token: 'k1.abc' })
  unmount()
  window.history.replaceState(null, '', '/imaging#old')
  server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } },
    'POST /radiology/report': fail(404, 'not_found', 'This report link is wrong or has expired. Ask the hospital for a new one.') })
  render(<HospitalApp />)
  expect(await screen.findByText('This report link is wrong or has expired. Ask the hospital for a new one.')).toBeTruthy()
})
