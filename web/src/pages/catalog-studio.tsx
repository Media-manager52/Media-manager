import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { ArrowDown, ArrowUp, History, RotateCcw } from "lucide-react"
import { useState } from "react"
import { Link } from "react-router"

import {
  lintCatalogStudio, loadCatalogStudio, loadCatalogs, previewCatalogRow, restoreBuiltinCatalog, restoreCatalogVersion, saveCatalogStudio,
  type CatalogConfigDoc, type CatalogConfigLibrary, type CatalogConfigRow, type CatalogLintReport,
} from "@/api/client"
import { useToast } from "@/components/toast"
import { Badge, Button, Card, CardHeader, cx, Dialog, ErrorBox, ListSkeleton, PageHeader, Segmented } from "@/components/ui"
import { formatDateTime, formatRelative, pluralize } from "@/format"
import { catalogLintRowLabel, catalogLintSummary, catalogLintWarningText, catalogMoveLabel, catalogMoveStatus, errorMessage } from "@/i18n"
import { initialReorderState, moveRow, reorderReducer } from "@/lib/catalog-reorder"
import { useKidsProfile } from "@/lib/kids-profile"

function LintBox({ lint }: { lint: CatalogLintReport }) {
  if (lint.errors.length === 0 && lint.warnings.length === 0) {
    return <p className="rounded-xl bg-good-soft px-4 py-3 text-sm text-good" role="status">Ingen advarsler · {lint.rows} rækker.</p>
  }
  return (
    <div className="space-y-2.5 rounded-xl border border-line bg-surface-2/40 px-4 py-3 text-sm" role="status">
      {lint.errors.map((error) => <p key={error}><span className="font-medium text-bad">Fejl:</span> {error}</p>)}
      {lint.errors.length > 0 ? <p className="text-xs text-text-3">Ret fejlene, før du gemmer.</p> : null}
      {lint.warnings.length > 0 ? (
        <div className="space-y-1.5">
          <p className="font-medium text-warn">{catalogLintSummary(lint.warnings.length)}</p>
          <ul className="space-y-2">
            {lint.warnings.map((warning, index) => {
              const labels = [...new Set(warning.rows.map(catalogLintRowLabel))]
              return (
                <li key={`${warning.code}-${index}`} className="space-y-1">
                  <p>{catalogLintWarningText(warning)}</p>
                  {labels.length > 0 ? (
                    <div className="flex flex-wrap gap-1">
                      {labels.map((label) => <span key={label} className="rounded-md bg-warn-soft px-2 py-0.5 text-xs font-medium text-warn">{label}</span>)}
                    </div>
                  ) : null}
                </li>
              )
            })}
          </ul>
          <p className="text-xs text-text-3">Advarsler forhindrer dig ikke i at gemme. Tjekket bruger kataloget fra den seneste bygning.</p>
        </div>
      ) : null}
    </div>
  )
}

const iconButton = "inline-flex size-10 items-center justify-center rounded-lg text-text-3 hover:bg-surface-2 hover:text-text disabled:opacity-30"

// Same row id the server derives when the settings leave id out.
const catalogRowID = (library: CatalogConfigLibrary, row: CatalogConfigRow) =>
  row.id?.trim() || `${library.id.trim()}-${row.name.trim().toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "")}`

const catalogRowCount = (doc: CatalogConfigDoc) => (doc.libraries ?? []).reduce((total, library) => total + library.rows.length, 0)

// Stable keys per library row so moving a row keeps keyboard focus on its button.
function rowKeys(library: CatalogConfigLibrary): string[] {
  const seen = new Map<string, number>()
  return library.rows.map((row) => {
    const base = catalogRowID(library, row)
    const count = seen.get(base) ?? 0
    seen.set(base, count + 1)
    return count === 0 ? base : `${base}-${count}`
  })
}

const ZERO_ROWS_ERROR = "Kataloget skal have mindst én række."

