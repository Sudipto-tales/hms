/** A round number at or above the largest value, so the axis reads cleanly. */
export function niceMax(v: number) {
  if (v <= 0) return 1
  const p = 10 ** Math.floor(Math.log10(v))
  return [1, 2, 2.5, 4, 5, 10].map((m) => m * p).find((m) => m >= v && (p > 1 || Number.isInteger(m))) ?? 10 * p
}
