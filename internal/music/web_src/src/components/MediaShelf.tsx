import { useRef } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'

export function MediaShelf({
  title,
  icon,
  actionLabel,
  onAction,
  children,
}: {
  title: string
  icon?: React.ReactNode
  actionLabel?: string
  onAction?: () => void
  children: React.ReactNode
}) {
  const scrollRef = useRef<HTMLDivElement | null>(null)

  const scrollByDir = (dir: -1 | 1) => {
    const el = scrollRef.current
    if (!el) return
    const step = Math.max(240, Math.round(el.clientWidth * 0.72))
    el.scrollBy({ left: dir * step, behavior: 'smooth' })
  }

  return (
    <section style={{ minWidth: 0 }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
          {icon}
          <h2 className="clamp-1" style={{ margin: 0, fontSize: 18, fontWeight: 700 }}>
            {title}
          </h2>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
          {actionLabel && onAction && (
            <button className="btn-glass" style={{ padding: '5px 11px', fontSize: 11.5 }} onClick={onAction}>
              {actionLabel}
            </button>
          )}
          <button
            className="btn-glass desktop-only"
            style={{ width: 28, height: 28, padding: 0 }}
            onClick={() => scrollByDir(-1)}
            aria-label={`Scroll ${title} left`}
          >
            <ChevronLeft size={15} />
          </button>
          <button
            className="btn-glass desktop-only"
            style={{ width: 28, height: 28, padding: 0 }}
            onClick={() => scrollByDir(1)}
            aria-label={`Scroll ${title} right`}
          >
            <ChevronRight size={15} />
          </button>
        </div>
      </div>

      <div ref={scrollRef} className="media-shelf">
        {children}
      </div>
    </section>
  )
}
