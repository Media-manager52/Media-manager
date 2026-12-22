import { useQuery } from "@tanstack/react-query"

import { loadStremioAddon } from "@/api/client"

/** Whether this installation has the children's profile; assumed until known. */
export function useKidsProfile(): boolean {
  const addon = useQuery({ queryKey: ["stremio-addon"], queryFn: ({ signal }) => loadStremioAddon(signal) })
  return !addon.data || Boolean(addon.data.kids_manifest_url)
}
