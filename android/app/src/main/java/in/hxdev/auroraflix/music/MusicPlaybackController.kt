package `in`.hxdev.auroraflix.music

import android.content.ComponentName
import android.content.Context
import android.net.Uri
import android.util.Log
import androidx.annotation.OptIn
import androidx.core.content.ContextCompat
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.PlaybackException
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import `in`.hxdev.auroraflix.data.remote.AuroraApiClient
import `in`.hxdev.auroraflix.music.data.MusicApiClient
import `in`.hxdev.auroraflix.music.data.MusicEqPreset
import `in`.hxdev.auroraflix.music.data.MusicOfflineManager
import `in`.hxdev.auroraflix.music.data.MusicPreferences
import `in`.hxdev.auroraflix.music.data.MusicPreferencesState
import `in`.hxdev.auroraflix.music.model.AlbumDto
import `in`.hxdev.auroraflix.music.model.AnalyticsDto
import `in`.hxdev.auroraflix.music.model.BlockedEntityDto
import `in`.hxdev.auroraflix.music.model.FollowedArtistDto
import `in`.hxdev.auroraflix.music.model.HomeFeedDto
import `in`.hxdev.auroraflix.music.model.LrcParser
import `in`.hxdev.auroraflix.music.model.LyricLineDto
import `in`.hxdev.auroraflix.music.model.MusicResumeSnapshot
import `in`.hxdev.auroraflix.music.model.OnboardingArtistOptionDto
import `in`.hxdev.auroraflix.music.model.PlaylistItemDto
import `in`.hxdev.auroraflix.music.model.SearchAllResultDto
import `in`.hxdev.auroraflix.music.model.SongDto
import `in`.hxdev.auroraflix.music.model.UserPlaylistDto
import `in`.hxdev.auroraflix.music.player.AuroraMusicEngineBridge
import `in`.hxdev.auroraflix.music.player.AuroraMusicService
import `in`.hxdev.auroraflix.music.model.ArtistDto
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

enum class MusicRepeatMode {
    OFF, ALL, ONE
}

enum class MusicSleepTimerMode(val label: String, val durationSec: Int) {
    OFF("Off", 0),
    M5("5m", 5 * 60),
    M15("15m", 15 * 60),
    M30("30m", 30 * 60),
    M45("45m", 45 * 60),
    M60("60m", 60 * 60),
    TRACK("End of Track", 0),
}

sealed interface MusicDetailTarget {
    data class AlbumDetail(val id: String, val data: AlbumDto? = null, val loading: Boolean = true, val error: String? = null) : MusicDetailTarget
    data class ArtistDetail(val id: String, val data: ArtistDto? = null, val loading: Boolean = true, val error: String? = null) : MusicDetailTarget
    data class CatalogPlaylistDetail(val id: String, val data: PlaylistItemDto? = null, val loading: Boolean = true, val error: String? = null) : MusicDetailTarget
    data class UserPlaylistDetail(val id: Long, val data: UserPlaylistDto? = null, val loading: Boolean = true, val error: String? = null) : MusicDetailTarget
}

data class MusicUiState(
    val currentTrack: SongDto? = null,
    val queue: List<SongDto> = emptyList(),
    val queueIndex: Int = -1,
    val playing: Boolean = false,
    val buffering: Boolean = false,
    val positionMs: Long = 0L,
    val durationMs: Long = 0L,
    val shuffle: Boolean = false,
    val repeatMode: MusicRepeatMode = MusicRepeatMode.OFF,
    val playContextLabel: String = "Aurora Radio",
    val radioSeeded: Boolean = false,
    val expandedStage: Boolean = false,
    val miniDismissed: Boolean = false,
    val sleepMode: MusicSleepTimerMode = MusicSleepTimerMode.OFF,
    val sleepRemainingSec: Int = 0,

    // Lyrics
    val lyricsLoading: Boolean = false,
    val lyricsSynced: Boolean = false,
    val lyricsLines: List<LyricLineDto> = emptyList(),
    val lyricsPlain: String = "",
    val lyricsSource: String = "",
    val activeLyricIndex: Int = -1,

    // Home, Library & Insights
    val homeLoading: Boolean = false,
    val homeError: String? = null,
    val homeFeed: HomeFeedDto = HomeFeedDto(),
    val likes: List<SongDto> = emptyList(),
    val likedIds: Set<String> = emptySet(),
    val history: List<SongDto> = emptyList(),
    val playlists: List<UserPlaylistDto> = emptyList(),
    val following: List<FollowedArtistDto> = emptyList(),
    val blocked: List<BlockedEntityDto> = emptyList(),
    val searchHistory: List<String> = emptyList(),
    val analytics: AnalyticsDto = AnalyticsDto(),
    val analyticsDays: Int = 30,

    // Search
    val searchQuery: String = "",
    val searchLoading: Boolean = false,
    val searchAll: SearchAllResultDto = SearchAllResultDto(),
    val searchSongs: List<SongDto> = emptyList(),

    // Onboarding
    val onboardingOpen: Boolean = false,
    val needsOnboarding: Boolean = false,
    val onboardingLoading: Boolean = false,
    val onboardingCatalogArtists: List<OnboardingArtistOptionDto> = emptyList(),
    val onboardingLanguages: List<String> = listOf("Hindi", "Malayalam", "Tamil", "English", "Telugu", "Punjabi", "Kannada", "Korean"),
    val onboardingSavedLanguages: List<String> = emptyList(),
    val onboardingSavedArtists: List<OnboardingArtistOptionDto> = emptyList(),

    // Drilldown sheet/screen
    val detailTarget: MusicDetailTarget? = null,
) {
    val progressRatio: Float
        get() = if (durationMs <= 100L) 0f else (positionMs.toFloat() / durationMs.toFloat()).coerceIn(0f, 1f)
}

