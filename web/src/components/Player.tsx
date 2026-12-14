import { useEffect, useRef, useState } from 'react'
import { Alert, Segmented, Space, Typography } from 'antd'
import mpegts from 'mpegts.js'
import Hls from 'hls.js'

// Plays FLV (mpegts.js) or HLS (hls.js). Other protocols are shown as copyable URLs.
export default function Player({ urls }: { urls: Record<string, string> }) {
  const playable = ['flv', 'hls'].filter((k) => urls[k])
  const [kind, setKind] = useState(playable[0] || '')
  const ref = useRef<HTMLVideoElement>(null)
  const [err, setErr] = useState('')

  useEffect(() => {
    const video = ref.current
    if (!video || !kind) return
    setErr('')
    const url = urls[kind]
    if (kind === 'flv' && mpegts.isSupported()) {
      const p = mpegts.createPlayer({ type: 'flv', isLive: true, url }, { enableStashBuffer: false, liveBufferLatencyChasing: true })
      p.attachMediaElement(video)
      p.load()
      p.on(mpegts.Events.ERROR, (t: string, d: string) => setErr(`${t}: ${d}`))
      Promise.resolve(p.play()).catch(() => {})
      return () => {
        p.destroy()
      }
    }
    if (kind === 'hls') {
      if (Hls.isSupported()) {
        const h = new Hls({ lowLatencyMode: true })
        h.loadSource(url)
        h.attachMedia(video)
        h.on(Hls.Events.ERROR, (_e, d) => d.fatal && setErr(d.details))
        video.play().catch(() => {})
        return () => h.destroy()
      }
      video.src = url
      video.play().catch(() => {})
    }
  }, [kind, urls])

  return (
    <Space direction="vertical" style={{ width: '100%' }}>
      {playable.length > 0 ? (
        <>
          <Segmented value={kind} onChange={(v) => setKind(v as string)} options={playable.map((k) => ({ label: k.toUpperCase(), value: k }))} />
          <video ref={ref} className="player" controls muted autoPlay playsInline />
          {err && <Alert type="warning" showIcon message={`播放失败：${err}（请确认设备已开始推流、播放地址可访问）`} />}
        </>
      ) : (
        <Alert type="info" showIcon message="未配置 FLV/HLS 播放地址，浏览器内无法直接预览" />
      )}
      {Object.entries(urls).map(([k, v]) => (
        <div key={k}>
          <Typography.Text type="secondary">{k.toUpperCase()}：</Typography.Text>
          <Typography.Text copyable className="mono">{v}</Typography.Text>
        </div>
      ))}
    </Space>
  )
}
