package `in`.hxdev.auroraflix.music.player

import androidx.media3.common.C
import androidx.media3.common.audio.AudioProcessor
import androidx.media3.common.audio.BaseAudioProcessor
import androidx.media3.common.util.UnstableApi
import java.nio.ByteBuffer
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.pow
import kotlin.math.sin
import kotlin.math.sqrt
import kotlin.math.tanh

/**
 * In-pipeline 10-band ISO parametric/shelving EQ + Aurora Deep Bass shelf & soft limiter
 * executing directly inside ExoPlayer's DefaultAudioSink (no device AudioFX limits).
 */
@UnstableApi
class AuroraMusicDspAudioProcessor : BaseAudioProcessor() {

    private data class DspConfig(
        val enabled: Boolean,
        val deepBass: Boolean,
        val bandsDb: FloatArray,
    )

    private class BiquadCoeffs {
        var b0 = 1f
        var b1 = 0f
        var b2 = 0f
        var a1 = 0f
        var a2 = 0f

        fun setIdentity() {
            b0 = 1f; b1 = 0f; b2 = 0f; a1 = 0f; a2 = 0f
        }
    }

    @Volatile
    private var targetConfig = DspConfig(false, false, FloatArray(10))

    @Volatile
    private var dirty = true

    private var activeEnabled = false
    private var activeDeepBass = false
    private var preampGain = 1f
    private var sampleRateHz = 44100
    private val filters = Array(11) { BiquadCoeffs() }
    private var stateZ1 = FloatArray(11 * 8)
    private var stateZ2 = FloatArray(11 * 8)

    fun updateSettings(enabled: Boolean, gainsDb: List<Float>, deepBassMode: Boolean) {
        val copy = FloatArray(10) { i ->
            gainsDb.getOrNull(i)?.coerceIn(-12f, 12f) ?: 0f
        }
        targetConfig = DspConfig(enabled, enabled && deepBassMode, copy)
        dirty = true
    }

    override fun onConfigure(inputAudioFormat: AudioProcessor.AudioFormat): AudioProcessor.AudioFormat {
        if (inputAudioFormat.encoding != C.ENCODING_PCM_16BIT &&
            inputAudioFormat.encoding != C.ENCODING_PCM_FLOAT
        ) {
            throw AudioProcessor.UnhandledAudioFormatException(inputAudioFormat)
        }
        if (inputAudioFormat.channelCount <= 0 || inputAudioFormat.sampleRate <= 0) {
            throw AudioProcessor.UnhandledAudioFormatException(inputAudioFormat)
        }
        sampleRateHz = inputAudioFormat.sampleRate
        val ch = inputAudioFormat.channelCount.coerceAtLeast(1)
        if (stateZ1.size < 11 * ch) {
            stateZ1 = FloatArray(11 * ch)
            stateZ2 = FloatArray(11 * ch)
        }
        dirty = true
        return inputAudioFormat
    }

    override fun onFlush() {
        stateZ1.fill(0f)
        stateZ2.fill(0f)
    }

    override fun onReset() {
        stateZ1.fill(0f)
        stateZ2.fill(0f)
        dirty = true
    }

    override fun queueInput(inputBuffer: ByteBuffer) {
        val remaining = inputBuffer.remaining()
        if (remaining == 0) return

        if (dirty) {
            recomputeCoefficients()
        }

        val out = replaceOutputBuffer(remaining)
        if (!activeEnabled) {
            out.put(inputBuffer)
            out.flip()
            return
        }

        val ch = inputAudioFormat.channelCount
        if (inputAudioFormat.encoding == C.ENCODING_PCM_16BIT) {
            val frames = remaining / (2 * ch)
            for (f in 0 until frames) {
                for (c in 0 until ch) {
                    val sample = inputBuffer.short / 32768f
                    val processed = processChannelSample(c, sample)
                    val clamped = (processed * 32767f).coerceIn(-32768f, 32767f).toInt().toShort()
                    out.putShort(clamped)
                }
            }
            if (inputBuffer.hasRemaining()) {
                out.put(inputBuffer)
            }
        } else {
            val frames = remaining / (4 * ch)
            for (f in 0 until frames) {
                for (c in 0 until ch) {
                    val processed = processChannelSample(c, inputBuffer.float)
                    out.putFloat(processed.coerceIn(-1.0f, 1.0f))
                }
            }
            if (inputBuffer.hasRemaining()) {
                out.put(inputBuffer)
            }
        }
        out.flip()
    }

    /** Exposed cleanly for deterministic JVM unit testing of the 10-band + Deep Bass chain. */
    fun processMonoArrayForTest(samples: FloatArray, rateHz: Int) {
        sampleRateHz = rateHz
        stateZ1.fill(0f)
        stateZ2.fill(0f)
        recomputeCoefficients()
        if (!activeEnabled) return
        for (i in samples.indices) {
            samples[i] = processChannelSample(0, samples[i])
        }
    }

    private fun processChannelSample(channel: Int, input: Float): Float {
        var x = if (input.isFinite()) input * preampGain else 0f
        val safeCh = channel.coerceIn(0, 7)
        for (band in 0 until 11) {
            val c = filters[band]
            val idx = safeCh * 11 + band
            val z1 = stateZ1[idx]
            val z2 = stateZ2[idx]
            val y = c.b0 * x + z1
            stateZ1[idx] = c.b1 * x - c.a1 * y + z2
            stateZ2[idx] = c.b2 * x - c.a2 * y
            x = y
        }
        // Soft saturation limiter matching alimiter=limit=0.94 when boosts/Deep Bass push peaks > 0.90
        return if (x > 0.90f) {
            0.90f + 0.06f * tanh((x - 0.90f) / 0.12f)
        } else if (x < -0.90f) {
            -0.90f - 0.06f * tanh((-x - 0.90f) / 0.12f)
        } else {
            x
        }
    }

