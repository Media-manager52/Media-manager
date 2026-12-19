import { useMutation, useQuery } from "@tanstack/react-query"
import { ChevronDown, Gauge, Shield } from "lucide-react"
import { useState } from "react"

import { loadIndexerROI, loadMeasurementInsights, loadReadiness, retryPremeasure, type APIIndexerROIRow, type APILastRun, type APINextPremeasure, type APIReadiness } from "@/api/client"
import { SelectionInsights } from "@/components/selection-insights"
import { Badge, Button, Card, CardHeader, Dot, Empty, ErrorBox, ListSkeleton, PageHeader, Segmented } from "@/components/ui"
import { formatDateTime, formatNumber, formatRelative } from "@/format"
import { errorMessage, indexerROIAmbiguousNameHint, indexerROIVerdictLabel, indexerROIVerdictTone, nameHintLabel, premeasureRetryResultText, reliabilityRankLabel } from "@/i18n"
import type { ExplainedMissingTitle } from "@/lib/readiness"

const profileNames: Record<string, string> = { main: "Voksen", kids: "Børn og Unge" }

const nextRunDays: Record<string, string> = { tonight: "i nat", today: "i dag", tomorrow: "i morgen" }

/** The owner's answer: when the next night run is, and how much is queued for it. */
export function nextPremeasureText(next: APINextPremeasure): string {
  const day = next.day ? nextRunDays[next.day] : undefined
  const parts = [`Næste klargøring: kl. ${(next.time ?? "").replace(":", ".")}${day ? ` ${day}` : ""}.`]
  if (typeof next.waiting === "number") {
    const personal = next.waiting_personal ?? 0
    if (next.waiting === 0) parts.push("Ingen titler venter.")
    else parts.push(`${next.waiting} ${next.waiting === 1 ? "titel" : "titler"} venter${personal > 0 ? `, heraf ${personal} fra Min liste` : ""}.`)
  }
  if (next.deferred_by_shield) {
    const streams = next.deferred_streams ?? 0
    parts.push(streams === 1 ? "Udsat fordi 1 ser lige nu." : `Udsat fordi ${streams} ser lige nu.`)
  }
  return parts.join(" ")
}

const percent = (part: number, whole: number) => (whole > 0 ? Math.round((part / whole) * 100) : 0)

/** Plain Danish summary of what the last night run did. */
export function lastRunExplanation(run: APILastRun): string {
  if (run.running) return "Nattekørslen kører lige nu. Tallene nedenfor er det, den har nået indtil nu."
  const ready = `${formatNumber(run.ready)} ${run.ready === 1 ? "titel er klar" : "titler er klar"} nu.`
  const skipped = run.shield_skipped === 0
    ? "Ingen blev sprunget over af afspilningsskjoldet."
    : `${formatNumber(run.shield_skipped)} ${run.shield_skipped === 1 ? "titel blev sprunget over" : "titler blev sprunget over"}, fordi afspilningsskjoldet var aktivt.`
  const failed = run.failed === 0
    ? "Ingen fejlede."
    : `${formatNumber(run.failed)} ${run.failed === 1 ? "titel fejlede" : "titler fejlede"}.`
  return `${ready} ${skipped} ${failed}`
}

function LastRunMetric({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="rounded-xl border border-line bg-surface p-4">
      <div className="text-xs font-medium text-text-2">{label}</div>
      <div className="mt-1 text-2xl font-semibold tabular-nums">{value}</div>
      {hint ? <div className="mt-1 text-xs text-text-3">{hint}</div> : null}
    </div>
  )
}

