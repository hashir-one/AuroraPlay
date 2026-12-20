package `in`.hxdev.auroraflix.data.remote

import android.net.Uri
import `in`.hxdev.auroraflix.BuildConfig
import `in`.hxdev.auroraflix.data.local.AuthStorage
import `in`.hxdev.auroraflix.data.local.StoredSession
import `in`.hxdev.auroraflix.data.local.UserPreferences
import `in`.hxdev.auroraflix.data.model.AppInfoResponse
import `in`.hxdev.auroraflix.data.model.CatalogHomeDto
import `in`.hxdev.auroraflix.data.model.CatalogSearchResponse
import `in`.hxdev.auroraflix.data.model.CatalogTitleDetailDto
import `in`.hxdev.auroraflix.data.model.ChangePasswordRequest
import `in`.hxdev.auroraflix.data.model.CreateProfileRequest
import `in`.hxdev.auroraflix.data.model.HandoffEnvelopeDto
import `in`.hxdev.auroraflix.data.model.HandoffStatusResponse
import `in`.hxdev.auroraflix.data.model.LiveChannelsResponse
import `in`.hxdev.auroraflix.data.model.LiveEpgResponseDto
import `in`.hxdev.auroraflix.data.model.LiveFavoriteResponse
import `in`.hxdev.auroraflix.data.model.LiveFiltersResponse
import `in`.hxdev.auroraflix.data.model.LoginRequest
import `in`.hxdev.auroraflix.data.model.LoginResponse
import `in`.hxdev.auroraflix.data.model.ProfileMutationResponse
import `in`.hxdev.auroraflix.data.model.ProfilesListResponse
import `in`.hxdev.auroraflix.data.model.ProgressRequest
import `in`.hxdev.auroraflix.data.model.RegisterRequest
import `in`.hxdev.auroraflix.data.model.SyncResponse
import `in`.hxdev.auroraflix.data.model.UpdateProfileRequest
import `in`.hxdev.auroraflix.data.model.UserProfileDto
import `in`.hxdev.auroraflix.data.model.VerifyPinRequest
import `in`.hxdev.auroraflix.data.model.WatchPartyRoomResponse
import `in`.hxdev.auroraflix.data.model.WatchlistResponse
import okhttp3.Call
import okhttp3.Callback
import okhttp3.Response
import org.json.JSONArray
import org.json.JSONObject
import `in`.hxdev.auroraflix.util.normalizeServerUrl
import java.io.IOException
import java.net.URLEncoder
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import okhttp3.ConnectionPool
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

class UnauthorizedException : IOException("Session expired or invalid")

@Serializable
private data class GenericOkResponse(
    val ok: Boolean = false,
    val error: String? = null,
)

