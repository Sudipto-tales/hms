import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { expect, test, vi } from 'vitest'
import { ApiError } from '../lib/api.ts'
import { Table } from './display.tsx'
import { ErrorBoundary } from './ErrorBoundary.tsx'
import { Field } from './form.tsx'
import { Menu, MenuItem } from './Menu.tsx'
import { Modal } from './Modal.tsx'
import { emptyCode } from './otp.ts'
import { OtpInput } from './OtpInput.tsx'
import { useSubmit } from './useSubmit.ts'

function Otp({ done }: { done: (c: string) => void }) {
  const [d, setD] = useState(emptyCode)
  return <OtpInput digits={d} onChange={setD} onComplete={done} />
}
const boxes = () => screen.getAllByRole<HTMLInputElement>('textbox')

test('code boxes: typing moves on, letters are ignored, Backspace goes back', async () => {
  const done = vi.fn()
  render(<Otp done={done} />)
  expect(document.activeElement).toBe(boxes()[0])
  await userEvent.keyboard('1a2')
  expect(boxes().map((b) => b.value).join('')).toBe('12')
  await userEvent.keyboard('{Backspace}{Backspace}')
  expect(boxes().map((b) => b.value).join('')).toBe('1')
  await userEvent.keyboard('23456')
  expect(done).toHaveBeenCalledExactlyOnceWith('123456')
})

test('code boxes: pasting "123 456" fills them; a short paste does nothing', async () => {
  const done = vi.fn()
  render(<Otp done={done} />)
  await userEvent.paste('12')
  expect(done).not.toHaveBeenCalled()
  await userEvent.paste('123 456')
  expect(done).toHaveBeenCalledExactlyOnceWith('123456')
})

function Form({ save, close = () => {} }: { save: () => Promise<void>; close?: () => void }) {
  const submit = useSubmit()
  const [name, setName] = useState('')
  return (
    <Modal title="Edit" submit={submit} onSubmit={() => void submit.run(save)} onClose={close}>
      <Field label="Name" value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} />
      {submit.error}
    </Modal>
  )
}

test('form: error under its field, typed text kept, cursor in the bad field', async () => {
  render(<Form save={async () => { throw new ApiError(422, 'invalid_input', 'Fix', { name: 'Too long.' }) }} />)
  await userEvent.type(screen.getByLabelText('Name'), 'abc{Enter}')
  const input = screen.getByLabelText<HTMLInputElement>('Name')
  expect(input.value).toBe('abc')
  expect(input.getAttribute('aria-invalid')).toBe('true')
  expect(document.getElementById(input.getAttribute('aria-describedby')!)?.textContent).toBe('Too long.')
  expect(document.activeElement).toBe(input)
})

test('form: two submits save once; Save is off and Escape does nothing meanwhile', async () => {
  let finish = () => {}
  const save = vi.fn(() => new Promise<void>((r) => { finish = r }))
  const close = vi.fn()
  render(<Form save={save} close={close} />)
  await userEvent.keyboard('{Enter}{Enter}{Escape}')
  expect(save).toHaveBeenCalledTimes(1)
  expect(close).not.toHaveBeenCalled()
  const button = screen.getByRole<HTMLButtonElement>('button', { name: 'Save' })
  expect(button.disabled).toBe(true)
  finish()
  await vi.waitFor(() => expect(button.disabled).toBe(false))
  await userEvent.keyboard('{Escape}')
  expect(close).toHaveBeenCalledTimes(1)
})

test('form: cancelling the password dialog shows no error', async () => {
  render(<Form save={async () => { throw new ApiError(403, 'cancelled', 'Please confirm') }} />)
  await userEvent.keyboard('{Enter}')
  expect(screen.queryByText('Please confirm')).toBeNull()
})

test('dialog keeps Tab inside', async () => {
  render(<><button>outside</button><Form save={async () => {}} /></>)
  for (let i = 0; i < 8; i++) {
    await userEvent.tab()
    expect(screen.getByRole('dialog').contains(document.activeElement)).toBe(true)
  }
})

test('menu: opens, arrows move, picks, Escape closes and returns focus', async () => {
  const pick = vi.fn()
  render(<Menu label="More" trigger="…">{(close) => <><MenuItem onClick={close}>A</MenuItem><MenuItem onClick={() => { pick(); close() }}>B</MenuItem></>}</Menu>)
  const trigger = screen.getByRole('button', { name: 'More' })
  await userEvent.click(trigger)
  await userEvent.keyboard('{ArrowDown}{Enter}')
  expect(pick).toHaveBeenCalledTimes(1)
  expect(screen.queryByRole('menu')).toBeNull()
  await userEvent.click(trigger)
  await userEvent.keyboard('{Escape}')
  expect(screen.queryByRole('menu')).toBeNull()
  expect(document.activeElement).toBe(trigger)
})

test('an empty table says so', () => {
  render(<Table columns={[{ head: 'Name', cell: () => '' }]} rows={[]} rowKey={() => ''} />)
  screen.getByText('Nothing to show.')
})

test('a crash stays inside its boundary', () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  const Bad = () => { throw new Error('x') }
  render(<><p>still here</p><ErrorBoundary><Bad /></ErrorBoundary></>)
  screen.getByText('still here')
  screen.getByText('Something went wrong on this page.')
})
