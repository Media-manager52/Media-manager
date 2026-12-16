import { createContext, useCallback, useContext, useState, type ReactNode } from "react"

type Toast = { id: number; tone: "good" | "bad"; message: string }
const ToastContext = createContext<(tone: Toast["tone"], message: string) => void>(() => {})

const toastAnimation = "@keyframes mm-toast-in{from{opacity:0;transform:translateY(8px)}to{opacity:1;transform:none}}"

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([])
  const push = useCallback((tone: Toast["tone"], message: string) => {
    const id = Date.now() + Math.random()
    setToasts((current) => [...current.slice(-2), { id, tone, message }])
    window.setTimeout(() => setToasts((current) => current.filter((toast) => toast.id !== id)), tone === "bad" ? 9000 : 5000)
  }, [])
  return (
    <ToastContext.Provider value={push}>
      <style>{toastAnimation}</style>
      {children}
      <div aria-live="polite" className="pointer-events-none fixed inset-x-0 bottom-20 z-50 flex flex-col items-center gap-2 px-4 lg:bottom-6">
        {toasts.map((toast) => (
          <div
            key={toast.id}
            role="status"
            className="pointer-events-auto flex max-w-md items-start gap-2 rounded-[11px] bg-text px-3.5 py-2.5 text-[12.5px] font-medium text-surface shadow-lift animate-[mm-toast-in_0.22s_ease_both]"
          >
            <span aria-hidden className={cxDot(toast.tone)} />
            <span className="break-words">{toast.message}</span>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  )
}

function cxDot(tone: Toast["tone"]): string {
  return `mt-1 inline-block size-[7px] shrink-0 rounded-full ${tone === "good" ? "bg-[#3ddc9a]" : "bg-[#ff7d7d]"}`
}

export function useToast() {
  return useContext(ToastContext)
}
