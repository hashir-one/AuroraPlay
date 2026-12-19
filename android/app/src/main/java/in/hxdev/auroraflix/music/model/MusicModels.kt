package `in`.hxdev.auroraflix.music.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class MusicEnvelope<T>(
    val ok: Boolean = false,
    val data: T? = null,
    val error: String? = null,
)

@Serializable
data class QualityUrlDto(
    val quality: String = "",
    val url: String = "",
)

@Serializable
data class ImageUrlDto(
    val quality: String = "",
    val url: String = "",
)

@Serializable
data class ArtistRefDto(
    val id: String = "",
    val name: String = "",
    val role: String = "",
    val type: String = "",
    val url: String = "",
    val image: List<ImageUrlDto> = emptyList(),
)

@Serializable
data class AlbumRefDto(
    val id: String = "",
    val name: String = "",
    val url: String = "",
)

@Serializable
data class SongArtistsDto(
    val primary: List<ArtistRefDto> = emptyList(),
    val featured: List<ArtistRefDto> = emptyList(),
    val all: List<ArtistRefDto> = emptyList(),
)

@Serializable
data class SongDto(
    val id: String = "",
    val source: String = "",
    val name: String = "",
    val type: String = "",
    val year: String = "",
    @SerialName("release_date") val releaseDate: String = "",
    val duration: Int = 0,
    val label: String = "",
    @SerialName("explicit_content") val explicitContent: Boolean = false,
    @SerialName("play_count") val playCount: Long = 0L,
    val language: String = "",
    @SerialName("has_lyrics") val hasLyrics: Boolean = false,
    @SerialName("lyrics_id") val lyricsId: String = "",
    val url: String = "",
    val copyright: String = "",
    val album: AlbumRefDto = AlbumRefDto(),
    val artists: SongArtistsDto = SongArtistsDto(),
    val image: List<ImageUrlDto> = emptyList(),
    @SerialName("download_url") val downloadUrl: List<QualityUrlDto> = emptyList(),
    @SerialName("proxy_url") val proxyUrl: String = "",
    @SerialName("is_liked") val isLiked: Boolean = false,
    @SerialName("is_blocked") val isBlocked: Boolean = false,
    val reason: String = "",
) {
    fun bestCoverUrl(): String = pickBestImageUrl(image)

    fun primaryArtistId(): String =
        artists.primary.firstOrNull { it.id.isNotBlank() }?.id
            ?: artists.all.firstOrNull { it.id.isNotBlank() }?.id
            ?: ""

    fun primaryArtistText(): String {
        val src = artists.primary.ifEmpty { artists.all }
        val names = src.map { it.name.trim() }.filter { it.isNotEmpty() }.distinct()
        return if (names.isNotEmpty()) names.joinToString(", ") else "Aurora Artist"
    }

    fun candidateStreamUrls(
        serverBaseUrl: String,
        preferredBitrate: String,
        preferProxy: Boolean,
        offlineLocalPath: String? = null,
    ): List<String> {
        val out = LinkedHashSet<String>()
        if (!offlineLocalPath.isNullOrBlank()) {
            out += if (offlineLocalPath.startsWith("file://")) offlineLocalPath else "file://$offlineLocalPath"
        }

        val resolvedProxy = when {
            proxyUrl.isBlank() -> ""
            proxyUrl.startsWith("http://", ignoreCase = true) || proxyUrl.startsWith("https://", ignoreCase = true) -> proxyUrl
            else -> "${serverBaseUrl.trimEnd('/')}/${proxyUrl.trimStart('/')}"
        }

        val targetRank = when {
            preferredBitrate.contains("96") -> 96
            preferredBitrate.contains("160") -> 160
            else -> 320
        }
        val rankedCdn = downloadUrl
            .filter { it.url.isNotBlank() }
            .sortedBy { q ->
                val kbps = q.quality.filter(Char::isDigit).toIntOrNull() ?: 160
                val delta = kotlin.math.abs(kbps - targetRank)
                delta * 10 - (kbps / 100)
            }
            .map { upgradeSaavnImageOrMediaHttps(it.url) }

        if (preferProxy) {
            if (resolvedProxy.isNotBlank()) out += resolvedProxy
            out.addAll(rankedCdn)
        } else {
            out.addAll(rankedCdn)
            if (resolvedProxy.isNotBlank()) out += resolvedProxy
        }
        return out.toList()
    }
}

