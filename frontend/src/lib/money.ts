const format = new Intl.NumberFormat('en-IN', { style: 'currency', currency: 'INR', minimumFractionDigits: 0, maximumFractionDigits: 2 })

export const inr = (paise: number) => format.format(paise / 100)

/** Rupees typed in a form, as paise. Empty or not a number: NaN. */
export function toPaise(rupees: string) {
  const v = rupees.trim().replace(/,/g, '')
  if (!/^\d+(\.\d{1,2})?$/.test(v)) return Number.NaN
  const [whole, frac = ''] = v.split('.')
  return Number(whole) * 100 + Number(frac.padEnd(2, '0'))
}

export const rupeesOf = (paise: number) => (paise % 100 === 0 ? String(paise / 100) : (paise / 100).toFixed(2))

export const today = () => {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/** UTR as the server keeps it: no spaces, capitals. */
export const cleanUTR = (s: string) => s.replace(/\s+/g, '').toUpperCase()

const ONES = ['', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten', 'Eleven', 'Twelve', 'Thirteen', 'Fourteen', 'Fifteen', 'Sixteen', 'Seventeen', 'Eighteen', 'Nineteen']
const TENS = ['', '', 'Twenty', 'Thirty', 'Forty', 'Fifty', 'Sixty', 'Seventy', 'Eighty', 'Ninety']
const upTo99 = (n: number) => (n < 20 ? ONES[n] : `${TENS[Math.floor(n / 10)]}${n % 10 ? ' ' + ONES[n % 10] : ''}`)
const upTo999 = (n: number) => [n >= 100 ? `${ONES[Math.floor(n / 100)]} Hundred` : '', upTo99(n % 100)].filter(Boolean).join(' ')

/** Indian-system words for a bill: 123456.50 → "One Lakh Twenty Three Thousand Four Hundred Fifty Six Rupees and Fifty Paise only". */
export function amountInWords(paise: number) {
  let r = Math.floor(paise / 100)
  const p = paise % 100
  const parts: string[] = []
  for (const [size, name] of [[1e7, 'Crore'], [1e5, 'Lakh'], [1e3, 'Thousand']] as const) {
    if (r >= size) {
      parts.push(`${size === 1e7 ? amountInWords(Math.floor(r / size) * 100).replace(/ Rupees only$/, '') : upTo99(Math.floor(r / size))} ${name}`)
      r %= size
    }
  }
  if (r) parts.push(upTo999(r))
  const rupees = parts.join(' ') || 'Zero'
  return `${rupees} Rupees${p ? ` and ${upTo99(p)} Paise` : ''} only`
}
