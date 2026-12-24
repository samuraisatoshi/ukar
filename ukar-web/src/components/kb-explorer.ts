import { LitElement, html, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import { explorerStyles } from './kb-explorer.styles'
import {
  RoadmapAPI, EpicAPI, KanbanAPI, CardTaskAPI, SprintAPI, WorkspaceAPI, ContextAPI, defaultWorkspaceId,
  type Todo, type SearchNote,
} from '../api/index'
import {
  CORE_KINDS, CHILD_KIND_LABEL, ROOT_LABELS, ROOT_HINTS,
  statusColor, priorityColor, buildExplorerGraph, buildExplorerColumns, buildExplorerCrumbs,
  type RootMode, type NodeData, type Column,
} from './kb-explorer-model'

/**
 * kb-explorer — CD-WEB-HIERARCHICAL-NAV-VIEWER.
 *
 * Replaces the "one isolated view per object type" model (board/epics/roadmap
 * as separate screens with no cross-links) with a single Miller-columns
 * navigator. Five entry points share the same column/detail mechanics:
 * Release → Epic → Card → Card-Task; Sprint → Card → Card-Task;
 * Workspace KB (flat); Workspace Tips (flat); Context Session → Objetos
 * (checkpoints + todos — notes have no listing endpoint, only context.search
 * with a required query, so they're omitted here).
 *
 * Graph-building and column/crumb layout are pure functions in
 * kb-explorer-model.ts (unit-testable, no Lit dependency); styles live in
 * kb-explorer.styles.ts — both split out to keep this file under 550 LOC.
 */
@customElement('kb-explorer')
export class KbExplorer extends LitElement {
  static styles = [sharedStyles, explorerStyles]

  @state() private _loading = true
  @state() private _error: string | null = null
  @state() private _rootMode: RootMode = 'roadmap'
  @state() private _modeLoading: RootMode | null = null
  @state() private _path: string[] = []
  @state() private _selectedId: string | null = null
  @state() private _activeTab: 'details' | 'docs' | 'deps' | 'agent' = 'details'
  @state() private _openDocId: string | null = null
  @state() private _columnsVersion = 0

  private _nodes = new Map<string, NodeData>()
  private _children = new Map<string, string[]>()
  private _rootsByMode: Record<RootMode, string[]> = { roadmap: [], sprints: [], kb: [], tips: [], sessions: [] }
  private _modeLoaded = new Set<RootMode>()
  private _todosCache: Todo[] | null = null

  connectedCallback(): void {
    super.connectedCallback()
    void this._load()
  }

  private async _load(): Promise<void> {
    this._loading = true
    this._error = null
    try {
      const [releases, epics, cards, sprints] = await Promise.all([
        RoadmapAPI.listReleases(defaultWorkspaceId()),
        EpicAPI.listEpics(),
        KanbanAPI.listCards({}),
        SprintAPI.listSprints(),
      ])
      const itemsByRelease = new Map<string, import('../api/index').RoadmapItem[]>()
      await Promise.all(releases.map(async r => {
        itemsByRelease.set(r.ID, (await RoadmapAPI.listItems(r.ID)) ?? [])
      }))
      const graph = buildExplorerGraph(releases, itemsByRelease, epics, cards, sprints)
      this._nodes = graph.nodes
      this._children = graph.children
      this._rootsByMode = graph.rootsByMode
      this._modeLoaded.add('roadmap')
      this._modeLoaded.add('sprints')
    } catch (e) {
      this._error = e instanceof Error ? e.message : String(e)
    } finally {
      this._loading = false
    }
  }

  private async _loadMode(mode: RootMode): Promise<void> {
    if (this._modeLoaded.has(mode)) return
    this._modeLoading = mode
    try {
      if (mode === 'kb') {
        const entries = await WorkspaceAPI.listKB()
        for (const e of entries) {
          this._nodes.set(e.id, {
            kind: 'kb', title: e.problemExcerpt, status: e.status, priority: '', assignee: '',
            dependsOn: [], blocks: [], isUnlinked: false,
          })
        }
        this._rootsByMode.kb = entries.map(e => e.id)
      } else if (mode === 'tips') {
        const tips = await WorkspaceAPI.listTips()
        for (const t of tips) {
          const title = t.content.length > 90 ? t.content.slice(0, 90) + '…' : t.content
          this._nodes.set(t.id, {
            kind: 'tip', title, status: t.category, priority: '', assignee: '',
            dependsOn: [], blocks: [], isUnlinked: false, richBody: t.content, richLoaded: true,
          })
        }
        this._rootsByMode.tips = tips.map(t => t.id)
      } else if (mode === 'sessions') {
        const sessions = await ContextAPI.listSessions()
        for (const s of sessions) {
          this._nodes.set(s.id, {
            kind: 'session', title: s.purpose || s.id, status: s.state, priority: '', assignee: '',
            dependsOn: [], blocks: [], isUnlinked: false, richBody: s.summary, richLoaded: true,
          })
        }
        this._rootsByMode.sessions = sessions.map(s => s.id)
      }
      this._modeLoaded.add(mode)
    } catch (e) {
      this._error = e instanceof Error ? e.message : String(e)
    } finally {
      this._modeLoading = null
    }
  }

  private _switchMode(mode: RootMode): void {
    this._rootMode = mode
    this._path = []
    this._selectedId = null
    void this._loadMode(mode)
  }

  /**
   * Docs correlatos for core kinds: Card.ScopeDoc is never populated in this
   * workspace and rag.vault-search returns empty results here, so the one
   * real, verifiable correlation available is textual — a KB entry whose
   * problem/solution text mentions this item's own ID. Loads the KB dataset
   * in the background (without touching _rootMode/_modeLoading UI state) the
   * first time a core item's Docs tab is opened.
   */
  private async _ensureKBDataLoaded(): Promise<void> {
    if (this._modeLoaded.has('kb')) return
    try {
      const entries = await WorkspaceAPI.listKB()
      for (const e of entries) {
        this._nodes.set(e.id, {
          kind: 'kb', title: e.problemExcerpt, status: e.status, priority: '', assignee: '',
          dependsOn: [], blocks: [], isUnlinked: false,
        })
      }
      this._rootsByMode.kb = entries.map(e => e.id)
      this._modeLoaded.add('kb')
    } catch {
      // best-effort — Docs tab just shows no correlated entries
    }
  }

  private _correlatedDocs(id: string): { id: string; title: string; status: string }[] {
    if (id.startsWith('\u0000') || id.includes(':')) return []
    const needle = id.toUpperCase()
    const out: { id: string; title: string; status: string }[] = []
    for (const [nid, n] of this._nodes) {
      if (n.kind === 'kb' && n.title.toUpperCase().includes(needle)) {
        out.push({ id: nid, title: n.title, status: n.status })
      }
    }
    return out
  }

  private _getChildIds(id: string): string[] | undefined {
    return this._children.get(id)
  }

  private async _ensureChildrenLoaded(id: string): Promise<void> {
    const node = this._nodes.get(id)
    if (!node) return
    if (this._children.has(id)) return

    if (node.kind === 'card') {
      try {
        const tasks = await CardTaskAPI.list(id)
        for (const t of tasks) {
          this._nodes.set(t.id, {
            kind: 'cardtask', title: t.unitName, status: t.status, priority: '', assignee: '',
            dependsOn: [], blocks: [], isUnlinked: false,
          })
        }
        this._children.set(id, tasks.map(t => t.id))
      } catch {
        this._children.set(id, [])
      }
      this._columnsVersion++
      return
    }

    if (node.kind === 'session') {
      try {
        if (this._todosCache === null) {
          this._todosCache = await ContextAPI.listTodos()
        }
        const checkpoints = await ContextAPI.listCheckpoints(id)
        const childIds: string[] = []
        for (const cp of checkpoints) {
          const cpId = 'cp:' + cp.id
          this._nodes.set(cpId, {
            kind: 'checkpoint', title: 'Checkpoint #' + cp.sequence, status: 'done', priority: '', assignee: '',
            dependsOn: [], blocks: [], isUnlinked: false, richBody: cp.content, richLoaded: true,
          })
          childIds.push(cpId)
        }
        for (const t of this._todosCache.filter(t => t.sessionId === id)) {
          const todoId = 'todo:' + t.id
          this._nodes.set(todoId, {
            kind: 'todo', title: t.content.length > 80 ? t.content.slice(0, 80) + '…' : t.content,
            status: t.status, priority: '', assignee: '',
            dependsOn: [], blocks: [], isUnlinked: false, richBody: t.content, richLoaded: true,
          })
          childIds.push(todoId)
        }
        this._children.set(id, childIds)
      } catch {
        this._children.set(id, [])
      }
      this._columnsVersion++
    }
  }

  private async _ensureDetailLoaded(id: string): Promise<void> {
    const node = this._nodes.get(id)
    if (!node || node.kind !== 'kb' || node.richLoaded) return
    try {
      const entry = await WorkspaceAPI.getKB(id)
      node.richProblem = entry.problem
      node.richBody = entry.solution
    } catch {
      node.richBody = 'Failed to load full details for this entry.'
    }
    node.richLoaded = true
    this._columnsVersion++
  }

  private async _select(colIdx: number, id: string): Promise<void> {
    const newPath = this._path.slice(0, colIdx)
    newPath[colIdx] = id
    this._path = newPath
    this._selectedId = id
    this._activeTab = 'details'
    this._openDocId = null
    const node = this._nodes.get(id)
    const tasks = [this._ensureChildrenLoaded(id), this._ensureDetailLoaded(id)]
    if (node && CORE_KINDS.has(node.kind)) tasks.push(this._ensureKBDataLoaded())
    await Promise.all(tasks)
    this._columnsVersion++
  }

  private _goToCrumb(idx: number): void {
    this._path = idx < 0 ? [] : this._path.slice(0, idx + 1)
    if (idx < 0) this._selectedId = null
  }

  private _renderColumns(): TemplateResult {
    const columns: Column[] = buildExplorerColumns({
      rootMode: this._rootMode,
      rootsByMode: this._rootsByMode,
      path: this._path,
      nodes: this._nodes,
      getChildIds: id => this._getChildIds(id),
      rootLabel: ROOT_LABELS[this._rootMode],
    })
    return html`
      <div class="columns">
        ${columns.map((col, colIdx) => html`
          <div class="col" style="flex-basis:${col.width}">
            <div class="col-label">${col.label}</div>
            ${col.items.length === 0
              ? html`<div class="col-empty">Vazio</div>`
              : col.items.map(item => html`
                <div
                  class="row ${item.isSelected ? 'selected' : ''} ${item.isUnlinked ? 'unlinked' : ''}"
                  @click=${() => void this._select(colIdx, item.id)}
                >
                  <div class="row-main">
                    <span class="dot" style="background:${item.statusColor}"></span>
                    <span class="row-title">${item.title}</span>
                  </div>
                  ${item.hasChildren ? html`<span class="row-chevron">›</span>` : ''}
                </div>
              `)}
          </div>
        `)}
      </div>
    `
  }

  /**
   * Agent Context (epic only): there is no per-epic note listing endpoint —
   * only context.search, which requires a query — so this uses the epic's own
   * title as the search term. Honest limitation: this is textual correlation,
   * not a real epic→note foreign key (notes carry no epic association today).
   */
  private async _ensureAgentContextLoaded(id: string): Promise<void> {
    const node = this._nodes.get(id)
    if (!node || node.kind !== 'epic' || node.agentNotesLoaded) return
    try {
      node.agentNotes = await ContextAPI.search(node.title)
    } catch {
      node.agentNotes = []
    }
    node.agentNotesLoaded = true
    this._columnsVersion++
  }

  private _renderAgentTab(node: NodeData): TemplateResult {
    if (!node.agentNotesLoaded) return html`<div class="kb-empty">Loading…</div>`
    const notes: SearchNote[] = node.agentNotes ?? []
    if (!notes.length) {
      return html`<div class="kb-empty">No context note (context.search) mentions "${node.title}" by name. Notes do not carry an epic_id — this is a text match on the epic title, not a schema link.</div>`
    }
    return html`
      <div class="tab-panel">
        <div class="hint">context.search for "${node.title}" — text match, not an epic↔note schema link.</div>
        ${notes.map(n => html`
          <div class="row" style="cursor:default">
            <div class="row-main" style="align-items:flex-start">
              <span class="dot" style="background:var(--accent); margin-top:5px"></span>
              <div>
                <div style="font-size:11px; font-family:var(--font-mono); color:var(--text-muted); margin-bottom:4px">${n.noteType} · ${n.createdAt.slice(0, 10)}</div>
                <div style="font-size:13px; color:var(--text-primary); white-space:normal; line-height:1.5">${n.content}</div>
              </div>
            </div>
          </div>
        `)}
      </div>
    `
  }

  private _renderDocsTab(id: string): TemplateResult {
    if (this._openDocId) {
      const doc = this._nodes.get(this._openDocId)
      if (!doc) {
        return html`<div class="kb-empty">Document not found.</div>`
      }
      return html`
        <div class="tab-panel">
          <button class="crumb-btn" style="align-self:flex-start" @click=${() => { this._openDocId = null }}>← Back to related docs</button>
          <div class="detail-title" style="font-size:16px">${doc.title}</div>
          ${!doc.richLoaded ? html`<div class="kb-empty">Loading…</div>` : html`
            ${doc.richProblem ? html`
              <div>
                <div class="col-label">Problem</div>
                <div style="color:var(--text-secondary); font-size:13.5px; line-height:1.6">${doc.richProblem}</div>
              </div>
            ` : ''}
            <div>
              <div class="col-label">Solution</div>
              <div style="color:var(--text-primary); font-size:13.5px; line-height:1.6; white-space:pre-wrap">${doc.richBody || '—'}</div>
            </div>
          `}
        </div>
      `
    }
    const docs = this._correlatedDocs(id)
    if (!docs.length) {
      return html`<div class="kb-empty">No Workspace KB entry mentions ${id} by name. Correlation is text-based (KB) — Card.ScopeDoc is not set in this workspace, and semantic search (rag.vault-search) returned no results.</div>`
    }
    return html`
      <div class="tab-panel">
        <div class="hint">Workspace KB entries that mention ${id} by name (text match).</div>
        ${docs.map(d => html`
          <div class="row" @click=${() => { this._openDocId = d.id; void this._ensureDetailLoaded(d.id).then(() => this._columnsVersion++) }}>
            <div class="row-main">
              <span class="dot" style="background:${statusColor(d.status)}"></span>
              <span class="row-title" style="white-space:normal">${d.title}</span>
            </div>
          </div>
        `)}
      </div>
    `
  }

  private _renderDetail(): TemplateResult {
    const id = this._selectedId
    if (!id) {
      return html`<div class="detail"><div class="empty-detail">Click any item in a column above to inspect details, related docs, and dependencies here.</div></div>`
    }
    const node = this._nodes.get(id)
    if (!node) return html`<div class="detail"><div class="empty-detail">Item not found.</div></div>`

    const childIds = this._getChildIds(id) ?? []
    const isEpic = node.kind === 'epic'
    const isCore = CORE_KINDS.has(node.kind)

    return html`
      <div class="detail">
        <div class="detail-head">
          <div>
            <div class="detail-eyebrow">${node.kind} · ${id.startsWith('\u0000') || id.includes(':') ? '—' : id}</div>
            <div class="detail-title">${node.title}</div>
          </div>
          <div class="detail-badges">
            <span class="badge" style="background:color-mix(in srgb, ${statusColor(node.status)} 15%, transparent); color:${statusColor(node.status)}">${node.status || '—'}</span>
            ${node.priority ? html`<span class="badge" style="background:color-mix(in srgb, ${priorityColor(node.priority)} 15%, transparent); color:${priorityColor(node.priority)}">${node.priority}</span>` : ''}
          </div>
        </div>

        ${node.isUnlinked ? html`
          <div class="unlinked-warning">
            Triage bucket — groups items with no real kanban link (no assigned epic/release), not a standalone entity.
          </div>
        ` : ''}

        <div class="tabs">
          <button class="tab ${this._activeTab === 'details' ? 'active' : ''}" @click=${() => { this._activeTab = 'details' }}>Details</button>
          ${isCore ? html`<button class="tab ${this._activeTab === 'docs' ? 'active' : ''}" @click=${() => { this._activeTab = 'docs' }}>Related docs</button>` : ''}
          ${isCore ? html`<button class="tab ${this._activeTab === 'deps' ? 'active' : ''}" @click=${() => { this._activeTab = 'deps' }}>Dependency map</button>` : ''}
          ${isEpic ? html`<button class="tab ${this._activeTab === 'agent' ? 'active' : ''}" @click=${() => { this._activeTab = 'agent'; void this._ensureAgentContextLoaded(id) }}>Agent Context</button>` : ''}
        </div>

        ${this._activeTab === 'details' ? html`
          <div class="stats">
            <div class="stat">
              <div class="k">Status</div>
              <div class="v" style="color:${statusColor(node.status)}">${node.status || '—'}</div>
            </div>
            <div class="stat">
              <div class="k">Priority</div>
              <div class="v" style="color:${priorityColor(node.priority)}">${node.priority || '—'}</div>
            </div>
            <div class="stat">
              <div class="k">Assignee</div>
              <div class="v">${node.assignee || '—'}</div>
            </div>
            <div class="stat">
              <div class="k">Direct children</div>
              <div class="v">${childIds.length}</div>
              <div class="m">${childIds.length ? (node.childLabelOverride ?? CHILD_KIND_LABEL[node.kind]) : 'leaf node'}</div>
            </div>
          </div>
          ${!isCore ? html`
            <div class="tab-panel">
              ${!node.richLoaded ? html`<div class="kb-empty">Loading…</div>` : html`
                ${node.richProblem ? html`
                  <div>
                    <div class="col-label">Problem</div>
                    <div style="color:var(--text-secondary); font-size:13.5px; line-height:1.6">${node.richProblem}</div>
                  </div>
                ` : ''}
                <div>
                  <div class="col-label">${node.kind === 'kb' ? 'Solution' : node.kind === 'session' ? 'Summary' : 'Content'}</div>
                  <div style="color:var(--text-primary); font-size:13.5px; line-height:1.6; white-space:pre-wrap">${node.richBody || '—'}</div>
                </div>
              `}
            </div>
          ` : ''}
        ` : ''}

        ${isCore && this._activeTab === 'docs' ? this._renderDocsTab(id) : ''}

        ${isCore && this._activeTab === 'deps' ? html`
          <div class="dep-graph">
            <div class="dep-box side" style="left:0">${node.dependsOn[0] ? (this._nodes.get(node.dependsOn[0])?.title ?? node.dependsOn[0]) : 'none'}</div>
            <div class="dep-box center" style="left:195px">${node.title}</div>
            <div class="dep-box side" style="left:390px">${node.blocks[0] ? (this._nodes.get(node.blocks[0])?.title ?? node.blocks[0]) : 'none'}</div>
            <div class="dep-note">Depends on (left) · Blocks (right) — real Card.DependsOn / Card.Blocks.</div>
          </div>
        ` : ''}

        ${this._activeTab === 'agent' && isEpic ? this._renderAgentTab(node) : ''}
      </div>
    `
  }

  render(): TemplateResult {
    if (this._loading) return html`<div class="hint">Loading roadmap, epics, and cards…</div>`
    if (this._error) return html`<div class="error-banner">${this._error}</div>`

    const crumbs = buildExplorerCrumbs(this._rootMode, this._path, this._nodes, idx => this._goToCrumb(idx))
    return html`
      <div class="mode-groups">
        <div>
          <div class="mode-group-label">Planning</div>
          <div class="mode-group">
            <button class="mode-btn ${this._rootMode === 'roadmap' ? 'on' : ''}" @click=${() => this._switchMode('roadmap')}>Roadmap</button>
            <button class="mode-btn ${this._rootMode === 'sprints' ? 'on' : ''}" @click=${() => this._switchMode('sprints')}>Sprints</button>
          </div>
        </div>
        <div>
          <div class="mode-group-label">Memory &amp; context</div>
          <div class="mode-group">
            <button class="mode-btn ${this._rootMode === 'kb' ? 'on' : ''}" @click=${() => this._switchMode('kb')}>Workspace KB</button>
            <button class="mode-btn ${this._rootMode === 'tips' ? 'on' : ''}" @click=${() => this._switchMode('tips')}>Workspace Tips</button>
            <button class="mode-btn ${this._rootMode === 'sessions' ? 'on' : ''}" @click=${() => this._switchMode('sessions')}>Context Sessions</button>
          </div>
        </div>
      </div>
      <div class="hint">${ROOT_HINTS[this._rootMode]}</div>
      <div class="crumbs">
        ${crumbs.map((c, i) => html`
          ${i > 0 ? html`<span class="crumb-sep">›</span>` : ''}
          <button class="crumb-btn ${c.isLast ? 'active' : ''}" @click=${c.onClick}>${c.label}</button>
        `)}
      </div>
      ${this._modeLoading === this._rootMode ? html`<div class="hint">Loading…</div>` : html`${this._renderColumns()}${this._renderDetail()}`}
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'kb-explorer': KbExplorer
  }
}
