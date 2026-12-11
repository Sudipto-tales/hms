import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { emptyCode } from './otp.ts'

type Props = { digits: string[]; onChange: (digits: string[]) => void; onComplete: (code: string) => void; disabled?: boolean; invalid?: boolean }

export function OtpInput({ digits, onChange, onComplete, disabled, invalid }: Props) {
  const { t } = useTranslation()
  const boxes = useRef<(HTMLInputElement | null)[]>([])
  const blank = digits.every((d) => !d)

  // A wrong code empties the boxes: start again from the first.
  useEffect(() => {
    if (blank && !disabled) boxes.current[0]?.focus()
  }, [blank, disabled])

  const fill = (next: string[], focus: number) => {
    onChange(next)
    boxes.current[focus]?.focus()
    if (next.every(Boolean)) onComplete(next.join(''))
  }
  const typed = (i: number, text: string) => {
    const only = text.replace(/\D/g, '')
    // A phone's autofill puts the whole code in one box.
    if (only.length >= 6) return fill(only.slice(0, 6).split(''), 5)
    const next = digits.with(i, only.slice(-1))
    fill(next, next[i] ? Math.min(i + 1, 5) : i)
  }

  return (
    <div className="grid grid-cols-6 gap-2">
      {emptyCode.map((_, i) => (
        <input
          key={i}
          ref={(el) => { boxes.current[i] = el }}
          className={`otp-box ${invalid ? 'invalid' : ''}`}
          inputMode="numeric"
          autoComplete={i === 0 ? 'one-time-code' : 'off'}
          aria-label={t('login.digit', { n: i + 1 })}
          aria-invalid={!!invalid}
          value={digits[i]}
          disabled={disabled}
          onFocus={(e) => e.target.select()}
          onChange={(e) => typed(i, e.target.value)}
          onKeyDown={(e) => { if (e.key === 'Backspace' && !digits[i] && i > 0) boxes.current[i - 1]?.focus() }}
          onPaste={(e) => {
            const code = e.clipboardData.getData('text').replace(/\D/g, '').slice(0, 6)
            e.preventDefault()
            if (code.length === 6) fill(code.split(''), 5)
          }}
        />
      ))}
    </div>
  )
}
