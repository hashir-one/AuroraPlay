import QtQuick
import QtQuick.Controls
import QtQuick.Dialogs
import QtQuick.Layouts
import AuroraPlayDesktop 1.0
import "theme"
import "components"
import "pages"

ApplicationWindow {
    id: win
    visible: true
    width: 1360
    height: 860
    minimumWidth: pipMode ? 440 : 1000
    minimumHeight: pipMode ? 250 : 660
    flags: Qt.Window | Qt.FramelessWindowHint
    title: App.brandName + " Desktop"
    color: Theme.bg

    property string currentPage: "home"
    property string lastPage: "home"
    property string prevPageBeforeDetail: "home"
    property string pendingSettingsCategory: ""
    property bool fullscreenTheater: false
    property bool pipMode: false
    property var savedPrePipRect: ({})
    property bool wasMaximizedBeforeFullscreen: false
    property bool sidebarUserCollapsed: false
    property bool zenMode: false
    property bool activityOpen: false
    property bool profileMenuOpen: false
    property bool homeReadyToMount: false

    function closeTopPopovers() {
        activityOpen = false;
        profileMenuOpen = false;
    }

    function openSearchPalette() {
        closeTopPopovers();
        if (joinPartyModal.visible) joinPartyModal.closeModal();
        if (shortcutModal.visible) shortcutModal.closeModal();
        searchModal.openModal();
    }

    function openJoinPartyOverlay() {
        closeTopPopovers();
        if (searchModal.visible) searchModal.closeModal();
        if (shortcutModal.visible) shortcutModal.closeModal();
        joinPartyModal.openModal();
    }

    function runPaletteCommand(cmdId) {
        if (cmdId === "party") openJoinPartyOverlay();
        else if (cmdId === "nav_home") applyPageNav("home");
        else if (cmdId === "nav_movies") applyPageNav("movies");
        else if (cmdId === "nav_series") applyPageNav("series");
        else if (cmdId === "nav_livetv") applyPageNav("livetv");
        else if (cmdId === "nav_music") applyPageNav("music");
        else if (cmdId === "nav_mp3studio") applyPageNav("mp3studio");
        else if (cmdId === "nav_drive") applyPageNav("drive");
        else if (cmdId === "nav_mylist") applyPageNav("mylist");
        else if (cmdId === "nav_downloads") applyPageNav("downloads");
        else if (cmdId === "nav_settings") applyPageNav("settings");
        else if (cmdId === "toggle_theme") App.toggleTheme();
        else if (cmdId === "toggle_zen") zenMode = !zenMode;
        else if (cmdId === "toggle_bass" && App.music) App.music.toggleDeepBass();
        else if (cmdId === "sync_catalog") App.syncCatalogFromServer();
        else if (cmdId === "shortcuts") shortcutModal.openModal();
    }

    function setPipMode(enable) {
        if (enable === win.pipMode) return;
        if (enable) {
            if (win.fullscreenTheater) {
                win.fullscreenTheater = false;
            }
            if (win.visibility === Window.Windowed) {
                win.savedPrePipRect = { x: win.x, y: win.y, w: win.width, h: win.height };
            }
            if (win.visibility === Window.Maximized) {
                win.showNormal();
            }
            win.pipMode = true;
            WindowHelper.setAlwaysOnTop(true);
            win.width = 500;
            win.height = 290;
            if (Screen.desktopAvailableWidth > 540 && Screen.desktopAvailableHeight > 330) {
                win.x = Math.max(24, Screen.desktopAvailableWidth - 524);
                win.y = Math.max(24, Screen.desktopAvailableHeight - 318);
            }
        } else {
            win.pipMode = false;
            WindowHelper.setAlwaysOnTop(false);
            if (win.savedPrePipRect && win.savedPrePipRect.w > 0) {
                win.x = win.savedPrePipRect.x;
                win.y = win.savedPrePipRect.y;
                win.width = Math.max(1000, win.savedPrePipRect.w);
                win.height = Math.max(660, win.savedPrePipRect.h);
            }
        }
    }

    function openDownloadFolderDialog() {
        dlFolderDialog.open();
    }

    function openMp3FolderDialog() {
        mp3FolderDialog.open();
    }

    property int pendingStageTab: -1
    property int pendingDownloadsTab: -1
    property string pendingStudioTab: ""

    FolderDialog {
        id: dlFolderDialog
        title: "Choose Downloads Folder"
        onAccepted: {
            var p = App.urlToLocalPath(selectedFolder);
            if (p !== "") App.setDownloadDir(p);
        }
    }

    FileDialog {
        id: studioImportFileDialog
        title: "Import Playlist (CSV, M3U, or TXT)"
        nameFilters: ["Playlist files (*.csv *.m3u *.m3u8 *.txt)", "All files (*)"]
        onAccepted: {
            var p = App.urlToLocalPath(selectedFile);
            if (p !== "" && App.music && App.music.studio) {
                App.music.studio.importLocalFile(p);
            }
        }
    }

    FolderDialog {
        id: mp3FolderDialog
        title: "Choose MP3 / USB Export Folder"
        onAccepted: {
            var p = App.urlToLocalPath(selectedFolder);
            if (p !== "" && App.music && App.music.mp3Exporter) {
                if (batchMp3Dialog.visible) {
                    batchMp3Dialog.applyPickedFolder(p);
                } else {
                    App.music.mp3Exporter.setExportDir(p);
                }
            }
        }
    }

    // Active catalog filter state preserved cleanly before CatalogPage initializes
    property string catalogTypeState: ""
    property string catalogGenreState: ""
    property string catalogQueryState: ""
    property bool hasPendingCatalogFilter: false

    function stopTheaterIfLoaded() {
        if (theaterLoader.item) {
            theaterLoader.item.stopPlaybackOnly();
        }
    }

    onCurrentPageChanged: {
        if (lastPage === "theater" && currentPage !== "theater") {
            if (win.pipMode) {
                win.setPipMode(false);
            }
            if (win.fullscreenTheater) {
                win.fullscreenTheater = false;
                if (win.wasMaximizedBeforeFullscreen) win.showMaximized();
                else win.showNormal();
            }
            stopTheaterIfLoaded();
            if (App.sync && App.sync.partyActive) {
                App.sync.leaveWatchParty();
            }
            theaterCleanupTimer.restart();
        }
        lastPage = currentPage;
    }

    Timer {
        id: theaterCleanupTimer
        interval: 220
        onTriggered: {
            if (win.currentPage !== "theater") {
                theaterLoader.activated = false;
            }
        }
    }

    onClosing: function() {
        stopTheaterIfLoaded();
        if (App.sync && App.sync.partyActive) {
            App.sync.leaveWatchParty();
        }
    }

    function openDetail(titleObj) {
        if (!titleObj || !titleObj.id) return;
        if (currentPage !== "detail" && currentPage !== "theater") {
            prevPageBeforeDetail = currentPage;
        } else if (prevPageBeforeDetail === "theater") {
            prevPageBeforeDetail = "home";
        }
        detailLoader.activated = true;
        App.openTitleDetail(titleObj.id);
        currentPage = "detail";
    }

    function openCatalogWithFilters(mt, genre, q) {
        catalogTypeState = mt || "";
        catalogGenreState = genre || "";
        catalogQueryState = q || "";
        catalogLoader.activated = true;
        if (catalogLoader.item) {
            catalogLoader.item.applyFilters(catalogTypeState, catalogGenreState, catalogQueryState);
        } else {
            hasPendingCatalogFilter = true;
        }
        currentPage = "catalog";
    }

    function applyPageNav(key) {
        if (key === "profiles") {
            App.switchProfileRequest();
            return;
        }
        if (key === "movies") {
            openCatalogWithFilters("movie", "", "");
            return;
        }
        if (key === "series") {
            openCatalogWithFilters("series", "", "");
            return;
        }
        if (key === "mylist") {
            openCatalogWithFilters("mylist", "", "");
            return;
        }
        if (key === "livetv") liveLoader.activated = true;
        else if (key === "music") musicLoader.activated = true;
        else if (key === "mp3studio") mp3StudioLoader.activated = true;
        else if (key === "drive") driveLoader.activated = true;
        else if (key === "downloads") downloadsLoader.activated = true;
        else if (key === "settings") settingsLoader.activated = true;
        currentPage = key;
    }

    Connections {
        target: App
        function onTheaterRequested(pb) {
            theaterCleanupTimer.stop();
            theaterLoader.activated = true;
            win.currentPage = "theater";
        }
        function onDetailNavigationRequested(titleId) {
            if (titleId > 0) {
                win.openDetail({ id: titleId });
            }
        }
        function onSessionChanged() {
            if (!App.authenticated || !App.profileSelected) {
                if (joinPartyModal.visible) joinPartyModal.closeModal();
                if (searchModal.visible) searchModal.closeModal();
                if (win.fullscreenTheater) {
                    win.fullscreenTheater = false;
                    if (win.wasMaximizedBeforeFullscreen) win.showMaximized();
                    else win.showNormal();
                }
                win.stopTheaterIfLoaded();
                if (win.currentPage === "theater") {
                    win.currentPage = "home";
                }
            }
        }
        function onToastChanged() {
            toastBar.showMessage(App.toastMessage);
        }
        function onSettingsChanged() {
            WindowHelper.applyThemeChrome(App.isDark);
        }
    }

    Component.onCompleted: {
        WindowHelper.attach(win);
        WindowHelper.applyThemeChrome(App.isDark);
    }

    Shortcut {
        sequences: ["Ctrl+K", "Ctrl+F"]
        enabled: App.profileSelected && !win.fullscreenTheater && !shortcutModal.visible
        onActivated: {
            if (searchModal.visible) searchModal.closeModal();
            else win.openSearchPalette();
        }
    }

    Shortcut {
        sequence: "Shift+F"
        enabled: App.authenticated && App.profileSelected && !win.fullscreenTheater && !win.pipMode && !searchModal.visible && !joinPartyModal.visible && !shortcutModal.visible && !win.isTypingInput()
        onActivated: win.zenMode = !win.zenMode
    }

    Shortcut {
        sequence: "?"
        enabled: App.authenticated && App.profileSelected && !searchModal.visible && !joinPartyModal.visible && !win.isTypingInput()
        onActivated: {
            win.closeTopPopovers();
            if (shortcutModal.visible) shortcutModal.closeModal();
            else shortcutModal.openModal();
        }
    }

    Shortcut {
        sequence: "Escape"
        enabled: App.authenticated && App.profileSelected && App.music.expandedStage && !searchModal.visible && !joinPartyModal.visible
        onActivated: {
            if (musicStageLoader.item && musicStageLoader.item.activeTab >= 0) {
                musicStageLoader.item.activeTab = -1;
            } else {
                App.music.expandedStage = false;
            }
        }
    }

    function isTypingInput() {
        var f = win.activeFocusItem;
        return !!(f && typeof f.insert === "function");
    }

    Shortcut {
        sequence: "B"
        enabled: App.authenticated && App.profileSelected && !win.fullscreenTheater && (!theaterLoader.active || App.music.expandedStage) && !searchModal.visible && !joinPartyModal.visible && App.music.hasTrack && !win.isTypingInput()
        onActivated: App.music.toggleDeepBass()
    }

    Shortcut {
        sequence: "M"
        enabled: App.authenticated && App.profileSelected && !win.fullscreenTheater && (!theaterLoader.active || App.music.expandedStage) && !searchModal.visible && !joinPartyModal.visible && App.music.hasTrack && (win.currentPage === "music" || App.music.expandedStage) && !win.isTypingInput()
        onActivated: App.music.toggleMute()
    }

    Shortcut {
        sequence: "Space"
        enabled: App.authenticated && App.profileSelected && !win.fullscreenTheater && (!theaterLoader.active || App.music.expandedStage) && !searchModal.visible && !joinPartyModal.visible && App.music.hasTrack && (win.currentPage === "music" || App.music.expandedStage) && !win.isTypingInput()
        onActivated: App.music.togglePlayPause()
    }

    // Cached Smoked / Ivory Studio Liquid Glass Backdrop (home.html .ambient-stage)
    Rectangle {
        anchors.fill: parent
        color: Theme.bg
        Behavior on color { ColorAnimation { duration: 260 } }

        // Blurred soft aura orbs cached cleanly in a compact GPU layer (1/9th fullscreen fill cost)
        Item {
            anchors.fill: parent
            visible: win.currentPage !== "theater" && (!startupSplash.visible || startupSplash.dismissing)
            layer.enabled: true
            layer.textureSize: Qt.size(640, 360)

            // Warm Gold Nebula (top-right)
            Rectangle {
                width: 820
                height: 680
                radius: 410
                x: parent.width - 520
                y: -240
                gradient: Gradient {
                    GradientStop { position: 0.0; color: Theme.auraGold }
                    GradientStop { position: 0.65; color: Theme.auraChampagne }
                    GradientStop { position: 1.0; color: "transparent" }
                }
            }

            // Cool Cyan / Emerald Refraction Aura (bottom-left)
            Rectangle {
                width: 720
                height: 720
                radius: 360
                x: -170
                y: parent.height - 450
                gradient: Gradient {
                    GradientStop { position: 0.0; color: Theme.auraCyan }
                    GradientStop { position: 0.60; color: Theme.auraEmerald }
                    GradientStop { position: 1.0; color: "transparent" }
                }
            }

            // Secondary Champagne Glow Center-Left
            Rectangle {
                width: 560
                height: 520
                radius: 280
                x: parent.width * 0.27
                y: -130
                gradient: Gradient {
                    GradientStop { position: 0.0; color: Theme.auraChampagne }
                    GradientStop { position: 1.0; color: "transparent" }
                }
            }
        }

        // Single lightweight cached Canvas mesh (hidden by default; optional toggle in Settings -> Appearance)
        Canvas {
            id: meshCanvas
            anchors.fill: parent
            visible: Theme.showAmbientMesh && win.currentPage !== "theater" && (!startupSplash.visible || startupSplash.dismissing)
            property color lineCol: Theme.meshLine
            onLineColChanged: meshPaintTimer.restart()
            onWidthChanged: meshPaintTimer.restart()
            onHeightChanged: meshPaintTimer.restart()
            onVisibleChanged: if (visible) meshPaintTimer.restart()
            Component.onCompleted: meshPaintTimer.restart()
            Timer {
                id: meshPaintTimer
                interval: 80
                onTriggered: if (meshCanvas.visible) meshCanvas.requestPaint()
            }
            onPaint: {
                var ctx = getContext("2d");
                ctx.clearRect(0, 0, width, height);
                ctx.strokeStyle = lineCol;
                ctx.lineWidth = 1;
                ctx.beginPath();
                for (var x = 0; x < width; x += 56) {
                    ctx.moveTo(x + 0.5, 0);
                    ctx.lineTo(x + 0.5, height);
                }
                for (var y = 0; y < height; y += 56) {
                    ctx.moveTo(0, y + 0.5);
                    ctx.lineTo(width, y + 0.5);
                }
                ctx.stroke();
            }
        }
    }

    ColumnLayout {
        anchors.fill: parent
        spacing: 0

        TitleBar {
            visible: !win.fullscreenTheater && !win.pipMode
            Layout.fillWidth: true
            isTheaterMode: win.currentPage === "theater"
            theaterTitle: App.currentPlayback.title || ""
            isMaximized: (win.visibility === Window.Maximized)
            activityOpen: win.activityOpen
            profileMenuOpen: win.profileMenuOpen
            onOpenSearch: win.openSearchPalette()
            onOpenJoinParty: win.openJoinPartyOverlay()
            onToggleActivity: {
                win.profileMenuOpen = false;
                win.activityOpen = !win.activityOpen;
            }
            onToggleProfileMenu: {
                win.activityOpen = false;
                win.profileMenuOpen = !win.profileMenuOpen;
            }
            onGoBack: if (theaterLoader.item) theaterLoader.item.stopAndLeave()
            onMinimizeRequested: win.showMinimized()
            onMaximizeRequested: WindowHelper.toggleMaximizeRestore()
            onCloseRequested: win.close()
        }

        Item {
            Layout.fillWidth: true
            Layout.fillHeight: true

            Loader {
                anchors.fill: parent
                active: !App.authenticated
                opacity: !App.authenticated ? 1.0 : 0.0
                visible: active && opacity > 0.01
                Behavior on opacity { NumberAnimation { duration: 220; easing.type: Easing.OutCubic } }
                sourceComponent: LoginPage {}
            }

            Loader {
                anchors.fill: parent
                active: App.authenticated && !App.profileSelected
                opacity: (App.authenticated && !App.profileSelected) ? 1.0 : 0.0
                visible: active && opacity > 0.01
                Behavior on opacity { NumberAnimation { duration: 220; easing.type: Easing.OutCubic } }
                sourceComponent: ProfilePickerPage {}
            }

            RowLayout {
                anchors.fill: parent
                opacity: (App.authenticated && App.profileSelected) ? 1.0 : 0.0
                visible: opacity > 0.01 && (!musicStageLoader.active || !App.music.expandedStage)
                Behavior on opacity { NumberAnimation { duration: 220; easing.type: Easing.OutCubic } }
                spacing: 0

                SidebarRail {
                    visible: !win.fullscreenTheater && !win.pipMode && !win.zenMode && win.currentPage !== "theater"
                    Layout.fillHeight: true
                    currentPage: win.currentPage === "catalog"
                                 ? (win.catalogTypeState === "movie" ? "movies"
                                    : (win.catalogTypeState === "series" ? "series"
                                       : (win.catalogTypeState === "mylist" ? "mylist" : "home")))
                                 : win.currentPage
                    userCollapsed: win.sidebarUserCollapsed
                    collapsed: win.sidebarUserCollapsed || win.width < 1140
                    onNavigate: function(key) { win.applyPageNav(key); }
                    onToggleCollapsedRequested: win.sidebarUserCollapsed = !win.sidebarUserCollapsed
                }

                ColumnLayout {
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    spacing: 0

                    Item {
                        Layout.fillWidth: true
                        Layout.fillHeight: true

                        Loader {
                            id: homeLoader
                            anchors.fill: parent
                            active: App.authenticated && App.profileSelected && win.homeReadyToMount
                            opacity: win.currentPage === "home" ? 1.0 : 0.0
                            visible: active && opacity > 0.01
                            Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                            sourceComponent: HomePage {
                                onOpenTitle: function(t) { win.openDetail(t); }
                                onOpenGenre: function(g) { win.openCatalogWithFilters("", g, ""); }
                                onBrowseSection: function(mt) { win.openCatalogWithFilters(mt, "", ""); }
                                onOpenMusic: win.applyPageNav("music")
                            }
                        }

                    Loader {
                        id: catalogLoader
                        property bool activated: false
                        anchors.fill: parent
                        active: (App.authenticated && App.profileSelected) && (activated || win.currentPage === "catalog")
                        opacity: win.currentPage === "catalog" ? 1.0 : 0.0
                        visible: active && opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                        sourceComponent: CatalogPage {
                            onOpenTitle: function(t) { win.openDetail(t); }
                        }
                        onLoaded: {
                            if (item) {
                                item.activeTypeChanged.connect(function() { win.catalogTypeState = item.activeType; });
                                if (win.hasPendingCatalogFilter) {
                                    win.hasPendingCatalogFilter = false;
                                    item.applyFilters(win.catalogTypeState, win.catalogGenreState, win.catalogQueryState);
                                }
                            }
                        }
                    }

                    Loader {
                        id: detailLoader
                        property bool activated: false
                        anchors.fill: parent
                        active: (App.authenticated && App.profileSelected) && (win.currentPage === "detail" || opacity > 0.01)
                        opacity: win.currentPage === "detail" ? 1.0 : 0.0
                        visible: active && opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                        sourceComponent: TitleDetailPage {
                            onGoBack: win.currentPage = win.prevPageBeforeDetail
                            onOpenTitle: function(t) { win.openDetail(t); }
                        }
                    }

                    Loader {
                        id: theaterLoader
                        property bool activated: false
                        anchors.fill: parent
                        focus: win.currentPage === "theater"
                        active: App.authenticated && (activated || win.currentPage === "theater")
                        opacity: win.currentPage === "theater" ? 1.0 : 0.0
                        visible: active && opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                        sourceComponent: TheaterPlayerPage {
                            fullscreenActive: win.fullscreenTheater
                            pipActive: win.pipMode
                            theaterActive: win.currentPage === "theater" && !searchModal.visible && !joinPartyModal.visible && !shortcutModal.visible && !win.activityOpen && !win.profileMenuOpen && !App.music.expandedStage
                            onOpenShortcutsRequested: shortcutModal.openModal()
                            onOpenJoinPartyRequested: win.openJoinPartyOverlay()
                            onExitTheater: {
                                if (win.pipMode) {
                                    win.setPipMode(false);
                                }
                                if (win.fullscreenTheater) {
                                    win.fullscreenTheater = false;
                                    if (win.wasMaximizedBeforeFullscreen) win.showMaximized();
                                    else win.showNormal();
                                }
                                win.currentPage = win.prevPageBeforeDetail === "theater" ? "home" : win.prevPageBeforeDetail;
                            }
                            onToggleFullscreen: {
                                if (win.pipMode) win.setPipMode(false);
                                if (!win.fullscreenTheater) {
                                    win.wasMaximizedBeforeFullscreen = (win.visibility === Window.Maximized);
                                    win.fullscreenTheater = true;
                                    win.showFullScreen();
                                } else {
                                    win.fullscreenTheater = false;
                                    if (win.wasMaximizedBeforeFullscreen) win.showMaximized();
                                    else win.showNormal();
                                }
                            }
                            onTogglePip: win.setPipMode(!win.pipMode)
                        }
                    }

                    Loader {
                        id: liveLoader
                        property bool activated: false
                        anchors.fill: parent
                        active: (App.authenticated && App.profileSelected) && (win.currentPage === "livetv" || opacity > 0.01)
                        opacity: win.currentPage === "livetv" ? 1.0 : 0.0
                        visible: active && opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                        sourceComponent: LiveTvPage {}
                    }

                    Loader {
                        id: downloadsLoader
                        property bool activated: false
                        anchors.fill: parent
                        active: (App.authenticated && App.profileSelected) && (win.currentPage === "downloads" || opacity > 0.01)
                        opacity: win.currentPage === "downloads" ? 1.0 : 0.0
                        visible: active && opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                        onLoaded: {
                            if (item && win.pendingDownloadsTab >= 0) {
                                item.activeTab = win.pendingDownloadsTab;
                                win.pendingDownloadsTab = -1;
                            }
                        }
                        sourceComponent: DownloadsPage {
                            onOpenDownloadFolderRequested: win.openDownloadFolderDialog()
                            onOpenMp3FolderRequested: win.openMp3FolderDialog()
                            onOpenMp3StudioRequested: {
                                win.pendingStudioTab = "text";
                                win.applyPageNav("mp3studio");
                                if (mp3StudioLoader.item) {
                                    mp3StudioLoader.item.openSourceTab("text");
                                    win.pendingStudioTab = "";
                                }
                            }
                        }
                    }

                    Loader {
                        id: mp3StudioLoader
                        property bool activated: false
                        anchors.fill: parent
                        active: (App.authenticated && App.profileSelected) && (activated || win.currentPage === "mp3studio")
                        opacity: win.currentPage === "mp3studio" ? 1.0 : 0.0
                        visible: active && opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                        onLoaded: {
                            if (item && win.pendingStudioTab !== "") {
                                item.openSourceTab(win.pendingStudioTab);
                                win.pendingStudioTab = "";
                            }
                        }
                        sourceComponent: Mp3StudioPage {
                            onOpenMp3FolderRequested: win.openMp3FolderDialog()
                            onOpenImportFileRequested: studioImportFileDialog.open()
                        }
                    }

                    Loader {
                        id: driveLoader
                        property bool activated: false
                        anchors.fill: parent
                        active: (App.authenticated && App.profileSelected) && (activated || win.currentPage === "drive")
                        opacity: win.currentPage === "drive" ? 1.0 : 0.0
                        visible: active && opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                        sourceComponent: DrivePage {
                            onOpenSetupRequested: driveSetupWizard.openWizard()
                            onOpenBranchSheetRequested: function(fileObj) { driveBranchSheet.openForFile(fileObj); }
                            onOpenDriveSettingsRequested: {
                                win.pendingSettingsCategory = "drive";
                                win.applyPageNav("settings");
                                if (settingsLoader.item) {
                                    settingsLoader.item.activeCategory = "drive";
                                    win.pendingSettingsCategory = "";
                                }
                                if (App.drive) {
                                    App.drive.ensureDaemonAttached();
                                    App.drive.refreshAll();
                                }
                            }
                        }
                    }

                    Loader {
                        id: settingsLoader
                        property bool activated: false
                        anchors.fill: parent
                        active: (App.authenticated && App.profileSelected) && (win.currentPage === "settings" || opacity > 0.01)
                        opacity: win.currentPage === "settings" ? 1.0 : 0.0
                        visible: active && opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                        onLoaded: {
                            if (item && win.pendingSettingsCategory !== "") {
                                item.activeCategory = win.pendingSettingsCategory;
                                win.pendingSettingsCategory = "";
                            }
                        }
                        sourceComponent: SettingsPage {
                            onOpenDownloadFolderRequested: win.openDownloadFolderDialog()
                            onOpenMp3FolderRequested: win.openMp3FolderDialog()
                            onOpenPersonalWizardRequested: personalChannelWizard.openWizard()
                            onOpenPersonalPairingRequested: function(tab) { personalPairingModal.openModal(tab); }
                            onOpenDriveSetupRequested: driveSetupWizard.openWizard()
                        }
                    }

                    Loader {
                        id: musicLoader
                        property bool activated: false
                        anchors.fill: parent
                        active: (App.authenticated && App.profileSelected) && (activated || win.currentPage === "music")
                        opacity: win.currentPage === "music" ? 1.0 : 0.0
                        visible: active && opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                        sourceComponent: MusicPage {
                            onBatchMp3Requested: function(tracks, collectionName) {
                                batchMp3Dialog.openForTracks(tracks, collectionName);
                            }
                            onOpenMp3StudioRequested: function(tabName) {
                                win.pendingStudioTab = tabName || "spotify";
                                win.applyPageNav("mp3studio");
                                if (mp3StudioLoader.item) {
                                    mp3StudioLoader.item.openSourceTab(win.pendingStudioTab);
                                    win.pendingStudioTab = "";
                                }
                            }
                        }
                    }
                }

                MusicMiniDock {
                    id: musicMiniDock
                    Layout.fillWidth: true
                    Layout.leftMargin: 16
                    Layout.rightMargin: 16
                    Layout.bottomMargin: 10
                    visible: App.authenticated && App.profileSelected && win.currentPage !== "theater" && !App.music.expandedStage && !App.music.miniDismissed && App.music.hasTrack
                    onNavigateToMusicRequested: function(tabIdx) {
                        win.pendingStageTab = tabIdx;
                        if (musicStageLoader.item) {
                            musicStageLoader.item.activeTab = tabIdx;
                        }
                        App.music.expandedStage = true;
                    }
                    onOpenArtistRequested: function(artistId) {
                        win.applyPageNav("music");
                        App.music.openArtist(artistId);
                    }
                }
            }
        }

        Loader {
            id: musicStageLoader
            anchors.fill: parent
            active: App.authenticated && App.profileSelected && App.music.expandedStage
            visible: active
            z: 60
            onLoaded: {
                if (item && win.pendingStageTab >= -1) {
                    item.activeTab = win.pendingStageTab;
                }
            }
            sourceComponent: MusicStageOverlay {
                onOpenArtistRequested: function(artistId) {
                    win.applyPageNav("music");
                    App.music.openArtist(artistId);
                }
                onOpenAlbumRequested: function(albumId) {
                    win.applyPageNav("music");
                    App.music.openAlbum(albumId);
                }
            }
        }
        }
    }

    Connections {
        target: App
        function onPauseVideoForMusic() {
            if (theaterLoader.item && theaterLoader.item.pauseForMusic) {
                theaterLoader.item.pauseForMusic();
            }
        }
    }

    Connections {
        target: WindowHelper
        function onPowerGpuModeChanged(toastMessage) {
            toastBar.showMessage(toastMessage);
        }
    }

    QuickSearchModal {
        id: searchModal
        onTitleSelected: function(t) { win.openDetail(t); }
        onBrowseAllRequested: function(q) { win.openCatalogWithFilters("", "", q); }
        onCommandTriggered: function(cmdId) { win.runPaletteCommand(cmdId); }
    }

    JoinPartyModal {
        id: joinPartyModal
        canHostCurrentMedia: win.currentPage === "theater" && !!(theaterLoader.item && App.currentPlayback && (App.currentPlayback.raw_stream_url || App.currentPlayback.playback_url))
        hostMediaTitle: (App.currentPlayback && App.currentPlayback.title) ? String(App.currentPlayback.title) : ""
        hostMediaSubtitle: (App.currentPlayback && App.currentPlayback.subtitle) ? String(App.currentPlayback.subtitle) : ""
        onHostCurrentRequested: {
            if (theaterLoader.item && theaterLoader.item.hostCurrentParty) {
                theaterLoader.item.hostCurrentParty();
            }
        }
    }

    PersonalChannelWizard {
        id: personalChannelWizard
    }

    PersonalPairingModal {
        id: personalPairingModal
    }

    DriveSetupWizard {
        id: driveSetupWizard
    }

    DriveBranchSheet {
        id: driveBranchSheet
    }

    BatchMp3Dialog {
        id: batchMp3Dialog
        onBrowseFolderRequested: win.openMp3FolderDialog()
    }

    Mp3QueueBar {
        id: mp3QueueBar
        anchors.right: parent.right
        anchors.bottom: parent.bottom
        anchors.rightMargin: 22
        anchors.bottomMargin: musicMiniDock.visible ? 88 : 22
        z: Theme.layerPopover
        visible: App.authenticated && App.profileSelected && !win.fullscreenTheater && !win.pipMode && win.currentPage !== "theater" && win.currentPage !== "mp3studio" && totalCount > 0 && !dismissed
        onOpenDownloadsPageRequested: {
            win.pendingDownloadsTab = 1;
            win.applyPageNav("downloads");
            if (downloadsLoader.item) {
                downloadsLoader.item.activeTab = 1;
                win.pendingDownloadsTab = -1;
            }
        }
    }

    ActivityPopover {
        isOpen: win.activityOpen && !win.fullscreenTheater && !win.pipMode
        inTheater: win.currentPage === "theater"
        onCloseRequested: win.activityOpen = false
        onOpenDownloads: win.applyPageNav("downloads")
        onOpenSettings: win.applyPageNav("settings")
        onOpenParty: {
            if (win.currentPage === "theater" && theaterLoader.item && theaterLoader.item.openPartyInspector) {
                theaterLoader.item.openPartyInspector();
            } else {
                win.openJoinPartyOverlay();
            }
        }
        onSwitchMirror: {
            if (theaterLoader.item && theaterLoader.item.switchCurrentMirror) {
                theaterLoader.item.switchCurrentMirror();
            }
        }
    }

    ProfileMenuPopover {
        isOpen: win.profileMenuOpen && !win.fullscreenTheater && !win.pipMode
        onCloseRequested: win.profileMenuOpen = false
        onOpenProfilePicker: App.switchProfileRequest()
        onOpenSettings: win.applyPageNav("settings")
        onOpenShortcuts: shortcutModal.openModal()
    }

    ShortcutCheatSheetModal {
        id: shortcutModal
    }

    // Floating Cross-Device Handoff Pill (bottom-right so it never covers Theater Inspector or TitleBar)
    GlassPanel {
        id: handoffBanner
        visible: App.authenticated && App.profileSelected && App.sync && App.sync.hasPendingHandoff && !win.fullscreenTheater && !win.pipMode
        anchors.bottom: parent.bottom
        anchors.right: parent.right
        anchors.bottomMargin: musicMiniDock.visible ? 84 : 18
        anchors.rightMargin: 20
        width: Math.min(390, parent.width - 44)
        height: 64
        panelRadius: 16
        elevation: "floating"
        highlighted: true
        accentRim: true
        z: Theme.layerHandoff

        RowLayout {
            anchors.fill: parent
            anchors.leftMargin: 12
            anchors.rightMargin: 10
            spacing: 10

            AuroraIcon {
                name: "device"
                iconSize: 18
                color: Theme.goldBright
                Layout.preferredWidth: 18
                Layout.preferredHeight: 18
            }

            Column {
                Layout.fillWidth: true
                spacing: 2
                Text {
                    width: parent.width
                    text: "CONTINUE FROM " + String(App.sync.pendingHandoff.source_device || "DEVICE").toUpperCase()
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    color: Theme.goldBright
                    elide: Text.ElideRight
                }
                Text {
                    width: parent.width
                    text: App.sync.pendingHandoff.title || "Resume Playback"
                    font.family: Theme.fontSans
                    font.pixelSize: 13
                    font.weight: Font.Bold
                    color: Theme.text
                    elide: Text.ElideRight
                }
            }

            GoldButton {
                text: "Resume"
                iconName: "play"
                compact: true
                onClicked: App.acceptPendingHandoff()
            }

            GoldButton {
                iconName: "close"
                iconOnly: true
                variant: "glass"
                compact: true
                onClicked: App.sync.dismissHandoff()
            }
        }
    }

    // Floating Pure Glass Toast Notification (explicit y binding avoids Qt6 anchor-switch stretching)
    GlassPanel {
        id: toastBar
        property string msg: ""
        property string kind: "info" // "info" | "success" | "warn"
        property real toastAlpha: 0.0
        readonly property real targetY: win.currentPage === "theater"
                                        ? 64
                                        : Math.max(64, win.height - height - (musicMiniDock.visible ? 84 : 24))
        readonly property color accentCol: kind === "success" ? Theme.okGreen : Theme.goldBright
        readonly property string iconName: kind === "success" ? "check" : (kind === "warn" ? "bolt" : "sparkles")

        function inferKind(text) {
            var low = String(text || "").toLowerCase();
            if (low.indexOf("fail") >= 0 || low.indexOf("error") >= 0 || low.indexOf("could not") >= 0 ||
                low.indexOf("only the watch party host") >= 0 || low.indexOf("missing") >= 0 ||
                low.indexOf("unavailable") >= 0 || low.indexOf("not detected") >= 0) {
                return "warn";
            }
            if (low.indexOf("following") >= 0 || low.indexOf("saved") >= 0 || low.indexOf("added") >= 0 ||
                low.indexOf("copied") >= 0 || low.indexOf("synced") >= 0 || low.indexOf("downloaded") >= 0 ||
                low.indexOf("connected") >= 0 || low.indexOf("liked") >= 0 || low.indexOf("joined") >= 0 ||
                low.indexOf("queued") >= 0) {
                return "success";
            }
            return "info";
        }

        function showMessage(text) {
            if (!text) return;
            var cleaned = String(text).replace(/\s*[\r\n]+\s*/g, " \u2022 ").trim();
            if (!cleaned) return;
            msg = cleaned;
            kind = inferKind(cleaned);
            toastAlpha = 1.0;
            toastTimer.restart();
        }

        visible: opacity > 0.01
        opacity: toastAlpha
        Behavior on opacity { NumberAnimation { duration: 190; easing.type: Easing.OutCubic } }
        Behavior on y { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
        anchors.horizontalCenter: parent.horizontalCenter
        y: targetY + (1.0 - toastAlpha) * (win.currentPage === "theater" ? -10 : 10)
        height: Math.min(54, Math.max(40, toastRow.implicitHeight + 16))
        width: Math.min(parent.width - 48, Math.max(196, toastRow.implicitWidth + 34))
        panelRadius: 20
        elevation: "floating"
        highlighted: kind === "info"
        accentRim: true
        z: Theme.layerToast

        RowLayout {
            id: toastRow
            anchors.centerIn: parent
            width: Math.min(toastBar.width - 28, implicitWidth)
            spacing: 9

            Rectangle {
                Layout.preferredWidth: 22
                Layout.preferredHeight: 22
                radius: 11
                color: toastBar.kind === "success" ? Theme.okBg : Qt.rgba(0.83, 0.69, 0.22, Theme.dark ? 0.22 : 0.16)
                AuroraIcon {
                    anchors.centerIn: parent
                    name: toastBar.iconName
                    iconSize: 12
                    color: toastBar.accentCol
                }
            }

            Text {
                id: toastTxt
                Layout.fillWidth: true
                Layout.maximumWidth: Math.max(120, win.width - 120)
                verticalAlignment: Text.AlignVCenter
                horizontalAlignment: Text.AlignLeft
                elide: Text.ElideRight
                maximumLineCount: 1
                text: toastBar.msg
                font.family: Theme.fontSans
                font.pixelSize: 13
                font.weight: Font.DemiBold
                color: Theme.text
            }
        }

        MouseArea {
            id: toastMa
            anchors.fill: parent
            hoverEnabled: true
            cursorShape: Qt.PointingHandCursor
            onEntered: toastTimer.stop()
            onExited: if (toastBar.toastAlpha > 0.5) toastTimer.restart()
            onClicked: {
                toastTimer.stop();
                toastBar.toastAlpha = 0.0;
            }
        }

        Timer {
            id: toastTimer
            interval: 3200
            onTriggered: toastBar.toastAlpha = 0.0
        }
    }

    // Defer heavy HomePage compilation until splash reveal is underway (zero frame-0 stutter)
    Timer {
        interval: 420
        running: true
        onTriggered: win.homeReadyToMount = true
    }

    // Cinema Reveal Splash Overlay (skip cleanly via splash.visible = false if needed)
    SplashOverlay {
        id: startupSplash
        onDismissingChanged: if (dismissing) win.homeReadyToMount = true
        onFinished: win.homeReadyToMount = true
    }

    // Crisp 1px rounded window rim matching Win10 SetWindowRgn / Win11 DWM corners in windowed mode
    Rectangle {
        anchors.fill: parent
        z: 999
        color: "transparent"
        radius: WindowHelper.windowCornerRadius
        border.width: 1
        border.color: Theme.border
        visible: win.visibility === Window.Windowed && !win.fullscreenTheater && WindowHelper.windowCornerRadius > 0
        enabled: false
    }
}
