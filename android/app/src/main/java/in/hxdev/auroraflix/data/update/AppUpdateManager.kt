package `in`.hxdev.auroraflix.data.update

import android.content.Context
import android.content.Intent
import android.net.Uri
import `in`.hxdev.auroraflix.BuildConfig
import `in`.hxdev.auroraflix.data.local.UserPreferences
import `in`.hxdev.auroraflix.data.model.AppInfoResponse
import `in`.hxdev.auroraflix.data.remote.AuroraApiClient
import java.io.File
import java.net.URI
import java.net.URLEncoder
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.withContext

object AppUpdateMath {
    private val selfHostedApkPaths = setOf(
        "/download/auroraplay.apk",
        "/download/auroraflix.apk",
        "/download/app",
        "/app/auroraplay.apk",
        "/app/auroraflix.apk",
    )

    fun parseVersionSegments(raw: String): List<Int>? {
        val cleaned = raw.trim().trimStart('v', 'V').substringBefore('+').substringBefore('-')
        if (cleaned.isEmpty()) return null
        val parts = cleaned.split('.')
        val out = ArrayList<Int>(parts.size)
        var anyDigit = false
        for (part in parts) {
            val digits = part.trim().takeWhile { it.isDigit() }
            if (digits.isEmpty()) {
                out.add(0)
            } else {
                anyDigit = true
                out.add(digits.toIntOrNull() ?: Int.MAX_VALUE)
            }
        }
        return if (anyDigit) out else null
    }

    fun compareAppVersions(remote: String, local: String): Int {
        val r = parseVersionSegments(remote) ?: return 0
        val l = parseVersionSegments(local) ?: return 0
        val count = maxOf(r.size, l.size)
        for (i in 0 until count) {
            val rv = r.getOrElse(i) { 0 }
            val lv = l.getOrElse(i) { 0 }
            if (rv != lv) return rv.compareTo(lv)
        }
        return 0
    }

    fun resolveApkDownloadUrl(serverBaseUrl: String, reportedUrl: String, remoteVersion: String): String {
        val cleanBase = serverBaseUrl.trim().trimEnd('/')
        val cleanReported = reportedUrl.trim()
        val resolved = when {
            cleanReported.isEmpty() -> {
                if (cleanBase.isEmpty()) return "" else "$cleanBase/download/auroraplay.apk"
            }
            cleanReported.startsWith("/") -> {
                if (cleanBase.isEmpty()) cleanReported else "$cleanBase$cleanReported"
            }
            cleanBase.isNotEmpty() -> {
                val path = runCatching { URI(cleanReported).path.orEmpty() }.getOrDefault("")
                if (path.lowercase() in selfHostedApkPaths) {
                    val preferredPath = if (path.equals("/download/auroraflix.apk", ignoreCase = true)) {
                        "/download/auroraplay.apk"
                    } else {
                        path
                    }
                    "$cleanBase$preferredPath"
                } else {
                    cleanReported
                }
            }
            else -> cleanReported
        }
        val cleanVer = remoteVersion.trim()
        if (cleanVer.isEmpty()) return resolved
        val sep = if ('?' in resolved) '&' else '?'
        return "$resolved${sep}v=${URLEncoder.encode(cleanVer, "UTF-8")}"
    }
}

sealed class AppUpdateState {
    data object Idle : AppUpdateState()
    data object Checking : AppUpdateState()
    data class UpToDate(val currentVersion: String) : AppUpdateState()
    data class Available(
        val info: AppInfoResponse,
        val downloadUrl: String = "",
    ) : AppUpdateState()
    data class Error(
        val info: AppInfoResponse?,
        val message: String,
    ) : AppUpdateState()
}

data class AppUpdateUiState(
    val status: AppUpdateState = AppUpdateState.Idle,
    val dialogVisible: Boolean = false,
    val latestKnownInfo: AppInfoResponse? = null,
)