@Serializable
data class AlbumDto(
    val id: String = "",
    val name: String = "",
    val description: String = "",
    val type: String = "",
    val year: Int = 0,
    @SerialName("play_count") val playCount: Long = 0L,
    val language: String = "",
    @SerialName("explicit_content") val explicitContent: Boolean = false,
    val url: String = "",
    @SerialName("song_count") val songCount: Int = 0,
    val artists: SongArtistsDto = SongArtistsDto(),
    val image: List<ImageUrlDto> = emptyList(),
    val songs: List<SongDto> = emptyList(),
) {
    fun bestCoverUrl(): String = pickBestImageUrl(image)
}

@Serializable
data class ArtistBioSectionDto(
    val text: String = "",
    val title: String = "",
    val sequence: Int = 0,
)

@Serializable
data class ArtistDto(
    val id: String = "",
    val name: String = "",
    val url: String = "",
    val type: String = "",
    @SerialName("follower_count") val followerCount: Long = 0L,
    @SerialName("fan_count") val fanCount: String = "",
    @SerialName("is_verified") val isVerified: Boolean = false,
    @SerialName("dominant_language") val dominantLanguage: String = "",
    @SerialName("dominant_type") val dominantType: String = "",
    val bio: List<ArtistBioSectionDto> = emptyList(),
    val image: List<ImageUrlDto> = emptyList(),
    @SerialName("top_songs") val topSongs: List<SongDto> = emptyList(),
    @SerialName("top_albums") val topAlbums: List<AlbumDto> = emptyList(),
    val singles: List<SongDto> = emptyList(),
    @SerialName("similar_artists") val similarArtists: List<ArtistRefDto> = emptyList(),
    @SerialName("is_following") val isFollowing: Boolean = false,
    @SerialName("is_blocked") val isBlocked: Boolean = false,
) {
    fun bestCoverUrl(): String = pickBestImageUrl(image)
}

@Serializable
data class PlaylistItemDto(
    val id: String = "",
    val name: String = "",
    val description: String = "",
    val type: String = "",
    val year: Int = 0,
    @SerialName("play_count") val playCount: Long = 0L,
    val language: String = "",
    @SerialName("explicit_content") val explicitContent: Boolean = false,
    val url: String = "",
    @SerialName("song_count") val songCount: Int = 0,
    val artists: List<ArtistRefDto> = emptyList(),
    val image: List<ImageUrlDto> = emptyList(),
    val songs: List<SongDto> = emptyList(),
) {
    fun bestCoverUrl(): String = pickBestImageUrl(image)
}

@Serializable
data class SearchHitDto(
    val id: String = "",
    val title: String = "",
    val image: List<ImageUrlDto> = emptyList(),
    val album: String = "",
    val artist: String = "",
    val url: String = "",
    val type: String = "",
    val language: String = "",
    val description: String = "",
    @SerialName("primary_artists") val primaryArtists: String = "",
    val singers: String = "",
    val year: String = "",
) {
    fun bestCoverUrl(): String = pickBestImageUrl(image)
}

@Serializable
data class SearchCategoryDto(
    val results: List<SearchHitDto> = emptyList(),
    val position: Int = 0,
)

@Serializable
data class SearchAllResultDto(
    @SerialName("top_query") val topQuery: SearchCategoryDto = SearchCategoryDto(),
    val songs: SearchCategoryDto = SearchCategoryDto(),
    val albums: SearchCategoryDto = SearchCategoryDto(),
    val artists: SearchCategoryDto = SearchCategoryDto(),
    val playlists: SearchCategoryDto = SearchCategoryDto(),
)

@Serializable
data class SearchSongsResultDto(
    val total: Int = 0,
    val start: Int = 0,
    val results: List<SongDto> = emptyList(),
)

