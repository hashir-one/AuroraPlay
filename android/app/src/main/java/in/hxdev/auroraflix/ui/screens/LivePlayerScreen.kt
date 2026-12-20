package `in`.hxdev.auroraflix.ui.screens

import android.app.Activity
import android.app.PictureInPictureParams
import android.content.Context
import android.content.Intent
import android.content.pm.ActivityInfo
import android.media.AudioManager
import android.net.Uri
import android.os.Build
import android.util.Rational
import android.view.WindowManager
import androidx.activity.compose.BackHandler
import androidx.annotation.OptIn
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.List
import androidx.compose.material.icons.automirrored.rounded.OpenInNew
import androidx.compose.material.icons.automirrored.rounded.VolumeUp
import androidx.compose.material.icons.rounded.AspectRatio
import androidx.compose.material.icons.rounded.Brightness6
import androidx.compose.material.icons.rounded.Cast
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Favorite
import androidx.compose.material.icons.rounded.FavoriteBorder
import androidx.compose.material.icons.rounded.HighQuality
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.LockOpen
import androidx.compose.material.icons.rounded.PictureInPictureAlt
import androidx.compose.material.icons.rounded.RadioButtonChecked
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.SkipNext
import androidx.compose.material.icons.rounded.SkipPrevious
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.Tracks
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.exoplayer.upstream.DefaultAllocator
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import coil.Coil
import io.github.anilbeesetti.nextlib.media3ext.ffdecoder.NextRenderersFactory
import `in`.hxdev.auroraflix.data.model.LiveChannelDto
import `in`.hxdev.auroraflix.data.model.LiveEpgResponseDto
import `in`.hxdev.auroraflix.data.remote.AuroraApiClient
import `in`.hxdev.auroraflix.player.AuroraCastManager
import `in`.hxdev.auroraflix.player.LiveChannelSessionStore
import `in`.hxdev.auroraflix.player.LiveStreamHelper
import `in`.hxdev.auroraflix.ui.components.AuroraExitConfirmDialog
import `in`.hxdev.auroraflix.ui.components.AuroraPlayerDockButton
import `in`.hxdev.auroraflix.ui.components.AuroraVerticalEdgeMeter
import `in`.hxdev.auroraflix.ui.components.LiveChannelLogoBox
import `in`.hxdev.auroraflix.ui.components.PlayPauseMorphIcon
import `in`.hxdev.auroraflix.ui.theme.GoldBorder
import `in`.hxdev.auroraflix.ui.theme.GoldBright
import `in`.hxdev.auroraflix.ui.theme.GoldGlossBrush
import `in`.hxdev.auroraflix.ui.theme.GoldInk
import `in`.hxdev.auroraflix.ui.theme.GoldPrimary
import `in`.hxdev.auroraflix.ui.theme.ObsidianBg
import `in`.hxdev.auroraflix.ui.theme.ObsidianCard
import `in`.hxdev.auroraflix.ui.theme.ObsidianElevated
import `in`.hxdev.auroraflix.ui.theme.StatusDanger
import `in`.hxdev.auroraflix.ui.theme.StatusEmerald
import `in`.hxdev.auroraflix.ui.theme.TextPrimary
import `in`.hxdev.auroraflix.ui.theme.TextSecondary
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private enum class LiveSheetType {
    NONE,
    CHANNELS,
    SOURCES,
    QUALITY,
    EPG,
    CAST,
}

