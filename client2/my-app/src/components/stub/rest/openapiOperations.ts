import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

export type ContractOperation = {
  path: string
  method: string
  operationId?: string
  summary?: string
  deprecated?: boolean
  responses: string[]
  line?: number
  column?: number
}
type ContractIndex = { revision: string, operations: ContractOperation[] }

export async function fetchOperations(project: string, signal: AbortSignal): Promise<ContractIndex> {
  return (await apiClient({
    url: BASE_URL + '/projects/' + project + '/openapi-contract',
    params: { view: 'operations' }, signal,
  })).data
}

export const stubMethods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS', 'ANY']

export function operationKey(op: ContractOperation) {
  return op.method + ' ' + op.path
}

export function operationDraft(op: ContractOperation) {
  const codes = op.responses.filter(code => /^[1-5]\d\d$/.test(code)).sort()
  const success = codes.find(code => code.startsWith('2'))
  const status = success ?? (op.responses.includes('2XX') ? '200' : codes[0])
  return {
    method: op.method,
    path: op.path,
    name: op.operationId?.trim() || operationKey(op),
    status: Number(status ?? 200),
  }
}
