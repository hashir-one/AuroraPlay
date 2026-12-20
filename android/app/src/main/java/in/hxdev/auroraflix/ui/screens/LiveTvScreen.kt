package `in`.hxdev.auroraflix.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Clear
import androidx.compose.material.icons.rounded.Favorite
import androidx.compose.material.icons.rounded.FavoriteBorder
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.LiveTv
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Public
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import `in`.hxdev.auroraflix.data.local.UserPreferences
import `in`.hxdev.auroraflix.data.model.LiveCategoryFacetDto
import `in`.hxdev.auroraflix.data.model.LiveChannelDto
import `in`.hxdev.auroraflix.data.model.LiveCountryFacetDto
import `in`.hxdev.auroraflix.data.remote.AuroraApiClient
import `in`.hxdev.auroraflix.player.LiveChannelSessionStore
import `in`.hxdev.auroraflix.ui.components.AuroraGlossyButton
import `in`.hxdev.auroraflix.ui.components.AuroraVaultMiniCrest
import `in`.hxdev.auroraflix.ui.components.GoldQualityBadge
import `in`.hxdev.auroraflix.ui.components.LiveChannelLogoBox
import `in`.hxdev.auroraflix.ui.components.auroraPureGlass
import `in`.hxdev.auroraflix.ui.components.auroraTvFocusable
import `in`.hxdev.auroraflix.ui.theme.GoldBorder
import `in`.hxdev.auroraflix.ui.theme.GoldBright
import `in`.hxdev.auroraflix.ui.theme.GoldInk
import `in`.hxdev.auroraflix.ui.theme.GoldPrimary
import `in`.hxdev.auroraflix.ui.theme.LocalExtraBottomInset
import `in`.hxdev.auroraflix.ui.theme.ObsidianBg
import `in`.hxdev.auroraflix.ui.theme.ObsidianCard
import `in`.hxdev.auroraflix.ui.theme.ObsidianElevated
import `in`.hxdev.auroraflix.ui.theme.ObsidianSurface
import `in`.hxdev.auroraflix.ui.theme.StatusDanger
import `in`.hxdev.auroraflix.ui.theme.StatusEmerald
import `in`.hxdev.auroraflix.ui.theme.TextPrimary
import `in`.hxdev.auroraflix.ui.theme.TextSecondary
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun LiveTvScreen(
    apiClient: AuroraApiClient,
    userPreferences: UserPreferences,
    sessionStore: LiveChannelSessionStore,
    onPlayChannel: (LiveChannelDto) -> Unit,
) {
    val prefs by userPreferences.state.collectAsState()
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }

    var query by remember { mutableStateOf("") }
    var selectedCategory by remember { mutableStateOf("") }
    var selectedCountry by remember(prefs.liveCountryCode) { mutableStateOf(prefs.liveCountryCode) }
    var favoritesOnly by remember { mutableStateOf(false) }
    var hideGeoBlocked by remember(prefs.liveHideGeoBlocked) { mutableStateOf(prefs.liveHideGeoBlocked) }

    var categories by remember { mutableStateOf<List<LiveCategoryFacetDto>>(emptyList()) }
    var countries by remember { mutableStateOf<List<LiveCountryFacetDto>>(emptyList()) }
    var channels by remember { mutableStateOf<List<LiveChannelDto>>(emptyList()) }
    var favoriteRail by remember { mutableStateOf<List<LiveChannelDto>>(emptyList()) }
    var total by remember { mutableIntStateOf(0) }
    var hasMore by remember { mutableStateOf(false) }
    var loading by remember { mutableStateOf(true) }
    var loadingMore by remember { mutableStateOf(false) }
    var refreshing by remember { mutableStateOf(false) }
    var backendSyncing by remember { mutableStateOf(false) }
    var showCountrySheet by remember { mutableStateOf(false) }
    var countryQuery by remember { mutableStateOf("") }
    var errorMsg by remember { mutableStateOf<String?>(null) }

    suspend fun fetchFacetsAndFavorites() {
        apiClient.getLiveFilters()
            .onSuccess { resp ->
                categories = resp.categories
                countries = resp.countries
                backendSyncing = resp.syncing
            }
        apiClient.getLiveChannels(favoritesOnly = true, limit = 30, offset = 0)
            .onSuccess { favRes ->
                favoriteRail = favRes.items
            }
    }

    suspend fun fetchFirstPage() {
        loading = channels.isEmpty()
        errorMsg = null
        apiClient.getLiveChannels(
            category = selectedCategory,
            country = selectedCountry,
            query = query,
            favoritesOnly = favoritesOnly,
            hideGeoBlocked = hideGeoBlocked,
            limit = 60,
            offset = 0,
        ).onSuccess { resp ->
            channels = resp.items
            total = resp.total
            hasMore = resp.hasMore
            sessionStore.setChannels(resp.items)
        }.onFailure { err ->
            errorMsg = err.message ?: "Failed to load Live TV channels"
        }
        loading = false
    }

    fun loadMore() {
        if (loadingMore || !hasMore) return
        loadingMore = true
        scope.launch {
            apiClient.getLiveChannels(
                category = selectedCategory,
                country = selectedCountry,
                query = query,
                favoritesOnly = favoritesOnly,
                hideGeoBlocked = hideGeoBlocked,
                limit = 60,
                offset = channels.size,
            ).onSuccess { resp ->
                val merged = (channels + resp.items).distinctBy { it.channelId }
                channels = merged
                total = resp.total
                hasMore = resp.hasMore
                sessionStore.setChannels(merged)
            }
            loadingMore = false
        }
    }

    fun toggleFavorite(ch: LiveChannelDto) {
        val nextFav = !ch.isFavorite
        channels = channels.map { if (it.channelId == ch.channelId) it.copy(isFavorite = nextFav) else it }
        favoriteRail = if (nextFav) {
            listOf(ch.copy(isFavorite = true)) + favoriteRail.filterNot { it.channelId == ch.channelId }
        } else {
            favoriteRail.filterNot { it.channelId == ch.channelId }
        }
        sessionStore.updateFavorite(ch.channelId, nextFav)
        scope.launch {
            apiClient.setLiveFavorite(ch.channelId, nextFav)
                .onSuccess { confirmed ->
                    channels = channels.map { if (it.channelId == ch.channelId) it.copy(isFavorite = confirmed) else it }
                    sessionStore.updateFavorite(ch.channelId, confirmed)
                    snackbar.showSnackbar(if (confirmed) "Added ${ch.name} to Favorites" else "Removed from Favorites")
                }
                .onFailure {
                    channels = channels.map { if (it.channelId == ch.channelId) it.copy(isFavorite = !nextFav) else it }
                    sessionStore.updateFavorite(ch.channelId, !nextFav)
                }
        }
    }

    LaunchedEffect(prefs.activeProfileId) {
        fetchFacetsAndFavorites()
    }

    LaunchedEffect(query, selectedCategory, selectedCountry, favoritesOnly, hideGeoBlocked, prefs.activeProfileId) {
        if (query.isNotBlank()) delay(240L)
        fetchFirstPage()
    }

    val activeCountryLabel = remember(selectedCountry, countries) {
        if (selectedCountry.isBlank()) {
            "All Countries"
        } else {
            val found = countries.firstOrNull { it.code.equals(selectedCountry, ignoreCase = true) }
            if (found != null) "${found.flag.ifBlank { "🌍" }} ${found.name}" else selectedCountry
        }
    }

    Scaffold(
        containerColor = ObsidianBg,
        snackbarHost = {
            SnackbarHost(
                hostState = snackbar,
                modifier = Modifier.navigationBarsPadding().padding(bottom = 84.dp + LocalExtraBottomInset.current),
            )
        },
        topBar = {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(
                        Brush.verticalGradient(
                            0.0f to ObsidianBg.copy(alpha = 0.90f),
                            1.0f to Color.Transparent,
                        ),
                    )
                    .statusBarsPadding()
                    .padding(horizontal = 14.dp, vertical = 8.dp),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .auroraPureGlass(shape = RoundedCornerShape(22.dp), strong = true)
                        .padding(horizontal = 14.dp, vertical = 12.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            AuroraVaultMiniCrest(size = 22.dp)
                            Spacer(Modifier.width(8.dp))
                            Text(
                                text = "Live TV",
                                color = TextPrimary,
                                fontWeight = FontWeight.ExtraBold,
                                fontSize = 18.sp,
                            )
                            if (prefs.activeProfileKids) {
                                Spacer(Modifier.width(8.dp))
                                Box(
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(8.dp))
                                        .background(StatusEmerald.copy(alpha = 0.18f))
                                        .border(1.dp, StatusEmerald.copy(alpha = 0.55f), RoundedCornerShape(8.dp))
                                        .padding(horizontal = 7.dp, vertical = 2.dp),
                                ) {
                                    Text("KIDS", color = StatusEmerald, fontSize = 10.sp, fontWeight = FontWeight.Black)
                                }
                            }
                        }
                        Box(
                            modifier = Modifier
                                .auroraPureGlass(shape = CircleShape, accentRim = true)
                                .padding(horizontal = 10.dp, vertical = 4.dp),
                        ) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                                Box(
                                    modifier = Modifier
                                        .size(7.dp)
                                        .clip(CircleShape)
                                        .background(if (loading || backendSyncing) GoldBright else StatusEmerald),
                                )
                                Text(
                                    text = if (loading) "Loading..." else "$total channels",
                                    color = GoldBright,
                                    fontSize = 11.sp,
                                    fontWeight = FontWeight.SemiBold,
                                )
                            }
                        }
                    }

                    OutlinedTextField(
                        value = query,
                        onValueChange = { query = it },
                        placeholder = { Text("Search live channels, news, sports, networks...") },
                        leadingIcon = { Icon(Icons.Rounded.Search, null, tint = GoldBright) },
                        trailingIcon = {
                            if (query.isNotEmpty()) {
                                IconButton(onClick = { query = "" }) {
                                    Icon(Icons.Rounded.Clear, null, tint = TextSecondary)
                                }
                            }
                        },
                        singleLine = true,
                        shape = RoundedCornerShape(14.dp),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = GoldBright,
                            unfocusedBorderColor = Color.White.copy(alpha = 0.16f),
                            focusedContainerColor = Color(0x660B0C12),
                            unfocusedContainerColor = Color(0x52090A0F),
                            focusedTextColor = TextPrimary,
                            unfocusedTextColor = TextPrimary,
                            focusedPlaceholderColor = TextSecondary,
                            unfocusedPlaceholderColor = TextSecondary,
                        ),
                        modifier = Modifier.fillMaxWidth(),
                    )

                    // Country picker + Favorites + Hide Geo toggles
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        item {
                            Row(
                                modifier = Modifier
                                    .clip(CircleShape)
                                    .background(if (selectedCountry.isNotBlank()) GoldPrimary else Color(0x33FFFFFF))
                                    .border(
                                        1.dp,
                                        if (selectedCountry.isNotBlank()) GoldBright else Color.White.copy(alpha = 0.16f),
                                        CircleShape,
                                    )
                                    .clickable { showCountrySheet = true }
                                    .padding(horizontal = 12.dp, vertical = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Icon(
                                    Icons.Rounded.Public,
                                    null,
                                    tint = if (selectedCountry.isNotBlank()) GoldInk else GoldBright,
                                    modifier = Modifier.size(14.dp),
                                )
                                Text(
                                    text = activeCountryLabel,
                                    color = if (selectedCountry.isNotBlank()) GoldInk else TextPrimary,
                                    fontSize = 11.5.sp,
                                    fontWeight = FontWeight.Bold,
                                    maxLines = 1,
                                )
                                Icon(
                                    Icons.Rounded.KeyboardArrowDown,
                                    null,
                                    tint = if (selectedCountry.isNotBlank()) GoldInk else TextSecondary,
                                    modifier = Modifier.size(15.dp),
                                )
                            }
                        }

                        item {
                            Row(
                                modifier = Modifier
                                    .clip(CircleShape)
                                    .background(if (favoritesOnly) GoldPrimary else Color(0x33FFFFFF))
                                    .border(
                                        1.dp,
                                        if (favoritesOnly) GoldBright else Color.White.copy(alpha = 0.16f),
                                        CircleShape,
                                    )
                                    .clickable { favoritesOnly = !favoritesOnly }
                                    .padding(horizontal = 12.dp, vertical = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Icon(
                                    if (favoritesOnly) Icons.Rounded.Favorite else Icons.Rounded.FavoriteBorder,
                                    null,
                                    tint = if (favoritesOnly) GoldInk else GoldBright,
                                    modifier = Modifier.size(14.dp),
                                )
                                Text(
                                    text = "Favorites",
                                    color = if (favoritesOnly) GoldInk else TextPrimary,
                                    fontSize = 11.5.sp,
                                    fontWeight = FontWeight.Bold,
                                )
                            }
                        }

                        item {
                            Box(
                                modifier = Modifier
                                    .clip(CircleShape)
                                    .background(if (hideGeoBlocked) GoldPrimary else Color(0x33FFFFFF))
                                    .border(
                                        1.dp,
                                        if (hideGeoBlocked) GoldBright else Color.White.copy(alpha = 0.16f),
                                        CircleShape,
                                    )
                                    .clickable {
                                        val next = !hideGeoBlocked
                                        hideGeoBlocked = next
                                        userPreferences.setLiveHideGeoBlocked(next)
                                    }
                                    .padding(horizontal = 12.dp, vertical = 6.dp),
                            ) {
                                Text(
                                    text = if (hideGeoBlocked) "Open Access Only" else "Hide Geo-Blocked",
                                    color = if (hideGeoBlocked) GoldInk else TextSecondary,
                                    fontSize = 11.5.sp,
                                    fontWeight = FontWeight.SemiBold,
                                )
                            }
                        }
                    }

                    // Scrollable Category chips
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        item {
                            val sel = selectedCategory.isBlank()
                            CategoryFilterPill(
                                label = "All Categories",
                                selected = sel,
                                onClick = { selectedCategory = "" },
                            )
                        }
                        items(categories, key = { it.id }) { cat ->
                            val sel = selectedCategory.equals(cat.id, ignoreCase = true)
                            CategoryFilterPill(
                                label = "${cat.name} (${cat.count})",
                                selected = sel,
                                onClick = { selectedCategory = if (sel) "" else cat.id },
                            )
                        }
                    }
                }
            }
        },
    ) { innerPadding ->
        val navBottomClearance = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(top = innerPadding.calculateTopPadding()),
        ) {
            when {
                loading && channels.isEmpty() -> {
                    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(color = GoldBright)
                    }
                }
                errorMsg != null && channels.isEmpty() -> {
                    Column(
                        modifier = Modifier.fillMaxSize().padding(24.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.Center,
                    ) {
                        Text("Could not load Live TV", color = TextPrimary, fontSize = 17.sp, fontWeight = FontWeight.Bold)
                        Spacer(Modifier.height(6.dp))
                        Text(errorMsg.orEmpty(), color = TextSecondary, fontSize = 13.sp)
                        Spacer(Modifier.height(14.dp))
                        AuroraGlossyButton(
                            onClick = {
                                scope.launch {
                                    fetchFacetsAndFavorites()
                                    fetchFirstPage()
                                }
                            },
                        ) {
                            Icon(Icons.Rounded.Refresh, null, modifier = Modifier.size(16.dp))
                            Spacer(Modifier.width(6.dp))
                            Text("Retry", fontWeight = FontWeight.Bold)
                        }
                    }
                }
                else -> {
                    PullToRefreshBox(
                        isRefreshing = refreshing,
                        onRefresh = {
                            refreshing = true
                            scope.launch {
                                fetchFacetsAndFavorites()
                                fetchFirstPage()
                                refreshing = false
                            }
                        },
                        modifier = Modifier.fillMaxSize(),
                    ) {
                        LazyVerticalGrid(
                            columns = GridCells.Adaptive(minSize = 158.dp),
                            contentPadding = PaddingValues(
                                start = 14.dp,
                                end = 14.dp,
                                top = 8.dp,
                                bottom = 104.dp + navBottomClearance + LocalExtraBottomInset.current,
                            ),
                            horizontalArrangement = Arrangement.spacedBy(11.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                            modifier = Modifier.fillMaxSize(),
                        ) {
                            if (favoriteRail.isNotEmpty() && !favoritesOnly && query.isBlank()) {
                                item(span = { GridItemSpan(maxLineSpan) }) {
                                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                        Row(
                                            modifier = Modifier.fillMaxWidth(),
                                            horizontalArrangement = Arrangement.SpaceBetween,
                                            verticalAlignment = Alignment.CenterVertically,
                                        ) {
                                            Text(
                                                "Favorite Channels",
                                                color = GoldBright,
                                                fontSize = 14.sp,
                                                fontWeight = FontWeight.Bold,
                                            )
                                            Text(
                                                "${favoriteRail.size} saved",
                                                color = TextSecondary,
                                                fontSize = 11.sp,
                                            )
                                        }
                                        LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                            items(favoriteRail, key = { "fav_${it.channelId}" }) { ch ->
                                                FavoriteQuickTile(
                                                    channel = ch,
                                                    onClick = {
                                                        sessionStore.setChannels((channels + favoriteRail).distinctBy { it.channelId })
                                                        onPlayChannel(ch)
                                                    },
                                                )
                                            }
                                        }
                                    }
                                }
                            }

                            if (channels.isEmpty()) {
                                item(span = { GridItemSpan(maxLineSpan) }) {
                                    Column(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(top = 28.dp)
                                            .auroraPureGlass(shape = RoundedCornerShape(18.dp))
                                            .padding(22.dp),
                                        horizontalAlignment = Alignment.CenterHorizontally,
                                        verticalArrangement = Arrangement.spacedBy(8.dp),
                                    ) {
                                        Icon(Icons.Rounded.LiveTv, null, tint = GoldBright, modifier = Modifier.size(34.dp))
                                        Text(
                                            text = if (backendSyncing) "Syncing Live TV Channel Guide..." else "No channels match these filters",
                                            color = TextPrimary,
                                            fontSize = 16.sp,
                                            fontWeight = FontWeight.Bold,
                                        )
                                        Text(
                                            text = if (backendSyncing) {
                                                "The server is finishing its initial iptv-org dataset sync. Pull to refresh in a few seconds."
                                            } else {
                                                "Try clearing your country, category, or Geo-blocked filter."
                                            },
                                            color = TextSecondary,
                                            fontSize = 12.5.sp,
                                        )
                                        if (selectedCategory.isNotBlank() || selectedCountry.isNotBlank() || favoritesOnly || hideGeoBlocked || query.isNotBlank()) {
                                            OutlinedButton(
                                                onClick = {
                                                    query = ""
                                                    selectedCategory = ""
                                                    selectedCountry = ""
                                                    favoritesOnly = false
                                                    hideGeoBlocked = false
                                                    userPreferences.setLiveCountryCode("")
                                                    userPreferences.setLiveHideGeoBlocked(false)
                                                },
                                                border = BorderStroke(1.dp, GoldBorder),
                                            ) {
                                                Text("Reset All Filters", color = GoldBright, fontWeight = FontWeight.SemiBold)
                                            }
                                        }
                                    }
                                }
                            } else {
                                items(channels, key = { it.channelId }) { ch ->
                                    LiveChannelCard(
                                        channel = ch,
                                        onPlay = { onPlayChannel(ch) },
                                        onToggleFavorite = { toggleFavorite(ch) },
                                    )
                                }

                                if (hasMore) {
                                    item(span = { GridItemSpan(maxLineSpan) }) {
                                        Box(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(vertical = 8.dp),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            OutlinedButton(
                                                onClick = { loadMore() },
                                                enabled = !loadingMore,
                                                border = BorderStroke(1.dp, GoldBorder),
                                                shape = RoundedCornerShape(14.dp),
                                            ) {
                                                if (loadingMore) {
                                                    CircularProgressIndicator(color = GoldBright, modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
                                                    Spacer(Modifier.width(8.dp))
                                                }
                                                Text(
                                                    text = if (loadingMore) "Loading more channels..." else "Load More (${channels.size} / $total)",
                                                    color = GoldBright,
                                                    fontWeight = FontWeight.SemiBold,
                                                    fontSize = 12.5.sp,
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
        }
    }

    if (showCountrySheet) {
        val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        val filteredCountries = remember(countryQuery, countries) {
            val q = countryQuery.trim().lowercase()
            if (q.isEmpty()) {
                countries
            } else {
                countries.filter {
                    it.name.lowercase().contains(q) || it.code.lowercase().contains(q)
                }
            }
        }
        ModalBottomSheet(
            onDismissRequest = { showCountrySheet = false },
            sheetState = sheetState,
            containerColor = ObsidianSurface,
            contentColor = TextPrimary,
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text("Select Country / Region", color = GoldBright, fontWeight = FontWeight.ExtraBold, fontSize = 17.sp)
                OutlinedTextField(
                    value = countryQuery,
                    onValueChange = { countryQuery = it },
                    placeholder = { Text("Filter countries (e.g. India, US, UK)...") },
                    leadingIcon = { Icon(Icons.Rounded.Search, null, tint = GoldBright) },
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth(),
                )
                LazyColumn(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(380.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    item {
                        CountryOptionRow(
                            flag = "🌍",
                            name = "All Countries",
                            count = total.takeIf { selectedCountry.isBlank() } ?: countries.sumOf { it.count },
                            selected = selectedCountry.isBlank(),
                            onClick = {
                                selectedCountry = ""
                                userPreferences.setLiveCountryCode("")
                                showCountrySheet = false
                            },
                        )
                    }
                    items(filteredCountries, key = { it.code }) { c ->
                        CountryOptionRow(
                            flag = c.flag.ifBlank { "🌐" },
                            name = c.name,
                            count = c.count,
                            selected = selectedCountry.equals(c.code, ignoreCase = true),
                            onClick = {
                                selectedCountry = c.code
                                userPreferences.setLiveCountryCode(c.code)
                                showCountrySheet = false
                            },
                        )
                    }
                }
                Spacer(Modifier.height(12.dp))
            }
        }
    }
}

@Composable
private fun CategoryFilterPill(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    Box(
        modifier = Modifier
            .clip(CircleShape)
            .background(if (selected) GoldPrimary else ObsidianCard)
            .border(1.dp, if (selected) GoldBright else GoldBorder.copy(alpha = 0.45f), CircleShape)
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 6.dp),
    ) {
        Text(
            text = label,
            color = if (selected) GoldInk else TextPrimary,
            fontSize = 11.5.sp,
            fontWeight = if (selected) FontWeight.Bold else FontWeight.Medium,
            maxLines = 1,
        )
    }
}

@Composable
private fun FavoriteQuickTile(
    channel: LiveChannelDto,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .width(188.dp)
            .auroraPureGlass(shape = RoundedCornerShape(14.dp), accentRim = true)
            .clickable(onClick = onClick)
            .padding(9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(9.dp),
    ) {
        LiveChannelLogoBox(
            logoUrl = channel.logoUrl,
            channelName = channel.name,
            modifier = Modifier.size(44.dp),
        )
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = channel.name,
                color = TextPrimary,
                fontWeight = FontWeight.Bold,
                fontSize = 12.5.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            val meta = listOfNotNull(
                channel.countryFlag.takeIf { it.isNotBlank() },
                channel.primaryQuality.takeIf { it.isNotBlank() },
            ).joinToString(" ")
            Text(
                text = meta.ifBlank { "Live" },
                color = GoldBright,
                fontSize = 10.5.sp,
                maxLines = 1,
            )
        }
        Icon(Icons.Rounded.PlayArrow, null, tint = GoldBright, modifier = Modifier.size(18.dp))
    }
}

@Composable
private fun LiveChannelCard(
    channel: LiveChannelDto,
    onPlay: () -> Unit,
    onToggleFavorite: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .auroraPureGlass(shape = RoundedCornerShape(16.dp))
            .auroraTvFocusable(shape = RoundedCornerShape(16.dp))
            .clickable(onClick = onPlay)
            .padding(11.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.Top,
        ) {
            LiveChannelLogoBox(
                logoUrl = channel.logoUrl,
                channelName = channel.name,
                modifier = Modifier.size(54.dp),
            )
            Column(
                horizontalAlignment = Alignment.End,
                verticalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(28.dp)
                        .clip(CircleShape)
                        .background(if (channel.isFavorite) GoldPrimary else Color(0x550B0B12))
                        .border(1.dp, if (channel.isFavorite) GoldBright else Color.White.copy(alpha = 0.2f), CircleShape)
                        .clickable(onClick = onToggleFavorite),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = if (channel.isFavorite) Icons.Rounded.Favorite else Icons.Rounded.FavoriteBorder,
                        contentDescription = "Favorite",
                        tint = if (channel.isFavorite) GoldInk else TextPrimary,
                        modifier = Modifier.size(15.dp),
                    )
                }
                if (channel.primaryQuality.isNotBlank()) {
                    GoldQualityBadge(text = channel.primaryQuality)
                }
            }
        }

        Text(
            text = channel.name,
            color = TextPrimary,
            fontWeight = FontWeight.Bold,
            fontSize = 13.5.sp,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )

        channel.nowShowing?.takeIf { it.title.isNotBlank() }?.let { nowProg ->
            Text(
                text = "Now: ${nowProg.title}",
                color = GoldBright,
                fontSize = 10.5.sp,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val cat = channel.categories.firstOrNull()?.replaceFirstChar { it.uppercase() }.orEmpty()
            val sub = buildList {
                if (channel.countryFlag.isNotBlank()) add(channel.countryFlag)
                if (cat.isNotBlank()) add(cat)
            }.joinToString(" ")
            Text(
                text = sub.ifBlank { "Live" },
                color = TextSecondary,
                fontSize = 11.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )

            Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                val hasHealth = channel.streamCount > 0 && channel.streams.any { it.healthStatus != "unknown" }
                if (hasHealth) {
                    val alive = channel.aliveStreamCount > 0
                    Box(
                        modifier = Modifier
                            .size(7.dp)
                            .clip(CircleShape)
                            .background(if (alive) StatusEmerald else StatusDanger),
                    )
                }
                if (channel.isGeoBlocked) {
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(6.dp))
                            .background(StatusDanger.copy(alpha = 0.16f))
                            .padding(horizontal = 5.dp, vertical = 2.dp),
                    ) {
                        Text("GEO", color = StatusDanger, fontSize = 9.sp, fontWeight = FontWeight.Black)
                    }
                }
                if (channel.streams.size > 1) {
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(6.dp))
                            .background(StatusEmerald.copy(alpha = 0.15f))
                            .padding(horizontal = 5.dp, vertical = 2.dp),
                    ) {
                        Text("${channel.streams.size}x", color = StatusEmerald, fontSize = 9.5.sp, fontWeight = FontWeight.Bold)
                    }
                }
            }
        }
    }
}

@Composable
private fun CountryOptionRow(
    flag: String,
    name: String,
    count: Int,
    selected: Boolean,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(if (selected) GoldPrimary.copy(alpha = 0.20f) else ObsidianCard)
            .border(1.dp, if (selected) GoldBright else GoldBorder.copy(alpha = 0.35f), RoundedCornerShape(12.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 11.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = "$flag  $name",
            color = if (selected) GoldBright else TextPrimary,
            fontWeight = if (selected) FontWeight.Bold else FontWeight.Medium,
            fontSize = 14.sp,
        )
        Text(
            text = "$count",
            color = GoldBright,
            fontWeight = FontWeight.SemiBold,
            fontSize = 12.sp,
        )
    }
}
