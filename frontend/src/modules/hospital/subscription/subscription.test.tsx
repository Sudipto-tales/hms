import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../../test/server.ts'
import HospitalApp from '../HospitalApp.tsx'
import type { Me, Subscription } from '../session.ts'

const sub = (status: Subscription['status'], daysLeft = 9): Subscription => ({ status, renewsAt: '2027-01-04T00:00:00Z', graceEndsAt: '2027-01-11T00:00:00Z', daysLeft })
const me = (over: Partial<Me> = {}): Me => ({ user: { id: 'u1', name: 'Asha Rao', email: 'asha@sun.example', admin: true }, modules: {}, terms: '', trustedUntil: null, subscription: sub('active', 40), contact: null, ...over })
const staff = (over: Partial<Me> = {}) => me({ user: { id: 'u2', name: 'Priya Das', email: 'priya@sun.example', admin: false }, ...over })
const invoice = { id: 'i1', number: 'HMS/26-27/00042', issuedAt: '2026-12-20T10:00:00Z', dueAt: '2027-01-04T00:00:00Z', periodStart: '2027-01-04', periodEnd: '2028-01-03', taxPaise: 1799820, totalPaise: 11798800, paidPaise: 0, status: 'issued' }
const page = (s: Subscription) => ({ body: { subscription: s, plan: { name: 'Hospital Pro', cycle: 'yearly', pricePaise: 9999000, limits: { branches: 5, users: 150 } }, invoices: [invoice], usage: { logins: 12, branches: 1 }, gstin: '19ABCDE1234F1Z5', legalName: 'Sun Hospital' } })

function open(path: string, who: Me, routes: Parameters<typeof server>[1] = {}) {
  window.history.replaceState(null, '', path)
  const s = server('/api/v1/app', { 'GET /tenant': { body: { name: 'Sun Hospital', slug: 'sun', status: 'live' } }, 'GET /auth/me': { body: who }, ...routes })
  render(<HospitalApp />)
  return s
}

beforeEach(() => { vi.spyOn(window, 'scrollTo').mockImplementation(() => {}) })
afterEach(() => { vi.unstubAllGlobals() })

test('the admin’s subscription page: plan, renewal, usage, invoices and the PDF', async () => {
  const s = open('/subscription', me({ subscription: sub('due') }), { 'GET /subscription': page(sub('due')), 'GET /subscription/invoices/i1/pdf': { body: { url: 'https://files.example/i1.pdf' } } })
  await screen.findByText('Limits of Hospital Pro')
  screen.getByText('₹99,990 / year + GST')
  screen.getByText('9 days left')
  screen.getAllByText('₹1,17,988')
  screen.getByText('HMS/26-27/00042')
  screen.getByText('Unpaid')
  screen.getByRole('progressbar', { name: 'Staff logins' })
  screen.getByText(/Your subscription renews on .* 9 days left/)
  const tab = { opener: {}, location: { href: '' }, close: vi.fn() }
  vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
  await userEvent.click(screen.getByRole('button', { name: 'Download invoice HMS/26-27/00042' }))
  await waitFor(() => expect(tab.location.href).toBe('https://files.example/i1.pdf'))
  expect(s.count('GET /subscription/invoices/i1/pdf')).toBe(1)
})

test('grace: a red banner for the admin, none for staff', async () => {
  open('/', me({ subscription: sub('grace', -2) }))
  await screen.findByText('Your subscription was due on 4 Jan 2027.')
})

test('staff never see the banner or the subscription page', async () => {
  open('/subscription', staff({ subscription: sub('grace', -2) }))
  await screen.findByText('No access')
  expect(screen.queryByText('Your subscription was due on 4 Jan 2027.')).toBeNull()
  expect(screen.queryByRole('link', { name: 'Subscription' })).toBeNull()
})

test('ended: the admin gets the Renew screen, and the Subscription page still opens', async () => {
  open('/', me({ subscription: sub('expired', -8) }), { 'GET /subscription': page(sub('expired', -8)) })
  await screen.findByRole('heading', { name: 'Renew your subscription' })
  const nav = screen.getByRole('navigation', { name: 'Main' })
  expect(within(nav).getAllByRole('link').map((l) => l.textContent)).toEqual(['Subscription'])
  await userEvent.click(screen.getByRole('link', { name: 'Renew subscription' }))
  await screen.findByText('Your subscription ended on 4 Jan 2027')
  screen.getByRole('button', { name: 'Invoice — ₹1,17,988' })
})

test('ended: staff are told whom to call, and nothing else', async () => {
  open('/subscription', staff({ subscription: sub('expired', -8), contact: { name: 'Asha Rao', phone: '+919830012345' } }))
  await screen.findByRole('heading', { name: 'Your organisation’s subscription has ended' })
  screen.getByText('Asha Rao')
  expect(screen.getByRole('link', { name: 'Call Asha Rao' }).getAttribute('href')).toBe('tel:+919830012345')
  const nav = screen.getByRole('navigation', { name: 'Main' })
  expect(within(nav).queryAllByRole('link')).toHaveLength(0)
  screen.getAllByRole('button', { name: 'Sign out' })
})

test('a page refused with 402 asks who we are again and shows the ended screen', async () => {
  const s = open('/subscription', me({ subscription: sub('due') }), {
    'GET /subscription': fail(402, 'renew_only', 'Ended'),
    'GET /auth/me': [{ body: me({ subscription: sub('due') }) }, { body: staff({ subscription: sub('expired', -8), contact: null }) }],
  })
  await screen.findByRole('heading', { name: 'Your organisation’s subscription has ended' })
  expect(s.count('GET /auth/me')).toBe(2)
})
