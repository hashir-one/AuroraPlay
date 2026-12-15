package `in`.hxdev.auroraflix.player

import androidx.media3.common.MimeTypes
import `in`.hxdev.auroraflix.data.model.LiveChannelDto
import `in`.hxdev.auroraflix.data.model.LiveStreamDto
import java.net.URI

/**
 * Pure helper functions and session state for Live TV channel switching, multi-source
 * failover, HTTPS preference under strict TLS policy, and per-stream broadcaster HTTP headers.
 */
object LiveStreamHelper {
    const val DEFAULT_LIVE_USER_AGENT =
        "Mozilla/5.0 (Linux; Android 14; Mobile) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Mobile Safari/537.36"

    private val localCleartextHosts = setOf("localhost", "127.0.0.1", "10.0.2.2")

    fun isHttpsStreamUrl(rawUrl: String): Boolean =
        rawUrl.trim().startsWith("https://", ignoreCase = true)

    fun isDisallowedCleartextUrl(rawUrl: String): Boolean {
        val trimmed = rawUrl.trim()
        if (!trimmed.startsWith("http://", ignoreCase = true)) return false
        val host = runCatching { URI(trimmed).host?.lowercase().orEmpty() }.getOrDefault("")
        return host !in localCleartextHosts
    }

    fun pickInitialStreamIndex(streams: List<LiveStreamDto>): Int {
        if (streams.isEmpty()) return 0
        val httpsIdx = streams.indexOfFirst { isHttpsStreamUrl(it.url) }
        return if (httpsIdx >= 0) httpsIdx else 0
    }

    fun buildStreamRequestHeaders(stream: LiveStreamDto): Map<String, String> {
        val headers = LinkedHashMap<String, String>(2)
        val ua = stream.userAgent.trim()
        headers["User-Agent"] = ua.ifEmpty { DEFAULT_LIVE_USER_AGENT }
        val ref = stream.referrer.trim()
        if (ref.isNotEmpty()) {
            headers["Referer"] = ref
        }
        return headers
    }

    fun pickNextFallbackStreamIndex(
        streams: List<LiveStreamDto>,
        currentIndex: Int,
        attemptedIndices: Set<Int>,
    ): Int {
        if (streams.isEmpty()) return -1
        for (offset in 1..streams.size) {
            val candidate = (currentIndex + offset) % streams.size
            if (candidate !in attemptedIndices && !isDisallowedCleartextUrl(streams[candidate].url)) {
                return candidate
            }
        }
        for (offset in 1..streams.size) {
            val candidate = (currentIndex + offset) % streams.size
            if (candidate !in attemptedIndices) {
                return candidate
            }
        }
        return -1
    }

    fun mimeTypeHintForStreamUrl(rawUrl: String): String? {
        val clean = rawUrl.trim().lowercase().substringBefore('?').substringBefore('#')
        return when {
            clean.endsWith(".m3u8") || clean.endsWith(".m3u") -> MimeTypes.APPLICATION_M3U8
            clean.endsWith(".mpd") -> MimeTypes.APPLICATION_MPD
            else -> null
        }
    }

    fun adjacentChannelId(
        channels: List<LiveChannelDto>,
        currentChannelId: String,
        delta: Int,
    ): String? {
        if (channels.size <= 1) return null
        val curIdx = channels.indexOfFirst { it.channelId == currentChannelId }
        if (curIdx < 0) return channels.firstOrNull()?.channelId
        val nextIdx = ((curIdx + delta) % channels.size + channels.size) % channels.size
        return channels[nextIdx].channelId
    }
}

class LiveChannelSessionStore {
    @Volatile
    private var snapshot: List<LiveChannelDto> = emptyList()

    fun setChannels(channels: List<LiveChannelDto>) {
        snapshot = channels
    }

    fun channels(): List<LiveChannelDto> = snapshot

    fun findChannel(channelId: String): LiveChannelDto? =
        snapshot.firstOrNull { it.channelId == channelId }

    fun updateFavorite(channelId: String, isFavorite: Boolean) {
        snapshot = snapshot.map { ch ->
            if (ch.channelId == channelId) ch.copy(isFavorite = isFavorite) else ch
        }
    }
}
