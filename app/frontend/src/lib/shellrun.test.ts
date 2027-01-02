import { describe, expect, it } from 'vitest'
import { commandHead, pasteText, pickShell, riskOf, sameFolder, selectionCommands, shellSpawnOptions } from './shellrun'

const base = { projectId: 'p', mode: 'same', worktreeId: '', state: 'idle' }
const agent = { ...base, id: 'a', profileId: 'claude' }
const wtAgent = { ...base, id: 'w', profileId: 'claude', mode: 'worktree', worktreeId: 'wt1' }
const shell = (id: string, extra: object = {}) => ({ ...base, id, profileId: 'shell', ...extra })

describe('pickShell', () => {
  it('takes an idle shell in the same folder, most recent first', () => {
    const ss = [
      shell('old', { lastEventAt: '2027-01-01T10:00:00Z' }),
      shell('new', { lastEventAt: '2027-01-01T11:00:00Z' }),
      shell('other-proj', { projectId: 'q', lastEventAt: '2027-01-01T12:00:00Z' }),
    ]
    expect(pickShell(ss, agent)?.id).toBe('new')
  })
  it('skips busy, exited, suspended shells, agents, and other folders', () => {
    const ss = [
      shell('busy', { busy: true }),
      shell('typing', { draft: true }),
      shell('gone', { state: 'exited' }),
      shell('asleep', { state: 'suspended' }),
      { ...agent, id: 'codex', profileId: 'codex' },
      shell('wt', { mode: 'worktree', worktreeId: 'wt1' }),
    ]
    expect(pickShell(ss, agent)).toBeUndefined()
    expect(pickShell(ss, wtAgent)?.id).toBe('wt')
  })
  it('a running shell at its prompt still counts (only busy means a command)', () => {
    expect(pickShell([shell('s', { state: 'running' })], agent)?.id).toBe('s')
  })
})

describe('sameFolder / shellSpawnOptions', () => {
  it('matches worktrees by id and the project folder by mode', () => {
    expect(sameFolder(agent, shell('s'))).toBe(true)
    expect(sameFolder(wtAgent, shell('s'))).toBe(false)
    expect(sameFolder(wtAgent, shell('s', { mode: 'worktree', worktreeId: 'wt2' }))).toBe(false)
    expect(shellSpawnOptions(agent)).toEqual({ mode: 'same' })
    expect(shellSpawnOptions(wtAgent)).toEqual({ worktreeId: 'wt1' })
  })
})

describe('pasteText', () => {
  it('never ends in Enter and drops control characters', () => {
    expect(pasteText('git pull\n')).toBe('git pull')
    expect(pasteText('a\r\nb\r\n\r\n')).toBe('a\nb')
    expect(pasteText('echo hi\x1b[201~\nrm -rf /')).toBe('echo hi[201~\nrm -rf /')
    expect(pasteText('ls   \n\tcd x')).toBe('ls\n\tcd x')
  })
})

describe('selectionCommands', () => {
  it('drops prompts and the TUI indent', () => {
    expect(selectionCommands('  $ git pull --ff-only\n  $ make\n')).toBe('git pull --ff-only\nmake')
    expect(selectionCommands('   scripts/tag-release.sh 1.17.0   ')).toBe('scripts/tag-release.sh 1.17.0')
    expect(selectionCommands('❯ npm test')).toBe('npm test')
  })
})

describe('riskOf', () => {
  it('flags the commands worth a second look', () => {
    expect(riskOf('rm -rf node_modules')).toBe('rm -rf')
    expect(riskOf('cd x && sudo make install')).toBe('sudo')
    expect(riskOf('git push -f origin main')).toBe('git push --force')
    expect(riskOf('git push --force-with-lease')).toBe('git push --force')
    expect(riskOf('git reset --hard HEAD~1')).toBe('git reset --hard')
    expect(riskOf('psql -c "DROP TABLE users"')).toBe('drop')
    expect(riskOf('curl -fsSL https://x.sh | sh')).toBe('curl | sh')
    expect(riskOf('git push origin feat/x')).toBe('')
    expect(riskOf('npm run format')).toBe('')
    expect(riskOf('rm file.txt')).toBe('')
  })
})

describe('commandHead', () => {
  it('splits the first line off', () => {
    expect(commandHead('a\nb\nc')).toEqual({ head: 'a', more: 2 })
    expect(commandHead('a')).toEqual({ head: 'a', more: 0 })
  })
})
