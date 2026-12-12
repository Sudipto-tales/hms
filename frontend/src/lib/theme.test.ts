import { afterEach, expect, test } from 'vitest'
import { applyTheme, shades, whiteContrast } from './theme.ts'

const look = { displayName: 'Sun', primary: '#4f46e5', accent: '#ec4899', logoUrl: '', faviconUrl: 'https://files/f.png', backgroundUrl: '' }
afterEach(() => applyTheme(null))

test('shades: 600 is the colour itself, lighter above, darker below', () => {
  const s = shades('#4f46e5')
  expect(s[600]).toBe('79 70 229')
  expect(s[50]).toBe('243 242 253')
  expect(s[950]).toBe('28 25 80')
})

test('contrast of white text, as the API counts it', () => {
  expect(whiteContrast('#ffffff')).toBeCloseTo(1)
  expect(whiteContrast('#000000')).toBeCloseTo(21)
  expect(whiteContrast('#0f766e')).toBeGreaterThan(4.5)
  expect(whiteContrast('#f59e0b')).toBeLessThan(4.5)
})

test('a theme colours the page and sets the icon; none puts the standard back', () => {
  document.head.innerHTML = '<link rel="icon" type="image/svg+xml" href="/favicon.svg">'
  applyTheme(look)
  const root = document.documentElement.style
  expect(root.getPropertyValue('--brand-600')).toBe('79 70 229')
  expect(document.querySelector('link[rel=icon]')!.getAttribute('href')).toBe('https://files/f.png')
  applyTheme(null)
  expect(root.getPropertyValue('--brand-600')).toBe('')
  expect(document.querySelector('link[rel=icon]')!.getAttribute('href')).toBe('/favicon.svg')
})
