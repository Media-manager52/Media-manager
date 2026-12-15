import { useQuery } from "@tanstack/react-query"
import { Gauge, Shield } from "lucide-react"
import { useState } from "react"

import { loadMeasurementInsights, loadReadiness, type APIReadiness } from "@/api/client"
import { Card, CardHeader, Empty, ErrorBox, ListSkeleton, PageHeader, Segmented } from "@/components/ui"
import { formatDateTime, formatRelative } from "@/format"
import { nameHintLabel } from "@/i18n"

const profileNames: Record<string, string> = { main: "Voksen", kids: "Børn og Unge" }

const percent = (part: number, whole: number) => (whole > 0 ? Math.round((part / whole) * 100) : 0)

function PlaybackShieldState({ shield }: { shield: NonNullable<APIReadiness["shield"]> }) {
  const state = !shield.enabled
    ? "Afspilningsskjold: slået fra"
    : shield.active
      ? `Afspilningsskjold: aktivt, ${shield.live_streams} ser lige nu – klargøring venter`
      : "Afspilningsskjold: klar – ingen ser noget lige nu"
  return (
    <Card>
      <div className="flex items-start gap-3 px-5 py-4" role="status">
        <Shield aria-hidden className={`mt-0.5 size-5 shrink-0 ${shield.active ? "text-accent" : "text-text-3"}`} />
        <div>
          <div className="text-sm font-semibold">{state}</div>
          <p className="mt-1 text-xs text-text-2">
            Når nogen ser noget, holder klargøring, målinger og katalogbygning pause, så afspilningen får forbindelsen og disken for sig selv. Du kan slå det til eller fra under Indstillinger → Stremio og Nuvio.
          </p>
        </div>
      </div>
    </Card>
  )
}

function Coverage({ label, part, whole, detail }: { label: string; part: number; whole: number; detail: string }) {
  const value = percent(part, whole)
  return (
    <div className="rounded-xl border border-line bg-surface p-4">
      <div className="text-sm text-text-2">{label}</div>
      <div className="mt-1 text-2xl font-semibold tabular-nums">{value} %</div>
      <div className="mt-2 h-2 rounded-full bg-surface-2" role="progressbar" aria-label={label} aria-valuenow={value} aria-valuemin={0} aria-valuemax={100}>
        <div className="h-2 rounded-full bg-accent" style={{ width: `${value}%` }} />
      </div>
      <div className="mt-1.5 text-xs text-text-3">{detail}</div>
    </div>
  )
}