function LastRunCard({ run }: { run: APILastRun }) {
  const finished = run.running ? "Kører lige nu" : run.finished ? formatRelative(run.finished) : "Ikke færdig"
  return (
    <Card>
      <CardHeader title="Seneste nattekørsel" description={lastRunExplanation(run)} />
      <div className="grid gap-3 px-5 pb-5 sm:grid-cols-2 xl:grid-cols-4">
        <LastRunMetric label="Klar nu" value={formatNumber(run.ready)} />
        <LastRunMetric label="Sprunget over af skjoldet" value={formatNumber(run.shield_skipped)} hint="Fordi afspilningsskjoldet var aktivt" />
        <LastRunMetric label="Fejlede" value={formatNumber(run.failed)} />
        <LastRunMetric label="Sidst færdig" value={finished} hint={run.finished ? formatDateTime(run.finished) : undefined} />
      </div>
    </Card>
  )
}

/** Collapsed row for the detailed tables, with a chevron that points down when open. */
function DetailSummary({ label }: { label: string }) {
  return (
    <summary className="flex min-h-10 cursor-pointer list-none items-center justify-between gap-2 px-5 py-3 text-sm font-medium text-text-2 hover:text-text [&::-webkit-details-marker]:hidden">
      {label}
      <ChevronDown aria-hidden className="size-4 shrink-0 transition-transform group-open:rotate-180" />
    </summary>
  )
}

function PlaybackShieldState({ shield }: { shield: NonNullable<APIReadiness["shield"]> }) {
  const state = !shield.enabled
    ? "Afspilningsskjold: slået fra"
    : shield.active
      ? `Afspilningsskjold: aktivt, ${shield.live_streams} ser lige nu – klargøring venter`
      : "Afspilningsskjold: klar – ingen ser noget lige nu"
  return (
    <div role="status" className="flex items-start gap-3 rounded-2xl border border-accent/20 bg-accent-soft p-4 shadow-card">
      <span className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-surface text-accent-strong shadow-sm">
        <Shield aria-hidden className="size-5" />
      </span>
      <div className="min-w-0">
        <div className="text-sm font-semibold">{state}</div>
        <p className="mt-1 text-xs text-text-2">
          Når nogen ser noget, holder klargøring, målinger og katalogbygning pause, så afspilningen får forbindelsen og disken for sig selv. Du kan slå det til eller fra under Indstillinger → Stremio og Nuvio.
        </p>
      </div>
    </div>
  )
}

function Donut({ label, value }: { label: string; value: number }) {
  const radius = 26
  const circumference = 2 * Math.PI * radius
  const offset = circumference * (1 - value / 100)
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={value}
      className="relative inline-flex size-20 shrink-0 items-center justify-center"
    >
      <svg viewBox="0 0 64 64" aria-hidden className="size-20 -rotate-90">
        <circle cx="32" cy="32" r={radius} fill="none" strokeWidth="7" style={{ stroke: "var(--surface-3)" }} />
        <circle
          cx="32"
          cy="32"
          r={radius}
          fill="none"
          strokeWidth="7"
          strokeLinecap="round"
          strokeDasharray={circumference}
          strokeDashoffset={offset}
          style={{ stroke: "var(--accent)" }}
        />
      </svg>
      <span className="absolute text-lg font-semibold tabular-nums">{value} %</span>
    </div>
  )
}

function DonutCard({ label, part, whole, detail }: { label: string; part: number; whole: number; detail: string }) {
  const value = percent(part, whole)
  return (
    <div className="flex items-center gap-4 rounded-xl border border-line bg-surface p-4">
      <Donut label={label} value={value} />
      <div className="min-w-0">
        <div className="text-sm font-medium text-text-2">{label}</div>
        <div className="mt-1 text-xs text-text-3">{detail}</div>
      </div>
    </div>
  )
}

