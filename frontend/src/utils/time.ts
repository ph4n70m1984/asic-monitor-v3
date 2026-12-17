/**
 * Форматирует Unix-timestamp (в секундах) в локальное время устройства (HH:MM:SS).
 */
export const formatLocalTime = (unixSec?: number): string => {
  if (!unixSec || unixSec <= 0) return ''
  const d = new Date(unixSec * 1000)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleTimeString([], {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit'
  })
}

/**
 * Форматирует относительное время с момента последней активности (например, "12с назад").
 */
export const formatLastSeen = (unixSec?: number): string => {
  if (!unixSec || unixSec <= 0) return ''
  const diff = Math.max(1, Math.floor(Date.now() / 1000) - unixSec)
  if (diff < 60) return `${diff}с назад`
  if (diff < 3600) return `${Math.floor(diff / 60)}м назад`
  if (diff < 86400) return `${Math.floor(diff / 3600)}ч назад`
  return `${Math.floor(diff / 86400)}д назад`
}

/**
 * Переводит временную метку в начале строки лога из UTC в локальное время устройства.
 * Поддерживает ISO UTC ([2026-12-17T16:36:58Z]) и старый формат ([16:36:58]).
 */
export const formatLogLine = (raw: string): string => {
  const isoMatch = raw.match(/^\[(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z)\]\s*(.*)$/)
  if (isoMatch) {
    const d = new Date(isoMatch[1])
    if (!Number.isNaN(d.getTime())) {
      const localTime = d.toLocaleTimeString([], {
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit'
      })
      return `[${localTime}] ${isoMatch[2]}`
    }
  }

  const timeMatch = raw.match(/^\[(\d{2}):(\d{2}):(\d{2})\]\s*(.*)$/)
  if (timeMatch) {
    const now = new Date()
    const utcDate = new Date(Date.UTC(
      now.getUTCFullYear(),
      now.getUTCMonth(),
      now.getUTCDate(),
      Number(timeMatch[1]),
      Number(timeMatch[2]),
      Number(timeMatch[3])
    ))
    const localTime = utcDate.toLocaleTimeString([], {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit'
    })
    return `[${localTime}] ${timeMatch[4]}`
  }

  return raw
}