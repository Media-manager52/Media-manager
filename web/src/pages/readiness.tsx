import { useQuery } from "@tanstack/react-query"
import { Gauge } from "lucide-react"
import { useState } from "react"

import { loadReadiness, type APIReadiness } from "@/api/client"
import { Card, CardHeader, Empty, ErrorBox, ListSkeleton, PageHeader, Segmented } from "@/components/ui"
import { formatDateTime, formatRelative } from "@/format"

const profileNames: Record<string, string> = { main: "Voksen", kids: "Børn og Unge" }

const percent = (part: number, whole: number) => (whole > 0 ? Math.round((part / whole) * 100) : 0)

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

export function ReadinessPage() {
  const readiness = useQuery({ queryKey: ["readiness"], queryFn: ({ signal }) => loadReadiness(signal), refetchInterval: 60_000 })
  const [profile, setProfile] = useState("main")
  const profiles = readiness.data ?? []
  const current = profiles.find((entry) => entry.profile === profile) ?? profiles[0]
  return (
    <div className="space-y-6">
      <PageHeader title="Klargøring" description="Hvor meget af kataloget der kan starte med det samme, og hvordan de seneste søgninger gik." />
      {readiness.error ? <ErrorBox error={readiness.error} retry={() => readiness.refetch()} /> : null}
      {readiness.isPending ? <Card><ListSkeleton rows={4} /></Card> : null}
      {profiles.length > 1 ? (
        <Segmented label="Profil" value={current?.profile ?? "main"} onChange={setProfile} options={profiles.map((entry) => ({ value: entry.profile, label: profileNames[entry.profile] ?? entry.profile }))} />
      ) : null}
      {current ? <ProfileReadiness status={current} /> : null}
      {readiness.data && profiles.length === 0 ? <Card><Empty title="Stremio og Nuvio er slået fra">Slå tilføjelsen til under Indstillinger → Stremio og Nuvio.</Empty></Card> : null}
    </div>
  )
}