function MissingTitleRow({ profile, title }: { profile: string; title: ExplainedMissingTitle }) {
  const retry = useMutation({
    mutationFn: () => retryPremeasure({ profile, imdb: title.imdb, kind: title.kind ?? "movie", season: title.season, episode: title.episode }),
  })
  const covered = retry.data ? ["library", "ready", "covered"].includes(retry.data.outcome) : false
  return (
    <li className="py-2">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="font-medium">{title.name}</div>
          {title.explanation ? (
            <p className="mt-0.5 flex items-start gap-1.5 text-text-2">
              <Dot tone={title.explanation.severity} />
              <span>{title.explanation.sentence}</span>
            </p>
          ) : null}
          <div className="text-text-3">{title.reason}</div>
        </div>
        <Button variant="secondary" busy={retry.isPending} onClick={() => retry.mutate()}>Prøv igen</Button>
      </div>
      {retry.data ? (
        <p role="status" className={`mt-1 text-xs ${covered ? "text-good" : "text-text-2"}`}>
          Prøvning nu: {premeasureRetryResultText(retry.data.outcome, retry.data.reason)}
        </p>
      ) : null}
      {retry.error ? (
        <p role="alert" className="mt-1 text-xs text-bad">{errorMessage(retry.error)}</p>
      ) : null}
    </li>
  )
}

function ReasonBars({ reasons }: { reasons: ReadonlyArray<{ reason: string; count: number }> }) {
  const shown = reasons.slice(0, 8)
  const max = Math.max(1, ...shown.map((entry) => entry.count))
  return (
    <ul className="space-y-3">
      {shown.map((reason) => (
        <li key={reason.reason}>
          <div className="flex items-baseline justify-between gap-4 text-sm">
            <span className="text-text-2">{reason.reason.replace("de N udgaver", "udgaverne")}</span>
            <span className="tabular-nums text-text-3">{reason.count}</span>
          </div>
          <div className="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-surface-3">
            <div className="h-full rounded-full bg-accent" style={{ width: `${(reason.count / max) * 100}%` }} />
          </div>
        </li>
      ))}
    </ul>
  )
}

function ProfileReadiness({ status }: { status: APIReadiness }) {
  const run = status.premeasure
  const next = status.next_premeasure
  return (
    <div className="space-y-5">
      {status.last_run ? <LastRunCard run={status.last_run} /> : null}
      {next ? <p className="text-sm text-text-2">{nextPremeasureText(next)}</p> : null}
      {run ? (
        <Card>
          <CardHeader
            title="Klar med det samme"
            description={run.running ? "Kører lige nu." : `Seneste nattekørsel ${run.finished ? formatRelative(run.finished) : formatRelative(run.started)}. Film med en målt dansk udgave starter uden ventetid.`}
          />
          <div className="grid gap-3 px-5 pb-5 sm:grid-cols-2 xl:grid-cols-4">
            <DonutCard label="Forsiden" part={run.first_screen.covered} whole={run.first_screen.films} detail={`${run.first_screen.covered} af ${run.first_screen.films} film på første skærm`} />
            <DonutCard
              label="Personlige titler"
              part={run.personal?.covered ?? 0}
              whole={run.personal?.films ?? 0}
              detail={run.personal?.films ? `${run.personal.covered} af ${run.personal.films} fra Min liste og serier I ser` : "Ingen personlige titler i nat"}
            />
            <DonutCard label="Hele kataloget" part={run.covered} whole={run.total} detail={`${run.covered} af ${run.total} film · ${run.from_library} fra biblioteket`} />
            <div className="rounded-xl border border-line bg-surface p-4">
              <div className="text-sm font-medium text-text-2">Mangler</div>
              <div className="mt-1 text-3xl font-semibold tabular-nums">{run.missing}</div>
              <div className="mt-1.5 text-xs text-text-3">{run.covered_tonight ? `${run.covered_tonight} nye klar i nat` : "Ingen nye i nat"}</div>
            </div>
          </div>
          {run.missing_titles.length > 0 ? (
            <details className="border-t border-line px-5 py-4 text-sm">
              <summary className="min-h-10 cursor-pointer py-2.5 font-medium">Se manglende film ({Math.min(run.missing_titles.length, run.missing)} af {run.missing})</summary>
              <ul className="mt-2 divide-y divide-line">
                {run.missing_titles.map((title) => (
                  <MissingTitleRow key={`${title.imdb}|${title.kind}|${title.season ?? ""}|${title.episode ?? ""}`} profile={status.profile} title={title} />
                ))}
              </ul>
            </details>
          ) : null}
        </Card>
      ) : (
        <Card><Empty title="Ingen nattekørsel endnu" icon={<Gauge aria-hidden className="size-8" />}>Når kataloget måles om natten, vises dækningen her.</Empty></Card>
      )}
      <div className="grid gap-5 lg:grid-cols-2">
        {run && run.missing_reasons.length > 0 ? (
          <Card>
            <CardHeader title="Hvorfor film mangler" />
            <div className="px-5 py-4">
              <ReasonBars reasons={run.missing_reasons} />
            </div>
          </Card>
        ) : null}
        <Card className={run?.missing_reasons.length ? undefined : "lg:col-span-2"}>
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
    </div>
  )
}

