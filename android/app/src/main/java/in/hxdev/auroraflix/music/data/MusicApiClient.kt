package `in`.hxdev.auroraflix.music.data

import `in`.hxdev.auroraflix.data.remote.AuroraApiClient
import `in`.hxdev.auroraflix.data.remote.UnauthorizedException
import `in`.hxdev.auroraflix.music.model.AlbumDto
import `in`.hxdev.auroraflix.music.model.AnalyticsDto
import `in`.hxdev.auroraflix.music.model.ArtistDto
import `in`.hxdev.auroraflix.music.model.BlockedEntityDto
import `in`.hxdev.auroraflix.music.model.FollowToggleResultDto
import `in`.hxdev.auroraflix.music.model.FollowedArtistDto
import `in`.hxdev.auroraflix.music.model.HomeFeedDto
import `in`.hxdev.auroraflix.music.model.LikeToggleResultDto
import `in`.hxdev.auroraflix.music.model.LyricsResultDto
import `in`.hxdev.auroraflix.music.model.MusicEnvelope
import `in`.hxdev.auroraflix.music.model.MusicEventRequest
import `in`.hxdev.auroraflix.music.model.NowPlayingStateDto
import `in`.hxdev.auroraflix.music.model.OnboardingArtistOptionDto
import `in`.hxdev.auroraflix.music.model.OnboardingCatalogDto
import `in`.hxdev.auroraflix.music.model.OnboardingSaveResponseDto
import `in`.hxdev.auroraflix.music.model.OnboardingStateDto
import `in`.hxdev.auroraflix.music.model.PlaylistItemDto
import `in`.hxdev.auroraflix.music.model.SearchAllResultDto
import `in`.hxdev.auroraflix.music.model.SearchSongsResultDto
import `in`.hxdev.auroraflix.music.model.SongDto
import `in`.hxdev.auroraflix.music.model.UserPlaylistDto
import java.io.IOException
import java.net.URLEncoder
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

@Serializable
private data class GenericMusicErr(
    val ok: Boolean = false,
    val error: String? = null,
)

@Serializable
private data class ToggleLikeBody(
    @SerialName("song_id") val songId: String,
    val song: SongDto? = null,
)

@Serializable
private data class FollowArtistBody(
    @SerialName("artist_id") val artistId: String,
    @SerialName("artist_name") val artistName: String,
    @SerialName("image_url") val imageUrl: String,
)

@Serializable
private data class BlockEntityBody(
    @SerialName("entity_type") val entityType: String,
    @SerialName("entity_id") val entityId: String,
    val label: String,
)

@Serializable
private data class PlaylistWriteBody(
    val name: String,
    val description: String = "",
)

@Serializable
private data class AddPlaylistSongBody(
    @SerialName("song_id") val songId: String,
    val song: SongDto? = null,
)

@Serializable
private data class ReorderPlaylistBody(
    @SerialName("song_ids") val songIds: List<String>,
)

@Serializable
private data class SaveNowPlayingBody(
    @SerialName("song_id") val songId: String,
    @SerialName("position_sec") val positionSec: Int,
    val song: SongDto? = null,
    val queue: List<SongDto> = emptyList(),
)

@Serializable
private data class SaveOnboardingBody(
    val skipped: Boolean,
    val languages: List<String>,
    val artists: List<OnboardingArtistOptionDto>,
)

