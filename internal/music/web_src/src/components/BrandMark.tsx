export function BrandMark({ size = 32 }: { size?: number }) {
  const radius = Math.max(7, Math.round(size * 0.24))
  return (
    <img
      src="./icons/icon-128.png"
      srcSet="./icons/icon-128.png 1x, ./icons/icon-256.png 2x"
      width={size}
      height={size}
      alt=""
      aria-hidden="true"
      draggable={false}
      style={{
        display: 'block',
        width: size,
        height: size,
        borderRadius: radius,
        objectFit: 'cover',
        flexShrink: 0,
        boxShadow: '0 6px 18px rgba(0, 0, 0, 0.34), 0 0 0 1px rgba(212, 175, 55, 0.34)',
      }}
    />
  )
}