@OptIn(UnstableApi::class)
class MusicPlaybackController(
    context: Context,
    private val coreClient: AuroraApiClient,
    val api: MusicApiClient,
    val prefs: MusicPreferences,
    val offlineManager: MusicOfflineManager,
) {
    private val appContext = context.applicationContext
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    private val _uiState = MutableStateFlow(MusicUiState())
    val uiState: StateFlow<MusicUiState> = _uiState.asStateFlow()

    val prefsState: StateFlow<MusicPreferencesState> = prefs.state
    val spectrumBars36: StateFlow<FloatArray> = AuroraMusicEngineBridge.fftProcessor.bars36

    private val _toasts = MutableSharedFlow<String>(extraBufferCapacity = 8)
    val toasts: SharedFlow<String> = _toasts.asSharedFlow()

    private var mediaController: MediaController? = null
    private var controllerConnecting = false
    private val pendingPlayActions = ArrayList<(MediaController) -> Unit>()

    private var sessionId: String = UUID.randomUUID().toString()
    private var activeScopeKey: String = ""
    private var candidateUrls: List<String> = emptyList()
    private var candidateIdx: Int = 0
    private var pendingStartSeekMs: Long = 0L
    private var audioLoadedForCurrent: Boolean = false
    private var onboardingPromptedThisSession: Boolean = false

    private var radioMode: String = "radio"
    private var prefetchedForSongId: String = ""
    private var prebufferedNextPair: String = ""
    private var engagedSongId: String = ""
    private var consecutiveEarlySkips: Int = 0
    private val sessionSkippedIds = HashSet<String>()

    private var lyricsSeq: Long = 0L
    private var searchSeq: Long = 0L
    private var onboardingSeq: Long = 0L
    private var detailSeq: Long = 0L

    private var progressJob: Job? = null
    private var sleepJob: Job? = null
    private var serverSyncJob: Job? = null
    private var resumeSaveJob: Job? = null
    private var lastLoadedLyricsSongId: String = ""
    @Volatile
    private var exitShutdownRequested: Boolean = false

    init {
        AuroraMusicEngineBridge.onSkipNextFromSystem = { scope.launch { nextTrack(autoAdvance = false) } }
        AuroraMusicEngineBridge.onSkipPrevFromSystem = { scope.launch { previousTrack() } }
        syncEngineDsp()
    }

    fun handleSessionState(authenticated: Boolean, username: String, profileId: Long) {
        if (authenticated) {
            exitShutdownRequested = false
        }
        val nextKey = if (authenticated) "${username.trim().lowercase()}_p$profileId" else ""
        if (nextKey == activeScopeKey) return

        if (activeScopeKey.isNotEmpty()) {
            flushResumeSave(syncServer = false)
            stopPlaybackOnly()
        }

        activeScopeKey = nextKey
        sessionId = UUID.randomUUID().toString()
        onboardingPromptedThisSession = false
        prefetchedForSongId = ""
        engagedSongId = ""
        consecutiveEarlySkips = 0
        sessionSkippedIds.clear()

        if (!authenticated) {
            _uiState.value = MusicUiState()
            AuroraMusicEngineBridge.fftProcessor.setCaptureEnabled(false)
            return
        }

        prefs.switchScope(username, profileId)
        syncEngineDsp()
        restoreResumeSnapshot()
        loadHome(force = true)
        loadLibrary()
    }

    fun prepareForAppExit() {
        exitShutdownRequested = true
        resumeSaveJob?.cancel()
        resumeSaveJob = null
        progressJob?.cancel()
        progressJob = null
        serverSyncJob?.cancel()
        serverSyncJob = null
        sleepJob?.cancel()
        sleepJob = null
        pendingPlayActions.clear()
        controllerConnecting = false
        audioLoadedForCurrent = false
        flushResumeSave(syncServer = false, commitSync = true)
        AuroraMusicEngineBridge.fftProcessor.setCaptureEnabled(false)
        val mc = mediaController
        mediaController = null
        mc?.let { ctrl ->
            runCatching {
                ctrl.playWhenReady = false
                ctrl.pause()
                ctrl.stop()
                ctrl.clearMediaItems()
                ctrl.release()
            }
        }
        _uiState.update {
            it.copy(
                playing = false,
                buffering = false,
                expandedStage = false,
                onboardingOpen = false,
                detailTarget = null,
            )
        }
    }

    fun pauseForExternalMedia() {
        mediaController?.let { mc ->
            if (mc.isPlaying || mc.playWhenReady) {
                mc.pause()
            }
        }
    }

    fun setExpandedStage(expanded: Boolean) {
        _uiState.update { it.copy(expandedStage = expanded) }
        updateFftCaptureGate()
        if (expanded) {
            val cur = _uiState.value.currentTrack
            if (cur != null && cur.id != lastLoadedLyricsSongId) {
                fetchLyricsFor(cur.id)
            }
        }
    }

    fun dismissMiniDock() {
        pauseForExternalMedia()
        _uiState.update { it.copy(miniDismissed = true, expandedStage = false) }
        updateFftCaptureGate()
    }

    fun loadHome(force: Boolean = false) {
        if (!force && _uiState.value.homeFeed.trending.isNotEmpty()) return
        scope.launch {
            _uiState.update { it.copy(homeLoading = true, homeError = null) }
            api.getHome()
                .onSuccess { feed ->
                    _uiState.update {
                        it.copy(
                            homeLoading = false,
                            homeFeed = feed,
                            needsOnboarding = feed.needsOnboarding,
                            following = feed.following.ifEmpty { it.following },
                            analytics = feed.stats,
                        )
                    }
                    if (_uiState.value.currentTrack == null) {
                        val serverNp = feed.continueListening
                        if (serverNp?.song != null) {
                            applyRestoredState(serverNp.song, serverNp.queue, serverNp.positionSec * 1000L, "Continue Listening")
                        }
                    }
                    if (feed.needsOnboarding && !onboardingPromptedThisSession) {
                        onboardingPromptedThisSession = true
                        openOnboardingDialog(autoTriggered = true)
                    }
                }
                .onFailure { err ->
                    _uiState.update { it.copy(homeLoading = false, homeError = err.message ?: "Unable to load music studio") }
                }
        }
    }

    fun loadLibrary() {
        scope.launch {
            api.getLikes().onSuccess { list ->
                _uiState.update { it.copy(likes = list, likedIds = list.map { s -> s.id }.toSet()) }
            }
        }
        scope.launch { api.getHistory().onSuccess { list -> _uiState.update { it.copy(history = list) } } }
        scope.launch { api.getPlaylists().onSuccess { list -> _uiState.update { it.copy(playlists = list) } } }
        scope.launch { api.getFollowing().onSuccess { list -> _uiState.update { it.copy(following = list) } } }
        scope.launch { api.getBlocked().onSuccess { list -> _uiState.update { it.copy(blocked = list) } } }
        scope.launch { api.getSearchHistory().onSuccess { list -> _uiState.update { it.copy(searchHistory = list) } } }
    }

    fun loadAnalytics(days: Int = 30) {
        _uiState.update { it.copy(analyticsDays = days) }
        scope.launch {
            api.getAnalytics(days).onSuccess { st ->
                _uiState.update { it.copy(analytics = st, analyticsDays = days) }
            }
        }
    }

    fun playMoodStation(query: String, label: String) {
        val clean = query.trim()
        if (clean.isEmpty()) return
        emitToast("Tuning $label station...")
        scope.launch {
            api.searchSongs(clean, save = false, limit = 18).fold(
                onSuccess = { res ->
                    val songs = res.results
                    if (songs.isNotEmpty()) {
                        playSong(song = songs.first(), newQueue = songs, contextLabel = label)
                    } else {
                        emitToast("No tracks found for $label")
                    }
                },
                onFailure = { err ->
                    emitToast(err.message ?: "Unable to tune $label station")
                },
            )
        }
    }

    fun search(query: String, saveHistory: Boolean = false) {
        val clean = query.trim()
        val mySeq = ++searchSeq
        _uiState.update { it.copy(searchQuery = query) }
        if (clean.isEmpty()) {
            _uiState.update { it.copy(searchLoading = false, searchAll = SearchAllResultDto(), searchSongs = emptyList()) }
            return
        }
        _uiState.update { it.copy(searchLoading = true) }
        scope.launch {
            val allRes = api.searchAll(clean, save = saveHistory).getOrNull()
            val songsRes = api.searchSongs(clean, save = false).getOrNull()
            if (mySeq != searchSeq) return@launch
            _uiState.update {
                it.copy(
                    searchLoading = false,
                    searchAll = allRes ?: it.searchAll,
                    searchSongs = songsRes?.results ?: emptyList(),
                )
            }
            if (saveHistory) {
                api.getSearchHistory().onSuccess { h -> _uiState.update { it.copy(searchHistory = h) } }
            }
        }
    }

    fun deleteSearchHistory(query: String = "") {
        scope.launch {
            api.deleteSearchHistory(query).onSuccess {
                _uiState.update { st ->
                    st.copy(searchHistory = if (query.isBlank()) emptyList() else st.searchHistory.filterNot { it == query })
                }
            }
        }
    }

    fun playSong(
        song: SongDto,
        newQueue: List<SongDto> = emptyList(),
        contextLabel: String = "",
        seedRadioIfSingle: Boolean = false,
        radioModeHint: String = "radio",
        startPosMs: Long = 0L,
    ) {
        if (song.id.isBlank()) return
        val baseQueue = newQueue.filter { it.id.isNotBlank() }.ifEmpty { listOf(song) }
        val idx = baseQueue.indexOfFirst { it.id == song.id }.let { if (it >= 0) it else 0 }
        radioMode = radioModeHint
        val isRadioSeeded = seedRadioIfSingle && baseQueue.size == 1 && prefs.current.autoplayRadio

        _uiState.update {
            it.copy(
                currentTrack = song,
                queue = baseQueue,
                queueIndex = idx,
                miniDismissed = false,
                radioSeeded = isRadioSeeded,
                playContextLabel = contextLabel.ifBlank { if (isRadioSeeded) "Taste Radio" else "Aurora Music" },
                lyricsLines = emptyList(),
                lyricsPlain = "",
                activeLyricIndex = -1,
                lyricsSynced = false,
            )
        }
        engagedSongId = ""
        prefetchedForSongId = ""
        prebufferedNextPair = ""
        startCurrentTrackLoad(startPosMs = startPosMs.coerceAtLeast(0L), emitStartEvent = true)
        fetchLyricsFor(song.id)

        if (isRadioSeeded) {
            fetchRadioBatch(seedId = song.id, mode = radioMode, playNextResult = false, replaceTail = false)
        }
    }

    fun playSongById(songId: String, startPosMs: Long = 0L, contextLabel: String = "Shared Track") {
        val cleanId = songId.trim()
        if (cleanId.isEmpty()) return
        scope.launch {
            api.getSong(cleanId).fold(
                onSuccess = { song ->
                    playSong(
                        song = song,
                        newQueue = listOf(song),
                        contextLabel = contextLabel,
                        seedRadioIfSingle = true,
                        radioModeHint = "radio",
                        startPosMs = startPosMs,
                    )
                },
                onFailure = { emitToast("Unable to load track") },
            )
        }
    }

    fun playSearchSong(song: SongDto, queryLabel: String = "") {
        val label = if (queryLabel.isBlank()) "Taste Radio" else "Songs · Taste Radio"
        playSong(song = song, newQueue = listOf(song), contextLabel = label, seedRadioIfSingle = true, radioModeHint = "search")
    }

    fun startRadioFromSong(song: SongDto) {
        playSong(song = song, newQueue = listOf(song), contextLabel = "Radio · ${song.name}", seedRadioIfSingle = true, radioModeHint = "radio")
        emitToast("Starting Taste Radio from \"${song.name}\"")
    }

    fun togglePlayPause() {
        val cur = _uiState.value.currentTrack ?: return
        exitShutdownRequested = false
        if (!audioLoadedForCurrent) {
            val resumeMs = _uiState.value.positionMs
            startCurrentTrackLoad(startPosMs = resumeMs, emitStartEvent = true)
            return
        }
        val mc = mediaController
        if (mc == null) {
            startCurrentTrackLoad(startPosMs = _uiState.value.positionMs, emitStartEvent = true)
            return
        }
        if (mc.isPlaying || mc.playWhenReady) {
            mc.pause()
        } else {
            mc.play()
        }
    }

    fun seekTo(positionMs: Long) {
        val dur = _uiState.value.durationMs
        val target = if (dur > 0L) positionMs.coerceIn(0L, dur) else positionMs.coerceAtLeast(0L)
        _uiState.update {
            it.copy(
                positionMs = target,
                activeLyricIndex = LrcParser.findActiveIndex(it.lyricsLines, target),
            )
        }
        mediaController?.seekTo(target)
        pendingStartSeekMs = target
    }

    fun seekBy(deltaMs: Long) {
        seekTo(_uiState.value.positionMs + deltaMs)
    }

    fun previousTrack() {
        val st = _uiState.value
        if (st.positionMs > 4000L) {
            seekTo(0L)
            return
        }
        val prevIdx = st.queueIndex - 1
        if (prevIdx >= 0 && prevIdx < st.queue.size) {
            playQueueIndex(prevIdx)
        } else {
            seekTo(0L)
        }
    }

    fun nextTrack(autoAdvance: Boolean) {
        val st = _uiState.value
        val cur = st.currentTrack ?: return
        if (!autoAdvance && cur.id.isNotBlank()) {
            val posSec = (st.positionMs / 1000L).toInt()
            val durSec = (st.durationMs / 1000L).toInt().coerceAtLeast(cur.duration)
            val threshold = if (durSec > 10) minOf(30, durSec / 2) else 30
            if (posSec < threshold && engagedSongId != cur.id) {
                sessionSkippedIds.add(cur.id)
                consecutiveEarlySkips++
                sendServerEvent("skip", cur, posSec)
                if (st.radioSeeded && consecutiveEarlySkips >= 2 && prefs.current.autoplayRadio) {
                    consecutiveEarlySkips = 0
                    val nextQueue = st.queue.take((st.queueIndex + 1).coerceAtLeast(0))
                    _uiState.update { it.copy(queue = nextQueue) }
                    fetchRadioBatch(seedId = cur.id, mode = radioMode, playNextResult = true, replaceTail = true)
                    emitToast("Retuning Taste Radio mix...")
                    return
                }
            }
        }

        if (st.queue.isEmpty()) return
        val nextIdx = if (st.shuffle && st.queue.size > 1) {
            val candidates = st.queue.indices.filter { it != st.queueIndex }
            candidates.random()
        } else {
            st.queueIndex + 1
        }

        if (nextIdx in st.queue.indices) {
            playQueueIndex(nextIdx)
            val remaining = st.queue.size - 1 - nextIdx
            if (remaining <= 2 && prefs.current.autoplayRadio && prefetchedForSongId != st.queue[nextIdx].id) {
                prefetchedForSongId = st.queue[nextIdx].id
                fetchRadioBatch(seedId = st.queue[nextIdx].id, mode = radioMode, playNextResult = false, replaceTail = false)
            }
        } else if (st.repeatMode == MusicRepeatMode.ALL && st.queue.isNotEmpty()) {
            playQueueIndex(0)
        } else if (prefs.current.autoplayRadio) {
            fetchRadioBatch(seedId = cur.id, mode = radioMode, playNextResult = true, replaceTail = false)
        } else {
            pauseForExternalMedia()
        }
    }

    fun playQueueIndex(index: Int) {
        val st = _uiState.value
        if (index !in st.queue.indices) return
        val nextSong = st.queue[index]
        _uiState.update {
            it.copy(
                currentTrack = nextSong,
                queueIndex = index,
                miniDismissed = false,
                lyricsLines = emptyList(),
                lyricsPlain = "",
                activeLyricIndex = -1,
                lyricsSynced = false,
            )
        }
        engagedSongId = ""
        prebufferedNextPair = ""
        startCurrentTrackLoad(startPosMs = 0L, emitStartEvent = true)
        fetchLyricsFor(nextSong.id)
    }

    fun addToQueue(song: SongDto) {
        if (song.id.isBlank()) return
        _uiState.update { st ->
            if (st.currentTrack == null) {
                playSong(song, listOf(song), "Up Next")
                st
            } else if (st.queue.any { it.id == song.id }) {
                emitToast("\"${song.name}\" is already in queue")
                st
            } else {
                emitToast("Added \"${song.name}\" to queue")
                st.copy(queue = st.queue + song)
            }
        }
    }

    fun playNext(song: SongDto) {
        if (song.id.isBlank()) return
        if (_uiState.value.currentTrack == null) {
            playSong(song, listOf(song), "Up Next")
            return
        }
        _uiState.update { st ->
            val filtered = st.queue.filterNot { it.id == song.id }.toMutableList()
            val curIdx = filtered.indexOfFirst { it.id == st.currentTrack?.id }.coerceAtLeast(0)
            val insertAt = (curIdx + 1).coerceIn(0, filtered.size)
            filtered.add(insertAt, song)
            st.copy(queue = filtered, queueIndex = curIdx)
        }
        emitToast("\"${song.name}\" will play next")
    }

    fun removeFromQueue(index: Int) {
        _uiState.update { st ->
            if (index !in st.queue.indices || st.queue.size <= 1) return@update st
            val nextList = st.queue.toMutableList().apply { removeAt(index) }
            val nextIdx = when {
                index < st.queueIndex -> st.queueIndex - 1
                index == st.queueIndex -> st.queueIndex.coerceIn(0, nextList.lastIndex)
                else -> st.queueIndex
            }
            st.copy(queue = nextList, queueIndex = nextIdx, currentTrack = nextList.getOrNull(nextIdx) ?: st.currentTrack)
        }
    }

    fun moveQueueItem(fromIndex: Int, toIndex: Int) {
        _uiState.update { st ->
            val (nextList, nextIdx) = MusicQueueHelper.moveItem(st.queue, st.queueIndex, fromIndex, toIndex)
            st.copy(queue = nextList, queueIndex = nextIdx)
        }
    }

    fun clearUpcomingQueue() {
        var clearedCount = 0
        _uiState.update { st ->
            val (kept, newIdx) = MusicQueueHelper.clearUpcoming(st.queue, st.queueIndex)
            clearedCount = (st.queue.size - kept.size).coerceAtLeast(0)
            st.copy(queue = kept, queueIndex = newIdx)
        }
        if (clearedCount > 0) {
            emitToast("Cleared $clearedCount upcoming track(s)")
        }
    }

    fun saveQueueAsPlaylist(name: String) {
        val cleanName = name.trim()
        val st = _uiState.value
        val start = st.queueIndex.coerceAtLeast(0)
        val tracks = if (st.queue.isEmpty()) emptyList() else st.queue.drop(start).take(30).ifEmpty { st.queue.take(30) }
        if (cleanName.isBlank() || tracks.isEmpty()) return
        scope.launch {
            api.createPlaylist(cleanName, "Saved from active Aurora queue")
                .onSuccess { pl ->
                    for (song in tracks) {
                        api.addSongToPlaylist(pl.id, song)
                    }
                    loadLibrary()
                    emitToast("Saved ${tracks.size} tracks to \"${pl.name}\"")
                }
                .onFailure { err -> emitToast(err.message ?: "Failed saving queue playlist") }
        }
    }

    fun toggleShuffle() {
        _uiState.update { it.copy(shuffle = !it.shuffle) }
    }

    fun cycleRepeatMode() {
        _uiState.update { st ->
            val next = when (st.repeatMode) {
                MusicRepeatMode.OFF -> MusicRepeatMode.ALL
                MusicRepeatMode.ALL -> MusicRepeatMode.ONE
                MusicRepeatMode.ONE -> MusicRepeatMode.OFF
            }
            st.copy(repeatMode = next)
        }
    }

    fun toggleEqEnabled() {
        prefs.update { it.copy(eqEnabled = !it.eqEnabled) }
        syncEngineDsp()
    }

    fun applyEqPreset(preset: MusicEqPreset) {
        prefs.update {
            it.copy(
                eqEnabled = true,
                eqPresetLabel = preset.label,
                eqBandsDb = preset.gainsDb,
                hasDeepBassSnapshot = false,
            )
        }
        syncEngineDsp()
    }

    fun toggleDeepBass() {
        val cur = prefs.current
        if (cur.deepBassActive) {
            prefs.update { s ->
                if (s.hasDeepBassSnapshot && s.prevEqPresetLabel != MusicEqPreset.AURORA_DEEP_BASS.label) {
                    s.copy(
                        eqEnabled = s.prevEqEnabled,
                        eqPresetLabel = s.prevEqPresetLabel,
                        eqBandsDb = s.prevEqBandsDb,
                        hasDeepBassSnapshot = false,
                    )
                } else {
                    s.copy(
                        eqEnabled = false,
                        eqPresetLabel = MusicEqPreset.FLAT.label,
                        eqBandsDb = MusicEqPreset.FLAT.gainsDb,
                        hasDeepBassSnapshot = false,
                    )
                }
            }
            syncEngineDsp()
            emitToast("Aurora Deep Bass disabled")
        } else {
            prefs.update { s ->
                s.copy(
                    prevEqEnabled = s.eqEnabled,
                    prevEqPresetLabel = s.eqPresetLabel,
                    prevEqBandsDb = s.eqBandsDb,
                    hasDeepBassSnapshot = true,
                    eqEnabled = true,
                    eqPresetLabel = MusicEqPreset.AURORA_DEEP_BASS.label,
                    eqBandsDb = MusicEqPreset.AURORA_DEEP_BASS.gainsDb,
                )
            }
            syncEngineDsp()
            emitToast("Aurora Deep Bass enabled")
        }
    }

    fun setEqBand(index: Int, gainDb: Float) {
        if (index !in 0 until 10) return
        prefs.update { s ->
            val updated = s.eqBandsDb.toMutableList()
            while (updated.size < 10) updated.add(0f)
            updated[index] = gainDb.coerceIn(-12f, 12f)
            s.copy(
                eqEnabled = true,
                eqPresetLabel = "Custom",
                eqBandsDb = updated,
                hasDeepBassSnapshot = false,
            )
        }
        syncEngineDsp()
    }

    fun setBitrate(bitrate: String) {
        if (prefs.current.bitrate == bitrate) return
        prefs.update { it.copy(bitrate = bitrate) }
        if (audioLoadedForCurrent && _uiState.value.currentTrack != null) {
            startCurrentTrackLoad(startPosMs = _uiState.value.positionMs, emitStartEvent = false)
        }
    }

    fun setPreferProxy(prefer: Boolean) {
        if (prefs.current.preferProxy == prefer) return
        prefs.update { it.copy(preferProxy = prefer) }
        if (audioLoadedForCurrent && _uiState.value.currentTrack != null) {
            startCurrentTrackLoad(startPosMs = _uiState.value.positionMs, emitStartEvent = false)
        }
    }

    fun setPlaybackSpeed(speed: Float) {
        val clamped = speed.coerceIn(0.5f, 2.0f)
        prefs.update { it.copy(playbackSpeed = clamped) }
        mediaController?.playbackParameters = PlaybackParameters(clamped, 1.0f)
    }

    fun cycleBitrate() {
        val next = MusicQueueHelper.nextBitrate(prefs.current.bitrate)
        setBitrate(next)
        emitToast("Stream quality set to ${next.uppercase()}")
    }

    fun cyclePlaybackSpeed() {
        val next = MusicQueueHelper.nextSpeed(prefs.current.playbackSpeed)
        setPlaybackSpeed(next)
        emitToast("Playback speed set to ${MusicQueueHelper.formatSpeedLabel(next)}")
    }

    fun setAutoplayRadio(enabled: Boolean) {
        prefs.update { it.copy(autoplayRadio = enabled) }
    }

    fun toggleAutoplayRadio() {
        val next = !prefs.current.autoplayRadio
        setAutoplayRadio(next)
        emitToast(if (next) "Taste Radio autoplay ON" else "Taste Radio autoplay OFF")
    }

    fun setSleepTimer(mode: MusicSleepTimerMode) {
        sleepJob?.cancel()
        _uiState.update { it.copy(sleepMode = mode, sleepRemainingSec = mode.durationSec) }
        if (mode == MusicSleepTimerMode.OFF || mode == MusicSleepTimerMode.TRACK) {
            if (mode == MusicSleepTimerMode.TRACK) emitToast("Playback will pause after this track")
            return
        }
        emitToast("Sleep timer set for ${mode.label}")
        sleepJob = scope.launch {
            var left = mode.durationSec
            while (left > 0) {
                delay(1000L)
                left--
                _uiState.update { it.copy(sleepRemainingSec = left) }
            }
            pauseForExternalMedia()
            _uiState.update { it.copy(sleepMode = MusicSleepTimerMode.OFF, sleepRemainingSec = 0) }
            emitToast("Sleep timer paused music playback")
        }
    }

    fun toggleLike(song: SongDto) {
        if (song.id.isBlank()) return
        val wasLiked = _uiState.value.likedIds.contains(song.id)
        val optimisticLiked = !wasLiked
        _uiState.update { st ->
            val nextSet = if (optimisticLiked) st.likedIds + song.id else st.likedIds - song.id
            val nextLikes = if (optimisticLiked) listOf(song.copy(isLiked = true)) + st.likes.filterNot { it.id == song.id } else st.likes.filterNot { it.id == song.id }
            st.copy(likedIds = nextSet, likes = nextLikes)
        }
        scope.launch {
            api.toggleLike(song)
                .onSuccess { res ->
                    _uiState.update { st ->
                        val nextSet = if (res.liked) st.likedIds + song.id else st.likedIds - song.id
                        st.copy(likedIds = nextSet)
                    }
                    emitToast(if (res.liked) "Saved to Liked Songs" else "Removed from Liked Songs")
                }
                .onFailure {
                    loadLibrary()
                    emitToast("Could not update Like status")
                }
        }
    }

    fun createPlaylist(name: String, description: String = "", addSong: SongDto? = null) {
        if (name.isBlank()) return
        scope.launch {
            api.createPlaylist(name, description)
                .onSuccess { pl ->
                    if (addSong != null) {
                        api.addSongToPlaylist(pl.id, addSong)
                    }
                    loadLibrary()
                    emitToast("Created playlist \"${pl.name}\"")
                }
                .onFailure { err -> emitToast(err.message ?: "Failed creating playlist") }
        }
    }

    fun renamePlaylist(id: Long, newName: String) {
        if (newName.isBlank()) return
        scope.launch {
            api.updatePlaylist(id, newName)
                .onSuccess {
                    loadLibrary()
                    if (_uiState.value.detailTarget is MusicDetailTarget.UserPlaylistDetail) {
                        openUserPlaylist(id)
                    }
                }
                .onFailure { err -> emitToast(err.message ?: "Failed renaming playlist") }
        }
    }

    fun deletePlaylist(id: Long) {
        scope.launch {
            api.deletePlaylist(id).onSuccess {
                loadLibrary()
                if ((_uiState.value.detailTarget as? MusicDetailTarget.UserPlaylistDetail)?.id == id) {
                    closeDetail()
                }
                emitToast("Playlist deleted")
            }
        }
    }

    fun addSongToPlaylist(playlistId: Long, song: SongDto) {
        scope.launch {
            api.addSongToPlaylist(playlistId, song)
                .onSuccess {
                    loadLibrary()
                    emitToast("Added \"${song.name}\" to playlist")
                }
                .onFailure { err -> emitToast(err.message ?: "Could not add song") }
        }
    }

    fun removeSongFromPlaylist(playlistId: Long, songId: String) {
        scope.launch {
            api.removeSongFromPlaylist(playlistId, songId).onSuccess {
                openUserPlaylist(playlistId)
                loadLibrary()
            }
        }
    }

    fun reorderUserPlaylistSong(playlistId: Long, fromIndex: Int, toIndex: Int) {
        val curTarget = _uiState.value.detailTarget as? MusicDetailTarget.UserPlaylistDetail ?: return
        if (curTarget.id != playlistId) return
        val pl = curTarget.data ?: return
        val (reordered, _) = MusicQueueHelper.moveItem(pl.songs, 0, fromIndex, toIndex)
        if (reordered == pl.songs) return
        _uiState.update { st ->
            st.copy(detailTarget = curTarget.copy(data = pl.copy(songs = reordered)))
        }
        scope.launch {
            api.reorderPlaylist(playlistId, reordered.map { it.id })
                .onSuccess { loadLibrary() }
                .onFailure { err ->
                    openUserPlaylist(playlistId)
                    emitToast(err.message ?: "Failed reordering tracks")
                }
        }
    }

    fun followOrUnfollowArtist(id: String, name: String, imageUrl: String, currentlyFollowing: Boolean) {
        scope.launch {
            val res = if (currentlyFollowing) api.unfollowArtist(id) else api.followArtist(id, name, imageUrl)
            res.onSuccess {
                loadLibrary()
                if ((_uiState.value.detailTarget as? MusicDetailTarget.ArtistDetail)?.id == id) {
                    openArtist(id)
                }
                emitToast(if (currentlyFollowing) "Unfollowed $name" else "Following $name")
            }
        }
    }

    fun blockEntity(entityType: String, entityId: String, label: String) {
        scope.launch {
            api.blockEntity(entityType, entityId, label).onSuccess {
                loadLibrary()
                emitToast("Hidden $label from Taste Radio")
            }
        }
    }

    fun unblockEntity(entityType: String, entityId: String) {
        scope.launch {
            api.unblockEntity(entityType, entityId).onSuccess {
                loadLibrary()
            }
        }
    }

    fun downloadOffline(song: SongDto) {
        val st = prefs.current
        emitToast("Saving \"${song.name}\" offline...")
        offlineManager.downloadSong(song, st.bitrate, st.preferProxy) { _, msg ->
            emitToast(msg)
        }
    }

    fun removeOffline(songId: String) {
        offlineManager.removeOffline(songId)
        emitToast("Removed offline song")
    }

    fun openAlbum(albumId: String) {
        if (albumId.isBlank()) return
        val seq = ++detailSeq
        _uiState.update { it.copy(detailTarget = MusicDetailTarget.AlbumDetail(albumId, loading = true)) }
        scope.launch {
            api.getAlbum(albumId).fold(
                onSuccess = { data ->
                    if (seq == detailSeq) _uiState.update { it.copy(detailTarget = MusicDetailTarget.AlbumDetail(albumId, data = data, loading = false)) }
                },
                onFailure = { err ->
                    if (seq == detailSeq) _uiState.update { it.copy(detailTarget = MusicDetailTarget.AlbumDetail(albumId, loading = false, error = err.message)) }
                },
            )
        }
    }

    fun openArtist(artistId: String) {
        if (artistId.isBlank()) return
        val seq = ++detailSeq
        _uiState.update { it.copy(detailTarget = MusicDetailTarget.ArtistDetail(artistId, loading = true)) }
        scope.launch {
            api.getArtist(artistId).fold(
                onSuccess = { data ->
                    if (seq == detailSeq) _uiState.update { it.copy(detailTarget = MusicDetailTarget.ArtistDetail(artistId, data = data, loading = false)) }
                },
                onFailure = { err ->
                    if (seq == detailSeq) _uiState.update { it.copy(detailTarget = MusicDetailTarget.ArtistDetail(artistId, loading = false, error = err.message)) }
                },
            )
        }
    }

    fun openCatalogPlaylist(playlistId: String) {
        if (playlistId.isBlank()) return
        val seq = ++detailSeq
        _uiState.update { it.copy(detailTarget = MusicDetailTarget.CatalogPlaylistDetail(playlistId, loading = true)) }
        scope.launch {
            api.getCatalogPlaylist(playlistId).fold(
                onSuccess = { data ->
                    if (seq == detailSeq) _uiState.update { it.copy(detailTarget = MusicDetailTarget.CatalogPlaylistDetail(playlistId, data = data, loading = false)) }
                },
                onFailure = { err ->
                    if (seq == detailSeq) _uiState.update { it.copy(detailTarget = MusicDetailTarget.CatalogPlaylistDetail(playlistId, loading = false, error = err.message)) }
                },
            )
        }
    }

    fun openUserPlaylist(id: Long) {
        val seq = ++detailSeq
        _uiState.update { it.copy(detailTarget = MusicDetailTarget.UserPlaylistDetail(id, loading = true)) }
        scope.launch {
            api.getUserPlaylist(id).fold(
                onSuccess = { data ->
                    if (seq == detailSeq) _uiState.update { it.copy(detailTarget = MusicDetailTarget.UserPlaylistDetail(id, data = data, loading = false)) }
                },
                onFailure = { err ->
                    if (seq == detailSeq) _uiState.update { it.copy(detailTarget = MusicDetailTarget.UserPlaylistDetail(id, loading = false, error = err.message)) }
                },
            )
        }
    }

    fun closeDetail() {
        detailSeq++
        _uiState.update { it.copy(detailTarget = null) }
    }

    fun openOnboardingDialog(autoTriggered: Boolean = false) {
        _uiState.update { it.copy(onboardingOpen = true) }
        loadOnboardingCatalog(emptyList(), "", emptyList())
        if (!autoTriggered) {
            scope.launch {
                api.getOnboarding().onSuccess { st ->
                    _uiState.update {
                        it.copy(
                            onboardingSavedLanguages = st.languages,
                            onboardingSavedArtists = st.artists,
                        )
                    }
                    if (st.languages.isNotEmpty() || st.artists.isNotEmpty()) {
                        loadOnboardingCatalog(st.languages, "", st.artists.map { a -> a.id })
                    }
                }
            }
        }
    }

    fun dismissOnboardingDialog() {
        _uiState.update { it.copy(onboardingOpen = false) }
    }

    fun loadOnboardingCatalog(languages: List<String>, query: String, seedArtistIds: List<String>) {
        val seq = ++onboardingSeq
        _uiState.update { it.copy(onboardingLoading = true) }
        scope.launch {
            api.getOnboardingCatalog(languages, query, seedArtistIds).fold(
                onSuccess = { cat ->
                    if (seq != onboardingSeq) return@fold
                    _uiState.update {
                        it.copy(
                            onboardingLoading = false,
                            onboardingCatalogArtists = cat.artists,
                            onboardingLanguages = cat.languages.ifEmpty { it.onboardingLanguages },
                        )
                    }
                },
                onFailure = {
                    if (seq == onboardingSeq) _uiState.update { it.copy(onboardingLoading = false) }
                },
            )
        }
    }

    fun submitOnboarding(languages: List<String>, artists: List<OnboardingArtistOptionDto>, skipped: Boolean) {
        scope.launch {
            api.saveOnboarding(skipped, languages, artists)
                .onSuccess {
                    _uiState.update {
                        it.copy(
                            onboardingOpen = false,
                            needsOnboarding = false,
                            onboardingSavedLanguages = languages,
                            onboardingSavedArtists = artists,
                        )
                    }
                    emitToast(if (skipped) "Skipped taste setup — open Tune Taste anytime" else "Personalizing your Aurora Music studio...")
                    loadHome(force = true)
                    loadLibrary()
                }
                .onFailure { err -> emitToast(err.message ?: "Failed saving preferences") }
        }
    }

    private fun startCurrentTrackLoad(startPosMs: Long, emitStartEvent: Boolean) {
        val cur = _uiState.value.currentTrack ?: return
        exitShutdownRequested = false
        val baseUrl = coreClient.activeServerUrl()
        val offlinePath = offlineManager.localPathFor(cur.id)
        val st = prefs.current
        candidateUrls = cur.candidateStreamUrls(baseUrl, st.bitrate, st.preferProxy, offlinePath)
        candidateIdx = 0
        if (candidateUrls.isEmpty()) {
            emitToast("No stream URL found for \"${cur.name}\"")
            return
        }
        audioLoadedForCurrent = true
        pendingStartSeekMs = startPosMs.coerceAtLeast(0L)
        loadCandidateOnController(candidateUrls.first(), cur, pendingStartSeekMs)
        if (emitStartEvent) {
            sendServerEvent("play_start", cur, (startPosMs / 1000L).toInt())
            flushResumeSave(syncServer = true)
        }
    }

    private fun loadCandidateOnController(url: String, song: SongDto, seekMs: Long) {
        withController { mc ->
            val metadata = MediaMetadata.Builder()
                .setTitle(song.name)
                .setArtist(song.primaryArtistText())
                .setAlbumTitle(song.album.name)
                .apply {
                    val cover = song.bestCoverUrl()
                    if (cover.isNotBlank()) setArtworkUri(Uri.parse(cover))
                }
                .build()
            val item = MediaItem.Builder()
                .setMediaId(song.id)
                .setUri(url)
                .setMediaMetadata(metadata)
                .build()
            mc.setMediaItem(item, seekMs.coerceAtLeast(0L))
            mc.playbackParameters = PlaybackParameters(prefs.current.playbackSpeed, 1.0f)
            mc.prepare()
            mc.playWhenReady = true
            mc.play()
        }
    }

    private fun withController(action: (MediaController) -> Unit) {
        if (exitShutdownRequested) return
        val existing = mediaController
        if (existing != null) {
            action(existing)
            return
        }
        pendingPlayActions += action
        if (controllerConnecting) return
        controllerConnecting = true

        val token = SessionToken(appContext, ComponentName(appContext, AuroraMusicService::class.java))
        val future = MediaController.Builder(appContext, token).buildAsync()
        future.addListener(
            {
                controllerConnecting = false
                try {
                    val ctrl = future.get()
                    if (exitShutdownRequested) {
                        runCatching {
                            ctrl.playWhenReady = false
                            ctrl.stop()
                            ctrl.release()
                        }
                        pendingPlayActions.clear()
                        return@addListener
                    }
                    mediaController = ctrl
                    attachControllerListener(ctrl)
                    startTimers()
                    val queued = pendingPlayActions.toList()
                    pendingPlayActions.clear()
                    queued.forEach { it(ctrl) }
                } catch (e: Exception) {
                    Log.w(TAG, "MediaController connection failed: ${e.message}")
                    pendingPlayActions.clear()
                }
            },
            ContextCompat.getMainExecutor(appContext),
        )
    }

    private fun attachControllerListener(mc: MediaController) {
        mc.addListener(
            object : Player.Listener {
                override fun onIsPlayingChanged(isPlaying: Boolean) {
                    _uiState.update { it.copy(playing = isPlaying) }
                    updateFftCaptureGate()
                    if (!isPlaying && audioLoadedForCurrent) {
                        scheduleResumeSave()
                    }
                }

                override fun onPlaybackStateChanged(playbackState: Int) {
                    val buf = playbackState == Player.STATE_BUFFERING
                    _uiState.update { it.copy(buffering = buf) }
                    if (playbackState == Player.STATE_ENDED && audioLoadedForCurrent) {
                        onTrackReachedEnd()
                    }
                }

                override fun onPlayerError(error: PlaybackException) {
                    val cur = _uiState.value.currentTrack ?: return
                    if (candidateIdx + 1 < candidateUrls.size) {
                        candidateIdx++
                        val resumeAt = _uiState.value.positionMs
                        loadCandidateOnController(candidateUrls[candidateIdx], cur, resumeAt)
                    } else {
                        emitToast("Playback failed for \"${cur.name}\"")
                    }
                }
            },
        )
    }

    private fun startTimers() {
        if (progressJob == null) {
            progressJob = scope.launch {
                while (true) {
                    delay(220L)
                    val mc = mediaController ?: continue
                    if (audioLoadedForCurrent) {
                        val pos = mc.currentPosition.coerceAtLeast(0L)
                        val dur = mc.duration.let { if (it > 0L) it else (_uiState.value.currentTrack?.duration ?: 0) * 1000L }
                        _uiState.update { st ->
                            st.copy(
                                positionMs = pos,
                                durationMs = dur,
                                playing = mc.isPlaying,
                                activeLyricIndex = LrcParser.findActiveIndex(st.lyricsLines, pos),
                            )
                        }
                        val cur = _uiState.value.currentTrack
                        if (mc.isPlaying && cur != null && cur.id.isNotBlank() && engagedSongId != cur.id) {
                            val durSec = (dur / 1000L).toInt()
                            val threshold = if (durSec > 10) minOf(30, durSec / 2) else 30
                            if ((pos / 1000L).toInt() >= threshold) {
                                engagedSongId = cur.id
                                consecutiveEarlySkips = 0
                                sendServerEvent("play_engaged", cur, (pos / 1000L).toInt())
                            }
                        }
                        // P6: pre-warm next queued song audio range 15s before EOF
                        val stNow = _uiState.value
                        val remMs = dur - pos
                        if (mc.isPlaying && cur != null && !stNow.shuffle && stNow.repeatMode != MusicRepeatMode.ONE &&
                            dur > 18_000L && remMs in 1_500L..15_000L && stNow.queue.size > 1
                        ) {
                            val nxtIdx = if (stNow.queueIndex + 1 in stNow.queue.indices) stNow.queueIndex + 1
                            else if (stNow.repeatMode == MusicRepeatMode.ALL) 0 else -1
                            if (nxtIdx in stNow.queue.indices) {
                                val nxtSong = stNow.queue[nxtIdx]
                                val pairKey = "${cur.id}->${nxtSong.id}"
                                if (nxtSong.id.isNotBlank() && nxtSong.id != cur.id && prebufferedNextPair != pairKey) {
                                    prebufferedNextPair = pairKey
                                    val cands = nxtSong.candidateStreamUrls(
                                        coreClient.activeServerUrl(),
                                        prefs.current.bitrate,
                                        prefs.current.preferProxy,
                                        offlineManager.localPathFor(nxtSong.id),
                                    )
                                    cands.firstOrNull { !it.startsWith("file://") }?.let { url ->
                                        coreClient.prefetchRange(url, 524_288L)
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
        if (serverSyncJob == null) {
            serverSyncJob = scope.launch {
                while (true) {
                    delay(12_000L)
                    val st = _uiState.value
                    if (st.playing && st.currentTrack != null) {
                        flushResumeSave(syncServer = true)
                        sendServerEvent("play_progress", st.currentTrack, (st.positionMs / 1000L).toInt())
                    }
                }
            }
        }
    }

    private fun onTrackReachedEnd() {
        val st = _uiState.value
        val cur = st.currentTrack ?: return
        val durSec = (st.durationMs / 1000L).toInt().coerceAtLeast(cur.duration)
        sendServerEvent("play_complete", cur, durSec)

        if (st.sleepMode == MusicSleepTimerMode.TRACK) {
            _uiState.update { it.copy(sleepMode = MusicSleepTimerMode.OFF, sleepRemainingSec = 0) }
            pauseForExternalMedia()
            emitToast("Sleep timer paused after track")
            return
        }
        if (st.repeatMode == MusicRepeatMode.ONE) {
            startCurrentTrackLoad(startPosMs = 0L, emitStartEvent = false)
            return
        }
        nextTrack(autoAdvance = true)
    }

    private fun fetchRadioBatch(
        seedId: String,
        mode: String,
        playNextResult: Boolean,
        replaceTail: Boolean,
    ) {
        val excludeIds = buildList {
            _uiState.value.queue.forEach { if (it.id.isNotBlank()) add(it.id) }
            addAll(sessionSkippedIds)
        }.distinct()

        scope.launch {
            api.getRadioNext(songId = seedId, mode = mode, excludeIds = excludeIds, limit = 12)
                .onSuccess { batch ->
                    val existing = if (replaceTail) {
                        _uiState.value.queue.take((_uiState.value.queueIndex + 1).coerceAtLeast(0))
                    } else {
                        _uiState.value.queue
                    }
                    val seenIds = existing.map { it.id }.toHashSet()
                    val filtered = batch.filter { it.id.isNotBlank() && seenIds.add(it.id) }
                    if (filtered.isEmpty()) return@onSuccess
                    val startNewIdx = existing.size
                    _uiState.update { it.copy(queue = existing + filtered) }
                    if (playNextResult && startNewIdx < _uiState.value.queue.size) {
                        playQueueIndex(startNewIdx)
                    }
                }
        }
    }

    private fun fetchLyricsFor(songId: String) {
        if (songId.isBlank()) return
        val seq = ++lyricsSeq
        _uiState.update { it.copy(lyricsLoading = true) }
        scope.launch {
            api.getLyrics(songId).fold(
                onSuccess = { res ->
                    if (seq != lyricsSeq) return@fold
                    lastLoadedLyricsSongId = songId
                    val lines = if (res.lines.isNotEmpty()) res.lines else LrcParser.parse(res.lrcText)
                    _uiState.update { st ->
                        st.copy(
                            lyricsLoading = false,
                            lyricsSynced = res.synced || lines.isNotEmpty(),
                            lyricsLines = lines,
                            lyricsPlain = res.plainLyrics,
                            lyricsSource = res.provider,
                            activeLyricIndex = LrcParser.findActiveIndex(lines, st.positionMs),
                        )
                    }
                },
                onFailure = {
                    if (seq == lyricsSeq) {
                        _uiState.update { it.copy(lyricsLoading = false) }
                    }
                },
            )
        }
    }

    private fun sendServerEvent(eventType: String, song: SongDto, positionSec: Int) {
        if (song.id.isBlank() || coreClient.currentProfileId() <= 0L) return
        scope.launch {
            api.recordEvent(sessionId, song.id, eventType, positionSec, song)
        }
    }

    private fun restoreResumeSnapshot() {
        val snap = prefs.loadResumeSnapshot() ?: return
        val song = snap.song ?: return
        if (song.id.isBlank()) return
        applyRestoredState(song, snap.queue, snap.positionSec * 1000L, snap.contextLabel)
    }

    private fun applyRestoredState(song: SongDto, rawQueue: List<SongDto>, positionMs: Long, label: String) {
        val q = rawQueue.filter { it.id.isNotBlank() }.ifEmpty { listOf(song) }
        val idx = q.indexOfFirst { it.id == song.id }.let { if (it >= 0) it else 0 }
        audioLoadedForCurrent = false
        _uiState.update {
            it.copy(
                currentTrack = song,
                queue = q,
                queueIndex = idx,
                positionMs = positionMs.coerceAtLeast(0L),
                durationMs = (song.duration * 1000L).coerceAtLeast(0L),
                playContextLabel = label.ifBlank { "Aurora Radio" },
            )
        }
    }

    private fun scheduleResumeSave() {
        resumeSaveJob?.cancel()
        resumeSaveJob = scope.launch {
            delay(2000L)
            flushResumeSave(syncServer = false)
        }
    }

    private fun flushResumeSave(syncServer: Boolean, commitSync: Boolean = false) {
        val st = _uiState.value
        val cur = st.currentTrack ?: return
        val posSec = (st.positionMs / 1000L).toInt().coerceAtLeast(0)
        prefs.saveResumeSnapshot(
            MusicResumeSnapshot(
                songId = cur.id,
                positionSec = posSec,
                contextLabel = st.playContextLabel,
                song = cur,
                queue = st.queue.take(30),
                updatedAtMs = System.currentTimeMillis(),
            ),
            commitSync = commitSync,
        )
        if (syncServer && coreClient.currentProfileId() > 0L) {
            scope.launch {
                api.saveNowPlaying(cur, posSec, st.queue.take(30))
            }
        }
    }

    private fun stopPlaybackOnly() {
        audioLoadedForCurrent = false
        mediaController?.stop()
        mediaController?.clearMediaItems()
        AuroraMusicEngineBridge.fftProcessor.setCaptureEnabled(false)
    }

    private fun syncEngineDsp() {
        val p = prefs.current
        AuroraMusicEngineBridge.dspProcessor.updateSettings(p.eqEnabled, p.eqBandsDb, p.deepBassActive)
    }

    private fun updateFftCaptureGate() {
        val st = _uiState.value
        AuroraMusicEngineBridge.fftProcessor.setCaptureEnabled(st.playing && st.expandedStage)
    }

    private fun emitToast(msg: String) {
        if (msg.isNotBlank()) _toasts.tryEmit(msg)
    }

    companion object {
        private const val TAG = "AuroraMusicController"
    }
}

object MusicQueueHelper {
    private val bitrateCycle = listOf("320kbps", "160kbps", "96kbps")
    private val speedCycle = listOf(1.0f, 1.25f, 1.5f, 0.8f)

    fun moveItem(
        queue: List<SongDto>,
        currentIndex: Int,
        fromIndex: Int,
        toIndex: Int,
    ): Pair<List<SongDto>, Int> {
        if (fromIndex !in queue.indices || toIndex !in queue.indices || fromIndex == toIndex) {
            return queue to currentIndex
        }
        val list = queue.toMutableList()
        val moved = list.removeAt(fromIndex)
        list.add(toIndex, moved)
        val nextCurrent = when {
            currentIndex == fromIndex -> toIndex
            fromIndex < currentIndex && toIndex >= currentIndex -> currentIndex - 1
            fromIndex > currentIndex && toIndex <= currentIndex -> currentIndex + 1
            else -> currentIndex
        }
        return list to nextCurrent
    }

    fun clearUpcoming(queue: List<SongDto>, currentIndex: Int): Pair<List<SongDto>, Int> {
        if (queue.isEmpty()) return emptyList<SongDto>() to -1
        val keepCount = (currentIndex + 1).coerceIn(1, queue.size)
        return queue.take(keepCount) to currentIndex.coerceIn(0, keepCount - 1)
    }

    fun nextBitrate(current: String): String {
        val idx = bitrateCycle.indexOfFirst { it.equals(current, ignoreCase = true) }
        return if (idx < 0) bitrateCycle.first() else bitrateCycle[(idx + 1) % bitrateCycle.size]
    }

    fun nextSpeed(current: Float): Float {
        val idx = speedCycle.indexOfFirst { kotlin.math.abs(it - current) < 0.05f }
        return if (idx < 0) speedCycle.first() else speedCycle[(idx + 1) % speedCycle.size]
    }

    fun formatSpeedLabel(speed: Float): String {
        return if (kotlin.math.abs(speed - speed.toInt()) < 0.01f) "${speed.toInt()}x" else "${speed}x"
    }
}
