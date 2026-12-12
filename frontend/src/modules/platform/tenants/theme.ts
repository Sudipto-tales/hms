import { whiteContrast } from '../../../lib/theme.ts'

export const PALETTES = [
  { key: 'teal', primary: '#0f766e', accent: '#f59e0b' },
  { key: 'ocean', primary: '#0369a1', accent: '#06b6d4' },
  { key: 'indigo', primary: '#4f46e5', accent: '#ec4899' },
  { key: 'rose', primary: '#be123c', accent: '#f97316' },
  { key: 'emerald', primary: '#047857', accent: '#84cc16' },
  { key: 'amber', primary: '#b45309', accent: '#0ea5e9' },
  { key: 'slate', primary: '#334155', accent: '#14b8a6' },
] as const

export type Look = { displayName: string; primary: string; accent: string }
export type PictureKind = 'logo' | 'background' | 'favicon'
/** Largest size, in KB. The API checks it too. */
export const PICTURES: Record<PictureKind, number> = { logo: 1024, background: 2048, favicon: 256 }

export const readable = (look: Look) => whiteContrast(look.primary) >= 4.5