    private fun recomputeCoefficients() {
        dirty = false
        val cfg = targetConfig
        activeEnabled = cfg.enabled
        activeDeepBass = cfg.deepBass

        val fs = sampleRateHz.coerceAtLeast(8000).toDouble()
        val anyNonZero = cfg.bandsDb.any { kotlin.math.abs(it) >= 0.1f } || cfg.deepBass
        if (!cfg.enabled || !anyNonZero) {
            preampGain = 1f
            for (f in filters) f.setIdentity()
            return
        }

        // -2.0 dB headroom when Aurora Deep Bass sub-bass shelf + peak boost are engaged
        preampGain = if (cfg.deepBass) 0.7943f else 0.95f

        val maxFreq = fs * 0.44
        for (i in 0 until 10) {
            val f0 = kCenterFreqsHz[i].coerceAtMost(maxFreq)
            val gain = cfg.bandsDb[i].toDouble()
            if (kotlin.math.abs(gain) < 0.05) {
                filters[i].setIdentity()
            } else {
                when (i) {
                    0 -> computeLowShelf(filters[i], fs, f0, 0.9, gain)
                    9 -> computeHighShelf(filters[i], fs, f0, 0.9, gain)
                    else -> computePeaking(filters[i], fs, f0, 1.2, gain)
                }
            }
        }
        if (cfg.deepBass) {
            computeLowShelf(filters[10], fs, 50.0.coerceAtMost(maxFreq), 0.7, 2.5)
        } else {
            filters[10].setIdentity()
        }
    }

    companion object {
        private val kCenterFreqsHz = doubleArrayOf(
            31.0, 62.0, 125.0, 250.0, 500.0, 1000.0, 2000.0, 4000.0, 8000.0, 16000.0,
        )

        private fun computePeaking(out: BiquadCoeffs, fs: Double, f0: Double, q: Double, gainDb: Double) {
            val a = 10.0.pow(gainDb / 40.0)
            val w0 = 2.0 * PI * f0 / fs
            val cosW = cos(w0)
            val alpha = sin(w0) / (2.0 * q)
            val b0 = 1.0 + alpha * a
            val b1 = -2.0 * cosW
            val b2 = 1.0 - alpha * a
            val a0 = 1.0 + alpha / a
            val a1 = -2.0 * cosW
            val a2 = 1.0 - alpha / a
            val invA0 = 1.0 / a0
            out.b0 = (b0 * invA0).toFloat()
            out.b1 = (b1 * invA0).toFloat()
            out.b2 = (b2 * invA0).toFloat()
            out.a1 = (a1 * invA0).toFloat()
            out.a2 = (a2 * invA0).toFloat()
        }

        private fun computeLowShelf(out: BiquadCoeffs, fs: Double, f0: Double, slopeQ: Double, gainDb: Double) {
            val a = 10.0.pow(gainDb / 40.0)
            val w0 = 2.0 * PI * f0 / fs
            val cosW = cos(w0)
            val sinW = sin(w0)
            val alpha = sinW / (2.0 * slopeQ)
            val twoSqrtAAlpha = 2.0 * sqrt(a) * alpha
            val b0 = a * ((a + 1.0) - (a - 1.0) * cosW + twoSqrtAAlpha)
            val b1 = 2.0 * a * ((a - 1.0) - (a + 1.0) * cosW)
            val b2 = a * ((a + 1.0) - (a - 1.0) * cosW - twoSqrtAAlpha)
            val a0 = (a + 1.0) + (a - 1.0) * cosW + twoSqrtAAlpha
            val a1 = -2.0 * ((a - 1.0) + (a + 1.0) * cosW)
            val a2 = (a + 1.0) + (a - 1.0) * cosW - twoSqrtAAlpha
            val invA0 = 1.0 / a0
            out.b0 = (b0 * invA0).toFloat()
            out.b1 = (b1 * invA0).toFloat()
            out.b2 = (b2 * invA0).toFloat()
            out.a1 = (a1 * invA0).toFloat()
            out.a2 = (a2 * invA0).toFloat()
        }

        private fun computeHighShelf(out: BiquadCoeffs, fs: Double, f0: Double, slopeQ: Double, gainDb: Double) {
            val a = 10.0.pow(gainDb / 40.0)
            val w0 = 2.0 * PI * f0 / fs
            val cosW = cos(w0)
            val sinW = sin(w0)
            val alpha = sinW / (2.0 * slopeQ)
            val twoSqrtAAlpha = 2.0 * sqrt(a) * alpha
            val b0 = a * ((a + 1.0) + (a - 1.0) * cosW + twoSqrtAAlpha)
            val b1 = -2.0 * a * ((a - 1.0) + (a + 1.0) * cosW)
            val b2 = a * ((a + 1.0) + (a - 1.0) * cosW - twoSqrtAAlpha)
            val a0 = (a + 1.0) - (a - 1.0) * cosW + twoSqrtAAlpha
            val a1 = 2.0 * ((a - 1.0) - (a + 1.0) * cosW)
            val a2 = (a + 1.0) - (a - 1.0) * cosW - twoSqrtAAlpha
            val invA0 = 1.0 / a0
            out.b0 = (b0 * invA0).toFloat()
            out.b1 = (b1 * invA0).toFloat()
            out.b2 = (b2 * invA0).toFloat()
            out.a1 = (a1 * invA0).toFloat()
            out.a2 = (a2 * invA0).toFloat()
        }
    }
}
