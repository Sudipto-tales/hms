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
