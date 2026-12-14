import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { ADMIN_PERMS } from '../../../test/fixtures.ts'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import { MENU, visible } from '../menu.ts'
import type { Me } from '../session.ts'
import { setBranch } from '../branch.ts'
import { CODE128, bodyOf, checkTest, checkValues, code128, formOf, judge, labelsOf, matches, rangeText, sortWork, tokenOf, type Item, type Line, type Report, type ResultView, type Test, type Worklist } from './lab.ts'

const main = { id: 'b1', name: 'Main', area: '', main: true, active: true }
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, perms: ADMIN_PERMS, branches: [main], branch: 'b1',
  modules: { lab: 'on', billing: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over } as Me)
const rahul = { id: 'p1', mrn: 'MRN-000001', name: 'Rahul Test', sex: 'M', age: 40, allergies: '' }
const item = (over: Partial<Item> = {}): Item => ({ id: 'x1', orderId: 'o1', number: 'LAB-000001', priority: 'routine', patient: rahul, encounterId: 'e1', code: 'CBC',
  name: 'Complete Blood Count', section: 'Haematology', sample: 'blood', status: 'ordered', sampleNumber: '', collectedAt: null, orderedBy: 'Dr Rao', outside: false, note: '',
  orderedAt: '2026-12-14T04:00:00Z', updatedAt: '2026-12-14T04:00:00Z', cancelReason: '', version: 0, verified: false, abnormal: false, critical: false, ...over })
const cbc: Test = { id: 't1', code: 'CBC', name: 'Complete Blood Count', section: 'Haematology', sample: 'blood', tariffId: 's1', tatHours: 4, active: true, updatedAt: '',
  parameters: [{ name: 'Haemoglobin', unit: 'g/dL', kind: 'number', normal: '', ranges: [{ sex: 'M', ageFrom: '18y', ageTo: '', low: '13', high: '17', critLow: '7', critHigh: '20' }] },
    { name: 'Sugar', unit: '', kind: 'text', normal: 'Negative', ranges: [] }] }
const services = [{ id: 's1', code: 'LCBC', name: 'CBC', pricePaise: 35000, active: true }]
const work: Worklist = { items: [item(), item({ id: 'x2', code: 'ESR', name: 'ESR', priority: 'urgent', orderedAt: '2026-12-14T05:00:00Z' })], canWork: true, canOrder: true }

function open(path: string, routes: Record<string, any> = {}, who = me()) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', {
    'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who },
    'GET /lab/worklist': { body: work }, 'GET /lab/catalogue': { body: { tests: [cbc], services, samples: [] } },
    'GET /lab/tests': { body: { tests: [{ id: 't1', code: 'CBC', name: 'Complete Blood Count', section: 'Haematology', sample: 'blood', pricePaise: 35000, priced: true }] } },
    'GET /lab/doctors': { body: { doctors: [{ id: 'd1', name: 'Dr Rao' }] } }, ...routes,
  })
  render(<HospitalApp />)
  return s
}

