import { useCallback, useState } from 'react'
import { label } from '../../api/dashboard'
import type { DashboardApi } from '../../api/dashboard'
import { useResource } from '../../components/resource'

interface TokenCounts {
  input_tokens: number
  output_tokens: number
  total_tokens: number
}

interface UsageRequest extends TokenCounts {
  id: string
  occurred_at: string
  model: string
  operation: string
}

interface UsageReport {
  totals: TokenCounts & { requests: number }
  requests: UsageRequest[]
  next_cursor: string | null
}

const format = new Intl.NumberFormat()

export function Usage({ api }: { api: DashboardApi }) {
  const [cursors, setCursors] = useState<string[]>([])
  const before = cursors.at(-1)
  const load = useCallback(() => api.json<UsageReport>(
    before ? `/ops/usage?before=${encodeURIComponent(before)}` : '/ops/usage',
  ), [api, before])
  const { data, error, loading, reload } = useResource(load)
  const totals = data?.totals
  const next = data?.next_cursor

  return <>
    <header className="page-heading"><h1>Usage</h1></header>
    <section className="dashboard-panel" aria-labelledby="usage-totals">
      <div className="usage-heading">
        <h2 id="usage-totals">Model token totals</h2>
        <button type="button" className="secondary" onClick={reload} disabled={loading}>Refresh</button>
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {loading && !data && <p role="status">Loading token usage…</p>}
      {totals && <dl className="score-grid">
        <div><dt>Total tokens</dt><dd>{format.format(totals.total_tokens)}</dd></div>
        <div><dt>Input tokens</dt><dd>{format.format(totals.input_tokens)}</dd></div>
        <div><dt>Output tokens</dt><dd>{format.format(totals.output_tokens)}</dd></div>
        <div><dt>Recorded requests</dt><dd>{format.format(totals.requests)}</dd></div>
      </dl>}
    </section>
    {data && <section className="dashboard-panel spaced" aria-labelledby="usage-requests">
      <h2 id="usage-requests">Requests</h2>
      {data.requests.length === 0 ? <p>No token usage has been recorded yet.</p> :
        <div className="usage-table" role="region" aria-label="Token usage by request" tabIndex={0}>
          <table>
            <thead><tr>
              <th scope="col">Time</th><th scope="col">Action</th><th scope="col">Model</th>
              <th scope="col">Input</th><th scope="col">Output</th><th scope="col">Total</th>
            </tr></thead>
            <tbody>{data.requests.map((item) => <tr key={item.id}>
              <td><time dateTime={item.occurred_at}>{new Date(item.occurred_at).toLocaleString()}</time></td>
              <td>{label(item.operation)}</td><td>{item.model}</td>
              <td>{format.format(item.input_tokens)}</td><td>{format.format(item.output_tokens)}</td>
              <td>{format.format(item.total_tokens)}</td>
            </tr>)}</tbody>
          </table>
        </div>}
      {(before || next) && <div className="editor-actions spaced">
        <button type="button" className="secondary" disabled={!before || loading}
          onClick={() => setCursors((current) => current.slice(0, -1))}>Newer</button>
        <button type="button" className="secondary" disabled={!next || loading}
          onClick={() => { if (next) setCursors((current) => [...current, next]) }}>Older</button>
      </div>}
    </section>}
  </>
}
