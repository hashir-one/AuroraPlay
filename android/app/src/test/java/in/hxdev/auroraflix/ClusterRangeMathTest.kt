package `in`.hxdev.auroraflix

import `in`.hxdev.auroraflix.data.download.RangePartitionMath
import `in`.hxdev.auroraflix.data.local.THEME_CRIMSON
import `in`.hxdev.auroraflix.data.local.THEME_CYAN
import `in`.hxdev.auroraflix.data.local.THEME_GOLD
import `in`.hxdev.auroraflix.data.local.PlaybackPreferences
import `in`.hxdev.auroraflix.data.model.HandoffEventDto
import `in`.hxdev.auroraflix.data.model.LiveEpgResponseDto
import `in`.hxdev.auroraflix.data.model.WatchPartyEventDto
import kotlinx.serialization.json.Json
import `in`.hxdev.auroraflix.player.ByteBoundedChunkCache
import `in`.hxdev.auroraflix.player.ClusterRangeDataSource
import `in`.hxdev.auroraflix.player.ClusterRangeMath
import `in`.hxdev.auroraflix.player.MirrorHostSelector
import `in`.hxdev.auroraflix.player.MultiTapSeekCalculator
import `in`.hxdev.auroraflix.ui.theme.paletteForTheme
import `in`.hxdev.auroraflix.util.buildAudioTrackDisplayLabel
import `in`.hxdev.auroraflix.util.formatDurationMs
import `in`.hxdev.auroraflix.util.formatFileSize
import `in`.hxdev.auroraflix.util.normalizeServerUrl
import java.util.concurrent.CompletableFuture
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ClusterRangeMathTest {
    @Test
    fun chunkBoundsAndContentRangeParsing() {
        val total = 5_000_000L
        val chunk1End = ClusterRangeMath.computeChunkEnd(0L, total, 2_097_152L)
        assertEquals(2_097_151L, chunk1End)

        val lastEnd = ClusterRangeMath.computeChunkEnd(4_194_304L, total, 2_097_152L)
        assertEquals(4_999_999L, lastEnd)

        assertEquals("bytes=0-2097151", ClusterRangeMath.buildRangeHeader(0L, chunk1End))
        assertEquals(5_000_000L, ClusterRangeMath.parseContentRangeTotal("bytes 0-2097151/5000000"))
        assertEquals(-1L, ClusterRangeMath.parseContentRangeTotal("bytes */*"))
    }

    @Test
    fun formatterAndServerUrlHelpers() {
        assertEquals("https://oracle.hxdev.in", normalizeServerUrl("oracle.hxdev.in/"))
        assertEquals("http://127.0.0.1:8080", normalizeServerUrl("http://127.0.0.1:8080/"))
        assertEquals("1:02:05", formatDurationMs(3_725_000L))
        assertEquals("05:09", formatDurationMs(309_000L))
        assertEquals("2.00 GiB", formatFileSize(2L * 1024L * 1024L * 1024L))

        val ddPlus = buildAudioTrackDisplayLabel(0, null, "hin", 6, "audio/eac3")
        assertTrue(ddPlus.contains("Hindi") && ddPlus.contains("5.1") && ddPlus.contains("E-AC3"))
    }

    @Test
    fun offlineRangePartitioningCoversExactFileBounds() {
        val total = 5_000_000L
        val chunks = RangePartitionMath.computeRanges(total, 2_097_152L)
        assertEquals(3, chunks.size)
        assertEquals(0L, chunks[0].start)
        assertEquals(2_097_151L, chunks[0].endInclusive)
        assertEquals(4_194_304L, chunks[2].start)
        assertEquals(4_999_999L, chunks[2].endInclusive)
        assertTrue(RangePartitionMath.computeRanges(0L).isEmpty())
    }

    @Test
    fun themePalettesResolveCleanly() {
        val crimson = paletteForTheme(THEME_CRIMSON)
        val cyan = paletteForTheme(THEME_CYAN)
        val gold = paletteForTheme(THEME_GOLD)
        assertEquals("crimson_cinema", crimson.id)
        assertEquals("electric_aurora", cyan.id)
        assertEquals("champagne_gold", gold.id)
        assertEquals("champagne_gold", paletteForTheme("unknown").id)
    }

    @Test
    fun progressiveFastProbeMathAndOriginFailoverHelpers() {
        assertEquals(524_287L, ClusterRangeMath.computeInitialProgressiveEnd(0L, 10_000_000L))
        assertEquals(524_287L, ClusterRangeMath.computeInitialProgressiveEnd(400_000L, 10_000_000L).let { end ->
            // Aligned end should never cross the next 1 MiB boundary (1_048_575) and <= start + 512 KiB - 1 (924_287)
            if (end <= 924_287L && end >= 524_287L) 524_287L else -1L
        })
        assertEquals(299_999L, ClusterRangeMath.computeInitialProgressiveEnd(0L, 300_000L))

        assertEquals(
            "https://oracle.hxdev.in:443/stream/abc/movie.mkv",
            ClusterRangeMath.canonicalUrlKey("https://oracle.hxdev.in/stream/abc/movie.mkv?local=1"),
        )
        assertEquals(
            "https://oracle.hxdev.in/stream/abc/movie.mkv?local=1",
            ClusterRangeMath.withLocalOriginParam("https://oracle.hxdev.in/stream/abc/movie.mkv"),
        )
        assertEquals(
            "https://oracle.hxdev.in/stream/abc/movie.mkv?local=1",
            ClusterRangeMath.withLocalOriginParam("https://oracle.hxdev.in/stream/abc/movie.mkv?local=1"),
        )
        assertTrue(ClusterRangeMath.isSubtitleUrl("https://oracle.hxdev.in/stream/abc/eng.srt?token=1"))
        assertTrue(ClusterRangeMath.isRetryableHttpCode(429))
        assertTrue(ClusterRangeMath.isRetryableHttpCode(503))

        val cache = ByteBoundedChunkCache(maxBytes = 10)
        cache.put("a", byteArrayOf(1, 2, 3, 4, 5, 6))
        cache.put("b", byteArrayOf(7, 8, 9, 10, 11, 12))
        // Inserting "b" (6 bytes) exceeds 10-byte cap and must evict LRU "a".
        assertEquals(null, cache.get("a"))
        assertEquals(6L, cache.currentBytes())
        cache.clear()
        assertEquals(0L, cache.currentBytes())
    }

    @Test
    fun boundedSegmentReaderRejectsOversizedHttp200AndStreamsExact206() {
        val exact = ClusterRangeMath.readBoundedSegment(
            stream = byteArrayOf(10, 20, 30, 40).inputStream(),
            statusCode = 206,
            contentLength = 4L,
            maxAllowedBytes = 1024,
            expectPartial = true,
        )
        assertEquals(4, exact.size)
        assertEquals(40.toByte(), exact[3])

        val rejected200 = runCatching {
            ClusterRangeMath.readBoundedSegment(
                stream = ByteArray(32).inputStream(),
                statusCode = 200,
                contentLength = 500_000_000L,
                maxAllowedBytes = 1_048_576,
                expectPartial = true,
            )
        }
        assertTrue(rejected200.isFailure)

        val rejectedUnknownOverflow = runCatching {
            ClusterRangeMath.readBoundedSegment(
                stream = ByteArray(128).inputStream(),
                statusCode = 206,
                contentLength = -1L,
                maxAllowedBytes = 64,
                expectPartial = true,
            )
        }
        assertTrue(rejectedUnknownOverflow.isFailure)

        var readsAfterAbort = 0
        val aborted = runCatching {
            ClusterRangeMath.readBoundedSegment(
                stream = object : java.io.InputStream() {
                    override fun read(): Int {
                        readsAfterAbort++
                        return 0
                    }
                    override fun read(b: ByteArray, off: Int, len: Int): Int {
                        readsAfterAbort++
                        return len
                    }
                },
                statusCode = 206,
                contentLength = 2_097_152L,
                maxAllowedBytes = 2_097_152,
                expectPartial = true,
                shouldAbort = { true },
            )
        }
        assertTrue(aborted.isFailure)
        assertEquals(0, readsAfterAbort)
    }

    @Test
    fun cumulativeMultiTapSeekAccumulatesAndClampsCleanly() {
        var st = MultiTapSeekCalculator.MultiTapState()
        st = MultiTapSeekCalculator.registerTap(st, MultiTapSeekCalculator.SIDE_RIGHT, 10_000L, nowMs = 1_000L)
        assertEquals(10_000L, st.accumulatedMs)
        st = MultiTapSeekCalculator.registerTap(st, MultiTapSeekCalculator.SIDE_RIGHT, 10_000L, nowMs = 1_300L)
        assertEquals(20_000L, st.accumulatedMs)
        st = MultiTapSeekCalculator.registerTap(st, MultiTapSeekCalculator.SIDE_RIGHT, 10_000L, nowMs = 1_550L)
        assertEquals(30_000L, st.accumulatedMs)
        assertEquals(3, st.tapCount)

        // Switching sides resets immediately to -10s
        st = MultiTapSeekCalculator.registerTap(st, MultiTapSeekCalculator.SIDE_LEFT, 10_000L, nowMs = 1_750L)
        assertEquals(-10_000L, st.accumulatedMs)
        assertEquals(1, st.tapCount)

        // Clamping guards 0..durationMs bounds
        assertEquals(0L, MultiTapSeekCalculator.clampTargetPosition(5_000L, -20_000L, 120_000L))
        assertEquals(120_000L, MultiTapSeekCalculator.clampTargetPosition(100_000L, 30_000L, 120_000L))
    }

    @Test
    fun mirrorHostSelectorBalancesAndPenalizesStalledHosts() {
        val mirrors = ClusterRangeMath.parseMirrorHeader("https://wa.hxdev.in/, https://files.hxdev.in/ , https://wa.hxdev.in")
        assertEquals(listOf("https://wa.hxdev.in", "https://files.hxdev.in"), mirrors)

        assertEquals(
            "https://wa.hxdev.in/stream/tok/movie.mkv",
            ClusterRangeMath.rewriteUrlOrigin(
                "https://oracle.hxdev.in/stream/tok/movie.mkv?local=1",
                "https://wa.hxdev.in",
                forceLocalOriginParam = false,
            ),
        )
        assertEquals(
            "https://oracle.hxdev.in/stream/tok/movie.mkv?local=1",
            ClusterRangeMath.rewriteUrlOrigin(
                "https://wa.hxdev.in/stream/tok/movie.mkv",
                "https://oracle.hxdev.in",
                forceLocalOriginParam = true,
            ),
        )

        val selector = MirrorHostSelector()
        selector.setMirrors(mirrors)
        val now = 1_000_000L

        // Inflight spreading: first pick goes to a mirror; second concurrent pick spreads to another idle mirror.
        val first = selector.acquireBestOrigin("https://oracle.hxdev.in", now)
        val second = selector.acquireBestOrigin("https://oracle.hxdev.in", now)
        assertTrue(first != null && second != null && first != second)
        selector.releaseInflight(first)
        selector.releaseInflight(second)

        // Penalize files.hxdev.in as stalled; next pick must select wa.hxdev.in.
        selector.recordDegraded("https://files.hxdev.in", 45_000L, now)
        selector.recordSuccess("https://wa.hxdev.in", 2_097_152L, 650L, now)
        val afterPenalty = selector.acquireBestOrigin("https://oracle.hxdev.in", now + 100L)
        assertEquals("https://wa.hxdev.in", afterPenalty)
        selector.releaseInflight(afterPenalty)
    }

    @Test
    fun mirrorHostSelectorPrioritizesTier1UntilCooldownOrExclusion() {
        val selector = MirrorHostSelector()
        selector.setTieredMirrors(
            tier1Origins = listOf("https://node3.hxdev.in/"),
            overflowOrigins = listOf("https://node1.koyeb.app", "https://node2.koyeb.app"),
        )
        val now = 2_000_000L

        // Concurrent picks remain exclusively pinned to healthy Tier-1 node3 even while inflight > 0.
        val p1 = selector.acquireBestOrigin("https://oracle.hxdev.in", now)
        val p2 = selector.acquireBestOrigin("https://oracle.hxdev.in", now)
        assertEquals("https://node3.hxdev.in", p1)
        assertEquals("https://node3.hxdev.in", p2)

        // Hedged race excluding node3 spills straight to Tier-2 overflow pool.
        val hedge = selector.acquireBestOrigin("https://oracle.hxdev.in", now, excludeOrigins = setOf("https://node3.hxdev.in"))
        assertTrue(hedge == "https://node1.koyeb.app" || hedge == "https://node2.koyeb.app")
        selector.releaseInflight(p1)
        selector.releaseInflight(p2)
        selector.releaseInflight(hedge)

        // Cooling down node3 (e.g. 429 or 1.8s hedge loss) cleanly routes chunks to Tier-2 for 45s.
        selector.recordDegraded("https://node3.hxdev.in", 45_000L, now)
        val spilled = selector.acquireBestOrigin("https://oracle.hxdev.in", now + 1_000L)
        assertTrue(spilled == "https://node1.koyeb.app" || spilled == "https://node2.koyeb.app")
        selector.releaseInflight(spilled)

        // After 45s cooldown expires, Tier-1 node3 automatically regains priority.
        val recovered = selector.acquireBestOrigin("https://oracle.hxdev.in", now + 46_000L)
        assertEquals("https://node3.hxdev.in", recovered)
        selector.releaseInflight(recovered)

        // Solo Tier-1 uses patient 3.4s hedge deadline; multi-Tier-1 / Tier-2 use 1.8s.
        assertEquals(3_400L, ClusterRangeMath.hedgeDelayMs(isTier1Origin = true, tier1Count = 1))
        assertEquals(1_800L, ClusterRangeMath.hedgeDelayMs(isTier1Origin = true, tier1Count = 2))
        assertEquals(1_800L, ClusterRangeMath.hedgeDelayMs(isTier1Origin = false, tier1Count = 1))

        // A single Tier-1 hedge loss does not immediately ban node3; two consecutive hedge losses trigger 30s cooldown.
        val tHedge = now + 100_000L
        selector.recordHedgeLoss("https://node3.hxdev.in", tHedge)
        val stillTier1 = selector.acquireBestOrigin("https://oracle.hxdev.in", tHedge + 50L)
        assertEquals("https://node3.hxdev.in", stillTier1)
        selector.releaseInflight(stillTier1)

        selector.recordHedgeLoss("https://node3.hxdev.in", tHedge + 100L)
        val cooledDown = selector.acquireBestOrigin("https://oracle.hxdev.in", tHedge + 200L)
        assertTrue(cooledDown == "https://node1.koyeb.app" || cooledDown == "https://node2.koyeb.app")
        selector.releaseInflight(cooledDown)

        // Real HTTP error still cools down immediately.
        selector.recordSuccess("https://node3.hxdev.in", 2_097_152L, 900L, tHedge + 35_000L)
        val restored = selector.acquireBestOrigin("https://oracle.hxdev.in", tHedge + 35_100L)
        assertEquals("https://node3.hxdev.in", restored)
        selector.releaseInflight(restored)
    }

    @Test
    fun boundedSegmentReaderReadsExact2MiBAndHandlesShortEofCleanly() {
        val exactLen = ClusterRangeMath.STREAM_CHUNK_BYTES.toInt()
        val payload = ByteArray(exactLen) { i -> (i and 0x7F).toByte() }
        val exact = ClusterRangeMath.readBoundedSegment(
            stream = payload.inputStream(),
            statusCode = 206,
            contentLength = exactLen.toLong(),
            maxAllowedBytes = exactLen,
            expectPartial = true,
        )
        assertEquals(exactLen, exact.size)
        assertEquals(payload[0], exact[0])
        assertEquals(payload[exactLen - 1], exact[exactLen - 1])

        val truncated = ClusterRangeMath.readBoundedSegment(
            stream = byteArrayOf(1, 2, 3, 4).inputStream(),
            statusCode = 206,
            contentLength = 16L,
            maxAllowedBytes = 64,
            expectPartial = true,
        )
        assertEquals(4, truncated.size)
        assertEquals(4.toByte(), truncated[3])
    }

    @Test
    fun prefetchMapOpsClearsCompletedPayloadsOnCacheHitAndCursorAdvance() {
        val futures = HashMap<Long, ClusterRangeDataSource.PrefetchHandle>()
        fun makeHandle(endInclusive: Long, settledNow: Boolean): ClusterRangeDataSource.PrefetchHandle {
            val st = ClusterRangeDataSource.ChunkTaskState()
            val seg = ClusterRangeDataSource.ChunkSegment(ByteArray(128), 10_000_000L, "https://node3.hxdev.in")
            if (settledNow) st.complete(seg)
            return ClusterRangeDataSource.PrefetchHandle(
                endInclusive = endInclusive,
                targetOrigin = "https://node3.hxdev.in",
                future = CompletableFuture.completedFuture(seg),
                state = st,
            )
        }

        val h0 = makeHandle(2_097_151L, settledNow = true)
        val h1 = makeHandle(4_194_303L, settledNow = true)
        val h2 = makeHandle(6_291_455L, settledNow = false)
        futures[0L] = h0
        futures[2_097_152L] = h1
        futures[4_194_304L] = h2

        // Cache hit on chunk 2M must remove it from futures and release its retained ByteArray.
        assertTrue(h1.state.hasRetainedResult())
        ClusterRangeDataSource.PrefetchMapOps.popOnCacheHit(futures, 2_097_152L)
        assertFalse(futures.containsKey(2_097_152L))
        assertFalse(h1.state.hasRetainedResult())

        // Advancing cursor past h0 prunes h0 while keeping active future h2 untouched.
        ClusterRangeDataSource.PrefetchMapOps.pruneBehindCursor(futures, 2_097_152L)
        assertFalse(futures.containsKey(0L))
        assertFalse(h0.state.hasRetainedResult())
        assertTrue(futures.containsKey(4_194_304L))

        // Late completion after cancellation/clear must not re-attach a retained payload.
        ClusterRangeDataSource.PrefetchMapOps.popOnCacheHit(futures, 4_194_304L)
        h2.state.complete(ClusterRangeDataSource.ChunkSegment(ByteArray(128), 10_000_000L))
        assertFalse(h2.state.hasRetainedResult())
    }

    @Test
    fun syncAndEpgSerializationAndTrackPrefsDefaults() {
        val parser = Json { ignoreUnknownKeys = true; coerceInputValues = true }
        val partyJson = """{"type":"state","sender_client_id":"dt-1","room":{"code":"XYZ123","title":"Movie","position_ms":45000,"playing":true,"speed":1.25,"member_count":3,"chat":[{"sender_name":"Bob","message":"ready"}]}}"""
        val ev = parser.decodeFromString<WatchPartyEventDto>(partyJson)
        assertEquals("state", ev.type)
        assertEquals("XYZ123", ev.room?.code)
        assertEquals(3, ev.room?.memberCount)
        assertEquals(1, ev.room?.chat?.size)

        val handoffJson = """{"type":"handoff","pending":{"id":"h1","source_device":"Aurora Desktop","kind":"music","song_id":"s42","position_ms":12000,"title":"Track"},"devices":[{"device_id":"d1","device_name":"Aurora Desktop","platform":"desktop"}]}"""
        val hv = parser.decodeFromString<HandoffEventDto>(handoffJson)
        assertEquals("music", hv.pending?.kind)
        assertEquals("s42", hv.pending?.songId)
        assertEquals(1, hv.devices.size)

        val epgJson = """{"enabled":true,"channel_id":"news.in","now_showing":{"title":"Evening Bulletin"},"up_next":{"title":"Tech Hour"}}"""
        val epg = parser.decodeFromString<LiveEpgResponseDto>(epgJson)
        assertEquals("Evening Bulletin", epg.nowShowing?.title)
        assertEquals("Tech Hour", epg.upNext?.title)

        val p = PlaybackPreferences(preferredAudioLang = "ja", preferredSubtitleLang = "off")
        assertEquals("ja", p.preferredAudioLang)
        assertEquals("off", p.preferredSubtitleLang)
    }
}