class MusicApiClient(
    private val coreClient: AuroraApiClient,
) {
    private val json = Json {
        ignoreUnknownKeys = true
        coerceInputValues = true
        isLenient = true
    }
    private val jsonMediaType = "application/json; charset=utf-8".toMediaType()

    suspend fun getHome(): Result<HomeFeedDto> = call("GET", "/api/music/home")

    suspend fun searchAll(query: String, save: Boolean = false): Result<SearchAllResultDto> =
        call("GET", "/api/music/search?q=${enc(query.trim())}&save=${if (save) "1" else "0"}")

    suspend fun searchSongs(query: String, save: Boolean = false, limit: Int = 24): Result<SearchSongsResultDto> =
        call("GET", "/api/music/search/songs?q=${enc(query.trim())}&save=${if (save) "1" else "0"}&limit=$limit")

    suspend fun getRadioNext(
        songId: String,
        mode: String = "radio",
        excludeIds: List<String> = emptyList(),
        limit: Int = 12,
    ): Result<List<SongDto>> {
        val qs = buildString {
            append("?song_id=").append(enc(songId))
            append("&limit=").append(limit.coerceIn(1, 15))
            if (mode.isNotBlank()) append("&mode=").append(enc(mode))
            val cleanExclude = excludeIds.filter { it.isNotBlank() }.distinct().take(80)
            if (cleanExclude.isNotEmpty()) {
                append("&exclude_ids=").append(enc(cleanExclude.joinToString(",")))
            }
        }
        return call("GET", "/api/music/radio/next$qs")
    }

    suspend fun getSong(songId: String): Result<SongDto> =
        call("GET", "/api/music/songs/${enc(songId)}")

    suspend fun getLyrics(songId: String): Result<LyricsResultDto> =
        call("GET", "/api/music/songs/${enc(songId)}/lyrics")

    suspend fun getAlbum(albumId: String): Result<AlbumDto> =
        call("GET", "/api/music/albums/${enc(albumId)}")

    suspend fun getArtist(artistId: String): Result<ArtistDto> =
        call("GET", "/api/music/artists/${enc(artistId)}")

    suspend fun getCatalogPlaylist(playlistId: String): Result<PlaylistItemDto> =
        call("GET", "/api/music/playlists/${enc(playlistId)}?limit=50")

    suspend fun getLikes(): Result<List<SongDto>> =
        call("GET", "/api/music/library/likes?limit=100")

    suspend fun toggleLike(song: SongDto): Result<LikeToggleResultDto> =
        call(
            method = "POST",
            path = "/api/music/library/likes",
            bodyJson = json.encodeToString(ToggleLikeBody(songId = song.id, song = song)),
        )

    suspend fun getHistory(): Result<List<SongDto>> =
        call("GET", "/api/music/library/history?limit=40")

    suspend fun getPlaylists(): Result<List<UserPlaylistDto>> =
        call("GET", "/api/music/library/playlists")

    suspend fun getUserPlaylist(id: Long): Result<UserPlaylistDto> =
        call("GET", "/api/music/library/playlists/$id")

    suspend fun createPlaylist(name: String, description: String = ""): Result<UserPlaylistDto> =
        call(
            method = "POST",
            path = "/api/music/library/playlists",
            bodyJson = json.encodeToString(PlaylistWriteBody(name = name.trim(), description = description.trim())),
        )

    suspend fun updatePlaylist(id: Long, name: String, description: String = ""): Result<UserPlaylistDto> =
        call(
            method = "PUT",
            path = "/api/music/library/playlists/$id",
            bodyJson = json.encodeToString(PlaylistWriteBody(name = name.trim(), description = description.trim())),
        )

    suspend fun deletePlaylist(id: Long): Result<Unit> =
        call<kotlinx.serialization.json.JsonElement>("DELETE", "/api/music/library/playlists/$id").map { }

    suspend fun addSongToPlaylist(playlistId: Long, song: SongDto): Result<Unit> =
        call<kotlinx.serialization.json.JsonElement>(
            method = "POST",
            path = "/api/music/library/playlists/$playlistId/songs",
            bodyJson = json.encodeToString(AddPlaylistSongBody(songId = song.id, song = song)),
        ).map { }

    suspend fun removeSongFromPlaylist(playlistId: Long, songId: String): Result<Unit> =
        call<kotlinx.serialization.json.JsonElement>(
            method = "DELETE",
            path = "/api/music/library/playlists/$playlistId/songs/${enc(songId)}",
        ).map { }

    suspend fun reorderPlaylist(playlistId: Long, songIds: List<String>): Result<Unit> =
        call<kotlinx.serialization.json.JsonElement>(
            method = "PUT",
            path = "/api/music/library/playlists/$playlistId/reorder",
            bodyJson = json.encodeToString(ReorderPlaylistBody(songIds)),
        ).map { }

    suspend fun getFollowing(): Result<List<FollowedArtistDto>> =
        call("GET", "/api/music/library/following")

    suspend fun followArtist(id: String, name: String, imageUrl: String): Result<FollowToggleResultDto> =
        call(
            method = "POST",
            path = "/api/music/library/following",
            bodyJson = json.encodeToString(FollowArtistBody(id, name, imageUrl)),
        )

    suspend fun unfollowArtist(artistId: String): Result<FollowToggleResultDto> =
        call("DELETE", "/api/music/library/following/${enc(artistId)}")

    suspend fun getBlocked(): Result<List<BlockedEntityDto>> =
        call("GET", "/api/music/library/blocked")

    suspend fun blockEntity(entityType: String, entityId: String, label: String): Result<Unit> =
        call<kotlinx.serialization.json.JsonElement>(
            method = "POST",
            path = "/api/music/library/blocked",
            bodyJson = json.encodeToString(BlockEntityBody(entityType, entityId, label)),
        ).map { }

    suspend fun unblockEntity(entityType: String, entityId: String): Result<Unit> =
        call<kotlinx.serialization.json.JsonElement>(
            method = "DELETE",
            path = "/api/music/library/blocked?entity_type=${enc(entityType)}&entity_id=${enc(entityId)}",
        ).map { }

    suspend fun getSearchHistory(): Result<List<String>> =
        call("GET", "/api/music/library/search-history")

    suspend fun deleteSearchHistory(query: String = ""): Result<Unit> {
        val qs = if (query.isBlank()) "" else "?q=${enc(query.trim())}"
        return call<kotlinx.serialization.json.JsonElement>("DELETE", "/api/music/library/search-history$qs").map { }
    }

    suspend fun getAnalytics(days: Int = 30): Result<AnalyticsDto> =
        call("GET", "/api/music/analytics?days=${days.coerceIn(1, 365)}")

    suspend fun getNowPlaying(): Result<NowPlayingStateDto?> =
        callNullable("GET", "/api/music/library/now-playing")

    suspend fun saveNowPlaying(song: SongDto, positionSec: Int, queue: List<SongDto>): Result<Unit> =
        call<kotlinx.serialization.json.JsonElement>(
            method = "POST",
            path = "/api/music/library/now-playing",
            bodyJson = json.encodeToString(
                SaveNowPlayingBody(
                    songId = song.id,
                    positionSec = positionSec.coerceAtLeast(0),
                    song = song,
                    queue = queue.take(30),
                ),
            ),
        ).map { }

    suspend fun recordEvent(
        sessionId: String,
        songId: String,
        eventType: String,
        positionSec: Int,
        song: SongDto? = null,
    ): Result<Unit> =
        call<kotlinx.serialization.json.JsonElement>(
            method = "POST",
            path = "/api/music/events",
            bodyJson = json.encodeToString(
                MusicEventRequest(
                    sessionId = sessionId,
                    songId = songId,
                    eventType = eventType,
                    positionSec = positionSec.coerceAtLeast(0),
                    song = song,
                ),
            ),
        ).map { }

    suspend fun getOnboarding(): Result<OnboardingStateDto> =
        call("GET", "/api/music/onboarding")

    suspend fun getOnboardingCatalog(
        languages: List<String>,
        query: String = "",
        seedArtistIds: List<String> = emptyList(),
    ): Result<OnboardingCatalogDto> {
        val qs = buildString {
            val parts = ArrayList<String>()
            if (languages.isNotEmpty()) parts += "langs=${enc(languages.joinToString(","))}"
            if (query.isNotBlank()) parts += "q=${enc(query.trim())}"
            if (seedArtistIds.isNotEmpty()) parts += "seed_artist_ids=${enc(seedArtistIds.joinToString(","))}"
            if (parts.isNotEmpty()) {
                append("?").append(parts.joinToString("&"))
            }
        }
        return call("GET", "/api/music/onboarding/catalog$qs")
    }

    suspend fun saveOnboarding(
        skipped: Boolean,
        languages: List<String>,
        artists: List<OnboardingArtistOptionDto>,
    ): Result<OnboardingSaveResponseDto> =
        call(
            method = "POST",
            path = "/api/music/onboarding",
            bodyJson = json.encodeToString(SaveOnboardingBody(skipped, languages, artists)),
        )

    private suspend inline fun <reified T> call(
        method: String,
        path: String,
        bodyJson: String? = null,
    ): Result<T> = withContext(Dispatchers.IO) {
        runCatching {
            val sess = coreClient.activeSessionOrThrow()
            val builder = Request.Builder()
                .url("${sess.serverUrl}$path")
                .header("Authorization", "Bearer ${sess.token}")
            val pid = coreClient.currentProfileId()
            if (pid > 0L) {
                builder.header("X-Profile-Id", pid.toString())
            }
            val body = bodyJson?.toRequestBody(jsonMediaType)
            when (method) {
                "POST" -> builder.post(body ?: "".toRequestBody(jsonMediaType))
                "PUT" -> builder.put(body ?: "".toRequestBody(jsonMediaType))
                "DELETE" -> if (body != null) builder.delete(body) else builder.delete()
                else -> builder.get()
            }
            coreClient.apiClient.newCall(builder.build()).execute().use { resp ->
                val raw = resp.body?.string().orEmpty()
                if (resp.code == 401) {
                    coreClient.notifySessionUnauthorized()
                    throw UnauthorizedException()
                }
                if (!resp.isSuccessful) {
                    val err = runCatching { json.decodeFromString<GenericMusicErr>(raw) }.getOrNull()
                    throw IOException(err?.error ?: "HTTP ${resp.code}")
                }
                val env = json.decodeFromString<MusicEnvelope<T>>(raw)
                if (!env.ok) {
                    throw IOException(env.error ?: "Music request failed")
                }
                env.data ?: throw IOException("Empty response payload")
            }
        }
    }

    private suspend inline fun <reified T> callNullable(
        method: String,
        path: String,
    ): Result<T?> = withContext(Dispatchers.IO) {
        runCatching {
            val sess = coreClient.activeSessionOrThrow()
            val builder = Request.Builder()
                .url("${sess.serverUrl}$path")
                .header("Authorization", "Bearer ${sess.token}")
            val pid = coreClient.currentProfileId()
            if (pid > 0L) {
                builder.header("X-Profile-Id", pid.toString())
            }
            coreClient.apiClient.newCall(builder.get().build()).execute().use { resp ->
                val raw = resp.body?.string().orEmpty()
                if (resp.code == 401) {
                    coreClient.notifySessionUnauthorized()
                    throw UnauthorizedException()
                }
                if (!resp.isSuccessful) {
                    val err = runCatching { json.decodeFromString<GenericMusicErr>(raw) }.getOrNull()
                    throw IOException(err?.error ?: "HTTP ${resp.code}")
                }
                val env = json.decodeFromString<MusicEnvelope<T>>(raw)
                if (!env.ok) {
                    throw IOException(env.error ?: "Music request failed")
                }
                env.data
            }
        }
    }

    private fun enc(v: String): String = URLEncoder.encode(v, "UTF-8")
}
