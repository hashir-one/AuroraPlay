package `in`.hxdev.auroraflix.music.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.PlaylistAdd
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Devices
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.Favorite
import androidx.compose.material.icons.rounded.FavoriteBorder
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.HighQuality
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.material.icons.rounded.MusicNote
import androidx.compose.material.icons.rounded.Nightlight
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Public
import androidx.compose.material.icons.rounded.Radio
import androidx.compose.material.icons.rounded.Repeat
import androidx.compose.material.icons.rounded.RepeatOne
import androidx.compose.material.icons.rounded.Shuffle
import androidx.compose.material.icons.rounded.SkipNext
import androidx.compose.material.icons.rounded.SkipPrevious
import androidx.compose.material.icons.rounded.Speed
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import `in`.hxdev.auroraflix.music.MusicPlaybackController
import `in`.hxdev.auroraflix.music.MusicQueueHelper
import `in`.hxdev.auroraflix.music.MusicRepeatMode
import `in`.hxdev.auroraflix.music.MusicSleepTimerMode
import `in`.hxdev.auroraflix.music.MusicUiState
import `in`.hxdev.auroraflix.music.data.MusicEqPreset
import `in`.hxdev.auroraflix.music.data.MusicPreferencesState
import `in`.hxdev.auroraflix.music.model.SongDto
import `in`.hxdev.auroraflix.ui.components.AuroraGlassCircleButton
import `in`.hxdev.auroraflix.ui.components.AuroraPosterImage
import `in`.hxdev.auroraflix.ui.components.auroraPureGlass
import `in`.hxdev.auroraflix.ui.theme.AuroraCyan
import `in`.hxdev.auroraflix.ui.theme.GoldBorder
import `in`.hxdev.auroraflix.ui.theme.GoldBright
import `in`.hxdev.auroraflix.ui.theme.GoldDeep
import `in`.hxdev.auroraflix.ui.theme.GoldInk
import `in`.hxdev.auroraflix.ui.theme.GoldPrimary
import `in`.hxdev.auroraflix.ui.theme.ObsidianBg
import `in`.hxdev.auroraflix.ui.theme.ObsidianCard
import `in`.hxdev.auroraflix.ui.theme.ObsidianElevated
import `in`.hxdev.auroraflix.ui.theme.StatusDanger
import `in`.hxdev.auroraflix.ui.theme.StatusEmerald
import `in`.hxdev.auroraflix.ui.theme.TextPrimary
import `in`.hxdev.auroraflix.ui.theme.TextSecondary
import `in`.hxdev.auroraflix.util.formatDurationMs
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@Composable
fun MusicStageOverlay(
    uiState: MusicUiState,
    prefs: MusicPreferencesState,
    spectrumBars36: FloatArray,
    offlineSongIds: Set<String>,
    downloadingSongIds: Set<String>,
    controller: MusicPlaybackController,
    onOpenAlbum: (String) -> Unit,
    onOpenArtist: (String) -> Unit,
    onHandoffSong: ((SongDto, Long) -> Unit)? = null,
) {
    val song = uiState.currentTrack
    val visible = uiState.expandedStage && song != null

    AnimatedVisibility(
        visible = visible,
        enter = fadeIn(tween(220)) + slideInVertically(tween(260)) { it / 8 },
        exit = fadeOut(tween(180)) + slideOutVertically(tween(220)) { it / 8 },
    ) {
        if (song == null) return@AnimatedVisibility

        // -1 = Centered Hero Stage, 0 = Lyrics, 1 = Queue, 2 = EQ & FX
        var activeTab by remember { mutableIntStateOf(-1) }
        var sleepSheetOpen by remember { mutableStateOf(false) }
        var playlistPickerSong by remember { mutableStateOf<SongDto?>(null) }

        BackHandler(enabled = sleepSheetOpen) { sleepSheetOpen = false }
        BackHandler(enabled = playlistPickerSong != null) { playlistPickerSong = null }
        BackHandler(enabled = !sleepSheetOpen && playlistPickerSong == null && activeTab >= 0) { activeTab = -1 }
        BackHandler(enabled = !sleepSheetOpen && playlistPickerSong == null && activeTab < 0) {
            controller.setExpandedStage(false)
        }

        val isLiked = uiState.likedIds.contains(song.id)
        val isOffline = offlineSongIds.contains(song.id)
        val isDownloading = downloadingSongIds.contains(song.id)

        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(ObsidianBg),
        ) {
            // Web-matched ambient backdrop with blurred cover tint + gold/cyan radial orbs
            AuroraOrbBackdrop(coverUrl = song.bestCoverUrl())

            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .statusBarsPadding()
                    .navigationBarsPadding()
                    .padding(horizontal = 16.dp, vertical = 6.dp),
            ) {
                // Web NowPlayingStage Drag Handle Pill + Drag-to-Dismiss Header
                var headerDragY by remember { mutableFloatStateOf(0f) }
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .pointerInput(Unit) {
                            detectVerticalDragGestures(
                                onDragStart = { headerDragY = 0f },
                                onDragEnd = {
                                    if (headerDragY > 100f) {
                                        activeTab = -1
                                        controller.setExpandedStage(false)
                                    }
                                    headerDragY = 0f
                                },
                                onVerticalDrag = { _, dy -> headerDragY += dy },
                            )
                        },
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Box(
                        modifier = Modifier
                            .padding(top = 2.dp, bottom = 6.dp)
                            .width(42.dp)
                            .height(4.dp)
                            .clip(RoundedCornerShape(999.dp))
                            .background(GoldBorder),
                    )

                    Box(modifier = Modifier.fillMaxWidth()) {
                        AuroraGlassCircleButton(
                            onClick = {
                                if (activeTab >= 0) activeTab = -1 else controller.setExpandedStage(false)
                            },
                            size = 40.dp,
                            modifier = Modifier.align(Alignment.CenterStart),
                        ) {
                            Icon(Icons.Rounded.KeyboardArrowDown, contentDescription = "Minimize", tint = TextPrimary)
                        }

                        Column(
                            horizontalAlignment = Alignment.CenterHorizontally,
                            modifier = Modifier
                                .align(Alignment.Center)
                                .padding(horizontal = 96.dp)
                                .clickable {
                                    if (song.album.id.isNotBlank()) {
                                        controller.setExpandedStage(false)
                                        onOpenAlbum(song.album.id)
                                    } else {
                                        activeTab = if (activeTab == 1) -1 else 1
                                    }
                                },
                        ) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                                if (uiState.playing) {
                                    EqBarsIndicator(active = true, barHeight = 10.dp, barWidth = 2.dp)
                                }
                                Text(
                                    text = "NOW PLAYING",
                                    color = GoldBright,
                                    fontSize = 10.sp,
                                    fontWeight = FontWeight.Bold,
                                    letterSpacing = 1.2.sp,
                                )
                            }
                            Text(
                                text = uiState.playContextLabel,
                                color = TextSecondary,
                                fontSize = 12.sp,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }

                        // Web Header Right Circles: Taste Radio + Offline Vault + Cross-Device Handoff
                        Row(
                            modifier = Modifier.align(Alignment.CenterEnd),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            if (onHandoffSong != null) {
                                AuroraGlassCircleButton(
                                    onClick = { onHandoffSong(song, uiState.positionMs) },
                                    size = 38.dp,
                                ) {
                                    Icon(Icons.Rounded.Devices, contentDescription = "Continue on Another Device", tint = GoldBright, modifier = Modifier.size(18.dp))
                                }
                            }
                            AuroraGlassCircleButton(
                                onClick = { controller.startRadioFromSong(song) },
                                size = 38.dp,
                            ) {
                                Icon(Icons.Rounded.Radio, contentDescription = "Start Radio", tint = GoldBright, modifier = Modifier.size(18.dp))
                            }
                            AuroraGlassCircleButton(
                                onClick = {
                                    if (isOffline) controller.removeOffline(song.id) else controller.downloadOffline(song)
                                },
                                size = 38.dp,
                                accentRim = isOffline,
                            ) {
                                when {
                                    isDownloading -> CircularProgressIndicator(color = GoldBright, strokeWidth = 2.dp, modifier = Modifier.size(16.dp))
                                    isOffline -> Icon(Icons.Rounded.CheckCircle, contentDescription = "Saved Offline", tint = StatusEmerald, modifier = Modifier.size(18.dp))
                                    else -> Icon(Icons.Rounded.Download, contentDescription = "Save Offline", tint = TextPrimary, modifier = Modifier.size(18.dp))
                                }
                            }
                        }
                    }
                }

                // Segmented Sub-Tab Strip (Player | Lyrics | Queue | EQ & FX)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = 8.dp)
                        .auroraPureGlass(RoundedCornerShape(16.dp))
                        .padding(4.dp),
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    val tabs = listOf(
                        -1 to "Player",
                        0 to "Lyrics",
                        1 to "Queue (${uiState.queue.size})",
                        2 to "EQ & FX",
                    )
                    tabs.forEach { (idx, label) ->
                        val selected = activeTab == idx
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .clip(RoundedCornerShape(12.dp))
                                .background(if (selected) GoldPrimary else Color.Transparent)
                                .clickable { activeTab = idx }
                                .padding(horizontal = 4.dp, vertical = 8.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Text(
                                    text = label,
                                    color = if (selected) GoldInk else TextSecondary,
                                    fontSize = 12.sp,
                                    fontWeight = if (selected) FontWeight.Bold else FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                if (idx == 2 && (prefs.eqEnabled || prefs.deepBassActive)) {
                                    Box(
                                        modifier = Modifier
                                            .size(6.dp)
                                            .clip(CircleShape)
                                            .background(if (selected) GoldInk else if (prefs.deepBassActive) StatusEmerald else GoldBright),
                                    )
                                }
                            }
                        }
                    }
                }

                // Active Stage Body
                Box(modifier = Modifier.weight(1f).fillMaxWidth()) {
                    when (activeTab) {
                        -1 -> CenteredMainPlayerView(
                            song = song,
                            uiState = uiState,
                            prefs = prefs,
                            spectrumBars36 = spectrumBars36,
                            isLiked = isLiked,
                            isOffline = isOffline,
                            isDownloading = isDownloading,
                            controller = controller,
                            onOpenAlbum = {
                                if (song.album.id.isNotBlank()) {
                                    controller.setExpandedStage(false)
                                    onOpenAlbum(song.album.id)
                                }
                            },
                            onOpenArtist = {
                                val aid = song.primaryArtistId()
                                if (aid.isNotBlank()) {
                                    controller.setExpandedStage(false)
                                    onOpenArtist(aid)
                                }
                            },
                            onOpenPlaylistPicker = { playlistPickerSong = song },
                            onOpenSleepSheet = { sleepSheetOpen = true },
                            onOpenTab = { activeTab = it },
                        )
                        0 -> SyncedLyricsPanel(
                            uiState = uiState,
                            onSeekLine = { ms -> controller.seekTo(ms) },
                        )
                        1 -> UpNextQueuePanel(
                            uiState = uiState,
                            prefs = prefs,
                            controller = controller,
                        )
                        2 -> EqualizerAndDspPanel(
                            uiState = uiState,
                            prefs = prefs,
                            spectrumBars36 = spectrumBars36,
                            controller = controller,
                        )
                    }
                }
            }

            if (sleepSheetOpen) {
                SleepTimerDialog(
                    activeMode = uiState.sleepMode,
                    remainingSec = uiState.sleepRemainingSec,
                    onSelect = { mode ->
                        controller.setSleepTimer(mode)
                        sleepSheetOpen = false
                    },
                    onDismiss = { sleepSheetOpen = false },
                )
            }

            PlaylistPickerDialog(
                song = playlistPickerSong,
                playlists = uiState.playlists,
                onDismiss = { playlistPickerSong = null },
                onPickPlaylist = { pid, target -> controller.addSongToPlaylist(pid, target) },
                onCreateNewPlaylist = { name, target -> controller.createPlaylist(name, "", target) },
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun CenteredMainPlayerView(
    song: SongDto,
    uiState: MusicUiState,
    prefs: MusicPreferencesState,
    spectrumBars36: FloatArray,
    isLiked: Boolean,
    isOffline: Boolean,
    isDownloading: Boolean,
    controller: MusicPlaybackController,
    onOpenAlbum: () -> Unit,
    onOpenArtist: () -> Unit,
    onOpenPlaylistPicker: () -> Unit,
    onOpenSleepSheet: () -> Unit,
    onOpenTab: (Int) -> Unit,
) {
    val scope = rememberCoroutineScope()
    var gestureFeedback by remember { mutableStateOf<String?>(null) }
    var showRemaining by remember { mutableStateOf(false) }
    var scrubbing by remember { mutableStateOf(false) }
    var scrubMs by remember { mutableFloatStateOf(0f) }

    fun flashGesture(msg: String) {
        gestureFeedback = msg
        scope.launch {
            delay(850L)
            if (gestureFeedback == msg) gestureFeedback = null
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState()),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        // Hero Album Cover with Swipe, Double-Tap & Web Frosted Corner Source Pill
        BoxWithConstraints(
            modifier = Modifier.fillMaxWidth(),
            contentAlignment = Alignment.Center,
        ) {
            val artSize = minOf(maxWidth * 0.70f, 276.dp).coerceAtLeast(176.dp)
            var dragX by remember { mutableFloatStateOf(0f) }
            val cover = song.bestCoverUrl()

            Box(
                modifier = Modifier
                    .size(artSize)
                    .then(
                        if (uiState.playing) {
                            Modifier.shadow(
                                elevation = 24.dp,
                                shape = RoundedCornerShape(22.dp),
                                ambientColor = GoldPrimary.copy(alpha = 0.38f),
                                spotColor = GoldBright.copy(alpha = 0.32f),
                            )
                        } else {
                            Modifier
                        },
                    )
                    .auroraPureGlass(RoundedCornerShape(22.dp), strong = true, accentRim = prefs.deepBassActive || uiState.playing)
                    .pointerInput(song.id) {
                        detectHorizontalDragGestures(
                            onDragStart = { dragX = 0f },
                            onDragEnd = {
                                if (dragX <= -90f) {
                                    controller.nextTrack(false)
                                    flashGesture("Next Track")
                                } else if (dragX >= 90f) {
                                    controller.previousTrack()
                                    flashGesture("Previous Track")
                                }
                                dragX = 0f
                            },
                            onHorizontalDrag = { _, dx -> dragX += dx },
                        )
                    }
                    .pointerInput(song.id) {
                        detectTapGestures(
                            onDoubleTap = { pos ->
                                val w = size.width.toFloat().coerceAtLeast(1f)
                                when {
                                    pos.x < w * 0.34f -> {
                                        controller.seekBy(-10_000L)
                                        flashGesture("-10s")
                                    }
                                    pos.x > w * 0.66f -> {
                                        controller.seekBy(10_000L)
                                        flashGesture("+10s")
                                    }
                                    else -> {
                                        controller.toggleLike(song)
                                        flashGesture(if (isLiked) "Unliked" else "Liked")
                                    }
                                }
                            },
                        )
                    },
                contentAlignment = Alignment.Center,
            ) {
                if (cover.isNotBlank()) {
                    AuroraPosterImage(
                        primaryUrl = cover,
                        fallbackUrl = cover,
                        title = song.name,
                        modifier = Modifier.fillMaxSize().clip(RoundedCornerShape(22.dp)),
                    )
                } else {
                    Icon(Icons.Rounded.MusicNote, contentDescription = null, tint = GoldBright, modifier = Modifier.size(64.dp))
                }

                // Web stage-badge-overlay overlaid at bottom-left of album cover
                Row(
                    modifier = Modifier
                        .align(Alignment.BottomStart)
                        .padding(10.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color(0xB8080A10))
                        .border(
                            width = 1.dp,
                            color = if (isOffline) StatusEmerald.copy(alpha = 0.6f) else GoldBorder,
                            shape = RoundedCornerShape(999.dp),
                        )
                        .clickable {
                            if (isOffline) controller.removeOffline(song.id) else controller.downloadOffline(song)
                        }
                        .padding(horizontal = 9.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(6.dp)
                            .clip(CircleShape)
                            .background(if (isOffline) StatusEmerald else GoldBright),
                    )
                    Text(
                        text = when {
                            isOffline -> "OFFLINE READY"
                            isDownloading -> "SAVING OFFLINE..."
                            prefs.preferProxy -> "${prefs.bitrate.removeSuffix("kbps")}K · RANGE PROXY"
                            else -> "${prefs.bitrate.removeSuffix("kbps")}K · DIRECT CDN"
                        },
                        color = if (isOffline) StatusEmerald else GoldBright,
                        fontSize = 9.5.sp,
                        fontWeight = FontWeight.ExtraBold,
                        letterSpacing = 0.5.sp,
                    )
                }

                if (gestureFeedback != null) {
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(20.dp))
                            .background(Color(0xCC05070B))
                            .border(1.dp, GoldBright, RoundedCornerShape(20.dp))
                            .padding(horizontal = 16.dp, vertical = 8.dp),
                    ) {
                        Text(gestureFeedback.orEmpty(), color = GoldBright, fontWeight = FontWeight.ExtraBold, fontSize = 14.sp)
                    }
                }
            }
        }

        // Compact 36-Bar Live FFT Visualizer in Frosted Card (taps straight to 10-Band EQ)
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(62.dp)
                .auroraPureGlass(RoundedCornerShape(16.dp), strong = false, accentRim = prefs.eqEnabled)
                .clickable { onOpenTab(2) }
                .padding(horizontal = 12.dp, vertical = 8.dp),
        ) {
            AuroraSpectrumCanvas(
                bars = spectrumBars36,
                playing = uiState.playing,
                modifier = Modifier.fillMaxSize(),
            )
        }

        // Track Title + Artist + Like & Add Playlist 42dp Glass Circles
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = song.name,
                    color = TextPrimary,
                    fontSize = 21.sp,
                    fontWeight = FontWeight.ExtraBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.clickable(onClick = onOpenAlbum),
                )
                Text(
                    text = song.primaryArtistText(),
                    color = TextSecondary,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.clickable(onClick = onOpenArtist),
                )
            }
            Spacer(Modifier.width(12.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                AuroraGlassCircleButton(
                    onClick = { controller.toggleLike(song) },
                    size = 42.dp,
                    accentRim = isLiked,
                ) {
                    Icon(
                        imageVector = if (isLiked) Icons.Rounded.Favorite else Icons.Rounded.FavoriteBorder,
                        contentDescription = "Like",
                        tint = if (isLiked) GoldBright else TextPrimary,
                        modifier = Modifier.size(20.dp),
                    )
                }
                AuroraGlassCircleButton(
                    onClick = onOpenPlaylistPicker,
                    size = 42.dp,
                ) {
                    Icon(Icons.AutoMirrored.Rounded.PlaylistAdd, contentDescription = "Add to Playlist", tint = TextPrimary, modifier = Modifier.size(20.dp))
                }
            }
        }

        // Scrubber Bar & Clickable Remaining Time
        Column(modifier = Modifier.fillMaxWidth()) {
            val maxDur = uiState.durationMs.coerceAtLeast(1000L).toFloat()
            val curVal = if (scrubbing) scrubMs else uiState.positionMs.toFloat().coerceIn(0f, maxDur)
            AuroraSleekSlider(
                value = curVal,
                onValueChange = {
                    scrubbing = true
                    scrubMs = it
                },
                onValueChangeFinished = {
                    scrubbing = false
                    controller.seekTo(scrubMs.toLong())
                },
                valueRange = 0f..maxDur,
                thumbSize = 14.dp,
                trackHeight = 4.5.dp,
                inactiveTrackAlpha = 0.18f,
                modifier = Modifier.fillMaxWidth(),
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(formatDurationMs(curVal.toLong()), color = TextSecondary, fontSize = 11.5.sp, fontWeight = FontWeight.Medium)
                Text(
                    text = if (showRemaining) {
                        "-${formatDurationMs((uiState.durationMs - curVal.toLong()).coerceAtLeast(0L))}"
                    } else {
                        formatDurationMs(uiState.durationMs)
                    },
                    color = TextSecondary,
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.Medium,
                    modifier = Modifier.clickable { showRemaining = !showRemaining },
                )
            }
        }

        // Hero Transport Row with Active Dot Signifiers under Shuffle & Repeat
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceEvenly,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                IconButton(
                    onClick = { controller.toggleShuffle() },
                    modifier = Modifier.size(44.dp),
                ) {
                    Icon(Icons.Rounded.Shuffle, contentDescription = "Shuffle", tint = if (uiState.shuffle) GoldBright else TextSecondary)
                }
                Box(
                    modifier = Modifier
                        .size(4.dp)
                        .clip(CircleShape)
                        .background(if (uiState.shuffle) GoldBright else Color.Transparent),
                )
            }

            AuroraGlassCircleButton(
                onClick = { controller.previousTrack() },
                size = 46.dp,
            ) {
                Icon(Icons.Rounded.SkipPrevious, contentDescription = "Previous", tint = TextPrimary, modifier = Modifier.size(26.dp))
            }

            Box(
                modifier = Modifier
                    .size(62.dp)
                    .shadow(16.dp, CircleShape, ambientColor = GoldPrimary.copy(alpha = 0.45f), spotColor = GoldBright.copy(alpha = 0.4f))
                    .clip(CircleShape)
                    .background(Brush.verticalGradient(listOf(GoldBright, GoldPrimary, GoldDeep)))
                    .border(1.5.dp, Color.White.copy(alpha = 0.65f), CircleShape)
                    .clickable { controller.togglePlayPause() },
                contentAlignment = Alignment.Center,
            ) {
                when {
                    uiState.buffering -> CircularProgressIndicator(color = GoldInk, strokeWidth = 2.5.dp, modifier = Modifier.size(24.dp))
                    uiState.playing -> Icon(Icons.Rounded.Pause, contentDescription = "Pause", tint = GoldInk, modifier = Modifier.size(30.dp))
                    else -> Icon(Icons.Rounded.PlayArrow, contentDescription = "Play", tint = GoldInk, modifier = Modifier.size(32.dp))
                }
            }

            AuroraGlassCircleButton(
                onClick = { controller.nextTrack(false) },
                size = 46.dp,
            ) {
                Icon(Icons.Rounded.SkipNext, contentDescription = "Next", tint = TextPrimary, modifier = Modifier.size(26.dp))
            }

            val repOn = uiState.repeatMode != MusicRepeatMode.OFF
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                IconButton(
                    onClick = { controller.cycleRepeatMode() },
                    modifier = Modifier.size(44.dp),
                ) {
                    Icon(
                        imageVector = if (uiState.repeatMode == MusicRepeatMode.ONE) Icons.Rounded.RepeatOne else Icons.Rounded.Repeat,
                        contentDescription = "Repeat",
                        tint = if (repOn) GoldBright else TextSecondary,
                    )
                }
                Box(
                    modifier = Modifier
                        .size(4.dp)
                        .clip(CircleShape)
                        .background(if (repOn) GoldBright else Color.Transparent),
                )
            }
        }

        // Web-Matched Bottom Stage Utility Pills Row (Deep Bass | Speed | Bitrate | Sleep | Route)
        FlowRow(
            modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            StageUtilityChip(
                icon = Icons.Rounded.GraphicEq,
                label = "Deep Bass",
                active = prefs.deepBassActive,
                activeColor = GoldPrimary,
                onClick = { controller.toggleDeepBass() },
            )
            StageUtilityChip(
                icon = Icons.Rounded.Speed,
                label = MusicQueueHelper.formatSpeedLabel(prefs.playbackSpeed),
                active = kotlin.math.abs(prefs.playbackSpeed - 1.0f) > 0.05f,
                onClick = { controller.cyclePlaybackSpeed() },
            )
            StageUtilityChip(
                icon = Icons.Rounded.HighQuality,
                label = "${prefs.bitrate.removeSuffix("kbps")}k",
                active = prefs.bitrate == "320kbps",
                onClick = { controller.cycleBitrate() },
            )
            StageUtilityChip(
                icon = Icons.Rounded.Nightlight,
                label = when {
                    uiState.sleepRemainingSec > 0 -> formatDurationMs(uiState.sleepRemainingSec * 1000L)
                    uiState.sleepMode == MusicSleepTimerMode.TRACK -> "End Track"
                    else -> "Sleep"
                },
                active = uiState.sleepMode != MusicSleepTimerMode.OFF,
                activeColor = AuroraCyan,
                onClick = onOpenSleepSheet,
            )
            StageUtilityChip(
                icon = Icons.Rounded.Public,
                label = if (prefs.preferProxy) "Proxy" else "CDN",
                active = prefs.preferProxy,
                activeColor = StatusEmerald,
                onClick = { controller.setPreferProxy(!prefs.preferProxy) },
            )
        }
        Spacer(Modifier.height(6.dp))
    }
}