@Serializable
data class LyricLineDto(
    @SerialName("time_ms") val timeMs: Long = 0L,
    @SerialName("end_ms") val endMs: Long = 0L,
    val text: String = "",
    val translation: String = "",
)

@Serializable
data class LyricsResultDto(
    @SerialName("song_id") val songId: String = "",
    val provider: String = "",
    val synced: Boolean = false,
    @SerialName("plain_lyrics") val plainLyrics: String = "",
    @SerialName("lrc_text") val lrcText: String = "",
    val lines: List<LyricLineDto> = emptyList(),
    val copyright: String = "",
)

@Serializable
data class PersonalizedMixDto(
    val id: String = "",
    val title: String = "",
    val subtitle: String = "",
    val theme: String = "",
    @SerialName("cover_images") val coverImages: List<String> = emptyList(),
    val songs: List<SongDto> = emptyList(),
)

@Serializable
data class UserPlaylistDto(
    val id: Long = 0L,
    @SerialName("user_key") val userKey: String = "",
    val name: String = "",
    val description: String = "",
    @SerialName("song_count") val songCount: Int = 0,
    @SerialName("cover_images") val coverImages: List<String> = emptyList(),
    val songs: List<SongDto> = emptyList(),
)

@Serializable
data class BlockedEntityDto(
    @SerialName("user_key") val userKey: String = "",
    @SerialName("entity_type") val entityType: String = "",
    @SerialName("entity_id") val entityId: String = "",
    val label: String = "",
)

@Serializable
data class FollowedArtistDto(
    @SerialName("user_key") val userKey: String = "",
    @SerialName("artist_id") val artistId: String = "",
    @SerialName("artist_name") val artistName: String = "",
    @SerialName("image_url") val imageUrl: String = "",
)

@Serializable
data class NowPlayingStateDto(
    @SerialName("user_key") val userKey: String = "",
    @SerialName("song_id") val songId: String = "",
    @SerialName("position_sec") val positionSec: Int = 0,
    val song: SongDto? = null,
    val queue: List<SongDto> = emptyList(),
)

@Serializable
data class StatFacetDto(
    val name: String = "",
    val count: Long = 0L,
)

@Serializable
data class AnalyticsDto(
    @SerialName("total_plays") val totalPlays: Long = 0L,
    @SerialName("total_completed") val totalCompleted: Long = 0L,
    @SerialName("total_likes") val totalLikes: Long = 0L,
    @SerialName("listening_minutes") val listeningMinutes: Long = 0L,
    @SerialName("top_artists") val topArtists: List<StatFacetDto> = emptyList(),
    @SerialName("top_languages") val topLanguages: List<StatFacetDto> = emptyList(),
)

@Serializable
data class OnboardingArtistOptionDto(
    val id: String = "",
    val name: String = "",
    @SerialName("image_url") val imageUrl: String = "",
    val language: String = "",
    val subtitle: String = "",
    val reason: String = "",
)

@Serializable
data class OnboardingCatalogDto(
    val artists: List<OnboardingArtistOptionDto> = emptyList(),
    val languages: List<String> = emptyList(),
)

@Serializable
data class OnboardingStateDto(
    val completed: Boolean = false,
    val skipped: Boolean = false,
    val languages: List<String> = emptyList(),
    val artists: List<OnboardingArtistOptionDto> = emptyList(),
)

@Serializable
data class HomeFeedDto(
    val greeting: String = "",
    @SerialName("continue_listening") val continueListening: NowPlayingStateDto? = null,
    @SerialName("jump_back_in") val jumpBackIn: List<SongDto> = emptyList(),
    @SerialName("daily_mixes") val dailyMixes: List<PersonalizedMixDto> = emptyList(),
    val trending: List<SongDto> = emptyList(),
    val charts: List<PlaylistItemDto> = emptyList(),
    val playlists: List<PlaylistItemDto> = emptyList(),
    val albums: List<AlbumDto> = emptyList(),
    @SerialName("liked_count") val likedCount: Int = 0,
    val following: List<FollowedArtistDto> = emptyList(),
    val stats: AnalyticsDto = AnalyticsDto(),
    @SerialName("needs_onboarding") val needsOnboarding: Boolean = false,
    @SerialName("onboarding_languages") val onboardingLanguages: List<String> = emptyList(),
)

