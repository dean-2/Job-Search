import { useEffect, useMemo, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import type { Session } from '../../api/client'
import { CandidateApi } from './api'
import type { CandidateRecord, Draft, RecordFields, Version } from './api'
import { Editor } from './Editor'
import { fields } from './fields'

const collections = [
  ['education', 'Education'], ['skills', 'Skills'], ['experiences', 'Experience'],
  ['projects', 'Projects'], ['achievements', 'Achievements'],
] as const

function rowTitle(row: RecordFields) {
  return String(row.title || row.name || row.role || row.institution || row.claim_text || 'Draft record')
}

export function Candidates({ session, initialCandidate = '', onSelection }: {
  session: Session; initialCandidate?: string; onSelection?: (id: string) => void
}) {
  const api = useMemo(() => new CandidateApi(session), [session])
  const initial = useRef(initialCandidate)
  const [profiles, setProfiles] = useState<CandidateRecord[]>([])
  const [selected, setSelected] = useState('')
  const [draft, setDraft] = useState<Draft>()
  const [versions, setVersions] = useState<Version[]>([])
  const [openVersion, setOpenVersion] = useState<Version>()
  const [busy, setBusy] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [status, setStatus] = useState('')
  const [editorRevision, setEditorRevision] = useState(0)

  useEffect(() => {
    let active = true
    void api.list().then(
      (result) => {
        if (!active) return
        setProfiles(result)
        setSelected(result.find((candidate) => candidate.id === initial.current)?.id ?? result[0]?.id ?? '')
        setLoading(false)
      },
      (failure: Error) => {
        if (!active) return
        setError(failure.message)
        setLoading(false)
      },
    )
    return () => { active = false }
  }, [api])

  useEffect(() => {
    if (selected) onSelection?.(selected)
  }, [selected, onSelection])

  useEffect(() => {
    if (!selected) return
    let active = true
    void Promise.all([api.draft(selected), api.history(selected)]).then(
      ([newDraft, history]) => {
        if (!active) return
        setDraft(newDraft)
        setVersions(history)
      },
      (failure: Error) => { if (active) setError(failure.message) },
    )
    return () => { active = false }
  }, [api, selected])

  async function run(work: () => Promise<void>, message?: string) {
    if (busy) return
    setBusy(true)
    setError('')
    setStatus('')
    try {
      await work()
      if (message) setStatus(message)
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : 'Candidate operation failed')
    } finally {
      setBusy(false)
    }
  }

  function select(id: string) {
    if (selected === id) return
    setDraft(undefined)
    setVersions([])
    setOpenVersion(undefined)
    setSelected(id)
  }

  async function reload() {
    const [list, current, history] = await Promise.all([
      api.list(), api.draft(selected), api.history(selected),
    ])
    setProfiles(list)
    setDraft(current)
    setVersions(history)
  }

  function upload(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = event.currentTarget
    const file = new FormData(form).get('file')
    if (!(file instanceof File) || file.size === 0) return
    void run(async () => {
      await api.upload(selected, file)
      await reload()
      setEditorRevision((previous) => previous + 1)
      form.reset()
    }, 'Resume imported into the draft.')
  }

  function editor(kind: string, base: string, row?: RecordFields) {
    const specs = fields[kind]
    if (!specs) return null
    const path = row && kind !== 'candidate' ? `${base}/${String(row.id)}` : base
    return (
      <Editor key={`${path}-${editorRevision}`} title={kind === 'candidate' ? 'Profile details' : row ? rowTitle(row) : 'Add record'}
        fields={specs} values={row} busy={busy}
        onSave={(values, form) => { void run(async () => {
          await api.save(path, values, !row)
          if (!row) form.reset()
          await reload()
        }, 'Draft saved.') }}
        onRemove={row && kind !== 'candidate' ? () => {
          void run(async () => { await api.remove(path); await reload() }, 'Record removed.')
        } : undefined} />
    )
  }

  return (
    <section className="candidate panel" aria-labelledby="candidate-heading">
      <h2 id="candidate-heading">Candidate profiles</h2>
      <div className="editor-actions">
        {profiles.length > 0 && (
          <label>Profile
            <select value={selected} disabled={busy} onChange={(event) => select(event.target.value)}>
              {profiles.map((profile) => <option key={profile.id} value={profile.id}>{profile.full_name || 'Unnamed profile'}</option>)}
            </select>
          </label>
        )}
        <button type="button" disabled={busy || loading} onClick={() => {
          void run(async () => {
            const created = await api.create()
            setProfiles(await api.list())
            select(created.id)
          }, 'Draft created.')
        }}>New profile</button>
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {status && <p role="status">{status}</p>}
      {draft && (
        <>
          <section aria-labelledby="resume-upload-heading">
            <h3 id="resume-upload-heading">Import resume</h3>
            <p>The upload replaces the editable draft. Verified versions stay available in history.</p>
            <form onSubmit={upload}>
              <label>PDF or DOCX, up to 5 MiB<input name="file" type="file" accept=".pdf,.docx" required /></label>
              <button disabled={busy}>Replace draft from resume</button>
            </form>
          </section>
          {editor('candidate', `/${selected}`, draft.candidate)}
          {collections.map(([kind, title]) => {
            const path = `/${selected}/${kind}`
            return (
              <section key={kind}>
                <h3>{title}</h3>
                {editor(kind, path)}
                {kind === 'projects'
                  ? draft.projects.map(({ evidence, ...project }) => (
                    <div className="project" key={project.id}>
                      {editor(kind, path, project)}
                      <h4>Evidence for {project.title}</h4>
                      {editor('evidence', `${path}/${project.id}/evidence`)}
                      {evidence.map((claim) => editor('evidence', `${path}/${project.id}/evidence`, claim))}
                    </div>
                  ))
                  : draft[kind].map((row) => editor(kind, path, row))}
              </section>
            )
          })}
          <section>
            <h3>Verified profile</h3>
            <button type="button" disabled={busy} onClick={() => {
              void run(async () => { await api.verify(selected); await reload() }, 'Verified profile saved.')
            }}>Save &amp; Verify</button>
            {versions.length > 0 && (
              <ul>
                {versions.map((version) => (
                  <li key={version.id}>
                    <button type="button" className="secondary" disabled={busy} onClick={() => {
                      void run(async () => setOpenVersion(await api.version(selected, version.id)))
                    }}>
                      Version {version.version_number} · {new Date(version.verified_at).toLocaleString()}
                    </button>
                  </li>
                ))}
              </ul>
            )}
            {openVersion && <pre aria-label={`Verified version ${openVersion.version_number}`}>{JSON.stringify(openVersion.snapshot, null, 2)}</pre>}
          </section>
        </>
      )}
    </section>
  )
}
