export const TOKEN_KEY = 'ddm_token'

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

export async function api<T = any>(path: string, init: RequestInit & { json?: unknown } = {}): Promise<T> {
  const headers: Record<string, string> = { ...(init.headers as Record<string, string>) }
  const token = localStorage.getItem(TOKEN_KEY)
  if (token) headers.Authorization = `Bearer ${token}`
  let body = init.body
  if (init.json !== undefined) {
    headers['Content-Type'] = 'application/json'
    body = JSON.stringify(init.json)
  }
  const res = await fetch(path, { ...init, headers, body })
  const text = await res.text()
  let data: any = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    data = text
  }
  if (!res.ok) {
    if (res.status === 401 && !path.endsWith('/login')) {
      localStorage.removeItem(TOKEN_KEY)
      if (!location.pathname.startsWith('/login')) location.href = '/login'
    }
    throw new ApiError(res.status, (data && data.error) || res.statusText)
  }
  return data as T
}

export const get = <T = any>(p: string) => api<T>(p)
export const post = <T = any>(p: string, json?: unknown) => api<T>(p, { method: 'POST', json: json ?? {} })
export const put = <T = any>(p: string, json?: unknown) => api<T>(p, { method: 'PUT', json: json ?? {} })
export const del = <T = any>(p: string) => api<T>(p, { method: 'DELETE' })

export interface Device {
  sn: string
  gateway_sn: string
  domain: number
  type: number
  sub_type: number
  model: string
  model_name: string
  kind: 'dock' | 'drone' | 'rc' | 'other'
  callsign: string
  nickname: string
  workspace_id: string
  bound: boolean
  online: boolean
  firmware_version: string
  thing_version: string
  last_seen_at: number
  broker_id: string
  osd_at?: number
  summary?: Record<string, any>
  osd?: Record<string, any>
  state?: Record<string, any>
}

export interface Camera {
  sn: string
  camera_index: string
  video_index: string[]
  play_urls: Record<string, string>
  living: boolean
}

export interface LiveStream {
  video_id: string
  gateway_sn: string
  sn: string
  camera_index: string
  video_index: string
  url_type: number
  push_url: string
  play_urls: Record<string, string>
  video_quality: number
  started_at: number
}

export interface Wayline {
  id: string
  name: string
  file_name: string
  fingerprint: string
  size: number
  remark: string
  created_at: number
}

export interface FlightTask {
  flight_id: string
  name: string
  dock_sn: string
  wayline_id: string
  task_type: number
  execute_time: number
  rth_altitude: number
  status: string
  progress: number
  current_step: number
  message: string
  created_at: number
  updated_at: number
}
