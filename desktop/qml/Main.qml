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
    minimumWidth: 1000
    minimumHeight: 660
    flags: Qt.Window | Qt.FramelessWindowHint
    title: App.brandName + " Desktop"
    color: Theme.bg

    property string currentPage: "home"
    property string lastPage: "home"
    property string prevPageBeforeDetail: "home"
    property bool fullscreenTheater: false
    property bool wasMaximizedBeforeFullscreen: false

    onCurrentPageChanged: {
        if (lastPage === "theater" && currentPage !== "theater") {
            if (win.fullscreenTheater) {
                win.fullscreenTheater = false;
                if (win.wasMaximizedBeforeFullscreen) win.showMaximized();
                else win.showNormal();
            }
            theaterPage.stopPlaybackOnly();
        }
        lastPage = currentPage;
    }

    onClosing: function() {
        theaterPage.stopPlaybackOnly();
    }

    function openDetail(titleObj) {
        if (!titleObj || !titleObj.id) return;
        prevPageBeforeDetail = currentPage;
        App.openTitleDetail(titleObj.id);
        currentPage = "detail";
    }

    function applyPageNav(key) {
        if (key === "profiles") {
            App.switchProfileRequest();
            return;
        }
        if (key === "movies") {
            catalogPage.activeType = "movie";
            catalogPage.activeGenre = "";
            catalogPage.searchQuery = "";
            catalogPage.reload();
            currentPage = "catalog";
            return;
        }
        if (key === "series") {
            catalogPage.activeType = "series";
            catalogPage.activeGenre = "";
            catalogPage.searchQuery = "";
            catalogPage.reload();
            currentPage = "catalog";
            return;
        }
        if (key === "mylist") {
            catalogPage.activeType = "mylist";
            catalogPage.activeGenre = "";
            currentPage = "catalog";
            return;
        }
        currentPage = key;
    }

    Connections {
        target: App
        function onTheaterRequested(pb) {
            win.currentPage = "theater";
        }
        function onSessionChanged() {
            if (!App.authenticated || !App.profileSelected) {
                if (win.fullscreenTheater) {
                    win.fullscreenTheater = false;
                    if (win.wasMaximizedBeforeFullscreen) win.showMaximized();
                    else win.showNormal();
                }
                theaterPage.stopPlaybackOnly();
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
        onActivated: searchModal.openModal()
    }

    // Cached Smoked / Ivory Studio Liquid Glass Backdrop (home.html .ambient-stage)
    Rectangle {
        anchors.fill: parent
        color: Theme.bg
        Behavior on color { ColorAnimation { duration: 260 } }

        // Blurred soft aura orbs cached cleanly in a compact GPU layer (1/9th fullscreen fill cost)
        Item {
            anchors.fill: parent
            visible: win.currentPage !== "theater"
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

        // Batched crisp 1px architectural grid mesh (zero full-screen Canvas FBO allocation)
        Item {
            anchors.fill: parent
            visible: win.currentPage !== "theater"

            Repeater {
                model: Math.max(0, Math.ceil(parent.width / 56))
                Rectangle {
                    x: index * 56
                    y: 0
                    width: 1
                    height: parent.height
                    color: Theme.meshLine
                }
            }
            Repeater {
                model: Math.max(0, Math.ceil(parent.height / 56))
                Rectangle {
                    x: 0
                    y: index * 56
                    width: parent.width
                    height: 1
                    color: Theme.meshLine
                }
            }
        }
    }

    ColumnLayout {
        anchors.fill: parent
        spacing: 0

        TitleBar {
            visible: !win.fullscreenTheater
            Layout.fillWidth: true
            isTheaterMode: win.currentPage === "theater"
            theaterTitle: App.currentPlayback.title || ""
            isMaximized: (win.visibility === Window.Maximized)
            onOpenSearch: searchModal.openModal()
            onGoBack: theaterPage.stopAndLeave()
            onOpenProfilePicker: App.switchProfileRequest()
            onMinimizeRequested: win.showMinimized()
            onMaximizeRequested: WindowHelper.toggleMaximizeRestore()
            onCloseRequested: win.close()
        }

        Item {
            Layout.fillWidth: true
            Layout.fillHeight: true

            LoginPage {
                anchors.fill: parent
                opacity: !App.authenticated ? 1.0 : 0.0
                visible: opacity > 0.01
                Behavior on opacity { NumberAnimation { duration: 240; easing.type: Easing.OutCubic } }
            }

            ProfilePickerPage {
                anchors.fill: parent
                opacity: (App.authenticated && !App.profileSelected) ? 1.0 : 0.0
                visible: opacity > 0.01
                Behavior on opacity { NumberAnimation { duration: 240; easing.type: Easing.OutCubic } }
            }

            RowLayout {
                anchors.fill: parent
                opacity: (App.authenticated && App.profileSelected) ? 1.0 : 0.0
                visible: opacity > 0.01
                Behavior on opacity { NumberAnimation { duration: 240; easing.type: Easing.OutCubic } }
                spacing: 0

                SidebarRail {
                    visible: !win.fullscreenTheater
                    Layout.fillHeight: true
                    currentPage: win.currentPage === "catalog"
                                 ? (catalogPage.activeType === "movie" ? "movies"
                                    : (catalogPage.activeType === "series" ? "series"
                                       : (catalogPage.activeType === "mylist" ? "mylist" : "home")))
                                 : win.currentPage
                    collapsed: win.currentPage === "theater"
                    onNavigate: function(key) { win.applyPageNav(key); }
                }

                Item {
                    Layout.fillWidth: true
                    Layout.fillHeight: true

                    HomePage {
                        anchors.fill: parent
                        opacity: win.currentPage === "home" ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
                        onOpenTitle: function(t) { win.openDetail(t); }
                        onOpenGenre: function(g) {
                            catalogPage.activeType = "";
                            catalogPage.activeGenre = g;
                            catalogPage.searchQuery = "";
                            catalogPage.reload();
                            win.currentPage = "catalog";
                        }
                        onBrowseSection: function(mt) {
                            catalogPage.activeType = mt;
                            catalogPage.activeGenre = "";
                            catalogPage.searchQuery = "";
                            catalogPage.reload();
                            win.currentPage = "catalog";
                        }
                    }

                    CatalogPage {
                        id: catalogPage
                        anchors.fill: parent
                        opacity: win.currentPage === "catalog" ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
                        onOpenTitle: function(t) { win.openDetail(t); }
                    }

                    TitleDetailPage {
                        anchors.fill: parent
                        opacity: win.currentPage === "detail" ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
                        onGoBack: win.currentPage = win.prevPageBeforeDetail
                        onOpenTitle: function(t) { win.openDetail(t); }
                    }

                    TheaterPlayerPage {
                        id: theaterPage
                        anchors.fill: parent
                        opacity: win.currentPage === "theater" ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
                        fullscreenActive: win.fullscreenTheater
                        onExitTheater: {
                            if (win.fullscreenTheater) {
                                win.fullscreenTheater = false;
                                if (win.wasMaximizedBeforeFullscreen) win.showMaximized();
                                else win.showNormal();
                            }
                            win.currentPage = win.prevPageBeforeDetail === "theater" ? "home" : win.prevPageBeforeDetail;
                        }
                        onToggleFullscreen: {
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
                    }

                    LiveTvPage {
                        anchors.fill: parent
                        opacity: win.currentPage === "livetv" ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
                    }

                    DownloadsPage {
                        anchors.fill: parent
                        opacity: win.currentPage === "downloads" ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
                    }

                    SettingsPage {
                        anchors.fill: parent
                        opacity: win.currentPage === "settings" ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
                    }
                }
            }
        }
    }

    QuickSearchModal {
        id: searchModal
        onTitleSelected: function(t) { win.openDetail(t); }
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
        anchors.bottomMargin: 28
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
