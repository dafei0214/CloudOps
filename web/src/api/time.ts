// Time formatting helpers (no imports, shared by the API layer and stores).

export function fmtTime(t?: string | null) {
  if (!t) return '-'
  const d = new Date(t)
  if (d.getFullYear() < 2000) return '-'
  const p = (x: number) => String(x).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

// fmtInZone formats an instant in a given IANA zone (falls back to a fixed
// UTC offset, then to the browser zone): "2026-11-30 14:00:00".
export function fmtInZone(t: string | number | Date | null | undefined, tz?: string, offset?: number | null) {
  if (!t) return '-'
  const d = new Date(t)
  if (isNaN(d.getTime()) || d.getFullYear() < 2000) return '-'
  if (tz) {
    try {
      return new Intl.DateTimeFormat('sv-SE', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false }).format(d)
    } catch {}
  }
  if (offset != null) return new Date(d.getTime() + offset * 1000).toISOString().replace('T', ' ').slice(0, 19)
  return fmtTime(d.toISOString())
}
