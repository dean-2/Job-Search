import { useCallback, useState } from 'react'
import type { FormEvent } from 'react'
import type { DashboardApi } from '../../api/dashboard'
import { message, useResource } from '../../components/resource'

interface Notice {
  id: string; title: string; body: string; read_at: string | null; created_at: string
}
interface Preferences {
  email_enabled: boolean
  min_match_score: number
  notify_on_resume_ready: boolean
  deadline_reminder_hours: number
}

export function Notifications({ api, candidate }: { api: DashboardApi; candidate: string }) {
  const load = useCallback(() => candidate
    ? api.json<Notice[]>(`/notifications?candidate_id=${candidate}`)
    : Promise.resolve([]), [api, candidate])
  const loadPreferences = useCallback(() => candidate
    ? api.json<Preferences>(`/notification-preferences/${candidate}`)
    : Promise.resolve(undefined), [api, candidate])
  const feed = useResource(load)
  const preferences = useResource(loadPreferences)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [feedback, setFeedback] = useState('')
  const saved = preferences.data

  async function run(action: () => Promise<void>) {
    setBusy(true)
    setError('')
    setFeedback('')
    try { await action() } catch (failure) { setError(message(failure)) } finally { setBusy(false) }
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const values = new FormData(event.currentTarget)
    void run(async () => {
      await api.json(`/notification-preferences/${candidate}`, 'PUT', {
        email_enabled: values.has('email_enabled'),
        min_match_score: Number(values.get('min_match_score')),
        notify_on_resume_ready: values.has('notify_on_resume_ready'),
        deadline_reminder_hours: Number(values.get('deadline_reminder_hours')),
      })
      preferences.reload()
      setFeedback('Notification preferences saved.')
    })
  }

  return <>
    <header className="page-heading"><h1>Notifications</h1></header>
    {(!candidate) ? <p>Create a candidate profile to manage notifications.</p> : <>
      {(error || feed.error || preferences.error) &&
        <p className="error" role="alert">{error || feed.error || preferences.error}</p>}
      {feedback && <p role="status">{feedback}</p>}
      <div className="dashboard-columns">
        <section className="dashboard-panel" aria-label="Notifications feed">
          <button type="button" className="secondary" onClick={feed.reload}>Refresh notifications</button>
          {!feed.loading && !feed.data?.length && <p>No notifications for this candidate.</p>}
          <ul className="timeline">
            {feed.data?.map((notice) => <li key={notice.id}>
              <strong>{notice.title}</strong>
              <p>{notice.body}</p>
              <small>{new Date(notice.created_at).toLocaleString()}</small>
              {!notice.read_at && <button type="button" className="secondary spaced" disabled={busy} onClick={() => {
                void run(async () => { await api.json(`/notifications/${notice.id}/read`, 'PUT'); feed.reload() })
              }}>Mark read</button>}
            </li>)}
          </ul>
        </section>
        {saved && <section className="dashboard-panel" aria-label="Notification preferences">
          <h2>Preferences</h2>
          <form onSubmit={save}>
            <label className="checkbox"><input type="checkbox" name="email_enabled" defaultChecked={saved.email_enabled} /> Email verified address</label>
            <label>Minimum match score<input type="number" name="min_match_score" min={0} max={100} step="0.01" defaultValue={saved.min_match_score} required /></label>
            <label className="checkbox"><input type="checkbox" name="notify_on_resume_ready" defaultChecked={saved.notify_on_resume_ready} /> Notify when a resume is ready</label>
            <label>Reminder hours before deadline<input type="number" name="deadline_reminder_hours" min={1} max={720} defaultValue={saved.deadline_reminder_hours} required /></label>
            <button type="submit" disabled={busy}>Save preferences</button>
          </form>
        </section>}
      </div>
    </>}
  </>
}
