import { useCallback, useEffect, useState } from 'react'
import { label } from '../../api/dashboard'
import type { DashboardApi, ResumeDetail } from '../../api/dashboard'
import { message, useResource } from '../../components/resource'

export function Resumes({ api, candidate, selected, select, openApplication }: {
  api: DashboardApi; candidate: string; selected: string
  select: (id: string) => void; openApplication: (id: string) => void
}) {
  const load = useCallback(() => candidate ? api.resumes(candidate) : Promise.resolve([]), [api, candidate])
  const list = useResource(load)
  const pending = list.data?.some((item) => item.status === 'requested' || item.status === 'generating')
  useEffect(() => {
    if (!pending) return
    const timer = window.setInterval(list.reload, 2000)
    return () => window.clearInterval(timer)
  }, [pending, list.reload])
  return <>
    <header className="page-heading"><h1>Resume Studio</h1></header>
    <div className="dashboard-columns">
      <section className="dashboard-panel" aria-label="Tailored resumes">
        <button type="button" className="secondary" onClick={list.reload}>Refresh resumes</button>
        {list.error && <p className="error" role="alert">{list.error}</p>}
        {!list.loading && !list.data?.length && <p>Generated resumes will appear here.</p>}
        <ul className="item-list">
          {list.data?.map((item) => <li key={item.id}>
            <button type="button" className="item-button" aria-pressed={selected === item.id} onClick={() => select(item.id)}>
              <span><strong>{item.job_title}</strong><small>{item.company_name} · {new Date(item.created_at).toLocaleDateString()}</small></span>
              <span className="badge">{label(item.status)}</span>
            </button>
          </li>)}
        </ul>
      </section>
      {selected && <ResumePanel key={selected} api={api} id={selected} reloadList={list.reload}
        select={select} openApplication={openApplication} />}
    </div>
  </>
}

function ResumePanel({ api, id, reloadList, select, openApplication }: {
  api: DashboardApi; id: string; reloadList: () => void
  select: (id: string) => void; openApplication: (id: string) => void
}) {
  const load = useCallback(() => api.resume(id), [api, id])
  const detail = useResource(load)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const item = detail.data
  const pending = item?.status === 'requested' || item?.status === 'generating'
  useEffect(() => {
    if (!pending) return
    const timer = window.setInterval(detail.reload, 1600)
    return () => window.clearInterval(timer)
  }, [pending, detail.reload])

  async function run(operation: () => Promise<void>) {
    setBusy(true)
    setError('')
    try { await operation() } catch (failure) { setError(message(failure)) } finally { setBusy(false) }
  }

  function download(format: 'pdf' | 'tex') {
    void run(async () => {
      const file = URL.createObjectURL(await api.document(id, format))
      const anchor = document.createElement('a')
      anchor.href = file
      anchor.download = `JobPilot-resume.${format}`
      anchor.click()
      window.setTimeout(() => URL.revokeObjectURL(file), 1000)
    })
  }

  return <section className="dashboard-panel" aria-label="Resume details">
    {detail.loading && !item && <p role="status">Loading resume…</p>}
    {(detail.error || error) && <p className="error" role="alert">{detail.error || error}</p>}
    {item && <>
      <h2>{item.job_title}</h2>
      <p>{item.company_name} · {label(item.status)}</p>
      {item.validation_report?.failure_reason && <p>Validation issue · {label(item.validation_report.failure_reason)}</p>}
      {item.status === 'ready' && <>
        <Preview api={api} resume={item} />
        <div className="editor-actions">
          <button type="button" className="secondary" disabled={busy} onClick={() => download('pdf')}>Download PDF</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => download('tex')}>Download LaTeX</button>
        </div>
        <h3>Evidence</h3>
        <ul className="evidence-list">
          {item.claims.map((claim) => <li key={claim.id}>
            <strong>{claim.claim_text}</strong>
            <small>{label(claim.evidence_source_type)} · <code>{claim.evidence_source_id}</code></small>
          </li>)}
        </ul>
        {item.cover_letter && <details><summary>Cover letter</summary><pre>{item.cover_letter.content}</pre></details>}
        <h3>Review</h3>
        <p>{label(item.review_status)}</p>
        <div className="editor-actions">
          {item.review_status !== 'approved' && <button type="button" disabled={busy} onClick={() => {
            void run(async () => { await api.review(id, 'approved'); detail.reload(); reloadList() })
          }}>Approve resume</button>}
          {item.review_status !== 'rejected' && <button className="secondary" type="button" disabled={busy} onClick={() => {
            void run(async () => { await api.review(id, 'rejected'); detail.reload(); reloadList() })
          }}>Reject resume</button>}
          {item.review_status !== 'rejected' && <button type="button" disabled={busy} onClick={() => {
            void run(async () => openApplication((await api.createApplication(id)).id))
          }}>Create application draft</button>}
        </div>
      </>}
      {!pending && <button type="button" className="secondary spaced" disabled={busy} onClick={() => {
        void run(async () => {
          const newResume = await api.requestResume(item.candidate_id, item.job_id, item.profile_version_id, item.include_cover_letter)
          reloadList()
          select(newResume.id)
        })
      }}>Regenerate resume</button>}
    </>}
  </section>
}

function Preview({ api, resume }: { api: DashboardApi; resume: ResumeDetail }) {
  const [url, setURL] = useState('')
  const [error, setError] = useState('')
  useEffect(() => {
    let active = true
    let result = ''
    void api.document(resume.id, 'pdf').then(
      (pdf) => {
        if (active) {
          result = URL.createObjectURL(pdf)
          setURL(result)
        }
      },
      (failure: unknown) => { if (active) setError(message(failure)) },
    )
    return () => {
      active = false
      if (result) URL.revokeObjectURL(result)
    }
  }, [api, resume.id])
  if (error) return <p className="error" role="alert">{error}</p>
  return url ? <iframe className="pdf-preview" title="Resume PDF preview" src={url} /> : <p role="status">Loading PDF…</p>
}
