import { useCallback, useEffect, useMemo, useState } from 'react'
import type { Session } from './api/client'
import { DashboardApi } from './api/dashboard'
import { useResource } from './components/resource'
import { CandidateApi } from './features/candidate/api'
import { Candidates } from './features/candidate/Candidates'
import { Jobs } from './features/jobs/Jobs'
import { Resumes } from './features/resumes/Resumes'
import { Applications } from './features/applications/Applications'
import { Notifications } from './features/notifications/Notifications'
import { Operations } from './features/notifications/Operations'
import { Usage } from './features/usage/Usage'

const pages = [
  ['profile', 'Candidate profile'], ['jobs', 'Ranked jobs'], ['resumes', 'Resume Studio'],
  ['applications', 'Applications'], ['notifications', 'Notifications'], ['operations', 'Operations'], ['usage', 'Usage'],
] as const
type View = typeof pages[number][0]

function currentView(): View {
  return pages.find(([page]) => `#${page}` === window.location.hash)?.[0] ?? 'profile'
}

export function Dashboard({ session, username, signOut }: {
  session: Session; username: string; signOut: () => void
}) {
  const [view, setView] = useState(currentView)
  const [candidateID, setCandidate] = useState('')
  const [resumeID, setResume] = useState('')
  const [applicationID, setApplication] = useState('')
  const usesCandidate = view !== 'operations' && view !== 'usage'
  const api = useMemo(() => new DashboardApi(session), [session])
  const profiles = useMemo(() => new CandidateApi(session), [session])
  const load = useCallback(() => profiles.list(), [profiles])
  const candidates = useResource(load)
  useEffect(() => {
    const onChange = () => setView(currentView())
    window.addEventListener('hashchange', onChange)
    return () => window.removeEventListener('hashchange', onChange)
  }, [])
  useEffect(() => {
    if (usesCandidate && view !== 'profile') candidates.reload()
  }, [view, usesCandidate, candidates.reload])

  const candidate = candidates.data?.find((item) => item.id === candidateID) ?? candidates.data?.[0]
  function go(page: View) {
    window.location.hash = page
    setView(page)
  }
  function openResume(id: string) { setResume(id); go('resumes') }
  function openApplication(id: string) { setApplication(id); go('applications') }

  return <div className="dashboard">
    <aside className="dashboard-nav">
      <header className="brand"><span className="brand-mark" aria-hidden="true">J</span><span>JobPilot</span></header>
      <nav aria-label="Dashboard">
        {pages.map(([page, title]) => <a key={page} href={`#${page}`} aria-current={view === page ? 'page' : undefined}>{title}</a>)}
      </nav>
      <div className="dashboard-account">
        <span>{username}</span>
        <button type="button" className="secondary" onClick={signOut}>Sign out</button>
      </div>
    </aside>
    <main className="dashboard-content">
      {usesCandidate && view !== 'profile' && <div className="dashboard-top">
        {candidates.error && <p className="error" role="alert">{candidates.error}</p>}
        {!!candidates.data?.length && <label>Active candidate
          <select value={candidate?.id ?? ''} onChange={(event) => {
            setCandidate(event.target.value); setResume(''); setApplication('')
          }}>
            {candidates.data.map((item) => <option key={item.id} value={item.id}>{item.full_name || 'Unnamed profile'}</option>)}
          </select>
        </label>}
      </div>}
      {view === 'profile' && <Candidates session={session} initialCandidate={candidateID} onSelection={setCandidate} />}
      {view === 'jobs' && <Jobs key={candidate?.id} api={api} candidate={candidate} openResume={openResume} />}
      {view === 'resumes' && <Resumes key={candidate?.id} api={api} candidate={candidate?.id ?? ''}
        selected={resumeID} select={setResume} openApplication={openApplication} />}
      {view === 'applications' && <Applications key={candidate?.id} api={api} candidate={candidate?.id ?? ''}
        selected={applicationID} select={setApplication} openResume={openResume} />}
      {view === 'notifications' && <Notifications key={candidate?.id} api={api} candidate={candidate?.id ?? ''} />}
      {view === 'operations' && <Operations api={api} />}
      {view === 'usage' && <Usage api={api} />}
    </main>
  </div>
}
