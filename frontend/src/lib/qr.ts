import qrcode from 'qrcode-generator'

/** qrcode-generator builds the SVG from the text alone; no user markup goes in. */
export function qrSvg(text: string) {
  const q = qrcode(0, 'M')
  q.addData(text)
  q.make()
  return q.createSvgTag({ cellSize: 3, margin: 0, scalable: true })
}
