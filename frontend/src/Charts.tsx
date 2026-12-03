import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'

// Una sola serie por gráfico: un solo color y sin leyenda, el título ya la nombra.
export default function CountChart({ title, data, x }: { title: string; data: object[]; x: string }) {
  return (
    <figure className="rounded-lg border border-slate-200 bg-white p-4">
      <figcaption className="mb-2 text-sm font-semibold">{title}</figcaption>
      {data.length === 0 ? (
        <p className="flex h-56 items-center justify-center text-sm text-slate-500">Todavía no hay datos.</p>
      ) : (
        <ResponsiveContainer width="100%" height={224}>
          <BarChart data={data} accessibilityLayer>
            <CartesianGrid vertical={false} stroke="#e2e8f0" />
            <XAxis dataKey={x} tickLine={false} fontSize={12} />
            <YAxis allowDecimals={false} axisLine={false} tickLine={false} width={32} fontSize={12} />
            <Tooltip cursor={{ fill: '#f1f5f9' }} />
            <Bar dataKey="count" name="mensajes" fill="#2a78d6" radius={[4, 4, 0, 0]} maxBarSize={48} isAnimationActive={false} />
          </BarChart>
        </ResponsiveContainer>
      )}
    </figure>
  )
}
