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
  { title: "Statistik og Stream-tjek", text: "Grafer over afspilning, mest sete titler, skærmtid for børnene og forklaring på afspilninger, der gik galt.", to: "/afspilning" },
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
    <Card className="p-5 sm:p-6">
      <div className="flex items-start justify-between gap-3">
        <h2 className="flex items-center gap-2.5 text-base font-semibold">
          <span aria-hidden className="flex size-8 shrink-0 items-center justify-center rounded-[10px] bg-accent-soft text-accent-strong"><Sparkles className="size-4" /></span>
          Nyt i Media Manager
        </h2>
        <button type="button" onClick={close} aria-label="Luk nyheder" className="inline-flex size-10 shrink-0 items-center justify-center rounded-lg text-text-3 hover:bg-surface-2 hover:text-text"><X aria-hidden className="size-4" /></button>
      </div>
      <ul className="mt-4 grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {news.map((item) => (
          <li key={item.title}>
            <Link to={item.to} className="block h-full rounded-xl border border-line bg-surface-2/50 p-4 transition-colors hover:border-text-3/40 hover:bg-surface-2">
              <span className="block text-sm font-semibold">{item.title}</span>
              <span className="mt-1 block text-xs leading-relaxed text-text-2">{item.text}</span>
            </Link>
          </li>
        ))}
      </ul>
    </Card>
  )
}
