import { useCallback, useState } from 'react'
import type { FormEvent } from 'react'
import { label } from '../../api/dashboard'
import type { DashboardApi } from '../../api/dashboard'
import { message, useResource } from '../../components/resource'

export function Applications({ api, candidate, selected, select, openResume }: {
  api: DashboardApi; candidate: string; selected: string
  select: (id: string) => void; openResume: (id: string) => void
}) {
  const load = useCallback(() => candidate ? api.applications(candidate) : Promise.resolve([]), [api, candidate])
  const list = useResource(load)
  return <>
    <header className="page-heading"><h1>Application tracker</h1></header>
    <div className="dashboard-columns">
      <section className="dashboard-panel" aria-label="Tracked applications">
        {list.error && <p className="error" role="alert">{list.error}</p>}
        {!list.loading && !list.data?.length && <p>Create an application draft from a ready resume.</p>}
        <ul className="item-list">
          {list.data?.map((item) => <li key={item.id}>
            <button type="button" className="item-button" aria-pressed={selected === item.id} onClick={() => select(item.id)}>
              <span><strong>{item.job_title}</strong><small>{item.company_name}</small></span>
              <span className="badge">{label(item.application_status)}</span>
            </button>
          </li>)}
        </ul>
      </section>
      {selected && <ApplicationPanel key={selected} api={api} id={selected} reloadList={list.reload} openResume={openResume} />}
    </div>
  </>
}

const actions: Record<string, string> = {
  approved: 'Approve application', submitted: 'Mark as submitted',
  interviewing: 'Mark as interviewing', offer: 'Record offer',
  rejected: 'Record rejection', withdrawn: 'Record withdrawal',
}

function ApplicationPanel({ api, id, reloadList, openResume }: {
  api: DashboardApi; id: string; reloadList: () => void; openResume: (id: string) => void
}) {
  const load = useCallback(() => api.application(id), [api, id])
  const detail = useResource(load)
  const item = detail.data
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function run(operation: () => Promise<unknown>) {
    setBusy(true)
    setError('')
    try {
      await operation()
      detail.reload()
      reloadList()
    } catch (failure) {
      setError(message(failure))
    } finally {
      setBusy(false)
    }
  }

  function notes(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    void run(() => api.applicationNotes(id, String(data.get('notes') ?? '')))
  }

  function deadline(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const value = String(data.get('deadline') ?? '')
    void run(async () => api.applicationDeadline(id, value ? new Date(value).toISOString() : null))
  }

  return <section className="dashboard-panel" aria-label="Application details">
    {detail.loading && !item && <p role="status">Loading application…</p>}
    {(detail.error || error) && <p className="error" role="alert">{detail.error || error}</p>}
    {item && <>
      <h2>{item.job_title}</h2>
      <p>{item.company_name}</p>
      <p><span className="badge">{label(item.application_status)}</span></p>
      <div className="editor-actions">
        <a href={item.source_url} target="_blank" rel="noreferrer">Open job posting</a>
        <button type="button" className="secondary" onClick={() => openResume(item.resume_id)}>View attached resume</button>
      </div>
      {item.application_status === 'approved' && <p>Apply on the employer’s site, then record your submission here.</p>}
      <div className="editor-actions spaced">
        {item.allowed_statuses.map((status) => <button key={status} type="button" disabled={busy} onClick={() => {
          void run(() => status === 'approved' ? api.approve(id) : api.applicationStatus(id, status))
        }}>{actions[status] ?? label(status)}</button>)}
      </div>
      <form className="spaced" onSubmit={notes}>
        <label>Notes<textarea defaultValue={item.notes} maxLength={8000} name="notes" /></label>
        <button type="submit" className="secondary" disabled={busy}>Save notes</button>
      </form>
      <form className="spaced" onSubmit={deadline}>
        <label>Application deadline
          <input key={item.deadline_at ?? 'none'} name="deadline" type="datetime-local" defaultValue={localDate(item.deadline_at)} />
        </label>
        <button type="submit" className="secondary" disabled={busy}>Save deadline</button>
      </form>
      <h3>Activity</h3>
      <ol className="timeline">
        {item.events.map((event) => <li key={event.id}>
          <strong>{event.from_status && event.to_status
            ? `${label(event.from_status)} → ${label(event.to_status)}`
            : event.event_type === 'created' ? 'Draft created' : label(event.event_type)}</strong>
          <small>{new Date(event.occurred_at).toLocaleString()}</small>
        </li>)}
      </ol>
    </>}
  </section>
}

function localDate(value: string | null) {
  if (!value) return ''
  const date = new Date(value)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
}
