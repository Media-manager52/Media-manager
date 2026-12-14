import { useQuery } from "@tanstack/react-query"

import { loadModules } from "@/api/client"

/** Whether the optional Plex library module is shown (default on). */
export function usePlexModule(): boolean {
  const modules = useQuery({ queryKey: ["modules"], queryFn: ({ signal }) => loadModules(signal), staleTime: 60_000 })
  return modules.data?.plex_library ?? true
}
