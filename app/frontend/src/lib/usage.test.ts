import { describe, expect, it } from 'vitest'
import { liveWindow, peak, planUsage, usageLevel, pct, until, usd, agentLabel, unusualSpan, FIVE_HOURS, WEEK, totalCost, type Usage } from './usage'

const now = Date.parse('2026-12-04T12:00:00Z')
const zero = '0001-01-01T00:00:00Z'

describe('planUsage', () => {
  it('keeps the newest report per agent', () => {
    const older: Usage = { agent: 'claude', fiveHour: { usedPct: 10, resetsAt: '2026-12-04T15:00:00Z' }, at: '2026-12-04T11:00:00Z' }
    const newer: Usage = { agent: 'claude', fiveHour: { usedPct: 40, resetsAt: '2026-12-04T15:00:00Z' }, weekly: { usedPct: 20 }, at: '2026-12-04T11:30:00Z' }
    const codex: Usage = { agent: 'codex', weekly: { usedPct: 5, resetsAt: zero }, at: '2026-12-04T10:00:00Z' }
    const got = planUsage([{ usage: newer }, { usage: older }, { usage: codex }, {}, { usage: null }], now)
    expect(got.map((p) => [p.agent, p.fiveHour?.usedPct, p.weekly?.usedPct])).toEqual([
      ['claude', 40, 20],
      ['codex', undefined, 5],
    ])
  })
  it('skips windows that already started over and reports without limits', () => {
    const stale: Usage = { agent: 'claude', fiveHour: { usedPct: 99, resetsAt: '2026-12-04T11:59:00Z' }, at: '2026-12-04T07:00:00Z' }
    const costOnly: Usage = { agent: 'claude', costUsd: 1, contextPct: 30, at: '2026-12-04T11:59:00Z' }
    expect(planUsage([{ usage: stale }, { usage: costOnly }], now)).toEqual([])
  })
  it('adds what the daemon kept, newest wins', () => {
    const kept: Usage = { agent: 'claude', fiveHour: { usedPct: 70, resetsAt: '2026-12-04T15:00:00Z' }, at: '2026-12-04T11:00:00Z' }
    const grok: Usage = { agent: 'grok', weekly: { usedPct: 24 }, at: '2026-12-03T11:00:00Z' }
    const live: Usage = { agent: 'claude', fiveHour: { usedPct: 72, resetsAt: '2026-12-04T15:00:00Z' }, at: '2026-12-04T11:50:00Z' }
    expect(planUsage([], now, [kept, grok]).map((p) => [p.agent, p.fiveHour?.usedPct ?? p.weekly?.usedPct])).toEqual([
      ['claude', 70],
      ['grok', 24],
    ])
    expect(planUsage([{ usage: live }], now, [kept]).map((p) => p.fiveHour?.usedPct)).toEqual([72])
    const old: Usage = { ...live, at: '2026-12-04T10:00:00Z' }
    expect(planUsage([{ usage: old }], now, [kept]).map((p) => p.fiveHour?.usedPct)).toEqual([70])
  })
})

describe('peak', () => {
  it('is the window closest to its limit', () => {
    expect(peak({ fiveHour: { usedPct: 59 }, weekly: { usedPct: 80 } })).toEqual({ w: { usedPct: 80 }, weekly: true })
    expect(peak({ fiveHour: { usedPct: 59 }, weekly: { usedPct: 12 } })).toEqual({ w: { usedPct: 59 }, weekly: false })
    expect(peak({ fiveHour: { usedPct: 30 }, weekly: { usedPct: 30 } })?.weekly).toBe(false)
    expect(peak({ weekly: { usedPct: 5 } })?.weekly).toBe(true)
    expect(peak({})).toBeNull()
  })
})

describe('liveWindow', () => {
  it('keeps windows without a known reset', () => {
    expect(liveWindow({ usedPct: 3, resetsAt: zero }, now)).toEqual({ usedPct: 3, resetsAt: zero })
    expect(liveWindow({ usedPct: 3 }, now)).toEqual({ usedPct: 3 })
    expect(liveWindow(undefined, now)).toBeUndefined()
  })
})

describe('formatting', () => {
  it('levels', () => {
    expect([usageLevel(undefined), usageLevel(74.9), usageLevel(75), usageLevel(89), usageLevel(90)]).toEqual([
      'ok',
      'ok',
      'warn',
      'warn',
      'high',
    ])
  })
  it('percentages, costs and agents', () => {
    expect([pct(63.4), pct(63.5), pct(-1), pct(140)]).toEqual(['63%', '64%', '0%', '100%'])
    expect([usd(0.4), usd(12.3456)]).toEqual(['$0.40', '$12.35'])
    expect([agentLabel('claude'), agentLabel('codex'), agentLabel('x')]).toEqual(['Claude', 'Codex', 'x'])
  })
  it('unusual window lengths', () => {
    expect(unusualSpan({ usedPct: 1 }, FIVE_HOURS)).toBeNull()
    expect(unusualSpan({ usedPct: 1, minutes: 300 }, FIVE_HOURS)).toBeNull()
    expect(unusualSpan({ usedPct: 1, minutes: 10080 }, WEEK)).toBeNull()
    expect(unusualSpan({ usedPct: 1, minutes: 43200 }, WEEK)).toBe('30d')
    expect(unusualSpan({ usedPct: 1, minutes: 120 }, FIVE_HOURS)).toBe('2h')
    expect(unusualSpan({ usedPct: 1, minutes: 90 }, FIVE_HOURS)).toBe('90m')
  })
  it('time until a reset', () => {
    expect(until('2026-12-04T12:04:10Z', now)).toBe('5 min')
    expect(until('2026-12-04T14:10:00Z', now)).toBe('2 h 10 min')
    expect(until('2026-12-04T15:00:00Z', now)).toBe('3 h')
    expect(until('2026-12-07T16:00:00Z', now)).toBe('3 d 4 h')
    expect(until('2026-12-06T12:00:00Z', now)).toBe('2 d')
    expect([until(undefined, now), until(zero, now), until('2026-12-04T11:00:00Z', now), until('nope', now)]).toEqual([
      '',
      '',
      '',
      '',
    ])
  })
})

describe('totalCost', () => {
  const u = (costUsd?: number): Usage => ({ agent: 'claude', costUsd, at: '2026-12-05T10:00:00Z' })
  it('adds the live sessions that report a cost', () => {
    expect(totalCost([])).toBeNull()
    expect(totalCost([{ state: 'running', usage: u() }, { state: 'idle' }])).toBeNull()
    expect(
      totalCost([
        { state: 'running', usage: u(1.25) },
        { state: 'idle', usage: u(2) },
        { state: 'exited', usage: u(100) },
        { state: 'idle', usage: u(Number.NaN) },
      ]),
    ).toBe(3.25)
  })
})
