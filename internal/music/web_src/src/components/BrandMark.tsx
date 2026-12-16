import { useId } from 'react'

export function BrandMark({ size = 32 }: { size?: number }) {
  const uid = useId().replace(/:/g, '')
  const idT = `amT-${uid}`
  const idM = `amM-${uid}`
  const idL = `amL-${uid}`

  return (
    <svg width={size} height={size} viewBox="0 0 108 108" fill="none" aria-hidden="true" style={{ display: 'block', flexShrink: 0 }}>
      <defs>
        <linearGradient id={idT} x1="18" y1="22" x2="88" y2="56" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#38BDF8" />
          <stop offset="52%" stopColor="#34D399" />
          <stop offset="100%" stopColor="#F6DF8A" />
        </linearGradient>
        <linearGradient id={idM} x1="30" y1="30" x2="86" y2="62" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#FFF7D6" />
          <stop offset="55%" stopColor="#E6C35A" />
          <stop offset="100%" stopColor="#D4AF37" />
        </linearGradient>
        <linearGradient id={idL} x1="24" y1="62" x2="84" y2="86" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#D4AF37" />
          <stop offset="100%" stopColor="#825D0D" />
        </linearGradient>
      </defs>
      <rect width="108" height="108" rx="26" fill="#050609" />
      <path d="M26 28C44 16 66 24 85 48C70 40 50 35 34 42Z" fill={`url(#${idT})`} />
      <path d="M34 31L84 54L34 77C39 63 39 45 34 31Z" fill={`url(#${idM})`} />
      <path d="M26 80C44 92 66 84 85 60C70 68 50 73 34 66Z" fill={`url(#${idL})`} />
      <path d="M39 42L67 54L39 66Z" fill="#0A0B10" />
    </svg>
  )
}