@Serializable
data class LikeToggleResultDto(
    val liked: Boolean = false,
    @SerialName("song_id") val songId: String = "",
)

@Serializable
data class FollowToggleResultDto(
    val following: Boolean = false,
)

@Serializable
data class OnboardingSaveResponseDto(
    val saved: Boolean = false,
    val state: OnboardingStateDto? = null,
)

@Serializable
data class MusicEventRequest(
    @SerialName("session_id") val sessionId: String,
    @SerialName("song_id") val songId: String,
    @SerialName("event_type") val eventType: String,
    @SerialName("position_sec") val positionSec: Int,
    val song: SongDto? = null,
)

@Serializable
data class MusicOfflineTrackRecord(
    val song: SongDto,
    @SerialName("local_path") val localPath: String,
    @SerialName("size_bytes") val sizeBytes: Long = 0L,
    @SerialName("saved_at_ms") val savedAtMs: Long = System.currentTimeMillis(),
)

@Serializable
data class MusicResumeSnapshot(
    @SerialName("song_id") val songId: String = "",
    @SerialName("position_sec") val positionSec: Int = 0,
    @SerialName("context_label") val contextLabel: String = "Aurora Radio",
    val song: SongDto? = null,
    val queue: List<SongDto> = emptyList(),
    @SerialName("updated_at_ms") val updatedAtMs: Long = 0L,
)

fun upgradeSaavnImageOrMediaHttps(raw: String): String {
    val s = raw.trim()
    if (s.startsWith("http://", ignoreCase = true) &&
        (s.contains("saavncdn.com", ignoreCase = true) || s.contains("jiosaavn.com", ignoreCase = true))
    ) {
        return "https://" + s.substring(7)
    }
    return s
}

fun pickBestImageUrl(images: List<ImageUrlDto>): String {
    if (images.isEmpty()) return ""
    val preferred = images.lastOrNull { it.url.isNotBlank() }?.url.orEmpty()
    return upgradeSaavnImageOrMediaHttps(preferred)
}

object LrcParser {
    private val lineRegex = Regex("""\[(\d{1,3}):(\d{2})(?:\.(\d{1,3}))?](.*)""")

    fun parse(lrcText: String): List<LyricLineDto> {
        if (lrcText.isBlank()) return emptyList()
        val parsed = ArrayList<LyricLineDto>()
        for (rawLine in lrcText.lineSequence()) {
            val trimmed = rawLine.trim()
            if (trimmed.isEmpty()) continue
            val m = lineRegex.find(trimmed) ?: continue
            val min = m.groupValues[1].toLongOrNull() ?: continue
            val sec = m.groupValues[2].toLongOrNull() ?: continue
            val fracRaw = m.groupValues[3]
            val fracMs = when (fracRaw.length) {
                0 -> 0L
                1 -> (fracRaw.toLongOrNull() ?: 0L) * 100L
                2 -> (fracRaw.toLongOrNull() ?: 0L) * 10L
                else -> fracRaw.take(3).toLongOrNull() ?: 0L
            }
            val lyricText = m.groupValues[4].trim()
            if (lyricText.isEmpty()) continue
            parsed.add(
                LyricLineDto(
                    timeMs = min * 60_000L + sec * 1_000L + fracMs,
                    text = lyricText,
                ),
            )
        }
        return parsed.sortedBy { it.timeMs }
    }

    fun findActiveIndex(lines: List<LyricLineDto>, positionMs: Long): Int {
        if (lines.isEmpty() || positionMs < 0L) return -1
        var lo = 0
        var hi = lines.lastIndex
        var ans = -1
        while (lo <= hi) {
            val mid = (lo + hi) ushr 1
            if (lines[mid].timeMs <= positionMs) {
                ans = mid
                lo = mid + 1
            } else {
                hi = mid - 1
            }
        }
        return ans
    }
}
