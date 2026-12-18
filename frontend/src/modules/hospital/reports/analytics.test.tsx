import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { saveFile } from '../../../lib/download.ts'
import { fail, server } from '../../../test/server.ts'
import { setBranch } from '../branch.ts'
import HospitalApp from '../HospitalApp.tsx'
import type { Me } from '../session.ts'
import { change, topOf, type Report, type Totals } from './reports.ts'

vi.mock('../../../lib/download.ts', () => ({ saveFile: vi.fn() }))

const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: false }, perms: ['report:finance'], branches: [{ id: 'b1', name: 'Main', area: '', main: true, active: true }], branch: 'b1',
  modules: { reports: 'on', billing: 'on' }, terms: '', trustedUntil: null, subscription: null, contact: null, ...over })
const totals = (over: Partial<Totals>): Totals => ({ revenuePaise: 0, counterPaise: 0, takenPaise: 0, bills: 0, averagePaise: 0, visits: 0, reversedPaise: 0, ...over })
const report: Report = { period: 'month', from: '2026-12-01', to: '2026-12-03', beforeFrom: '2026-11-01', beforeTo: '2026-11-03', now: totals({ revenuePaise: 120000, takenPaise: 90000, visits: 12, averagePaise: 10000, reversedPaise: 500 }),
  before: totals({ revenuePaise: 100000, takenPaise: 100000 }), duePaise: 30000, dueBills: 2, stock: null, step: 'day',
  series: [1, 2, 3].map((d) => ({ from: `2026-12-0${d}`, to: `2026-12-0${d}`, revenuePaise: 40000, takenPaise: 30000 })),
  departments: [{ name: 'Cardiology', paise: 90000, count: 9 }, { name: '@counter', paise: 30000, count: 3 }], services: [{ name: 'Consultation', paise: 120000, count: 12 }],
  doctors: [{ id: 'd1', name: 'Test Doctor', specialty: 'Cardiology', seen: 12, paise: 90000 }], modes: [{ name: 'upi', paise: 90000, count: 9 }] }
const year: Report = { ...report, period: 'year', from: '2026-04-01', step: 'month', now: totals({ revenuePaise: 990000 }), before: totals({}), stock: { paise: 77700, items: 3 }, series: [{ from: '2026-04-01', to: '2026-04-30', revenuePaise: 990000, takenPaise: 0 }] }

function open(who = me(), routes: Record<string, any> = {}) {
  window.history.replaceState(null, '', '/analytics')
  const s = server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who }, 'GET /analytics?period=month': { body: report }, 'GET /analytics?period=year': { body: year }, ...routes })
  render(<HospitalApp />)
  return s
}
const user = userEvent.setup()
beforeEach(() => { vi.mocked(saveFile).mockClear(); vi.spyOn(window, 'scrollTo').mockImplementation(() => {}); setBranch('b1') })

test('comparison and the long tail', () => {
  expect([change(120, 100), change(50, 100), change(5, 0), change(100, 100)]).toEqual([20, -50, null, 0])
  const list = Array.from({ length: 12 }, (_, i) => ({ name: `s${i}`, paise: 10, count: 1 }))
  expect(topOf(list, 8)).toEqual({ shown: list.slice(0, 8), rest: { name: '', paise: 40, count: 4 } })
  expect(topOf(list.slice(0, 9), 8).rest).toBeNull()
})

test('figures, comparison, shares and the chart as a table', async () => {
  open()
  await screen.findByText('₹1,200')
  screen.getByText('Up 20% on the period before')
  screen.getByText('Down 10% on the period before')
  screen.getByText(/Credit notes and returns of ₹5/)
  const depts = screen.getByRole('region', { name: 'Revenue by department' })
  within(depts).getByRole('progressbar', { name: 'Cardiology: 75%' })
  within(depts).getByRole('progressbar', { name: 'Pharmacy counter: 25%' })
  within(screen.getByRole('region', { name: 'Doctors' })).getByText('Test Doctor')
  expect(screen.queryByText('Stock in hand, at cost')).toBeNull()
  const chart = screen.getByRole('figure', { name: 'Revenue and collections' })
  await user.click(within(chart).getByRole('button', { name: 'Show as a table' }))
  expect(within(chart).getAllByRole('row')).toHaveLength(4)
})

test('another period: its own figures, no comparison with nothing, stock when given', async () => {
  open()
  await screen.findByText('₹1,200')
  await user.click(screen.getByRole('button', { name: 'This financial year' }))
  await screen.findByText('₹777')
  expect(screen.queryByText(/on the period before/)).toBeNull()
  screen.getByRole('listitem', { name: /^April 2026: Revenue ₹9,900/ })
})

test('export: one file for two clicks; a failure says so', async () => {
  const s = open(me(), { 'GET /analytics/export?period=month&format=csv': { body: 'x' }, 'GET /analytics/export?period=month&format=pdf': fail(500, 'server_error') })
  await screen.findByText('₹1,200')
  await user.dblClick(screen.getByRole('button', { name: 'Download as CSV' }))
  await waitFor(() => expect(saveFile).toHaveBeenCalledWith(expect.anything(), 'analytics-2026-12-01-to-2026-12-03.csv'))
  expect(s.count('GET /analytics/export?period=month&format=csv')).toBe(1)
  const pdf = screen.getByRole<HTMLButtonElement>('button', { name: 'Download as PDF' })
  await waitFor(() => expect(pdf.disabled).toBe(false))
  await user.click(pdf)
  await screen.findByText('The report could not be downloaded.')
})

test('without the permission: no page, nothing asked', async () => {
  const s = open(me({ perms: ['invoice:create'] }))
  await screen.findByRole('heading', { level: 1, name: 'Analytics' })
  expect(screen.queryByText('Revenue')).toBeNull()
  expect(s.count('GET /analytics?period=month')).toBe(0)
})

test('a failed load can be tried again', async () => {
  open(me(), { 'GET /analytics?period=month': [fail(500, 'server_error'), { body: report }] })
  await user.click(await screen.findByRole('button', { name: /Try again/ }))
  await screen.findByText('₹1,200')
})
