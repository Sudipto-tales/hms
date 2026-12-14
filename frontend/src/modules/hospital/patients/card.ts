export { qrSvg } from '../../../lib/qr.ts'
import type { Patient } from './patients.ts'

/** demo patient-card.js dataFrom: only basic, non-clinical details, safe in a link the patient shares. */
export type CardData = { n: string; m: string; a: number | string; g: string; b: string; al: string; ph: string; r: string; e: string; h: string; hp: string; br: string; lg: string }

export function cardOf(p: Patient, o: { hospital: string; branch: string }): CardData {
  return { n: p.name, m: p.mrn, a: p.age ?? '—', g: p.sex, b: p.blood ?? '—', al: p.allergies, ph: '•••• ' + p.phone.replace(/\D/g, '').slice(-4), r: p.registered,
    e: p.kin?.name ?? '', h: o.hospital, hp: '', br: o.branch, lg: '' }
}

const b64 = (s: string) => btoa(String.fromCharCode(...new TextEncoder().encode(s))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
const unb64 = (s: string) => new TextDecoder().decode(Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0)))

/** The card rides in the fragment, which browsers never send to a server; the hospital's sealed token follows "~". */
export const cardUrl = (d: CardData, token: string, origin = window.location.origin) => `${origin}/card#${b64(JSON.stringify(d))}~${token}`

export function decodeCard(hash: string): { card: CardData; token: string } | null {
  const [data, token = ''] = hash.replace(/^#/, '').split('~')
  try {
    const card = JSON.parse(unb64(data)) as CardData
    return card && typeof card.n === 'string' && card.n ? { card, token } : null
  } catch {
    return null
  }
}

const THEMES = [['#0f766e', '#0891b2', '#164e63'], ['#7c3aed', '#db2777', '#4c1d95'], ['#1d4ed8', '#0ea5e9', '#1e3a8a'], ['#b45309', '#e11d48', '#7c2d12']]
export const themeOf = (d: CardData) => THEMES[[...String(d.m || d.n)].reduce((a, c) => a + c.charCodeAt(0), 0) % THEMES.length]


export const cardInitials = (n: string) => String(n || '?').replace(/^Dr\.?\s+/, '').split(/\s+/).filter(Boolean).map((w) => w[0]).slice(0, 2).join('').toUpperCase()
export const memberSince = (d: string) => { try { return new Date(d).toLocaleDateString('en-IN', { month: 'short', year: 'numeric' }) } catch { return d } }
