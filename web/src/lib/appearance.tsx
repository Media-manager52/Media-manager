import { createContext, useContext } from "react"

export type Theme = "system" | "light" | "dark"
export type Design = "nordisk" | "biograf" | "redaktionelt"

export const designOptions: Array<{
  value: Design
  label: string
  description: string
  defaultTheme: Theme
  preview: { bg: string; surface: string; text: string; accent: string; soft: string }
}> = [
  {
    value: "nordisk",
    label: "Nordisk ro",
    description: "Lyst og roligt med blå og grønne accenter.",
    defaultTheme: "light",
    preview: { bg: "#f3f7fa", surface: "#ffffff", text: "#172e47", accent: "#205dcc", soft: "#e8f0ff" },
  },
  {
    value: "biograf",
    label: "Biografmørkt",
    description: "Mørkt biograf-look med varme rav- og violette accenter.",
    defaultTheme: "dark",
    preview: { bg: "#0e0b15", surface: "#1a1624", text: "#f6f3fb", accent: "#ffbd65", soft: "#3c2b22" },
  },
  {
    value: "redaktionelt",
    label: "Redaktionelt",
    description: "Papir og magasin med serif-overskrifter og varme jordfarver.",
    defaultTheme: "light",
    preview: { bg: "#f6f1e6", surface: "#fcf9f1", text: "#32281e", accent: "#a13c22", soft: "#f6dfcc" },
  },
]

export function radioNavigationIndex(key: string, index: number, count: number): number | null {
  switch (key) {
    case "ArrowRight":
    case "ArrowDown":
      return (index + 1) % count
    case "ArrowLeft":
    case "ArrowUp":
      return (index - 1 + count) % count
    case "Home":
      return 0
    case "End":
      return count - 1
    default:
      return null
  }
}

export function isDesign(value: string | null): value is Design {
  return value === "nordisk" || value === "biograf" || value === "redaktionelt"
}

export type AppearanceValue = {
  theme: Theme
  setTheme: (theme: Theme) => void
  design: Design
  setDesign: (design: Design) => void
}

export const AppearanceContext = createContext<AppearanceValue | null>(null)

export function useAppearance(): AppearanceValue {
  const value = useContext(AppearanceContext)
  if (!value) throw new Error("useAppearance skal bruges inde i AppShell")
  return value
}
