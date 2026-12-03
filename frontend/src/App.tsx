import { FormEvent, useEffect, useState } from 'react'
import { DayCount, get, Message, post, Reply, Status, StatusCount } from './api'
import CountChart from './Charts'

const badge: Record<Status, string> = {
  queued: 'bg-amber-100 text-amber-900',
  sent: 'bg-sky-100 text-sky-900',
  delivered: 'bg-emerald-100 text-emerald-900',
  failed: 'bg-rose-100 text-rose-900',
}

const button = 'rounded-md border border-slate-300 bg-white px-3 py-2 text-sm font-medium hover:bg-slate-100 disabled:opacity-50'
const input = 'mt-1 w-full rounded-md border border-slate-300 px-3 py-2 text-sm'

export default function App() {
  const [to, setTo] = useState('+5491112345678')
  const [body, setBody] = useState('Hola, tu código es 1234')
  const [notice, setNotice] = useState<{ ok: boolean; text: string }>()
  const [messages, setMessages] = useState<Message[]>([])
  const [byStatus, setByStatus] = useState<StatusCount[]>([])
  const [byDay, setByDay] = useState<DayCount[]>([])
  const [offline, setOffline] = useState(false)
  const [replies, setReplies] = useState<Record<string, string[]>>({})

  // Como el envío es asincrónico, el POST no trae el resultado: lo vamos a
  // buscar. Preguntar cada segundo alcanza para ver pasar los reintentos.
  useEffect(() => {
    let alive = true
    let timer: number
    async function refresh() {
      const [list, status, day] = await Promise.allSettled([
        get<Message[]>('/messages'),
        get<StatusCount[]>('/api/stats?by-status'),
        get<DayCount[]>('/api/stats?by-day'),
      ])
      if (!alive) return
      if (list.status === 'fulfilled') setMessages(list.value)
      if (status.status === 'fulfilled') setByStatus(status.value)
      if (day.status === 'fulfilled') setByDay(day.value)
      setOffline([list, status, day].some((r) => r.status === 'rejected'))
      timer = window.setTimeout(refresh, 1000)
    }
    refresh()
    return () => {
      alive = false
      window.clearTimeout(timer)
    }
  }, [])

  function show(r: Reply, okText: string) {
    setNotice({ ok: r.ok, text: r.ok ? okText : `${r.code || 'Error'}: ${r.data.error ?? 'falló el pedido'}` })
  }

  async function send(e: FormEvent) {
    e.preventDefault()
    show(await post('/messages', { to, body }), '202: mensaje encolado.')
  }

  async function providerDown() {
    show(await post('/simulate/provider-down'), 'Listo: el próximo envío falla la primera vez.')
  }

  // El navegador no marca nada como entregado: le pide al proveedor simulado que
  // mande su aviso firmado al webhook.
  async function deliver(id: string) {
    const r = await post('/simulate/delivery', { message_id: id })
    // La respuesta se muestra al lado del botón, y acumulada: así se ve que el
    // mismo aviso contestó distinto la primera vez y las siguientes.
    const reply = r.ok ? r.data.result! : `${r.code || 'Error'}: ${r.data.error ?? 'falló el pedido'}`
    setReplies((all) => ({ ...all, [id]: [...(all[id] ?? []), reply] }))
  }

  return (
    <main className="mx-auto max-w-5xl space-y-6 p-4 sm:p-8">
      <header>
        <h1 className="text-2xl font-bold">¿Cómo funciona Twilio?</h1>
        <p className="text-sm text-slate-600">Un mini Twilio: no manda SMS reales, muestra cómo viaja uno.</p>
      </header>

      <form onSubmit={send} className="space-y-3 rounded-lg border border-slate-200 bg-white p-4">
        <label className="block text-sm font-medium">
          to
          <input className={input} value={to} onChange={(e) => setTo(e.target.value)} />
        </label>
        <label className="block text-sm font-medium">
          body
          <textarea className={input} rows={2} value={body} onChange={(e) => setBody(e.target.value)} />
        </label>
        <div className="flex flex-wrap gap-2">
          <button type="submit" className="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-700">
            Enviar SMS
          </button>
          <button type="button" className={button} onClick={providerDown}>
            Simular proveedor caído
          </button>
        </div>
        <p role="status" className={`min-h-5 text-sm ${notice?.ok ? 'text-emerald-700' : 'text-rose-700'}`}>
          {notice?.text}
        </p>
      </form>

      {offline && <p className="text-sm text-rose-700">Hay datos que no se pudieron actualizar; reintentando.</p>}

      <section className="grid gap-4 md:grid-cols-2">
        <CountChart title="Mensajes por estado" data={byStatus} x="status" />
        <CountChart title="Mensajes por día (UTC)" data={byDay} x="day" />
      </section>

      <section className="overflow-x-auto rounded-lg border border-slate-200 bg-white">
        <table className="w-full text-left text-sm">
          <caption className="p-4 text-left font-semibold">Mensajes (últimos 50, desde Postgres)</caption>
          <thead className="border-y border-slate-200 text-slate-600">
            <tr>
              {['to', 'body', 'estado', 'intentos', 'webhook'].map((h) => (
                <th key={h} className="px-4 py-2 font-medium">{h}</th>
              ))}
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {messages.map((m) => (
              <tr key={m.id}>
                <td className="whitespace-nowrap px-4 py-2 font-mono">{m.to}</td>
                <td className="max-w-xs truncate px-4 py-2" title={m.body}>{m.body}</td>
                <td className="px-4 py-2">
                  <span className={`rounded-full px-2 py-0.5 text-xs font-medium ${badge[m.status]}`}>{m.status}</span>
                </td>
                <td className="px-4 py-2 tabular-nums">{m.attempts}</td>
                <td className="px-4 py-2">
                  {/* Queda habilitado en delivered para poder repetir el aviso. */}
                  <button className={button} disabled={m.status === 'queued'} onClick={() => deliver(m.id)}>
                    Simular entrega
                  </button>
                  <ol role="status" className="mt-1 text-xs text-slate-600">
                    {replies[m.id]?.slice(-3).map((reply, i, shown) => (
                      <li key={i}>
                        click {replies[m.id].length - shown.length + i + 1}: <code>{reply}</code>
                      </li>
                    ))}
                  </ol>
                </td>
              </tr>
            ))}
            {messages.length === 0 && (
              <tr>
                <td colSpan={5} className="px-4 py-6 text-center text-slate-500">Mandá tu primer SMS.</td>
              </tr>
            )}
          </tbody>
        </table>
      </section>

      <section className="rounded-lg border border-slate-200 bg-white p-4 text-sm">
        <h2 className="mb-2 text-base font-semibold">Cómo romperlo</h2>
        <ol className="list-decimal space-y-2 pl-5">
          <li>
            <b>6 SMS seguidos al mismo destino.</b> Los primeros 5 entran; el sexto devuelve 429 y no aparece en la
            tabla. La ventana es deslizante: el cupo se libera 60 segundos después de cada envío.
          </li>
          <li>
            <b>Proveedor caído.</b> Apretá “Simular proveedor caído” y enviá. El mensaje queda un segundo en queued y
            termina en sent con 2 intentos. El detalle se ve con <code>docker compose logs -f backend</code>.
          </li>
          <li>
            <b>Webhook duplicado.</b> Apretá “Simular entrega” dos veces sobre el mismo mensaje. Debajo del botón, el
            primer click responde processed; el segundo, already_processed, y el estado no se vuelve a cambiar.
          </li>
        </ol>
      </section>
    </main>
  )
}
