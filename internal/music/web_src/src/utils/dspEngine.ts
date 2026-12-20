import type { EQPreset } from '../types'

export const EQ_FREQUENCIES = [31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000]
export const EQ_LABELS = ['31', '62', '125', '250', '500', '1K', '2K', '4K', '8K', '16K']

export const EQ_PRESETS: EQPreset[] = [
  { id: 'flat', label: 'Flat Studio', gains: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0] },
  { id: 'aurora-bass', label: 'Aurora Deep Bass', gains: [6, 5, 3, 1, 0, -1, 1, 2, 3, 2] },
  { id: 'vocal', label: 'Vocal & Lyrics', gains: [-2, -1, 0, 2, 4, 4, 3, 1, 0, -1] },
  { id: 'night', label: 'Late Night Warm', gains: [3, 2, 1, 0, 0, -1, -2, -3, -3, -4] },
  { id: 'electronic', label: 'Electronic Prism', gains: [4, 3, 1, 0, -2, 1, 2, 4, 5, 4] },
  { id: 'acoustic', label: 'Acoustic Air', gains: [2, 1, 1, 0, 1, 2, 3, 3, 2, 2] },
]

// Connects an HTMLAudioElement once to a Web Audio 10-band BiquadFilter EQ + AnalyserNode.
export class WebAudioDSP {
  private ctx: AudioContext | null = null
  private source: MediaElementAudioSourceNode | null = null
  private filters: BiquadFilterNode[] = []
  private analyser: AnalyserNode | null = null
  private gainNode: GainNode | null = null
  private connectedEl: HTMLAudioElement | null = null
  private freqBuf: Uint8Array<ArrayBuffer> | null = null
  private shouldStayRunning: (() => boolean) | null = null
  private onStateSuspendedWhilePlaying: (() => void) | null = null
  private recoveryTimer: number | null = null

  setCallbacks(opts: {
    shouldStayRunning?: () => boolean
    onStateSuspendedWhilePlaying?: () => void
  }) {
    this.shouldStayRunning = opts.shouldStayRunning || null
    this.onStateSuspendedWhilePlaying = opts.onStateSuspendedWhilePlaying || null
  }

  attach(audioEl: HTMLAudioElement): boolean {
    if (this.connectedEl === audioEl && this.ctx) {
      void this.resume()
      return true
    }
    const AudioCtx =
      window.AudioContext ||
      (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext
    if (!AudioCtx) return false

    try {
      let ctx: AudioContext
      try {
        ctx = new AudioCtx({ latencyHint: 'playback' })
      } catch {
        ctx = new AudioCtx()
      }

      ctx.addEventListener('statechange', () => {
        const st = ctx.state as string
        if ((st === 'suspended' || st === 'interrupted') && this.shouldStayRunning?.()) {
          void ctx.resume().catch(() => {})
          if (this.recoveryTimer !== null) {
            window.clearTimeout(this.recoveryTimer)
          }
          this.recoveryTimer = window.setTimeout(() => {
            this.recoveryTimer = null
            const cur = ctx.state as string
            if ((cur === 'suspended' || cur === 'interrupted') && this.shouldStayRunning?.()) {
              this.onStateSuspendedWhilePlaying?.()
            }
          }, 320)
        }
      })

      const src = ctx.createMediaElementSource(audioEl)
      const filters = EQ_FREQUENCIES.map((freq, idx) => {
        const f = ctx.createBiquadFilter()
        f.type = idx === 0 ? 'lowshelf' : idx === EQ_FREQUENCIES.length - 1 ? 'highshelf' : 'peaking'
        f.frequency.value = freq
        f.Q.value = 1.2
        f.gain.value = 0
        return f
      })

      const analyser = ctx.createAnalyser()
      analyser.fftSize = 256
      analyser.smoothingTimeConstant = 0.82

      const gain = ctx.createGain()
      gain.gain.value = 1

      let node: AudioNode = src
      for (const f of filters) {
        node.connect(f)
        node = f
      }
      node.connect(analyser)
      analyser.connect(gain)
      gain.connect(ctx.destination)

      this.ctx = ctx
      this.source = src
      this.filters = filters
      this.analyser = analyser
      this.gainNode = gain
      this.connectedEl = audioEl
      const buf = new ArrayBuffer(analyser.frequencyBinCount)
      this.freqBuf = new Uint8Array(buf)
      return true
    } catch {
      return false
    }
  }

  applyBands(gains: number[], enabled: boolean) {
    if (!this.filters.length) return
    this.filters.forEach((f, idx) => {
      const val = enabled ? Math.max(-12, Math.min(12, gains[idx] ?? 0)) : 0
      if (this.ctx) {
        try {
          f.gain.setTargetAtTime(val, this.ctx.currentTime, 0.03)
        } catch {
          f.gain.value = val
        }
      } else {
        f.gain.value = val
      }
    })
  }

  sampleSpectrum(): Uint8Array<ArrayBuffer> | null {
    if (!this.analyser || !this.freqBuf) return null
    this.analyser.getByteFrequencyData(this.freqBuf)
    return this.freqBuf
  }

  getState(): string {
    return this.ctx ? (this.ctx.state as string) : 'uninitialized'
  }

  resume(): Promise<string | null> {
    if (!this.ctx) return Promise.resolve(null)
    const st = this.ctx.state as string
    if (st === 'suspended' || st === 'interrupted') {
      return this.ctx
        .resume()
        .then(() => (this.ctx?.state as string) || null)
        .catch(() => (this.ctx?.state as string) || null)
    }
    return Promise.resolve(st)
  }

  isAttached(): boolean {
    return this.connectedEl !== null && this.source !== null && this.gainNode !== null
  }

  rampFadeIn(durationSec = 0.14): void {
    if (!this.ctx || !this.gainNode) return
    const now = this.ctx.currentTime
    try {
      this.gainNode.gain.cancelScheduledValues(now)
      this.gainNode.gain.setValueAtTime(0.22, now)
      this.gainNode.gain.linearRampToValueAtTime(1.0, now + Math.max(0.04, durationSec))
    } catch {
      // Ignore GainNode automation errors on suspended contexts.
    }
  }
}
