import { useQuery } from "@tanstack/react-query"
import { ChevronRight, SearchCheck } from "lucide-react"
import { Link } from "react-router"

import { loadSetupStatus } from "@/api/client"
import { altMountSilent, displaySetupSteps, openSetupSteps } from "@/lib/setup"

/** Shown only while a required setup step is missing. */
export function SetupBanner() {
  const query = useQuery({ queryKey: ["setup", "status"], queryFn: ({ signal }) => loadSetupStatus(signal), refetchInterval: 60_000 })
  if (!query.data || query.data.complete) return null
  const required = displaySetupSteps(query.data.steps).filter((step) => !step.optional)
  const missing = openSetupSteps(query.data.steps)
  const silent = missing.length > 0 && missing.every(altMountSilent)
  return (
    <Link to={silent ? "/indstillinger/usenet-servere" : "/kom-i-gang"} className="flex items-center gap-3.5 rounded-2xl border border-info/30 bg-info-soft p-4 text-sm shadow-card transition-colors hover:brightness-[0.98] sm:p-5">
      <span aria-hidden className="flex size-9 shrink-0 items-center justify-center rounded-xl bg-surface text-info"><SearchCheck className="size-4" /></span>
      <div className="min-w-0 flex-1">
        <div className="font-semibold">{silent ? "AltMount svarer ikke" : "Opsætningen er ikke færdig"}</div>
        <div className="mt-0.5 text-text-2">{silent ? "Film og serier kan ikke hentes eller afspilles, før den svarer igen. Se hvorfor." : `${required.length - missing.length} af ${required.length} trin er klaret. Se, hvad der mangler.`}</div>
      </div>
      <ChevronRight aria-hidden className="size-4 shrink-0 text-text-3" />
    </Link>
  )
}
