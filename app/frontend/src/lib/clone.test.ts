import { describe, expect, it } from 'vitest'
import { folderName, joinPath, repoFolder, suggestedCloneDir } from './clone'

describe('repoFolder', () => {
  it('names the folder like the daemon', () => {
    expect(repoFolder('elionaz/panal')).toBe('panal')
    expect(repoFolder('https://github.com/elionaz/panal')).toBe('panal')
    expect(repoFolder('https://github.com/elionaz/panal.git')).toBe('panal')
    expect(repoFolder('https://github.com/elionaz/panal/tree/main/docs')).toBe('panal')
    expect(repoFolder('git@github.com:elionaz/panal.git')).toBe('panal')
    expect(repoFolder('ssh://git@host.example/team/app.git/')).toBe('app')
    expect(repoFolder('  ')).toBe('')
    expect(repoFolder('--upload-pack=x')).toBe('')
    expect(repoFolder('a b')).toBe('')
  })
})

describe('suggestedCloneDir', () => {
  it('is the folder of the newest project, else home', () => {
    expect(suggestedCloneDir([], '/Users/me')).toBe('/Users/me')
    expect(
      suggestedCloneDir(
        [
          { path: '/Users/me/old/a', addedAt: '2026-01-01T00:00:00Z' },
          { path: '/Users/me/Dev/b', addedAt: '2026-06-01T00:00:00Z' },
        ],
        '/Users/me',
      ),
    ).toBe('/Users/me/Dev')
  })
  it('joins', () => expect(joinPath('/Users/me/Dev/', 'panal')).toBe('/Users/me/Dev/panal'))
})

describe('folderName', () => {
  it('takes one folder name', () => {
    expect(folderName('  my-app ')).toBe('my-app')
    for (const bad of ['', '.', '..', '-x', 'a/b', 'a\\b', 'a\nb']) expect(folderName(bad)).toBe('')
  })
})
