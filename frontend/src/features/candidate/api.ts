import { ApiError } from '../../api/client'
import type { Session } from '../../api/client'

export type RecordFields = Record<string, string | string[] | boolean | number | null>

export interface CandidateRecord extends RecordFields {
  id: string
  full_name: string
  active_profile_version_id: string | null
}

export interface ProjectRecord {
  id: string
  title: string
  evidence: RecordFields[]
}

export interface Draft {
  candidate: CandidateRecord
  education: RecordFields[]
  skills: RecordFields[]
  experiences: RecordFields[]
  projects: ProjectRecord[]
  achievements: RecordFields[]
}

export interface Version {
  id: string
  version_number: number
  verified_at: string
  snapshot?: unknown
}

export class CandidateApi {
  constructor(private readonly session: Session) {}

  private async call<T>(path: string, method = 'GET', body?: object): Promise<T> {
    const headers: Record<string, string> = {
      Authorization: `Bearer ${this.session.access_token}`,
    }
    const isUpload = body instanceof FormData
    if (body && !isUpload) headers['Content-Type'] = 'application/json'
    const response = await fetch(`/api/v1/candidates${path}`, {
      method, headers, body: isUpload ? body : body && JSON.stringify(body), cache: 'no-store',
    })
    if (response.status === 204) return undefined as T
    const result = await response.json().catch(() => null)
    if (!response.ok) {
      throw new ApiError(response.status, result?.error ?? 'Candidate operation failed')
    }
    return result as T
  }

  list() { return this.call<CandidateRecord[]>('') }
  create() { return this.call<CandidateRecord>('', 'POST', {}) }
  draft(id: string) { return this.call<Draft>(`/${id}/draft`) }
  history(id: string) { return this.call<Version[]>(`/${id}/versions`) }
  version(id: string, version: string) { return this.call<Version>(`/${id}/versions/${version}`) }
  verify(id: string) { return this.call<Version>(`/${id}/verify`, 'POST') }
  save(path: string, values: RecordFields, create: boolean) {
    return this.call(path, create ? 'POST' : 'PUT', values)
  }
  remove(path: string) { return this.call(path, 'DELETE') }
  upload(id: string, file: File) {
    const body = new FormData()
    body.set('file', file)
    return this.call(`/${id}/resume`, 'POST', body)
  }
}
