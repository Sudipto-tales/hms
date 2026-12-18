import { store } from './store.ts'

/** A hospital's look. Links are empty when there is no picture. */
export type Theme = { displayName: string; primary: string; accent: string; logoUrl: string; faviconUrl: string; backgroundUrl: string }

const channels = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16))

/** How much white (above 0) or black (below 0) is mixed in. Buttons are 600, so that is the color itself. */
const MIX: Record<number, number> = { 50: 0.93, 100: 0.85, 200: 0.7, 300: 0.5, 400: 0.3, 500: 0.12, 600: 0, 700: -0.15, 800: -0.3, 900: -0.45, 950: -0.65 }

export function shades(primary: string): Record<number, string> {
  const rgb = channels(primary)
  return Object.fromEntries(Object.entries(MIX).map(([step, m]) => [step, rgb.map((c) => Math.round(m > 0 ? c + (255 - c) * m : c * (1 + m))).join(' ')]))
}

/** WCAG contrast of white text on this color. The API checks it too. */
export function whiteContrast(hex: string) {
  const [r, g, b] = channels(hex).map((c) => c / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))
  return 1.05 / (0.2126 * r + 0.7152 * g + 0.0722 * b + 0.05)
}

/** Light and dark; remembered in this browser. Gives back whether it is dark now. */
export function flipTheme() {
  const dark = document.documentElement.classList.toggle('dark')
  store.set('hms-theme', dark ? 'dark' : 'light')
  return dark
}

/** Colors the page; null goes back to the standard look. Classes that say "teal" follow. */
export function applyTheme(theme: Theme | null) {
  const { style } = document.documentElement
  const made = theme && shades(theme.primary)
  for (const step of Object.keys(MIX)) {
    if (made) style.setProperty(`--brand-${step}`, made[Number(step)])
    else style.removeProperty(`--brand-${step}`)
  }
  const icon = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!icon) return
  icon.type = theme?.faviconUrl ? '' : 'image/svg+xml'
  icon.setAttribute('href', theme?.faviconUrl || '/favicon.svg')
}
