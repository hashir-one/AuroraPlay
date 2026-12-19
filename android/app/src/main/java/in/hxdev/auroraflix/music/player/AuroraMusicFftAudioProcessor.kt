package `in`.hxdev.auroraflix.music.player

import androidx.media3.common.C
import androidx.media3.common.audio.AudioProcessor
import androidx.media3.common.audio.BaseAudioProcessor
import androidx.media3.common.util.UnstableApi
import java.nio.ByteBuffer
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.cos
import kotlin.math.floor
import kotlin.math.hypot
import kotlin.math.log10
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sin
import kotlin.math.sqrt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/**
 * Lossless ExoPlayer tap capturing live played audio into a 2048-point Hann-windowed FFT
 * and publishing Web-matched 36-bar spectrum magnitudes — requires zero RECORD_AUDIO permission.
 */
@UnstableApi
class AuroraMusicFftAudioProcessor : BaseAudioProcessor() {

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val _bars36 = MutableStateFlow(FloatArray(BAR_COUNT) { FLOOR_LEVEL })
    val bars36: StateFlow<FloatArray> = _bars36.asStateFlow()

    @Volatile
    private var captureEnabled = false

    @Volatile
    private var isProcessingFft = false

    private val ring = FloatArray(FFT_SIZE)
    private var ringPos = 0
    private var ringFilled = false
    private val fftSnap = FloatArray(FFT_SIZE)
    private val smoothed = FloatArray(BAR_COUNT) { FLOOR_LEVEL }
    private var sampleRateHz = 48000
    private var lastEmitMs = 0L

    fun setCaptureEnabled(enabled: Boolean) {
        if (captureEnabled == enabled) return
        captureEnabled = enabled
        if (!enabled) {
            smoothed.fill(FLOOR_LEVEL)
            _bars36.value = FloatArray(BAR_COUNT) { FLOOR_LEVEL }
        }
    }

    override fun onConfigure(inputAudioFormat: AudioProcessor.AudioFormat): AudioProcessor.AudioFormat {
        if (inputAudioFormat.encoding != C.ENCODING_PCM_16BIT &&
            inputAudioFormat.encoding != C.ENCODING_PCM_FLOAT
        ) {
            throw AudioProcessor.UnhandledAudioFormatException(inputAudioFormat)
        }
        sampleRateHz = inputAudioFormat.sampleRate.coerceAtLeast(8000)
        return inputAudioFormat
    }

    override fun onFlush() {
        ring.fill(0f)
        ringPos = 0
        ringFilled = false
        smoothed.fill(FLOOR_LEVEL)
        _bars36.value = FloatArray(BAR_COUNT) { FLOOR_LEVEL }
    }

    override fun onReset() {
        onFlush()
    }

    override fun queueInput(inputBuffer: ByteBuffer) {
        val remaining = inputBuffer.remaining()
        if (remaining == 0) return

        val out = replaceOutputBuffer(remaining)
        if (!captureEnabled) {
            out.put(inputBuffer)
            out.flip()
            return
        }

        val dup = inputBuffer.asReadOnlyBuffer().order(inputBuffer.order())
        out.put(inputBuffer)
        out.flip()

        val ch = inputAudioFormat.channelCount.coerceAtLeast(1)
        val invCh = 1f / ch.toFloat()

        if (inputAudioFormat.encoding == C.ENCODING_PCM_16BIT) {
            val frames = remaining / (2 * ch)
            for (f in 0 until frames) {
                var sum = 0f
                for (c in 0 until ch) {
                    sum += dup.short / 32768f
                }
                ring[ringPos] = sum * invCh
                ringPos = (ringPos + 1) % FFT_SIZE
                if (ringPos == 0) ringFilled = true
            }
        } else {
            val frames = remaining / (4 * ch)
            for (f in 0 until frames) {
                var sum = 0f
                for (c in 0 until ch) {
                    sum += dup.float
                }
                ring[ringPos] = sum * invCh
                ringPos = (ringPos + 1) % FFT_SIZE
                if (ringPos == 0) ringFilled = true
            }
        }

        val now = System.currentTimeMillis()
        if (!isProcessingFft && (now - lastEmitMs) >= 28L) {
            lastEmitMs = now
            val avail = if (ringFilled) FFT_SIZE else ringPos
            if (avail >= 64) {
                isProcessingFft = true
                if (ringFilled) {
                    val first = FFT_SIZE - ringPos
                    System.arraycopy(ring, ringPos, fftSnap, 0, first)
                    if (ringPos > 0) {
                        System.arraycopy(ring, 0, fftSnap, first, ringPos)
                    }
                } else {
                    fftSnap.fill(0f)
                    System.arraycopy(ring, 0, fftSnap, FFT_SIZE - avail, avail)
                }
                val sr = sampleRateHz
                scope.launch {
                    try {
                        computeBars36Into(fftSnap, FFT_SIZE, sr, smoothed)
                        _bars36.value = smoothed.copyOf()
                    } finally {
                        isProcessingFft = false
                    }
                }
            }
        }
    }

