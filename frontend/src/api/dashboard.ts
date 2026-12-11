import { ApiError } from './client'
import type { Session } from './client'

export interface Job {
  id: string
  title: string
  company_name: string
  location: string
  is_remote: boolean
  category: string
  source_url: string
  normalized_description?: string
}

export interface Match {
  id: string
  profile_version_id: string
  is_eligible: boolean
  eligibility_reasons: string[]
  technical_score: number
  role_score: number
  project_score: number
  preferred_score: number
  career_score: number
  total_score: number
  priority_band: string
  missing_skills: string[]
  matching_project_ids: string[]
  explanation: {
    matched_mandatory_skills: string[]
    matched_preferred_skills: string[]
    qualifies_for_resume: boolean
  }
}

export interface RankedJob { job: Job; match: Match }
export interface MatchDetail extends RankedJob {
  requirements: {
    mandatory_skills: string[]
    preferred_skills: string[]
    responsibilities: string[]
  }
}

export interface JobSource { id: string; name: string }
export interface Resume {
  id: string
  candidate_id: string
  job_id: string
  job_title: string
  company_name: string
  profile_version_id: string
  status: string
  review_status: string
  page_count: number | null
  created_at: string
  include_cover_letter: boolean
}
export interface ResumeDetail extends Resume {
  validation_report: { failure_reason: string; overfull_hbox_max_pt: number } | null
  claims: {
    id: string
    section: string
    claim_text: string
    evidence_source_type: string
    evidence_source_id: string
    verified: boolean
  }[]
  cover_letter: { content: string } | null
}

export interface Application {
  id: string
  job_title: string
  company_name: string
  source_url: string
  resume_id: string
  application_status: string
  allowed_statuses: string[]
  notes: string
  deadline_at: string | null
  updated_at: string
}
export interface ApplicationDetail extends Application {
  events: {
    id: string
    event_type: string
    from_status: string | null
    to_status: string | null
    occurred_at: string
  }[]
}

export class DashboardApi {
  constructor(private readonly session: Session) {}

  private async response(path: string, method: string, data?: object) {
    const headers = new Headers({ Authorization: `Bearer ${this.session.access_token}` })
    if (data) headers.set('Content-Type', 'application/json')
    const response = await fetch(`/api/v1${path}`, {
      method, headers, body: data && JSON.stringify(data), cache: 'no-store',
    })
    if (!response.ok) {
      const body = await response.json().catch(() => null)
      throw new ApiError(response.status, body?.error ?? 'Request failed')
    }
    return response
  }

  async json<T>(path: string, method = 'GET', data?: object): Promise<T> {
    return (await this.response(path, method, data)).json() as Promise<T>
  }

  ranked(query: URLSearchParams) { return this.json<RankedJob[]>(`/jobs/ranked?${query}`) }
  sources() { return this.json<JobSource[]>('/discovery/sources') }
  importJob(url: string) { return this.json<{ job: Job }>('/discovery/manual', 'POST', { url }) }
  match(job: string, candidate: string) {
    return this.json<MatchDetail>(`/jobs/${job}/matches/${candidate}`)
  }
  resumes(candidate: string) {
    return this.json<Resume[]>(`/resumes?candidate_id=${candidate}`)
  }
  resume(id: string) { return this.json<ResumeDetail>(`/resumes/${id}`) }
  requestResume(candidate_id: string, job_id: string, profile_version_id = '', cover_letter = false) {
    return this.json<Resume>('/resumes', 'POST', { candidate_id, job_id, profile_version_id, cover_letter })
  }
  review(id: string, status: 'approved' | 'rejected') {
    return this.json<Resume>(`/resumes/${id}/review`, 'PUT', { status })
  }
  async document(id: string, format: 'pdf' | 'tex') {
    return (await this.response(`/resumes/${id}/${format}`, 'GET')).blob()
  }
  applications(candidate: string) {
    return this.json<Application[]>(`/applications?candidate_id=${candidate}`)
  }
  application(id: string) { return this.json<ApplicationDetail>(`/applications/${id}`) }
  createApplication(resume_id: string) {
    return this.json<Application>('/applications', 'POST', { resume_id })
  }
  approve(id: string) { return this.json<Application>(`/applications/${id}/approve`, 'POST') }
  applicationStatus(id: string, status: string) {
    return this.json<Application>(`/applications/${id}/status`, 'POST', { status })
  }
  applicationNotes(id: string, notes: string) {
    return this.json<Application>(`/applications/${id}/notes`, 'PUT', { notes })
  }
  applicationDeadline(id: string, deadline_at: string | null) {
    return this.json<Application>(`/applications/${id}/deadline`, 'PUT', { deadline_at })
  }
}

export function label(status: string) {
  return status.replaceAll('_', ' ').replace(/^./, (letter) => letter.toUpperCase())
}
