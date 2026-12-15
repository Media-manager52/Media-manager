import { AlertTriangle } from "lucide-react"
import { Component, Fragment, type ReactNode } from "react"
import { Link } from "react-router"

import { Button, Card } from "@/components/ui"
import { pageErrorLine } from "@/lib/redaction"

type Props = { children?: ReactNode; resetKey?: string }
type State = { failed: boolean; attempt: number }

export function PageErrorCard({ onRetry, homeTo = "/" }: { onRetry: () => void; homeTo?: string }) {
  return (
    <Card className="mx-auto max-w-xl">
      <div role="alert" className="flex flex-col items-start gap-3 p-6">
        <AlertTriangle aria-hidden className="size-6 text-warn" />
        <h1 className="text-lg font-semibold">Noget gik galt på denne side</h1>
        <p className="text-sm text-text-2">Siden kunne ikke vises. Resten af menuen virker stadig.</p>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="primary" onClick={onRetry}>Prøv igen</Button>
          <Link to={homeTo} className="inline-flex min-h-10 min-w-10 items-center justify-center rounded-lg px-3.5 text-sm font-medium text-text-2 hover:bg-surface-2 hover:text-text">
            Tilbage til forsiden
          </Link>
        </div>
      </div>
    </Card>
  )
}

/** Keeps a page render error inside the page area so the menu stays usable. */
export class PageBoundary extends Component<Props, State> {
  state: State = { failed: false, attempt: 0 }

  static getDerivedStateFromError(): Partial<State> {
    return { failed: true }
  }

  componentDidCatch(error: unknown): void {
    console.error(pageErrorLine(error))
  }

  componentDidUpdate(previous: Props): void {
    if (this.state.failed && previous.resetKey !== this.props.resetKey) this.setState({ failed: false })
  }

  retry = (): void => {
    this.setState((state) => ({ failed: false, attempt: state.attempt + 1 }))
  }

  render() {
    if (this.state.failed) return <PageErrorCard onRetry={this.retry} />
    return <Fragment key={this.state.attempt}>{this.props.children}</Fragment>
  }
}
