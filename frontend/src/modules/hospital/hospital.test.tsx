import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'
import { fail, server } from '../../test/server.ts'
import HospitalApp from './HospitalApp.tsx'

const sun = { body: { name: 'Sun Hospital', slug: 'sun', status: 'setup' } }
const suspended = fail(423, 'hospital_suspended')

function open(reply: Parameters<typeof server>[1][string]) {
  const s = server('/api/v1/app', { 'GET /tenant': reply, 'GET /auth/me': fail(401, 'not_signed_in') })
  window.history.replaceState(null, '', '/')
  render(<HospitalApp />)
  return s
}
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

test('shows the hospital it belongs to', async () => {
  open(sun)
  await screen.findByText('Sun Hospital')
  await waitFor(() => expect(document.title).toBe('Sign in · Sun Hospital'))
})

test('unknown address', async () => {
  open(fail(404, 'hospital_not_found'))
  await screen.findByText('Hospital not found')
})

test('switched off', async () => {
  open(suspended)
  await screen.findByText('Access suspended')
})

test('an open page notices being switched off, and on again', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  const s = open(sun)
  await screen.findByText('Sun Hospital')
  s.set('GET /tenant', suspended)
  await act(() => vi.advanceTimersByTimeAsync(10_500))
  await screen.findByText('Access suspended')
  expect(screen.queryByText('Sun Hospital')).toBeNull()
  s.set('GET /tenant', sun)
  await act(() => vi.advanceTimersByTimeAsync(10_500))
  await screen.findByText('Sun Hospital')
})

test('a passing server problem does not hide the page; at first it offers a retry', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  const s = open(fail(500, 'server_error'))
  await screen.findByText('This could not be loaded.')
  s.set('GET /tenant', sun)
  await userEvent.setup({ advanceTimers: vi.advanceTimersByTime }).click(screen.getByRole('button', { name: 'Try again' }))
  await screen.findByText('Sun Hospital')
  s.set('GET /tenant', fail(500, 'server_error'))
  await act(() => vi.advanceTimersByTimeAsync(10_500))
  screen.getByText('Sun Hospital')
})

test('the hospital’s own name, logo and colours', async () => {
  const theme = { displayName: 'Sun Care', primary: '#be123c', accent: '#f97316', logoUrl: 'https://files/logo.png', faviconUrl: '', backgroundUrl: 'https://files/bg.jpg' }
  open({ body: { ...sun.body, theme } })
  await screen.findAllByText('Sun Care')
  expect(document.documentElement.style.getPropertyValue('--brand-600')).toBe('190 18 60')
  expect(document.querySelectorAll('img[src="https://files/logo.png"]').length).toBeGreaterThan(0)
  expect(document.querySelector('img[src="https://files/bg.jpg"]')).not.toBeNull()
})

test('no theme: the standard look', async () => {
  document.documentElement.style.setProperty('--brand-600', '1 2 3')
  open(sun)
  await screen.findByText('Sun Hospital')
  expect(document.documentElement.style.getPropertyValue('--brand-600')).toBe('')
})
