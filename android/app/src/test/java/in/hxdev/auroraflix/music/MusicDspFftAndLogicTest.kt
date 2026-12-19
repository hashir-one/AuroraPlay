package `in`.hxdev.auroraflix.music

import androidx.media3.common.util.UnstableApi
import `in`.hxdev.auroraflix.music.data.MusicEqPreset
import `in`.hxdev.auroraflix.music.model.HomeFeedDto
import `in`.hxdev.auroraflix.music.model.LrcParser
import `in`.hxdev.auroraflix.music.model.MusicEnvelope
import `in`.hxdev.auroraflix.music.model.QualityUrlDto
import `in`.hxdev.auroraflix.music.model.SongDto
import `in`.hxdev.auroraflix.music.player.AuroraMusicDspAudioProcessor
import `in`.hxdev.auroraflix.music.player.AuroraMusicFftAudioProcessor
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.sin
import kotlin.math.sqrt
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(UnstableApi::class)
class MusicDspFftAndLogicTest {

    @Test
    fun lrcParser_parsesSortedTimestampsAndFindsActiveLine() {
        val raw = """
            [ar:Aurora Artist]
            [00:15.50]Second line
            [00:05.00]First line
            [01:02.125]Third line
            [00:20.00]
        """.trimIndent()

        val lines = LrcParser.parse(raw)
        assertEquals(3, lines.size)
        assertEquals(5_000L, lines[0].timeMs)
        assertEquals("First line", lines[0].text)
        assertEquals(15_500L, lines[1].timeMs)
        assertEquals("Second line", lines[1].text)
        assertEquals(62_125L, lines[2].timeMs)
        assertEquals("Third line", lines[2].text)

        assertEquals(-1, LrcParser.findActiveIndex(lines, 4_999L))
        assertEquals(0, LrcParser.findActiveIndex(lines, 5_000L))
        assertEquals(0, LrcParser.findActiveIndex(lines, 15_499L))
        assertEquals(1, LrcParser.findActiveIndex(lines, 15_500L))
        assertEquals(2, LrcParser.findActiveIndex(lines, 90_000L))
    }

    @Test
    fun songCandidateUrls_respectsOfflineFirstAndProxyOrderAndUpgradesHttp() {
        val song = SongDto(
            id = "s123",
            name = "Test Song",
            proxyUrl = "/api/music/stream?id=s123&bitrate=320",
            downloadUrl = listOf(
                QualityUrlDto(quality = "96kbps", url = "http://aac.saavncdn.com/96.mp4"),
                QualityUrlDto(quality = "320kbps", url = "http://aac.saavncdn.com/320.mp4"),
                QualityUrlDto(quality = "160kbps", url = "http://aac.saavncdn.com/160.mp4"),
            ),
        )

        val directOrder = song.candidateStreamUrls(
            serverBaseUrl = "https://play.hxdev.in/",
            preferredBitrate = "320kbps",
            preferProxy = false,
            offlineLocalPath = "/data/user/0/app/files/s123.m4a",
        )
        assertEquals("file:///data/user/0/app/files/s123.m4a", directOrder[0])
        assertEquals("https://aac.saavncdn.com/320.mp4", directOrder[1])
        assertEquals("https://aac.saavncdn.com/160.mp4", directOrder[2])
        assertEquals("https://aac.saavncdn.com/96.mp4", directOrder[3])
        assertEquals("https://play.hxdev.in/api/music/stream?id=s123&bitrate=320", directOrder[4])

        val proxyFirst = song.candidateStreamUrls(
            serverBaseUrl = "https://play.hxdev.in",
            preferredBitrate = "160kbps",
            preferProxy = true,
        )
        assertEquals("https://play.hxdev.in/api/music/stream?id=s123&bitrate=320", proxyFirst[0])
        assertEquals("https://aac.saavncdn.com/160.mp4", proxyFirst[1])
    }

