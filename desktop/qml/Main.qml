import QtQuick
import QtQuick.Controls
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
    property bool fullscreenTheater: false
    property bool pipMode: false
    property var savedPrePipRect: ({})
    property bool wasMaximizedBeforeFullscreen: false
    property bool sidebarUserCollapsed: false

    function setPipMode(enable) {
        if (enable === win.pipMode) return;
        if (enable) {
            if (win.fullscreenTheater) {
                win.fullscreenTheater = false;
            }
            if (win.visibility === Window.Maximized) {
                win.showNormal();
            }
            win.savedPrePipRect = { x: win.x, y: win.y, w: win.width, h: win.height };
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
                WindowHelper.releaseGpuResources();
            }
        }
    }

    onClosing: function() {
        stopTheaterIfLoaded();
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
        function onSessionChanged() {
            if (!App.authenticated || !App.profileSelected) {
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
        enabled: App.profileSelected && !win.fullscreenTheater
        onActivated: {
            if (searchModal.visible) searchModal.closeModal();
            else searchModal.openModal();
        }
    }

    Shortcut {
        sequence: "Escape"
        enabled: App.authenticated && App.profileSelected && App.music.expandedStage
        onActivated: {
            if (musicStageOverlay.activeTab >= 0) {
                musicStageOverlay.activeTab = -1;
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
        enabled: App.authenticated && App.profileSelected && !win.fullscreenTheater && App.music.hasTrack && !win.isTypingInput()
        onActivated: App.music.toggleDeepBass()
    }

    Shortcut {
        sequence: "M"
        enabled: App.authenticated && App.profileSelected && !win.fullscreenTheater && App.music.hasTrack && (win.currentPage === "music" || App.music.expandedStage) && !win.isTypingInput()
        onActivated: App.music.toggleMute()
    }

    Shortcut {
        sequence: "Space"
        enabled: App.authenticated && App.profileSelected && !win.fullscreenTheater && App.music.hasTrack && (win.currentPage === "music" || App.music.expandedStage) && !win.isTypingInput()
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

        // Single lightweight cached Canvas mesh (zero dynamic Repeater allocation on resize, hidden during Theater)
        Canvas {
            id: meshCanvas
            anchors.fill: parent
            visible: win.currentPage !== "theater" && (!startupSplash.visible || startupSplash.dismissing)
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
            onOpenSearch: searchModal.openModal()
            onGoBack: if (theaterLoader.item) theaterLoader.item.stopAndLeave()
            onOpenProfilePicker: App.switchProfileRequest()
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
                visible: opacity > 0.01
                Behavior on opacity { NumberAnimation { duration: 220; easing.type: Easing.OutCubic } }
                spacing: 0

                SidebarRail {
                    visible: !win.fullscreenTheater && !win.pipMode
                    Layout.fillHeight: true
                    currentPage: win.currentPage === "catalog"
                                 ? (win.catalogTypeState === "movie" ? "movies"
                                    : (win.catalogTypeState === "series" ? "series"
                                       : (win.catalogTypeState === "mylist" ? "mylist" : "home")))
                                 : win.currentPage
                    userCollapsed: win.sidebarUserCollapsed
                    collapsed: win.currentPage === "theater" || win.sidebarUserCollapsed || win.width < 1140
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
                            active: App.authenticated && App.profileSelected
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
                            theaterActive: win.currentPage === "theater" && !searchModal.visible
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
                        sourceComponent: DownloadsPage {}
                    }

                    Loader {
                        id: settingsLoader
                        property bool activated: false
                        anchors.fill: parent
                        active: (App.authenticated && App.profileSelected) && (win.currentPage === "settings" || opacity > 0.01)
                        opacity: win.currentPage === "settings" ? 1.0 : 0.0
                        visible: active && opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                        sourceComponent: SettingsPage {}
                    }

                    Loader {
                        id: musicLoader
                        property bool activated: false
                        anchors.fill: parent
                        active: (App.authenticated && App.profileSelected) && (activated || win.currentPage === "music")
                        opacity: win.currentPage === "music" ? 1.0 : 0.0
                        visible: active && opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                        sourceComponent: MusicPage {}
                    }
                }

                MusicMiniDock {
                    id: musicMiniDock
                    Layout.fillWidth: true
                    Layout.leftMargin: 16
                    Layout.rightMargin: 16
                    Layout.bottomMargin: 12
                    visible: App.authenticated && App.profileSelected && win.currentPage !== "theater" && !App.music.expandedStage && !App.music.miniDismissed && App.music.hasTrack
                    onNavigateToMusicRequested: function(tabIdx) {
                        musicStageOverlay.activeTab = tabIdx;
                        App.music.expandedStage = true;
                    }
                    onOpenArtistRequested: function(artistId) {
                        win.applyPageNav("music");
                        App.music.openArtist(artistId);
                    }
                }
            }
        }

        MusicStageOverlay {
            id: musicStageOverlay
            anchors.fill: parent
            visible: App.authenticated && App.profileSelected && App.music.expandedStage
            z: 60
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

    Connections {
        target: App
        function onPauseVideoForMusic() {
            if (theaterLoader.item && theaterLoader.item.pauseForMusic) {
                theaterLoader.item.pauseForMusic();
            }
        }
    }

    QuickSearchModal {
        id: searchModal
        onTitleSelected: function(t) { win.openDetail(t); }
        onBrowseAllRequested: function(q) { win.openCatalogWithFilters("", "", q); }
    }

    // Floating Cross-Device Handoff Pill (F1)
    GlassPanel {
        id: handoffBanner
        visible: App.authenticated && App.profileSelected && App.sync && App.sync.hasPendingHandoff && !win.fullscreenTheater && !win.pipMode
        anchors.top: parent.top
        anchors.right: parent.right
        anchors.topMargin: 64
        anchors.rightMargin: 22
        width: Math.min(390, parent.width - 44)
        height: 64
        panelRadius: 16
        highlighted: true
        strong: true
        accentRim: true
        z: 95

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

    // Floating Pure Glass Toast Notification
    GlassPanel {
        id: toastBar
        property string msg: ""
        property real toastAlpha: 0.0
        function showMessage(text) {
            if (!text) return;
            msg = text;
            visible = true;
            toastAlpha = 1.0;
            toastTimer.restart();
        }

        visible: opacity > 0.01
        opacity: toastAlpha
        Behavior on opacity { NumberAnimation { duration: 200; easing.type: Easing.OutCubic } }
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.bottom: parent.bottom
        anchors.bottomMargin: (App.authenticated && App.profileSelected && win.currentPage !== "theater" && !App.music.expandedStage && !App.music.miniDismissed && App.music.hasTrack) ? 102 : 28
        height: 42
        width: Math.min(parent.width - 48, Math.max(180, toastTxt.implicitWidth + 42))
        panelRadius: 21
        highlighted: true
        strong: true
        accentRim: true
        z: 100

        Text {
            id: toastTxt
            anchors.fill: parent
            anchors.leftMargin: 20
            anchors.rightMargin: 20
            verticalAlignment: Text.AlignVCenter
            horizontalAlignment: Text.AlignHCenter
            elide: Text.ElideRight
            text: toastBar.msg
            font.family: Theme.fontSans
            font.pixelSize: 13
            font.weight: Font.Bold
            color: Theme.text
        }

        Timer {
            id: toastTimer
            interval: 3200
            onTriggered: toastBar.toastAlpha = 0.0
        }
    }

    // Cinema Reveal Splash Overlay (skip cleanly via splash.visible = false if needed)
    SplashOverlay {
        id: startupSplash
    }
}
