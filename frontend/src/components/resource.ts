import { useCallback, useEffect, useState } from 'react'

export function useResource<T>(load: () => Promise<T>) {
  const [revision, setRevision] = useState(0)
  const [data, setData] = useState<T>()
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const reload = useCallback(() => setRevision((value) => value + 1), [])

  useEffect(() => {
    let active = true
    setLoading(true)
    void load().then(
      (result) => {
        if (!active) return
        setData(result)
        setError('')
        setLoading(false)
      },
      (failure: unknown) => {
        if (!active) return
        setData(undefined)
        setError(message(failure))
        setLoading(false)
      },
    )
    return () => { active = false }
  }, [load, revision])

  return { data, error, loading, reload }
}

export function message(error: unknown) {
  return error instanceof Error ? error.message : 'The request failed.'
}