    @Test
    fun musicEnvelope_decodesGoNullOptionalSlicesSafely() {
        val json = Json {
            ignoreUnknownKeys = true
            coerceInputValues = true
            isLenient = true
        }
        val payload = """
            {
              "ok": true,
              "data": {
                "greeting": "Good Evening",
                "continue_listening": null,
                "jump_back_in": null,
                "daily_mixes": null,
                "trending": null,
                "charts": null,
                "needs_onboarding": true,
                "unknown_future_field": 42
              }
            }
        """.trimIndent()

        val env = json.decodeFromString<MusicEnvelope<HomeFeedDto>>(payload)
        assertTrue(env.ok)
        val feed = env.data!!
        assertEquals("Good Evening", feed.greeting)
        assertTrue(feed.trending.isEmpty())
        assertTrue(feed.dailyMixes.isEmpty())
        assertTrue(feed.needsOnboarding)
    }

    @Test
    fun dspProcessor_deepBassBoostsSubBassAndSoftLimiterPreventsClipping() {
        val sampleRate = 48_000
        val count = 4800 // 100 ms at 48 kHz

        // Generate 55 Hz sine at moderate level (0.25 amplitude)
        val flat = FloatArray(count) { i ->
            (0.25 * sin(2.0 * PI * 55.0 * i / sampleRate)).toFloat()
        }
        val boosted = flat.copyOf()

        val dspOff = AuroraMusicDspAudioProcessor()
        dspOff.updateSettings(enabled = false, gainsDb = MusicEqPreset.FLAT.gainsDb, deepBassMode = false)
        dspOff.processMonoArrayForTest(flat, sampleRate)

        val dspDeep = AuroraMusicDspAudioProcessor()
        dspDeep.updateSettings(
            enabled = true,
            gainsDb = MusicEqPreset.AURORA_DEEP_BASS.gainsDb,
            deepBassMode = true,
        )
        dspDeep.processMonoArrayForTest(boosted, sampleRate)

        // Compare steady-state RMS in second half of signal
        val half = count / 2
        var rmsFlat = 0.0
        var rmsDeep = 0.0
        for (i in half until count) {
            rmsFlat += flat[i] * flat[i]
            rmsDeep += boosted[i] * boosted[i]
        }
        rmsFlat = sqrt(rmsFlat / (count - half))
        rmsDeep = sqrt(rmsDeep / (count - half))

        assertTrue("Expected Deep Bass sub-55Hz boost rmsDeep=$rmsDeep > rmsFlat=$rmsFlat", rmsDeep > rmsFlat * 1.25)

        // Hot input at 1.0 amplitude must stay bounded without NaN or hard >1.0 overshoot
        val hot = FloatArray(count) { i -> sin(2.0 * PI * 55.0 * i / sampleRate).toFloat() }
        dspDeep.processMonoArrayForTest(hot, sampleRate)
        for (s in hot) {
            assertFalse(s.isNaN())
            assertTrue("Sample $s exceeded limiter ceiling", abs(s) <= 0.99f)
        }
    }

