package `in`.hxdev.auroraflix.music.ui

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.PlaylistAdd
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Block
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.Favorite
import androidx.compose.material.icons.rounded.FavoriteBorder
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.MusicNote
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Radio
import androidx.compose.material.icons.rounded.SkipNext
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import `in`.hxdev.auroraflix.music.model.SongDto
import `in`.hxdev.auroraflix.music.model.UserPlaylistDto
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
import `in`.hxdev.auroraflix.ui.theme.ObsidianSurface
import `in`.hxdev.auroraflix.ui.theme.StatusEmerald
import `in`.hxdev.auroraflix.ui.theme.TextPrimary
import `in`.hxdev.auroraflix.ui.theme.TextSecondary
import `in`.hxdev.auroraflix.util.formatDurationMs

/**
 * Web-matched ambient radial backdrop: obsidian base + subtle faint artwork wash
 * + top-left Warm Gold orb & bottom-right Aurora Cyan orb (zero real-time blur scroll lag).
 */
@Composable
fun AuroraOrbBackdrop(
    coverUrl: String = "",
    modifier: Modifier = Modifier,
) {
    val gold = GoldPrimary
    val cyan = AuroraCyan
    val bg = ObsidianBg
    Box(
        modifier = modifier
            .fillMaxSize()
            .background(bg),
    ) {
        if (coverUrl.isNotBlank()) {
            AuroraPosterImage(
                primaryUrl = coverUrl,
                fallbackUrl = coverUrl,
                title = "",
                modifier = Modifier.fillMaxSize().alpha(0.08f),
            )
        }
        Canvas(modifier = Modifier.fillMaxSize()) {
            drawCircle(
                brush = Brush.radialGradient(
                    colors = listOf(gold.copy(alpha = 0.14f), Color.Transparent),
                    center = Offset(size.width * 0.12f, size.height * 0.08f),
                    radius = size.maxDimension * 0.52f,
                ),
                radius = size.maxDimension * 0.52f,
                center = Offset(size.width * 0.12f, size.height * 0.08f),
            )
            drawCircle(
                brush = Brush.radialGradient(
                    colors = listOf(cyan.copy(alpha = 0.11f), Color.Transparent),
                    center = Offset(size.width * 0.88f, size.height * 0.82f),
                    radius = size.maxDimension * 0.50f,
                ),
                radius = size.maxDimension * 0.50f,
                center = Offset(size.width * 0.88f, size.height * 0.82f),
            )
        }
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(
                    Brush.verticalGradient(
                        0.0f to Color.Transparent,
                        0.55f to bg.copy(alpha = 0.48f),
                        1.0f to bg.copy(alpha = 0.84f),
                    ),
                ),
        )
    }
}

/**
 * Web-matched PlaylistCoverCollage: 2x2 tile grid for playlists/mixes with >= 4 covers,
 * crisp single poster when 1-3 covers, or obsidian gold-cyan disc placeholder when empty.
 */
@Composable
fun MusicPlaylistCoverCollage(
    coverImages: List<String>,
    fallbackUrl: String = "",
    title: String = "",
    modifier: Modifier = Modifier,
    cornerRadius: Dp = 12.dp,
) {
    val cleanUrls = remember(coverImages, fallbackUrl) {
        val list = coverImages.filter { it.isNotBlank() }.distinct()
        if (list.isEmpty() && fallbackUrl.isNotBlank()) listOf(fallbackUrl) else list
    }
    val shape = RoundedCornerShape(cornerRadius)

    Box(
        modifier = modifier
            .clip(shape)
            .background(
                Brush.linearGradient(
                    listOf(
                        GoldPrimary.copy(alpha = 0.18f),
                        AuroraCyan.copy(alpha = 0.12f),
                        ObsidianElevated,
                    ),
                ),
            ),
        contentAlignment = Alignment.Center,
    ) {
        when {
            cleanUrls.size >= 4 -> {
                Column(modifier = Modifier.fillMaxSize()) {
                    Row(modifier = Modifier.weight(1f).fillMaxWidth()) {
                        AuroraPosterImage(cleanUrls[0], cleanUrls[0], title, Modifier.weight(1f).fillMaxHeight())
                        AuroraPosterImage(cleanUrls[1], cleanUrls[1], title, Modifier.weight(1f).fillMaxHeight())
                    }
                    Row(modifier = Modifier.weight(1f).fillMaxWidth()) {
                        AuroraPosterImage(cleanUrls[2], cleanUrls[2], title, Modifier.weight(1f).fillMaxHeight())
                        AuroraPosterImage(cleanUrls[3], cleanUrls[3], title, Modifier.weight(1f).fillMaxHeight())
                    }
                }
            }
            cleanUrls.isNotEmpty() -> {
                AuroraPosterImage(cleanUrls[0], cleanUrls[0], title, Modifier.fillMaxSize())
            }
            else -> {
                Icon(Icons.Rounded.MusicNote, contentDescription = title, tint = GoldBright, modifier = Modifier.size(28.dp))
            }
        }
    }
}

