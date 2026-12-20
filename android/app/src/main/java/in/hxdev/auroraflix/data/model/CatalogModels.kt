package `in`.hxdev.auroraflix.data.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class LoginRequest(
    val username: String = "",
    val password: String,
)

@Serializable
data class RegisterRequest(
    val username: String,
    @SerialName("display_name") val displayName: String = "",
    val password: String,
)

@Serializable
data class AppInfoResponse(
    val ok: Boolean = false,
    @SerialName("brand_name") val brandName: String = "AuroraPlay",
    @SerialName("live_tv_enabled") val liveTvEnabled: Boolean = true,
    @SerialName("music_enabled") val musicEnabled: Boolean = true,
    @SerialName("signup_enabled") val signupEnabled: Boolean = true,
    @SerialName("app_version") val appVersion: String = "",
    @SerialName("apk_download_url") val apkDownloadUrl: String = "",
    @SerialName("apk_size") val apkSize: Long = 0L,
    @SerialName("apk_sha256") val apkSha256: String = "",
    @SerialName("release_notes") val releaseNotes: String = "",
)

@Serializable
data class LoginResponse(
    val ok: Boolean = false,
    val token: String = "",
    val user: String = "",
    @SerialName("display_name") val displayName: String = "",
    val role: String = "viewer",
    @SerialName("brand_name") val brandName: String = "AuroraPlay",
    val error: String? = null,
)

@Serializable
data class CatalogTitleDto(
    val id: Long,
    @SerialName("canonical_key") val canonicalKey: String = "",
    @SerialName("media_type") val mediaType: String = "movie",
    val title: String = "",
    @SerialName("original_title") val originalTitle: String = "",
    val year: Int = 0,
    val overview: String = "",
    val rating: Double = 0.0,
    val genres: String = "",
    @SerialName("tmdb_id") val tmdbId: Long = 0,
    @SerialName("poster_url") val posterUrl: String = "",
    @SerialName("backdrop_url") val backdropUrl: String = "",
    @SerialName("thumb_url") val thumbUrl: String = "",
    @SerialName("thumb_msg_id") val thumbMsgId: Int = 0,
    @SerialName("runtime_sec") val runtimeSec: Int = 0,
    @SerialName("file_count") val fileCount: Int = 0,
    @SerialName("episode_count") val episodeCount: Int = 0,
    @SerialName("best_msg_id") val bestMsgId: Int = 0,
    @SerialName("best_file_name") val bestFileName: String = "",
    @SerialName("best_quality_label") val bestQualityLabel: String = "",
    @SerialName("best_size") val bestSize: Long = 0,
    @SerialName("best_stream_url") val bestStreamUrl: String = "",
    @SerialName("best_download_url") val bestDownloadUrl: String = "",
    @SerialName("resume_msg_id") val resumeMsgId: Int = 0,
    @SerialName("resume_position_ms") val resumePositionMs: Long = 0,
    @SerialName("resume_duration_ms") val resumeDurationMs: Long = 0,
    @SerialName("in_my_list") val inMyList: Boolean = false,
) {
    fun artworkPoster(): String = posterUrl.ifBlank { thumbUrl.ifBlank { backdropUrl } }
    fun artworkBackdrop(): String = backdropUrl.ifBlank { posterUrl.ifBlank { thumbUrl } }
    fun genreList(): List<String> = genres.split(",").map { it.trim() }.filter { it.isNotEmpty() }
    fun progressFraction(): Float {
        if (resumePositionMs <= 0L || resumeDurationMs <= 0L) return 0f
        return (resumePositionMs.toFloat() / resumeDurationMs.toFloat()).coerceIn(0f, 1f)
    }
}

@Serializable
data class CatalogFileDto(
    @SerialName("msg_id") val msgId: Int,
    @SerialName("title_id") val titleId: Long = 0,
    @SerialName("file_name") val fileName: String = "",
    val size: Long = 0,
    @SerialName("mime_type") val mimeType: String = "",
    @SerialName("duration_sec") val durationSec: Int = 0,
    val width: Int = 0,
    val height: Int = 0,
    val resolution: String = "",
    @SerialName("quality_label") val qualityLabel: String = "",
    @SerialName("quality_score") val qualityScore: Int = 0,
    val season: Int = 0,
    val episode: Int = 0,
    @SerialName("stream_url") val streamUrl: String = "",
    @SerialName("download_url") val downloadUrl: String = "",
    @SerialName("watch_url") val watchUrl: String = "",
    @SerialName("thumb_url") val thumbUrl: String = "",
)

