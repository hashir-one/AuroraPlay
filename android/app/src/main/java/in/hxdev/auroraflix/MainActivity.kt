package `in`.hxdev.auroraflix

import android.Manifest
import android.content.Intent
import android.content.pm.ActivityInfo
import android.content.pm.PackageManager
import android.content.res.Configuration
import android.net.Uri
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.core.content.ContextCompat
import androidx.core.splashscreen.SplashScreen.Companion.installSplashScreen
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.ui.Alignment
import androidx.compose.ui.unit.dp
import androidx.compose.material3.Scaffold
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.navigation.NavType
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import androidx.navigation.navArgument
import `in`.hxdev.auroraflix.data.download.OfflineStatus
import `in`.hxdev.auroraflix.data.update.AppUpdateState
import `in`.hxdev.auroraflix.di.AppContainer
import `in`.hxdev.auroraflix.music.player.AuroraMusicService
import `in`.hxdev.auroraflix.music.ui.MusicMiniDock
import `in`.hxdev.auroraflix.music.ui.MusicScreen
import `in`.hxdev.auroraflix.music.ui.MusicStageOverlay
import `in`.hxdev.auroraflix.music.ui.TasteOnboardingSheet
import `in`.hxdev.auroraflix.ui.components.AppUpdateDialog
import `in`.hxdev.auroraflix.ui.components.AuroraBottomNavBar
import `in`.hxdev.auroraflix.ui.components.AuroraExitConfirmDialog
import `in`.hxdev.auroraflix.ui.components.AuroraSplashOverlay
import `in`.hxdev.auroraflix.ui.screens.DetailScreen
import `in`.hxdev.auroraflix.ui.screens.DownloadsScreen
import `in`.hxdev.auroraflix.ui.screens.HomeScreen
import `in`.hxdev.auroraflix.ui.screens.LivePlayerScreen
import `in`.hxdev.auroraflix.ui.screens.LiveTvScreen
import `in`.hxdev.auroraflix.ui.screens.LoginScreen
import `in`.hxdev.auroraflix.ui.screens.MyProfileScreen
import `in`.hxdev.auroraflix.ui.screens.ProfilePickerScreen
import `in`.hxdev.auroraflix.ui.screens.SearchScreen
import `in`.hxdev.auroraflix.ui.theme.AuroraPlayTheme
import `in`.hxdev.auroraflix.ui.theme.LocalExtraBottomInset
import `in`.hxdev.auroraflix.ui.theme.ObsidianBg
import androidx.navigation.NavHostController
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.withTimeoutOrNull

private object AuroraLaunchSession {
    var splashCompleted = false
}

private suspend fun syncProfilesAndRoute(
    container: AppContainer,
    navController: NavHostController,
    timeoutMs: Long,
    replaceHomeOnStartup: Boolean = false,
): Boolean {
    val resp = withTimeoutOrNull(timeoutMs) {
        container.apiClient.getProfiles().getOrNull()
    } ?: return false

    val list = resp.profiles
    val curId = container.userPreferences.current.activeProfileId
    val matched = list.firstOrNull { it.id == curId } ?: list.firstOrNull()
    if (matched != null) {
        container.userPreferences.setActiveProfile(matched.id, matched.name, matched.avatarId, matched.isKids)
    }
    if (list.size >= 2) {
        navController.navigate("profiles") {
            if (replaceHomeOnStartup) {
                popUpTo("home") { inclusive = true }
            }
            launchSingleTop = true
        }
        return true
    }
    return false
}

class MainActivity : ComponentActivity() {
    private var inPipState by mutableStateOf(false)
    private var openMusicStageFromNotification by mutableStateOf(false)

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        if (intent.action == AuroraMusicService.ACTION_OPEN_MUSIC_STAGE) {
            openMusicStageFromNotification = true
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        val splashScreen = installSplashScreen()
        splashScreen.setOnExitAnimationListener { provider ->
            provider.remove()
        }
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)

