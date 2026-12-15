package `in`.hxdev.auroraflix.player

import `in`.hxdev.auroraflix.data.model.LiveChannelDto
import `in`.hxdev.auroraflix.data.model.LiveStreamDto
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LiveStreamHelperTest {

    @Test
    fun `buildStreamRequestHeaders preserves custom UA and Referer or applies clean default`() {
        val custom = LiveStreamDto(
            url = "https://cdn.example/live.m3u8",
            userAgent = "VLC/3.0.18",
            referrer = "https://broadcaster.example/",
        )
        val hdr1 = LiveStreamHelper.buildStreamRequestHeaders(custom)
        assertEquals("VLC/3.0.18", hdr1["User-Agent"])
        assertEquals("https://broadcaster.example/", hdr1["Referer"])

        val blank = LiveStreamDto(url = "https://cdn.example/live2.m3u8")
        val hdr2 = LiveStreamHelper.buildStreamRequestHeaders(blank)
        assertEquals(LiveStreamHelper.DEFAULT_LIVE_USER_AGENT, hdr2["User-Agent"])
        assertNull(hdr2["Referer"])
    }

    @Test
    fun `pickInitialStreamIndex prefers HTTPS streams and falls back to HTTP`() {
        val mixed = listOf(
            LiveStreamDto(url = "http://cdn.example/live.m3u8"),
            LiveStreamDto(url = "https://cdn2.example/live.m3u8"),
        )
        assertEquals(1, LiveStreamHelper.pickInitialStreamIndex(mixed))

        val httpOnly = listOf(
            LiveStreamDto(url = "http://cdn.example/live.m3u8"),
            LiveStreamDto(url = "http://cdn2.example/live.m3u8"),
        )
        assertEquals(0, LiveStreamHelper.pickInitialStreamIndex(httpOnly))
        assertTrue(LiveStreamHelper.isHttpsStreamUrl("https://cdn2.example/live.m3u8"))
        assertFalse(LiveStreamHelper.isHttpsStreamUrl("http://cdn.example/live.m3u8"))
    }

    @Test
    fun `pickNextFallbackStreamIndex steps cleanly through HTTPS backups first`() {
        val streams = listOf(
            LiveStreamDto(url = "https://cdn1/a.m3u8"),
            LiveStreamDto(url = "http://cdn2/b.m3u8"),
            LiveStreamDto(url = "https://cdn3/c.m3u8"),
        )
        assertEquals(2, LiveStreamHelper.pickNextFallbackStreamIndex(streams, 0, setOf(0)))
        assertEquals(1, LiveStreamHelper.pickNextFallbackStreamIndex(streams, 2, setOf(0, 2)))
        assertEquals(-1, LiveStreamHelper.pickNextFallbackStreamIndex(streams, 1, setOf(0, 1, 2)))
    }

    @Test
    fun `mimeTypeHintForStreamUrl detects HLS and DASH safely without guessing extensionless`() {
        assertEquals("application/x-mpegURL", LiveStreamHelper.mimeTypeHintForStreamUrl("https://cdn.tv/index.m3u8?token=abc"))
        assertEquals("application/dash+xml", LiveStreamHelper.mimeTypeHintForStreamUrl("https://cdn.tv/manifest.mpd"))
        assertNull(LiveStreamHelper.mimeTypeHintForStreamUrl("https://cdn.tv/live?id=99"))
    }

    @Test
    fun `adjacentChannelId wraps cleanly for zap next and prev`() {
        val channels = listOf(
            LiveChannelDto(channelId = "ch1"),
            LiveChannelDto(channelId = "ch2"),
            LiveChannelDto(channelId = "ch3"),
        )
        assertEquals("ch2", LiveStreamHelper.adjacentChannelId(channels, "ch1", +1))
        assertEquals("ch3", LiveStreamHelper.adjacentChannelId(channels, "ch1", -1))
        assertEquals("ch1", LiveStreamHelper.adjacentChannelId(channels, "ch3", +1))
    }
}
