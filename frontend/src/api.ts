export type Status = 'queued' | 'sent' | 'delivered' | 'failed'
export type Message = { id: string; to: string; body: string; status: Status; attempts: number; created_at: string }
export type StatusCount = { status: Status; count: number }
export type DayCount = { day: string; count: number }
export type Reply = { ok: boolean; code: number; data: { error?: string; result?: string; status?: string } }

export async function get<T>(url: string): Promise<T> {
  const res = await fetch(url)
  if (!res.ok) throw new Error(`${url}: ${res.status}`)
  return res.json()
}

export async function post(url: string, body?: unknown): Promise<Reply> {
  try {
    const res = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: body ? JSON.stringify(body) : undefined,
    })
    return { ok: res.ok, code: res.status, data: await res.json().catch(() => ({})) }
  } catch {
    return { ok: false, code: 0, data: { error: 'no pude hablar con el backend' } }
  }
}
