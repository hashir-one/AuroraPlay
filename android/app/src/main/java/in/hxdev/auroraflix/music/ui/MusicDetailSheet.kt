package `in`.hxdev.auroraflix.music.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.QueueMusic
import androidx.compose.material.icons.rounded.Block
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Delete
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.material.icons.rounded.PersonAdd
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Shuffle
import androidx.compose.material.icons.rounded.SwapVert
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import `in`.hxdev.auroraflix.music.MusicDetailTarget
import `in`.hxdev.auroraflix.music.MusicPlaybackController
import `in`.hxdev.auroraflix.music.MusicUiState
import `in`.hxdev.auroraflix.music.model.SongDto
import `in`.hxdev.auroraflix.ui.components.AuroraGlassCircleButton
import `in`.hxdev.auroraflix.ui.components.AuroraPosterImage
import `in`.hxdev.auroraflix.ui.components.auroraPureGlass
import `in`.hxdev.auroraflix.ui.theme.AuroraCyan
import `in`.hxdev.auroraflix.ui.theme.GoldBorder
import `in`.hxdev.auroraflix.ui.theme.GoldBright
import `in`.hxdev.auroraflix.ui.theme.GoldInk
import `in`.hxdev.auroraflix.ui.theme.GoldPrimary
import `in`.hxdev.auroraflix.ui.theme.ObsidianBg
import `in`.hxdev.auroraflix.ui.theme.ObsidianCard
import `in`.hxdev.auroraflix.ui.theme.StatusDanger
import `in`.hxdev.auroraflix.ui.theme.StatusEmerald
import `in`.hxdev.auroraflix.ui.theme.TextPrimary
import `in`.hxdev.auroraflix.ui.theme.TextSecondary

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun MusicDetailOverlay(
    target: MusicDetailTarget?,
    uiState: MusicUiState,
    offlineSongIds: Set<String>,
    controller: MusicPlaybackController,
    bottomInsetDp: Dp,
) {
    if (target == null) return
    BackHandler { controller.closeDetail() }

    var playlistPickerSong by remember { mutableStateOf<SongDto?>(null) }
    var renameDialogOpen by remember { mutableStateOf(false) }
    var reorderMode by remember(target) { mutableStateOf(false) }

    val heroCover = remember(target) {
        when (target) {
            is MusicDetailTarget.AlbumDetail -> target.data?.bestCoverUrl().orEmpty()
            is MusicDetailTarget.ArtistDetail -> target.data?.bestCoverUrl().orEmpty()
            is MusicDetailTarget.CatalogPlaylistDetail -> target.data?.bestCoverUrl().orEmpty()
            is MusicDetailTarget.UserPlaylistDetail -> target.data?.coverImages?.firstOrNull().orEmpty()
        }
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(ObsidianBg),
    ) {
        AuroraOrbBackdrop(coverUrl = heroCover)

        Column(
            modifier = Modifier
                .fillMaxSize()
                .statusBarsPadding()
                .navigationBarsPadding(),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                AuroraGlassCircleButton(
                    onClick = { controller.closeDetail() },
                    size = 40.dp,
                ) {
                    Icon(Icons.AutoMirrored.Rounded.ArrowBack, contentDescription = "Back", tint = TextPrimary)
                }
                Text(
                    text = when (target) {
                        is MusicDetailTarget.AlbumDetail -> target.data?.name ?: "Album"
                        is MusicDetailTarget.ArtistDetail -> target.data?.name ?: "Artist"
                        is MusicDetailTarget.CatalogPlaylistDetail -> target.data?.name ?: "Curated Playlist"
                        is MusicDetailTarget.UserPlaylistDetail -> target.data?.name ?: "Your Playlist"
                    },
                    color = TextPrimary,
                    fontSize = 17.sp,
                    fontWeight = FontWeight.ExtraBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }

            val isLoading = when (target) {
                is MusicDetailTarget.AlbumDetail -> target.loading
                is MusicDetailTarget.ArtistDetail -> target.loading
                is MusicDetailTarget.CatalogPlaylistDetail -> target.loading
                is MusicDetailTarget.UserPlaylistDetail -> target.loading
            }
            val errorMsg = when (target) {
                is MusicDetailTarget.AlbumDetail -> target.error
                is MusicDetailTarget.ArtistDetail -> target.error
                is MusicDetailTarget.CatalogPlaylistDetail -> target.error
                is MusicDetailTarget.UserPlaylistDetail -> target.error
            }

            when {
                isLoading -> {
                    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(color = GoldBright)
                    }
                }
                errorMsg != null -> {
                    Box(Modifier.fillMaxSize().padding(24.dp), contentAlignment = Alignment.Center) {
                        Text(errorMsg, color = StatusDanger)
                    }
                }
                else -> {
                    LazyColumn(
                        modifier = Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 6.dp, bottom = bottomInsetDp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        when (target) {
                            is MusicDetailTarget.AlbumDetail -> {
                                val al = target.data ?: return@LazyColumn
                                item {
                                    DetailHeroBanner(
                                        coverImages = emptyList(),
                                        coverUrl = al.bestCoverUrl(),
                                        badgeLabel = "ALBUM",
                                        title = al.name,
                                        subtitle = buildString {
                                            append("${al.songs.size} tracks")
                                            append(" · ").append(formatCollectionRuntime(al.songs))
                                            if (al.year > 0) append(" · ").append(al.year)
                                        },
                                        onPlayAll = {
                                            al.songs.firstOrNull()?.let { first ->
                                                controller.playSong(first, al.songs, al.name)
                                            }
                                        },
                                        onShuffleAll = {
                                            if (al.songs.isNotEmpty()) {
                                                val shuffled = al.songs.shuffled()
                                                controller.playSong(shuffled.first(), shuffled, "${al.name} · Shuffled")
                                            }
                                        },
                                        onQueueAll = {
                                            al.songs.forEach { controller.addToQueue(it) }
                                        },
                                    )
                                }
                                itemsIndexed(al.songs, key = { i, s -> "${i}_${s.id}" }) { idx, s ->
                                    StandardSongRow(
                                        song = s,
                                        indexLabel = "${idx + 1}",
                                        queue = al.songs,
                                        contextLabel = al.name,
                                        uiState = uiState,
                                        offlineSongIds = offlineSongIds,
                                        controller = controller,
                                        onOpenPlaylistPicker = { playlistPickerSong = s },
                                    )
                                }
                            }

                            is MusicDetailTarget.CatalogPlaylistDetail -> {
                                val pl = target.data ?: return@LazyColumn
                                item {
                                    DetailHeroBanner(
                                        coverImages = emptyList(),
                                        coverUrl = pl.bestCoverUrl(),
                                        badgeLabel = "CURATED PLAYLIST",
                                        title = pl.name,
                                        subtitle = buildString {
                                            if (pl.description.isNotBlank()) append(pl.description).append(" · ")
                                            append("${pl.songs.size} tracks · ${formatCollectionRuntime(pl.songs)}")
                                        },
                                        onPlayAll = {
                                            pl.songs.firstOrNull()?.let { first ->
                                                controller.playSong(first, pl.songs, pl.name)
                                            }
                                        },
                                        onShuffleAll = {
                                            if (pl.songs.isNotEmpty()) {
                                                val shuffled = pl.songs.shuffled()
                                                controller.playSong(shuffled.first(), shuffled, "${pl.name} · Shuffled")
                                            }
                                        },
                                        onQueueAll = {
                                            pl.songs.forEach { controller.addToQueue(it) }
                                        },
                                    )
                                }
                                itemsIndexed(pl.songs, key = { i, s -> "${i}_${s.id}" }) { idx, s ->
                                    StandardSongRow(
                                        song = s,
                                        indexLabel = "${idx + 1}",
                                        queue = pl.songs,
                                        contextLabel = pl.name,
                                        uiState = uiState,
                                        offlineSongIds = offlineSongIds,
                                        controller = controller,
                                        onOpenPlaylistPicker = { playlistPickerSong = s },
                                    )
                                }
                            }

                            is MusicDetailTarget.UserPlaylistDetail -> {
                                val pl = target.data ?: return@LazyColumn
                                item {
                                    DetailHeroBanner(
                                        coverImages = pl.coverImages,
                                        coverUrl = pl.coverImages.firstOrNull().orEmpty(),
                                        badgeLabel = "YOUR PLAYLIST",
                                        title = pl.name,
                                        subtitle = "${pl.songs.size} tracks · ${formatCollectionRuntime(pl.songs)}",
                                        onPlayAll = {
                                            pl.songs.firstOrNull()?.let { first ->
                                                controller.playSong(first, pl.songs, pl.name)
                                            }
                                        },
                                        onShuffleAll = {
                                            if (pl.songs.isNotEmpty()) {
                                                val shuffled = pl.songs.shuffled()
                                                controller.playSong(shuffled.first(), shuffled, "${pl.name} · Shuffled")
                                            }
                                        },
                                        onQueueAll = {
                                            pl.songs.forEach { controller.addToQueue(it) }
                                        },
                                        extraActions = {
                                            if (pl.songs.size > 1) {
                                                DetailGlassChip(
                                                    icon = Icons.Rounded.SwapVert,
                                                    label = if (reorderMode) "Done" else "Reorder",
                                                    active = reorderMode,
                                                    onClick = { reorderMode = !reorderMode },
                                                )
                                            }
                                            DetailGlassChip(
                                                icon = Icons.Rounded.Edit,
                                                label = "Rename",
                                                onClick = { renameDialogOpen = true },
                                            )
                                            DetailGlassChip(
                                                icon = Icons.Rounded.Delete,
                                                label = "Delete",
                                                tint = StatusDanger,
                                                onClick = { controller.deletePlaylist(pl.id) },
                                            )
                                        },
                                    )
                                }
                                itemsIndexed(pl.songs, key = { i, s -> "${i}_${s.id}" }) { idx, s ->
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        Box(modifier = Modifier.weight(1f)) {
                                            StandardSongRow(
                                                song = s,
                                                indexLabel = "${idx + 1}",
                                                queue = pl.songs,
                                                contextLabel = pl.name,
                                                uiState = uiState,
                                                offlineSongIds = offlineSongIds,
                                                controller = controller,
                                                onOpenPlaylistPicker = { playlistPickerSong = s },
                                            )
                                        }
                                        if (reorderMode) {
                                            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                                AuroraGlassCircleButton(
                                                    onClick = { controller.reorderUserPlaylistSong(pl.id, idx, idx - 1) },
                                                    enabled = idx > 0,
                                                    size = 32.dp,
                                                ) {
                                                    Icon(Icons.Rounded.KeyboardArrowUp, "Move up", tint = if (idx > 0) GoldBright else TextSecondary, modifier = Modifier.size(16.dp))
                                                }
                                                AuroraGlassCircleButton(
                                                    onClick = { controller.reorderUserPlaylistSong(pl.id, idx, idx + 1) },
                                                    enabled = idx < pl.songs.lastIndex,
                                                    size = 32.dp,
                                                ) {
                                                    Icon(Icons.Rounded.KeyboardArrowDown, "Move down", tint = if (idx < pl.songs.lastIndex) GoldBright else TextSecondary, modifier = Modifier.size(16.dp))
                                                }
                                            }
                                        }
                                    }
                                }
                            }

                            is MusicDetailTarget.ArtistDetail -> {
                                val ar = target.data ?: return@LazyColumn
                                item {
                                    Column(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .clip(RoundedCornerShape(20.dp))
                                            .background(Brush.linearGradient(listOf(GoldPrimary.copy(alpha = 0.18f), AuroraCyan.copy(alpha = 0.10f))))
                                            .auroraPureGlass(RoundedCornerShape(20.dp), strong = true)
                                            .padding(16.dp),
                                        verticalArrangement = Arrangement.spacedBy(12.dp),
                                    ) {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                                            Box(modifier = Modifier.size(84.dp).clip(CircleShape)) {
                                                AuroraPosterImage(ar.bestCoverUrl(), ar.bestCoverUrl(), ar.name, Modifier.fillMaxSize())
                                            }
                                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                                Text(
                                                    text = if (ar.isVerified) "VERIFIED ARTIST" else "ARTIST",
                                                    color = GoldBright,
                                                    fontSize = 10.5.sp,
                                                    fontWeight = FontWeight.ExtraBold,
                                                    letterSpacing = 0.8.sp,
                                                )
                                                Text(ar.name, color = TextPrimary, fontSize = 22.sp, fontWeight = FontWeight.ExtraBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                                                if (ar.fanCount.isNotBlank() || ar.dominantLanguage.isNotBlank()) {
                                                    Text(
                                                        listOf(ar.dominantLanguage, if (ar.fanCount.isNotBlank()) "${ar.fanCount} listeners" else "").filter { it.isNotBlank() }.joinToString(" · "),
                                                        color = TextSecondary,
                                                        fontSize = 12.sp,
                                                    )
                                                }
                                            }
                                        }
                                        FlowRow(
                                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                                            verticalArrangement = Arrangement.spacedBy(8.dp),
                                        ) {
                                            if (ar.topSongs.isNotEmpty()) {
                                                Button(
                                                    onClick = {
                                                        ar.topSongs.firstOrNull()?.let { controller.playSong(it, ar.topSongs, ar.name) }
                                                    },
                                                    colors = ButtonDefaults.buttonColors(containerColor = GoldPrimary, contentColor = GoldInk),
                                                ) {
                                                    Icon(Icons.Rounded.PlayArrow, null, modifier = Modifier.size(18.dp))
                                                    Spacer(Modifier.width(4.dp))
                                                    Text("Play Top Songs", fontWeight = FontWeight.Bold)
                                                }
                                            }
                                            DetailGlassChip(
                                                icon = if (ar.isFollowing) Icons.Rounded.Check else Icons.Rounded.PersonAdd,
                                                label = if (ar.isFollowing) "Following" else "Follow",
                                                active = ar.isFollowing,
                                                tint = if (ar.isFollowing) StatusEmerald else TextPrimary,
                                                onClick = { controller.followOrUnfollowArtist(ar.id, ar.name, ar.bestCoverUrl(), ar.isFollowing) },
                                            )
                                            DetailGlassChip(
                                                icon = Icons.Rounded.Block,
                                                label = "Mute Artist",
                                                tint = StatusDanger,
                                                onClick = { controller.blockEntity("artist", ar.id, ar.name) },
                                            )
                                        }
                                    }
                                }
                                if (ar.topSongs.isNotEmpty()) {
                                    item { Text("Popular Tracks", color = TextPrimary, fontSize = 17.sp, fontWeight = FontWeight.ExtraBold, modifier = Modifier.padding(top = 6.dp)) }
                                    itemsIndexed(ar.topSongs.take(15), key = { i, s -> "top_${i}_${s.id}" }) { idx, s ->
                                        StandardSongRow(
                                            song = s,
                                            indexLabel = "${idx + 1}",
                                            queue = ar.topSongs,
                                            contextLabel = ar.name,
                                            uiState = uiState,
                                            offlineSongIds = offlineSongIds,
                                            controller = controller,
                                            onOpenPlaylistPicker = { playlistPickerSong = s },
                                        )
                                    }
                                }
                                if (ar.topAlbums.isNotEmpty()) {
                                    item { Text("Albums", color = TextPrimary, fontSize = 17.sp, fontWeight = FontWeight.ExtraBold, modifier = Modifier.padding(top = 8.dp)) }
                                    item {
                                        LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                            items(ar.topAlbums, key = { it.id }) { al ->
                                                Column(
                                                    modifier = Modifier
                                                        .width(134.dp)
                                                        .clip(RoundedCornerShape(14.dp))
                                                        .background(Color.White.copy(alpha = 0.055f))
                                                        .border(1.dp, GoldBorder.copy(alpha = 0.35f), RoundedCornerShape(14.dp))
                                                        .clickable { controller.openAlbum(al.id) }
                                                        .padding(9.dp),
                                                ) {
                                                    AuroraPosterImage(al.bestCoverUrl(), al.bestCoverUrl(), al.name, Modifier.size(116.dp).clip(RoundedCornerShape(10.dp)))
                                                    Spacer(Modifier.height(7.dp))
                                                    Text(al.name, color = TextPrimary, fontSize = 13.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                                    Text(if (al.year > 0) "${al.year}" else "Album", color = TextSecondary, fontSize = 11.sp, maxLines = 1)
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    if (renameDialogOpen && target is MusicDetailTarget.UserPlaylistDetail) {
        val pl = target.data
        var renameTxt by remember(pl?.id) { mutableStateOf(pl?.name.orEmpty()) }
        AlertDialog(
            onDismissRequest = { renameDialogOpen = false },
            containerColor = ObsidianCard,
            title = { Text("Rename Playlist", color = TextPrimary, fontWeight = FontWeight.Bold) },
            text = {
                OutlinedTextField(
                    value = renameTxt,
                    onValueChange = { renameTxt = it },
                    singleLine = true,
                    colors = OutlinedTextFieldDefaults.colors(
                        focusedBorderColor = GoldBright,
                        unfocusedBorderColor = GoldBorder,
                        focusedTextColor = TextPrimary,
                        unfocusedTextColor = TextPrimary,
                    ),
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        if (pl != null && renameTxt.isNotBlank()) controller.renamePlaylist(pl.id, renameTxt.trim())
                        renameDialogOpen = false
                    },
                ) {
                    Text("Save", color = GoldBright)
                }
            },
            dismissButton = {
                TextButton(onClick = { renameDialogOpen = false }) { Text("Cancel", color = TextSecondary) }
            },
        )
    }

    PlaylistPickerDialog(
        song = playlistPickerSong,
        playlists = uiState.playlists,
        onDismiss = { playlistPickerSong = null },
        onPickPlaylist = { pid, targetSong -> controller.addSongToPlaylist(pid, targetSong) },
        onCreateNewPlaylist = { name, targetSong -> controller.createPlaylist(name, "", targetSong) },
    )
}

private fun formatCollectionRuntime(songs: List<SongDto>): String {
    val mins = (songs.sumOf { it.duration.coerceAtLeast(0) } / 60).coerceAtLeast(1)
    return if (mins >= 60) "${mins / 60} hr ${mins % 60} min" else "$mins min"
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DetailHeroBanner(
    coverImages: List<String>,
    coverUrl: String,
    badgeLabel: String,
    title: String,
    subtitle: String,
    onPlayAll: () -> Unit,
    onShuffleAll: () -> Unit,
    onQueueAll: () -> Unit,
    extraActions: (@Composable () -> Unit)? = null,
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .auroraPureGlass(RoundedCornerShape(20.dp), strong = true)
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            MusicPlaylistCoverCollage(
                coverImages = coverImages,
                fallbackUrl = coverUrl,
                title = title,
                cornerRadius = 14.dp,
                modifier = Modifier.size(104.dp),
            )
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(badgeLabel, color = GoldBright, fontSize = 10.sp, fontWeight = FontWeight.ExtraBold, letterSpacing = 0.8.sp)
                Text(title, color = TextPrimary, fontSize = 20.sp, fontWeight = FontWeight.ExtraBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(subtitle, color = TextSecondary, fontSize = 12.sp, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Button(
                onClick = onPlayAll,
                colors = ButtonDefaults.buttonColors(containerColor = GoldPrimary, contentColor = GoldInk),
                contentPadding = PaddingValues(horizontal = 16.dp, vertical = 8.dp),
            ) {
                Icon(Icons.Rounded.PlayArrow, null, modifier = Modifier.size(18.dp))
                Spacer(Modifier.width(4.dp))
                Text("Play All", fontWeight = FontWeight.Bold, fontSize = 13.sp)
            }
            DetailGlassChip(icon = Icons.Rounded.Shuffle, label = "Shuffle", onClick = onShuffleAll)
            DetailGlassChip(icon = Icons.AutoMirrored.Rounded.QueueMusic, label = "Queue All", onClick = onQueueAll)
            extraActions?.invoke()
        }
    }
}

@Composable
private fun DetailGlassChip(
    icon: ImageVector,
    label: String,
    active: Boolean = false,
    tint: Color = TextPrimary,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .clip(RoundedCornerShape(999.dp))
            .background(if (active) GoldPrimary else Color.White.copy(alpha = 0.08f))
            .border(1.dp, if (active) GoldBright else GoldBorder.copy(alpha = 0.45f), RoundedCornerShape(999.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Icon(icon, null, tint = if (active) GoldInk else tint, modifier = Modifier.size(15.dp))
        Text(label, color = if (active) GoldInk else tint, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
    }
}

@Composable
fun StandardSongRow(
    song: SongDto,
    indexLabel: String? = null,
    queue: List<SongDto> = listOf(song),
    contextLabel: String = "",
    playAsRadio: Boolean = false,
    searchQueryLabel: String = "",
    uiState: MusicUiState,
    offlineSongIds: Set<String>,
    controller: MusicPlaybackController,
    onOpenPlaylistPicker: () -> Unit,
) {
    SongRowCard(
        song = song,
        isCurrent = uiState.currentTrack?.id == song.id,
        isPlaying = uiState.playing && uiState.currentTrack?.id == song.id,
        isLiked = uiState.likedIds.contains(song.id),
        isOffline = offlineSongIds.contains(song.id),
        indexLabel = indexLabel,
        onClick = {
            if (playAsRadio) {
                controller.playSearchSong(song, searchQueryLabel)
            } else {
                controller.playSong(song, queue, contextLabel)
            }
        },
        onToggleLike = { controller.toggleLike(song) },
        onPlayNext = { controller.playNext(song) },
        onAddToQueue = { controller.addToQueue(song) },
        onAddToPlaylist = onOpenPlaylistPicker,
        onStartRadio = { controller.startRadioFromSong(song) },
        onDownloadOffline = { controller.downloadOffline(song) },
        onRemoveOffline = { controller.removeOffline(song.id) },
        onBlockSong = { controller.blockEntity("song", song.id, song.name) },
        onOpenAlbum = { if (song.album.id.isNotBlank()) controller.openAlbum(song.album.id) },
        onOpenArtist = {
            val aid = song.primaryArtistId()
            if (aid.isNotBlank()) controller.openArtist(aid)
        },
    )
}
