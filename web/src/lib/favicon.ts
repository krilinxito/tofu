// Tab badge: "(n) Tofu" and an amber dot on the favicon while agents need you.

let base: HTMLImageElement | null = null
let last = -1

export function setAttention(count: number) {
  if (count === last) return
  last = count
  document.title = count ? `(${count}) Tofu` : 'Tofu'
  const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!link) return
  if (!count) {
    link.href = '/favicon.png'
    return
  }
  const draw = () => {
    const c = document.createElement('canvas')
    c.width = c.height = 64
    const g = c.getContext('2d')
    if (!g || !base) return
    g.drawImage(base, 0, 0, 64, 64)
    g.beginPath()
    g.arc(50, 14, 12, 0, Math.PI * 2)
    g.fillStyle = '#cf8d1c'
    g.fill()
    g.lineWidth = 4
    g.strokeStyle = '#fbf8f2'
    g.stroke()
    link.href = c.toDataURL('image/png')
  }
  if (base?.complete) return draw()
  base = new Image()
  base.onload = draw
  base.src = '/favicon.png'
}
