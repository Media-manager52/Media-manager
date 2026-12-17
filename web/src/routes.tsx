import { lazy } from "react"
import { createBrowserRouter, Navigate, useRouteError } from "react-router"

import { AppShell } from "@/components/shell"
import { ErrorBox } from "@/components/ui"
import { isStaleBuildError, reloadForNewBuild, safeSession } from "@/lib/stale-build"

const AddPage = lazy(() => import("@/pages/add").then((m) => ({ default: m.AddPage })))
const AttentionPage = lazy(() => import("@/pages/attention").then((m) => ({ default: m.AttentionPage })))
const CalendarPage = lazy(() => import("@/pages/calendar").then((m) => ({ default: m.CalendarPage })))
const ReadinessPage = lazy(() => import("@/pages/readiness").then((m) => ({ default: m.ReadinessPage })))
const CatalogStudioPage = lazy(() => import("@/pages/catalog-studio").then((m) => ({ default: m.CatalogStudioPage })))
const CollectionsEditorPage = lazy(() => import("@/pages/collections-editor").then((m) => ({ default: m.CollectionsEditorPage })))
const FilesPage = lazy(() => import("@/pages/files").then((m) => ({ default: m.FilesPage })))
const PlexCollectionsPage = lazy(() => import("@/pages/plex-collections").then((m) => ({ default: m.PlexCollectionsPage })))
const SupportPage = lazy(() => import("@/pages/support").then((m) => ({ default: m.SupportPage })))
const CatalogsPage = lazy(() => import("@/pages/catalogs").then((m) => ({ default: m.CatalogsPage })))
const ErrorLogPage = lazy(() => import("@/pages/error-log").then((m) => ({ default: m.ErrorLogPage })))
const LibraryPage = lazy(() => import("@/pages/library").then((m) => ({ default: m.LibraryPage })))
const ListsPage = lazy(() => import("@/pages/lists").then((m) => ({ default: m.ListsPage })))
const MissingPage = lazy(() => import("@/pages/missing").then((m) => ({ default: m.MissingPage })))
const NotFoundPage = lazy(() => import("@/pages/not-found").then((m) => ({ default: m.NotFoundPage })))
const OverviewPage = lazy(() => import("@/pages/overview").then((m) => ({ default: m.OverviewPage })))
const PlaybackPage = lazy(() => import("@/pages/playback").then((m) => ({ default: m.PlaybackPage })))
const RequestsPage = lazy(() => import("@/pages/requests").then((m) => ({ default: m.RequestsPage })))
const SettingsPage = lazy(() => import("@/pages/settings").then((m) => ({ default: m.SettingsPage })))
const SetupPage = lazy(() => import("@/pages/setup").then((m) => ({ default: m.SetupPage })))
const StatusPage = lazy(() => import("@/pages/status").then((m) => ({ default: m.StatusPage })))
const SourcesPage = lazy(() => import("@/pages/sources").then((m) => ({ default: m.SourcesPage })))
const SystemPage = lazy(() => import("@/pages/system").then((m) => ({ default: m.SystemPage })))
const TitlePage = lazy(() => import("@/pages/title").then((m) => ({ default: m.TitlePage })))
const WorkPage = lazy(() => import("@/pages/work").then((m) => ({ default: m.WorkPage })))
const WorkflowPage = lazy(() => import("@/pages/workflow").then((m) => ({ default: m.WorkflowPage })))

function RouteError() {
  const error = useRouteError()
  // An open tab from before an update asks for page files that are gone.
  if (isStaleBuildError(error) && reloadForNewBuild(safeSession(), () => window.location.reload())) return null
  return <AppShell><ErrorBox error={error} retry={() => window.location.reload()} /></AppShell>
}

/** Old English paths keep working, so bookmarks and links in notes still land. */
const legacy: Array<[string, string]> = [
  ["/media", "/bibliotek?type=film"],
  ["/media/series", "/bibliotek?type=serier"],
  ["/requests", "/anmodninger"],
  ["/activity/queue", "/arbejde"],
  ["/calendar", "/kalender"],
  ["/discover", "/tilfoej"],
  ["/sources/indexers", "/kilder"],
  ["/settings/profiles", "/indstillinger/profiler"],
  ["/settings/storage", "/indstillinger/biblioteker"],
  ["/settings/connections", "/indstillinger/forbindelser"],
  ["/setup", "/kom-i-gang"],
  ["/system/health", "/system"],
  ["/system/backups", "/system/backup"],
  ["/system/problems", "/handling"],
  ["/v2", "/"],
  ["/v2/library", "/bibliotek"],
  ["/v2/requests", "/anmodninger"],
  ["/v2/attention", "/handling"],
]

export const router = createBrowserRouter([
  {
    element: <AppShell />,
    errorElement: <RouteError />,
    children: [
      { index: true, element: <OverviewPage /> },
      { path: "afspilning", element: <PlaybackPage /> },
      { path: "handling", element: <AttentionPage /> },
      { path: "fejl", element: <ErrorLogPage /> },
      { path: "fejlrapporter", element: <SupportPage /> },
      { path: "bibliotek/filer", element: <FilesPage /> },
      { path: "bibliotek/samlinger", element: <PlexCollectionsPage /> },
      { path: "klargoering", element: <ReadinessPage /> },
      { path: "bibliotek", element: <LibraryPage /> },
      { path: "bibliotek/mangler", element: <MissingPage /> },
      { path: "bibliotek/:id", element: <TitlePage /> },
      { path: "media/movies/:id", element: <TitlePage /> },
      { path: "media/series/:id", element: <TitlePage /> },
      { path: "tilfoej", element: <AddPage /> },
      { path: "anmodninger", element: <RequestsPage /> },
      { path: "arbejde", element: <WorkPage /> },
      { path: "arbejde/:id", element: <WorkflowPage /> },
      { path: "kalender", element: <CalendarPage /> },
      { path: "kataloger", element: <CatalogsPage /> },
      { path: "kataloger/studie", element: <CatalogStudioPage /> },
      { path: "kataloger/samlinger", element: <CollectionsEditorPage /> },
      { path: "kilder", element: <SourcesPage /> },
      { path: "lister", element: <ListsPage /> },
      { path: "kom-i-gang", element: <SetupPage /> },
      { path: "indstillinger", element: <Navigate to="/indstillinger/profiler" replace /> },
      { path: "indstillinger/:section", element: <SettingsPage /> },
      { path: "status", element: <StatusPage /> },
      { path: "system", element: <SystemPage /> },
      { path: "system/afspilning", element: <Navigate to="/afspilning" replace /> },
      { path: "system/:section", element: <SystemPage /> },
      ...legacy.map(([from, to]) => ({ path: from, element: <Navigate to={to} replace /> })),
      { path: "*", element: <NotFoundPage /> },
    ],
  },
])
