import { useState } from "react"
import { Link } from "react-router"
import { Settings } from "lucide-react"

import { PlaybackSection, type DayWindow } from "@/features/playback/views"
import { PageHeader, Segmented } from "@/components/ui"

export function PlaybackPage() {
  const [days, setDays] = useState<DayWindow>("7")
  return (
    <>
      <PageHeader
        title="Afspilning"
        description="Se i realtid hvem der ser hvad, aktuel båndbredde og seneste afspilninger i Stremio og Nuvio."
        actions={(
          <>
            <Segmented
              label="Periode"
              value={days}
              onChange={setDays}
              options={[
                { value: "1", label: "24 t" },
                { value: "7", label: "7 dage" },
                { value: "30", label: "30 dage" },
                { value: "90", label: "90 dage" },
              ]}
            />
            <Link to="/indstillinger/stremio" className="inline-flex min-h-10 items-center gap-2 rounded-lg border border-line bg-surface px-3.5 text-sm font-medium hover:bg-surface-2">
              <Settings aria-hidden className="size-4" />
              Personer og adresser
            </Link>
          </>
        )}
      />
      <PlaybackSection days={days} />
    </>
  )
}
