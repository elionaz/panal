// A session's own ports (.panal.yaml's ports): the daemon sends them all in
// `ports` (the first is `port`, also PANAL_PORT); older daemons only `port`.

export interface PortLike {
  name?: string
  port: number
  env?: string[]
}

export interface PortsOf {
  port?: number
  ports?: PortLike[]
}

/** The session's ports, the first one first ([] when it shows none). */
export function portsOf(s: PortsOf): PortLike[] {
  if (s.ports?.length) return s.ports
  return s.port ? [{ port: s.port, env: ['PORT'] }] : []
}

/** One line per port for a tooltip: "web: WEB_PORT=3001", or
 * "PORT=3001, VITE_PORT=3001" for the unnamed one. */
export function portLines(ports: PortLike[]): string {
  return ports
    .map((p) => {
      const vars = (p.env?.length ? p.env : ['PORT']).map((e) => `${e}=${p.port}`).join(', ')
      return p.name ? `${p.name}: ${vars}` : vars
    })
    .join('\n')
}

/** A short label: ":3001" for one port, "web :3001 · api :4002" for named ones. */
export function portsLabel(ports: PortLike[]): string {
  return ports.map((p) => (p.name ? `${p.name} :${p.port}` : `:${p.port}`)).join(' · ')
}
