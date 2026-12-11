import { useCallback, useState } from 'react'
import type { FormEvent } from 'react'
import { label } from '../../api/dashboard'
import type { DashboardApi } from '../../api/dashboard'
import type { CandidateRecord } from '../candidate/api'
import { message, useResource } from '../../components/resource'

const categories = ['backend', 'software', 'systems', 'blockchain']
const priorities = ['excellent', 'strong', 'moderate', 'low']

export function Jobs({ api, candidate, openResume }: {
  api: DashboardApi
  candidate?: CandidateRecord
  openResume: (id: string) => void
}) {
  const [eligible, setEligible] = useState('')
  const [priority, setPriority] = useState('')
  const [category, setCategory] = useState('')
  const [source, setSource] = useState('')
  const [selected, setSelected] = useState('')
  const [busy, setBusy] = useState(false)
  const [feedback, setFeedback] = useState('')
  const [error, setError] = useState('')
  const query = useCallback(() => {
    if (!candidate?.active_profile_version_id) return Promise.resolve([])
    const filters = new URLSearchParams({ candidate_id: candidate.id })
    for (const [key, value] of Object.entries({ eligible, priority, category, source_id: source })) {
      if (value) filters.set(key, value)
    }
    return api.ranked(filters)
  }, [api, candidate, eligible, priority, category, source])
  const loadSources = useCallback(() => api.sources(), [api])
  const jobs = useResource(query)
  const sources = useResource(loadSources)

  async function importJob(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = event.currentTarget
    const data = new FormData(form)
    setBusy(true)
    setError('')
    setFeedback('')
    try {
      const result = await api.importJob(String(data.get('url') ?? ''))
      setFeedback(`Job saved. ${result.job.title} will appear after analysis and matching.`)
      form.reset()
      jobs.reload()
    } catch (failure) {
      setError(message(failure))
    } finally {
      setBusy(false)
    }
  }

  return <>
    <header className="page-heading"><h1>Ranked jobs</h1></header>
    <section className="dashboard-panel">
      <form className="inline-form" onSubmit={importJob}>
        <label>Job URL<input name="url" type="url" placeholder="https://…" required /></label>
        <button disabled={busy}>Add job</button>
      </form>
      {feedback && <p role="status">{feedback}</p>}
      {error && <p className="error" role="alert">{error}</p>}
    </section>
    {!candidate?.active_profile_version_id ? <p>Verify a candidate profile to see ranked matches.</p> :
      <div className="dashboard-columns">
        <section className="dashboard-panel" aria-label="Ranked matches">
          <div className="filters">
            <label>Eligibility<select value={eligible} onChange={(e) => setEligible(e.target.value)}>
              <option value="">All</option><option value="true">Eligible</option><option value="false">Ineligible</option>
            </select></label>
            <label>Score band<select value={priority} onChange={(e) => setPriority(e.target.value)}>
              <option value="">All</option>{priorities.map((value) => <option key={value} value={value}>{label(value)}</option>)}
            </select></label>
            <label>Category<select value={category} onChange={(e) => setCategory(e.target.value)}>
              <option value="">All</option>{categories.map((value) => <option key={value} value={value}>{label(value)}</option>)}
            </select></label>
            <label>Source<select value={source} onChange={(e) => setSource(e.target.value)}>
              <option value="">All sources</option>{sources.data?.map((value) => <option key={value.id} value={value.id}>{value.name}</option>)}
            </select></label>
          </div>
          <button className="secondary" type="button" onClick={jobs.reload}>Refresh feed</button>
          {jobs.error && <p role="alert" className="error">{jobs.error}</p>}
          {jobs.loading && <p role="status">Loading jobs…</p>}
          {!jobs.loading && jobs.data?.length === 0 && <p>No matches for these filters.</p>}
          <ul className="item-list">
            {jobs.data?.map(({ job, match }) => <li key={job.id}>
              <button className="item-button" type="button" aria-pressed={selected === job.id} onClick={() => setSelected(job.id)}>
                <span><strong>{job.title}</strong><small>{job.company_name} · {job.location || 'Location unspecified'}</small></span>
                <span className={match.is_eligible ? 'badge' : 'badge blocked'}>{match.total_score} · {match.is_eligible ? label(match.priority_band) : 'Ineligible'}</span>
              </button>
            </li>)}
          </ul>
        </section>
        {selected && <JobDetail key={selected} api={api} candidate={candidate.id} job={selected} openResume={openResume} />}
      </div>}
  </>
}

function JobDetail({ api, candidate, job, openResume }: {
  api: DashboardApi; candidate: string; job: string; openResume: (id: string) => void
}) {
  const load = useCallback(() => api.match(job, candidate), [api, job, candidate])
  const detail = useResource(load)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const data = detail.data
  async function generate() {
    setError('')
    setBusy(true)
    try {
      const result = await api.requestResume(candidate, job)
      openResume(result.id)
    } catch (failure) {
      setError(message(failure))
    } finally {
      setBusy(false)
    }
  }
  return <section className="dashboard-panel" aria-label="Match details">
    {detail.loading && <p role="status">Loading match…</p>}
    {(detail.error || error) && <p role="alert" className="error">{detail.error || error}</p>}
    {data && <>
      <h2>{data.job.title}</h2>
      <p>{data.job.company_name} · {data.job.location || 'Location unspecified'}</p>
      <p><a href={data.job.source_url} target="_blank" rel="noreferrer">Open job posting</a></p>
      <h3>Match score · {data.match.total_score}</h3>
      <dl className="score-grid">
        {([
          ['Technical', data.match.technical_score], ['Role', data.match.role_score],
          ['Projects', data.match.project_score], ['Preferred', data.match.preferred_score],
          ['Career alignment', data.match.career_score],
        ] as const).map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}
      </dl>
      <h3>Eligibility</h3>
      {data.match.is_eligible ? <p>Eligible for this role.</p> : <ul>{data.match.eligibility_reasons.map((reason) => <li key={reason}>{reason}</li>)}</ul>}
      <p><strong>Missing skills</strong> {data.match.missing_skills.join(', ') || 'None'}</p>
      <p><strong>Matching verified projects</strong> {data.match.matching_project_ids.length}</p>
      <p><strong>Required skills</strong> {data.requirements.mandatory_skills.join(', ') || 'None listed'}</p>
      {data.match.is_eligible && <button type="button" disabled={busy} onClick={() => { void generate() }}>Generate resume</button>}
      <details><summary>Job description</summary><p>{data.job.normalized_description}</p></details>
    </>}
  </section>
}