@Composable
private fun StageUtilityChip(
    icon: ImageVector,
    label: String,
    active: Boolean,
    activeColor: Color = GoldPrimary,
    onClick: () -> Unit,
) {
    val bgColor = if (active) activeColor.copy(alpha = 0.22f) else Color.White.copy(alpha = 0.07f)
    val borderColor = if (active) activeColor.copy(alpha = 0.72f) else Color.White.copy(alpha = 0.14f)
    val contentTint = if (active) activeColor else TextPrimary

    Row(
        modifier = Modifier
            .clip(RoundedCornerShape(999.dp))
            .background(bgColor)
            .border(1.dp, borderColor, RoundedCornerShape(999.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 9.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Icon(icon, null, tint = if (active && activeColor == GoldPrimary) GoldBright else contentTint, modifier = Modifier.size(13.dp))
        Text(
            text = label,
            color = if (active && activeColor == GoldPrimary) GoldBright else contentTint,
            fontSize = 11.sp,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            softWrap = false,
        )
    }
}

@Composable
private fun SyncedLyricsPanel(
    uiState: MusicUiState,
    onSeekLine: (Long) -> Unit,
) {
    val listState = rememberLazyListState()
    LaunchedEffect(uiState.activeLyricIndex) {
        val idx = uiState.activeLyricIndex
        if (idx >= 0 && uiState.lyricsLines.isNotEmpty()) {
            listState.animateScrollToItem((idx - 2).coerceAtLeast(0))
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .auroraPureGlass(RoundedCornerShape(20.dp), strong = true)
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        // Web-matched Provider & Mode Status Header
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Row(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(GoldPrimary.copy(alpha = 0.16f))
                    .border(1.dp, GoldBorder, RoundedCornerShape(999.dp))
                    .padding(horizontal = 10.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                Text(
                    text = if (uiState.lyricsLines.isNotEmpty()) {
                        "${uiState.lyricsSource.ifBlank { "LRC" }.uppercase()} · SYNCED TAP-TO-SEEK"
                    } else {
                        "LYRICS STUDIO"
                    },
                    color = GoldBright,
                    fontSize = 10.5.sp,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = 0.6.sp,
                )
            }
            if (uiState.lyricsLines.isNotEmpty()) {
                Text(
                    text = "${uiState.lyricsLines.size} lines",
                    color = TextSecondary,
                    fontSize = 11.sp,
                )
            }
        }

        Box(modifier = Modifier.weight(1f).fillMaxWidth()) {
            when {
                uiState.lyricsLoading -> {
                    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(color = GoldBright)
                    }
                }
                uiState.lyricsLines.isNotEmpty() -> {
                    LazyColumn(
                        state = listState,
                        contentPadding = PaddingValues(vertical = 18.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        itemsIndexed(uiState.lyricsLines) { idx, line ->
                            val active = idx == uiState.activeLyricIndex
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(12.dp))
                                    .background(if (active) GoldPrimary.copy(alpha = 0.16f) else Color.Transparent)
                                    .then(
                                        if (active) Modifier.border(1.dp, GoldBright.copy(alpha = 0.45f), RoundedCornerShape(12.dp)) else Modifier,
                                    )
                                    .clickable { onSeekLine(line.timeMs) }
                                    .padding(vertical = 10.dp, horizontal = 12.dp),
                            ) {
                                Text(
                                    text = line.text,
                                    color = if (active) GoldBright else TextSecondary.copy(alpha = 0.78f),
                                    fontSize = if (active) 20.sp else 16.sp,
                                    fontWeight = if (active) FontWeight.ExtraBold else FontWeight.Medium,
                                    lineHeight = if (active) 27.sp else 23.sp,
                                )
                            }
                        }
                    }
                }
                uiState.lyricsPlain.isNotBlank() -> {
                    Column(modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
                        Text(
                            text = uiState.lyricsPlain,
                            color = TextPrimary,
                            fontSize = 15.sp,
                            lineHeight = 25.sp,
                        )
                    }
                }
                else -> {
                    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        Text("Lyrics unavailable for this track.", color = TextSecondary, textAlign = TextAlign.Center)
                    }
                }
            }
        }
    }
}