    companion object {
        const val FFT_SIZE = 2048
        const val BAR_COUNT = 36
        const val FLOOR_LEVEL = 0.08f

        private val HANN = DoubleArray(FFT_SIZE) { i ->
            0.5 * (1.0 - cos(2.0 * PI * i / (FFT_SIZE - 1).toDouble()))
        }

        /** Pure Kotlin FFT spectrum calculator matching Aurora Desktop & Web AnalyserNode excursion. */
        fun computeBars36Into(
            samples: FloatArray,
            count: Int,
            sampleRateHz: Int,
            smoothedDst: FloatArray,
        ) {
            if (count < 64 || sampleRateHz < 8000 || smoothedDst.size != BAR_COUNT) {
                decayToFloor(smoothedDst)
                return
            }

            val copyCount = min(count, FFT_SIZE)
            val offset = FFT_SIZE - copyCount
            var mean = 0.0
            for (i in 0 until copyCount) {
                mean += samples[count - copyCount + i].toDouble()
            }
            mean /= copyCount.toDouble()

            val re = DoubleArray(FFT_SIZE)
            val im = DoubleArray(FFT_SIZE)
            var peakIn = 0.0
            for (i in 0 until copyCount) {
                val idx = offset + i
                val s = samples[count - copyCount + i].toDouble() - mean
                val absS = abs(s)
                if (absS > peakIn) peakIn = absS
                re[idx] = s * HANN[idx]
            }

            if (peakIn < 1e-5) {
                decayToFloor(smoothedDst)
                return
            }

            radix2Fft(re, im)

            val halfBins = FFT_SIZE / 2
            val normScale = 1.0 / (FFT_SIZE * 0.25)
            val mag = DoubleArray(halfBins)
            for (k in 1 until halfBins) {
                mag[k] = hypot(re[k], im[k]) * normScale
            }

            val binHz = sampleRateHz.toDouble() / FFT_SIZE.toDouble()
            val nyquistSafe = min(19500.0, sampleRateHz * 0.46)
            val hiFreq = min(15500.0, nyquistSafe)
            val lowFreq = 42.0
            val raw36 = DoubleArray(BAR_COUNT)

            for (i in 0 until BAR_COUNT) {
                val t0 = i.toDouble() / BAR_COUNT.toDouble()
                val t1 = (i + 1).toDouble() / BAR_COUNT.toDouble()
                val lo = lowFreq + (hiFreq - lowFreq) * (t0 * t0)
                val hi = max(lo + binHz, lowFreq + (hiFreq - lowFreq) * (t1 * t1))
                val tilt = 1.0 + 0.72 * t0
                raw36[i] = bandLevel(mag, binHz, lo, hi, tilt)
            }

            val shaped = raw36.copyOf()
            for (i in 1 until BAR_COUNT - 1) {
                shaped[i] = 0.20 * raw36[i - 1] + 0.60 * raw36[i] + 0.20 * raw36[i + 1]
            }

            for (i in 0 until BAR_COUNT) {
                val prev = smoothedDst[i].toDouble()
                val cur = shaped[i]
                val blended = if (cur >= prev) 0.45 * prev + 0.55 * cur else 0.82 * prev + 0.18 * cur
                smoothedDst[i] = blended.coerceIn(FLOOR_LEVEL.toDouble(), 1.0).toFloat()
            }
        }

        fun decayToFloor(dst: FloatArray, factor: Float = 0.80f) {
            for (i in dst.indices) {
                dst[i] = max(FLOOR_LEVEL, FLOOR_LEVEL + (dst[i] - FLOOR_LEVEL) * factor)
            }
        }

        private fun bandLevel(mag: DoubleArray, binHz: Double, loHz: Double, hiHz: Double, tilt: Double): Double {
            val maxBin = mag.size - 1
            if (maxBin < 2 || binHz <= 0.0) return FLOOR_LEVEL.toDouble()
            val bStart = max(1, floor(loHz / binHz).toInt())
            val bEnd = min(maxBin, max(bStart, ceil(hiHz / binHz).toInt()))
            var sumSq = 0.0
            var peak = 0.0
            var count = 0
            for (b in bStart..bEnd) {
                val m = mag[b]
                sumSq += m * m
                if (m > peak) peak = m
                count++
            }
            val rms = if (count > 0) sqrt(sumSq / count.toDouble()) else 0.0
            val combined = (0.65 * peak + 0.35 * rms) * tilt
            if (combined < 1e-5) return FLOOR_LEVEL.toDouble()
            val db = 20.0 * log10(combined)
            val norm = (db - (-82.0)) / ((-14.0) - (-82.0))
            return norm.coerceIn(FLOOR_LEVEL.toDouble(), 1.0)
        }

        private fun radix2Fft(re: DoubleArray, im: DoubleArray) {
            val n = re.size
            var j = 0
            for (i in 1 until n) {
                var bit = n shr 1
                while ((j and bit) != 0) {
                    j = j xor bit
                    bit = bit shr 1
                }
                j = j xor bit
                if (i < j) {
                    val tr = re[i]; re[i] = re[j]; re[j] = tr
                    val ti = im[i]; im[i] = im[j]; im[j] = ti
                }
            }
            var len = 2
            while (len <= n) {
                val ang = -2.0 * PI / len.toDouble()
                val wlenRe = cos(ang)
                val wlenIm = sin(ang)
                val half = len shr 1
                var i = 0
                while (i < n) {
                    var wRe = 1.0
                    var wIm = 0.0
                    for (k in 0 until half) {
                        val uRe = re[i + k]
                        val uIm = im[i + k]
                        val r2 = re[i + k + half]
                        val i2 = im[i + k + half]
                        val vRe = r2 * wRe - i2 * wIm
                        val vIm = r2 * wIm + i2 * wRe
                        re[i + k] = uRe + vRe
                        im[i + k] = uIm + vIm
                        re[i + k + half] = uRe - vRe
                        im[i + k + half] = uIm - vIm
                        val nextWRe = wRe * wlenRe - wIm * wlenIm
                        wIm = wRe * wlenIm + wIm * wlenRe
                        wRe = nextWRe
                    }
                    i += len
                }
                len = len shl 1
            }
        }
    }
}
