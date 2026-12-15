import { Link } from "react-router"
import { Settings } from "lucide-react"

import { PlaybackSection } from "@/components/playback"
import { PageHeader } from "@/components/ui"

export function PlaybackPage() {
  return (
    <>
      <PageHeader
        title="Afspilning"
        description="Se i realtid hvem der ser hvad, aktuel båndbredde og seneste afspilninger i Stremio og Nuvio."
        actions={(
          <Link to="/indstillinger/stremio" className="inline-flex min-h-10 items-center gap-2 rounded-lg border border-line bg-surface px-3.5 text-sm font-medium hover:bg-surface-2">
            <Settings aria-hidden className="size-4" />
            Personer og adresser
          </Link>
        )}
      />
      <PlaybackSection />
    </>
  )
}