@Composable
private fun UpNextQueuePanel(
    uiState: MusicUiState,
    prefs: MusicPreferencesState,
    controller: MusicPlaybackController,
) {
    var savePlaylistName by remember { mutableStateOf("") }
    val upNextCount = (uiState.queue.size - 1 - uiState.queueIndex).coerceAtLeast(0)

    Column(
        modifier = Modifier
            .fillMaxSize()
            .auroraPureGlass(RoundedCornerShape(20.dp), strong = true)
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        // Web QueuePanel Header: UPCOMING RADIO & QUEUE + Radio ON/OFF + Clear Next
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = "UPCOMING RADIO & QUEUE",
                    color = GoldBright,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.ExtraBold,
                    letterSpacing = 0.8.sp,
                )
                Text(
                    text = "${uiState.queue.size} tracks · ${uiState.playContextLabel}",
                    color = TextSecondary,
                    fontSize = 12.sp,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(if (prefs.autoplayRadio) GoldPrimary else Color.White.copy(alpha = 0.08f))
                        .border(1.dp, if (prefs.autoplayRadio) GoldBright else GoldBorder, RoundedCornerShape(999.dp))
                        .clickable { controller.toggleAutoplayRadio() }
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                ) {
                    Text(
                        text = if (prefs.autoplayRadio) "Radio ON" else "Radio OFF",
                        color = if (prefs.autoplayRadio) GoldInk else TextPrimary,
                        fontSize = 11.sp,
                        fontWeight = FontWeight.Bold,
                    )
                }
                if (upNextCount > 0) {
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(Color.White.copy(alpha = 0.08f))
                            .border(1.dp, GoldBorder.copy(alpha = 0.45f), RoundedCornerShape(999.dp))
                            .clickable { controller.clearUpcomingQueue() }
                            .padding(horizontal = 10.dp, vertical = 6.dp),
                    ) {
                        Text("Clear Next", color = TextPrimary, fontSize = 11.sp, fontWeight = FontWeight.SemiBold)
                    }
                }
            }
        }

        // Web Inline Save Queue as Playlist Bar
        if (uiState.queue.isNotEmpty()) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                OutlinedTextField(
                    value = savePlaylistName,
                    onValueChange = { savePlaylistName = it },
                    placeholder = { Text("Save queue as playlist...", fontSize = 12.sp) },
                    singleLine = true,
                    shape = RoundedCornerShape(999.dp),
                    colors = OutlinedTextFieldDefaults.colors(
                        focusedBorderColor = GoldBright,
                        unfocusedBorderColor = GoldBorder.copy(alpha = 0.5f),
                        focusedTextColor = TextPrimary,
                        unfocusedTextColor = TextPrimary,
                    ),
                    modifier = Modifier.weight(1f),
                )
                Button(
                    onClick = {
                        val name = savePlaylistName.trim()
                        if (name.isNotBlank()) {
                            controller.saveQueueAsPlaylist(name)
                            savePlaylistName = ""
                        }
                    },
                    enabled = savePlaylistName.isNotBlank(),
                    colors = ButtonDefaults.buttonColors(containerColor = GoldPrimary, contentColor = GoldInk),
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                ) {
                    Text("Save", fontWeight = FontWeight.Bold, fontSize = 12.sp)
                }
            }
        }

        LazyColumn(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            itemsIndexed(uiState.queue, key = { idx, s -> "${idx}_${s.id}" }) { idx, track ->
                val isCur = idx == uiState.queueIndex
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(if (isCur) GoldPrimary.copy(alpha = 0.14f) else Color.White.copy(alpha = 0.045f))
                        .border(1.dp, if (isCur) GoldBright else Color.White.copy(alpha = 0.08f), RoundedCornerShape(12.dp))
                        .clickable { controller.playQueueIndex(idx) }
                        .padding(horizontal = 9.dp, vertical = 7.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    // Web-matched 40dp cover thumbnail with active eq overlay
                    Box(
                        modifier = Modifier
                            .size(40.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .background(ObsidianElevated),
                        contentAlignment = Alignment.Center,
                    ) {
                        val cover = track.bestCoverUrl()
                        if (cover.isNotBlank()) {
                            AuroraPosterImage(cover, cover, track.name, Modifier.fillMaxSize())
                        } else {
                            Icon(Icons.Rounded.MusicNote, null, tint = GoldBright, modifier = Modifier.size(18.dp))
                        }
                        if (isCur) {
                            Box(
                                modifier = Modifier.fillMaxSize().background(Color(0x7805070B)),
                                contentAlignment = Alignment.Center,
                            ) {
                                EqBarsIndicator(active = uiState.playing, barHeight = 13.dp, barWidth = 2.5.dp)
                            }
                        }
                    }

                    Spacer(Modifier.width(10.dp))

                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = track.name,
                            color = if (isCur) GoldBright else TextPrimary,
                            fontSize = 13.sp,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            text = buildString {
                                append(track.primaryArtistText())
                                if (track.duration > 0) append(" · ").append(formatDurationMs(track.duration * 1000L))
                            },
                            color = TextSecondary,
                            fontSize = 11.sp,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        if (track.reason.isNotBlank()) {
                            Text(
                                text = track.reason,
                                color = GoldBright.copy(alpha = 0.88f),
                                fontSize = 10.sp,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }

                    if (!isCur && uiState.queue.size > 1) {
                        if (idx > 0) {
                            IconButton(
                                onClick = { controller.moveQueueItem(idx, idx - 1) },
                                modifier = Modifier.size(30.dp),
                            ) {
                                Icon(Icons.Rounded.KeyboardArrowUp, contentDescription = "Move Up", tint = TextSecondary, modifier = Modifier.size(17.dp))
                            }
                        }
                        IconButton(
                            onClick = { controller.removeFromQueue(idx) },
                            modifier = Modifier.size(30.dp),
                        ) {
                            Icon(Icons.Rounded.DeleteOutline, contentDescription = "Remove", tint = StatusDanger.copy(alpha = 0.85f), modifier = Modifier.size(16.dp))
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun EqualizerAndDspPanel(
    uiState: MusicUiState,
    prefs: MusicPreferencesState,
    spectrumBars36: FloatArray,
    controller: MusicPlaybackController,
) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .auroraPureGlass(RoundedCornerShape(20.dp), strong = true)
            .verticalScroll(rememberScrollState())
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        // Web-Matched Aurora Deep Bass Amber-Cyan Gradient Card
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(16.dp))
                .background(
                    if (prefs.deepBassActive) {
                        Brush.linearGradient(listOf(GoldPrimary.copy(alpha = 0.24f), AuroraCyan.copy(alpha = 0.14f)))
                    } else {
                        Brush.linearGradient(listOf(ObsidianElevated, ObsidianElevated))
                    },
                )
                .border(1.dp, if (prefs.deepBassActive) GoldBright else GoldBorder, RoundedCornerShape(16.dp))
                .padding(12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Column(modifier = Modifier.weight(1f).padding(end = 10.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Icon(Icons.Rounded.AutoAwesome, null, tint = GoldBright, modifier = Modifier.size(16.dp))
                    Text("Aurora Deep Bass Mode", color = if (prefs.deepBassActive) GoldBright else TextPrimary, fontWeight = FontWeight.ExtraBold, fontSize = 14.sp)
                }
                Text("+6 dB 50 Hz sub-bass warmth with balanced vocal clarity", color = TextSecondary, fontSize = 11.sp)
            }
            Button(
                onClick = { controller.toggleDeepBass() },
                colors = ButtonDefaults.buttonColors(
                    containerColor = if (prefs.deepBassActive) GoldPrimary else ObsidianCard,
                    contentColor = if (prefs.deepBassActive) GoldInk else TextPrimary,
                ),
            ) {
                Text(if (prefs.deepBassActive) "ON" else "Enable", fontWeight = FontWeight.Bold)
            }
        }

        // 10-Band EQ Header + Master Switch
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column {
                Text("10-Band Audio EQ", color = TextPrimary, fontSize = 15.sp, fontWeight = FontWeight.Bold)
                Text(if (prefs.eqEnabled) "${prefs.eqPresetLabel} · Active & saved" else "Switch ON to engage biquad EQ", color = TextSecondary, fontSize = 11.sp)
            }
            Switch(
                checked = prefs.eqEnabled,
                onCheckedChange = { controller.toggleEqEnabled() },
                colors = SwitchDefaults.colors(checkedThumbColor = GoldInk, checkedTrackColor = GoldPrimary),
            )
        }

        // Web 88dp 36-Bar Live FFT Visualizer Canvas
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(88.dp)
                .auroraPureGlass(RoundedCornerShape(14.dp), accentRim = prefs.eqEnabled)
                .padding(10.dp),
        ) {
            AuroraSpectrumCanvas(bars = spectrumBars36, playing = uiState.playing, modifier = Modifier.fillMaxSize())
        }

        // Web Wrapping Preset Chips (no awkward clipping / instant access)
        FlowRow(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(7.dp),
            verticalArrangement = Arrangement.spacedBy(7.dp),
        ) {
            MusicEqPreset.entries.forEach { preset ->
                val active = prefs.eqEnabled && prefs.eqPresetLabel == preset.label
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(if (active) GoldPrimary else ObsidianCard)
                        .border(1.dp, if (active) GoldBright else GoldBorder.copy(alpha = 0.55f), RoundedCornerShape(999.dp))
                        .clickable { controller.applyEqPreset(preset) }
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                ) {
                    Text(preset.label, color = if (active) GoldInk else TextPrimary, fontSize = 11.5.sp, fontWeight = FontWeight.SemiBold)
                }
            }
        }

        // Web 2-Column Compact EQ Band Grid (.eq-bands-grid: 5 rows x 2 cards)
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            val labels = MusicEqPreset.bandLabels
            for (rowStart in labels.indices step 2) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    for (offset in 0..1) {
                        val idx = rowStart + offset
                        if (idx < labels.size) {
                            val gain = prefs.eqBandsDb.getOrElse(idx) { 0f }
                            Column(
                                modifier = Modifier
                                    .weight(1f)
                                    .clip(RoundedCornerShape(12.dp))
                                    .background(Color.White.copy(alpha = 0.045f))
                                    .border(
                                        width = 1.dp,
                                        color = if (gain != 0f && prefs.eqEnabled) GoldBorder else Color.White.copy(alpha = 0.08f),
                                        shape = RoundedCornerShape(12.dp),
                                    )
                                    .padding(horizontal = 10.dp, vertical = 8.dp),
                                verticalArrangement = Arrangement.spacedBy(3.dp),
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                ) {
                                    Text("${labels[idx]} Hz", color = TextSecondary, fontSize = 11.sp, fontWeight = FontWeight.Bold)
                                    Text(
                                        text = if (gain > 0f) "+${gain.toInt()} dB" else "${gain.toInt()} dB",
                                        color = if (gain != 0f) GoldBright else TextSecondary,
                                        fontSize = 11.sp,
                                        fontWeight = FontWeight.ExtraBold,
                                    )
                                }
                                AuroraSleekSlider(
                                    value = gain,
                                    onValueChange = { controller.setEqBand(idx, kotlin.math.round(it)) },
                                    valueRange = -12f..12f,
                                    steps = 23,
                                    thumbSize = 12.dp,
                                    trackHeight = 4.dp,
                                    inactiveTrackAlpha = 0.16f,
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            }
                        } else {
                            Spacer(Modifier.weight(1f))
                        }
                    }
                }
            }
        }

        // Player Experience & Stream Controls Card
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(14.dp))
                .background(Color.White.copy(alpha = 0.04f))
                .border(1.dp, Color.White.copy(alpha = 0.08f), RoundedCornerShape(14.dp))
                .padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text("Stream & Playback", color = TextPrimary, fontSize = 13.5.sp, fontWeight = FontWeight.Bold)

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("Audio Bitrate", color = TextSecondary, fontSize = 12.sp, fontWeight = FontWeight.Medium)
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    listOf("320kbps", "160kbps", "96kbps").forEach { br ->
                        val on = prefs.bitrate == br
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(10.dp))
                                .background(if (on) GoldPrimary else ObsidianCard)
                                .clickable { controller.setBitrate(br) }
                                .padding(horizontal = 9.dp, vertical = 5.dp),
                        ) {
                            Text(br.uppercase(), color = if (on) GoldInk else TextPrimary, fontSize = 11.sp, fontWeight = FontWeight.Bold)
                        }
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("Playback Speed", color = TextSecondary, fontSize = 12.sp, fontWeight = FontWeight.Medium)
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    listOf(0.8f, 1.0f, 1.25f, 1.5f).forEach { spd ->
                        val on = kotlin.math.abs(prefs.playbackSpeed - spd) < 0.05f
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(10.dp))
                                .background(if (on) GoldPrimary else ObsidianCard)
                                .clickable { controller.setPlaybackSpeed(spd) }
                                .padding(horizontal = 8.dp, vertical = 5.dp),
                        ) {
                            Text("${spd}x", color = if (on) GoldInk else TextPrimary, fontSize = 11.sp, fontWeight = FontWeight.Bold)
                        }
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text("Go Range Proxy Stream", color = TextPrimary, fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold)
                    Text("Route audio through Go server edge", color = TextSecondary, fontSize = 10.5.sp)
                }
                Switch(
                    checked = prefs.preferProxy,
                    onCheckedChange = { controller.setPreferProxy(it) },
                    colors = SwitchDefaults.colors(checkedThumbColor = GoldInk, checkedTrackColor = GoldPrimary),
                )
            }
        }
    }
}

@Composable
private fun SleepTimerDialog(
    activeMode: MusicSleepTimerMode,
    remainingSec: Int,
    onSelect: (MusicSleepTimerMode) -> Unit,
    onDismiss: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = ObsidianCard,
        title = {
            Text("Sleep Timer", color = TextPrimary, fontWeight = FontWeight.Bold)
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (remainingSec > 0) {
                    Text("Remaining: ${formatDurationMs(remainingSec * 1000L)}", color = AuroraCyan, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                }
                MusicSleepTimerMode.entries.forEach { mode ->
                    val active = activeMode == mode
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .background(if (active) GoldPrimary else ObsidianElevated)
                            .clickable { onSelect(mode) }
                            .padding(horizontal = 14.dp, vertical = 10.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(mode.label, color = if (active) GoldInk else TextPrimary, fontWeight = FontWeight.SemiBold)
                        if (active) Text("Active", color = GoldInk, fontSize = 12.sp, fontWeight = FontWeight.Bold)
                    }
                }
            }
        },
        confirmButton = {
            TextButton(onClick = onDismiss) { Text("Close", color = GoldBright) }
        },
    )
}
