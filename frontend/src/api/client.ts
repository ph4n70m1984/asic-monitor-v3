export const isPWA = import.meta.env.MODE === 'pwa' || import.meta.env.VITE_IS_PWA === 'true'

export async function apiRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers || {}),
    },
  })
  if (!res.ok) {
    let message = `HTTP ${res.status}`
    try {
      const data = await res.json()
      if (data?.error) message = data.error
    } catch {
      const text = await res.text()
      if (text) message = text
    }
    throw new Error(message)
  }
  return res.json() as Promise<T>
}

// --- Base64URL helpers для WebAuthn и VAPID ---
function base64UrlToBytes(b64url: string): Uint8Array {
  const pad = '='.repeat((4 - (b64url.length % 4)) % 4)
  const b64 = (b64url + pad).replace(/-/g, '+').replace(/_/g, '/')
  const raw = atob(b64)
  return Uint8Array.from(raw, (c) => c.charCodeAt(0))
}

function bytesToBase64Url(buf: ArrayBuffer): string {
  const bytes = new Uint8Array(buf)
  let str = ''
  for (const b of bytes) str += String.fromCharCode(b)
  return btoa(str).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

// --- Auth ---
export interface LoginResponse {
  ok: boolean
  '2fa_required': boolean
  methods: ('totp' | 'webauthn')[]
}

export interface MeResponse {
  user_id: number
  '2fa_verified': boolean
  methods: ('totp' | 'webauthn')[]
}

export const authAPI = {
  login: (username: string, password: string) =>
    apiRequest<LoginResponse>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),

  logout: () => apiRequest<{ ok: boolean }>('/api/auth/logout', { method: 'POST' }),

  me: () => apiRequest<MeResponse>('/api/auth/me'),

  verifyTOTP: (code: string) =>
    apiRequest<{ ok: boolean; recovery_codes?: string[] }>('/api/auth/totp/verify', {
      method: 'POST',
      body: JSON.stringify({ code }),
    }),

  verifyRecovery: (code: string) =>
    apiRequest<{ ok: boolean }>('/api/auth/recovery/verify', {
      method: 'POST',
      body: JSON.stringify({ code }),
    }),

  setupTOTP: () =>
    apiRequest<{ secret: string; otpauth: string; qr_png_b64: string }>('/api/auth/totp/setup', {
      method: 'POST',
    }),

  async loginWebAuthn() {
    const opts = await apiRequest<any>('/api/auth/webauthn/login/begin', { method: 'POST' })
    const publicKey: PublicKeyCredentialRequestOptions = {
      ...opts.publicKey,
      challenge: base64UrlToBytes(opts.publicKey.challenge),
      allowCredentials: opts.publicKey.allowCredentials?.map((c: any) => ({
        ...c,
        id: base64UrlToBytes(c.id),
      })),
    }
    const assertion = (await navigator.credentials.get({ publicKey })) as PublicKeyCredential
    if (!assertion) throw new Error('Аутентификация отменена')

    const resp = assertion.response as AuthenticatorAssertionResponse
    const payload = {
      id: assertion.id,
      rawId: bytesToBase64Url(assertion.rawId),
      type: assertion.type,
      response: {
        authenticatorData: bytesToBase64Url(resp.authenticatorData),
        clientDataJSON: bytesToBase64Url(resp.clientDataJSON),
        signature: bytesToBase64Url(resp.signature),
        userHandle: resp.userHandle ? bytesToBase64Url(resp.userHandle) : null,
      },
    }
    return apiRequest<{ ok: boolean }>('/api/auth/webauthn/login/finish', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
  },
}

// --- Plugins ---
export interface PluginDTO {
  plugin_id: string
  enabled: boolean
  config: Record<string, string>
  updated_at: string
}

export const pluginsAPI = {
  list: () => apiRequest<PluginDTO[]>('/api/v1/plugins'),
  save: (pluginId: string, enabled: boolean, config: Record<string, string>) =>
    apiRequest<{ ok: boolean }>(`/api/v1/plugins/${pluginId}`, {
      method: 'PUT',
      body: JSON.stringify({ enabled, config }),
    }),
  test: (pluginId: string) =>
    apiRequest<{ ok: boolean; message: string }>(`/api/v1/plugins/${pluginId}/test`, {
      method: 'POST',
    }),
}

// --- Web Push ---
export async function subscribeWebPush(): Promise<boolean> {
  if (!('serviceWorker' in navigator) || !('PushManager' in window)) return false
  const perm = await Notification.requestPermission()
  if (perm !== 'granted') return false

  const { public_key } = await apiRequest<{ public_key: string }>('/api/push/public-key')
  if (!public_key) return false

  const reg = await navigator.serviceWorker.ready
  const sub = await reg.pushManager.subscribe({
    userVisibleOnly: true,
    applicationServerKey: base64UrlToBytes(public_key).buffer as ArrayBuffer,
  })
  await apiRequest<{ ok: boolean }>('/api/push/subscribe', {
    method: 'POST',
    body: JSON.stringify(sub.toJSON()),
  })
  return true
}

// --- SSE & WebSocket ---
export function connectTelemetrySSE(onEvent: (type: string, data: any) => void): EventSource {
  const es = new EventSource('/api/v1/stream', { withCredentials: true })
  for (const type of ['telemetry', 'site_status', 'whitelist', 'alert']) {
    es.addEventListener(type, (e) => {
      try {
        onEvent(type, JSON.parse((e as MessageEvent).data))
      } catch {
        // ignore malformed payload
      }
    })
  }
  return es
}

export class ControlWS {
  private ws: WebSocket | null = null
  private onAck?: (msg: { id: string; status: string; error?: string }) => void

  connect(onAck?: (msg: { id: string; status: string; error?: string }) => void) {
    this.onAck = onAck
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:'
    this.ws = new WebSocket(`${proto}//${location.host}/api/v1/ws/control`)
    this.ws.onmessage = (e) => {
      try {
        this.onAck?.(JSON.parse(e.data))
      } catch {
        // ignore
      }
    }
  }

  sendCommand(cmd: { id: string; site_tag: string; ip: string; action: string; payload?: any }) {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      throw new Error('WebSocket управления не подключён')
    }
    this.ws.send(JSON.stringify(cmd))
  }

  close() {
    this.ws?.close()
    this.ws = null
  }
}