    @Test
    fun fftProcessor_resolvesLowVsHighTonePeaksAndDecaysOnSilence() {
        val sampleRate = 48_000
        val n = AuroraMusicFftAudioProcessor.FFT_SIZE

        // 120 Hz low tone should concentrate in low-index bars (0..5), far higher than upper bars (16..35)
        val lowTone = FloatArray(n) { i -> (0.5 * sin(2.0 * PI * 120.0 * i / sampleRate)).toFloat() }
        val barsLow = FloatArray(AuroraMusicFftAudioProcessor.BAR_COUNT) { AuroraMusicFftAudioProcessor.FLOOR_LEVEL }
        repeat(4) {
            AuroraMusicFftAudioProcessor.computeBars36Into(lowTone, n, sampleRate, barsLow)
        }
        val lowPeakLowRegion = (0..5).maxOf { barsLow[it] }
        val lowPeakHighRegion = (16 until AuroraMusicFftAudioProcessor.BAR_COUNT).maxOf { barsLow[it] }
        assertTrue("Expected 120Hz peak in lower bars ($lowPeakLowRegion > $lowPeakHighRegion)", lowPeakLowRegion > lowPeakHighRegion + 0.15f)

        // 4500 Hz mid-high tone should peak in upper half bars vs sub-bass bars
        val highTone = FloatArray(n) { i -> (0.5 * sin(2.0 * PI * 4500.0 * i / sampleRate)).toFloat() }
        val barsHigh = FloatArray(AuroraMusicFftAudioProcessor.BAR_COUNT) { AuroraMusicFftAudioProcessor.FLOOR_LEVEL }
        repeat(4) {
            AuroraMusicFftAudioProcessor.computeBars36Into(highTone, n, sampleRate, barsHigh)
        }
        val subBassPeak = (0..5).maxOf { barsHigh[it] }
        val highMidPeak = (16..32).maxOf { barsHigh[it] }
        assertTrue("Expected 4500Hz peak in upper bars ($highMidPeak > $subBassPeak)", highMidPeak > subBassPeak + 0.15f)

        // Silence should smoothly decay bars back toward FLOOR_LEVEL
        val silence = FloatArray(n) { 0f }
        val beforeDecay = barsHigh[highPeakIndex(barsHigh)]
        AuroraMusicFftAudioProcessor.computeBars36Into(silence, n, sampleRate, barsHigh)
        val afterDecay = barsHigh[highPeakIndex(barsHigh)]
        assertTrue(afterDecay < beforeDecay)
        assertTrue(afterDecay >= AuroraMusicFftAudioProcessor.FLOOR_LEVEL)
    }

    @Test
    fun queueHelper_movesClearsAndCyclesStageUtilitiesCleanly() {
        val q = listOf(
            SongDto(id = "a", name = "One"),
            SongDto(id = "b", name = "Two"),
            SongDto(id = "c", name = "Three"),
            SongDto(id = "d", name = "Four"),
        )

        // Move item after current up past current: currentIndex shifts forward cleanly
        val (movedQ, movedCur) = MusicQueueHelper.moveItem(q, currentIndex = 1, fromIndex = 3, toIndex = 1)
        assertEquals(listOf("a", "d", "b", "c"), movedQ.map { it.id })
        assertEquals(2, movedCur)

        // Move active item itself
        val (movedSelfQ, movedSelfCur) = MusicQueueHelper.moveItem(q, currentIndex = 1, fromIndex = 1, toIndex = 3)
        assertEquals(listOf("a", "c", "d", "b"), movedSelfQ.map { it.id })
        assertEquals(3, movedSelfCur)

        // Out-of-bounds no-op
        val (sameQ, sameCur) = MusicQueueHelper.moveItem(q, currentIndex = 1, fromIndex = -1, toIndex = 2)
        assertEquals(q, sameQ)
        assertEquals(1, sameCur)

        // Clear upcoming keeps through active index
        val (clearedQ, clearedCur) = MusicQueueHelper.clearUpcoming(q, currentIndex = 1)
        assertEquals(listOf("a", "b"), clearedQ.map { it.id })
        assertEquals(1, clearedCur)

        // Cycle bitrate & speed cleanly
        assertEquals("160kbps", MusicQueueHelper.nextBitrate("320kbps"))
        assertEquals("96kbps", MusicQueueHelper.nextBitrate("160kbps"))
        assertEquals("320kbps", MusicQueueHelper.nextBitrate("96kbps"))

        assertEquals(1.25f, MusicQueueHelper.nextSpeed(1.0f), 0.001f)
        assertEquals("1x", MusicQueueHelper.formatSpeedLabel(1.0f))
        assertEquals("1.25x", MusicQueueHelper.formatSpeedLabel(1.25f))
    }

    private fun highPeakIndex(bars: FloatArray): Int {
        var best = 0
        for (i in bars.indices) {
            if (bars[i] > bars[best]) best = i
        }
        return best
    }
}