@Serializable
data class WatchProgressDto(
    @SerialName("user_key") val userKey: String = "",
    @SerialName("title_id") val titleId: Long = 0,
    @SerialName("msg_id") val msgId: Int = 0,
    @SerialName("position_ms") val positionMs: Long = 0,
    @SerialName("duration_ms") val durationMs: Long = 0,
)

@Serializable
data class CatalogHomeDto(
    @SerialName("brand_name") val brandName: String = "AuroraPlay",
    @SerialName("live_tv_enabled") val liveTvEnabled: Boolean = true,
    @SerialName("cluster_workers") val clusterWorkers: Int = 1,
    @SerialName("cluster_nodes") val clusterNodes: List<String> = emptyList(),
    @SerialName("mirror_urls") val mirrorUrls: List<String> = emptyList(),
    @SerialName("stream_tier1_urls") val streamTier1Urls: List<String> = emptyList(),
    @SerialName("stream_overflow_urls") val streamOverflowUrls: List<String> = emptyList(),
    val featured: CatalogTitleDto? = null,
    @SerialName("continue_watching") val continueWatching: List<CatalogTitleDto> = emptyList(),
    @SerialName("my_list") val myList: List<CatalogTitleDto> = emptyList(),
    @SerialName("recently_added") val recentlyAdded: List<CatalogTitleDto> = emptyList(),
    val movies: List<CatalogTitleDto> = emptyList(),
    val series: List<CatalogTitleDto> = emptyList(),
    val genres: List<String> = emptyList(),
)

@Serializable
data class CatalogSearchResponse(
    val items: List<CatalogTitleDto> = emptyList(),
    val total: Int = 0,
)

@Serializable
data class CatalogSubtitleDto(
    @SerialName("msg_id") val msgId: Int = 0,
    val language: String = "und",
    @SerialName("file_name") val fileName: String = "",
    val season: Int = 0,
    val episode: Int = 0,
    @SerialName("stream_url") val streamUrl: String = "",
)

@Serializable
data class CastMemberDto(
    val id: Long = 0,
    val name: String = "",
    val character: String = "",
    @SerialName("profile_url") val profileUrl: String = "",
)

@Serializable
data class CatalogEpisodeGroupDto(
    val season: Int = 1,
    val episode: Int = 1,
    val name: String = "",
    val overview: String = "",
    @SerialName("air_date") val airDate: String = "",
    @SerialName("still_url") val stillUrl: String = "",
    @SerialName("runtime_sec") val runtimeSec: Int = 0,
    @SerialName("resume_position_ms") val resumePositionMs: Long = 0,
    @SerialName("resume_duration_ms") val resumeDurationMs: Long = 0,
    val completed: Boolean = false,
    @SerialName("best_file") val bestFile: CatalogFileDto? = null,
    val editions: List<CatalogFileDto> = emptyList(),
) {
    fun progressFraction(): Float {
        if (completed) return 1f
        if (resumePositionMs <= 0L || resumeDurationMs <= 0L) return 0f
        return (resumePositionMs.toFloat() / resumeDurationMs.toFloat()).coerceIn(0f, 1f)
    }
}

@Serializable
data class CatalogSeasonDto(
    val season: Int = 1,
    val episodes: List<CatalogEpisodeGroupDto> = emptyList(),
)

@Serializable
data class CatalogTitleDetailDto(
    val title: CatalogTitleDto,
    val files: List<CatalogFileDto> = emptyList(),
    val seasons: List<CatalogSeasonDto> = emptyList(),
    val subtitles: List<CatalogSubtitleDto> = emptyList(),
    val cast: List<CastMemberDto> = emptyList(),
    @SerialName("trailer_url") val trailerUrl: String = "",
    @SerialName("similar_titles") val similarTitles: List<CatalogTitleDto> = emptyList(),
    val progress: WatchProgressDto? = null,
)

@Serializable
data class UserProfileDto(
    val id: Long = 0,
    @SerialName("owner_user_key") val ownerUserKey: String = "",
    val name: String = "Main",
    @SerialName("avatar_id") val avatarId: String = "gold_crown",
    @SerialName("has_pin") val hasPin: Boolean = false,
    @SerialName("is_kids") val isKids: Boolean = false,
    @SerialName("is_default") val isDefault: Boolean = false,
)