const user = userEvent.setup()
beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('form checks match the server', () => {
  expect(checkTest(formOf(cbc))).toEqual({})
  const f = formOf(null)
  expect(checkTest({ ...f, code: 'c b', tatHours: '0' })).toMatchObject({ code: 'lab.err.code', name: 'common.required', section: 'common.required', tariffId: 'lab.err.service',
    tatHours: 'lab.err.hours', 'parameters.0.name': 'common.required', 'parameters.0.ranges.0.low': 'lab.err.lowOrHigh' })
  const r = (over: object) => checkTest({ ...formOf(cbc), parameters: [{ ...cbc.parameters[0], ranges: [{ ...cbc.parameters[0].ranges[0], ...over }] }] })
  expect(r({ low: '18' })).toEqual({ 'parameters.0.ranges.0.high': 'lab.err.highBelow' })
  expect(r({ low: 'x' })).toEqual({ 'parameters.0.ranges.0.low': 'lab.err.number' })
  expect(r({ critLow: '14' })).toEqual({ 'parameters.0.ranges.0.critLow': 'lab.err.critLow' })
  expect(r({ critHigh: '16' })).toEqual({ 'parameters.0.ranges.0.critHigh': 'lab.err.critHigh' })
  expect(r({ ageFrom: '5q' })).toEqual({ 'parameters.0.ranges.0.ageFrom': 'lab.err.age' })
  expect(r({ ageFrom: '18y', ageTo: '6m' })).toEqual({ 'parameters.0.ranges.0.ageTo': 'lab.err.ageOrder' })
  expect(r({ ageFrom: '200y' })).toEqual({ 'parameters.0.ranges.0.ageFrom': 'lab.err.age' })
  expect(checkTest({ ...formOf(cbc), parameters: [cbc.parameters[1], { ...cbc.parameters[1], name: 'sugar ' }] })).toEqual({ 'parameters.1.name': 'lab.err.sameName' })
  expect(checkTest({ ...formOf(cbc), parameters: [] })).toEqual({ parameters: 'lab.err.noParams' })
  const b = bodyOf({ ...formOf(cbc), code: ' cbc ', parameters: [{ ...cbc.parameters[0], ranges: [{ ...cbc.parameters[0].ranges[0], ageFrom: ' 18 Y' }] }, { ...cbc.parameters[1], ranges: [cbc.parameters[0].ranges[0]] }] })
  expect(b).toMatchObject({ code: 'CBC', tatHours: 4, parameters: [{ ranges: [{ ageFrom: '18y' }] }, { kind: 'text', normal: 'Negative', ranges: [] }] })
  expect(rangeText(cbc.parameters[0])).toBe('M ≥18y 13–17')
  expect(rangeText({ ...cbc.parameters[0], ranges: [{ sex: '', ageFrom: '', ageTo: '', low: '', high: '20', critLow: '', critHigh: '' }] })).toBe('≤20')
})

test('code 128: the table, start, checksum and stop', () => {
  expect(CODE128).toHaveLength(107)
  expect(new Set(CODE128).size).toBe(107)
  for (const p of CODE128.slice(0, 106)) expect([...p].reduce((s, c) => s + Number(c), 0)).toBe(11)
  const a = code128('A')
  expect(a.values).toEqual([104, 33, 34, 106])
  expect(a.widths).toHaveLength(6 * 3 + 7)
  // S00000001: start B, 9 characters, the weighted sum mod 103, stop.
  const s = code128('S00000001')
  const sum = 104 + [51, 16, 16, 16, 16, 16, 16, 16, 17].reduce((t, v, i) => t + v * (i + 1), 0)
  expect(s.values).toEqual([104, 51, 16, 16, 16, 16, 16, 16, 16, 17, sum % 103, 106])
  expect(() => code128('')).toThrow()
  expect(() => code128('é')).toThrow()
})

test('worklist order, search, and labels per tube', () => {
  const done = item({ id: 'x3', status: 'released', priority: 'urgent' })
  const list = sortWork([item(), done, work.items[1]])
  expect(list.map((x) => x.id)).toEqual(['x2', 'x1', 'x3'])
  expect(matches(item(), 'mrn-0000')).toBe(true)
  expect(matches(item(), 'esr')).toBe(false)
  const tube = { status: 'collected' as const, sampleNumber: 'S00000001', collectedAt: '2026-12-14T05:00:00Z' }
  const labels = labelsOf([item(tube), item({ ...tube, id: 'x2', code: 'ESR' }), item({ id: 'x4', code: 'URINE' })])
  expect(labels).toHaveLength(1)
  expect(labels[0]).toMatchObject({ sample: 'S00000001', tests: ['CBC', 'ESR'], order: 'LAB-000001' })
})

test('menu: lab needs lab:read, tests need lab:setup, and the lab module', () => {
  const at = (perms: string[], modules: Me['modules'] = { lab: 'on' }) => visible(MENU, { ...me(), user: { ...me().user, admin: false }, perms, modules }).map((e) => e.to)
  expect(at(['lab:read'])).toEqual(['/', '/lab'])
  expect(at(['lab:read', 'lab:setup'])).toEqual(['/', '/lab', '/lab/tests'])
  expect(at(['lab:read'], {})).toEqual(['/'])
})

test('no access without lab:read or lab:setup', async () => {
  open('/lab', {}, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: [] }))
  await screen.findByText('No access')
})

