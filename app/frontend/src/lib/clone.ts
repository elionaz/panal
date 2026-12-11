/** The folder a repository is cloned into, as the daemon names it
 * (gitx.CloneURL): "" while what was typed names no repository. */
export function repoFolder(src: string): string {
  let s = src.trim()
  if (!s || s.startsWith('-') || /\s/.test(s)) return ''
  const gh = /^https?:\/\/github\.com\/([^/]+)\/([^/]+)/.exec(s)
  if (gh) s = gh[2]
  s = s.replace(/\/+$/, '').replace(/\.git$/, '')
  const i = Math.max(s.lastIndexOf('/'), s.lastIndexOf(':'))
  const name = i >= 0 ? s.slice(i + 1) : s
  return name === '.' || name === '..' ? '' : name
}

/** Where to offer cloning: the folder that holds the most recently added
 * project, else home. */
export function suggestedCloneDir(projects: { path: string; addedAt?: unknown }[], home: string): string {
  const last = [...projects].sort((a, b) => String(b.addedAt ?? '').localeCompare(String(a.addedAt ?? '')))[0]
  if (!last) return home
  const i = last.path.replace(/\/+$/, '').lastIndexOf('/')
  return i > 0 ? last.path.slice(0, i) : home
}

/** dir joined with name, for showing where the clone goes. */
export function joinPath(dir: string, name: string): string {
  return dir.replace(/\/+$/, '') + '/' + name
}

/** A new project's folder name, as the daemon checks it (gitx.FolderName):
 * "" when it cannot be one. */
export function folderName(name: string): string {
  const n = name.trim()
  if (!n || n === '.' || n === '..' || n.startsWith('-') || /[/\\\x00-\x1f]/.test(n) || n.length > 200) return ''
  return n
}
