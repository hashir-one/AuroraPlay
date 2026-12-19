package `in`.hxdev.auroraflix.music.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AccessTime
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Album
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.BarChart
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Clear
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Explore
import androidx.compose.material.icons.rounded.Favorite
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.Headphones
import androidx.compose.material.icons.rounded.Home
import androidx.compose.material.icons.rounded.LibraryMusic
import androidx.compose.material.icons.rounded.LocalFireDepartment
import androidx.compose.material.icons.rounded.MusicNote
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Radio
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Shuffle
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import `in`.hxdev.auroraflix.music.MusicPlaybackController
import `in`.hxdev.auroraflix.music.MusicUiState
import `in`.hxdev.auroraflix.music.model.MusicOfflineTrackRecord
import `in`.hxdev.auroraflix.music.model.SongDto
import `in`.hxdev.auroraflix.ui.components.AuroraGlassCircleButton
import `in`.hxdev.auroraflix.ui.components.AuroraPosterImage
import `in`.hxdev.auroraflix.ui.components.AuroraVaultMiniCrest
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
import `in`.hxdev.auroraflix.util.formatFileSize
import kotlinx.coroutines.delay

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MusicScreen(
    controller: MusicPlaybackController,
    extraBottomInset: Dp,
) {
    val uiState by controller.uiState.collectAsState()
    val offlineTracks by controller.offlineManager.tracks.collectAsState()
    val offlineIds = remember(offlineTracks) { offlineTracks.map { it.song.id }.toSet() }
    val snackbar = remember { SnackbarHostState() }

    var activeSubTab by remember { mutableIntStateOf(0) } // 0=Home, 1=Explore, 2=Search, 3=Library, 4=Insights
    var requestedLibTab by remember { mutableIntStateOf(0) }
    var playlistPickerSong by remember { mutableStateOf<SongDto?>(null) }

    val navBottom = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
    val listBottomPadding = 108.dp + navBottom + extraBottomInset

    LaunchedEffect(Unit) {
        if (uiState.homeFeed.trending.isEmpty() && !uiState.homeLoading) {
            controller.loadHome(force = false)
        }
    }

    LaunchedEffect(Unit) {
        controller.toasts.collect { msg ->
            snackbar.showSnackbar(msg)
        }
    }

    Scaffold(
        containerColor = ObsidianBg,
        snackbarHost = {
            SnackbarHost(
                hostState = snackbar,
                modifier = Modifier.padding(bottom = 92.dp + extraBottomInset),
            )
        },
    ) { _ ->
        Box(modifier = Modifier.fillMaxSize()) {
            // Web .ambient-backdrop behind all Music Studio views
            AuroraOrbBackdrop(coverUrl = uiState.currentTrack?.bestCoverUrl().orEmpty())

            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .statusBarsPadding(),
            ) {
                // Studio Header + Web-Matched Navigation Pills
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 6.dp)
                        .auroraPureGlass(RoundedCornerShape(20.dp), strong = true)
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(9.dp),
                            modifier = Modifier.weight(1f).padding(end = 8.dp),
                        ) {
                            AuroraVaultMiniCrest(size = 26.dp)
                            Column(modifier = Modifier.weight(1f, fill = false)) {
                                Text(
                                    text = buildAnnotatedString {
                                        append("Aurora ")
                                        withStyle(SpanStyle(color = GoldBright)) { append("Music") }
                                    },
                                    color = TextPrimary,
                                    fontSize = 18.sp,
                                    fontWeight = FontWeight.ExtraBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Text(
                                    text = "Unified Go Audio Studio · Taste Radio",
                                    color = TextSecondary,
                                    fontSize = 11.sp,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }

                        Row(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Row(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(999.dp))
                                    .background(GoldPrimary.copy(alpha = 0.16f))
                                    .border(1.dp, GoldBright, RoundedCornerShape(999.dp))
                                    .clickable { controller.openOnboardingDialog(false) }
                                    .padding(horizontal = 10.dp, vertical = 7.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                Icon(Icons.Rounded.AutoAwesome, null, tint = GoldBright, modifier = Modifier.size(13.dp))
                                Text("Tune Taste", color = GoldBright, fontSize = 11.sp, fontWeight = FontWeight.Bold, maxLines = 1, softWrap = false)
                            }
                            AuroraGlassCircleButton(
                                onClick = {
                                    controller.loadHome(force = true)
                                    controller.loadLibrary()
                                },
                                size = 36.dp,
                            ) {
                                Icon(Icons.Rounded.Refresh, contentDescription = "Refresh", tint = TextPrimary, modifier = Modifier.size(17.dp))
                            }
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        val tabs = listOf(
                            Triple(0, "Home", Icons.Rounded.Home),
                            Triple(1, "Explore", Icons.Rounded.Explore),
                            Triple(2, "Search", Icons.Rounded.Search),
                            Triple(3, "Library", Icons.Rounded.LibraryMusic),
                            Triple(4, "Insights", Icons.Rounded.BarChart),
                        )
                        tabs.forEach { (idx, lbl, icon) ->
                            val selected = activeSubTab == idx
                            Row(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(999.dp))
                                    .background(if (selected) GoldPrimary else ObsidianCard)
                                    .border(1.dp, if (selected) GoldBright else GoldBorder.copy(alpha = 0.35f), RoundedCornerShape(999.dp))
                                    .clickable {
                                        activeSubTab = idx
                                        if (idx == 3) controller.loadLibrary()
                                        else if (idx == 4) controller.loadAnalytics(uiState.analyticsDays)
                                    }
                                    .padding(horizontal = 8.dp, vertical = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Icon(icon, null, tint = if (selected) GoldInk else TextSecondary, modifier = Modifier.size(12.5.dp))
                                Text(lbl, color = if (selected) GoldInk else TextPrimary, fontSize = 11.sp, fontWeight = FontWeight.Bold, maxLines = 1, softWrap = false)
                            }
                        }
                    }
                }

                // Active Sub-View
                Box(modifier = Modifier.weight(1f).fillMaxWidth()) {
                    when (activeSubTab) {
                        0 -> MusicHomeSubView(
                            uiState = uiState,
                            offlineIds = offlineIds,
                            controller = controller,
                            bottomPadding = listBottomPadding,
                            onPickPlaylist = { playlistPickerSong = it },
                            onOpenInsights = {
                                activeSubTab = 4
                                controller.loadAnalytics(uiState.analyticsDays)
                            },
                            onOpenLikesLibrary = {
                                requestedLibTab = 1
                                activeSubTab = 3
                            },
                        )
                        1 -> MusicExploreSubView(
                            uiState = uiState,
                            offlineCount = offlineTracks.size,
                            controller = controller,
                            bottomPadding = listBottomPadding,
                            onOpenOfflineVault = {
                                requestedLibTab = 4
                                activeSubTab = 3
                            },
                        )
                        2 -> MusicSearchSubView(
                            uiState = uiState,
                            offlineIds = offlineIds,
                            controller = controller,
                            bottomPadding = listBottomPadding,
                            onPickPlaylist = { playlistPickerSong = it },
                        )
                        3 -> MusicLibrarySubView(
                            uiState = uiState,
                            initialTab = requestedLibTab,
                            offlineTracks = offlineTracks,
                            offlineIds = offlineIds,
                            controller = controller,
                            bottomPadding = listBottomPadding,
                            onPickPlaylist = { playlistPickerSong = it },
                        )
                        4 -> MusicInsightsSubView(
                            uiState = uiState,
                            controller = controller,
                            bottomPadding = listBottomPadding,
                        )
                    }
                }
            }

            if (uiState.detailTarget != null) {
                MusicDetailOverlay(
                    target = uiState.detailTarget,
                    uiState = uiState,
                    offlineSongIds = offlineIds,
                    controller = controller,
                    bottomInsetDp = listBottomPadding,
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

private data class HomeQuickPickTile(
    val id: String,
    val title: String,
    val coverImages: List<String>,
    val isLikesTile: Boolean = false,
    val onClick: () -> Unit,
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun MusicHomeSubView(
    uiState: MusicUiState,
    offlineIds: Set<String>,
    controller: MusicPlaybackController,
    bottomPadding: Dp,
    onPickPlaylist: (SongDto) -> Unit,
    onOpenInsights: () -> Unit,
    onOpenLikesLibrary: () -> Unit,
) {
    val feed = uiState.homeFeed
    var focusFilter by remember { mutableStateOf("all") } // all | mixes | charts | trending

    when {
        uiState.homeLoading && feed.trending.isEmpty() -> {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(color = GoldBright)
            }
        }
        uiState.homeError != null && feed.trending.isEmpty() -> {
            Column(
                modifier = Modifier.fillMaxSize().padding(24.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
            ) {
                Text("Could not load Aurora Music", color = TextPrimary, fontSize = 18.sp, fontWeight = FontWeight.Bold)
                Spacer(Modifier.height(6.dp))
                Text(uiState.homeError.orEmpty(), color = TextSecondary)
                Spacer(Modifier.height(14.dp))
                Button(
                    onClick = { controller.loadHome(force = true) },
                    colors = ButtonDefaults.buttonColors(containerColor = GoldPrimary, contentColor = GoldInk),
                ) {
                    Icon(Icons.Rounded.Refresh, null)
                    Spacer(Modifier.width(6.dp))
                    Text("Retry", fontWeight = FontWeight.Bold)
                }
            }
        }
        else -> {
            PullToRefreshBox(
                isRefreshing = uiState.homeLoading,
                onRefresh = { controller.loadHome(force = true) },
                modifier = Modifier.fillMaxSize(),
            ) {
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 8.dp, bottom = bottomPadding),
                    verticalArrangement = Arrangement.spacedBy(16.dp),
                ) {
                    // Web HomeView Hero Greeting + Quick Minutes Badge + Focus Filter Chips
                    item(key = "home_hero") {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = feed.greeting.ifBlank { "Good Listening" },
                                    color = TextPrimary,
                                    fontSize = 21.sp,
                                    fontWeight = FontWeight.ExtraBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                if (uiState.analytics.listeningMinutes > 0L) {
                                    Row(
                                        modifier = Modifier
                                            .clip(RoundedCornerShape(999.dp))
                                            .background(Color.White.copy(alpha = 0.07f))
                                            .border(1.dp, GoldBorder.copy(alpha = 0.45f), RoundedCornerShape(999.dp))
                                            .clickable(onClick = onOpenInsights)
                                            .padding(horizontal = 10.dp, vertical = 5.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                                    ) {
                                        Icon(Icons.Rounded.BarChart, null, tint = GoldBright, modifier = Modifier.size(13.dp))
                                        Text("${uiState.analytics.listeningMinutes}m", color = TextPrimary, fontSize = 11.5.sp, fontWeight = FontWeight.Bold)
                                    }
                                }
                            }

                            Row(
                                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                                horizontalArrangement = Arrangement.spacedBy(7.dp),
                            ) {
                                val filters = listOf(
                                    "all" to "All",
                                    "mixes" to "Made For You",
                                    "charts" to "Charts & Playlists",
                                    "trending" to "Trending",
                                )
                                filters.forEach { (id, label) ->
                                    val on = focusFilter == id
                                    Box(
                                        modifier = Modifier
                                            .clip(RoundedCornerShape(999.dp))
                                            .background(if (on) GoldPrimary else Color.White.copy(alpha = 0.06f))
                                            .border(1.dp, if (on) GoldBright else Color.White.copy(alpha = 0.12f), RoundedCornerShape(999.dp))
                                            .clickable { focusFilter = id }
                                            .padding(horizontal = 13.dp, vertical = 6.dp),
                                    ) {
                                        Text(label, color = if (on) GoldInk else TextPrimary, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                                    }
                                }
                            }
                        }
                    }

                    // Web Spotify-Style 2-Column Quick Picks Grid (Liked Songs + User Playlists + Daily Mixes)
                    if (focusFilter == "all") {
                        val tiles = buildList {
                            add(
                                HomeQuickPickTile(
                                    id = "liked_songs",
                                    title = "Liked Songs",
                                    coverImages = emptyList(),
                                    isLikesTile = true,
                                    onClick = {
                                        if (uiState.likes.isNotEmpty()) {
                                            controller.playSong(uiState.likes.first(), uiState.likes, "Liked Songs")
                                        } else {
                                            onOpenLikesLibrary()
                                        }
                                    },
                                ),
                            )
                            uiState.playlists.take(3).forEach { pl ->
                                add(
                                    HomeQuickPickTile(
                                        id = "pl_${pl.id}",
                                        title = pl.name,
                                        coverImages = pl.coverImages,
                                        onClick = { controller.openUserPlaylist(pl.id) },
                                    ),
                                )
                            }
                            feed.dailyMixes.take(4).forEach { mix ->
                                add(
                                    HomeQuickPickTile(
                                        id = "mix_${mix.id}",
                                        title = mix.title,
                                        coverImages = mix.coverImages,
                                        onClick = {
                                            mix.songs.firstOrNull()?.let { first ->
                                                controller.playSong(first, mix.songs, mix.title)
                                            }
                                        },
                                    ),
                                )
                            }
                        }.take(8)

                        if (tiles.size > 1) {
                            item(key = "home_quick_picks") {
                                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                    for (i in tiles.indices step 2) {
                                        Row(
                                            modifier = Modifier.fillMaxWidth(),
                                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                                        ) {
                                            QuickPickTileCard(
                                                tile = tiles[i],
                                                modifier = Modifier.weight(1f),
                                            )
                                            if (i + 1 < tiles.size) {
                                                QuickPickTileCard(
                                                    tile = tiles[i + 1],
                                                    modifier = Modifier.weight(1f),
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Web Signature CONTINUE LISTENING Amber-Cyan Resume Banner Card
                    val resumeSong = uiState.currentTrack ?: feed.continueListening?.song
                    if (focusFilter == "all" && resumeSong != null) {
                        val resumePosSec = if (uiState.currentTrack != null) {
                            (uiState.positionMs / 1000L).toInt().coerceAtLeast(0)
                        } else {
                            feed.continueListening?.positionSec ?: 0
                        }
                        val resumeDurSec = (if (uiState.currentTrack != null && uiState.durationMs > 0L) {
                            (uiState.durationMs / 1000L).toInt()
                        } else {
                            resumeSong.duration
                        }).coerceAtLeast(1)
                        val resumeRatio = (resumePosSec.toFloat() / resumeDurSec.toFloat()).coerceIn(0f, 1f)
                        val resumeQueue = if (uiState.currentTrack != null && uiState.queue.isNotEmpty()) {
                            uiState.queue
                        } else {
                            feed.continueListening?.queue?.ifEmpty { listOf(resumeSong) } ?: listOf(resumeSong)
                        }

                        item(key = "home_continue") {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(18.dp))
                                    .background(
                                        Brush.linearGradient(
                                            listOf(
                                                GoldPrimary.copy(alpha = 0.22f),
                                                AuroraCyan.copy(alpha = 0.14f),
                                            ),
                                        ),
                                    )
                                    .border(1.dp, GoldBorder, RoundedCornerShape(18.dp))
                                    .clickable {
                                        if (uiState.currentTrack?.id == resumeSong.id) {
                                            controller.setExpandedStage(true)
                                        } else {
                                            controller.playSong(resumeSong, resumeQueue, "Continue Listening")
                                        }
                                    }
                                    .padding(12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                AuroraPosterImage(
                                    primaryUrl = resumeSong.bestCoverUrl(),
                                    fallbackUrl = resumeSong.bestCoverUrl(),
                                    title = resumeSong.name,
                                    modifier = Modifier.size(54.dp).clip(RoundedCornerShape(12.dp)),
                                )
                                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                    Text(
                                        text = "CONTINUE LISTENING",
                                        color = GoldBright,
                                        fontSize = 10.sp,
                                        fontWeight = FontWeight.ExtraBold,
                                        letterSpacing = 0.8.sp,
                                    )
                                    Text(
                                        text = resumeSong.name,
                                        color = TextPrimary,
                                        fontSize = 14.5.sp,
                                        fontWeight = FontWeight.Bold,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Text(
                                        text = buildString {
                                            append(resumeSong.primaryArtistText())
                                            if (resumePosSec > 0) append(" · Saved ${formatDurationMs(resumePosSec * 1000L)}")
                                        },
                                        color = TextSecondary,
                                        fontSize = 11.5.sp,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Box(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .height(3.5.dp)
                                            .clip(RoundedCornerShape(999.dp))
                                            .background(Color.White.copy(alpha = 0.14f)),
                                    ) {
                                        Box(
                                            modifier = Modifier
                                                .fillMaxWidth(resumeRatio.coerceAtLeast(0.05f))
                                                .fillMaxHeight()
                                                .background(Brush.horizontalGradient(listOf(GoldPrimary, GoldBright))),
                                        )
                                    }
                                }
                                Box(
                                    modifier = Modifier
                                        .size(38.dp)
                                        .clip(CircleShape)
                                        .background(Brush.verticalGradient(listOf(GoldBright, GoldPrimary, GoldDeep))),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Icon(Icons.Rounded.PlayArrow, contentDescription = "Resume", tint = GoldInk, modifier = Modifier.size(22.dp))
                                }
                            }
                        }
                    }

                    // Made For You • Daily Mixes (2x2 Cover Collages)
                    if ((focusFilter == "all" || focusFilter == "mixes") && feed.dailyMixes.isNotEmpty()) {
                        item { MusicSectionHeader("Made For You · Daily Mixes") }
                        item {
                            LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                items(feed.dailyMixes, key = { it.id }) { mix ->
                                    MusicSquareTile(
                                        coverImages = mix.coverImages,
                                        imageUrl = mix.coverImages.firstOrNull().orEmpty(),
                                        title = mix.title,
                                        subtitle = mix.subtitle,
                                        onClick = {
                                            mix.songs.firstOrNull()?.let { first ->
                                                controller.playSong(first, mix.songs, mix.title)
                                            }
                                        },
                                    )
                                }
                            }
                        }
                    }

                    // Jump Back In
                    if ((focusFilter == "all" || focusFilter == "mixes") && feed.jumpBackIn.isNotEmpty()) {
                        item { MusicSectionHeader("Jump Back In") }
                        item {
                            LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                items(feed.jumpBackIn.take(12), key = { "jbi_${it.id}" }) { s ->
                                    MusicSquareTile(
                                        imageUrl = s.bestCoverUrl(),
                                        title = s.name,
                                        subtitle = s.primaryArtistText(),
                                        onClick = { controller.playSearchSong(s, "Jump Back In") },
                                    )
                                }
                            }
                        }
                    }

                    // Trending Now
                    if ((focusFilter == "all" || focusFilter == "trending") && feed.trending.isNotEmpty()) {
                        item { MusicSectionHeader("Trending Now") }
                        itemsIndexed(feed.trending.take(12), key = { i, s -> "tr_${i}_${s.id}" }) { idx, s ->
                            StandardSongRow(
                                song = s,
                                indexLabel = "${idx + 1}",
                                queue = listOf(s),
                                playAsRadio = true,
                                searchQueryLabel = "Trending Radio",
                                uiState = uiState,
                                offlineSongIds = offlineIds,
                                controller = controller,
                                onOpenPlaylistPicker = { onPickPlaylist(s) },
                            )
                        }
                    }

                    // Top Charts
                    if ((focusFilter == "all" || focusFilter == "charts") && feed.charts.isNotEmpty()) {
                        item { MusicSectionHeader("Top Charts") }
                        item {
                            LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                items(feed.charts, key = { "ch_${it.id}" }) { pl ->
                                    MusicSquareTile(
                                        imageUrl = pl.bestCoverUrl(),
                                        title = pl.name,
                                        subtitle = "${pl.songCount.takeIf { c -> c > 0 } ?: 25}+ tracks",
                                        onClick = { controller.openCatalogPlaylist(pl.id) },
                                    )
                                }
                            }
                        }
                    }

                    // Trending Albums
                    if ((focusFilter == "all" || focusFilter == "charts") && feed.albums.isNotEmpty()) {
                        item { MusicSectionHeader("Trending Albums") }
                        item {
                            LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                items(feed.albums, key = { "al_${it.id}" }) { al ->
                                    MusicSquareTile(
                                        imageUrl = al.bestCoverUrl(),
                                        title = al.name,
                                        subtitle = al.artists.primary.firstOrNull()?.name ?: "Album",
                                        onClick = { controller.openAlbum(al.id) },
                                    )
                                }
                            }
                        }
                    }

                    // Editorial Playlists
                    if ((focusFilter == "all" || focusFilter == "charts") && feed.playlists.isNotEmpty()) {
                        item { MusicSectionHeader("Editorial Playlists") }
                        item {
                            LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                items(feed.playlists, key = { "pl_${it.id}" }) { pl ->
                                    MusicSquareTile(
                                        imageUrl = pl.bestCoverUrl(),
                                        title = pl.name,
                                        subtitle = pl.language.ifBlank { "Curated" },
                                        onClick = { controller.openCatalogPlaylist(pl.id) },
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun QuickPickTileCard(
    tile: HomeQuickPickTile,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier
            .height(56.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(Color.White.copy(alpha = 0.065f))
            .border(1.dp, Color.White.copy(alpha = 0.10f), RoundedCornerShape(12.dp))
            .clickable(onClick = tile.onClick),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (tile.isLikesTile) {
            Box(
                modifier = Modifier
                    .size(56.dp)
                    .background(Brush.verticalGradient(listOf(GoldBright, GoldPrimary, GoldDeep))),
                contentAlignment = Alignment.Center,
            ) {
                Icon(Icons.Rounded.Favorite, contentDescription = null, tint = GoldInk, modifier = Modifier.size(22.dp))
            }
        } else {
            MusicPlaylistCoverCollage(
                coverImages = tile.coverImages,
                fallbackUrl = tile.coverImages.firstOrNull().orEmpty(),
                title = tile.title,
                cornerRadius = 0.dp,
                modifier = Modifier.size(56.dp),
            )
        }
        Spacer(Modifier.width(10.dp))
        Text(
            text = tile.title,
            color = TextPrimary,
            fontSize = 12.5.sp,
            fontWeight = FontWeight.Bold,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            lineHeight = 15.sp,
            modifier = Modifier.weight(1f).padding(end = 8.dp),
        )
    }
}

private data class ExploreMoodSpec(
    val title: String,
    val subtitle: String,
    val query: String,
    val colorStart: Color,
    val colorEnd: Color,
)

@Composable
private fun MusicExploreSubView(
    uiState: MusicUiState,
    offlineCount: Int,
    controller: MusicPlaybackController,
    bottomPadding: Dp,
    onOpenOfflineVault: () -> Unit,
) {
    val moodStarters = remember {
        listOf(
            ExploreMoodSpec("Bollywood Hits", "Arijit, Pritam & charts", "Arijit Singh", Color(0x47D4AF37), Color(0x30F43F5E)),
            ExploreMoodSpec("Malayalam Vibe", "Melodies & mass hits", "Malayalam Hits", Color(0x4034D399), Color(0x3038BDF8)),
            ExploreMoodSpec("Tamil Mass", "Anirudh & beats", "Anirudh Ravichander", Color(0x44A855F7), Color(0x30EC4899)),
            ExploreMoodSpec("Chill & Lo-Fi", "Late night warm acoustic", "Lofi Hindi", Color(0x4038BDF8), Color(0x306366F1)),
            ExploreMoodSpec("Workout Drive", "High-energy pump mix", "Bollywood Party", Color(0x4010B981), Color(0x30D4AF37)),
            ExploreMoodSpec("90s Golden Era", "Kumar Sanu & timeless gold", "90s Hindi Romantic", Color(0x44F59E0B), Color(0x30D4AF37)),
        )
    }

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 8.dp, bottom = bottomPadding),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        // Web Studio Quick Utilities Strip (concise so all 3 fit in view cleanly)
        item {
            Row(
                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(7.dp),
            ) {
                ExploreUtilityPill(
                    icon = Icons.Rounded.CheckCircle,
                    label = "Offline Vault ($offlineCount)",
                    tint = StatusEmerald,
                    onClick = onOpenOfflineVault,
                )
                ExploreUtilityPill(
                    icon = Icons.Rounded.GraphicEq,
                    label = "10-Band EQ",
                    tint = GoldBright,
                    onClick = {
                        if (uiState.currentTrack != null) {
                            controller.setExpandedStage(true)
                        } else {
                            val first = uiState.homeFeed.trending.firstOrNull()
                            if (first != null) controller.playSearchSong(first, "Trending")
                        }
                    },
                )
                ExploreUtilityPill(
                    icon = Icons.Rounded.AutoAwesome,
                    label = "Tune Taste",
                    tint = AuroraCyan,
                    onClick = { controller.openOnboardingDialog(false) },
                )
            }
        }

        // Web ExploreView 2-Column Gradient Mood & Radio Starters Cards
        item { MusicSectionHeader("Mood & Radio Starters") }
        item {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                for (i in moodStarters.indices step 2) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        ExploreMoodGradientCard(
                            spec = moodStarters[i],
                            onClick = { controller.playMoodStation(moodStarters[i].query, moodStarters[i].title) },
                            modifier = Modifier.weight(1f),
                        )
                        if (i + 1 < moodStarters.size) {
                            ExploreMoodGradientCard(
                                spec = moodStarters[i + 1],
                                onClick = { controller.playMoodStation(moodStarters[i + 1].query, moodStarters[i + 1].title) },
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }
        }

        if (uiState.homeFeed.charts.isNotEmpty()) {
            item { MusicSectionHeader("Top Charts & Curated") }
            items(uiState.homeFeed.charts, key = { "exp_${it.id}" }) { pl ->
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(14.dp))
                        .background(Color.White.copy(alpha = 0.055f))
                        .border(1.dp, GoldBorder.copy(alpha = 0.35f), RoundedCornerShape(14.dp))
                        .clickable { controller.openCatalogPlaylist(pl.id) }
                        .padding(10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    AuroraPosterImage(pl.bestCoverUrl(), pl.bestCoverUrl(), pl.name, Modifier.size(54.dp).clip(RoundedCornerShape(10.dp)))
                    Column(modifier = Modifier.weight(1f)) {
                        Text(pl.name, color = TextPrimary, fontWeight = FontWeight.Bold, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(pl.description.ifBlank { "Curated Chart" }, color = TextSecondary, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }

        if (uiState.homeFeed.albums.isNotEmpty()) {
            item { MusicSectionHeader("Spotlight Albums") }
            item {
                LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    items(uiState.homeFeed.albums, key = { "exp_al_${it.id}" }) { al ->
                        MusicSquareTile(
                            imageUrl = al.bestCoverUrl(),
                            title = al.name,
                            subtitle = al.artists.primary.firstOrNull()?.name ?: "Album",
                            onClick = { controller.openAlbum(al.id) },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ExploreUtilityPill(
    icon: ImageVector,
    label: String,
    tint: Color,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .clip(RoundedCornerShape(999.dp))
            .background(Color.White.copy(alpha = 0.065f))
            .border(1.dp, GoldBorder.copy(alpha = 0.45f), RoundedCornerShape(999.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Icon(icon, null, tint = tint, modifier = Modifier.size(15.dp))
        Text(label, color = TextPrimary, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
    }
}

@Composable
private fun ExploreMoodGradientCard(
    spec: ExploreMoodSpec,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier
            .height(78.dp)
            .clip(RoundedCornerShape(16.dp))
            .background(Brush.linearGradient(listOf(spec.colorStart, spec.colorEnd)))
            .border(1.dp, Color.White.copy(alpha = 0.14f), RoundedCornerShape(16.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Column(modifier = Modifier.weight(1f).padding(end = 6.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(spec.title, color = TextPrimary, fontSize = 14.sp, fontWeight = FontWeight.ExtraBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(spec.subtitle, color = TextSecondary, fontSize = 11.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        Box(
            modifier = Modifier
                .size(32.dp)
                .clip(CircleShape)
                .background(Brush.verticalGradient(listOf(GoldBright, GoldPrimary, GoldDeep))),
            contentAlignment = Alignment.Center,
        ) {
            Icon(Icons.Rounded.PlayArrow, null, tint = GoldInk, modifier = Modifier.size(18.dp))
        }
    }
}

private data class BrowseCategoryTile(
    val label: String,
    val query: String,
    val colorStart: Color,
    val colorEnd: Color,
    val icon: ImageVector,
)

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun MusicSearchSubView(
    uiState: MusicUiState,
    offlineIds: Set<String>,
    controller: MusicPlaybackController,
    bottomPadding: Dp,
    onPickPlaylist: (SongDto) -> Unit,
) {
    var query by remember { mutableStateOf(uiState.searchQuery) }
    var filter by remember { mutableStateOf("all") } // all | songs | albums | artists | playlists

    val discoveryMoods = remember {
        listOf(
            BrowseCategoryTile("Bollywood Hits", "Arijit Singh", Color(0x47D4AF37), Color(0x2EF43F5E), Icons.Rounded.LocalFireDepartment),
            BrowseCategoryTile("Malayalam Melodies", "Malayalam Hits", Color(0x4034D399), Color(0x2E38BDF8), Icons.Rounded.MusicNote),
            BrowseCategoryTile("Tamil Chartbusters", "Anirudh Ravichander", Color(0x44A855F7), Color(0x2EEC4899), Icons.Rounded.AutoAwesome),
            BrowseCategoryTile("Hindi 90s Gold", "90s Hindi Romantic", Color(0x44F59E0B), Color(0x2ED4AF37), Icons.Rounded.Album),
            BrowseCategoryTile("Punjabi Anthems", "Diljit Dosanjh", Color(0x40EF4444), Color(0x2EF59E0B), Icons.Rounded.Radio),
            BrowseCategoryTile("Lo-Fi & Chill", "Lofi Hindi", Color(0x4038BDF8), Color(0x2E6366F1), Icons.Rounded.Headphones),
            BrowseCategoryTile("Workout & Bass", "Bollywood Party", Color(0x4010B981), Color(0x2ED4AF37), Icons.Rounded.GraphicEq),
            BrowseCategoryTile("Late Night Drive", "Midnight Sufi", Color(0x403B82F6), Color(0x2E9333EA), Icons.Rounded.Explore),
        )
    }

    LaunchedEffect(query) {
        if (query != uiState.searchQuery) {
            delay(320L)
            controller.search(query, saveHistory = false)
        }
    }

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 8.dp, bottom = bottomPadding),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            OutlinedTextField(
                value = query,
                onValueChange = { query = it },
                placeholder = { Text("Search songs, artists, albums, playlists...", fontSize = 13.5.sp) },
                leadingIcon = { Icon(Icons.Rounded.Search, null, tint = GoldBright) },
                trailingIcon = {
                    if (query.isNotEmpty()) {
                        IconButton(onClick = { query = ""; controller.search("", false) }) {
                            Icon(Icons.Rounded.Clear, null, tint = TextSecondary)
                        }
                    }
                },
                singleLine = true,
                shape = RoundedCornerShape(999.dp),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                keyboardActions = KeyboardActions(onSearch = { controller.search(query, saveHistory = true) }),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = GoldBright,
                    unfocusedBorderColor = GoldBorder,
                    focusedTextColor = TextPrimary,
                    unfocusedTextColor = TextPrimary,
                ),
                modifier = Modifier.fillMaxWidth(),
            )
        }

        item {
            Row(
                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(7.dp),
            ) {
                listOf("all" to "All", "songs" to "Songs", "albums" to "Albums", "artists" to "Artists", "playlists" to "Playlists").forEach { (key, lbl) ->
                    val on = filter == key
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(if (on) GoldPrimary else Color.White.copy(alpha = 0.06f))
                            .border(1.dp, if (on) GoldBright else Color.White.copy(alpha = 0.12f), RoundedCornerShape(999.dp))
                            .clickable { filter = key }
                            .padding(horizontal = 13.dp, vertical = 6.dp),
                    ) {
                        Text(lbl, color = if (on) GoldInk else TextPrimary, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                    }
                }
            }
        }

        if (query.isBlank() && uiState.searchHistory.isNotEmpty()) {
            item {
                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                    MusicSectionHeader("Recent Searches")
                    TextButton(onClick = { controller.deleteSearchHistory("") }) {
                        Text("Clear All", color = TextSecondary, fontSize = 12.sp)
                    }
                }
            }
            item {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    uiState.searchHistory.take(10).forEach { term ->
                        Row(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(ObsidianCard)
                                .border(1.dp, GoldBorder.copy(alpha = 0.45f), RoundedCornerShape(999.dp))
                                .clickable { query = term; controller.search(term, saveHistory = false) }
                                .padding(start = 12.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Text(term, color = TextPrimary, fontSize = 12.sp)
                            Icon(
                                Icons.Rounded.Close,
                                contentDescription = "Delete",
                                tint = TextSecondary,
                                modifier = Modifier.size(15.dp).clickable { controller.deleteSearchHistory(term) },
                            )
                        }
                    }
                }
            }
        }

        // Web SearchView.tsx Browse All 2-Column Colored Tiles when Query is Empty
        if (query.isBlank()) {
            item { MusicSectionHeader("Browse All") }
            item {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    for (i in discoveryMoods.indices step 2) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            BrowseMoodCard(
                                tile = discoveryMoods[i],
                                onClick = {
                                    query = discoveryMoods[i].query
                                    controller.search(discoveryMoods[i].query, saveHistory = false)
                                },
                                modifier = Modifier.weight(1f),
                            )
                            if (i + 1 < discoveryMoods.size) {
                                BrowseMoodCard(
                                    tile = discoveryMoods[i + 1],
                                    onClick = {
                                        query = discoveryMoods[i + 1].query
                                        controller.search(discoveryMoods[i + 1].query, saveHistory = false)
                                    },
                                    modifier = Modifier.weight(1f),
                                )
                            }
                        }
                    }
                }
            }
        } else if (uiState.searchLoading) {
            item {
                Box(Modifier.fillMaxWidth().padding(28.dp), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator(color = GoldBright)
                }
            }
        } else {
            if ((filter == "all" || filter == "songs") && uiState.searchSongs.isNotEmpty()) {
                item {
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                        MusicSectionHeader("Songs · Taste Radio")
                        TextButton(onClick = {
                            controller.playSong(uiState.searchSongs.first(), uiState.searchSongs, "Search · $query")
                        }) {
                            Text("Play All Results", color = GoldBright, fontSize = 12.sp, fontWeight = FontWeight.Bold)
                        }
                    }
                }
                items(uiState.searchSongs, key = { "sr_${it.id}" }) { s ->
                    StandardSongRow(
                        song = s,
                        queue = listOf(s),
                        playAsRadio = true,
                        searchQueryLabel = query,
                        uiState = uiState,
                        offlineSongIds = offlineIds,
                        controller = controller,
                        onOpenPlaylistPicker = { onPickPlaylist(s) },
                    )
                }
            }

            if ((filter == "all" || filter == "artists") && uiState.searchAll.artists.results.isNotEmpty()) {
                item { MusicSectionHeader("Artists") }
                item {
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        items(uiState.searchAll.artists.results, key = { "sar_${it.id}" }) { ar ->
                            MusicSquareTile(
                                imageUrl = ar.bestCoverUrl(),
                                title = ar.title,
                                subtitle = "Artist",
                                circleImage = true,
                                onClick = { controller.openArtist(ar.id) },
                            )
                        }
                    }
                }
            }

            if ((filter == "all" || filter == "albums") && uiState.searchAll.albums.results.isNotEmpty()) {
                item { MusicSectionHeader("Albums") }
                item {
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        items(uiState.searchAll.albums.results, key = { "sal_${it.id}" }) { al ->
                            MusicSquareTile(
                                imageUrl = al.bestCoverUrl(),
                                title = al.title,
                                subtitle = al.artist.ifBlank { al.year },
                                onClick = { controller.openAlbum(al.id) },
                            )
                        }
                    }
                }
            }

            if ((filter == "all" || filter == "playlists") && uiState.searchAll.playlists.results.isNotEmpty()) {
                item { MusicSectionHeader("Playlists") }
                item {
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        items(uiState.searchAll.playlists.results, key = { "spl_${it.id}" }) { pl ->
                            MusicSquareTile(
                                imageUrl = pl.bestCoverUrl(),
                                title = pl.title,
                                subtitle = "Playlist",
                                onClick = { controller.openCatalogPlaylist(pl.id) },
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun BrowseMoodCard(
    tile: BrowseCategoryTile,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier = modifier
            .height(74.dp)
            .clip(RoundedCornerShape(14.dp))
            .background(Brush.linearGradient(listOf(tile.colorStart, tile.colorEnd)))
            .border(1.dp, Color.White.copy(alpha = 0.12f), RoundedCornerShape(14.dp))
            .clickable(onClick = onClick)
            .padding(12.dp),
    ) {
        Icon(
            imageVector = tile.icon,
            contentDescription = null,
            tint = Color.White.copy(alpha = 0.24f),
            modifier = Modifier
                .align(Alignment.BottomEnd)
                .offset(x = 6.dp, y = 6.dp)
                .size(38.dp)
                .rotate(18f),
        )
        Text(
            text = tile.label,
            color = TextPrimary,
            fontSize = 14.sp,
            fontWeight = FontWeight.ExtraBold,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.align(Alignment.TopStart).padding(end = 26.dp),
        )
    }
}

@Composable
private fun MusicLibrarySubView(
    uiState: MusicUiState,
    initialTab: Int,
    offlineTracks: List<MusicOfflineTrackRecord>,
    offlineIds: Set<String>,
    controller: MusicPlaybackController,
    bottomPadding: Dp,
    onPickPlaylist: (SongDto) -> Unit,
) {
    // 0=Playlists, 1=Liked, 2=Artists, 3=History, 4=Offline, 5=Blocked (matches Web LibraryView)
    var libTab by remember(initialTab) { mutableIntStateOf(initialTab) }
    var newPlaylistName by remember { mutableStateOf("") }
    var likesFilter by remember { mutableStateOf("") }

    Column(modifier = Modifier.fillMaxSize()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 14.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            val pills = listOf(
                0 to "Playlists (${uiState.playlists.size})",
                1 to "Liked (${uiState.likes.size})",
                2 to "Artists (${uiState.following.size})",
                3 to "History",
                4 to "Offline (${offlineTracks.size})",
                5 to "Blocked (${uiState.blocked.size})",
            )
            pills.forEach { (idx, label) ->
                val active = libTab == idx
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(if (active) GoldPrimary else ObsidianCard)
                        .border(1.dp, if (active) GoldBright else GoldBorder.copy(alpha = 0.35f), RoundedCornerShape(999.dp))
                        .clickable { libTab = idx }
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                ) {
                    Text(label, color = if (active) GoldInk else TextPrimary, fontSize = 11.5.sp, fontWeight = FontWeight.Bold)
                }
            }
        }

        LazyColumn(
            modifier = Modifier.weight(1f).fillMaxWidth(),
            contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 6.dp, bottom = bottomPadding),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            when (libTab) {
                0 -> {
                    // Web Inline Rounded Create Playlist Pill
                    item {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            OutlinedTextField(
                                value = newPlaylistName,
                                onValueChange = { newPlaylistName = it },
                                placeholder = { Text("New playlist name...", fontSize = 12.5.sp) },
                                singleLine = true,
                                shape = RoundedCornerShape(999.dp),
                                colors = OutlinedTextFieldDefaults.colors(
                                    focusedBorderColor = GoldBright,
                                    unfocusedBorderColor = GoldBorder.copy(alpha = 0.55f),
                                    focusedTextColor = TextPrimary,
                                    unfocusedTextColor = TextPrimary,
                                ),
                                modifier = Modifier.weight(1f),
                            )
                            Button(
                                onClick = {
                                    val clean = newPlaylistName.trim()
                                    if (clean.isNotBlank()) {
                                        controller.createPlaylist(clean)
                                        newPlaylistName = ""
                                    }
                                },
                                enabled = newPlaylistName.isNotBlank(),
                                colors = ButtonDefaults.buttonColors(containerColor = GoldPrimary, contentColor = GoldInk),
                            ) {
                                Icon(Icons.Rounded.Add, null, modifier = Modifier.size(16.dp))
                                Spacer(Modifier.width(4.dp))
                                Text("Create", fontWeight = FontWeight.Bold, fontSize = 12.sp)
                            }
                        }
                    }

                    // Web 2-Column Playlist Collage Grid
                    if (uiState.playlists.isEmpty()) {
                        item {
                            Text("Create a playlist above to organize your favorite tracks.", color = TextSecondary, modifier = Modifier.padding(12.dp))
                        }
                    } else {
                        item {
                            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                for (i in uiState.playlists.indices step 2) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        LibraryPlaylistCollageCard(
                                            pl = uiState.playlists[i],
                                            onOpen = { controller.openUserPlaylist(uiState.playlists[i].id) },
                                            onDelete = { controller.deletePlaylist(uiState.playlists[i].id) },
                                            modifier = Modifier.weight(1f),
                                        )
                                        if (i + 1 < uiState.playlists.size) {
                                            LibraryPlaylistCollageCard(
                                                pl = uiState.playlists[i + 1],
                                                onOpen = { controller.openUserPlaylist(uiState.playlists[i + 1].id) },
                                                onDelete = { controller.deletePlaylist(uiState.playlists[i + 1].id) },
                                                modifier = Modifier.weight(1f),
                                            )
                                        } else {
                                            Spacer(Modifier.weight(1f))
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                1 -> {
                    if (uiState.likes.isEmpty()) {
                        item { Text("Tap the heart on any song to save it here.", color = TextSecondary, modifier = Modifier.padding(20.dp)) }
                    } else {
                        item {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Button(
                                    onClick = {
                                        uiState.likes.firstOrNull()?.let { controller.playSong(it, uiState.likes, "Liked Songs") }
                                    },
                                    colors = ButtonDefaults.buttonColors(containerColor = GoldPrimary, contentColor = GoldInk),
                                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 6.dp),
                                ) {
                                    Icon(Icons.Rounded.PlayArrow, null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(4.dp))
                                    Text("Play All", fontWeight = FontWeight.Bold, fontSize = 12.sp)
                                }
                                Row(
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(Color.White.copy(alpha = 0.08f))
                                        .border(1.dp, GoldBorder.copy(alpha = 0.45f), RoundedCornerShape(999.dp))
                                        .clickable {
                                            val shuffled = uiState.likes.shuffled()
                                            shuffled.firstOrNull()?.let { controller.playSong(it, shuffled, "Liked Songs · Shuffled") }
                                        }
                                        .padding(horizontal = 12.dp, vertical = 8.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                                ) {
                                    Icon(Icons.Rounded.Shuffle, null, tint = TextPrimary, modifier = Modifier.size(15.dp))
                                    Text("Shuffle", color = TextPrimary, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                                }
                            }
                        }

                        if (uiState.likes.size >= 6) {
                            item {
                                OutlinedTextField(
                                    value = likesFilter,
                                    onValueChange = { likesFilter = it },
                                    placeholder = { Text("Filter liked songs...", fontSize = 12.sp) },
                                    leadingIcon = { Icon(Icons.Rounded.Search, null, tint = TextSecondary, modifier = Modifier.size(17.dp)) },
                                    singleLine = true,
                                    shape = RoundedCornerShape(999.dp),
                                    colors = OutlinedTextFieldDefaults.colors(
                                        focusedBorderColor = GoldBright,
                                        unfocusedBorderColor = GoldBorder.copy(alpha = 0.45f),
                                        focusedTextColor = TextPrimary,
                                        unfocusedTextColor = TextPrimary,
                                    ),
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            }
                        }

                        val filteredLikes = if (likesFilter.isBlank()) {
                            uiState.likes
                        } else {
                            uiState.likes.filter {
                                it.name.contains(likesFilter, ignoreCase = true) ||
                                    it.primaryArtistText().contains(likesFilter, ignoreCase = true)
                            }
                        }
                        itemsIndexed(filteredLikes, key = { i, s -> "lk_${i}_${s.id}" }) { idx, s ->
                            StandardSongRow(
                                song = s,
                                indexLabel = "${idx + 1}",
                                queue = filteredLikes,
                                contextLabel = "Liked Songs",
                                uiState = uiState,
                                offlineSongIds = offlineIds,
                                controller = controller,
                                onOpenPlaylistPicker = { onPickPlaylist(s) },
                            )
                        }
                    }
                }

                2 -> {
                    if (uiState.following.isEmpty()) {
                        item { Text("Follow artists to keep their hits close.", color = TextSecondary, modifier = Modifier.padding(20.dp)) }
                    } else {
                        item {
                            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                for (i in uiState.following.indices step 2) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        val a1 = uiState.following[i]
                                        LibraryArtistCard(
                                            name = a1.artistName,
                                            imageUrl = a1.imageUrl,
                                            onOpen = { controller.openArtist(a1.artistId) },
                                            onUnfollow = { controller.followOrUnfollowArtist(a1.artistId, a1.artistName, a1.imageUrl, true) },
                                            modifier = Modifier.weight(1f),
                                        )
                                        if (i + 1 < uiState.following.size) {
                                            val a2 = uiState.following[i + 1]
                                            LibraryArtistCard(
                                                name = a2.artistName,
                                                imageUrl = a2.imageUrl,
                                                onOpen = { controller.openArtist(a2.artistId) },
                                                onUnfollow = { controller.followOrUnfollowArtist(a2.artistId, a2.artistName, a2.imageUrl, true) },
                                                modifier = Modifier.weight(1f),
                                            )
                                        } else {
                                            Spacer(Modifier.weight(1f))
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                3 -> {
                    if (uiState.history.isEmpty()) {
                        item { Text("Your recent listening history will appear here.", color = TextSecondary, modifier = Modifier.padding(20.dp)) }
                    } else {
                        itemsIndexed(uiState.history, key = { i, s -> "hs_${i}_${s.id}" }) { idx, s ->
                            StandardSongRow(
                                song = s,
                                indexLabel = "${idx + 1}",
                                queue = uiState.history,
                                contextLabel = "Listening History",
                                uiState = uiState,
                                offlineSongIds = offlineIds,
                                controller = controller,
                                onOpenPlaylistPicker = { onPickPlaylist(s) },
                            )
                        }
                    }
                }

                4 -> {
                    val songsList = offlineTracks.map { it.song }
                    if (offlineTracks.isEmpty()) {
                        item { Text("Download tracks offline to listen without internet.", color = TextSecondary, modifier = Modifier.padding(20.dp)) }
                    } else {
                        itemsIndexed(offlineTracks, key = { _, r -> "off_${r.song.id}" }) { idx, rec ->
                            StandardSongRow(
                                song = rec.song,
                                indexLabel = "${idx + 1}",
                                queue = songsList,
                                contextLabel = "Offline Vault · ${formatFileSize(rec.sizeBytes)}",
                                uiState = uiState,
                                offlineSongIds = offlineIds,
                                controller = controller,
                                onOpenPlaylistPicker = { onPickPlaylist(rec.song) },
                            )
                        }
                    }
                }

                5 -> {
                    if (uiState.blocked.isEmpty()) {
                        item { Text("No muted tracks or artists.", color = TextSecondary, modifier = Modifier.padding(20.dp)) }
                    } else {
                        items(uiState.blocked, key = { "bl_${it.entityType}_${it.entityId}" }) { blk ->
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(14.dp))
                                    .background(Color.White.copy(alpha = 0.055f))
                                    .border(1.dp, Color.White.copy(alpha = 0.08f), RoundedCornerShape(14.dp))
                                    .padding(12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween,
                            ) {
                                Column {
                                    Text(blk.label.ifBlank { blk.entityId }, color = TextPrimary, fontWeight = FontWeight.SemiBold)
                                    Text(blk.entityType.uppercase(), color = StatusDanger, fontSize = 11.sp)
                                }
                                TextButton(onClick = { controller.unblockEntity(blk.entityType, blk.entityId) }) {
                                    Text("Unblock", color = GoldBright)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun LibraryPlaylistCollageCard(
    pl: `in`.hxdev.auroraflix.music.model.UserPlaylistDto,
    onOpen: () -> Unit,
    onDelete: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier
            .clip(RoundedCornerShape(14.dp))
            .background(Color.White.copy(alpha = 0.055f))
            .border(1.dp, GoldBorder.copy(alpha = 0.35f), RoundedCornerShape(14.dp))
            .clickable(onClick = onOpen)
            .padding(10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        MusicPlaylistCoverCollage(
            coverImages = pl.coverImages,
            fallbackUrl = pl.coverImages.firstOrNull().orEmpty(),
            title = pl.name,
            cornerRadius = 10.dp,
            modifier = Modifier.fillMaxWidth().aspectRatio(1f),
        )
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(pl.name, color = TextPrimary, fontWeight = FontWeight.Bold, fontSize = 13.5.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text("${pl.songCount} tracks", color = TextSecondary, fontSize = 11.sp)
            }
            IconButton(onClick = onDelete, modifier = Modifier.size(30.dp)) {
                Icon(Icons.Rounded.DeleteOutline, contentDescription = "Delete", tint = TextSecondary, modifier = Modifier.size(16.dp))
            }
        }
    }
}

@Composable
private fun LibraryArtistCard(
    name: String,
    imageUrl: String,
    onOpen: () -> Unit,
    onUnfollow: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier
            .clip(RoundedCornerShape(14.dp))
            .background(Color.White.copy(alpha = 0.055f))
            .border(1.dp, Color.White.copy(alpha = 0.10f), RoundedCornerShape(14.dp))
            .clickable(onClick = onOpen)
            .padding(12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(modifier = Modifier.size(88.dp).clip(CircleShape)) {
            AuroraPosterImage(imageUrl, imageUrl, name, Modifier.fillMaxSize())
        }
        Text(name, color = TextPrimary, fontWeight = FontWeight.Bold, fontSize = 13.5.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        TextButton(onClick = onUnfollow, contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp)) {
            Text("Following", color = GoldBright, fontSize = 11.5.sp, fontWeight = FontWeight.SemiBold)
        }
    }
}

@Composable
private fun MusicInsightsSubView(
    uiState: MusicUiState,
    controller: MusicPlaybackController,
    bottomPadding: Dp,
) {
    val st = uiState.analytics
    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 8.dp, bottom = bottomPadding),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        // Web AnalyticsView Header + 7d / 30d / 90d Period Selector
        item {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                MusicSectionHeader("Listening Insights")
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    listOf(7, 30, 90).forEach { d ->
                        val active = uiState.analyticsDays == d
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (active) GoldPrimary else ObsidianCard)
                                .border(1.dp, if (active) GoldBright else GoldBorder.copy(alpha = 0.4f), RoundedCornerShape(999.dp))
                                .clickable { controller.loadAnalytics(d) }
                                .padding(horizontal = 10.dp, vertical = 5.dp),
                        ) {
                            Text("${d}d", color = if (active) GoldInk else TextPrimary, fontSize = 11.5.sp, fontWeight = FontWeight.Bold)
                        }
                    }
                }
            }
        }

        // Web 2x2 Value-First KPI Cards
        item {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    InsightKpiCard(
                        icon = Icons.Rounded.AccessTime,
                        iconTint = GoldBright,
                        value = "${st.listeningMinutes}",
                        label = "Listening Minutes",
                        modifier = Modifier.weight(1f),
                    )
                    InsightKpiCard(
                        icon = Icons.Rounded.PlayArrow,
                        iconTint = AuroraCyan,
                        value = "${st.totalPlays}",
                        label = "Tracks Started",
                        modifier = Modifier.weight(1f),
                    )
                }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    InsightKpiCard(
                        icon = Icons.Rounded.LocalFireDepartment,
                        iconTint = StatusEmerald,
                        value = "${st.totalCompleted}",
                        label = "Completed Plays",
                        modifier = Modifier.weight(1f),
                    )
                    InsightKpiCard(
                        icon = Icons.Rounded.Favorite,
                        iconTint = GoldBright,
                        value = "${st.totalLikes}",
                        label = "Liked Songs",
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }

        if (st.topArtists.isNotEmpty()) {
            item { MusicSectionHeader("Top Artists") }
            val maxArtist = (st.topArtists.maxOfOrNull { it.count } ?: 1L).coerceAtLeast(1L)
            item {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .auroraPureGlass(RoundedCornerShape(16.dp))
                        .padding(14.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    st.topArtists.forEach { item ->
                        InsightGradientBarRow(
                            label = item.name,
                            valueText = "${item.count} plays",
                            ratio = (item.count.toFloat() / maxArtist.toFloat()).coerceIn(0.06f, 1f),
                            brush = Brush.horizontalGradient(listOf(GoldPrimary, GoldBright)),
                        )
                    }
                }
            }
        }

        if (st.topLanguages.isNotEmpty()) {
            item { MusicSectionHeader("Top Languages") }
            val maxLang = (st.topLanguages.maxOfOrNull { it.count } ?: 1L).coerceAtLeast(1L)
            item {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .auroraPureGlass(RoundedCornerShape(16.dp))
                        .padding(14.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    st.topLanguages.forEach { item ->
                        InsightGradientBarRow(
                            label = item.name,
                            valueText = "${item.count}",
                            ratio = (item.count.toFloat() / maxLang.toFloat()).coerceIn(0.06f, 1f),
                            brush = Brush.horizontalGradient(listOf(AuroraCyan, StatusEmerald)),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun InsightKpiCard(
    icon: ImageVector,
    iconTint: Color,
    value: String,
    label: String,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier
            .auroraPureGlass(RoundedCornerShape(16.dp))
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Icon(icon, null, tint = iconTint, modifier = Modifier.size(18.dp))
        Text(
            text = value,
            color = TextPrimary,
            fontSize = 26.sp,
            fontWeight = FontWeight.ExtraBold,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
        Text(
            text = label,
            color = TextSecondary,
            fontSize = 11.5.sp,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun InsightGradientBarRow(
    label: String,
    valueText: String,
    ratio: Float,
    brush: Brush,
) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            Text(label, color = TextPrimary, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
            Text(valueText, color = TextSecondary, fontSize = 12.sp, fontWeight = FontWeight.Bold)
        }
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(7.dp)
                .clip(RoundedCornerShape(999.dp))
                .background(ObsidianElevated),
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth(ratio)
                    .fillMaxHeight()
                    .clip(RoundedCornerShape(999.dp))
                    .background(brush),
            )
        }
    }
}

@Composable
private fun MusicSectionHeader(title: String) {
    Text(title, color = TextPrimary, fontSize = 17.sp, fontWeight = FontWeight.ExtraBold, modifier = Modifier.padding(top = 4.dp))
}

@Composable
private fun MusicSquareTile(
    imageUrl: String,
    title: String,
    subtitle: String,
    coverImages: List<String> = emptyList(),
    circleImage: Boolean = false,
    onClick: () -> Unit,
) {
    Column(
        modifier = Modifier
            .width(138.dp)
            .clip(RoundedCornerShape(14.dp))
            .background(Color.White.copy(alpha = 0.055f))
            .border(1.dp, GoldBorder.copy(alpha = 0.30f), RoundedCornerShape(14.dp))
            .clickable(onClick = onClick)
            .padding(9.dp),
    ) {
        if (circleImage) {
            Box(
                modifier = Modifier
                    .size(120.dp)
                    .clip(CircleShape),
            ) {
                AuroraPosterImage(imageUrl, imageUrl, title, Modifier.fillMaxSize())
            }
        } else {
            MusicPlaylistCoverCollage(
                coverImages = coverImages,
                fallbackUrl = imageUrl,
                title = title,
                cornerRadius = 10.dp,
                modifier = Modifier.size(120.dp),
            )
        }
        Spacer(Modifier.height(8.dp))
        Text(title, color = TextPrimary, fontSize = 13.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(subtitle, color = TextSecondary, fontSize = 11.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}
