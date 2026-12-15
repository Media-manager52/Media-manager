import { Sparkles, X } from "lucide-react"
import { useState } from "react"
import { Link } from "react-router"

import { Card } from "@/components/ui"

/** Bump when the list below changes, so the card shows again once. */
const whatsNewVersion = "2026-12-14"
const storageKey = "mm-whats-new-seen"

const news: Array<{ title: string; text: string; to: string }> = [
  { title: "Min side til alle", text: "Hver person har sin egen side med QR-kode, tv-valg, Min liste og hvad de har set. Find linket ved hver person.", to: "/indstillinger/stremio" },
  { title: "Fejlrapporter", text: "Folk kan melde et problem med ét tryk. Du svarer her, og kan spærre en dårlig udgivelse i Nuvio.", to: "/fejlrapporter" },
  { title: "Statistik og Stream Doctor", text: "Grafer over afspilning, mest sete titler, skærmtid for børnene og forklaring på afspilninger, der gik galt.", to: "/afspilning" },
  { title: "Katalogstudie", text: "Ret rækkerne i Nuvio på hjemmesiden: rækkefølge, navne og forside. Alt kan rulles tilbage.", to: "/kataloger/studie" },
  { title: "Samlinger og Nuvio-profiler", text: "Skift billeder på fliserne, og send ændringer ud til alle Nuvio-profiler.", to: "/kataloger/samlinger" },
  { title: "Unge, Børn og gæstepas", text: "Vælg Voksen, Unge eller Børn pr. person, giv midlertidige gæstepas, eller lav en ny adresse, hvis en er blevet delt.", to: "/indstillinger/stremio" },
  { title: "Kun streaming?", text: "Skjul Plex-delene fra menuen under Moduler, så Oversigt handler om Nuvio.", to: "/indstillinger/moduler" },
  { title: "Klargøring og drift", text: "Se hvor meget der starter med det samme, serverens tilstand og loggen.", to: "/klargoering" },
]

function seen(): boolean {
  try {
    return localStorage.getItem(storageKey) === whatsNewVersion
  } catch {
    return false
  }
}

/** A one-time, dismissible tour of what is new, for an owner who is not technical. */
export function WhatsNewCard() {
  const [hidden, setHidden] = useState(seen)
  if (hidden) return null
  const close = () => {
    try {
      localStorage.setItem(storageKey, whatsNewVersion)
    } catch {
      // Private mode: the card just shows again next time.
    }
    setHidden(true)
  }
  return (
    <Card className="mb-6">
      <div className="flex items-start justify-between gap-3 px-5 pt-4">
        <h2 className="flex items-center gap-2 font-semibold"><Sparkles aria-hidden className="size-4 text-accent-strong" />Nyt i Media Manager</h2>
        <button type="button" onClick={close} aria-label="Luk nyheder" className="inline-flex size-10 shrink-0 items-center justify-center rounded-lg text-text-3 hover:bg-surface-2 hover:text-text"><X className="size-4" /></button>
      </div>
      <ul className="grid gap-3 px-5 pb-5 pt-3 sm:grid-cols-2 xl:grid-cols-4">
        {news.map((item) => (
          <li key={item.title}>
            <Link to={item.to} className="block h-full rounded-xl border border-line bg-surface-2/50 p-3 transition-colors hover:bg-surface-2">
              <span className="block text-sm font-semibold">{item.title}</span>
              <span className="mt-0.5 block text-xs text-text-2">{item.text}</span>
            </Link>
          </li>
        ))}
      </ul>
    </Card>
  )
}
