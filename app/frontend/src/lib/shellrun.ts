// "Paste in shell": the commands an agent hands the user (its last turn's
// shell blocks, or text selected in its terminal) go to a shell session in
// the same folder, typed at the prompt without Enter: the user reads them
// and runs them.
import type { Session } from './api'
import { SHELL_PROFILE, inProjectFolder } from './shared'

type Info = Pick<Session, 'id' | 'projectId' | 'profileId' | 'mode' | 'worktreeId' | 'state'> & {
  busy?: boolean
  draft?: boolean
  lastEventAt?: unknown
  createdAt?: unknown
}

/** The two sessions work in the same folder: the same worktree, or both in
 * their project's folder. */
export function sameFolder(a: Info, b: Info): boolean {
  if (a.projectId !== b.projectId) return false
  if (inProjectFolder(a) || inProjectFolder(b)) return inProjectFolder(a) && inProjectFolder(b)
  return !!a.worktreeId && a.worktreeId === b.worktreeId
}

function when(s: Info): number {
  for (const v of [s.lastEventAt, s.createdAt]) {
    const n = typeof v === 'string' ? Date.parse(v) : NaN
    if (!Number.isNaN(n)) return n
  }
  return 0
}

/** The shell to paste into for agent: a live one in the same folder with
 * nothing running and nothing typed at its prompt, the most recently used
 * first; undefined
 * when there is none (a new one opens there). */
export function pickShell<S extends Info>(sessions: S[], agent: Info): S | undefined {
  return sessions
    .filter(
      (s) =>
        s.id !== agent.id &&
        s.profileId === SHELL_PROFILE &&
        s.state !== 'exited' &&
        s.state !== 'suspended' &&
        !s.busy &&
        !s.draft && // what it already holds would join the paste
        sameFolder(s, agent),
    )
    .sort((a, b) => when(b) - when(a))[0]
}

/** Where a new shell for agent opens: its worktree, or its project's folder. */
export function shellSpawnOptions(agent: Info): { mode: 'same' } | { worktreeId: string } {
  return !inProjectFolder(agent) && agent.worktreeId ? { worktreeId: agent.worktreeId } : { mode: 'same' }
}

/** The text to type: no control characters but newlines and tabs (an ESC
 * could end a bracketed paste early and run what follows), no trailing
 * newline (that would be Enter), Windows line ends folded. */
export function pasteText(text: string): string {
  return text
    .replace(/\r\n?/g, '\n')
    // eslint-disable-next-line no-control-regex
    .replace(/[\x00-\x08\x0b-\x1f\x7f]/g, '')
    .replace(/[ \t]+$/gm, '')
    .replace(/^\n+|\n+$/g, '')
}

/** A selection copied from an agent's terminal, as commands: prompts
 * ("$ ", "% ", "❯ ") and the indent the agent's TUI adds are dropped. */
export function selectionCommands(sel: string): string {
  const lines = pasteText(sel).split('\n')
  const indent = Math.min(...lines.filter((l) => l.trim()).map((l) => l.match(/^\s*/)![0].length))
  return lines
    .map((l) => l.slice(Number.isFinite(indent) ? indent : 0))
    .map((l) => l.replace(/^(?:[$%❯›>] )/, ''))
    .join('\n')
    .trim()
}

/** Why a command deserves a second look before Enter ("" none). */
export function riskOf(cmd: string): string {
  const rules: Array<[RegExp, string]> = [
    [/\brm\s+(-[a-zA-Z]*[rf][a-zA-Z]*\s+)+/, 'rm -rf'],
    [/(^|[;&|]\s*)sudo\b/m, 'sudo'],
    [/\bgit\s+push\b[^\n]*(\s--force(-with-lease)?\b|\s-f\b)/, 'git push --force'],
    [/\bgit\s+reset\s+--hard\b/, 'git reset --hard'],
    [/\bgit\s+clean\s+-[a-zA-Z]*f/, 'git clean -f'],
    [/\b(drop\s+(table|database|schema)|dropdb)\b/i, 'drop'],
    [/\b(curl|wget)\b[^\n|]*\|\s*(sudo\s+)?(ba|z)?sh\b/, 'curl | sh'],
    [/\bmkfs\b|\bdd\s+if=/, 'disk'],
  ]
  return rules.find(([re]) => re.test(cmd))?.[1] ?? ''
}

/** The first line of a command and how many more it has. */
export function commandHead(cmd: string): { head: string; more: number } {
  const lines = cmd.split('\n')
  return { head: lines[0], more: lines.length - 1 }
}
