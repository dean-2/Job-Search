import { useCallback, useState } from 'react'
import { label } from '../../api/dashboard'
import type { DashboardApi } from '../../api/dashboard'
import { message, useResource } from '../../components/resource'

interface SourceHealth {
  id: string; name: string; enabled: boolean; last_success: string | null
  runs_24h: number; errors_24h: number
  history: {
    id: string; status: string; jobs_fetched: number; jobs_created: number
    error_message: string | null; started_at: string
  }[]
}
interface QueueHealth { unpublished: number; oldest_seconds: number; dead_letters: number }
interface DeadLetter {
  id: string; event_type: string; source_stream: string; delivery_count: string
  reason: string; correlation_id: string; replayable: boolean
}

export function Operations({ api }: { api: DashboardApi }) {
  const loadSources = useCallback(() => api.json<SourceHealth[]>('/ops/sources'), [api])
  const loadQueue = useCallback(() => api.json<QueueHealth>('/ops/outbox'), [api])
  const loadDead = useCallback(() => api.json<DeadLetter[]>('/ops/dlq'), [api])
  const sources = useResource(loadSources)
  const queue = useResource(loadQueue)
  const dead = useResource(loadDead)
  const [error, setError] = useState('')
  const [feedback, setFeedback] = useState('')
  const [busy, setBusy] = useState(false)

  async function replay(id: string) {
    setBusy(true)
    setError('')
    setFeedback('')
    try {
      await api.json(`/ops/dlq/${id}/replay`, 'POST')
      setFeedback('Message queued again.')
      dead.reload()
      queue.reload()
    } catch (failure) {
      setError(message(failure))
    } finally {
      setBusy(false)
    }
  }

  return <>
    <header className="page-heading"><h1>Operations</h1></header>
    <button type="button" className="secondary" onClick={() => {
      sources.reload(); queue.reload(); dead.reload()
    }}>Refresh operations</button>
    {(error || sources.error || queue.error || dead.error) &&
      <p role="alert" className="error">{error || sources.error || queue.error || dead.error}</p>}
    {feedback && <p role="status">{feedback}</p>}
    <div className="dashboard-columns">
      <section className="dashboard-panel">
        <h2>Source health</h2>
        {sources.data?.map((source) => <details className="record-editor" key={source.id}>
          <summary>{source.name} · {source.enabled ? 'Enabled' : 'Disabled'}</summary>
          <p>Last successful poll · {source.last_success ? new Date(source.last_success).toLocaleString() : 'No successful poll'}</p>
          <p>Errors in 24 hours · {source.errors_24h} / {source.runs_24h}
            {source.runs_24h > 0 && ` (${Math.round(100 * source.errors_24h / source.runs_24h)}%)`}</p>
          <ol className="timeline">
            {source.history.map((run) => <li key={run.id}>
              <strong>{label(run.status)}</strong>
              <small>{new Date(run.started_at).toLocaleString()} · {run.jobs_fetched} fetched · {run.jobs_created} created</small>
              {run.error_message && <p>{run.error_message}</p>}
            </li>)}
          </ol>
        </details>)}
      </section>
      <section className="dashboard-panel">
        <h2>Workflow queue</h2>
        {queue.data && <dl className="score-grid">
          <div><dt>Unpublished events</dt><dd>{queue.data.unpublished}</dd></div>
          <div><dt>Oldest pending</dt><dd>{queue.data.oldest_seconds.toFixed(1)} s</dd></div>
          <div><dt>Dead letters</dt><dd>{queue.data.dead_letters}</dd></div>
        </dl>}
        <h3>Dead letters</h3>
        {!dead.loading && dead.data?.length === 0 && <p>No dead letters.</p>}
        <ul className="timeline">
          {dead.data?.map((item) => <li key={item.id}>
            <strong>{item.event_type || item.source_stream}</strong>
            <p>{item.reason} · {item.delivery_count} deliveries</p>
            {item.correlation_id && <small>Correlation ID · <code>{item.correlation_id}</code></small>}
            {item.replayable && <button className="secondary spaced" type="button" disabled={busy} onClick={() => {
              void replay(item.id)
            }}>Replay message</button>}
          </li>)}
        </ul>
      </section>
    </div>
  </>
}