/**
 * Pixel-exact Web EqualizerPanel 36-bar spectrum visualizer anchored to full canvas height
 * (#B5891D bottom -> #DFC053 mid 55% -> #38BDF8 cyan peak tips) fed by live Media3 FFT bins.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AuroraSleekSlider(
    value: Float,
    onValueChange: (Float) -> Unit,
    valueRange: ClosedFloatingPointRange<Float>,
    modifier: Modifier = Modifier,
    steps: Int = 0,
    thumbSize: Dp = 14.dp,
    trackHeight: Dp = 4.dp,
    inactiveTrackAlpha: Float = 0.16f,
    onValueChangeFinished: (() -> Unit)? = null,
) {
    val sliderColors = SliderDefaults.colors(
        thumbColor = GoldBright,
        activeTrackColor = GoldPrimary,
        inactiveTrackColor = Color.White.copy(alpha = inactiveTrackAlpha),
    )
    Slider(
        value = value,
        onValueChange = onValueChange,
        onValueChangeFinished = onValueChangeFinished,
        valueRange = valueRange,
        steps = steps,
        colors = sliderColors,
        thumb = {
            Box(
                modifier = Modifier
                    .size(thumbSize)
                    .clip(CircleShape)
                    .background(GoldBright)
                    .border(2.dp, GoldPrimary, CircleShape),
            )
        },
        track = { sliderState ->
            SliderDefaults.Track(
                sliderState = sliderState,
                colors = sliderColors,
                drawStopIndicator = {},
                drawTick = { _, _ -> },
                thumbTrackGapSize = 0.dp,
                modifier = Modifier.height(trackHeight),
            )
        },
        modifier = modifier.heightIn(min = 32.dp),
    )
}

@Composable
fun AuroraSpectrumCanvas(
    bars: FloatArray,
    playing: Boolean,
    modifier: Modifier = Modifier,
) {
    val barCount = 36
    val animatedLevels = FloatArray(barCount) { idx ->
        val raw = if (playing && idx < bars.size) bars[idx].coerceIn(0.08f, 1.0f) else 0.08f
        val state by animateFloatAsState(
            targetValue = raw,
            animationSpec = tween(durationMillis = 52),
            label = "spec_bar_$idx",
        )
        state
    }

    Canvas(modifier = modifier) {
        val w = size.width
        val h = size.height
        if (w <= 0f || h <= 0f) return@Canvas

        val brush = Brush.verticalGradient(
            0.0f to AuroraCyan,
            0.45f to Color(0xFFDFC053),
            1.0f to Color(0xFFB5891D),
            startY = 0f,
            endY = h,
        )

        val gap = (3.dp.toPx()).coerceIn(2f, 8f)
        val barW = ((w - gap * (barCount - 1)) / barCount).coerceAtLeast(3f)
        val totalW = barCount * barW + (barCount - 1) * gap
        val startX = ((w - totalW) * 0.5f).coerceAtLeast(0f)
        val radius = minOf(3.5.dp.toPx(), barW * 0.46f)

        for (i in 0 until barCount) {
            val level = animatedLevels[i]
            val barH = maxOf(4.dp.toPx(), level * (h - 2.dp.toPx()))
            val x = startX + i * (barW + gap)
            val y = h - barH
            drawRoundRect(
                brush = brush,
                topLeft = Offset(x, y),
                size = Size(barW, barH),
                cornerRadius = CornerRadius(radius, radius),
                alpha = if (playing) 0.96f else 0.42f,
            )
        }
    }
}

@Composable
fun EqBarsIndicator(
    active: Boolean,
    color: Color = GoldBright,
    barWidth: Dp = 3.dp,
    barHeight: Dp = 14.dp,
    spacing: Dp = 2.dp,
    modifier: Modifier = Modifier,
) {
    val transition = rememberInfiniteTransition(label = "eq_mini_bars")
    val r1 by transition.animateFloat(
        initialValue = 0.28f,
        targetValue = 0.96f,
        animationSpec = infiniteRepeatable(tween(420, easing = LinearEasing), RepeatMode.Reverse),
        label = "eq_r1",
    )
    val r2 by transition.animateFloat(
        initialValue = 0.95f,
        targetValue = 0.30f,
        animationSpec = infiniteRepeatable(tween(510, easing = LinearEasing), RepeatMode.Reverse),
        label = "eq_r2",
    )
    val r3 by transition.animateFloat(
        initialValue = 0.36f,
        targetValue = 0.90f,
        animationSpec = infiniteRepeatable(tween(470, easing = LinearEasing), RepeatMode.Reverse),
        label = "eq_r3",
    )
    val ratios = if (active) floatArrayOf(r1, r2, r3) else floatArrayOf(0.35f, 0.60f, 0.42f)

    Row(
        modifier = modifier.height(barHeight),
        horizontalArrangement = Arrangement.spacedBy(spacing),
        verticalAlignment = Alignment.Bottom,
    ) {
        ratios.forEach { ratio ->
            Box(
                modifier = Modifier
                    .width(barWidth)
                    .fillMaxHeight(ratio.coerceIn(0.22f, 1f))
                    .clip(RoundedCornerShape(50))
                    .background(color),
            )
        }
    }
}

@Composable
fun MusicMiniDock(
    song: SongDto,
    playing: Boolean,
    buffering: Boolean,
    progressRatio: Float,
    deepBassActive: Boolean,
    isLiked: Boolean = false,
    onToggleLike: (() -> Unit)? = null,
    onExpandStage: () -> Unit,
    onTogglePlayPause: () -> Unit,
    onNext: () -> Unit,
    onPrev: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var swipeAccum by remember { mutableFloatStateOf(0f) }
    val shape = RoundedCornerShape(16.dp)

    Box(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            modifier = Modifier
                .widthIn(max = 540.dp)
                .fillMaxWidth()
                .clip(shape)
                .background(
                    Brush.verticalGradient(
                        0.0f to ObsidianSurface.copy(alpha = 0.96f),
                        1.0f to Color(0xFA06080D),
                    ),
                )
                .auroraPureGlass(shape = shape, strong = true, accentRim = deepBassActive)
                .pointerInput(song.id) {
                    detectHorizontalDragGestures(
                        onDragStart = { swipeAccum = 0f },
                        onDragEnd = {
                            if (swipeAccum <= -80f) onNext()
                            else if (swipeAccum >= 80f) onPrev()
                            swipeAccum = 0f
                        },
                        onHorizontalDrag = { _, delta -> swipeAccum += delta },
                    )
                }
                .clickable(onClick = onExpandStage),
        ) {
            // Web-matched top luminous gold edge progress bar (.mobile-mini-progress)
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(2.5.dp)
                    .background(Color.White.copy(alpha = 0.12f)),
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth(progressRatio.coerceIn(0f, 1f))
                        .fillMaxHeight()
                        .background(Brush.horizontalGradient(listOf(GoldPrimary, GoldBright))),
                )
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 10.dp, end = 6.dp, top = 7.dp, bottom = 7.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(
                    modifier = Modifier
                        .size(44.dp)
                        .clip(RoundedCornerShape(10.dp))
                        .background(ObsidianCard),
                    contentAlignment = Alignment.Center,
                ) {
                    val cover = song.bestCoverUrl()
                    if (cover.isNotBlank()) {
                        AuroraPosterImage(
                            primaryUrl = cover,
                            fallbackUrl = cover,
                            title = song.name,
                            modifier = Modifier.fillMaxSize(),
                        )
                    } else {
                        Icon(Icons.Rounded.MusicNote, contentDescription = null, tint = GoldBright)
                    }
                    if (playing) {
                        Box(
                            modifier = Modifier
                                .fillMaxSize()
                                .background(Color(0x5504060A)),
                            contentAlignment = Alignment.Center,
                        ) {
                            EqBarsIndicator(active = true, barHeight = 14.dp, barWidth = 3.dp)
                        }
                    }
                }

                Spacer(Modifier.width(10.dp))

                Column(modifier = Modifier.weight(1f)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                        Text(
                            text = song.name,
                            color = TextPrimary,
                            fontSize = 13.5.sp,
                            fontWeight = FontWeight.Bold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        if (deepBassActive) {
                            Box(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(6.dp))
                                    .background(GoldPrimary.copy(alpha = 0.20f))
                                    .border(0.75.dp, GoldBright.copy(alpha = 0.65f), RoundedCornerShape(6.dp))
                                    .padding(horizontal = 5.dp, vertical = 1.dp),
                            ) {
                                Text("BASS", color = GoldBright, fontSize = 9.sp, fontWeight = FontWeight.ExtraBold)
                            }
                        }
                    }
                    Text(
                        text = song.primaryArtistText(),
                        color = TextSecondary,
                        fontSize = 11.5.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                Spacer(Modifier.width(4.dp))

                if (onToggleLike != null) {
                    IconButton(onClick = onToggleLike, modifier = Modifier.size(36.dp)) {
                        Icon(
                            imageVector = if (isLiked) Icons.Rounded.Favorite else Icons.Rounded.FavoriteBorder,
                            contentDescription = if (isLiked) "Unlike" else "Like",
                            tint = if (isLiked) GoldBright else TextSecondary,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                }

                IconButton(onClick = onNext, modifier = Modifier.size(36.dp)) {
                    Icon(Icons.Rounded.SkipNext, contentDescription = "Next Track", tint = TextPrimary, modifier = Modifier.size(21.dp))
                }

                IconButton(
                    onClick = onTogglePlayPause,
                    modifier = Modifier
                        .size(40.dp)
                        .clip(CircleShape)
                        .background(Brush.verticalGradient(listOf(GoldBright, GoldPrimary, GoldDeep))),
                ) {
                    when {
                        buffering -> CircularProgressIndicator(color = GoldInk, strokeWidth = 2.dp, modifier = Modifier.size(18.dp))
                        playing -> Icon(Icons.Rounded.Pause, contentDescription = "Pause", tint = GoldInk, modifier = Modifier.size(20.dp))
                        else -> Icon(Icons.Rounded.PlayArrow, contentDescription = "Play", tint = GoldInk, modifier = Modifier.size(22.dp))
                    }
                }

                IconButton(onClick = onDismiss, modifier = Modifier.size(30.dp)) {
                    Icon(Icons.Rounded.Close, contentDescription = "Hide Player", tint = TextSecondary, modifier = Modifier.size(16.dp))
                }
            }
        }
    }
}

@Composable
fun SongRowCard(
    song: SongDto,
    isCurrent: Boolean,
    isPlaying: Boolean,
    isLiked: Boolean,
    isOffline: Boolean,
    indexLabel: String? = null,
    subtitleOverride: String? = null,
    onClick: () -> Unit,
    onToggleLike: () -> Unit,
    onPlayNext: (() -> Unit)? = null,
    onAddToQueue: (() -> Unit)? = null,
    onAddToPlaylist: (() -> Unit)? = null,
    onStartRadio: (() -> Unit)? = null,
    onDownloadOffline: (() -> Unit)? = null,
    onRemoveOffline: (() -> Unit)? = null,
    onBlockSong: (() -> Unit)? = null,
    onOpenAlbum: (() -> Unit)? = null,
    onOpenArtist: (() -> Unit)? = null,
) {
    var menuExpanded by remember { mutableStateOf(false) }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(if (isCurrent) GoldPrimary.copy(alpha = 0.12f) else Color.White.copy(alpha = 0.045f))
            .border(
                width = 1.dp,
                color = if (isCurrent) GoldBright.copy(alpha = 0.55f) else Color.White.copy(alpha = 0.08f),
                shape = RoundedCornerShape(14.dp),
            )
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        // Web SongRow.tsx artwork with centered playing mask OR bottom-right index badge
        Box(
            modifier = Modifier
                .size(48.dp)
                .clip(RoundedCornerShape(10.dp))
                .background(ObsidianElevated),
            contentAlignment = Alignment.Center,
        ) {
            val cover = song.bestCoverUrl()
            if (cover.isNotBlank()) {
                AuroraPosterImage(primaryUrl = cover, fallbackUrl = cover, title = song.name, modifier = Modifier.fillMaxSize())
            } else {
                Icon(Icons.Rounded.MusicNote, contentDescription = null, tint = GoldBright)
            }
            if (isCurrent) {
                Box(
                    modifier = Modifier.fillMaxSize().background(Color(0x7805070B)),
                    contentAlignment = Alignment.Center,
                ) {
                    if (isPlaying) {
                        EqBarsIndicator(active = true, barHeight = 14.dp)
                    } else {
                        Icon(Icons.Rounded.PlayArrow, contentDescription = null, tint = GoldBright, modifier = Modifier.size(18.dp))
                    }
                }
            } else if (!indexLabel.isNullOrBlank()) {
                Box(
                    modifier = Modifier
                        .align(Alignment.BottomEnd)
                        .padding(2.dp)
                        .clip(RoundedCornerShape(5.dp))
                        .background(Color(0xBF06080E))
                        .padding(horizontal = 4.dp, vertical = 1.dp),
                ) {
                    Text(indexLabel, color = TextPrimary, fontSize = 9.sp, fontWeight = FontWeight.Bold)
                }
            }
        }

        Spacer(Modifier.width(12.dp))

        Column(modifier = Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    text = song.name,
                    color = if (isCurrent) GoldBright else TextPrimary,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (isOffline) {
                    Row(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(StatusEmerald.copy(alpha = 0.16f))
                            .border(0.75.dp, StatusEmerald.copy(alpha = 0.45f), RoundedCornerShape(999.dp))
                            .padding(horizontal = 6.dp, vertical = 1.5.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        Icon(Icons.Rounded.CheckCircle, contentDescription = null, tint = StatusEmerald, modifier = Modifier.size(10.dp))
                        Text("Offline", color = StatusEmerald, fontSize = 9.5.sp, fontWeight = FontWeight.Bold)
                    }
                }
            }
            Text(
                text = subtitleOverride ?: buildString {
                    append(song.primaryArtistText())
                    if (song.album.name.isNotBlank()) append(" • ").append(song.album.name)
                },
                color = TextSecondary,
                fontSize = 12.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (song.reason.isNotBlank()) {
                Text(
                    text = song.reason,
                    color = GoldBright.copy(alpha = 0.85f),
                    fontSize = 11.sp,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }

        if (song.duration > 0) {
            Text(
                text = formatDurationMs(song.duration * 1000L),
                color = TextSecondary,
                fontSize = 11.sp,
                modifier = Modifier.padding(horizontal = 4.dp),
            )
        }

        IconButton(onClick = onToggleLike, modifier = Modifier.size(34.dp)) {
            Icon(
                imageVector = if (isLiked) Icons.Rounded.Favorite else Icons.Rounded.FavoriteBorder,
                contentDescription = if (isLiked) "Unlike" else "Like",
                tint = if (isLiked) GoldBright else TextSecondary,
                modifier = Modifier.size(18.dp),
            )
        }

        Box {
            IconButton(onClick = { menuExpanded = true }, modifier = Modifier.size(34.dp)) {
                Icon(Icons.Rounded.MoreVert, contentDescription = "More actions", tint = TextSecondary, modifier = Modifier.size(18.dp))
            }
            DropdownMenu(expanded = menuExpanded, onDismissRequest = { menuExpanded = false }) {
                onPlayNext?.let { fn ->
                    DropdownMenuItem(text = { Text("Play Next") }, onClick = { menuExpanded = false; fn() })
                }
                onAddToQueue?.let { fn ->
                    DropdownMenuItem(text = { Text("Add to Queue") }, onClick = { menuExpanded = false; fn() })
                }
                onStartRadio?.let { fn ->
                    DropdownMenuItem(
                        leadingIcon = { Icon(Icons.Rounded.Radio, null, tint = GoldBright) },
                        text = { Text("Start Taste Radio") },
                        onClick = { menuExpanded = false; fn() },
                    )
                }
                onAddToPlaylist?.let { fn ->
                    DropdownMenuItem(
                        leadingIcon = { Icon(Icons.AutoMirrored.Rounded.PlaylistAdd, null) },
                        text = { Text("Add to Playlist") },
                        onClick = { menuExpanded = false; fn() },
                    )
                }
                if (isOffline && onRemoveOffline != null) {
                    DropdownMenuItem(
                        text = { Text("Remove Offline Copy") },
                        onClick = { menuExpanded = false; onRemoveOffline() },
                    )
                } else if (onDownloadOffline != null) {
                    DropdownMenuItem(
                        leadingIcon = { Icon(Icons.Rounded.Download, null) },
                        text = { Text("Save Offline") },
                        onClick = { menuExpanded = false; onDownloadOffline() },
                    )
                }
                if (song.album.id.isNotBlank() && onOpenAlbum != null) {
                    DropdownMenuItem(text = { Text("Go to Album") }, onClick = { menuExpanded = false; onOpenAlbum() })
                }
                if (song.primaryArtistId().isNotBlank() && onOpenArtist != null) {
                    DropdownMenuItem(text = { Text("Go to Artist") }, onClick = { menuExpanded = false; onOpenArtist() })
                }
                onBlockSong?.let { fn ->
                    DropdownMenuItem(
                        leadingIcon = { Icon(Icons.Rounded.Block, null) },
                        text = { Text("Hide / Block Song") },
                        onClick = { menuExpanded = false; fn() },
                    )
                }
            }
        }
    }
}

@Composable
fun PlaylistPickerDialog(
    song: SongDto?,
    playlists: List<UserPlaylistDto>,
    onDismiss: () -> Unit,
    onPickPlaylist: (playlistId: Long, song: SongDto) -> Unit,
    onCreateNewPlaylist: (name: String, song: SongDto) -> Unit,
) {
    if (song == null) return
    var newName by remember(song.id) { mutableStateOf("") }

    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = ObsidianCard,
        title = { Text("Add to Playlist", color = TextPrimary, fontWeight = FontWeight.Bold) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(song.name, color = GoldBright, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(
                        value = newName,
                        onValueChange = { newName = it },
                        placeholder = { Text("New playlist name", fontSize = 13.sp) },
                        singleLine = true,
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = GoldBright,
                            unfocusedBorderColor = GoldBorder,
                            focusedTextColor = TextPrimary,
                            unfocusedTextColor = TextPrimary,
                        ),
                        modifier = Modifier.weight(1f),
                    )
                    IconButton(
                        onClick = {
                            if (newName.isNotBlank()) {
                                onCreateNewPlaylist(newName.trim(), song)
                                onDismiss()
                            }
                        },
                        modifier = Modifier.size(42.dp).clip(CircleShape).background(GoldPrimary),
                    ) {
                        Icon(Icons.Rounded.Add, contentDescription = "Create", tint = GoldInk)
                    }
                }

                if (playlists.isEmpty()) {
                    Text("No playlists yet. Create one above!", color = TextSecondary, fontSize = 12.sp)
                } else {
                    LazyColumn(modifier = Modifier.height((playlists.size * 52).coerceIn(52, 220).dp)) {
                        items(playlists, key = { it.id }) { pl ->
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(10.dp))
                                    .clickable {
                                        onPickPlaylist(pl.id, song)
                                        onDismiss()
                                    }
                                    .padding(horizontal = 10.dp, vertical = 12.dp),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(pl.name, color = TextPrimary, fontSize = 14.sp, fontWeight = FontWeight.Medium, modifier = Modifier.weight(1f))
                                Text("${pl.songCount} songs", color = TextSecondary, fontSize = 12.sp)
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            TextButton(onClick = onDismiss) {
                Text("Close", color = GoldBright)
            }
        },
    )
}
