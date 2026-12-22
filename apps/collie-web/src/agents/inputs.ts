import { AccessError } from '../api.ts'
import type { Policy, Registry, Repository } from '../agent-api.ts'
import { value } from '../forms.ts'

export function definitionInput(f: FormData, role: string) {
  return { role, providerId: value(f, 'providerId'), instructionRevision: Number(f.get('revision')),
    capabilities: ['text', ...(role === 'pm' ? [] : ['read']), ...f.getAll('ability').map(String)] }
}

export function policyInput(f: FormData, routes: Policy['routes'], definitions: Registry['definitions']): Policy {
  const input: Policy = {
    enabled: f.get('enabled') === '1', mode: value(f, 'mode'), costLimit: value(f, 'costLimit'),
    maxRounds: Number(f.get('maxRounds')), questionsPerRound: Number(f.get('questionsPerRound')),
    autoScore: Number(f.get('autoScore')), maxRisk: Number(f.get('maxRisk')), minutes: Number(f.get('minutes')),
    maxParallel: Number(f.get('maxParallel')), tokenBudget: Number(f.get('tokenBudget')), maxAttempts: Number(f.get('maxAttempts')),
    routes: routes.map((_, i) => {
      const definitionId = value(f, 'definition' + i)
      const role = definitions.find(d => d.id === definitionId)?.role
      if (!role) throw new AccessError(422)
      return { definitionId, role, priority: Number(f.get('priority' + i)), enabled: f.get('enabled' + i) === '1' }
    }),
  }
  if (input.routes.some((r, i, all) => all.slice(0, i).some(x => x.role === r.role &&
    (x.priority === r.priority || x.definitionId === r.definitionId)))) throw new AccessError(422)
  return input
}

const lines = (data: FormData, name: string) => data.getAll(name).flatMap(v => String(v).split('\n')).map(s => s.trim()).filter(Boolean)

export function repositoryInput(f: FormData, mode: string, rules: Repository['config']['rules']): Repository['config'] {
  return {
    name: value(f, 'name'), mode, locator: value(f, 'locator'), baseBranch: value(f, 'baseBranch'),
    purpose: value(f, 'purpose'), stack: lines(f, 'stack'), dependencies: lines(f, 'dependencies'),
    ...(mode === 'remote' && { grantId: value(f, 'grantId') }),
    ...(mode === 'external' && { instanceId: value(f, 'instanceId') }),
    rules: rules.map((_, i) => ({
      action: value(f, 'action' + i), effect: value(f, 'effect' + i), pathPattern: value(f, 'path' + i),
      riskFloor: Number(f.get('risk' + i)), sources: lines(f, 'sources' + i),
      modules: lines(f, 'modules' + i), keywords: lines(f, 'keywords' + i),
    })),
  }
}