        if (intent?.action == AuroraMusicService.ACTION_OPEN_MUSIC_STAGE) {
            openMusicStageFromNotification = true
        }

        val container = (application as AuroraApplication).container
        val startDest = if (container.authStorage.load()?.isValid == true) "home" else "login"

        setContent {
            val userPrefs by container.userPreferences.state.collectAsState()
            val updateUi by container.appUpdateManager.uiState.collectAsState()
            val musicState by container.musicController.uiState.collectAsState()
            val musicPrefs by container.musicController.prefsState.collectAsState()
            val musicSpectrum by container.musicController.spectrumBars36.collectAsState()
            val musicOfflineTracks by container.musicOfflineManager.tracks.collectAsState()
            val musicOfflineIds = remember(musicOfflineTracks) { musicOfflineTracks.map { it.song.id }.toSet() }
            val musicDownloadingIds by container.musicOfflineManager.downloadingIds.collectAsState()

            LaunchedEffect(openMusicStageFromNotification) {
                if (openMusicStageFromNotification) {
                    openMusicStageFromNotification = false
                    container.musicController.setExpandedStage(true)
                }
            }

            AuroraPlayTheme(themeId = userPrefs.themeId) {
                val navController = rememberNavController()
                val backStack by navController.currentBackStackEntryAsState()
                val currentRoute = backStack?.destination?.route.orEmpty()
                LaunchedEffect(currentRoute) {
                    if (!currentRoute.startsWith("player/") && !currentRoute.startsWith("live_player/")) {
                        requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT
                    }
                }
                val currentBaseRoute = when {
                    currentRoute.startsWith("home") -> "home"
                    currentRoute == "music" -> "music"
                    currentRoute == "live" -> "live"
                    currentRoute.startsWith("search") -> "search"
                    currentRoute.startsWith("downloads") -> "downloads"
                    currentRoute.startsWith("profile") && !currentRoute.startsWith("profiles") -> "profile"
                    else -> ""
                }
                val showBottomBar = currentBaseRoute.isNotEmpty()
                val downloads by container.downloadManager.downloads.collectAsState()
                val activeDownloads = downloads.count {
                    it.status == OfflineStatus.DOWNLOADING || it.status == OfflineStatus.QUEUED
                }

                var hasCheckedProfilesOnLaunch by remember { mutableStateOf(AuroraLaunchSession.splashCompleted) }
                var showSplashOverlay by remember { mutableStateOf(!AuroraLaunchSession.splashCompleted) }
                var showAppExitDialog by remember { mutableStateOf(false) }
                var showSignOutDialog by remember { mutableStateOf(false) }
                var askedNotificationPerm by remember { mutableStateOf(false) }
                val isInitialLoggedIn = remember(startDest) { startDest == "home" }

                val notifPermLauncher = rememberLauncherForActivityResult(
                    ActivityResultContracts.RequestPermission(),
                ) { _ -> }

                LaunchedEffect(musicState.playing) {
                    if (musicState.playing && !askedNotificationPerm && Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                        askedNotificationPerm = true
                        val granted = ContextCompat.checkSelfPermission(
                            this@MainActivity,
                            Manifest.permission.POST_NOTIFICATIONS,
                        ) == PackageManager.PERMISSION_GRANTED
                        if (!granted) {
                            notifPermLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
                        }
                    }
                }

                val isFullVideoScreen = currentRoute.startsWith("player/") || currentRoute.startsWith("live_player/")
                val isAuthScreen = currentRoute == "login" || currentRoute == "profiles"
                val showMiniDock = userPrefs.musicEnabled &&
                    !isFullVideoScreen &&
                    !isAuthScreen &&
                    musicState.currentTrack != null &&
                    !musicState.miniDismissed &&
                    !musicState.expandedStage

                val canPromptAppExit = backStack != null &&
                    navController.previousBackStackEntry == null &&
                    !isFullVideoScreen &&
                    !musicState.expandedStage &&
                    !musicState.onboardingOpen &&
                    musicState.detailTarget == null &&
                    !showSplashOverlay &&
                    !showAppExitDialog &&
                    !showSignOutDialog &&
                    !updateUi.dialogVisible

                BackHandler(enabled = canPromptAppExit) {
                    showAppExitDialog = true
                }

                LaunchedEffect(showSplashOverlay, currentRoute) {
                    if (!showSplashOverlay && !currentRoute.startsWith("player/") && !currentRoute.startsWith("live_player/")) {
                        container.appUpdateManager.checkForUpdate(force = false)
                    }
                }

                LaunchedEffect(showSplashOverlay) {
                    if (showSplashOverlay) {
                        val minShowcaseJob = async { delay(2750L) }
                        if (isInitialLoggedIn && !hasCheckedProfilesOnLaunch) {
                            hasCheckedProfilesOnLaunch = true
                            if (syncProfilesAndRoute(container, navController, timeoutMs = 2600L, replaceHomeOnStartup = true)) {
                                delay(50L)
                            }
                        }
                        minShowcaseJob.await()
                        AuroraLaunchSession.splashCompleted = true
                        showSplashOverlay = false
                    }
                }

                LaunchedEffect(currentBaseRoute) {
                    if (currentBaseRoute == "home" && !hasCheckedProfilesOnLaunch && !showSplashOverlay) {
                        hasCheckedProfilesOnLaunch = true
                        syncProfilesAndRoute(container, navController, timeoutMs = 5000L)
                    }
                }

                LaunchedEffect(currentRoute, userPrefs.activeProfileId) {
                    val sess = container.authStorage.load()
                    val isAuthed = sess?.isValid == true && currentRoute != "login"
                    container.musicController.handleSessionState(
                        authenticated = isAuthed,
                        username = sess?.userKey.orEmpty(),
                        profileId = userPrefs.activeProfileId,
                    )
                }

                LaunchedEffect(Unit) {
                    container.unauthorizedEvents.collectLatest {
                        hasCheckedProfilesOnLaunch = false
                        container.userPreferences.clearActiveProfile()
                        container.musicController.handleSessionState(false, "", 0L)
                        navController.navigate("login") {
                            popUpTo(0) { inclusive = true }
                        }
                    }
                }

                CompositionLocalProvider(
                    LocalExtraBottomInset provides (if (showMiniDock) 76.dp else 0.dp),
                ) {
                Box(modifier = Modifier.fillMaxSize()) {
                    Scaffold(
                        containerColor = ObsidianBg,
                    ) { _ ->
                        Box(modifier = Modifier.fillMaxSize()) {
                            NavHost(
                            navController = navController,
                            startDestination = startDest,
                            popEnterTransition = {
                                fadeIn(tween(240)) + scaleIn(initialScale = 0.95f, animationSpec = tween(240))
                            },
                        ) {
                            composable("login") {
                                LoginScreen(
                                    apiClient = container.apiClient,
                                    onLoginSuccess = {
                                        navController.navigate("home") {
                                            popUpTo(0) { inclusive = true }
                                        }
                                    },
                                )
                            }

                            composable("profiles") {
                                ProfilePickerScreen(
                                    apiClient = container.apiClient,
                                    userPreferences = container.userPreferences,
                                    onProfileSelected = {
                                        navController.navigate("home") {
                                            popUpTo(0) { inclusive = true }
                                        }
                                    },
                                )
                            }

                            composable("home") {
                                HomeScreen(
                                    apiClient = container.apiClient,
                                    userPreferences = container.userPreferences,
                                    onOpenDetail = { titleId ->
                                        navController.navigate("detail/$titleId")
                                    },
                                    onPlayTitle = { item ->
                                        val msgId = if (item.resumeMsgId > 0) item.resumeMsgId else item.bestMsgId
                                        if (msgId > 0) {
                                            val resume = if (item.resumePositionMs > 5000L) item.resumePositionMs else 0L
                                            navController.navigate("player/${item.id}/$msgId/$resume")
                                        } else {
                                            navController.navigate("detail/${item.id}")
                                        }
                                    },
                                    onOpenSearch = { genre ->
                                        navController.navigate("search?genre=${Uri.encode(genre)}")
                                    },
                                    onOpenProfiles = {
                                        navController.navigate("profiles")
                                    },
                                )
                            }

                            composable("live") {
                                LiveTvScreen(
                                    apiClient = container.apiClient,
                                    userPreferences = container.userPreferences,
                                    sessionStore = container.liveSessionStore,
                                    onPlayChannel = { ch ->
                                        navController.navigate("live_player/${Uri.encode(ch.channelId)}")
                                    },
                                )
                            }

                            composable("music") {
                                MusicScreen(
                                    controller = container.musicController,
                                    extraBottomInset = LocalExtraBottomInset.current,
                                )
                            }

                            composable(
                                route = "live_player/{channelId}",
                                arguments = listOf(navArgument("channelId") { type = NavType.StringType }),
                                popExitTransition = {
                                    fadeOut(tween(200)) + scaleOut(targetScale = 0.90f, animationSpec = tween(200))
                                },
                            ) { entry ->
                                LaunchedEffect(Unit) {
                                    container.musicController.pauseForExternalMedia()
                                }
                                val rawCh = entry.arguments?.getString("channelId").orEmpty()
                                val chId = Uri.decode(rawCh)
                                LivePlayerScreen(
                                    initialChannelId = chId,
                                    isInPictureInPicture = inPipState,
                                    apiClient = container.apiClient,
                                    sessionStore = container.liveSessionStore,
                                    liveDataSourceFactoryBuilder = container::createDynamicLiveDataSourceFactory,
                                    onBack = { navController.popBackStack() },
                                )
                            }

                            composable(
                                route = "search?genre={genre}",
                                arguments = listOf(navArgument("genre") {
                                    type = NavType.StringType
                                    defaultValue = ""
                                }),
                            ) { entry ->
                                val genre = entry.arguments?.getString("genre").orEmpty()
                                SearchScreen(
                                    initialGenre = genre,
                                    apiClient = container.apiClient,
                                    showBackButton = true,
                                    onBack = { navController.popBackStack() },
                                    onOpenDetail = { titleId -> navController.navigate("detail/$titleId") },
                                )
                            }

                            composable("downloads") {
                                DownloadsScreen(
                                    downloadManager = container.downloadManager,
                                    userPreferences = container.userPreferences,
                                    onPlayOffline = { titleId, msgId ->
                                        navController.navigate("player/$titleId/$msgId/0")
                                    },
                                    onOpenDetail = { titleId ->
                                        navController.navigate("detail/$titleId")
                                    },
                                )
                            }

                            composable("profile") {
                                MyProfileScreen(
                                    apiClient = container.apiClient,
                                    authStorage = container.authStorage,
                                    userPreferences = container.userPreferences,
                                    downloadManager = container.downloadManager,
                                    appUpdateManager = container.appUpdateManager,
                                    onSwitchProfile = {
                                        navController.navigate("profiles")
                                    },
                                    onOpenDownloads = {
                                        navController.navigate("downloads") {
                                            popUpTo("home") { saveState = true }
                                            launchSingleTop = true
                                        }
                                    },
                                    onOpenDetail = { titleId ->
                                        navController.navigate("detail/$titleId")
                                    },
                                    onPlayTitle = { item ->
                                        val msgId = if (item.resumeMsgId > 0) item.resumeMsgId else item.bestMsgId
                                        if (msgId > 0) {
                                            val resume = if (item.resumePositionMs > 5000L) item.resumePositionMs else 0L
                                            navController.navigate("player/${item.id}/$msgId/$resume")
                                        } else {
                                            navController.navigate("detail/${item.id}")
                                        }
                                    },
                                    onLogout = {
                                        showSignOutDialog = true
                                    },
                                )
                            }

                            composable(
                                route = "detail/{titleId}",
                                arguments = listOf(navArgument("titleId") { type = NavType.LongType }),
                            ) { entry ->
                                val titleId = entry.arguments?.getLong("titleId") ?: 0L
                                DetailScreen(
                                    titleId = titleId,
                                    apiClient = container.apiClient,
                                    downloadManager = container.downloadManager,
                                    onBack = { navController.popBackStack() },
                                    onPlayFile = { tid, msgId, resumeMs ->
                                        navController.navigate("player/$tid/$msgId/$resumeMs")
                                    },
                                    onOpenDetail = { nextId ->
                                        navController.navigate("detail/$nextId")
                                    },
                                )
                            }

                            composable(
                                route = "player/{titleId}/{msgId}/{resumeMs}",
                                arguments = listOf(
                                    navArgument("titleId") { type = NavType.LongType },
                                    navArgument("msgId") { type = NavType.IntType },
                                    navArgument("resumeMs") { type = NavType.LongType },
                                ),
                                popExitTransition = {
                                    fadeOut(tween(200)) + scaleOut(targetScale = 0.90f, animationSpec = tween(200))
                                },
                            ) { entry ->
                                LaunchedEffect(Unit) {
                                    container.musicController.pauseForExternalMedia()
                                }
                                val tid = entry.arguments?.getLong("titleId") ?: 0L
                                val msgId = entry.arguments?.getInt("msgId") ?: 0
                                val resumeMs = entry.arguments?.getLong("resumeMs") ?: 0L
                                `in`.hxdev.auroraflix.ui.screens.PlayerScreen(
                                    titleId = tid,
                                    initialMsgId = msgId,
                                    initialResumeMs = resumeMs,
                                    isInPictureInPicture = inPipState,
                                    apiClient = container.apiClient,
                                    userPreferences = container.userPreferences,
                                    downloadManager = container.downloadManager,
                                    dataSourceFactory = container.mediaDataSourceFactory,
                                    onBack = { navController.popBackStack() },
                                )
                            }
                        }
                        }
                    }

                    AnimatedVisibility(
                        visible = showMiniDock,
                        enter = fadeIn(tween(180)) + slideInVertically(tween(220)) { it / 2 },
                        exit = fadeOut(tween(160)) + slideOutVertically(tween(180)) { it / 2 },
                        modifier = Modifier
                            .align(Alignment.BottomCenter)
                            .navigationBarsPadding()
                            .padding(bottom = if (showBottomBar) 82.dp else 10.dp),
                    ) {
                        musicState.currentTrack?.let { activeSong ->
                            MusicMiniDock(
                                song = activeSong,
                                playing = musicState.playing,
                                buffering = musicState.buffering,
                                progressRatio = musicState.progressRatio,
                                deepBassActive = musicPrefs.deepBassActive,
                                isLiked = musicState.likedIds.contains(activeSong.id),
                                onToggleLike = { container.musicController.toggleLike(activeSong) },
                                onExpandStage = { container.musicController.setExpandedStage(true) },
                                onTogglePlayPause = { container.musicController.togglePlayPause() },
                                onNext = { container.musicController.nextTrack(autoAdvance = false) },
                                onPrev = { container.musicController.previousTrack() },
                                onDismiss = { container.musicController.dismissMiniDock() },
                            )
                        }
                    }

                    if (showBottomBar) {
                        AuroraBottomNavBar(
                            currentBaseRoute = currentBaseRoute,
                            activeDownloadCount = activeDownloads,
                            showLiveTv = userPrefs.liveTvEnabled,
                            showMusic = userPrefs.musicEnabled,
                            onSelectTab = { tab ->
                                val dest = if (tab == "search") "search?genre=" else tab
                                navController.navigate(dest) {
                                    popUpTo("home") { saveState = true }
                                    launchSingleTop = true
                                    restoreState = true
                                }
                            },
                            modifier = Modifier.align(Alignment.BottomCenter),
                        )
                    }

                    MusicStageOverlay(
                        uiState = musicState,
                        prefs = musicPrefs,
                        spectrumBars36 = musicSpectrum,
                        offlineSongIds = musicOfflineIds,
                        downloadingSongIds = musicDownloadingIds,
                        controller = container.musicController,
                        onOpenAlbum = { albumId ->
                            container.musicController.setExpandedStage(false)
                            container.musicController.openAlbum(albumId)
                            if (currentBaseRoute != "music") {
                                navController.navigate("music") {
                                    popUpTo("home") { saveState = true }
                                    launchSingleTop = true
                                    restoreState = true
                                }
                            }
                        },
                        onOpenArtist = { artistId ->
                            container.musicController.setExpandedStage(false)
                            container.musicController.openArtist(artistId)
                            if (currentBaseRoute != "music") {
                                navController.navigate("music") {
                                    popUpTo("home") { saveState = true }
                                    launchSingleTop = true
                                    restoreState = true
                                }
                            }
                        },
                    )

                    TasteOnboardingSheet(
                        uiState = musicState,
                        onRefreshCatalog = { langs, q, seeds ->
                            container.musicController.loadOnboardingCatalog(langs, q, seeds)
                        },
                        onSubmit = { langs, artists, skipped ->
                            container.musicController.submitOnboarding(langs, artists, skipped)
                        },
                        onDismiss = { container.musicController.dismissOnboardingDialog() },
                    )

                    BackHandler(enabled = showSplashOverlay) { }
                    AuroraSplashOverlay(visible = showSplashOverlay)

                    BackHandler(enabled = showSignOutDialog) {
                        showSignOutDialog = false
                    }
                    AuroraExitConfirmDialog(
                        visible = showSignOutDialog,
                        eyebrow = "Session",
                        title = "Sign Out of AuroraPlay?",
                        subtitle = "You will return to the sign-in screen. Downloaded offline files stay safely stored on this device.",
                        stayText = "Stay Signed In",
                        confirmText = "Sign Out",
                        onDismiss = { showSignOutDialog = false },
                        onConfirm = {
                            showSignOutDialog = false
                            hasCheckedProfilesOnLaunch = false
                            container.authStorage.clearSession()
                            container.userPreferences.clearActiveProfile()
                            container.musicController.handleSessionState(false, "", 0L)
                            navController.navigate("login") {
                                popUpTo(0) { inclusive = true }
                            }
                        },
                    )

                    BackHandler(enabled = showAppExitDialog) {
                        showAppExitDialog = false
                    }
                    AuroraExitConfirmDialog(
                        visible = showAppExitDialog,
                        eyebrow = "AuroraPlay",
                        title = "Exit AuroraPlay?",
                        subtitle = if (activeDownloads > 0) {
                            "$activeDownloads active offline download(s) will pause if you close the app now."
                        } else {
                            "Are you sure you want to close the app?"
                        },
                        stayText = "Stay in App",
                        confirmText = "Exit App",
                        onDismiss = { showAppExitDialog = false },
                        onConfirm = {
                            showAppExitDialog = false
                            exitApplication(container)
                        },
                    )

                    if (!showSplashOverlay && !currentRoute.startsWith("player/") && !currentRoute.startsWith("live_player/")) {
                        BackHandler(enabled = updateUi.dialogVisible) {
                            container.appUpdateManager.dismissDialog(snooze = updateUi.status is AppUpdateState.Available)
                        }
                        AppUpdateDialog(
                            uiState = updateUi,
                            onStartUpdate = { info -> container.appUpdateManager.startUpdateFlow(info) },
                            onDismiss = { snooze -> container.appUpdateManager.dismissDialog(snooze = snooze) },
                        )
                    }
                }
                }
            }
        }
    }

    private fun exitApplication(container: AppContainer) {
        container.downloadManager.pauseAllActive()
        container.musicController.prepareForAppExit()
        AuroraMusicService.stopIfRunning(this)
        AuroraLaunchSession.splashCompleted = false
        finishAndRemoveTask()
    }

    override fun onPictureInPictureModeChanged(isInPictureInPictureMode: Boolean, newConfig: Configuration) {
        super.onPictureInPictureModeChanged(isInPictureInPictureMode, newConfig)
        inPipState = isInPictureInPictureMode
    }
}