function Insights() {
  const query = useQuery({ queryKey: ["streaming", "insights"], queryFn: ({ signal }) => loadMeasurementInsights(signal), refetchInterval: 60_000 })
  const share = (part: number, whole: number) => (whole > 0 ? `${percent(part, whole)} %` : "–")
  const insights = query.data
  return (
    <section className="px-5 py-5">
      <h2 className="text-base font-semibold">Indexer-indsigt</h2>
      <p className="mt-0.5 text-sm text-text-2">Lært af rigtige målinger af uploads: hvor ofte der faktisk var dansk tale og danske undertekster.</p>
      {query.error ? <div className="mt-4"><ErrorBox error={query.error} retry={() => query.refetch()} /></div> : null}
      {query.isPending ? <ListSkeleton rows={3} /> : null}
      {insights ? (
        <details className="group mt-3">
          <DetailSummary label="Vis målinger pr. indexer" />
          <div className="divide-y divide-line border-t border-line">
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
            <p className="mt-1 text-xs text-text-3 sm:hidden">Træk til siden for at se alle kolonner.</p>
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
            <p className="mt-1 text-xs text-text-3 sm:hidden">Træk til siden for at se alle kolonner.</p>
          </section>
          <section className="px-5 py-4">
            <h3 className="text-sm font-semibold">Udgivergrupper uden dansk mærke</h3>
            <p className="mt-0.5 text-xs text-text-3">Udgivergrupper uden et dansk mærke i navnet med mindst to målinger, sorteret efter hvor ofte målingen fandt dansk tale.</p>
            <div className="mt-2 overflow-x-auto" tabIndex={0} role="region" aria-label="Udgivergrupper uden dansk mærke">
              <table className="w-full text-sm sm:min-w-[44rem]" aria-label="Udgivergrupper uden dansk mærke">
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
            <p className="mt-1 text-xs text-text-3 sm:hidden">Træk til siden for at se alle kolonner.</p>
          </section>
          <section className="px-5 py-4">
            <h3 className="text-sm font-semibold">Udgivergruppers pålidelighed</h3>
            <p className="mt-0.5 text-xs text-text-3">Målt på tværs af titler: om uploads kunne læses. Efter mindst 10 forsøg foretrækkes grupper med højst 10 % ulæselige, og grupper med 30 % eller flere nedprioriteres i listen og i klargøringen.</p>
            <div className="mt-2 overflow-x-auto" tabIndex={0} role="region" aria-label="Udgivergruppers pålidelighed">
              <table className="w-full text-sm sm:min-w-[36rem]" aria-label="Udgivergruppers pålidelighed">
                <thead className="text-left text-text-3">
                  <tr className="border-b border-line">
                    <th className="py-1.5 pr-3 font-medium">Gruppe</th>
                    <th className="px-2 py-1.5 text-right font-medium">Målt</th>
                    <th className="px-2 py-1.5 text-right font-medium">Ulæselige</th>
                    <th className="py-1.5 pl-2 text-right font-medium">Vurdering</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-line">
                  {(insights.reliability_groups ?? []).length === 0 ? <tr><td colSpan={4} className="py-2 text-text-3">Ingen grupper med nok forsøg endnu.</td></tr> : null}
                  {(insights.reliability_groups ?? []).map((row) => (
                    <tr key={row.name}>
                      <td className="py-1.5 pr-3 font-medium">{row.name}</td>
                      <td className="tabular px-2 py-1.5 text-right">{row.measured}</td>
                      <td className="tabular px-2 py-1.5 text-right">{row.unreadable}</td>
                      <td className={`py-1.5 pl-2 text-right ${row.rank > 0 ? "text-good" : row.rank < 0 ? "text-bad" : "text-text-3"}`}>
                        {reliabilityRankLabel(row.rank)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <p className="mt-1 text-xs text-text-3 sm:hidden">Træk til siden for at se alle kolonner.</p>
          </section>
          </div>
        </details>
      ) : null}
    </section>
  )
}

function roiFailureSummary(row: APIIndexerROIRow): string {
  const parts: string[] = []
  if (row.missing_articles_30d > 0) {
    parts.push(`${formatNumber(row.missing_articles_30d)} ${row.missing_articles_30d === 1 ? "manglende artikel" : "manglende artikler"}`)
  }
  if (row.start_failures_30d > 0) parts.push(`${formatNumber(row.start_failures_30d)} kunne ikke starte`)
  return parts.length > 0 ? parts.join(" · ") : "–"
}

function IndexerROI() {
  const query = useQuery({ queryKey: ["streaming", "indexer-roi"], queryFn: ({ signal }) => loadIndexerROI(signal), refetchInterval: 60_000 })
  const roi = query.data
  return (
    <section className="px-5 py-5">
      <h2 className="text-base font-semibold">Indexer-ROI</h2>
      <p className="mt-0.5 text-sm text-text-2">De sidste 30 dage pr. indexer: søgninger, API-brug lige nu, udgivelser seerne har set til slut, målt dansk tale og fejl.</p>
      {query.error ? <div className="mt-4"><ErrorBox error={query.error} retry={() => query.refetch()} /></div> : null}
      {query.isPending ? <ListSkeleton rows={3} /> : null}
      {roi ? (
        <details className="group mt-3">
          <DetailSummary label="Vis udbytte pr. indexer" />
          <div className="border-t border-line pt-4">
          <div className="overflow-x-auto" tabIndex={0} role="region" aria-label="Indexer-ROI">
            <table className="w-full text-sm sm:min-w-[44rem]" aria-label="Indexer-ROI">
              <thead className="text-left text-text-3">
                <tr className="border-b border-line">
                  <th className="py-1.5 pr-3 font-medium">Indexer</th>
                  <th className="px-2 py-1.5 font-medium">Vurdering</th>
                  <th className="px-2 py-1.5 text-right font-medium" title="Søgninger hos indexeren de sidste 30 dage">Søgninger</th>
                  <th className="px-2 py-1.5 text-right font-medium" title="Brugt / grænse lige nu">API-brug</th>
                  <th className="px-2 py-1.5 text-right font-medium" title="Forskellige udgivelser, seerne har set til slut (mindst 90 % af filen), de sidste 30 dage">Set til slut</th>
                  <th className="px-2 py-1.5 text-right font-medium" title="Dansk tale blandt udgivelser målt de sidste 30 dage">Dansk tale</th>
                  <th className="py-1.5 pl-2 text-right font-medium" title="Manglende Usenet-artikler og udgivelser, der ikke kunne starte, de sidste 30 dage">Fejl</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {roi.indexers.length === 0 ? <tr><td colSpan={7} className="py-2 text-text-3">Ingen indexere endnu.</td></tr> : null}
                {roi.indexers.map((row) => (
                  <tr key={row.integration_id} className={row.enabled ? undefined : "bg-surface-2/60"}>
                    <td className="py-1.5 pr-3">
                      <span className="font-medium">{row.name}</span>
                      {row.enabled ? null : <span className="ml-2 text-xs text-text-3">Slået fra</span>}
                      {row.ambiguous_name ? <span className="mt-0.5 block text-xs text-warn">{indexerROIAmbiguousNameHint}</span> : null}
                    </td>
                    <td className="px-2 py-1.5"><Badge tone={indexerROIVerdictTone(row.verdict)}>{indexerROIVerdictLabel(row.verdict)}</Badge></td>
                    <td className="tabular px-2 py-1.5 text-right">{formatNumber(row.searches_30d)}</td>
                    <td className="tabular px-2 py-1.5 text-right" title={row.api_limit.from_indexer ? "Indexerens egen tæller indgår i forbruget lige nu (brugt / grænse)" : "Media Managers eget forbrug lige nu (brugt / grænse)"}>
                      {row.api_limit.limit > 0 ? `${formatNumber(row.api_limit.used)} / ${formatNumber(row.api_limit.limit)}` : "–"}
                    </td>
                    <td className="tabular px-2 py-1.5 text-right">{formatNumber(row.finished_uploads_30d)}</td>
                    <td className="tabular px-2 py-1.5 text-right">{row.measured_30d > 0 ? `${formatNumber(row.danish_audio_30d)} af ${formatNumber(row.measured_30d)}` : "–"}</td>
                    <td className="tabular py-1.5 pl-2 text-right">{roiFailureSummary(row)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="mt-1 text-xs text-text-3 sm:hidden">Træk til siden for at se alle kolonner.</p>
          <p className="mt-2 text-xs text-text-3">
            Vurderingen ser på udbyttet de sidste 30 dage: <strong>Giver meget</strong> ved mindst 3 udgivelser set til slut, <strong>Giver lidt</strong> ved færre eller målt dansk tale, og <strong>Bruger kun forespørgsler</strong>, når indexeren har været brugt uden udbytte. Uden data står der <strong>Ingen data endnu</strong>. API-brug er brugen lige nu. Hvis to indexere har samme navn, kan seernes afsluttede udgivelser og fejl ikke fordeles mellem dem; søgninger og målinger tælles stadig hver for sig.
          </p>
          </div>
        </details>
      ) : null}
    </section>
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
      <PageHeader
        title="Klargøring"
        description="Hvor meget af kataloget der kan starte med det samme, og hvordan de seneste søgninger gik."
        actions={profiles.length > 1 ? (
          <Segmented
            label="Profil"
            value={current?.profile ?? "main"}
            onChange={setProfile}
            options={profiles.map((entry) => ({ value: entry.profile, label: profileNames[entry.profile] ?? entry.profile }))}
          />
        ) : undefined}
      />
      {readiness.error ? <ErrorBox error={readiness.error} retry={() => readiness.refetch()} /> : null}
      {readiness.isPending ? <Card><ListSkeleton rows={4} /></Card> : null}
      {shield ? <PlaybackShieldState shield={shield} /> : null}
      {current ? <ProfileReadiness status={current} /> : null}
      {current?.selection ? <SelectionInsights key={current.profile} data={current.selection} kids={current.profile === "kids"} /> : null}
      {readiness.data && profiles.length === 0 ? <Card><Empty title="Stremio og Nuvio er slået fra">Slå tilføjelsen til under Indstillinger → Stremio og Nuvio.</Empty></Card> : null}
      <Card>
        <details className="group">
          <summary className="flex min-h-10 cursor-pointer list-none items-center justify-between gap-2 px-5 py-4 text-base font-semibold hover:text-text [&::-webkit-details-marker]:hidden">
            Detaljer om indexere
            <ChevronDown aria-hidden className="size-4 shrink-0 transition-transform group-open:rotate-180" />
          </summary>
          <div className="divide-y divide-line border-t border-line">
            <Insights />
            <IndexerROI />
          </div>
        </details>
      </Card>
    </div>
  )
}