class AuroraApiClient(
    private val authStorage: AuthStorage,
    private val userPreferences: UserPreferences,
    private val onUnauthorized: () -> Unit,
    private val onMirrorsDiscovered: ((tier1: List<String>, overflow: List<String>) -> Unit)? = null,
) {
    val json: Json = Json {
        ignoreUnknownKeys = true
        coerceInputValues = true
    }

    val apiClient: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(12, TimeUnit.SECONDS)
        .readTimeout(45, TimeUnit.SECONDS)
        .writeTimeout(20, TimeUnit.SECONDS)
        .followRedirects(true)
        .followSslRedirects(true)
        .build()

    // Dedicated high-concurrency pooling client for Media3 multi-stream chunks + worker hedging
    val streamClient: OkHttpClient = OkHttpClient.Builder()
        .dispatcher(
            okhttp3.Dispatcher().apply {
                maxRequests = 16
                maxRequestsPerHost = 8
            }
        )
        .connectionPool(ConnectionPool(12, 2, TimeUnit.MINUTES))
        .connectTimeout(8, TimeUnit.SECONDS)
        .readTimeout(12, TimeUnit.SECONDS)
        .callTimeout(18, TimeUnit.SECONDS)
        .followRedirects(true)
        .followSslRedirects(true)
        .retryOnConnectionFailure(true)
        .addInterceptor { chain ->
            val orig = chain.request()
            val req = if (orig.header("User-Agent") == null) {
                orig.newBuilder()
                    .header(
                        "User-Agent",
                        "Mozilla/5.0 (Linux; Android 14; Mobile) AppleWebKit/537.36 (KHTML, like Gecko) AuroraPlay/${BuildConfig.VERSION_NAME} Chrome/124.0.0.0 Mobile Safari/537.36",
                    )
                    .build()
            } else {
                orig
            }
            chain.proceed(req)
        }
        .build()

    // Dedicated direct CDN client for Live TV HLS/DASH playback (bypasses cluster interceptor)
    val liveOkHttpClient: OkHttpClient = OkHttpClient.Builder()
        .connectionPool(ConnectionPool(10, 2, TimeUnit.MINUTES))
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(20, TimeUnit.SECONDS)
        .followRedirects(true)
        .followSslRedirects(true)
        .retryOnConnectionFailure(true)
        .build()

    private val jsonMediaType = "application/json; charset=utf-8".toMediaType()

    fun activeServerUrl(): String =
        (authStorage.load()?.serverUrl ?: authStorage.lastServerUrl()).trimEnd('/')

    suspend fun getAppInfo(serverUrlOverride: String? = null): Result<AppInfoResponse> =
        withContext(Dispatchers.IO) {
            runCatching {
                val base = (serverUrlOverride ?: activeServerUrl()).let { normalizeServerUrl(it) }.trimEnd('/')
                val req = Request.Builder()
                    .url("$base/api/app/info")
                    .header("Cache-Control", "no-cache")
                    .get()
                    .build()
                apiClient.newCall(req).execute().use { resp ->
                    if (!resp.isSuccessful) throw IOException("HTTP ${resp.code}")
                    val raw = resp.body?.string().orEmpty()
                    json.decodeFromString<AppInfoResponse>(raw).also { info ->
                        userPreferences.setLiveTvEnabled(info.liveTvEnabled)
                        userPreferences.setMusicEnabled(info.musicEnabled)
                    }
                }
            }
        }

    suspend fun login(username: String, password: String): Result<StoredSession> {
        val cleanUser = username.trim()
        val cleanPass = password.trim()
        if (cleanUser.isEmpty()) {
            return Result.failure(IllegalArgumentException("Please enter your username"))
        }
        if (cleanPass.isEmpty()) {
            return Result.failure(IllegalArgumentException("Please enter your password"))
        }
        return authenticate(authStorage.lastServerUrl(), "/api/app/login", json.encodeToString(LoginRequest(cleanUser, cleanPass)))
    }

    suspend fun register(username: String, displayName: String, password: String): Result<StoredSession> {
        val cleanUser = username.trim()
        val cleanPass = password.trim()
        if (cleanUser.length < 3) {
            return Result.failure(IllegalArgumentException("Username must be at least 3 characters"))
        }
        if (cleanPass.length < 4) {
            return Result.failure(IllegalArgumentException("Password must be at least 4 characters"))
        }
        return authenticate(authStorage.lastServerUrl(), "/api/app/register", json.encodeToString(RegisterRequest(cleanUser, displayName.trim(), cleanPass)))
    }

    private suspend fun authenticate(rawServerUrl: String, endpoint: String, bodyJson: String): Result<StoredSession> =
        withContext(Dispatchers.IO) {
            runCatching {
                val baseUrl = normalizeServerUrl(rawServerUrl)
                require(baseUrl.isNotBlank()) { "Server URL missing" }

                val req = Request.Builder()
                    .url("$baseUrl$endpoint")
                    .post(bodyJson.toRequestBody(jsonMediaType))
                    .build()

                apiClient.newCall(req).execute().use { resp ->
                    val raw = resp.body?.string().orEmpty()
                    val parsed = runCatching { json.decodeFromString<LoginResponse>(raw) }.getOrNull()
                    if (!resp.isSuccessful || parsed == null || !parsed.ok || parsed.token.isBlank()) {
                        throw IOException(parsed?.error ?: "Server returned HTTP ${resp.code}")
                    }
                    val sess = StoredSession(
                        serverUrl = baseUrl,
                        token = parsed.token,
                        userKey = parsed.user,
                        brandName = parsed.brandName.ifBlank { "AuroraPlay" },
                    )
                    authStorage.save(sess)
                    authStorage.saveLastServerUrl(baseUrl)
                    sess
                }
            }
        }

    suspend fun getHome(): Result<CatalogHomeDto> =
        authedCall<CatalogHomeDto>("GET", "/api/app/home").onSuccess { home ->
            userPreferences.setLiveTvEnabled(home.liveTvEnabled)
            val fallbackMirrors = if (home.mirrorUrls.isNotEmpty()) {
                home.mirrorUrls
            } else {
                home.clusterNodes.mapNotNull { host ->
                    val h = host.trim().removeSuffix("/")
                    when {
                        h.startsWith("https://") || h.startsWith("http://") -> h
                        h.isNotEmpty() -> "https://$h"
                        else -> null
                    }
                }
            }
            val tier1 = home.streamTier1Urls
            val overflow = when {
                home.streamOverflowUrls.isNotEmpty() -> home.streamOverflowUrls
                tier1.isNotEmpty() -> fallbackMirrors.filterNot { it in tier1 }
                else -> fallbackMirrors
            }
            if (tier1.isNotEmpty() || overflow.isNotEmpty()) {
                onMirrorsDiscovered?.invoke(tier1, overflow)
            }
        }

    suspend fun searchCatalog(
        query: String = "",
        mediaType: String = "",
        genre: String = "",
        limit: Int = 50,
        offset: Int = 0,
    ): Result<CatalogSearchResponse> {
        val qs = buildString {
            append("?limit=").append(limit).append("&offset=").append(offset)
            if (query.isNotBlank()) append("&q=").append(enc(query.trim()))
            if (mediaType.isNotBlank()) append("&type=").append(enc(mediaType.trim()))
            if (genre.isNotBlank()) append("&genre=").append(enc(genre.trim()))
        }
        return authedCall("GET", "/api/app/catalog$qs")
    }

    suspend fun getTitleDetail(titleId: Long): Result<CatalogTitleDetailDto> =
        authedCall("GET", "/api/app/title/$titleId")

    suspend fun saveProgress(titleId: Long, msgId: Int, positionMs: Long, durationMs: Long): Result<Unit> =
        authedCall<GenericOkResponse>(
            method = "POST",
            path = "/api/app/progress",
            bodyJson = json.encodeToString(ProgressRequest(titleId, msgId, positionMs, durationMs)),
        ).map { Unit }

    suspend fun removeContinueWatching(titleId: Long): Result<Unit> =
        authedCall<GenericOkResponse>("DELETE", "/api/app/progress/$titleId").map { Unit }

    suspend fun setWatchlist(titleId: Long, add: Boolean): Result<Boolean> =
        authedCall<WatchlistResponse>(
            method = if (add) "POST" else "DELETE",
            path = "/api/app/watchlist/$titleId",
        ).map { it.inMyList }

    suspend fun getProfiles(): Result<ProfilesListResponse> =
        authedCall("GET", "/api/app/profiles")

    suspend fun createProfile(
        name: String,
        avatarId: String,
        pin: String,
        isKids: Boolean,
    ): Result<UserProfileDto> =
        authedCall<ProfileMutationResponse>(
            method = "POST",
            path = "/api/app/profiles",
            bodyJson = json.encodeToString(CreateProfileRequest(name, avatarId, pin, isKids)),
        ).map { it.profile ?: throw IOException(it.error ?: "Failed to create profile") }

    suspend fun updateProfile(
        id: Long,
        name: String? = null,
        avatarId: String? = null,
        pin: String? = null,
        clearPin: Boolean = false,
        isKids: Boolean? = null,
    ): Result<UserProfileDto> =
        authedCall<ProfileMutationResponse>(
            method = "PUT",
            path = "/api/app/profiles/$id",
            bodyJson = json.encodeToString(UpdateProfileRequest(name, avatarId, pin, clearPin, isKids)),
        ).map { it.profile ?: throw IOException(it.error ?: "Failed to update profile") }

    suspend fun deleteProfile(id: Long): Result<Unit> =
        authedCall<GenericOkResponse>("DELETE", "/api/app/profiles/$id").map { Unit }

    suspend fun verifyProfilePin(id: Long, pin: String): Result<Boolean> =
        authedCall<GenericOkResponse>(
            method = "POST",
            path = "/api/app/profiles/$id/verify-pin",
            bodyJson = json.encodeToString(VerifyPinRequest(pin)),
            triggerLogoutOn401 = false,
        ).map { it.ok }

    suspend fun changePassword(currentPassword: String, newPassword: String): Result<Unit> =
        authedCall<GenericOkResponse>(
            method = "POST",
            path = "/api/app/password",
            bodyJson = json.encodeToString(ChangePasswordRequest(currentPassword, newPassword)),
            triggerLogoutOn401 = false,
        ).map { Unit }

    suspend fun triggerSync(full: Boolean = false): Result<SyncResponse> {
        val suffix = if (full) "?full=1" else ""
        return authedCall<SyncResponse>("POST", "/api/app/sync$suffix", bodyJson = "{}").map { parsed ->
            if (!parsed.ok) throw IOException(parsed.error ?: "Sync failed")
            parsed
        }
    }

    suspend fun getLiveFilters(): Result<LiveFiltersResponse> =
        authedCall<LiveFiltersResponse>("GET", "/api/app/live/filters").onSuccess { res ->
            userPreferences.setLiveTvEnabled(res.enabled)
        }

    suspend fun getLiveChannels(
        category: String = "",
        country: String = "",
        language: String = "",
        query: String = "",
        favoritesOnly: Boolean = false,
        hideGeoBlocked: Boolean = false,
        limit: Int = 60,
        offset: Int = 0,
    ): Result<LiveChannelsResponse> {
        val qs = buildString {
            append("?limit=").append(limit).append("&offset=").append(offset)
            if (category.isNotBlank()) append("&category=").append(enc(category.trim()))
            if (country.isNotBlank()) append("&country=").append(enc(country.trim()))
            if (language.isNotBlank()) append("&lang=").append(enc(language.trim()))
            if (query.isNotBlank()) append("&q=").append(enc(query.trim()))
            if (favoritesOnly) append("&favorites=1")
            if (hideGeoBlocked) append("&hide_geo=1")
        }
        return authedCall("GET", "/api/app/live/channels$qs")
    }

    suspend fun setLiveFavorite(channelId: String, add: Boolean): Result<Boolean> =
        authedCall<LiveFavoriteResponse>(
            method = if (add) "POST" else "DELETE",
            path = "/api/app/live/favorites/${Uri.encode(channelId)}",
        ).map { it.isFavorite }

    suspend fun getLiveEpg(channelId: String): Result<LiveEpgResponseDto> =
        authedCall("GET", "/api/app/live/epg/${Uri.encode(channelId)}")

    fun prefetchRange(url: String, maxBytes: Long = 524_288L) {
        val clean = url.trim()
        if (clean.isEmpty() || maxBytes <= 0L) return
        val fullUrl = if (clean.startsWith("/")) {
            val base = authStorage.load()?.serverUrl ?: authStorage.lastServerUrl()
            "${base.trimEnd('/')}$clean"
        } else {
            clean
        }
        val req = Request.Builder()
            .url(fullUrl)
            .header("Range", "bytes=0-${maxBytes - 1L}")
            .build()
        streamClient.newCall(req).enqueue(object : Callback {
            override fun onFailure(call: Call, e: IOException) = Unit
            override fun onResponse(call: Call, response: Response) {
                runCatching { response.use { it.body?.byteStream()?.use { bs ->
                    val buf = ByteArray(16384)
                    var rem = maxBytes
                    while (rem > 0L) {
                        val n = bs.read(buf, 0, minOf(buf.size.toLong(), rem).toInt())
                        if (n <= 0) break
                        rem -= n
                    }
                } } }
            }
        })
    }

    suspend fun createWatchParty(
        title: String,
        titleId: Long,
        streamUrl: String,
        mediaType: String,
        clientId: String,
        positionMs: Long,
        playing: Boolean,
    ): Result<WatchPartyRoomResponse> {
        val body = JSONObject().apply {
            put("title", title)
            put("title_id", titleId)
            put("stream_url", streamUrl)
            put("media_type", mediaType)
            put("client_id", clientId)
            put("position_ms", positionMs.coerceAtLeast(0L))
            put("playing", playing)
        }.toString()
        return authedCall("POST", "/api/app/party/rooms", bodyJson = body)
    }

    suspend fun getWatchParty(code: String): Result<WatchPartyRoomResponse> =
        authedCall("GET", "/api/app/party/${Uri.encode(code.trim().uppercase())}")

    suspend fun sendPartyControl(
        code: String,
        clientId: String,
        senderName: String,
        action: String,
        positionMs: Long = 0L,
        playing: Boolean = true,
        speed: Double = 1.0,
        message: String = "",
    ): Result<Unit> {
        val body = JSONObject().apply {
            put("client_id", clientId)
            put("sender_name", senderName)
            put("action", action)
            put("position_ms", positionMs.coerceAtLeast(0L))
            put("playing", playing)
            put("speed", speed)
            if (message.isNotBlank()) put("message", message)
        }.toString()
        return authedCall<GenericOkResponse>("POST", "/api/app/party/${Uri.encode(code.trim().uppercase())}/control", bodyJson = body).map { Unit }
    }

    suspend fun getHandoff(): Result<HandoffStatusResponse> =
        authedCall("GET", "/api/app/handoff")

    suspend fun postHandoff(
        sourceDevice: String,
        kind: String,
        title: String,
        subtitle: String = "",
        titleId: Long = 0L,
        msgId: Int = 0,
        songId: String = "",
        liveChannelId: String = "",
        streamUrl: String = "",
        coverUrl: String = "",
        positionMs: Long = 0L,
        queueSongIds: List<String> = emptyList(),
    ): Result<HandoffStatusResponse> {
        val body = JSONObject().apply {
            put("source_device", sourceDevice)
            put("kind", kind)
            put("title", title)
            if (subtitle.isNotBlank()) put("subtitle", subtitle)
            if (titleId > 0L) put("title_id", titleId)
            if (msgId > 0) put("msg_id", msgId)
            if (songId.isNotBlank()) put("song_id", songId)
            if (liveChannelId.isNotBlank()) put("live_channel_id", liveChannelId)
            if (streamUrl.isNotBlank()) put("stream_url", streamUrl)
            if (coverUrl.isNotBlank()) put("cover_url", coverUrl)
            put("position_ms", positionMs.coerceAtLeast(0L))
            if (queueSongIds.isNotEmpty()) put("queue_song_ids", JSONArray(queueSongIds))
        }.toString()
        return authedCall("POST", "/api/app/handoff", bodyJson = body)
    }

    suspend fun deleteHandoff(): Result<Unit> =
        authedCall<GenericOkResponse>("DELETE", "/api/app/handoff").map { Unit }

    fun buildAuthedWsRequest(pathWithQuery: String): Request? {
        val sess = authStorage.load() ?: return null
        val wsBase = sess.serverUrl
            .trimEnd('/')
            .replaceFirst("https://", "wss://", ignoreCase = true)
            .replaceFirst("http://", "ws://", ignoreCase = true)
        val sep = if (pathWithQuery.contains('?')) "&" else "?"
        val pid = userPreferences.current.activeProfileId
        return Request.Builder()
            .url("$wsBase$pathWithQuery${sep}token=${Uri.encode(sess.token)}")
            .header("Authorization", "Bearer ${sess.token}")
            .apply { if (pid > 0L) header("X-Profile-Id", pid.toString()) }
            .build()
    }

    private suspend inline fun <reified T> authedCall(
        method: String,
        path: String,
        bodyJson: String? = null,
        triggerLogoutOn401: Boolean = true,
    ): Result<T> = withContext(Dispatchers.IO) {
        runCatching {
            val sess = authStorage.load() ?: throw UnauthorizedException()
            val builder = Request.Builder()
                .url("${sess.serverUrl}$path")
                .header("Authorization", "Bearer ${sess.token}")
            val pid = userPreferences.current.activeProfileId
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

            apiClient.newCall(builder.build()).execute().use { resp ->
                val raw = resp.body?.string().orEmpty()
                if (resp.code == 401) {
                    if (triggerLogoutOn401) {
                        authStorage.clearSession()
                        onUnauthorized()
                        throw UnauthorizedException()
                    }
                    val parsedErr = runCatching { json.decodeFromString<GenericOkResponse>(raw) }.getOrNull()
                    throw IOException(parsedErr?.error ?: "Invalid credentials")
                }
                if (!resp.isSuccessful) {
                    val parsedErr = runCatching { json.decodeFromString<GenericOkResponse>(raw) }.getOrNull()
                    throw IOException(parsedErr?.error ?: "HTTP ${resp.code}")
                }
                json.decodeFromString<T>(raw)
            }
        }
    }

    private fun enc(v: String): String = URLEncoder.encode(v, "UTF-8")

    internal fun activeSessionOrThrow(): StoredSession = authStorage.load() ?: throw UnauthorizedException()

    internal fun currentProfileId(): Long = userPreferences.current.activeProfileId

    internal fun notifySessionUnauthorized() {
        authStorage.clearSession()
        onUnauthorized()
    }
}
