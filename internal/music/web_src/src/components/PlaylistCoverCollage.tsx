import { Disc3 } from 'lucide-react'

export function PlaylistCoverCollage({
  images,
  size = 160,
  radius = 12,
}: {
  images?: string[]
  size?: number | string
  radius?: number
}) {
  const valid = (images || []).filter(Boolean)
  const isFluid = size === '100%'
  const style: React.CSSProperties = {
    width: size,
    height: isFluid ? 'auto' : size,
    aspectRatio: '1 / 1',
    borderRadius: radius,
    overflow: 'hidden',
    flexShrink: 0,
    background: 'linear-gradient(135deg, rgba(212,175,55,0.22), rgba(56,189,248,0.16))',
    border: '1px solid var(--border-soft)',
  }

  if (valid.length >= 4) {
    return (
      <div style={{ ...style, display: 'grid', gridTemplateColumns: '1fr 1fr', gridTemplateRows: '1fr 1fr' }}>
        {valid.slice(0, 4).map((src, i) => (
          <img key={i} src={src} alt="" style={{ width: '100%', height: '100%', objectFit: 'cover' }} loading="lazy" />
        ))}
      </div>
    )
  }

  if (valid.length >= 1) {
    return (
      <div style={style}>
        <img src={valid[0]} alt="" style={{ width: '100%', height: '100%', objectFit: 'cover' }} loading="lazy" />
      </div>
    )
  }

  return (
    <div style={{ ...style, display: 'flex', alignItems: 'center', justifyContent: 'center', color: 'var(--gold-bright)' }}>
      <Disc3 size={34} />
    </div>
  )
}
