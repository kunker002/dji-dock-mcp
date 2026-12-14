import { useCallback, useEffect, useRef, useState } from 'react'
import { get } from './api'

// usePoll fetches path immediately and then every interval ms (0 = no polling).
export function usePoll<T>(path: string | null, interval = 0) {
  const [data, setData] = useState<T | undefined>()
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const pathRef = useRef(path)
  pathRef.current = path
  const reload = useCallback(async (silent = false) => {
    if (!pathRef.current) return
    if (!silent) setLoading(true)
    try {
      setData(await get<T>(pathRef.current))
      setError('')
    } catch (e: any) {
      setError(e.message)
    } finally {
      if (!silent) setLoading(false)
    }
  }, [])
  useEffect(() => {
    reload()
    if (!interval) return
    const t = setInterval(() => reload(true), interval)
    return () => clearInterval(t)
  }, [path, interval, reload])
  return { data, loading, error, reload }
}