test('worklist: failed then loaded; urgent first; stage tiles filter', async () => {
  open('/lab', { 'GET /lab/worklist': [fail(500, 'server_error'), { body: work }] })
  await user.click(await screen.findByText('Try again'))
  const rows = await screen.findAllByRole('row')
  expect(rows[1].textContent).toContain('ESR')
  expect(within(rows[1]).getByText('Urgent')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: /3 · Processing/ }))
  expect(screen.getByText('No orders in this stage.')).toBeTruthy()
  await user.click(screen.getByText('Clear filter'))
  expect(screen.getAllByText('Collect sample')).toHaveLength(2)
})

test('empty worklist, and a desk without lab:result gets no lab buttons', async () => {
  open('/lab', { 'GET /lab/worklist': { body: { items: [], canWork: false, canOrder: false } } }, me({ user: { id: 'u2', name: 'Ravi', email: '', admin: false }, perms: ['lab:read'] }))
  expect(await screen.findByText('No lab orders yet')).toBeTruthy()
  expect(screen.queryByText('New lab order')).toBeNull()
  expect(screen.queryByText('Print barcode labels')).toBeNull()
})

test('collect: one POST, the label opens with the barcode', async () => {
  let posts = 0
  // Slow enough that the second click lands while the first is still out.
  const s = open('/lab', { 'POST /lab/items/x1/collect': async () => { posts++; await new Promise((r) => setTimeout(r, 100)); return { body: { sample: 'S00000001', kind: 'blood', order: 'LAB-000001', priority: 'routine', patient: rahul, tests: ['CBC'], collectedAt: '2026-12-14T05:00:00Z' } } } })
  const row = (await screen.findAllByRole('row')).find((r) => r.textContent?.includes('Complete Blood Count'))!
  const btn = within(row).getByText('Collect sample')
  await user.dblClick(btn)
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByRole('img', { name: 'S00000001' })).toBeTruthy()
  expect(within(dialog).getByText('Print label')).toBeTruthy()
  expect(posts).toBe(1)
  expect(s.calls.filter((c) => c.route === 'GET /lab/worklist').length).toBeGreaterThan(1)
})

test('cancel needs a reason; a moved-on test shows why', async () => {
  const s = open('/lab', { 'POST /lab/items/x1/cancel': [fail(409, 'moved_on', 'Someone else moved this test on meanwhile. Reload the list.')] })
  await user.click(await screen.findByLabelText('Cancel Complete Blood Count'))
  const dialog = screen.getByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Cancel test' }))
  expect(within(dialog).getByText('This is required.')).toBeTruthy()
  await user.type(within(dialog).getByLabelText(/^Reason/), 'Patient left')
  await user.click(within(dialog).getByRole('button', { name: 'Cancel test' }))
  expect(await within(dialog).findByText('Someone else moved this test on meanwhile. Reload the list.')).toBeTruthy()
  expect(s.calls.find((c) => c.route === 'POST /lab/items/x1/cancel')?.body).toEqual({ reason: 'Patient left' })
})