class AppUpdateManager(
    private val appContext: Context,
    private val apiClient: AuroraApiClient,
    private val userPreferences: UserPreferences,
) {
    private val _uiState = MutableStateFlow(AppUpdateUiState())
    val uiState: StateFlow<AppUpdateUiState> = _uiState.asStateFlow()

    @Volatile
    private var autoCheckedThisSession = false

    suspend fun checkForUpdate(force: Boolean = false): Result<AppUpdateState> = withContext(Dispatchers.IO) {
        if (!force && autoCheckedThisSession) {
            return@withContext Result.success(_uiState.value.status)
        }
        if (!force) {
            autoCheckedThisSession = true
        } else {
            _uiState.update { it.copy(status = AppUpdateState.Checking) }
        }

        // Remove any cached update APKs left behind by v1.1.3 or earlier
        cleanupLegacyUpdatesDir()

        val res = apiClient.getAppInfo()
        val info = res.getOrElse { err ->
            val msg = err.message ?: "Unable to check updates"
            if (force) {
                _uiState.update { prev ->
                    prev.copy(
                        status = AppUpdateState.Error(prev.latestKnownInfo, msg),
                        dialogVisible = true,
                    )
                }
            }
            return@withContext Result.failure(err)
        }

        val remoteVersion = info.appVersion.trim()
        val resolvedUrl = AppUpdateMath.resolveApkDownloadUrl(
            serverBaseUrl = apiClient.activeServerUrl(),
            reportedUrl = info.apkDownloadUrl,
            remoteVersion = remoteVersion,
        )
        val hasNewerVersion = info.ok &&
            remoteVersion.isNotEmpty() &&
            resolvedUrl.isNotEmpty() &&
            AppUpdateMath.compareAppVersions(remoteVersion, BuildConfig.VERSION_NAME) > 0

        if (!hasNewerVersion) {
            val upToDate = AppUpdateState.UpToDate(BuildConfig.VERSION_NAME)
            _uiState.value = AppUpdateUiState(
                status = upToDate,
                dialogVisible = false,
                latestKnownInfo = info,
            )
            return@withContext Result.success(upToDate)
        }

        if (force) {
            userPreferences.clearSnoozedUpdate()
        }
        val nextStatus = AppUpdateState.Available(info = info, downloadUrl = resolvedUrl)
        val showNow = force || !isVersionSnoozed(remoteVersion)
        _uiState.value = AppUpdateUiState(
            status = nextStatus,
            dialogVisible = showNow,
            latestKnownInfo = info,
        )
        return@withContext Result.success(nextStatus)
    }

    fun openUpdatePrompt() {
        val current = _uiState.value
        if (current.status is AppUpdateState.Available) {
            _uiState.update { it.copy(dialogVisible = true) }
            return
        }
        val info = current.latestKnownInfo ?: return
        if (AppUpdateMath.compareAppVersions(info.appVersion, BuildConfig.VERSION_NAME) > 0) {
            val dlUrl = AppUpdateMath.resolveApkDownloadUrl(
                serverBaseUrl = apiClient.activeServerUrl(),
                reportedUrl = info.apkDownloadUrl,
                remoteVersion = info.appVersion,
            )
            _uiState.update {
                it.copy(
                    status = AppUpdateState.Available(info = info, downloadUrl = dlUrl),
                    dialogVisible = true,
                )
            }
        }
    }

    fun dismissDialog(snooze: Boolean = true) {
        val current = _uiState.value
        if (snooze) {
            val ver = when (val st = current.status) {
                is AppUpdateState.Available -> st.info.appVersion
                is AppUpdateState.Error -> st.info?.appVersion.orEmpty()
                else -> current.latestKnownInfo?.appVersion.orEmpty()
            }
            if (ver.isNotBlank()) {
                userPreferences.snoozeUpdateVersion(ver)
            }
        }
        _uiState.update { it.copy(dialogVisible = false) }
    }

    /**
     * Hands off APK download to Chrome / the system browser so AuroraPlay does not
     * require REQUEST_INSTALL_PACKAGES or download executable binaries in-app.
     */
    fun startUpdateFlow(info: AppInfoResponse) {
        val dlUrl = AppUpdateMath.resolveApkDownloadUrl(
            serverBaseUrl = apiClient.activeServerUrl(),
            reportedUrl = info.apkDownloadUrl,
            remoteVersion = info.appVersion,
        )
        if (dlUrl.isEmpty()) {
            _uiState.update {
                it.copy(
                    status = AppUpdateState.Error(info, "No APK download URL available from server."),
                    dialogVisible = true,
                )
            }
            return
        }

        val browserIntent = Intent(Intent.ACTION_VIEW, Uri.parse(dlUrl)).apply {
            addCategory(Intent.CATEGORY_BROWSABLE)
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        runCatching {
            appContext.startActivity(browserIntent)
        }.onSuccess {
            _uiState.update { it.copy(dialogVisible = false) }
        }.onFailure { err ->
            _uiState.update {
                it.copy(
                    status = AppUpdateState.Error(
                        info,
                        err.message ?: "Unable to open browser to download update.",
                    ),
                    dialogVisible = true,
                )
            }
        }
    }

    private fun isVersionSnoozed(remoteVersion: String): Boolean {
        val prefs = userPreferences.current
        if (!prefs.dismissedUpdateVersion.equals(remoteVersion, ignoreCase = true)) {
            return false
        }
        val elapsed = System.currentTimeMillis() - prefs.dismissedUpdateAtMs
        return elapsed in 0L until SNOOZE_DURATION_MS
    }

    private fun cleanupLegacyUpdatesDir() {
        runCatching {
            val dir = File(appContext.cacheDir, "updates")
            if (dir.exists()) {
                dir.deleteRecursively()
            }
        }
    }

    companion object {
        private const val SNOOZE_DURATION_MS = 24L * 60L * 60L * 1000L
    }
}