function ProfileReadiness({ status }: { status: APIReadiness }) {
  const run = status.premeasure
  return (
    <div className="space-y-5">
      {run ? (
        <Card>
          <CardHeader
            title="Klar med det samme"
            description={run.running ? "Kører lige nu." : `Seneste nattekørsel ${run.finished ? formatRelative(run.finished) : formatRelative(run.started)}. Film med en målt dansk udgave starter uden ventetid.`}
          />
          <div className="grid gap-3 px-5 pb-5 sm:grid-cols-3">
            <Coverage label="Forsiden" part={run.first_screen.covered} whole={run.first_screen.films} detail={`${run.first_screen.covered} af ${run.first_screen.films} film på første skærm`} />
            <Coverage label="Hele kataloget" part={run.covered} whole={run.total} detail={`${run.covered} af ${run.total} film · ${run.from_library} fra biblioteket`} />
            <div className="rounded-xl border border-line bg-surface p-4">
              <div className="text-sm text-text-2">Mangler</div>
              <div className="mt-1 text-2xl font-semibold tabular-nums">{run.missing}</div>
              <div className="mt-1.5 text-xs text-text-3">{run.covered_tonight ? `${run.covered_tonight} nye klar i nat` : "Ingen nye i nat"}</div>
            </div>
          </div>
          {run.missing_reasons.length > 0 ? (
            <div className="border-t border-line px-5 py-4">
              <h3 className="mb-2 text-sm font-semibold">Hvorfor film mangler</h3>
              <ul className="space-y-1 text-sm">
                {run.missing_reasons.slice(0, 8).map((reason) => (
                  <li key={reason.reason} className="flex justify-between gap-4"><span className="text-text-2">{reason.reason.replace("de N udgaver", "udgaverne")}</span><span className="tabular-nums">{reason.count}</span></li>
                ))}
              </ul>
            </div>
          ) : null}
          {run.missing_titles.length > 0 ? (
            <details className="border-t border-line px-5 py-4 text-sm">
              <summary className="cursor-pointer font-medium">Se manglende film ({Math.min(run.missing_titles.length, run.missing)} af {run.missing})</summary>
              <ul className="mt-2 divide-y divide-line">
                {run.missing_titles.map((title) => (
                  <li key={title.imdb} className="flex flex-wrap justify-between gap-2 py-1.5"><span className="font-medium">{title.name}</span><span className="text-text-3">{title.reason}</span></li>
                ))}
              </ul>
            </details>
          ) : null}
        </Card>
      ) : (
        <Card><Empty title="Ingen nattekørsel endnu" icon={<Gauge className="size-8" />}>Når kataloget måles om natten, vises dækningen her.</Empty></Card>
      )}
      <Card>
        <CardHeader title="Seneste søgninger" description="De sidste søgninger fra Nuvio og Stremio, pr. indexer. Siden starter ingen søgninger." />
        {status.searches.length === 0 ? (
          <p className="px-5 pb-5 text-sm text-text-2">Ingen søgninger siden sidste genstart.</p>
        ) : (
          <ul className="divide-y divide-line">
            {status.searches.slice(0, 25).map((search) => (
              <li key={`${search.title}|${search.episode}|${search.at}`} className="px-5 py-3">
                <div className="flex flex-wrap items-baseline justify-between gap-2">
                  <span className="font-medium">{search.title}{search.episode ? ` · ${search.episode}` : ""}</span>
                  <span className="text-xs text-text-3" title={formatDateTime(search.at)}>{formatRelative(search.at)}</span>
                </div>
                <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-xs text-text-2">
                  {search.providers.map((provider) => (
                    <span key={provider.name}><span className="font-medium text-text">{provider.name}</span>: {provider.found} fundet, {provider.listed} valgbare{provider.status === "Søgning gennemført" ? "" : ` · ${provider.status}`}</span>
                  ))}
                </div>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  )
}

function Insights() {
  const query = useQuery({ queryKey: ["streaming", "insights"], queryFn: ({ signal }) => loadMeasurementInsights(signal), refetchInterval: 60_000 })
  const share = (part: number, whole: number) => (whole > 0 ? `${percent(part, whole)} %` : "–")
  const insights = query.data
  return (
    <Card>
      <CardHeader title="Indexer-indsigt" description="Lært af rigtige målinger af uploads: hvor ofte der faktisk var dansk tale og danske undertekster." />
      {query.error ? <div className="px-5 py-4"><ErrorBox error={query.error} retry={() => query.refetch()} /></div> : null}
      {query.isPending ? <ListSkeleton rows={3} /> : null}
      {insights ? (
        <div className="divide-y divide-line">
          <section className="px-5 py-4">
            <h3 className="text-sm font-semibold">Indexere</h3>
            <p className="mt-0.5 text-xs text-text-3">Hvor ofte uploads fra hver indexer har dansk tale eller danske undertekster ifølge målingen.</p>
            <div className="mt-2 overflow-x-auto" tabIndex={0} role="region" aria-label="Indexere">
              <table className="w-full text-sm sm:min-w-[32rem]" aria-label="Indexere">
                <thead className="text-left text-text-3">
                  <tr className="border-b border-line">
                    <th className="py-1.5 pr-3 font-medium">Indexer</th>
                    <th className="px-2 py-1.5 text-right font-medium">Antal målt</th>
                    <th className="px-2 py-1.5 text-right font-medium">Dansk tale %</th>
                    <th className="py-1.5 pl-2 text-right font-medium">Danske undertekster %</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-line">
                  {insights.indexers.length === 0 ? <tr><td colSpan={4} className="py-2 text-text-3">Ingen målinger endnu.</td></tr> : null}
                  {insights.indexers.map((row) => (
                    <tr key={row.integration_id}>
                      <td className="py-1.5 pr-3 font-medium">{row.name}</td>
                      <td className="tabular px-2 py-1.5 text-right">{row.measured}</td>
                      <td className="tabular px-2 py-1.5 text-right">{share(row.danish_audio, row.measured)}</td>
                      <td className="tabular py-1.5 pl-2 text-right">{share(row.danish_subtitles, row.measured)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
          <section className="px-5 py-4">
            <h3 className="text-sm font-semibold">Navnemærker</h3>
            <p className="mt-0.5 text-xs text-text-3">Hvor ofte et ord i navnet som NORDiC eller DANiSH passer med det, målingen fandt.</p>
            <div className="mt-2 overflow-x-auto" tabIndex={0} role="region" aria-label="Navnemærker">
              <table className="w-full text-sm sm:min-w-[32rem]" aria-label="Navnemærker">
                <thead className="text-left text-text-3">
                  <tr className="border-b border-line">
                    <th className="py-1.5 pr-3 font-medium">Mærke</th>
                    <th className="px-2 py-1.5 text-right font-medium">Antal målt</th>
                    <th className="px-2 py-1.5 text-right font-medium">Dansk tale %</th>
                    <th className="py-1.5 pl-2 text-right font-medium">Danske undertekster %</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-line">
                  {insights.hints.map((row) => (
                    <tr key={row.hint}>
                      <td className="py-1.5 pr-3 font-medium">{nameHintLabel(row.hint)}</td>
                      <td className="tabular px-2 py-1.5 text-right">{row.measured}</td>
                      <td className="tabular px-2 py-1.5 text-right">{share(row.danish_audio, row.measured)}</td>
                      <td className="tabular py-1.5 pl-2 text-right">{share(row.danish_subtitles, row.measured)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
          <section className="px-5 py-4">
            <h3 className="text-sm font-semibold">Udgivergrupper uden dansk mærke</h3>
            <p className="mt-0.5 text-xs text-text-3">Udgivergrupper uden et dansk mærke i navnet med mindst to målinger, sorteret efter hvor ofte målingen fandt dansk tale.</p>
            <div className="mt-2 overflow-x-auto" tabIndex={0} role="region" aria-label="Udgivergrupper uden dansk mærke">
              <table className="w-full text-sm sm:min-w-[32rem]" aria-label="Udgivergrupper uden dansk mærke">
                <thead className="text-left text-text-3">
                  <tr className="border-b border-line">
                    <th className="py-1.5 pr-3 font-medium">Gruppe</th>
                    <th className="px-2 py-1.5 text-right font-medium">Antal målt</th>
                    <th className="py-1.5 pl-2 text-right font-medium">Dansk tale %</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-line">
                  {insights.groups.length === 0 ? <tr><td colSpan={3} className="py-2 text-text-3">Ingen grupper med nok målinger endnu.</td></tr> : null}
                  {insights.groups.map((row) => (
                    <tr key={row.name}>
                      <td className="py-1.5 pr-3 font-medium">{row.name}</td>
                      <td className="tabular px-2 py-1.5 text-right">{row.measured}</td>
                      <td className="tabular py-1.5 pl-2 text-right">{share(row.danish_audio, row.measured)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </div>
      ) : null}
    </Card>
  )
}

export function ReadinessPage() {
  const readiness = useQuery({
    queryKey: ["readiness"],
    queryFn: ({ signal }) => loadReadiness(signal),
    refetchInterval: (query) => (query.state.data?.[0]?.shield?.active ? 5_000 : 30_000),
  })
  const [profile, setProfile] = useState("main")
  const profiles = readiness.data ?? []
  const current = profiles.find((entry) => entry.profile === profile) ?? profiles[0]
  const shield = profiles[0]?.shield
  return (
    <div className="space-y-6">
      <PageHeader title="Klargøring" description="Hvor meget af kataloget der kan starte med det samme, og hvordan de seneste søgninger gik." />
      {readiness.error ? <ErrorBox error={readiness.error} retry={() => readiness.refetch()} /> : null}
      {readiness.isPending ? <Card><ListSkeleton rows={4} /></Card> : null}
      {shield ? <PlaybackShieldState shield={shield} /> : null}
      {profiles.length > 1 ? (
        <Segmented label="Profil" value={current?.profile ?? "main"} onChange={setProfile} options={profiles.map((entry) => ({ value: entry.profile, label: profileNames[entry.profile] ?? entry.profile }))} />
      ) : null}
      {current ? <ProfileReadiness status={current} /> : null}
      {readiness.data && profiles.length === 0 ? <Card><Empty title="Stremio og Nuvio er slået fra">Slå tilføjelsen til under Indstillinger → Stremio og Nuvio.</Empty></Card> : null}
      <Insights />
    </div>
  )
}