function Editor({ profile, initial, followsBuiltin, running, versions, lint, setLint }: {
  profile: string; initial: CatalogConfigDoc; followsBuiltin: boolean; running: boolean; versions: Array<{ id: string; note: string; created_at: string }>
  lint: CatalogLintReport | null; setLint: (lint: CatalogLintReport | null) => void
}) {
  const toast = useToast()
  const client = useQueryClient()
  const [doc, setDoc] = useState<CatalogConfigDoc>(initial)
  const [json, setJson] = useState("")
  const [advanced, setAdvanced] = useState(false)
  const [note, setNote] = useState("")
  const [confirm, setConfirm] = useState<"builtin" | { id: string; label: string } | null>(null)
  const [previewRow, setPreviewRow] = useState<{ id: string; name: string } | null>(null)
  const dirty = JSON.stringify(doc) !== JSON.stringify(initial)

  const preview = useQuery({
    queryKey: ["catalog-preview", profile, previewRow?.id, doc],
    queryFn: ({ signal }) => previewCatalogRow(profile, doc, previewRow?.id ?? "", signal),
    enabled: previewRow !== null,
  })

  const current = (): CatalogConfigDoc | null => {
    if (!advanced) return doc
    try {
      return JSON.parse(json) as CatalogConfigDoc
    } catch (error) {
      setLint({ errors: [`Indstillingerne er ikke gyldig JSON: ${(error as Error).message}`], warnings: [], rows: 0 })
      return null
    }
  }
  const refresh = () => {
    void client.invalidateQueries({ queryKey: ["catalog-studio", profile] })
    void client.invalidateQueries({ queryKey: ["catalogs"] })
  }
  const check = useMutation({
    mutationFn: (config: CatalogConfigDoc) => lintCatalogStudio(profile, config),
    onSuccess: ({ lint }) => setLint(lint),
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const save = useMutation({
    mutationFn: async (config: CatalogConfigDoc) => {
      // Automatically lint before saving. Warnings never block the save;
      // only blocking errors (bad JSON, missing names, duplicate ids, zero
      // rows) do.
      const { lint: checked } = await lintCatalogStudio(profile, config)
      const lint = catalogRowCount(config) === 0 && checked.errors.length === 0
        ? { ...checked, errors: [ZERO_ROWS_ERROR] }
        : checked
      setLint(lint)
      if (lint.errors.length) throw new Error("Ret fejlene først. Intet er gemt.")
      return await saveCatalogStudio(profile, config, note.trim())
    },
    onSuccess: () => {
      toast("good", "Gemt. Nuvio viser de nye rækker nu, og kataloget bygges med titlerne.")
      setNote("")
      refresh()
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const restore = useMutation({
    mutationFn: (target: "builtin" | { id: string }) => (target === "builtin" ? restoreBuiltinCatalog(profile) : restoreCatalogVersion(profile, target.id)),
    onSuccess: (_, target) => {
      setConfirm(null)
      setLint(null)
      toast("good", target === "builtin" ? "De indbyggede indstillinger bruges igen." : "Den tidligere version er gendannet.")
      refresh()
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })

  const setLibrary = (index: number, change: (library: CatalogConfigDoc["libraries"][number]) => CatalogConfigDoc["libraries"][number]) =>
    setDoc({ ...doc, libraries: doc.libraries.map((library, i) => (i === index ? change(library) : library)) })

  const locked = running || save.isPending || restore.isPending
  const moveLibrary = (from: number, to: number) => setDoc({ ...doc, libraries: moveRow(doc.libraries, from, to) })
  const moveLibraryRow = (index: number, direction: "up" | "down", rowIndex: number) => {
    const library = doc.libraries[index]
    if (!library) return
    const next = reorderReducer(initialReorderState(library.rows), { type: direction, index: rowIndex }).rows
    if (next === library.rows) return
    setLibrary(index, (lib) => ({ ...lib, rows: next }))
    toast("good", catalogMoveStatus(direction))
  }

  return (
    <div className="space-y-5">
      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
          <div className="text-sm">
            {followsBuiltin
              ? <><Badge tone="good">Indbyggede indstillinger</Badge> <span className="text-text-2">Følger nye versioner af Media Manager. Gemmer du egne ændringer, gør de det ikke længere.</span></>
              : <><Badge tone="info">Egne indstillinger</Badge> <span className="text-text-2">Nye versioner af Media Manager ændrer dem ikke.</span></>}
          </div>
          {!followsBuiltin ? <Button variant="ghost" onClick={() => setConfirm("builtin")}><RotateCcw aria-hidden className="size-4" />Brug de indbyggede igen</Button> : null}
        </div>
      </Card>

      <div className="flex flex-wrap items-center gap-3">
        <Segmented label="Redigering" value={advanced ? "json" : "simple"} onChange={(value) => {
          if (value === "json") { setJson(JSON.stringify(doc, null, 2)); setAdvanced(true) }
          else { const parsed = current(); if (parsed) { setDoc(parsed); setAdvanced(false) } }
        }} options={[{ value: "simple", label: "Rækker" }, { value: "json", label: "Avanceret (JSON)" }]} />
      </div>

      {advanced ? (
        <Card>
          <label className="block px-5 py-5 text-sm font-medium sm:px-6">
            Hele indstillingsfilen (filtre, sortering, sæsoner og alt andet)
            <textarea value={json} onChange={(event) => setJson(event.target.value)} spellCheck={false} rows={28} className="mt-2 w-full rounded-xl border border-line bg-surface-2 p-3.5 font-mono text-xs" />
          </label>
        </Card>
      ) : (
        <div className="space-y-4">
          {doc.libraries.map((library, libraryIndex) => {
            const keys = rowKeys(library)
            return (
            <Card key={library.id || libraryIndex}>
              <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-5 py-4 sm:px-6">
                <div className="min-w-0">
                  <h2 className="text-base font-semibold tracking-tight">{library.name}</h2>
                  <p className="mt-0.5 text-xs text-text-3">{library.type === "movie" ? "Film" : "Serier"}{library.teen ? " · Unge-sektion" : ""} · {pluralize(library.rows.length, "række", "rækker")}</p>
                </div>
                <div className="flex gap-1">
                  <button type="button" className={iconButton} aria-label={`Flyt ${library.name} op`} disabled={locked || libraryIndex === 0} onClick={() => moveLibrary(libraryIndex, libraryIndex - 1)}><ArrowUp className="size-4" /></button>
                  <button type="button" className={iconButton} aria-label={`Flyt ${library.name} ned`} disabled={locked || libraryIndex === doc.libraries.length - 1} onClick={() => moveLibrary(libraryIndex, libraryIndex + 1)}><ArrowDown className="size-4" /></button>
                </div>
              </div>
              <ul className="divide-y divide-line">
                {library.rows.map((row, rowIndex) => {
                  const enabled = row.enabled !== false
                  return (
                    <li key={keys[rowIndex]} className={cx("flex flex-wrap items-center gap-3 px-5 py-3 sm:px-6", !enabled && "bg-surface-2/50")}>
                      <input
                        aria-label={`Navn på rækken ${row.name}`}
                        value={row.name}
                        onChange={(event) => setLibrary(libraryIndex, (lib) => ({ ...lib, rows: lib.rows.map((r, i) => (i === rowIndex ? { ...r, name: event.target.value } : r)) }))}
                        className="h-10 min-w-48 flex-1 rounded-lg border border-line bg-surface px-3 text-sm"
                      />
                      <label className="flex cursor-pointer select-none items-center gap-1.5 px-1 text-xs text-text-2">
                        <input type="checkbox" checked={enabled} onChange={(event) => setLibrary(libraryIndex, (lib) => ({ ...lib, rows: lib.rows.map((r, i) => (i === rowIndex ? { ...r, enabled: event.target.checked } : r)) }))} />
                        Vises
                      </label>
                      <label className="flex cursor-pointer select-none items-center gap-1.5 px-1 text-xs text-text-2">
                        <input type="checkbox" checked={row.home === true} onChange={(event) => setLibrary(libraryIndex, (lib) => ({ ...lib, rows: lib.rows.map((r, i) => (i === rowIndex ? { ...r, home: event.target.checked } : r)) }))} />
                        På forsiden
                      </label>
                      <div className="flex gap-1">
                        <Button variant="ghost" className="h-8 text-xs" onClick={() => setPreviewRow({ id: catalogRowID(library, row), name: row.name })}>Vis eksempel</Button>
                        <button type="button" className={iconButton} aria-label={`${catalogMoveLabel("up")}: Flyt rækken ${row.name} op`} title={catalogMoveLabel("up")} disabled={locked || rowIndex === 0} onClick={() => moveLibraryRow(libraryIndex, "up", rowIndex)}><ArrowUp className="size-4" /></button>
                        <button type="button" className={iconButton} aria-label={`${catalogMoveLabel("down")}: Flyt rækken ${row.name} ned`} title={catalogMoveLabel("down")} disabled={locked || rowIndex === library.rows.length - 1} onClick={() => moveLibraryRow(libraryIndex, "down", rowIndex)}><ArrowDown className="size-4" /></button>
                      </div>
                    </li>
                  )
                })}
              </ul>
            </Card>
            )
          })}
        </div>
      )}

      <Card>
        <div className="space-y-4 px-5 py-5 sm:px-6">
          {lint ? <LintBox lint={lint} /> : null}
          <label className="block text-sm font-medium">
            Hvad har du ændret? (valgfrit, vises i historikken)
            <input value={note} onChange={(event) => setNote(event.target.value)} maxLength={200} className="mt-1.5 h-10 w-full rounded-lg border border-line bg-surface px-3 text-sm" />
          </label>
          <div className="flex flex-wrap gap-2">
            <Button busy={check.isPending} onClick={() => { const config = current(); if (config) check.mutate(config) }}>Tjek</Button>
            <Button variant="primary" busy={save.isPending} disabled={!dirty && !advanced} onClick={() => { const config = current(); if (config) save.mutate(config) }}>Gem og byg kataloget</Button>
            {dirty ? <Button variant="ghost" onClick={() => { setDoc(initial); setLint(null) }}>Fortryd ændringer</Button> : null}
          </div>
        </div>
      </Card>

      <Card>
        <CardHeader title={<span className="flex items-center gap-2"><History aria-hidden className="size-4" />Tidligere versioner</span>} description="Gemmes hver gang du ændrer noget. Gendanner du en version, gemmes den nuværende først." />
        {versions.length === 0 ? <p className="px-5 pb-5 text-sm text-text-2">Ingen tidligere versioner endnu.</p> : (
          <ul className="divide-y divide-line">
            {versions.slice(0, 20).map((version) => (
              <li key={version.id} className="flex flex-wrap items-center justify-between gap-2 px-5 py-3 text-sm sm:px-6">
                <span><span className="font-medium" title={formatDateTime(version.created_at)}>{formatRelative(version.created_at)}</span> <span className="text-text-2">{version.note}</span></span>
                <Button variant="ghost" className="h-8 text-xs" onClick={() => setConfirm({ id: version.id, label: formatDateTime(version.created_at) })}>Gendan</Button>
              </li>
            ))}
          </ul>
        )}
      </Card>

      <Dialog open={previewRow !== null} onClose={() => setPreviewRow(null)} title={previewRow ? `Eksempel: ${previewRow.name}` : "Eksempel"}>
        <div className="space-y-3">
          <p>Titlerne rækken ville vise i Nuvio med den nuværende katalogudgave. Intet er gemt.</p>
          {preview.isPending ? <p>Henter eksempel…</p> : null}
          {preview.error ? <p className="text-bad">{errorMessage(preview.error)}</p> : null}
          {preview.data ? (
            preview.data.titles.length === 0 ? <p>Rækken viser ingen titler endnu.</p> : (
              <>
                <p>Viser {preview.data.titles.length}{preview.data.title_count > preview.data.titles.length ? ` af ${preview.data.title_count}` : ""} titler.</p>
                <ul className="grid grid-cols-[repeat(auto-fill,minmax(5.5rem,1fr))] gap-3.5">
                  {preview.data.titles.map((title, index) => (
                    <li key={`${index}-${title.name}`} className="space-y-1">
                      <img src={title.poster} alt={title.name} loading="lazy" className="aspect-[2/3] w-full rounded-lg bg-surface-2 object-cover" />
                      <p className="text-xs font-medium text-text">{title.name}</p>
                      {title.year ? <p className="text-xs text-text-3">{title.year}</p> : null}
                    </li>
                  ))}
                </ul>
              </>
            )
          ) : null}
        </div>
      </Dialog>

      <Dialog
        open={confirm !== null}
        onClose={() => { if (!restore.isPending) setConfirm(null) }}
        title={confirm === "builtin" ? "Brug de indbyggede indstillinger?" : "Gendan versionen?"}
        footer={<>
          <Button variant="ghost" disabled={restore.isPending} onClick={() => setConfirm(null)}>Fortryd</Button>
          <Button variant="primary" busy={restore.isPending} onClick={() => confirm && restore.mutate(confirm === "builtin" ? "builtin" : { id: confirm.id })}>{confirm === "builtin" ? "Brug de indbyggede" : "Gendan"}</Button>
        </>}
      >
        <p className="text-sm text-text-2">{confirm === "builtin" ? "Dine egne ændringer gemmes som en tidligere version, så du kan få dem tilbage." : `Indstillingerne fra ${confirm && typeof confirm === "object" ? confirm.label : ""} bruges igen. De nuværende gemmes som en tidligere version.`}</p>
      </Dialog>
    </div>
  )
}

export function CatalogStudioPage() {
  const [choice, setChoice] = useState("main")
  const kids = useKidsProfile()
  const profile = kids ? choice : "main"
  // Keep the lint result on the page, not inside Editor: a successful save
  // refreshes the settings query and remounts Editor, and the owner must
  // still see the warnings from the automatic check before the save.
  const [lint, setLint] = useState<CatalogLintReport | null>(null)
  // A new answer starts the editor over and throws away unsaved changes. So only
  // a save or a restore may fetch again: not coming back to the tab, and not
  // showing an old answer while a new one is on its way (gcTime).
  const studio = useQuery({ queryKey: ["catalog-studio", profile], queryFn: ({ signal }) => loadCatalogStudio(profile, signal), refetchOnWindowFocus: false, refetchOnReconnect: false, gcTime: 0 })
  const catalogs = useQuery({
    queryKey: ["catalogs"],
    queryFn: ({ signal }) => loadCatalogs(signal),
    refetchInterval: (query) => (query.state.data?.some((item) => item.running) ? 5000 : 30000),
  })
  // The settings are only read again after a save, so the list, which is, says
  // when the build is done.
  const listed = catalogs.dataUpdatedAt > studio.dataUpdatedAt ? catalogs.data?.find((item) => item.profile === profile) : undefined
  const running = (listed ?? studio.data)?.running === true
  return (
    <div className="space-y-6">
      <PageHeader
        title="Katalogstudie"
        description="Ret rækkerne i Nuvio og Stremio: rækkefølge, navne, hvad der vises, og hvad der er på forsiden."
        actions={<Link to="/kataloger" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Tilbage til Kataloger</Link>}
      />
      {kids ? <Segmented label="Profil" value={profile} onChange={(value) => { setChoice(value); setLint(null) }} options={[{ value: "main", label: "Voksen" }, { value: "kids", label: "Børn og Unge" }]} /> : null}
      {studio.error ? <ErrorBox error={studio.error} retry={() => studio.refetch()} /> : null}
      {studio.isPending ? <Card><ListSkeleton rows={6} /></Card> : null}
      {studio.data ? <Editor key={`${profile}-${studio.dataUpdatedAt}`} profile={profile} initial={studio.data.config} followsBuiltin={studio.data.follows_builtin} running={running} versions={studio.data.versions} lint={lint} setLint={setLint} /> : null}
    </div>
  )
}
