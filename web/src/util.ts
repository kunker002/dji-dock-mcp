import dayjs from 'dayjs'

export const fmtTime = (ms?: number) => (ms ? dayjs(ms).format('YYYY-MM-DD HH:mm:ss') : '-')

export const qualityOptions = [
  { value: 0, label: '自适应' },
  { value: 1, label: '流畅' },
  { value: 2, label: '标清' },
  { value: 3, label: '高清' },
  { value: 4, label: '超清' },
]

export const taskStatus: Record<string, { text: string; color: string }> = {
  created: { text: '已创建', color: 'default' },
  prepared: { text: '已下发待执行', color: 'blue' },
  sent: { text: '执行指令已发送', color: 'processing' },
  in_progress: { text: '执行中', color: 'processing' },
  paused: { text: '已暂停', color: 'warning' },
  ok: { text: '完成', color: 'success' },
  failed: { text: '失败', color: 'error' },
  canceled: { text: '已取消', color: 'default' },
  partially_done: { text: '部分完成', color: 'warning' },
  expired: { text: '已过期', color: 'default' },
  timeout: { text: '超时', color: 'error' },
}
