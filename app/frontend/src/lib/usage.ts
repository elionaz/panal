// What the agents report of their usage (SessionInfo.usage, session.usage
// events): the plan's limit windows belong to the agent's account, so the
// sidebar shows the newest report per agent; the context and cost belong to
// each session.

export interface UsageWindow {
  usedPct: number
  /** ISO time; absent or the zero time when unknown. */
  resetsAt?: string
  /** How long the window is; absent when it is the usual one (5 hours, a week). */
  minutes?: number
}

export interface Usage {
  agent: string
  fiveHour?: UsageWindow
  weekly?: UsageWindow
  costUsd?: number
  contextPct?: number
  at: string
}

/** The plan limits of one agent's account, from its newest report. */
export interface PlanUsage {
  agent: string
  fiveHour?: UsageWindow
  weekly?: UsageWindow
  at: string
}

/** A time that says something (Go's zero time does not). */
function when(iso: string | undefined): number | null {
  if (!iso) return null
  const ms = Date.parse(iso)
  return Number.isNaN(ms) || ms <= 0 ? null : ms
}

/** w, unless its window already started over (what it says is old). */
export function liveWindow(w: UsageWindow | undefined, now: number): UsageWindow | undefined {
  if (!w) return undefined
  const reset = when(w.resetsAt)
  return reset !== null && reset <= now ? undefined : w
}

/** The newest plan limits per agent among sessions' reports and what the
 * daemon kept of each agent (usage.plans: still there once the agent's last
 * session is gone), by agent name. */
export function planUsage(
  sessions: readonly { usage?: Usage | null }[],
  now: number,
  kept: readonly Usage[] = [],
): PlanUsage[] {
  const by = new Map<string, PlanUsage>()
  for (const u of [...kept, ...sessions.map((s) => s.usage)]) {
    if (!u) continue
    const fiveHour = liveWindow(u.fiveHour, now)
    const weekly = liveWindow(u.weekly, now)
    if (!fiveHour && !weekly) continue
    const prev = by.get(u.agent)
    if (prev && (when(prev.at) ?? 0) >= (when(u.at) ?? 0)) continue
    by.set(u.agent, { agent: u.agent, fiveHour, weekly, at: u.at })
  }
  return [...by.values()].sort((a, b) => a.agent.localeCompare(b.agent))
}

/** The window of p closest to its limit (the one the strip shows), and
 * whether it is the long one; null when p has none. */
export function peak(p: { fiveHour?: UsageWindow; weekly?: UsageWindow }): { w: UsageWindow; weekly: boolean } | null {
  const { fiveHour, weekly } = p
  if (fiveHour && (!weekly || fiveHour.usedPct >= weekly.usedPct)) return { w: fiveHour, weekly: false }
  return weekly ? { w: weekly, weekly: true } : null
}

export type UsageLevel = 'ok' | 'warn' | 'high'

/** How close a window is to its limit: warn from 75%, high from 90%. */
export function usageLevel(pct: number | undefined): UsageLevel {
  if (pct === undefined) return 'ok'
  if (pct >= 90) return 'high'
  if (pct >= 75) return 'warn'
  return 'ok'
}

/** A percentage as shown: whole, 0-100. */
export function pct(p: number): string {
  return `${Math.round(Math.min(Math.max(p, 0), 100))}%`
}

/** How long until iso, short ("2 h 10 min", "3 d 4 h", "5 min"); "" when unknown or past. */
export function until(iso: string | undefined, now: number): string {
  const t = when(iso)
  if (t === null || t <= now) return ''
  const min = Math.ceil((t - now) / 60000)
  if (min < 60) return `${min} min`
  const h = Math.floor(min / 60)
  if (h < 24) {
    const m = min % 60
    return m ? `${h} h ${m} min` : `${h} h`
  }
  const d = Math.floor(h / 24)
  const rh = h % 24
  return rh ? `${d} d ${rh} h` : `${d} d`
}

export const FIVE_HOURS = 5 * 60
export const WEEK = 7 * 24 * 60

/** How long w is, when that isn't usual minutes ("30d", "2h", "90m"); null otherwise. */
export function unusualSpan(w: UsageWindow, usual: number): string | null {
  const m = w.minutes
  if (!m || m <= 0 || m === usual) return null
  if (m % (24 * 60) === 0) return `${m / (24 * 60)}d`
  if (m % 60 === 0) return `${m / 60}h`
  return `${m}m`
}

/** What the live sessions cost so far (estimated, list price); null when none reported a cost. */
export function totalCost(sessions: readonly { state?: string; usage?: Usage | null }[]): number | null {
  let sum: number | null = null
  for (const s of sessions) {
    const c = s.usage?.costUsd
    if (s.state === 'exited' || c === undefined || !Number.isFinite(c) || c < 0) continue
    sum = (sum ?? 0) + c
  }
  return sum
}

/** A cost in dollars as shown ("$0.42", "$12.30"). */
export function usd(c: number): string {
  return `$${c.toFixed(2)}`
}

/** The agent's name as shown in the usage strip. */
export function agentLabel(agent: string): string {
  switch (agent) {
    case 'claude':
      return 'Claude'
    case 'codex':
      return 'Codex'
    default:
      return agent
  }
}
