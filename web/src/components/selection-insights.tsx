import type { APISelection } from "@/api/client"
import { Card } from "@/components/ui"
import { formatDateTime, formatNumber } from "@/format"
import { coverageYield, selectionShare } from "@/lib/selection"

function Metric({ label, value, note }: { label: string; value: string; note: string }) {
  return (
    <div className="min-w-0">
      <div className="text-xs text-text-2">{label}</div>
      <div className="tabular my-1 text-xl font-semibold">{value}</div>
      <div className="text-xs text-text-3">{note}</div>
    </div>
  )
}

function Decisions({ data, kids }: { data: APISelection; kids: boolean }) {
  if (!data.recent?.length) return null
  return (
    <details className="border-t border-line px-5 py-3">
      <summary className="cursor-pointer py-2.5 text-sm font-medium">Seneste valg og fravalg</summary>
      <p className="mb-2 text-xs text-text-2">De seneste 20 beslutninger med op til fem fravalg pr. titel. Skøn fra før målingen kan ændre sig, når nye filer bliver undersøgt.</p>
      <ul className="divide-y divide-line">
        {data.recent.map((row, i) => (
          <li key={row.at + i} className="py-3 text-sm [overflow-wrap:anywhere]">
            <div className="flex flex-wrap items-baseline justify-between gap-1">
              <strong>{row.title || row.attempts?.[0]?.release}</strong>
              <span className="text-xs text-text-3">{row.on_open ? "Ved åbning" : "Forhåndsmåling"} · {formatDateTime(row.at)}</span>
            </div>
            {row.attempts?.map((a, n) => (
              <div className="mt-2 border-l-2 border-line pl-3" key={n}>
                <p>{a.release} · {a.indexer}</p>
                {a.forecast ? (
                  <div className="text-xs leading-relaxed text-text-2">
                    {kids ? a.forecast.reason + " · " : ""}
                    {kids && a.forecast.matches > 0 ? "Skøn for dansk tale " + a.forecast.audio + " % · " : ""}
                    {a.forecast.matches > 0 ? "Læsbar " + a.forecast.readable + " % · Billedkompatibilitet " + a.forecast.compatible + " %" : "Valgt efter faste regler"}
                  </div>
                ) : null}
                {a.comparison ? (
                  <div className="mt-1 text-xs text-text-2">
                    <p>{a.comparison.control ? "Stikprøve fra tidligere rangering" : "Ny rangering"} · {a.comparison.chance} % chance for dette valg</p>
                    <p>{a.comparison.control ? "Ny rangering foreslog " + a.comparison.proposed : "Tidligere rangering foreslog " + a.comparison.previous}</p>
                  </div>
                ) : null}
                <p className="mt-1 text-xs font-medium">{a.explored ? "Udforskning · " : ""}{a.result} · {a.unknown_cost ? "Ukendt forbrug" : a.grab ? "1 grab" : "Uden nyt grab"}</p>
              </div>
            ))}
            {row.reason ? <p className="mt-1.5 text-xs text-text-2">{row.reason}</p> : null}
            {row.skipped?.length ? (
              <details className="mt-1 text-xs text-text-2">
                <summary className="cursor-pointer py-2">Fravalgte udgaver</summary>
                <ul className="space-y-2">{row.skipped.map((skip, n) => <li key={n}>{skip.release} · {skip.reason}</li>)}</ul>
              </details>
            ) : null}
          </li>
        ))}
      </ul>
    </details>
  )
}

export function SelectionInsights({ data, kids }: { data: APISelection; kids: boolean }) {
  const unknown = data.unknown_cost + data.open_unknown
  return (
    <Card>
      <section aria-label="Udbytte af klargøring">
        <div className="px-5 py-5">
          <h2 className="text-base font-semibold">Udbytte af klargøring</h2>
          <p className="mt-1 text-sm text-text-2">Registrerede forhåndsmålinger i de seneste 24 timer. {kids ? "Kun afspilningsklare udgaver med bekræftet dansk tale tæller med." : "En titel tæller, når den kan afspilles."}</p>
          <div className="mt-4 grid grid-cols-2 gap-4 sm:grid-cols-4">
            <Metric label="Nye titler klar" value={formatNumber(data.covered)} note={formatNumber(data.attempts) + " forsøg"} />
            <Metric label="Grabs" value={formatNumber(data.grabs)} note={formatNumber(data.attempts - data.grabs - data.unknown_cost) + " forsøg uden nyt grab"} />
            <Metric label="Nye pr. 100 grabs" value={coverageYield(data)} note="Kun forhåndsmåling" />
            <Metric label="Grabs ved åbning" value={formatNumber(data.open_grabs)} note={formatNumber(data.open_attempts) + " automatiske forsøg"} />
          </div>
          {unknown ? <p className="mt-3 text-xs text-text-2">Forbruget er ukendt for {unknown} forsøg.</p> : null}
          {kids ? (
            <div className="mt-4 space-y-1 text-sm text-text-2">
              <p>Udforskning fandt brugbar dansk tale i {data.found} af {data.explored} forsøg. Beregnet loft pr. nat er {data.explore_limit}.</p>
              <p>{data.compared ? "Skøn om dansk tale var rigtige i " + data.correct + " af " + data.compared + " afklarede målinger (" + selectionShare(data.correct, data.compared) + "). Grænsen er 50 %." : "Ingen afklarede målinger med skøn endnu."}</p>
            </div>
          ) : null}
          <p className="mt-3 text-xs text-text-3">{data.samples ? "Beregnet ud fra " + formatNumber(data.samples) + " forskellige NZB’er." : "Faste regler bruges, indtil målingerne er indlæst."} Et grab er en forespørgsel om en NZB hos indexeren. En gemt NZB kan bruges igen.</p>
        </div>
        {data.history?.length ? (
          <details className="border-t border-line px-5 py-3">
            <summary className="cursor-pointer py-2.5 text-sm font-medium">Dækning over tid</summary>
            <table className="w-full text-left text-xs sm:text-sm" aria-label="Dækning de seneste syv kørsler">
              <thead className="text-text-2"><tr><th>Kørsel</th><th className="text-right">Klar i kataloget</th>{kids ? <th className="text-right">Klar ved første åbning</th> : null}</tr></thead>
              <tbody>{data.history.map(row => (
                <tr key={row.at} className="border-t border-line">
                  <td className="py-2">{formatDateTime(row.at)}</td>
                  <td className="tabular text-right">{row.covered} af {row.total} · {selectionShare(row.covered, row.total)}</td>
                  {kids ? <td className="tabular text-right">{row.opened ? row.ready + " af " + row.opened : "–"}</td> : null}
                </tr>
              ))}</tbody>
            </table>
          </details>
        ) : null}
        {data.indexers?.length ? (
          <details className="border-t border-line px-5 py-3 text-sm">
            <summary className="cursor-pointer py-2.5 font-medium">Hvor ofte blev oplyst dansk lyd bekræftet?</summary>
            <p className="mb-2 text-xs text-text-2">Alle profiler. Kun udgaver, hvor indexeren oplyste dansk lyd før en entydig måling.</p>
            {data.indexers.map(row => <div key={row.name} className="flex justify-between gap-2 py-1"><span>{row.name}</span><span className="tabular">{row.confirmed} af {row.claims} · {selectionShare(row.confirmed, row.claims)}</span></div>)}
          </details>
        ) : null}
        <Decisions data={data} kids={kids} />
      </section>
    </Card>
  )
}