@OptIn(UnstableApi::class)
@Composable
fun LivePlayerScreen(
    initialChannelId: String,
    isInPictureInPicture: Boolean,
    apiClient: AuroraApiClient,
    sessionStore: LiveChannelSessionStore,
    liveDataSourceFactoryBuilder: (headersProvider: () -> Map<String, String>) -> DataSource.Factory,
    castManager: AuroraCastManager? = null,
    onBack: () -> Unit,
) {
    val context = LocalContext.current
    val activity = context as? Activity
    val scope = rememberCoroutineScope()

    var channelId by remember(initialChannelId) { mutableStateOf(initialChannelId) }
    var channelsList by remember { mutableStateOf(sessionStore.channels()) }
    var channel by remember(channelId, channelsList) {
        mutableStateOf(sessionStore.findChannel(channelId) ?: channelsList.firstOrNull { it.channelId == channelId })
    }
    var isFavorite by remember(channel?.channelId) { mutableStateOf(channel?.isFavorite == true) }
    var epgData by remember(channelId) { mutableStateOf<LiveEpgResponseDto?>(null) }

    LaunchedEffect(channelId) {
        apiClient.getLiveEpg(channelId).onSuccess { epg -> epgData = epg }
    }

    var streamIndex by remember(channelId) {
        mutableIntStateOf(LiveStreamHelper.pickInitialStreamIndex(channel?.streams.orEmpty()))
    }
    val failedStreamIndices = remember(channelId) { mutableStateListOf<Int>() }
    var failoverBanner by remember { mutableStateOf<String?>(null) }

    var buffering by remember { mutableStateOf(true) }
    var isPlaying by remember { mutableStateOf(false) }
    var playWhenReadyState by remember { mutableStateOf(true) }
    var errorMsg by remember { mutableStateOf<String?>(null) }
    var currentTracks by remember { mutableStateOf(Tracks.EMPTY) }

    var showHud by remember { mutableStateOf(true) }
    var hudInteractionTick by remember { mutableIntStateOf(0) }
    var locked by remember { mutableStateOf(false) }
    var activeSheet by remember { mutableStateOf(LiveSheetType.NONE) }
    var resizeMode by remember { mutableIntStateOf(AspectRatioFrameLayout.RESIZE_MODE_FIT) }
    var resizeBanner by remember { mutableStateOf<String?>(null) }
    var playPulseTick by remember { mutableIntStateOf(0) }
    var playHaloVisible by remember { mutableStateOf(false) }

    var meterType by remember { mutableStateOf<String?>(null) }
    var meterPercent by remember { mutableIntStateOf(50) }
    var meterHideTick by remember { mutableIntStateOf(0) }

    var showExitConfirm by remember { mutableStateOf(false) }
    var isExitingPlayer by remember { mutableStateOf(false) }

    val activeHeadersRef = remember { AtomicReference<Map<String, String>>(emptyMap()) }
    val liveDataSourceFactory = remember(liveDataSourceFactoryBuilder) {
        liveDataSourceFactoryBuilder { activeHeadersRef.get() }
    }

    val exoPlayer = remember(context) {
        val codecSelector = MediaCodecSelector { mimeType, requiresSecure, requiresTunneling ->
            val primary = MediaCodecSelector.DEFAULT.getDecoderInfos(mimeType, requiresSecure, requiresTunneling)
            if (mimeType == MimeTypes.VIDEO_DOLBY_VISION) {
                val hevcFallback = MediaCodecSelector.DEFAULT.getDecoderInfos(MimeTypes.VIDEO_H265, requiresSecure, requiresTunneling)
                (primary + hevcFallback).distinctBy { it.name }
            } else {
                primary
            }
        }
        val renderersFactory = NextRenderersFactory(context)
            .setExtensionRendererMode(DefaultRenderersFactory.EXTENSION_RENDERER_MODE_ON)
            .setEnableDecoderFallback(true)
            .setMediaCodecSelector(codecSelector)
        val loadControl = DefaultLoadControl.Builder()
            .setAllocator(DefaultAllocator(true, C.DEFAULT_BUFFER_SEGMENT_SIZE))
            .setBufferDurationsMs(4_000, 15_000, 600, 1_200)
            .setTargetBufferBytes(16 * 1024 * 1024)
            .setPrioritizeTimeOverSizeThresholds(false)
            .build()
        val audioAttributes = AudioAttributes.Builder()
            .setUsage(C.USAGE_MEDIA)
            .setContentType(C.AUDIO_CONTENT_TYPE_MOVIE)
            .build()
        ExoPlayer.Builder(context, renderersFactory)
            .setMediaSourceFactory(DefaultMediaSourceFactory(liveDataSourceFactory))
            .setLoadControl(loadControl)
            .setAudioAttributes(audioAttributes, true)
            .build()
            .apply { playWhenReady = true }
    }

    // Recover channel info if session store was empty (process restoration)
    LaunchedEffect(channelId) {
        if (channel == null) {
            apiClient.getLiveChannels(query = channelId.substringBefore('.'), limit = 40)
                .onSuccess { resp ->
                    if (resp.items.isNotEmpty()) {
                        sessionStore.setChannels(resp.items)
                        channelsList = resp.items
                        val restored = resp.items.firstOrNull { it.channelId == channelId } ?: resp.items.firstOrNull()
                        channel = restored
                        streamIndex = LiveStreamHelper.pickInitialStreamIndex(restored?.streams.orEmpty())
                    }
                }
        }
    }

    // Fullscreen immersive landscape lifecycle
    DisposableEffect(activity) {
        activity?.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
        val window = activity?.window
        if (window != null) {
            window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            WindowCompat.setDecorFitsSystemWindows(window, false)
            val ctrl = WindowInsetsControllerCompat(window, window.decorView)
            ctrl.hide(WindowInsetsCompat.Type.systemBars())
            ctrl.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        }
        onDispose {
            if (window != null) {
                window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
                WindowInsetsControllerCompat(window, window.decorView).show(WindowInsetsCompat.Type.systemBars())
            }
            activity?.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT
        }
    }

    // Load active stream whenever channel or streamIndex changes
    LaunchedEffect(channel?.channelId, streamIndex) {
        val ch = channel ?: return@LaunchedEffect
        val streams = ch.streams
        if (streams.isEmpty()) {
            buffering = false
            errorMsg = "No stream URLs available for ${ch.name}"
            return@LaunchedEffect
        }
        val safeIdx = streamIndex.coerceIn(0, streams.lastIndex)
        val st = streams[safeIdx]
        errorMsg = null
        buffering = true

        activeHeadersRef.set(LiveStreamHelper.buildStreamRequestHeaders(st))
        val mime = LiveStreamHelper.mimeTypeHintForStreamUrl(st.url)
        val itemBuilder = MediaItem.Builder().setUri(Uri.parse(st.url))
        if (!mime.isNullOrBlank()) {
            itemBuilder.setMimeType(mime)
        }
        exoPlayer.trackSelectionParameters = exoPlayer.trackSelectionParameters
            .buildUpon()
            .clearOverridesOfType(C.TRACK_TYPE_VIDEO)
            .build()
        exoPlayer.setMediaItem(itemBuilder.build())
        exoPlayer.prepare()
        exoPlayer.playWhenReady = true
    }

    val latestChannel by rememberUpdatedState(channel)
    val latestStreamIdx by rememberUpdatedState(streamIndex)

    DisposableEffect(exoPlayer) {
        val listener = object : Player.Listener {
            override fun onPlaybackStateChanged(playbackState: Int) {
                buffering = playbackState == Player.STATE_BUFFERING
                if (playbackState == Player.STATE_READY) {
                    errorMsg = null
                    failoverBanner = null
                }
            }

            override fun onIsPlayingChanged(playing: Boolean) {
                isPlaying = playing
            }

            override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
                playWhenReadyState = playWhenReady
            }

            override fun onTracksChanged(tracks: Tracks) {
                currentTracks = tracks
            }

            override fun onPlayerError(error: PlaybackException) {
                buffering = false
                val ch = latestChannel
                val curIdx = latestStreamIdx
                if (ch != null && ch.streams.isNotEmpty()) {
                    if (curIdx !in failedStreamIndices) {
                        failedStreamIndices.add(curIdx)
                    }
                    val nextIdx = LiveStreamHelper.pickNextFallbackStreamIndex(
                        streams = ch.streams,
                        currentIndex = curIdx,
                        attemptedIndices = failedStreamIndices.toSet(),
                    )
                    if (nextIdx >= 0) {
                        failoverBanner = "Source ${curIdx + 1} offline — switching to ${nextIdx + 1}/${ch.streams.size}..."
                        streamIndex = nextIdx
                        return
                    }
                }
                errorMsg = error.cause?.localizedMessage ?: error.localizedMessage ?: "Live stream offline or geo-restricted"
            }
        }
        exoPlayer.addListener(listener)
        Coil.imageLoader(context).memoryCache?.clear()
        onDispose {
            exoPlayer.removeListener(listener)
            exoPlayer.stop()
            exoPlayer.clearMediaItems()
            exoPlayer.release()
        }
    }

    LaunchedEffect(showHud, hudInteractionTick, locked, activeSheet) {
        if (showHud && activeSheet == LiveSheetType.NONE) {
            delay(4200L)
            showHud = false
        }
    }

    LaunchedEffect(playPulseTick) {
        if (playPulseTick > 0) {
            playHaloVisible = true
            delay(320L)
            playHaloVisible = false
        }
    }

    LaunchedEffect(resizeBanner) {
        if (resizeBanner != null) {
            delay(900L)
            resizeBanner = null
        }
    }

    LaunchedEffect(failoverBanner) {
        if (failoverBanner != null) {
            delay(2800L)
            failoverBanner = null
        }
    }

    LaunchedEffect(meterHideTick) {
        if (meterType != null) {
            delay(850L)
            meterType = null
        }
    }

    val audioManager = remember(context) { context.getSystemService(Context.AUDIO_SERVICE) as AudioManager }
    var currentBrightness by remember {
        mutableFloatStateOf(
            activity?.window?.attributes?.screenBrightness?.takeIf { it >= 0f } ?: 0.55f
        )
    }

    fun zapRelative(delta: Int) {
        val nextId = LiveStreamHelper.adjacentChannelId(channelsList, channelId, delta) ?: return
        val nextCh = sessionStore.findChannel(nextId) ?: channelsList.firstOrNull { it.channelId == nextId }
        failedStreamIndices.clear()
        streamIndex = LiveStreamHelper.pickInitialStreamIndex(nextCh?.streams.orEmpty())
        channelId = nextId
        activeSheet = LiveSheetType.NONE
        hudInteractionTick++
    }

    fun switchToChannel(target: LiveChannelDto) {
        failedStreamIndices.clear()
        streamIndex = LiveStreamHelper.pickInitialStreamIndex(target.streams)
        channelId = target.channelId
        channel = target
        activeSheet = LiveSheetType.NONE
        hudInteractionTick++
    }

    fun triggerAnimatedExit() {
        if (isExitingPlayer) return
        showExitConfirm = false
        exoPlayer.playWhenReady = false
        isExitingPlayer = true
    }

    BackHandler(enabled = !isInPictureInPicture && !isExitingPlayer) {
        when {
            showExitConfirm -> showExitConfirm = false
            activeSheet != LiveSheetType.NONE -> activeSheet = LiveSheetType.NONE
            locked -> {
                locked = false
                showHud = true
                hudInteractionTick++
            }
            errorMsg != null -> triggerAnimatedExit()
            else -> showExitConfirm = true
        }
    }

    val exitScale by animateFloatAsState(
        targetValue = if (isExitingPlayer) 0.84f else 1f,
        animationSpec = tween(durationMillis = 260, easing = FastOutSlowInEasing),
        label = "liveExitScale",
    )
    val exitShiftY by animateDpAsState(
        targetValue = if (isExitingPlayer) 26.dp else 0.dp,
        animationSpec = tween(durationMillis = 260, easing = FastOutSlowInEasing),
        label = "liveExitShift",
    )
    val exitVeilAlpha by animateFloatAsState(
        targetValue = if (isExitingPlayer) 1f else 0f,
        animationSpec = tween(durationMillis = 250, easing = FastOutSlowInEasing),
        label = "liveExitVeil",
    )
    val exitShiftPx = with(LocalDensity.current) { exitShiftY.toPx() }

    LaunchedEffect(isExitingPlayer) {
        if (isExitingPlayer) {
            delay(275L)
            exoPlayer.stop()
            onBack()
        }
    }

    Box(modifier = Modifier.fillMaxSize().background(ObsidianBg)) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .graphicsLayer {
                    scaleX = exitScale
                    scaleY = exitScale
                    translationY = exitShiftPx
                    alpha = 1f - (exitVeilAlpha * 0.92f)
                }
                .background(Color.Black),
        ) {
            AndroidView(
                factory = { ctx ->
                    PlayerView(ctx).apply {
                        player = exoPlayer
                        useController = false
                        keepScreenOn = true
                        setResizeMode(resizeMode)
                    }
                },
                update = { pv ->
                    if (pv.player !== exoPlayer) pv.player = exoPlayer
                    pv.setResizeMode(resizeMode)
                },
                modifier = Modifier.fillMaxSize(),
            )

            if (!isInPictureInPicture) {
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .pointerInput(locked) {
                            detectTapGestures(
                                onTap = {
                                    showHud = !showHud
                                    hudInteractionTick++
                                },
                                onDoubleTap = { pos ->
                                    if (!locked && channelsList.size > 1) {
                                        if (pos.x < size.width / 2f) zapRelative(-1) else zapRelative(+1)
                                    }
                                },
                            )
                        }
                        .pointerInput(locked) {
                            detectVerticalDragGestures { change, dragAmount ->
                                if (locked) return@detectVerticalDragGestures
                                val x = change.position.x
                                val h = size.height.coerceAtLeast(1)
                                val deltaNorm = (-dragAmount / (h * 0.72f))
                                if (x < size.width / 2f) {
                                    currentBrightness = (currentBrightness + deltaNorm).coerceIn(0.04f, 1.0f)
                                    activity?.window?.let { win ->
                                        val lp = win.attributes
                                        lp.screenBrightness = currentBrightness
                                        win.attributes = lp
                                    }
                                    meterType = "brightness"
                                    meterPercent = (currentBrightness * 100f).toInt().coerceIn(4, 100)
                                    meterHideTick++
                                } else {
                                    val maxVol = audioManager.getStreamMaxVolume(AudioManager.STREAM_MUSIC).coerceAtLeast(1)
                                    if (kotlin.math.abs(dragAmount) > 16f) {
                                        val dir = if (dragAmount < 0) AudioManager.ADJUST_RAISE else AudioManager.ADJUST_LOWER
                                        audioManager.adjustStreamVolume(AudioManager.STREAM_MUSIC, dir, 0)
                                    }
                                    val updatedVol = audioManager.getStreamVolume(AudioManager.STREAM_MUSIC)
                                    meterType = "volume"
                                    meterPercent = ((updatedVol.toFloat() / maxVol.toFloat()) * 100f).toInt().coerceIn(0, 100)
                                    meterHideTick++
                                }
                            }
                        },
                )
            }

            AnimatedVisibility(
                visible = meterType == "brightness",
                enter = fadeIn(),
                exit = fadeOut(),
                modifier = Modifier.align(Alignment.CenterStart).padding(start = 24.dp),
            ) {
                AuroraVerticalEdgeMeter(icon = Icons.Rounded.Brightness6, percent = meterPercent, label = "Brightness")
            }

            AnimatedVisibility(
                visible = meterType == "volume",
                enter = fadeIn(),
                exit = fadeOut(),
                modifier = Modifier.align(Alignment.CenterEnd).padding(end = 24.dp),
            ) {
                AuroraVerticalEdgeMeter(icon = Icons.AutoMirrored.Rounded.VolumeUp, percent = meterPercent, label = "Volume")
            }

            // Failover / Resize Pill
            (failoverBanner ?: resizeBanner)?.let { txt ->
                Box(
                    modifier = Modifier
                        .align(Alignment.TopCenter)
                        .statusBarsPadding()
                        .padding(top = 68.dp)
                        .clip(RoundedCornerShape(24.dp))
                        .background(Color(0xDC0D0D12))
                        .border(1.dp, GoldBright, RoundedCornerShape(24.dp))
                        .padding(horizontal = 18.dp, vertical = 8.dp),
                ) {
                    Text(txt, color = GoldBright, fontWeight = FontWeight.Bold, fontSize = 13.5.sp)
                }
            }

            if (buffering && errorMsg == null && (!showHud || isInPictureInPicture)) {
                CircularProgressIndicator(
                    color = GoldBright,
                    modifier = Modifier.align(Alignment.Center),
                )
            }

            // Error Overlay with Auto/Manual Backup Switcher & External VLC
            errorMsg?.let { err ->
                val ch = channel
                val activeUrl = ch?.streams?.getOrNull(streamIndex)?.url.orEmpty()
                Column(
                    modifier = Modifier
                        .align(Alignment.Center)
                        .padding(24.dp)
                        .clip(RoundedCornerShape(16.dp))
                        .background(ObsidianCard)
                        .border(1.dp, StatusDanger, RoundedCornerShape(16.dp))
                        .padding(20.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Text("Channel Stream Unavailable", color = StatusDanger, fontWeight = FontWeight.Bold, fontSize = 16.sp)
                    Spacer(Modifier.height(6.dp))
                    Text(err, color = TextSecondary, fontSize = 13.sp)
                    Spacer(Modifier.height(14.dp))
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        Button(
                            onClick = {
                                failedStreamIndices.clear()
                                errorMsg = null
                                buffering = true
                                exoPlayer.prepare()
                                exoPlayer.playWhenReady = true
                            },
                            colors = ButtonDefaults.buttonColors(containerColor = GoldPrimary, contentColor = GoldInk),
                        ) {
                            Text("Retry", fontWeight = FontWeight.Bold)
                        }
                        if (channelsList.size > 1) {
                            OutlinedButton(
                                onClick = { zapRelative(+1) },
                                border = BorderStroke(1.dp, GoldBright),
                            ) {
                                Text("Next Channel", color = GoldBright, fontWeight = FontWeight.Bold)
                            }
                        }
                        if (activeUrl.isNotBlank()) {
                            OutlinedButton(
                                onClick = {
                                    val i = Intent(Intent.ACTION_VIEW).apply {
                                        setDataAndType(Uri.parse(activeUrl), "application/x-mpegURL")
                                    }
                                    runCatching { context.startActivity(Intent.createChooser(i, "Open with VLC / External")) }
                                },
                                border = BorderStroke(1.dp, GoldBorder),
                            ) {
                                Icon(Icons.AutoMirrored.Rounded.OpenInNew, null, tint = GoldBright, modifier = Modifier.size(16.dp))
                                Spacer(Modifier.width(4.dp))
                                Text("VLC", color = GoldBright)
                            }
                        }
                    }
                }
            }

            // Live Cinema HUD
            AnimatedVisibility(
                visible = showHud && !isInPictureInPicture && activeSheet == LiveSheetType.NONE,
                enter = fadeIn(),
                exit = fadeOut(),
                modifier = Modifier.fillMaxSize(),
            ) {
                if (locked) {
                    Box(modifier = Modifier.fillMaxSize().padding(24.dp)) {
                        IconButton(
                            onClick = { locked = false; hudInteractionTick++ },
                            modifier = Modifier
                                .align(Alignment.BottomCenter)
                                .clip(CircleShape)
                                .background(Color(0xCC121218))
                                .border(1.dp, GoldBright, CircleShape),
                        ) {
                            Icon(Icons.Rounded.LockOpen, contentDescription = "Unlock Screen", tint = GoldBright)
                        }
                    }
                } else {
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .background(
                                Brush.verticalGradient(
                                    0.0f to Color(0xC4050507),
                                    0.25f to Color.Transparent,
                                    0.72f to Color.Transparent,
                                    1.0f to Color(0xDC050507),
                                )
                            )
                            .statusBarsPadding()
                            .navigationBarsPadding()
                            .padding(horizontal = 18.dp, vertical = 12.dp),
                    ) {
                        val ch = channel
                        val streams = ch?.streams.orEmpty()
                        val activeStream = streams.getOrNull(streamIndex)

                        // Top Bar
                        Row(
                            modifier = Modifier.fillMaxWidth().align(Alignment.TopCenter),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                modifier = Modifier.weight(1f),
                            ) {
                                IconButton(onClick = { if (errorMsg != null) triggerAnimatedExit() else showExitConfirm = true }) {
                                    Icon(Icons.AutoMirrored.Rounded.ArrowBack, contentDescription = "Back", tint = Color.White)
                                }
                                LiveChannelLogoBox(
                                    logoUrl = ch?.logoUrl.orEmpty(),
                                    channelName = ch?.name ?: "Live",
                                    modifier = Modifier.size(38.dp),
                                )
                                Column(modifier = Modifier.weight(1f)) {
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        Text(
                                            text = ch?.name ?: channelId,
                                            color = Color.White,
                                            fontWeight = FontWeight.Bold,
                                            fontSize = 15.sp,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                        Box(
                                            modifier = Modifier
                                                .clip(RoundedCornerShape(6.dp))
                                                .background(StatusDanger.copy(alpha = 0.85f))
                                                .padding(horizontal = 6.dp, vertical = 2.dp),
                                        ) {
                                            Text("LIVE", color = Color.White, fontSize = 9.5.sp, fontWeight = FontWeight.Black)
                                        }
                                    }
                                    val sub = buildList {
                                        if (!ch?.countryFlag.isNullOrBlank() || !ch?.countryName.isNullOrBlank()) {
                                            add("${ch?.countryFlag.orEmpty()} ${ch?.countryName.orEmpty()}".trim())
                                        }
                                        val q = activeStream?.quality?.takeIf { it.isNotBlank() } ?: ch?.primaryQuality.orEmpty()
                                        if (q.isNotBlank()) add(q)
                                        if (streams.size > 1) add("Source ${streamIndex + 1}/${streams.size}")
                                    }.joinToString("  •  ")
                                    if (sub.isNotBlank()) {
                                        Text(sub, color = GoldBright, fontSize = 11.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                    }
                                    val nowTitle = epgData?.nowShowing?.title?.takeIf { it.isNotBlank() } ?: ch?.nowShowing?.title.orEmpty()
                                    if (nowTitle.isNotBlank()) {
                                        Text(
                                            text = "Now: $nowTitle",
                                            color = Color.White.copy(alpha = 0.85f),
                                            fontSize = 10.5.sp,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                            }

                            Row(verticalAlignment = Alignment.CenterVertically) {
                                if (castManager != null) {
                                    IconButton(onClick = {
                                        castManager.discoverDevices()
                                        activeSheet = LiveSheetType.CAST
                                        hudInteractionTick++
                                    }) {
                                        Icon(Icons.Rounded.Cast, contentDescription = "Cast to TV", tint = Color.White)
                                    }
                                }
                                IconButton(onClick = {
                                    val cur = ch ?: return@IconButton
                                    val nextFav = !isFavorite
                                    isFavorite = nextFav
                                    sessionStore.updateFavorite(cur.channelId, nextFav)
                                    hudInteractionTick++
                                    scope.launch {
                                        apiClient.setLiveFavorite(cur.channelId, nextFav)
                                            .onFailure {
                                                isFavorite = !nextFav
                                                sessionStore.updateFavorite(cur.channelId, !nextFav)
                                            }
                                    }
                                }) {
                                    Icon(
                                        imageVector = if (isFavorite) Icons.Rounded.Favorite else Icons.Rounded.FavoriteBorder,
                                        contentDescription = "Favorite",
                                        tint = if (isFavorite) GoldBright else Color.White,
                                    )
                                }
                                IconButton(onClick = { locked = true; hudInteractionTick++ }) {
                                    Icon(Icons.Rounded.Lock, contentDescription = "Lock", tint = Color.White)
                                }
                                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                                    IconButton(onClick = {
                                        runCatching {
                                            activity?.enterPictureInPictureMode(
                                                PictureInPictureParams.Builder().setAspectRatio(Rational(16, 9)).build()
                                            )
                                        }
                                    }) {
                                        Icon(Icons.Rounded.PictureInPictureAlt, contentDescription = "PiP", tint = Color.White)
                                    }
                                }
                            }
                        }

                        // Center Transport (Prev Channel • Play/Pause • Next Channel)
                        val showAsPause = playWhenReadyState || isPlaying
                        val playBtnScale by animateFloatAsState(
                            targetValue = if (playHaloVisible) 0.90f else 1f,
                            animationSpec = spring(dampingRatio = Spring.DampingRatioMediumBouncy, stiffness = Spring.StiffnessMedium),
                            label = "livePlayScale",
                        )
                        Row(
                            modifier = Modifier.align(Alignment.Center),
                            horizontalArrangement = Arrangement.spacedBy(32.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            IconButton(
                                onClick = { zapRelative(-1) },
                                enabled = channelsList.size > 1,
                                modifier = Modifier.size(50.dp).clip(CircleShape).background(Color(0x77000000)),
                            ) {
                                Icon(Icons.Rounded.SkipPrevious, contentDescription = "Prev Channel", tint = Color.White, modifier = Modifier.size(30.dp))
                            }
                            Box(contentAlignment = Alignment.Center) {
                                if (buffering && playWhenReadyState) {
                                    CircularProgressIndicator(color = GoldBright, strokeWidth = 3.dp, modifier = Modifier.size(78.dp))
                                }
                                IconButton(
                                    onClick = {
                                        if (exoPlayer.playWhenReady) {
                                            exoPlayer.pause()
                                        } else {
                                            exoPlayer.seekToDefaultPosition()
                                            exoPlayer.play()
                                        }
                                        playPulseTick++
                                        hudInteractionTick++
                                    },
                                    modifier = Modifier
                                        .size(68.dp)
                                        .scale(playBtnScale)
                                        .clip(CircleShape)
                                        .background(GoldGlossBrush)
                                        .border(2.dp, GoldBright, CircleShape),
                                ) {
                                    PlayPauseMorphIcon(isPause = showAsPause, tint = GoldInk, modifier = Modifier.size(34.dp))
                                }
                            }
                            IconButton(
                                onClick = { zapRelative(+1) },
                                enabled = channelsList.size > 1,
                                modifier = Modifier.size(50.dp).clip(CircleShape).background(Color(0x77000000)),
                            ) {
                                Icon(Icons.Rounded.SkipNext, contentDescription = "Next Channel", tint = Color.White, modifier = Modifier.size(30.dp))
                            }
                        }

                        // Bottom Live Controls Dock
                        Row(
                            modifier = Modifier.fillMaxWidth().align(Alignment.BottomCenter),
                            horizontalArrangement = Arrangement.SpaceEvenly,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            AuroraPlayerDockButton(
                                icon = Icons.Rounded.RadioButtonChecked,
                                label = "Go Live",
                                onClick = {
                                    exoPlayer.seekToDefaultPosition()
                                    exoPlayer.play()
                                    hudInteractionTick++
                                },
                            )
                            AuroraPlayerDockButton(
                                icon = Icons.AutoMirrored.Rounded.List,
                                label = "Channels",
                                onClick = { activeSheet = LiveSheetType.CHANNELS; hudInteractionTick++ },
                            )
                            AuroraPlayerDockButton(
                                icon = Icons.Rounded.Schedule,
                                label = "Guide",
                                onClick = { activeSheet = LiveSheetType.EPG; hudInteractionTick++ },
                            )
                            AuroraPlayerDockButton(
                                icon = Icons.Rounded.Tune,
                                label = if (streams.size > 1) "Source ${streamIndex + 1}/${streams.size}" else "Source",
                                onClick = { activeSheet = LiveSheetType.SOURCES; hudInteractionTick++ },
                            )
                            AuroraPlayerDockButton(
                                icon = Icons.Rounded.HighQuality,
                                label = "Quality",
                                onClick = { activeSheet = LiveSheetType.QUALITY; hudInteractionTick++ },
                            )
                            AuroraPlayerDockButton(
                                icon = Icons.Rounded.AspectRatio,
                                label = when (resizeMode) {
                                    AspectRatioFrameLayout.RESIZE_MODE_FILL -> "Stretch"
                                    AspectRatioFrameLayout.RESIZE_MODE_ZOOM -> "Zoom"
                                    else -> "Fit"
                                },
                                onClick = {
                                    resizeMode = when (resizeMode) {
                                        AspectRatioFrameLayout.RESIZE_MODE_FIT -> AspectRatioFrameLayout.RESIZE_MODE_ZOOM
                                        AspectRatioFrameLayout.RESIZE_MODE_ZOOM -> AspectRatioFrameLayout.RESIZE_MODE_FILL
                                        else -> AspectRatioFrameLayout.RESIZE_MODE_FIT
                                    }
                                    resizeBanner = when (resizeMode) {
                                        AspectRatioFrameLayout.RESIZE_MODE_ZOOM -> "Aspect: Zoomed"
                                        AspectRatioFrameLayout.RESIZE_MODE_FILL -> "Aspect: Stretched"
                                        else -> "Aspect: Fit"
                                    }
                                    hudInteractionTick++
                                },
                            )
                        }
                    }
                }
            }

            // Right Side Drawers (Channels Zapper / Backup Sources / Video Quality)
            AnimatedVisibility(
                visible = activeSheet != LiveSheetType.NONE,
                enter = fadeIn(),
                exit = fadeOut(),
                modifier = Modifier.fillMaxSize(),
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .background(Color(0x77000000))
                        .clickable(
                            interactionSource = remember { MutableInteractionSource() },
                            indication = null,
                        ) { activeSheet = LiveSheetType.NONE },
                )
            }
            AnimatedVisibility(
                visible = activeSheet != LiveSheetType.NONE,
                enter = fadeIn() + slideInHorizontally(initialOffsetX = { it }),
                exit = fadeOut() + slideOutHorizontally(targetOffsetX = { it }),
                modifier = Modifier.align(Alignment.CenterEnd),
            ) {
                Column(
                    modifier = Modifier
                        .width(360.dp)
                        .fillMaxHeight()
                        .background(Color(0xF00B0B10))
                        .border(1.dp, GoldBorder)
                        .statusBarsPadding()
                        .navigationBarsPadding()
                        .clickable(
                            interactionSource = remember { MutableInteractionSource() },
                            indication = null,
                        ) {}
                        .padding(14.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = when (activeSheet) {
                                LiveSheetType.CHANNELS -> "Live Channels"
                                LiveSheetType.SOURCES -> "Stream Sources"
                                LiveSheetType.QUALITY -> "Video Bitrate"
                                LiveSheetType.EPG -> "Program Guide"
                                LiveSheetType.CAST -> "Cast Live TV"
                                LiveSheetType.NONE -> ""
                            },
                            color = GoldBright,
                            fontWeight = FontWeight.Bold,
                            fontSize = 17.sp,
                        )
                        IconButton(onClick = { activeSheet = LiveSheetType.NONE }) {
                            Icon(Icons.Rounded.Close, contentDescription = "Close", tint = TextPrimary)
                        }
                    }
                    Spacer(Modifier.height(6.dp))
                    when (activeSheet) {
                        LiveSheetType.CHANNELS -> {
                            LazyColumn(
                                modifier = Modifier.weight(1f),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                                contentPadding = PaddingValues(bottom = 12.dp),
                            ) {
                                items(channelsList, key = { "drawer_${it.channelId}" }) { item ->
                                    val selected = item.channelId == channelId
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .clip(RoundedCornerShape(12.dp))
                                            .background(if (selected) GoldPrimary.copy(alpha = 0.20f) else ObsidianElevated)
                                            .border(1.dp, if (selected) GoldBright else GoldBorder.copy(alpha = 0.45f), RoundedCornerShape(12.dp))
                                            .clickable { switchToChannel(item) }
                                            .padding(10.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        LiveChannelLogoBox(item.logoUrl, item.name, Modifier.size(38.dp))
                                        Column(modifier = Modifier.weight(1f)) {
                                            Text(item.name, color = if (selected) GoldBright else TextPrimary, fontWeight = FontWeight.Bold, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                            Text("${item.countryFlag} ${item.primaryQuality.ifBlank { "Live" }}".trim(), color = TextSecondary, fontSize = 11.sp, maxLines = 1)
                                        }
                                    }
                                }
                            }
                        }
                        LiveSheetType.SOURCES -> {
                            val streams = channel?.streams.orEmpty()
                            Column(modifier = Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                streams.forEachIndexed { idx, st ->
                                    val sel = idx == streamIndex
                                    Column(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .clip(RoundedCornerShape(12.dp))
                                            .background(if (sel) GoldPrimary.copy(alpha = 0.22f) else ObsidianElevated)
                                            .border(1.dp, if (sel) GoldBright else GoldBorder.copy(alpha = 0.45f), RoundedCornerShape(12.dp))
                                            .clickable {
                                                failedStreamIndices.clear()
                                                streamIndex = idx
                                                activeSheet = LiveSheetType.NONE
                                            }
                                            .padding(12.dp),
                                    ) {
                                        Text(
                                            text = "Source #${idx + 1}" +
                                                (if (st.quality.isNotBlank()) " • ${st.quality}" else "") +
                                                (if (st.healthStatus == "dead") " (Offline)" else if (st.latencyMs > 0) " • ${st.latencyMs}ms" else ""),
                                            color = if (sel) GoldBright else if (st.healthStatus == "dead") StatusDanger else TextPrimary,
                                            fontWeight = FontWeight.Bold,
                                            fontSize = 13.5.sp,
                                        )
                                        if (st.labels.isNotEmpty()) {
                                            Text(st.labels.joinToString(", "), color = StatusDanger, fontSize = 11.sp)
                                        }
                                        Text(st.url, color = TextSecondary, fontSize = 10.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                    }
                                }
                            }
                        }
                        LiveSheetType.QUALITY -> {
                            Column(modifier = Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                val videoGroups = currentTracks.groups.filter { it.type == C.TRACK_TYPE_VIDEO }
                                val autoSelected = videoGroups.none { grp -> (0 until grp.length).any { grp.isTrackSelected(it) } } ||
                                    exoPlayer.trackSelectionParameters.overrides[videoGroups.firstOrNull()?.mediaTrackGroup] == null
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(10.dp))
                                        .background(if (autoSelected) GoldPrimary.copy(alpha = 0.2f) else ObsidianElevated)
                                        .border(1.dp, if (autoSelected) GoldBright else GoldBorder.copy(alpha = 0.45f), RoundedCornerShape(10.dp))
                                        .clickable {
                                            exoPlayer.trackSelectionParameters = exoPlayer.trackSelectionParameters.buildUpon()
                                                .clearOverridesOfType(C.TRACK_TYPE_VIDEO)
                                                .build()
                                            activeSheet = LiveSheetType.NONE
                                        }
                                        .padding(12.dp),
                                ) {
                                    Text("Auto (Adaptive Bitrate)", color = if (autoSelected) GoldBright else TextPrimary, fontWeight = FontWeight.Bold, fontSize = 13.sp)
                                }
                                videoGroups.forEach { grp ->
                                    for (i in 0 until grp.length) {
                                        if (!grp.isTrackSupported(i)) continue
                                        val fmt = grp.getTrackFormat(i)
                                        val label = buildString {
                                            if (fmt.height > 0) append("${fmt.height}p") else append("Variant ${i + 1}")
                                            if (fmt.bitrate > 0) append(" • ${fmt.bitrate / 1000} kbps")
                                        }
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .clip(RoundedCornerShape(10.dp))
                                                .background(ObsidianElevated)
                                                .border(1.dp, GoldBorder.copy(alpha = 0.45f), RoundedCornerShape(10.dp))
                                                .clickable {
                                                    exoPlayer.trackSelectionParameters = exoPlayer.trackSelectionParameters.buildUpon()
                                                        .setOverrideForType(TrackSelectionOverride(grp.mediaTrackGroup, i))
                                                        .build()
                                                    activeSheet = LiveSheetType.NONE
                                                }
                                                .padding(12.dp),
                                        ) {
                                            Text(label, color = TextPrimary, fontWeight = FontWeight.Medium, fontSize = 13.sp)
                                        }
                                    }
                                }
                            }
                        }
                        LiveSheetType.EPG -> {
                            val progs = epgData?.programs.orEmpty()
                            if (progs.isEmpty()) {
                                val fallbackNow = epgData?.nowShowing ?: channel?.nowShowing
                                Column(modifier = Modifier.weight(1f).padding(top = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                    if (fallbackNow != null && fallbackNow.title.isNotBlank()) {
                                        Text("Now Showing", color = GoldBright, fontWeight = FontWeight.Bold, fontSize = 13.sp)
                                        Text(fallbackNow.title, color = TextPrimary, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                                        if (fallbackNow.description.isNotBlank()) {
                                            Text(fallbackNow.description, color = TextSecondary, fontSize = 12.sp)
                                        }
                                    } else {
                                        Text("No EPG schedule published for this channel yet.", color = TextSecondary, fontSize = 13.sp)
                                    }
                                }
                            } else {
                                LazyColumn(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                    items(progs.take(24)) { p ->
                                        Column(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .clip(RoundedCornerShape(12.dp))
                                                .background(ObsidianElevated)
                                                .border(1.dp, GoldBorder.copy(alpha = 0.45f), RoundedCornerShape(12.dp))
                                                .padding(10.dp),
                                        ) {
                                            Text(p.title.ifBlank { "Program" }, color = GoldBright, fontWeight = FontWeight.Bold, fontSize = 13.sp)
                                            if (p.startTime.isNotBlank()) {
                                                Text("${p.startTime.take(16).replace('T', ' ')} -> ${p.endTime.take(16).replace('T', ' ')}", color = TextSecondary, fontSize = 10.5.sp)
                                            }
                                            if (p.description.isNotBlank()) {
                                                Text(p.description, color = TextSecondary, fontSize = 11.5.sp, maxLines = 2, overflow = TextOverflow.Ellipsis)
                                            }
                                        }
                                    }
                                }
                            }
                        }
                        LiveSheetType.CAST -> {
                            val cm = castManager
                            if (cm == null) {
                                Text("Casting unavailable", color = TextSecondary, fontSize = 13.sp)
                            } else {
                                val targets by cm.devices.collectAsState()
                                val scanning by cm.scanning.collectAsState()
                                val castStatus by cm.statusMessage.collectAsState()
                                val curUrl = channel?.streams?.getOrNull(streamIndex)?.url.orEmpty()
                                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        OutlinedButton(onClick = { cm.discoverDevices() }, border = BorderStroke(1.dp, GoldBorder)) {
                                            Text(if (scanning) "Scanning TVs..." else "Rescan Wi-Fi TVs", color = GoldBright, fontSize = 12.sp)
                                        }
                                        OutlinedButton(onClick = { cm.stopCasting() }, border = BorderStroke(1.dp, GoldBorder)) {
                                            Text("Disconnect", color = TextSecondary, fontSize = 12.sp)
                                        }
                                    }
                                    if (!castStatus.isNullOrBlank()) {
                                        Text(castStatus.orEmpty(), color = StatusEmerald, fontSize = 12.sp)
                                    }
                                    LazyColumn(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                        if (targets.isEmpty() && !scanning) {
                                            item {
                                                Text("No Google Cast or DLNA Smart TVs found on Wi-Fi.", color = TextSecondary, fontSize = 12.5.sp)
                                            }
                                        } else {
                                            items(targets, key = { it.id }) { dev ->
                                                Column(
                                                    modifier = Modifier
                                                        .fillMaxWidth()
                                                        .clip(RoundedCornerShape(12.dp))
                                                        .background(ObsidianElevated)
                                                        .border(1.dp, GoldBorder.copy(alpha = 0.5f), RoundedCornerShape(12.dp))
                                                        .clickable {
                                                            if (curUrl.isNotBlank()) cm.castMedia(dev, curUrl, channel?.name ?: "Live TV")
                                                        }
                                                        .padding(12.dp),
                                                ) {
                                                    Text(dev.name, color = GoldBright, fontWeight = FontWeight.Bold, fontSize = 13.5.sp)
                                                    Text(dev.subtitle, color = TextSecondary, fontSize = 11.sp)
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                        LiveSheetType.NONE -> Unit
                    }
                }
            }

            if (exitVeilAlpha > 0.01f) {
                Box(modifier = Modifier.fillMaxSize().background(ObsidianBg.copy(alpha = exitVeilAlpha)))
            }
        }

        AuroraExitConfirmDialog(
            visible = showExitConfirm && !isExitingPlayer && !isInPictureInPicture,
            eyebrow = "Leave Live TV?",
            title = "Exit ${channel?.name ?: "Live Stream"}",
            subtitle = "Return to the Live TV channel guide?",
            badgeText = "LIVE",
            stayText = "Keep Watching",
            confirmText = "Exit",
            onDismiss = { showExitConfirm = false },
            onConfirm = { triggerAnimatedExit() },
        )
    }
}
