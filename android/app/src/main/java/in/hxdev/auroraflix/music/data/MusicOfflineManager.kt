package `in`.hxdev.auroraflix.music.data

import android.content.Context
import `in`.hxdev.auroraflix.music.model.MusicOfflineTrackRecord
import `in`.hxdev.auroraflix.music.model.SongDto
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import okhttp3.OkHttpClient
import okhttp3.Request

class MusicOfflineManager(
    context: Context,
    private val streamClient: OkHttpClient,
    private val baseUrlProvider: () -> String,
    private val authHeaderProvider: () -> String?,
) {
    private val appContext = context.applicationContext
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val mutex = Mutex()
    private val json = Json {
        ignoreUnknownKeys = true
        coerceInputValues = true
    }

    private val musicDir: File = File(appContext.filesDir, "aurora_music_offline").apply { mkdirs() }
    private val indexFile: File = File(musicDir, "offline_index.json")

    private val _tracks = MutableStateFlow<List<MusicOfflineTrackRecord>>(emptyList())
    val tracks: StateFlow<List<MusicOfflineTrackRecord>> = _tracks.asStateFlow()

    private val _downloadingIds = MutableStateFlow<Set<String>>(emptySet())
    val downloadingIds: StateFlow<Set<String>> = _downloadingIds.asStateFlow()

    init {
        loadIndex()
    }

    fun isDownloaded(songId: String): Boolean =
        songId.isNotBlank() && _tracks.value.any { it.song.id == songId && File(it.localPath).exists() }

    fun localPathFor(songId: String): String? =
        _tracks.value.firstOrNull { it.song.id == songId && File(it.localPath).exists() }?.localPath

    fun downloadSong(
        song: SongDto,
        bitrate: String,
        preferProxy: Boolean,
        onFinished: (Boolean, String) -> Unit,
    ) {
        if (song.id.isBlank()) {
            onFinished(false, "Missing track ID")
            return
        }
        if (isDownloaded(song.id)) {
            onFinished(true, "Already saved offline")
            return
        }
        if (_downloadingIds.value.contains(song.id)) return
        _downloadingIds.value = _downloadingIds.value + song.id

        scope.launch {
            var success = false
            var message = "Offline save failed"
            try {
                val base = baseUrlProvider().trimEnd('/')
                val urls = song.candidateStreamUrls(base, bitrate, preferProxy)
                if (urls.isEmpty()) throw IOException("No downloadable audio stream URL found")

                val safeId = song.id.replace(Regex("[^A-Za-z0-9_-]"), "_")
                val partFile = File(musicDir, "$safeId.part")
                val finalFile = File(musicDir, "$safeId.m4a")
                val authToken = authHeaderProvider()

                var lastErr: Throwable? = null
                for (url in urls) {
                    if (url.startsWith("file://")) continue
                    try {
                        val reqBuilder = Request.Builder().url(url).get()
                        if (!authToken.isNullOrBlank() && url.startsWith(base)) {
                            reqBuilder.header("Authorization", "Bearer $authToken")
                        }
                        streamClient.newCall(reqBuilder.build()).execute().use { resp ->
                            if (!resp.isSuccessful) throw IOException("HTTP ${resp.code}")
                            val body = resp.body ?: throw IOException("Empty audio stream")
                            FileOutputStream(partFile).use { fos ->
                                body.byteStream().copyTo(fos, bufferSize = 32 * 1024)
                            }
                        }
                        if (partFile.length() < 4096L) {
                            throw IOException("Incomplete audio download")
                        }
                        if (finalFile.exists()) finalFile.delete()
                        if (!partFile.renameTo(finalFile)) {
                            partFile.copyTo(finalFile, overwrite = true)
                            partFile.delete()
                        }
                        val record = MusicOfflineTrackRecord(
                            song = song,
                            localPath = finalFile.absolutePath,
                            sizeBytes = finalFile.length(),
                        )
                        mutex.withLock {
                            val next = listOf(record) + _tracks.value.filterNot { it.song.id == song.id }
                            _tracks.value = next
                            persistIndexLocked(next)
                        }
                        success = true
                        message = "Saved \"${song.name}\" offline"
                        break
                    } catch (t: Throwable) {
                        lastErr = t
                        partFile.delete()
                    }
                }
                if (!success && lastErr != null) {
                    message = lastErr.message ?: "Offline download failed"
                }
            } catch (t: Throwable) {
                message = t.message ?: "Offline download failed"
            } finally {
                _downloadingIds.value = _downloadingIds.value - song.id
                launch(Dispatchers.Main) {
                    onFinished(success, message)
                }
            }
        }
    }

    fun removeOffline(songId: String) {
        scope.launch {
            mutex.withLock {
                val target = _tracks.value.firstOrNull { it.song.id == songId }
                if (target != null) {
                    runCatching { File(target.localPath).delete() }
                }
                val next = _tracks.value.filterNot { it.song.id == songId }
                _tracks.value = next
                persistIndexLocked(next)
            }
        }
    }

    private fun loadIndex() {
        if (!indexFile.exists()) return
        val loaded = runCatching {
            val raw = indexFile.readText()
            json.decodeFromString<List<MusicOfflineTrackRecord>>(raw)
                .filter { File(it.localPath).exists() }
        }.getOrDefault(emptyList())
        _tracks.value = loaded
    }

    private fun persistIndexLocked(items: List<MusicOfflineTrackRecord>) {
        runCatching {
            val tmp = File(musicDir, "offline_index.json.tmp")
            tmp.writeText(json.encodeToString(items))
            if (indexFile.exists()) indexFile.delete()
            tmp.renameTo(indexFile)
        }
    }
}
