const steps = [50, 100, 200, 300, 400, 500, 600, 700, 800, 900, 950]

/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  darkMode: 'class',
  theme: {
    extend: {
      fontFamily: { sans: ['Inter', 'ui-sans-serif', 'system-ui', 'sans-serif'] },
      boxShadow: { card: '0 1px 2px rgb(15 23 42 / .04), 0 1px 3px rgb(15 23 42 / .06)' },
      // Classes copied from the demo say "teal"; a hospital's theme changes what that means.
      colors: { teal: Object.fromEntries(steps.map((s) => [s, `rgb(var(--brand-${s}) / <alpha-value>)`])) },
    },
  },
}