test('lab desk order: patient and a test needed, then one POST with an outside doctor', async () => {
  const s = open('/lab', {
    'GET /patients?q=Rahul&filter=all': { body: { patients: [{ ...rahul, phone: '3210' }] } },
    'POST /lab/orders': { status: 201, body: { id: 'o9', number: 'LAB-000009' } },
  })
  await user.click(await screen.findByText('New lab order'))
  const dialog = screen.getByRole('dialog')
  await within(dialog).findByRole('checkbox')
  await user.click(within(dialog).getByRole('button', { name: 'Place order' }))
  expect(within(dialog).getByText('Pick at least one test.')).toBeTruthy()
  expect(s.calls.some((c) => c.route === 'POST /lab/orders')).toBe(false)
  await user.type(within(dialog).getByPlaceholderText('Search by name, mobile or MRN'), 'Rahul')
  await user.click(await within(dialog).findByText('Rahul Test'))
  await user.click(within(dialog).getByRole('checkbox'))
  expect(within(dialog).getAllByText('₹350')).toHaveLength(2)
  await user.selectOptions(within(dialog).getByLabelText('Asked by'), '__other')
  await user.click(within(dialog).getByRole('button', { name: 'Place order' }))
  expect(within(dialog).getByText('This is required.')).toBeTruthy()
  await user.type(within(dialog).getByLabelText(/^Outside doctor’s name/), 'Dr Sen')
  await user.dblClick(within(dialog).getByRole('button', { name: 'Place order' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  const sent = s.calls.filter((c) => c.route === 'POST /lab/orders').map((c) => c.body)
  expect(sent).toHaveLength(1)
  expect(sent[0]).toMatchObject({ patientId: 'p1', encounterId: '', doctorId: '', outsideDoctor: 'Dr Sen', tests: ['t1'], priority: 'routine' })
  expect(sent[0].key).toMatch(/^[0-9a-f-]{36}$/)
})

test('tests page: add checks first, a taken code shows on its field', async () => {
  let posts = 0
  const s = open('/lab/tests', { 'POST /lab/catalogue': () => (++posts === 1 ? fail(409, 'code_taken', 'Another test already has this code.') : { status: 201, body: { id: 't2' } }) })
  expect(await screen.findByText('Complete Blood Count')).toBeTruthy()
  await user.click(screen.getByText('Add test'))
  const dialog = screen.getByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Add test' }))
  expect(posts).toBe(0)
  await user.type(within(dialog).getByLabelText(/^Test name/), 'Lipid profile')
  await user.type(within(dialog).getByLabelText(/^Code/), 'lipid')
  await user.type(within(dialog).getByLabelText(/^Section/), 'Biochemistry')
  await user.selectOptions(within(dialog).getByLabelText(/^Billed as/), 's1')
  await user.type(within(dialog).getByLabelText(/^Line 1/), 'Cholesterol')
  await user.type(within(dialog).getByLabelText('High'), '200')
  await user.click(within(dialog).getByRole('button', { name: 'Add test' }))
  expect(await within(dialog).findByText('Another test already has this code.')).toBeTruthy()
  await user.click(within(dialog).getByRole('button', { name: 'Add test' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(s.calls.find((c) => c.route === 'POST /lab/catalogue')?.body).toMatchObject({ code: 'LIPID', tariffId: 's1', tatHours: 24,
    parameters: [{ name: 'Cholesterol', kind: 'number', ranges: [{ high: '200', low: '' }] }] })
})

test('tests page: a refused CSV lists each row problem', async () => {
  open('/lab/tests', { 'POST /lab/catalogue/import': fail(422, 'csv_invalid', 'Nothing was imported: 1 problem to fix.', { '3.low': 'Enter a number, such as 13.5.' }) })
  await screen.findByText('Complete Blood Count')
  await user.upload(document.querySelector<HTMLInputElement>('input[type=file]')!, new File(['code\n'], 'lab.csv', { type: 'text/csv' }))
  const alert = await screen.findByRole('alert')
  expect(within(alert).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['Row 3, low: Enter a number, such as 13.5.'])
})


const hbLine: Line = { name: 'Haemoglobin', unit: 'g/dL', kind: 'number', value: '', flag: '', ref: '13–17', low: '13', high: '17', critLow: '7', critHigh: '20', normal: '' }
const sugar: Line = { name: 'Sugar', unit: '', kind: 'text', value: '', flag: '', ref: 'Negative', low: '', high: '', critLow: '', critHigh: '', normal: 'Negative' }
const view = (over: Partial<ResultView> = {}): ResultView => ({ item: item({ status: 'processing', sampleNumber: 'S00000001' }), lines: [hbLine, sugar], versions: [], canEnter: true, canVerify: false, ...over })
const v1 = { id: 'r1', version: 1, lines: [{ ...hbLine, value: '12', flag: 'L' as const }, { ...sugar, value: 'Negative' }], remark: '', reason: '', abnormal: true, critical: false,
  enteredBy: 'Tech Ravi', enteredAt: '2026-12-14T06:00:00Z', verifiedBy: '', verifiedAt: null }
const report: Report = { hospital: { name: 'Sun Hospital', legalName: 'Sun Health Pvt Ltd', regNo: 'WB-123', phone: '033 1234', email: '', address: 'Kolkata' }, number: 'LAB-000001',
  patient: rahul, orderedBy: 'Dr Rao', orderedAt: '2026-12-14T04:00:00Z', collectedAt: '2026-12-14T05:00:00Z', pending: 1, link: 'http://sun.localhost:5173/report#k1.abc',
  tests: [{ code: 'CBC', name: 'Complete Blood Count', section: 'Haematology', sample: 'blood', sampleNumber: 'S00000001', status: 'released', lines: v1.lines, remark: '',
    version: 2, reason: 'Re-run', verifiedBy: 'Dr Path', verifiedAt: '2026-12-14T07:00:00Z' }] }

test('flags and value checks match the server', () => {
  expect(['6.9', '7', '12.9', '13', '17', '17.1', '20.1', 'x'].map((v) => judge(hbLine, v))).toEqual(['LL', 'L', 'L', '', '', 'H', 'HH', ''])
  expect([judge(sugar, ' negative'), judge(sugar, 'Trace'), judge(sugar, '')]).toEqual(['', 'A', ''])
  expect(judge({ ...hbLine, low: '', high: '', critLow: '', critHigh: '' }, '999')).toBe('')
  expect(checkValues([hbLine, sugar], ['abc', ''])).toEqual({ 'values.0': 'lab.err.number', 'values.1': 'lab.err.value' })
  expect(checkValues([hbLine, sugar], ['13.5', 'x'.repeat(61)])).toEqual({ 'values.1': 'lab.err.long' })
  expect(tokenOf('#k1.abc%3D')).toBe('k1.abc=')
})

test('enter results: live flags, checked first, one POST with the version; a critical says the doctor is alerted', async () => {
  let posts = 0
  const s = open('/lab', {
    'GET /lab/worklist': { body: { ...work, items: [item({ status: 'processing', sampleNumber: 'S00000001' })] } },
    'GET /lab/items/x1/result': { body: view() },
    'POST /lab/items/x1/results': async () => { posts++; await new Promise((r) => setTimeout(r, 50)); return { body: { version: 1, abnormal: true, critical: true, alerted: true } } },
  })
  await user.click(await screen.findByText('Enter results'))
  const dialog = await screen.findByRole('dialog')
  await within(dialog).findByLabelText('Haemoglobin')
  await user.click(within(dialog).getByRole('button', { name: 'Submit for verification' }))
  expect(within(dialog).getAllByText('Enter a value.')).toHaveLength(2)
  expect(posts).toBe(0)
  await user.type(within(dialog).getByLabelText('Haemoglobin'), '5.9')
  expect(within(dialog).getByText('Critical low')).toBeTruthy()
  await user.type(within(dialog).getByLabelText('Sugar'), 'Trace')
  expect(within(dialog).getByText('Abnormal')).toBeTruthy()
  await user.dblClick(within(dialog).getByRole('button', { name: 'Submit for verification' }))
  expect(await screen.findByText('Dr Rao is alerted now.')).toBeTruthy()
  expect(posts).toBe(1)
  expect(s.calls.find((c) => c.route === 'POST /lab/items/x1/results')?.body).toEqual({ version: 0, values: ['5.9', 'Trace'], remark: '', reason: '' })
})

test('verify & release sends the newest version; a stale one shows why', async () => {
  const s = open('/lab', {
    'GET /lab/worklist': { body: { ...work, items: [item({ status: 'review', sampleNumber: 'S00000001', version: 1 })] } },
    'GET /lab/items/x1/result': { body: view({ item: item({ status: 'review' }), versions: [v1], canVerify: true }) },
    'POST /lab/items/x1/verify': [fail(409, 'stale', 'These results were saved again meanwhile. Reload and check them.'), { body: { sent: true } }],
  })
  await user.click(await screen.findByText('Verify & release'))
  const dialog = await screen.findByRole('dialog')
  expect(await within(dialog).findByText('12')).toBeTruthy()
  expect(within(dialog).getByText('Low')).toBeTruthy()
  expect(within(dialog).queryByLabelText('Haemoglobin')).toBeNull()
  await user.click(within(dialog).getByRole('button', { name: 'Verify & release' }))
  expect(await within(dialog).findByText('These results were saved again meanwhile. Reload and check them.')).toBeTruthy()
  await waitFor(() => expect(s.calls.filter((c) => c.route === 'GET /lab/items/x1/result').length).toBeGreaterThan(1))
  await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Verify & release' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(s.calls.filter((c) => c.route === 'POST /lab/items/x1/verify').map((c) => c.body)).toEqual([{ version: 1 }, { version: 1 }])
})

test('correct a released report: needs a reason; report dialog prints and shares the link', async () => {
  const released = item({ status: 'released', sampleNumber: 'S00000001', version: 1, verified: true })
  const s = open('/lab', {
    'GET /lab/worklist': { body: { ...work, items: [released] } },
    'GET /lab/items/x1/result': { body: view({ item: released, versions: [{ ...v1, verifiedBy: 'Dr Path', verifiedAt: '2026-12-14T07:00:00Z' }], canVerify: true }) },
    'POST /lab/items/x1/correct': { body: { version: 2, critical: false, alerted: false } },
    'GET /lab/orders/o1/report': { body: report },
  })
  await user.click(await screen.findByLabelText('Correct Complete Blood Count'))
  let dialog = await screen.findByRole('dialog')
  await user.click(await within(dialog).findByText('Change values'))
  const hb = within(dialog).getByLabelText('Haemoglobin')
  await user.clear(hb)
  await user.type(hb, '13.2')
  await user.click(within(dialog).getByRole('button', { name: 'Save correction' }))
  expect(within(dialog).getByText('Say why the report is corrected.')).toBeTruthy()
  await user.type(within(dialog).getByLabelText(/^Why is the report corrected/), 'Re-run')
  await user.click(within(dialog).getByRole('button', { name: 'Save correction' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(s.calls.find((c) => c.route === 'POST /lab/items/x1/correct')?.body).toEqual({ version: 1, values: ['13.2', 'Negative'], remark: '', reason: 'Re-run' })

  await user.click(screen.getByLabelText('View report of Complete Blood Count'))
  dialog = await screen.findByRole('dialog')
  expect(await within(dialog).findByText('Corrected report (version 2): Re-run')).toBeTruthy()
  expect(within(dialog).getByText('1 more test is not ready yet.')).toBeTruthy()
  const wa = within(dialog).getByText('Share on WhatsApp').closest('a')!
  expect(decodeURIComponent(wa.getAttribute('href')!)).toContain('http://sun.localhost:5173/report#k1.abc')
  const print = vi.spyOn(window, 'print').mockImplementation(() => {})
  await user.click(within(dialog).getByRole('button', { name: 'Print' }))
  expect(print).toHaveBeenCalled()
})

test('critical card: a doctor acknowledges once', async () => {
  let acks = 0
  open('/lab', {
    'GET /lab/critical': [{ body: { canAck: true, criticals: [{ resultId: 'r1', itemId: 'x1', number: 'LAB-000001', patient: rahul, test: 'Complete Blood Count',
      lines: [{ ...hbLine, value: '5.9', flag: 'LL' }], orderedBy: 'Dr Rao', status: 'review', at: '' }] } }, { body: { canAck: true, criticals: [] } }],
    'POST /lab/results/r1/ack': async () => { acks++; await new Promise((r) => setTimeout(r, 50)); return { status: 204 } },
  })
  expect(await screen.findByText('Critical results')).toBeTruthy()
  expect(screen.getByText(/Haemoglobin 5.9 g\/dL \(LL\)/)).toBeTruthy()
  await user.dblClick(screen.getByRole('button', { name: 'Acknowledge' }))
  await waitFor(() => expect(screen.queryByText('Critical results')).toBeNull())
  expect(acks).toBe(1)
})

test('patient link page: the token goes in the body; a bad link explains', async () => {
  window.history.replaceState(null, '', '/report#k1.abc')
  const s = server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'POST /lab/report': { body: { ...report, link: undefined } } })
  render(<HospitalApp />)
  expect(await screen.findByText('Complete Blood Count')).toBeTruthy()
  expect(s.calls.find((c) => c.route === 'POST /lab/report')?.body).toEqual({ token: 'k1.abc' })
  expect(s.calls.some((c) => c.route.includes('k1.abc'))).toBe(false)
})

test('patient link page: expired or missing token', async () => {
  window.history.replaceState(null, '', '/report#old')
  server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } },
    'POST /lab/report': fail(404, 'not_found', 'This report link is wrong or has expired. Ask the hospital for a new one.') })
  render(<HospitalApp />)
  expect(await screen.findByText('This report link is wrong or has expired. Ask the hospital for a new one.')).toBeTruthy()
})
