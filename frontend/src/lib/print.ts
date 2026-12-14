/** Prints only the sheet, on the paper size chosen. */
export function printSheet(el: HTMLElement | null, size: 'A4' | 'A5' | 'label') {
  if (!el) return
  const style = document.createElement('style')
  // Sample labels: 50 × 25 mm thermal rolls, one label a page.
  style.textContent = size === 'label' ? '@page { size: 50mm 25mm; margin: 0; }' : `@page { size: ${size}; margin: 12mm; }`
  document.head.appendChild(style)
  el.classList.add('print-area')
  window.print()
  setTimeout(() => { el.classList.remove('print-area'); style.remove() }, 500)
}