@Serializable
data class ProfilesListResponse(
    val profiles: List<UserProfileDto> = emptyList(),
    @SerialName("can_change_password") val canChangePassword: Boolean = false,
)

@Serializable
data class ProfileMutationResponse(
    val ok: Boolean = false,
    val profile: UserProfileDto? = null,
    val error: String? = null,
)

@Serializable
data class CreateProfileRequest(
    val name: String,
    @SerialName("avatar_id") val avatarId: String = "amber_star",
    val pin: String = "",
    @SerialName("is_kids") val isKids: Boolean = false,
)

@Serializable
data class UpdateProfileRequest(
    val name: String? = null,
    @SerialName("avatar_id") val avatarId: String? = null,
    val pin: String? = null,
    @SerialName("clear_pin") val clearPin: Boolean = false,
    @SerialName("is_kids") val isKids: Boolean? = null,
)

@Serializable
data class VerifyPinRequest(
    val pin: String,
)

@Serializable
data class ChangePasswordRequest(
    @SerialName("current_password") val currentPassword: String,
    @SerialName("new_password") val newPassword: String,
)

@Serializable
data class WatchlistResponse(
    val ok: Boolean = false,
    @SerialName("in_my_list") val inMyList: Boolean = false,
    val error: String? = null,
)

@Serializable
data class ProgressRequest(
    @SerialName("title_id") val titleId: Long,
    @SerialName("msg_id") val msgId: Int,
    @SerialName("position_ms") val positionMs: Long,
    @SerialName("duration_ms") val durationMs: Long,
)

@Serializable
data class SyncSummaryDto(
    val scanned: Int = 0,
    val indexed: Int = 0,
    val duplicates: Int = 0,
    val deleted: Int = 0,
    @SerialName("max_msg_id") val maxMsgId: Int = 0,
)

@Serializable
data class SyncResponse(
    val ok: Boolean = false,
    val summary: SyncSummaryDto? = null,
    val error: String? = null,
)

@Serializable
data class LiveStreamDto(
    val url: String = "",
    @SerialName("feed_id") val feedId: String = "",
    val title: String = "",
    val quality: String = "",
    val labels: List<String> = emptyList(),
    @SerialName("user_agent") val userAgent: String = "",
    val referrer: String = "",
    val languages: List<String> = emptyList(),
    @SerialName("health_status") val healthStatus: String = "unknown",
    @SerialName("latency_ms") val latencyMs: Int = 0,
)

@Serializable
data class LiveEpgProgramDto(
    @SerialName("channel_id") val channelId: String = "",
    val title: String = "",
    val description: String = "",
    val category: String = "",
    @SerialName("start_time") val startTime: String = "",
    @SerialName("end_time") val endTime: String = "",
)

@Serializable
data class LiveEpgResponseDto(
    val enabled: Boolean = true,
    @SerialName("channel_id") val channelId: String = "",
    @SerialName("now_showing") val nowShowing: LiveEpgProgramDto? = null,
    @SerialName("up_next") val upNext: LiveEpgProgramDto? = null,
    val programs: List<LiveEpgProgramDto> = emptyList(),
)

@Serializable
data class LiveChannelDto(
    @SerialName("channel_id") val channelId: String = "",
    val name: String = "",
    @SerialName("country_code") val countryCode: String = "",
    @SerialName("country_name") val countryName: String = "",
    @SerialName("country_flag") val countryFlag: String = "",
    val categories: List<String> = emptyList(),
    val languages: List<String> = emptyList(),
    @SerialName("logo_url") val logoUrl: String = "",
    val network: String = "",
    val website: String = "",
    @SerialName("is_kids_safe") val isKidsSafe: Boolean = false,
    @SerialName("is_geo_blocked") val isGeoBlocked: Boolean = false,
    @SerialName("stream_count") val streamCount: Int = 0,
    @SerialName("alive_stream_count") val aliveStreamCount: Int = 0,
    @SerialName("primary_quality") val primaryQuality: String = "",
    @SerialName("is_favorite") val isFavorite: Boolean = false,
    val source: String = "iptv_org",
    val streams: List<LiveStreamDto> = emptyList(),
    @SerialName("now_showing") val nowShowing: LiveEpgProgramDto? = null,
    @SerialName("up_next") val upNext: LiveEpgProgramDto? = null,
)

@Serializable
data class LiveCategoryFacetDto(
    val id: String = "",
    val name: String = "",
    val count: Int = 0,
)

