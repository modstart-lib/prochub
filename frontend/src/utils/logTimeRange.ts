export interface LogTimeRangeOption {
  startTime?: unknown
  endTime?: unknown
}

export interface LogTimeRange {
  start: Date
  end: Date
  startTime: string
  endTime: string
}

const LOG_TIME_LAYOUT = /^(\d{4})-(\d{2})-(\d{2}) (\d{2}):(\d{2}):(\d{2})$/

const pad2 = (value: number) => String(value).padStart(2, '0')

// fmtDate formats a Date as the local "YYYY-MM-DD HH:mm:ss" value laydate
// accepts. Never use toISOString() here: that reports UTC and breaks laydate.
export function fmtDate(date: Date): string {
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${pad2(date.getHours())}:${pad2(date.getMinutes())}:${pad2(date.getSeconds())}`
}

// parseLocalDateTime parses a strict local "YYYY-MM-DD HH:mm:ss" string.
// Invalid calendar dates (such as February 30) are rejected.
export function parseLocalDateTime(value: unknown): Date | null {
  if (typeof value !== 'string') return null
  const match = LOG_TIME_LAYOUT.exec(value.trim())
  if (!match) return null
  const year = Number(match[1])
  const month = Number(match[2])
  const day = Number(match[3])
  const hour = Number(match[4])
  const minute = Number(match[5])
  const second = Number(match[6])
  const date = new Date(year, month - 1, day, hour, minute, second)
  if (
    date.getFullYear() !== year ||
    date.getMonth() !== month - 1 ||
    date.getDate() !== day ||
    date.getHours() !== hour ||
    date.getMinutes() !== minute ||
    date.getSeconds() !== second
  ) {
    return null
  }
  return date
}

function parseLogTimestamp(value: unknown): Date | null {
  if (typeof value !== 'string' || !value.trim()) return null
  const local = parseLocalDateTime(value)
  if (local) return local
  const ms = Date.parse(value)
  return Number.isNaN(ms) ? null : new Date(ms)
}

// resolveLogTimeRange applies the feedback page's requested range when present
// and falls back to the last 24 hours otherwise.
export function resolveLogTimeRange(option?: LogTimeRangeOption | null, now: Date = new Date()): LogTimeRange {
  const requestedStart = parseLocalDateTime(option?.startTime)
  const requestedEnd = parseLocalDateTime(option?.endTime)
  const end = requestedEnd ?? now
  const start = requestedStart ?? new Date(end.getTime() - 24 * 60 * 60 * 1000)
  return {
    start,
    end,
    startTime: fmtDate(start),
    endTime: fmtDate(end),
  }
}

// isLogTimeInRange checks a log timestamp (RFC3339 or local format) against
// the resolved range. Lines without a parseable timestamp are excluded.
export function isLogTimeInRange(value: unknown, start: Date, end: Date): boolean {
  const time = parseLogTimestamp(value)
  if (!time) return false
  const ms = time.getTime()
  return ms >= start.getTime() && ms <= end.getTime()
}
