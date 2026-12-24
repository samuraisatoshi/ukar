import { toolPost } from './client'

export type CardTaskStatus = 'draft' | 'ready' | 'doing' | 'validated' | 'integrated'
export type UnitType = 'aggregate' | 'class' | 'interface'

/** Slim summary from cardtask.list (id, unit_name, status). */
export interface CardTaskSummary {
  id: string
  cardId: string
  unitName: string
  status: CardTaskStatus
  /** unit.type is only present in the full contract, not the list — optional here. */
  unitType?: UnitType
}

/** Full DDD contract from cardtask.get (nested under `.contract`). */
export interface TaskContract {
  taskId: string
  cardId: string
  cardSummary: string
  unit: { type: UnitType; name: string }
  preconditions: string[]
  postconditions: string[]
  invariantsRef: string[]
  acceptanceCriteria: string[]
  dependencies: string[]
  allowedTools: string[]
  status: CardTaskStatus
  validationReport?: string
  worktree?: string
}

interface CardTaskListDTO {
  id: string
  card_id: string
  unit_name: string
  status: CardTaskStatus
}

interface ContractDTO {
  task_id: string
  card_id: string
  card_summary: string
  unit: { type: UnitType; name: string }
  preconditions?: string[]
  postconditions?: string[]
  invariants_ref?: string[]
  acceptance_criteria?: string[]
  dependencies?: string[]
  allowed_tools?: string[]
  status: CardTaskStatus
  validation_report?: string
  worktree?: string
}

function toContract(c: ContractDTO): TaskContract {
  return {
    taskId: c.task_id,
    cardId: c.card_id,
    cardSummary: c.card_summary,
    unit: c.unit,
    preconditions: c.preconditions ?? [],
    postconditions: c.postconditions ?? [],
    invariantsRef: c.invariants_ref ?? [],
    acceptanceCriteria: c.acceptance_criteria ?? [],
    dependencies: c.dependencies ?? [],
    allowedTools: c.allowed_tools ?? [],
    status: c.status,
    validationReport: c.validation_report,
    worktree: c.worktree,
  }
}

export const CardTaskAPI = {
  /** List a card's card-tasks (slim). */
  list: async (cardId: string): Promise<CardTaskSummary[]> => {
    const res = await toolPost<CardTaskListDTO[]>('cardtask.list', { card_id: cardId })
    return (res ?? []).map(t => ({
      id: t.id,
      cardId: t.card_id,
      unitName: t.unit_name,
      status: t.status,
    }))
  },

  /** Fetch a card-task's full contract; cardtask.get wraps it under `.contract`. */
  get: async (id: string): Promise<TaskContract> => {
    const res = await toolPost<{ contract: ContractDTO } | ContractDTO>('cardtask.get', { id })
    const c = (res as { contract?: ContractDTO }).contract ?? (res as ContractDTO)
    return toContract(c)
  },
}