@Serializable
data class LiveCountryFacetDto(
    val code: String = "",
    val name: String = "",
    val flag: String = "",
    val count: Int = 0,
)

@Serializable
data class LiveSyncStatusDto(
    @SerialName("last_sync_at") val lastSyncAt: String? = null,
    @SerialName("last_status") val lastStatus: String = "never",
    @SerialName("last_error") val lastError: String? = null,
    @SerialName("channel_count") val channelCount: Int = 0,
    @SerialName("stream_count") val streamCount: Int = 0,
)

@Serializable
data class LiveFiltersResponse(
    val enabled: Boolean = true,
    val categories: List<LiveCategoryFacetDto> = emptyList(),
    val countries: List<LiveCountryFacetDto> = emptyList(),
    val sync: LiveSyncStatusDto = LiveSyncStatusDto(),
    val syncing: Boolean = false,
)

@Serializable
data class LiveChannelsResponse(
    val enabled: Boolean = true,
    val items: List<LiveChannelDto> = emptyList(),
    val total: Int = 0,
    @SerialName("has_more") val hasMore: Boolean = false,
)

@Serializable
data class LiveFavoriteResponse(
    val ok: Boolean = false,
    @SerialName("channel_id") val channelId: String = "",
    @SerialName("is_favorite") val isFavorite: Boolean = false,
    val error: String? = null,
)

@Serializable
data class WatchPartyChatDto(
    @SerialName("sender_name") val senderName: String = "",
    @SerialName("client_id") val clientId: String = "",
    val action: String = "chat",
    val message: String = "",
    @SerialName("created_at") val createdAt: String = "",
)

@Serializable
data class WatchPartyRoomDto(
    val code: String = "",
    val title: String = "",
    @SerialName("title_id") val titleId: Long = 0,
    @SerialName("stream_url") val streamUrl: String = "",
    @SerialName("media_type") val mediaType: String = "movie",
    @SerialName("host_client_id") val hostClientId: String = "",
    @SerialName("position_ms") val positionMs: Long = 0,
    val playing: Boolean = false,
    val speed: Double = 1.0,
    @SerialName("member_count") val memberCount: Int = 1,
    @SerialName("updated_at") val updatedAt: String = "",
    val chat: List<WatchPartyChatDto> = emptyList(),
)

@Serializable
data class WatchPartyRoomResponse(
    val ok: Boolean = false,
    val room: WatchPartyRoomDto? = null,
    @SerialName("ws_url") val wsUrl: String = "",
    @SerialName("sse_url") val sseUrl: String = "",
    val error: String? = null,
)

@Serializable
data class WatchPartyEventDto(
    val type: String = "",
    val action: String = "",
    @SerialName("sender_client_id") val senderClientId: String = "",
    @SerialName("sender_name") val senderName: String = "",
    val message: String = "",
    val room: WatchPartyRoomDto? = null,
    val timestamp: String = "",
)

@Serializable
data class HandoffDeviceDto(
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("device_name") val deviceName: String = "",
    val platform: String = "",
    @SerialName("last_seen") val lastSeen: String = "",
)

@Serializable
data class HandoffEnvelopeDto(
    val id: String = "",
    @SerialName("source_device") val sourceDevice: String = "",
    @SerialName("target_device_id") val targetDeviceId: String = "",
    val kind: String = "video",
    val title: String = "",
    val subtitle: String = "",
    @SerialName("title_id") val titleId: Long = 0,
    @SerialName("msg_id") val msgId: Int = 0,
    @SerialName("channel_id") val channelId: Long = 0,
    @SerialName("song_id") val songId: String = "",
    @SerialName("live_channel_id") val liveChannelId: String = "",
    @SerialName("stream_url") val streamUrl: String = "",
    @SerialName("cover_url") val coverUrl: String = "",
    @SerialName("position_ms") val positionMs: Long = 0,
    @SerialName("queue_song_ids") val queueSongIds: List<String> = emptyList(),
    @SerialName("updated_at") val updatedAt: String = "",
)

@Serializable
data class HandoffStatusResponse(
    val ok: Boolean = false,
    val pending: HandoffEnvelopeDto? = null,
    val devices: List<HandoffDeviceDto> = emptyList(),
    val error: String? = null,
)

@Serializable
data class HandoffEventDto(
    val type: String = "",
    val pending: HandoffEnvelopeDto? = null,
    val devices: List<HandoffDeviceDto> = emptyList(),
    val timestamp: String = "",
)
