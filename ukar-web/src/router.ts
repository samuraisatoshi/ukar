export type Route =
  | '/'
  | '/board'
  | '/sprints'
  | '/epics'
  | '/roadmap'
  | '/explorer'
  | '/codebase'
  | '/ontology'
  | '/governance'
  | '/providers'
  | '/workspaces'
  | '/agents'
  | '/deploy'
  | '/health'

export type NavSectionId = 'operar' | 'workspaces'

export interface RouteConfig {
  path: Route
  label: string
  sub: string
  icon: string
  section: NavSectionId
}

export interface NavSection {
  id: NavSectionId
  label: string
}

/** Sidebar groups, in display order. */
export const NAV_SECTIONS: NavSection[] = [
  { id: 'workspaces', label: 'Workspaces' },
  { id: 'operar', label: 'Operate' },
]

export const ROUTES: RouteConfig[] = [
  { path: '/', label: 'Mission Control', sub: 'live workspace overview', icon: 'grid', section: 'operar' },
  { path: '/board', label: 'Board', sub: 'interactive kanban', icon: 'board', section: 'operar' },
  { path: '/sprints', label: 'Sprints', sub: 'active sprint + history', icon: 'bolt', section: 'operar' },
  { path: '/epics', label: 'Epics', sub: 'progress by epic', icon: 'layers', section: 'operar' },
  { path: '/roadmap', label: 'Roadmap', sub: 'planned releases', icon: 'roadmap', section: 'operar' },
  { path: '/explorer', label: 'Explorer', sub: 'hierarchical Release→Epic→Card→Task browser', icon: 'columns', section: 'operar' },
  { path: '/codebase', label: 'Codebase', sub: 'architecture graph · domain map', icon: 'columns', section: 'operar' },
  { path: '/ontology', label: 'Ontology', sub: 'ontology graph · drift', icon: 'layers', section: 'operar' },
  { path: '/governance', label: 'Governance', sub: 'API keys · stack verify · decision trail · anti-loop', icon: 'shield', section: 'operar' },
  { path: '/providers', label: 'Workers & Factories', sub: 'native · Grok · Gemini · keyring auth & routing', icon: 'bolt', section: 'operar' },
  { path: '/workspaces', label: 'Workspaces', sub: 'all projects + hierarchy', icon: 'stack', section: 'workspaces' },
  { path: '/agents', label: 'Agents', sub: 'roster + A2A ao vivo', icon: 'users', section: 'workspaces' },
  { path: '/deploy', label: 'Deploy', sub: 'pipeline + gates', icon: 'deploy', section: 'workspaces' },
  { path: '/health', label: 'Health', sub: 'probes + circuit breakers', icon: 'pulse', section: 'workspaces' },
]

const KNOWN_PATHS = new Set<string>(ROUTES.map(r => r.path))

/** Resolve the current SPA route from the URL, defaulting to Mission Control. */
export function currentRoute(): Route {
  const path = window.location.pathname.replace(/^\/web/, '') || '/'
  return KNOWN_PATHS.has(path) ? (path as Route) : '/'
}

/** Push a new route to history and notify the shell. `query` becomes `?k=v` pairs on the URL (route matching only ever looks at the pathname, so this never breaks it). */
export function navigate(path: Route, query?: Record<string, string>): void {
  const qs = query ? `?${new URLSearchParams(query).toString()}` : ''
  window.history.pushState({}, '', `/web${path === '/' ? '' : path}${qs}`)
  window.dispatchEvent(new CustomEvent('kb-navigate', { detail: { path } }))
}

/** Routes belonging to a sidebar section, in declaration order. */
export function routesBySection(id: NavSectionId): RouteConfig[] {
  return ROUTES.filter(r => r.section === id)
}

function routeConfig(path: Route): RouteConfig | undefined {
  return ROUTES.find(r => r.path === path)
}

/** Human label for a route (falls back to Mission Control). */
export function routeLabel(path: Route): string {
  return routeConfig(path)?.label ?? 'Mission Control'
}

/** Short subtitle for a route, shown under the topbar title. */
export function routeSub(path: Route): string {
  return routeConfig(path)?.sub ?? ''
}