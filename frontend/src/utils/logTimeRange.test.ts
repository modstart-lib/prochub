import assert from 'node:assert/strict'
import { fmtDate, isLogTimeInRange, parseLocalDateTime, resolveLogTimeRange } from './logTimeRange'

// Unit test for the feedback log time range helper. Run with tsx:
//   npx tsx frontend/src/utils/logTimeRange.test.ts

// Local wall-clock formatting must match the laydate range format.
const sample = new Date(2026, 11, 25, 9, 5, 7, 999)
assert.equal(fmtDate(sample), '2026-12-25 09:05:07')

// Only strict local "YYYY-MM-DD HH:mm:ss" strings are accepted.
const parsed = parseLocalDateTime('2026-12-25 09:05:07')
assert.ok(parsed)
assert.equal(parsed.getTime(), new Date(2026, 11, 25, 9, 5, 7).getTime())
assert.equal(parseLocalDateTime('2026-12-25T09:05:07.000Z'), null)
assert.equal(parseLocalDateTime('2026-02-30 09:05:07'), null)
assert.equal(parseLocalDateTime(''), null)

// The option range is used as-is and returned in local laydate format, never ISO.
const selected = resolveLogTimeRange(
  { startTime: '2026-12-24 09:00:00', endTime: '2026-12-24 18:30:00' },
  new Date(2026, 11, 25, 12, 0, 0)
)
assert.equal(selected.startTime, '2026-12-24 09:00:00')
assert.equal(selected.endTime, '2026-12-24 18:30:00')

// Missing or malformed options fall back to the last 24 hours.
const now = new Date(2026, 11, 25, 12, 0, 0)
const fallback = resolveLogTimeRange(undefined, now)
assert.equal(fallback.startTime, '2026-12-24 12:00:00')
assert.equal(fallback.endTime, '2026-12-25 12:00:00')
const invalid = resolveLogTimeRange(
  { startTime: '2026-12-24T09:00:00.000Z', endTime: 'garbage' },
  now
)
assert.equal(invalid.startTime, '2026-12-24 12:00:00')
assert.equal(invalid.endTime, '2026-12-25 12:00:00')

// Process log timestamps (RFC3339) are compared against the selected range.
const range = resolveLogTimeRange({
  startTime: '2026-12-24 09:00:00',
  endTime: '2026-12-24 18:00:00',
})
const inRange = new Date(2026, 11, 24, 10, 0, 0).toISOString()
const atEnd = new Date(2026, 11, 24, 18, 0, 0).toISOString()
const afterEnd = new Date(2026, 11, 24, 18, 0, 1).toISOString()
assert.equal(isLogTimeInRange(inRange, range.start, range.end), true)
assert.equal(isLogTimeInRange(atEnd, range.start, range.end), true)
assert.equal(isLogTimeInRange(afterEnd, range.start, range.end), false)
assert.equal(isLogTimeInRange('', range.start, range.end), false)

console.log('logTimeRange tests passed')
