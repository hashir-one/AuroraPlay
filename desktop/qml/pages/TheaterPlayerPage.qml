import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import AuroraPlayDesktop 1.0
import "../theme"
import "../components"

Item {
    id: theater
    property bool fullscreenActive: false
    property bool drawerOpen: true
    property int drawerTab: 0 // 0 = Tracks & Info, 1 = Downloads
    property bool controlsVisible: true
    property bool controlsLocked: false
    property bool audioMenuOpen: false
    property bool subMenuOpen: false
    property string seekPulseText: ""
    property bool seekPulseRight: false
    property real seekPulseAlpha: 0.0
    property string streamError: ""
    property bool skipIntroDismissed: false
    signal exitTheater()
    signal toggleFullscreen()

    readonly property bool hasNextEpisode: !!(App.currentPlayback && App.currentPlayback.next_episode && App.currentPlayback.next_episode.best_file)
    readonly property int remainingSec: mpv.duration > 1.0 ? Math.max(0, Math.round(mpv.duration - mpv.position)) : 9999
    readonly property bool showUpNextOverlay: hasNextEpisode && !App.currentPlayback.is_live && mpv.duration > 60 && remainingSec <= 20 && remainingSec >= 0
    readonly property bool showSkipIntro: !skipIntroDismissed && !App.currentPlayback.is_live && !controlsLocked && mpv.duration > 300 && mpv.position >= 12 && mpv.position <= 240

    onShowSkipIntroChanged: {
        if (showSkipIntro) {
            skipIntroAutoHideTimer.restart();
        } else {
            skipIntroAutoHideTimer.stop();
        }
    }

    Timer {
        id: skipIntroAutoHideTimer
        interval: 18000
        onTriggered: theater.skipIntroDismissed = true
    }

    function playNextEpisodeNow() {
        if (!hasNextEpisode) return;
        var nxt = App.currentPlayback.next_episode;
        var nf = nxt.best_file;
        App.playMedia(
            App.currentPlayback.title_id,
            nf.msg_id,
            App.currentPlayback.title,
            "S" + nxt.season + "E" + nxt.episode + " \u2022 " + (nf.quality_label || ""),
            nf.stream_url,
            nf.download_url,
            nf.file_name,
            nf.quality_label,
            App.currentPlayback.poster_url,
            0.0,
            App.currentPlayback.subtitles || []
        );
    }

    function triggerSeekPulse(deltaSec, onRight) {
        seekPulseText = (deltaSec > 0 ? "+" : "") + deltaSec + "s";
        seekPulseRight = onRight;
        seekPulseAlpha = 1.0;
        pulseFadeAnim.restart();
    }

    function startPlayback(pb) {
        if (!pb || !pb.playback_url) return;
        streamError = "";
        skipIntroDismissed = false;
        skipIntroAutoHideTimer.stop();
        mpv.setVolume(App.volume);
        mpv.loadMedia(
            pb.playback_url,
            pb.resume_sec || 0.0,
            pb.subtitles || [],
            pb.user_agent || "",
            pb.referrer || "",
            !!pb.is_live
        );
        controlsVisible = true;
        hudHideTimer.restart();
        theater.forceActiveFocus();
    }

    function stopPlaybackOnly() {
        streamError = "";
        skipIntroDismissed = false;
        skipIntroAutoHideTimer.stop();
        controlsLocked = false;
        audioMenuOpen = false;
        subMenuOpen = false;
        hudHideTimer.stop();
        mpv.stopMedia();
    }

    function stopAndLeave() {
        stopPlaybackOnly();
        exitTheater();
    }

    onVisibleChanged: {
        if (!visible) {
            stopPlaybackOnly();
        }
    }

    Connections {
        target: App
        function onTheaterRequested(pb) {
            theater.startPlayback(pb);
        }
    }

    Component.onCompleted: {
        if (App.currentPlayback && App.currentPlayback.playback_url) {
            startPlayback(App.currentPlayback);
        }
    }

    focus: true
    Keys.onPressed: function(event) {
        controlsVisible = true;
        hudHideTimer.restart();
        if (event.key === Qt.Key_Space || event.key === Qt.Key_K) {
            mpv.togglePlayPause();
            event.accepted = true;
        } else if (event.key === Qt.Key_Left || event.key === Qt.Key_J) {
            mpv.seekRelative(-10);
            triggerSeekPulse(-10, false);
            event.accepted = true;
        } else if (event.key === Qt.Key_Right || event.key === Qt.Key_L) {
            mpv.seekRelative(10);
            triggerSeekPulse(10, true);
            event.accepted = true;
        } else if (event.key === Qt.Key_F) {
            theater.toggleFullscreen();
            event.accepted = true;
        } else if (event.key === Qt.Key_M) {
            mpv.setVolume(mpv.volume > 0 ? 0 : 100);
            event.accepted = true;
        } else if (event.key === Qt.Key_Escape && theater.fullscreenActive) {
            theater.toggleFullscreen();
            event.accepted = true;
        } else if (event.key === Qt.Key_Up) {
            var vUp = Math.min(150, mpv.volume + 5);
            mpv.setVolume(vUp);
            App.volume = vUp;
            event.accepted = true;
        } else if (event.key === Qt.Key_Down) {
            var vDn = Math.max(0, mpv.volume - 5);
            mpv.setVolume(vDn);
            App.volume = vDn;
            event.accepted = true;
        }
    }

    Timer {
        id: hudHideTimer
        interval: 3200
        onTriggered: {
            if (!mpv.paused && !audioMenuOpen && !subMenuOpen) {
                theater.controlsVisible = false;
            }
        }
    }

    NumberAnimation {
        id: pulseFadeAnim
        target: theater
        property: "seekPulseAlpha"
        from: 1.0; to: 0.0
        duration: 720
        easing.type: Easing.OutCubic
    }

    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: theater.fullscreenActive ? 0 : 10
        anchors.rightMargin: theater.fullscreenActive ? 0 : 14
        anchors.topMargin: theater.fullscreenActive ? 0 : 10
        anchors.bottomMargin: theater.fullscreenActive ? 0 : 14
        spacing: theater.fullscreenActive ? 0 : 12

        // Left / Main Theater Column
        ColumnLayout {
            Layout.fillWidth: true
            Layout.fillHeight: true
            spacing: theater.fullscreenActive ? 0 : 12

            // Embedded upright libmpv Cinema Viewport inside Liquid Glass Frame
            GlassPanel {
                id: playerFrame
                Layout.fillWidth: true
                Layout.fillHeight: true
                panelRadius: theater.fullscreenActive ? 0 : 20
                strong: true
                accentRim: !theater.fullscreenActive

                Rectangle {
                    anchors.fill: parent
                    anchors.margins: theater.fullscreenActive ? 0 : 6
                    radius: theater.fullscreenActive ? 0 : 15
                    color: "#040508"
                    clip: true

                    MpvVideoItem {
                        id: mpv
                        anchors.fill: parent
                        onProgressReportDue: function(posMs, durMs) { App.reportProgress(posMs, durMs); }
                        onPlaybackFinished: function(reachedEof, err) {
                            if (err !== "") {
                                theater.streamError = err;
                                theater.controlsLocked = false;
                                App.showToast("Playback error: " + err);
                            } else if (reachedEof && theater.hasNextEpisode) {
                                theater.playNextEpisodeNow();
                            }
                        }
                    }

                    // Stream Error Recovery Card (Live TV dead feed / VOD mirror retry)
                    GlassPanel {
                        visible: mpv.engineReady && theater.streamError !== ""
                        anchors.centerIn: parent
                        width: Math.min(480, parent.width - 40)
                        height: errCol.implicitHeight + 36
                        panelRadius: 18
                        strong: true
                        accentRim: true
                        z: 20

                        Column {
                            id: errCol
                            anchors.fill: parent
                            anchors.margins: 18
                            spacing: 12

                            Text {
                                width: parent.width
                                horizontalAlignment: Text.AlignHCenter
                                text: App.currentPlayback.is_live ? "Live Channel Stream Failed" : "Stream Playback Issue"
                                font.family: Theme.fontSans
                                font.pixelSize: 16
                                font.weight: Font.Bold
                                color: Theme.dangerRed
                            }

                            Text {
                                width: parent.width
                                horizontalAlignment: Text.AlignHCenter
                                text: theater.streamError
                                wrapMode: Text.WordWrap
                                font.family: Theme.fontMono
                                font.pixelSize: 12
                                color: Theme.muted
                            }

                            Row {
                                anchors.horizontalCenter: parent.horizontalCenter
                                spacing: 8

                                GoldButton {
                                    text: "Retry"
                                    compact: true
                                    onClicked: theater.startPlayback(App.currentPlayback)
                                }

                                GoldButton {
                                    visible: !!App.currentPlayback.is_live && (App.currentPlayback.live_streams || []).length > 1
                                    text: "Next Source"
                                    variant: "glass"
                                    compact: true
                                    onClicked: {
                                        var list = App.currentPlayback.live_streams || [];
                                        var nextIdx = ((App.currentPlayback.active_stream_index || 0) + 1) % list.length;
                                        var ch = App.currentPlayback.live_channel;
                                        Qt.callLater(function() { App.playLiveChannel(ch, nextIdx); });
                                    }
                                }

                                GoldButton {
                                    visible: !App.currentPlayback.is_live && !App.currentPlayback.is_offline
                                    text: "Switch Mirror"
                                    variant: "glass"
                                    compact: true
                                    onClicked: App.switchMirrorAndReload(mpv.position)
                                }

                                GoldButton {
                                    visible: App.vlc.available
                                    text: "Open VLC"
                                    variant: "glass"
                                    compact: true
                                    onClicked: App.openCurrentInVlc()
                                }
                            }
                        }
                    }

                    // Error fallback notice if libmpv-2.dll failed loading
                    Column {
                        visible: !mpv.engineReady
                        anchors.centerIn: parent
                        spacing: 12
                        width: Math.min(460, parent.width - 40)

                        Text {
                            width: parent.width
                            horizontalAlignment: Text.AlignHCenter
                            text: mpv.engineError || "libmpv-2.dll unavailable"
                            wrapMode: Text.WordWrap
                            color: "#F87171"
                            font.family: Theme.fontSans
                            font.pixelSize: 14
                        }
                        GoldButton {
                            anchors.horizontalCenter: parent.horizontalCenter
                            text: "Open Stream in VLC Instead"
                            onClicked: App.openCurrentInVlc()
                        }
                    }

                    // Animated Double-Tap / Keyboard Seek Pulse Indicator (-10s / +10s)
                    Rectangle {
                        visible: theater.seekPulseAlpha > 0.02
                        opacity: theater.seekPulseAlpha
                        anchors.verticalCenter: parent.verticalCenter
                        x: theater.seekPulseRight ? parent.width * 0.72 - width * 0.5 : parent.width * 0.28 - width * 0.5
                        width: 88
                        height: 88
                        radius: 44
                        color: Qt.rgba(0.05, 0.06, 0.09, 0.78)
                        border.width: 1.5
                        border.color: Theme.borderGold

                        Text {
                            anchors.centerIn: parent
                            text: theater.seekPulseText
                            font.family: Theme.fontMono
                            font.pixelSize: 18
                            font.weight: Font.Black
                            color: Theme.ctaStart
                        }
                    }

                    // Buffering Liquid Glass Badge
                    Rectangle {
                        visible: mpv.buffering
                        anchors.centerIn: parent
                        width: 160
                        height: 40
                        radius: 20
                        color: Qt.rgba(0.05, 0.06, 0.09, 0.80)
                        border.width: 1
                        border.color: Theme.borderGold

                        Text {
                            anchors.centerIn: parent
                            text: "Buffering stream..."
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            font.weight: Font.Bold
                            color: Theme.ctaStart
                        }
                    }

                    // Android-style Gesture Zone: single click play/pause, double-click left/right -10s/+10s, center fullscreen
                    MouseArea {
                        id: gestureArea
                        anchors.fill: parent
                        hoverEnabled: true
                        acceptedButtons: Qt.LeftButton
                        property real lastClickX: 0
                        property bool waitingDoubleClick: false

                        Timer {
                            id: singleClickTimer
                            interval: 175
                            onTriggered: {
                                if (gestureArea.waitingDoubleClick) {
                                    gestureArea.waitingDoubleClick = false;
                                    if (!theater.controlsLocked) mpv.togglePlayPause();
                                    theater.controlsVisible = true;
                                    hudHideTimer.restart();
                                }
                            }
                        }

                        onPositionChanged: {
                            theater.controlsVisible = true;
                            hudHideTimer.restart();
                        }
                        onClicked: function(m) {
                            theater.forceActiveFocus();
                            theater.audioMenuOpen = false;
                            theater.subMenuOpen = false;
                            if (theater.controlsLocked) {
                                theater.controlsVisible = !theater.controlsVisible;
                                return;
                            }
                            lastClickX = m.x;
                            waitingDoubleClick = true;
                            singleClickTimer.restart();
                        }
                        onDoubleClicked: function(m) {
                            waitingDoubleClick = false;
                            singleClickTimer.stop();
                            if (theater.controlsLocked) return;
                            if (!App.currentPlayback.is_live && m.x < width * 0.34) {
                                mpv.seekRelative(-10);
                                theater.triggerSeekPulse(-10, false);
                            } else if (!App.currentPlayback.is_live && m.x > width * 0.66) {
                                mpv.seekRelative(10);
                                theater.triggerSeekPulse(10, true);
                            } else {
                                theater.toggleFullscreen();
                            }
                        }
                    }

                    // Lock Controls Unlock Floating Pill
                    Rectangle {
                        visible: theater.controlsLocked && theater.controlsVisible
                        anchors.centerIn: parent
                        width: unlockRow.implicitWidth + 28
                        height: 40
                        radius: 20
                        color: Qt.rgba(0.06, 0.07, 0.11, 0.86)
                        border.width: 1
                        border.color: Theme.borderGold

                        Row {
                            id: unlockRow
                            anchors.centerIn: parent
                            spacing: 8
                            Text { text: "Controls Locked"; font.family: Theme.fontSans; font.pixelSize: 12; font.weight: Font.Bold; color: "#F8FAFC" }
                            Text { text: "Unlock"; font.family: Theme.fontMono; font.pixelSize: 12; font.weight: Font.Bold; color: Theme.ctaStart }
                        }

                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: theater.controlsLocked = false
                        }
                    }

                    // Dismissible Skip Intro +85s pill (hides on click, dismiss '×', or after 18s)
                    Rectangle {
                        id: skipIntroPill
                        opacity: theater.showSkipIntro ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
                        anchors.right: parent.right
                        anchors.bottom: bottomHud.visible ? bottomHud.top : parent.bottom
                        anchors.rightMargin: 18
                        anchors.bottomMargin: bottomHud.visible ? 12 : 18
                        height: 36
                        width: skipPillRow.implicitWidth + 10
                        radius: 18
                        color: Qt.rgba(0.06, 0.07, 0.10, 0.88)
                        border.width: 1
                        border.color: Theme.borderGold

                        Row {
                            id: skipPillRow
                            anchors.centerIn: parent
                            spacing: 2

                            Item {
                                height: 34
                                width: skipTxt.implicitWidth + 22

                                Text {
                                    id: skipTxt
                                    anchors.centerIn: parent
                                    text: "Skip Intro +85s \u2192"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: skipBtnMouse.containsMouse ? "#FFE58F" : Theme.ctaStart
                                }

                                MouseArea {
                                    id: skipBtnMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: {
                                        theater.skipIntroDismissed = true;
                                        mpv.seekRelative(85);
                                        theater.triggerSeekPulse(85, true);
                                    }
                                }
                            }

                            Rectangle {
                                anchors.verticalCenter: parent.verticalCenter
                                width: 1
                                height: 16
                                color: Qt.rgba(1, 1, 1, 0.18)
                            }

                            Item {
                                width: 28
                                height: 34

                                Text {
                                    anchors.centerIn: parent
                                    text: "\u2715"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    font.weight: Font.Bold
                                    color: dismissMouse.containsMouse ? "#FFFFFF" : "#94A3B8"
                                }

                                MouseArea {
                                    id: dismissMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: theater.skipIntroDismissed = true
                                }
                            }
                        }
                    }

                    // Android Up Next Episode Overlay Card
                    Rectangle {
                        visible: theater.showUpNextOverlay
                        anchors.right: parent.right
                        anchors.bottom: bottomHud.top
                        anchors.rightMargin: 18
                        anchors.bottomMargin: 12
                        width: 290
                        height: 86
                        radius: 16
                        color: Qt.rgba(0.05, 0.06, 0.09, 0.90)
                        border.width: 1
                        border.color: Theme.borderGold

                        RowLayout {
                            anchors.fill: parent
                            anchors.margins: 12
                            spacing: 10
                            Column {
                                Layout.fillWidth: true
                                spacing: 3
                                Text {
                                    text: "UP NEXT IN " + theater.remainingSec + "s"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.ctaStart
                                }
                                Text {
                                    width: parent.width
                                    text: theater.hasNextEpisode
                                          ? ("S" + App.currentPlayback.next_episode.season + "E" + App.currentPlayback.next_episode.episode + " \u2022 " + (App.currentPlayback.next_episode.name || "Next Episode"))
                                          : ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: "#FFFFFF"
                                    elide: Text.ElideRight
                                }
                            }
                            GoldButton {
                                text: "Play Now"
                                compact: true
                                onClicked: theater.playNextEpisodeNow()
                            }
                        }
                    }

                    // Top Pure Smoked Glass HUD Overlay
                    Rectangle {
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.top: parent.top
                        anchors.margins: 14
                        height: 46
                        radius: 15
                        opacity: (theater.controlsVisible && !theater.controlsLocked) ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180 } }
                        color: Qt.rgba(0.06, 0.07, 0.11, 0.78)
                        border.width: 1
                        border.color: Qt.rgba(1, 1, 1, 0.20)

                        MouseArea { anchors.fill: parent }

                        RowLayout {
                            anchors.fill: parent
                            anchors.leftMargin: 14
                            anchors.rightMargin: 12
                            spacing: 10

                            Rectangle {
                                Layout.preferredWidth: 8
                                Layout.preferredHeight: 8
                                radius: 4
                                color: mpv.engineReady ? Theme.okGreen : Theme.dangerRed
                            }

                            Text {
                                Layout.fillWidth: true
                                text: (App.currentPlayback.title || "Theater") +
                                      (mpv.videoInfo !== "" ? "  \u2022  " + mpv.videoInfo : "")
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.Bold
                                color: "#F8FAFC"
                                elide: Text.ElideRight
                            }

                            Rectangle {
                                visible: App.proxy.activeNode !== "" && !App.currentPlayback.is_live && !App.currentPlayback.is_offline
                                Layout.preferredHeight: 28
                                Layout.preferredWidth: Math.min(230, nodeTxt.implicitWidth + 20)
                                Layout.maximumWidth: 230
                                radius: 14
                                color: Qt.rgba(0.09, 0.64, 0.29, 0.22)
                                border.width: 1
                                border.color: Qt.rgba(0.13, 0.77, 0.37, 0.45)

                                Text {
                                    id: nodeTxt
                                    anchors.fill: parent
                                    anchors.leftMargin: 10
                                    anchors.rightMargin: 10
                                    verticalAlignment: Text.AlignVCenter
                                    horizontalAlignment: Text.AlignHCenter
                                    elide: Text.ElideRight
                                    text: "\u25CF " + App.proxy.activeNode +
                                          (App.proxy.throughputMbps > 0 ? " \u2022 " + App.proxy.throughputMbps.toFixed(1) + " Mbps" : "")
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    color: "#86EFAC"
                                }

                                MouseArea {
                                    anchors.fill: parent
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: App.switchMirrorAndReload(mpv.position)
                                }
                            }

                            // Lock HUD button
                            Rectangle {
                                Layout.preferredHeight: 28
                                Layout.preferredWidth: 58
                                radius: 9
                                color: Qt.rgba(1, 1, 1, 0.14)
                                border.width: 1
                                border.color: Qt.rgba(1, 1, 1, 0.22)
                                Text {
                                    anchors.centerIn: parent
                                    text: "Lock"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    font.weight: Font.Bold
                                    color: "#F8FAFC"
                                }
                                MouseArea {
                                    anchors.fill: parent
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: theater.controlsLocked = true
                                }
                            }

                            Rectangle {
                                visible: App.vlc.available
                                Layout.preferredHeight: 28
                                Layout.preferredWidth: 84
                                radius: 9
                                color: Qt.rgba(1, 1, 1, 0.14)
                                border.width: 1
                                border.color: Qt.rgba(1, 1, 1, 0.22)

                                Text {
                                    anchors.centerIn: parent
                                    text: "Open VLC"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: "#F8FAFC"
                                }

                                MouseArea {
                                    anchors.fill: parent
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: App.openCurrentInVlc()
                                }
                            }
                        }
                    }

                    // Bottom Translucent Theater Control Deck
                    Rectangle {
                        id: bottomHud
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        anchors.margins: 14
                        height: 92
                        radius: 17
                        opacity: (theater.controlsVisible && !theater.controlsLocked) ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 180 } }
                        color: Qt.rgba(0.06, 0.07, 0.11, 0.82)
                        border.width: 1
                        border.color: Qt.rgba(1, 1, 1, 0.20)

                        MouseArea { anchors.fill: parent }

                        ColumnLayout {
                            anchors.fill: parent
                            anchors.margins: 12
                            spacing: 8

                            Slider {
                                id: seekSlider
                                visible: !App.currentPlayback.is_live && mpv.duration > 0
                                Layout.fillWidth: true
                                height: 20
                                leftPadding: 0
                                rightPadding: 0
                                topPadding: 0
                                bottomPadding: 0
                                from: 0
                                to: Math.max(1.0, mpv.duration)
                                value: pressed ? value : mpv.position
                                onMoved: mpv.seekAbsolute(value)

                                background: Item {
                                    Rectangle {
                                        x: 7
                                        y: parent.height / 2 - height / 2
                                        width: Math.max(0, parent.width - 14)
                                        height: 5
                                        radius: 2.5
                                        color: Qt.rgba(1, 1, 1, 0.22)
                                        clip: true

                                        Rectangle {
                                            width: Math.max(0, Math.min(parent.width, seekSlider.visualPosition * parent.width))
                                            height: parent.height
                                            radius: 2.5
                                            gradient: Gradient {
                                                orientation: Gradient.Horizontal
                                                GradientStop { position: 0.0; color: Theme.ctaStart }
                                                GradientStop { position: 1.0; color: Theme.ctaEnd }
                                            }
                                        }
                                    }
                                }

                                handle: Rectangle {
                                    x: seekSlider.visualPosition * Math.max(0, seekSlider.availableWidth - width)
                                    y: seekSlider.availableHeight / 2 - height / 2
                                    width: 14
                                    height: 14
                                    radius: 7
                                    color: Theme.ctaStart
                                    border.width: 1.5
                                    border.color: "#141005"
                                }
                            }

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 8

                                Rectangle {
                                    Layout.preferredWidth: 38
                                    Layout.preferredHeight: 38
                                    radius: 19
                                    gradient: Gradient {
                                        GradientStop { position: 0.0; color: Theme.ctaStart }
                                        GradientStop { position: 1.0; color: Theme.ctaEnd }
                                    }
                                    PlayPauseIcon {
                                        anchors.centerIn: parent
                                        paused: mpv.paused
                                        color: Theme.ctaInk
                                        iconSize: 16
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            mpv.togglePlayPause();
                                            theater.controlsVisible = true;
                                            hudHideTimer.restart();
                                        }
                                    }
                                }

                                Repeater {
                                    model: App.currentPlayback.is_live ? [] : [{ d: -10, t: "-10s" }, { d: 10, t: "+10s" }]
                                    delegate: Rectangle {
                                        Layout.preferredWidth: 44
                                        Layout.preferredHeight: 30
                                        radius: 9
                                        color: Qt.rgba(1, 1, 1, 0.12)
                                        border.width: 1
                                        border.color: Qt.rgba(1, 1, 1, 0.18)
                                        Text {
                                            anchors.centerIn: parent
                                            text: modelData.t
                                            font.family: Theme.fontMono
                                            font.pixelSize: 11
                                            color: "#F8FAFC"
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: {
                                                mpv.seekRelative(modelData.d);
                                                theater.triggerSeekPulse(modelData.d, modelData.d > 0);
                                            }
                                        }
                                    }
                                }

                                Text {
                                    text: App.currentPlayback.is_live
                                          ? "\u25CF LIVE"
                                          : (App.formatDuration(mpv.position) + " / " + App.formatDuration(mpv.duration))
                                    font.family: Theme.fontMono
                                    font.pixelSize: 12
                                    color: App.currentPlayback.is_live ? "#86EFAC" : "#F8FAFC"
                                }

                                Item { Layout.fillWidth: true }

                                // Aspect Mode Cycle pill (Android FIT -> FILL -> 16:9)
                                Rectangle {
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: aspTxt.implicitWidth + 18
                                    radius: 9
                                    color: Qt.rgba(1, 1, 1, 0.12)
                                    border.width: 1
                                    border.color: Qt.rgba(1, 1, 1, 0.18)
                                    Text {
                                        id: aspTxt
                                        anchors.centerIn: parent
                                        text: mpv.aspectMode.toUpperCase()
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        font.weight: Font.Bold
                                        color: Theme.ctaStart
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            mpv.cycleAspectMode();
                                            App.showToast("Aspect: " + mpv.aspectMode.toUpperCase());
                                        }
                                    }
                                }

                                Rectangle {
                                    visible: mpv.audioTracks.length > 0
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: audBtnTxt.implicitWidth + 18
                                    radius: 9
                                    color: theater.audioMenuOpen ? Qt.rgba(0.83, 0.69, 0.22, 0.34) : Qt.rgba(1, 1, 1, 0.12)
                                    border.width: 1
                                    border.color: Qt.rgba(1, 1, 1, 0.20)
                                    Text {
                                        id: audBtnTxt
                                        anchors.centerIn: parent
                                        text: "Audio (" + mpv.audioTracks.length + ")"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        color: "#F8FAFC"
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            theater.subMenuOpen = false;
                                            theater.audioMenuOpen = !theater.audioMenuOpen;
                                        }
                                    }
                                }

                                Rectangle {
                                    visible: !App.currentPlayback.is_live
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: subBtnTxt.implicitWidth + 18
                                    radius: 9
                                    color: theater.subMenuOpen ? Qt.rgba(0.83, 0.69, 0.22, 0.34) : Qt.rgba(1, 1, 1, 0.12)
                                    border.width: 1
                                    border.color: Qt.rgba(1, 1, 1, 0.20)
                                    Text {
                                        id: subBtnTxt
                                        anchors.centerIn: parent
                                        text: "Subtitles (" + mpv.subtitleTracks.length + ")"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        color: "#F8FAFC"
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            theater.audioMenuOpen = false;
                                            theater.subMenuOpen = !theater.subMenuOpen;
                                        }
                                    }
                                }

                                Rectangle {
                                    visible: !App.currentPlayback.is_live
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: 48
                                    radius: 9
                                    color: Qt.rgba(1, 1, 1, 0.12)
                                    border.width: 1
                                    border.color: Qt.rgba(1, 1, 1, 0.18)
                                    Text {
                                        anchors.centerIn: parent
                                        text: mpv.speed + "x"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 12
                                        color: "#F8FAFC"
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            var speeds = [1.0, 1.25, 1.5, 2.0, 0.75];
                                            var idx = speeds.indexOf(mpv.speed);
                                            mpv.setSpeed(speeds[(idx + 1) % speeds.length]);
                                        }
                                    }
                                }

                                Rectangle {
                                    visible: !theater.fullscreenActive
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: 34
                                    radius: 9
                                    color: Qt.rgba(1, 1, 1, 0.12)
                                    Text {
                                        anchors.centerIn: parent
                                        text: theater.drawerOpen ? "\u21E5" : "\u21E4"
                                        font.pixelSize: 13
                                        color: "#F8FAFC"
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: theater.drawerOpen = !theater.drawerOpen
                                    }
                                }

                                Rectangle {
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: 36
                                    radius: 9
                                    color: Qt.rgba(1, 1, 1, 0.12)
                                    Text {
                                        anchors.centerIn: parent
                                        text: theater.fullscreenActive ? "\u2752" : "\u26F6"
                                        font.pixelSize: 13
                                        color: "#F8FAFC"
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: theater.toggleFullscreen()
                                    }
                                }
                            }
                        }
                    }

                    // Audio Popover
                    Rectangle {
                        visible: theater.audioMenuOpen
                        anchors.right: parent.right
                        anchors.bottom: bottomHud.top
                        anchors.rightMargin: 120
                        anchors.bottomMargin: 8
                        width: 280
                        height: Math.min(260, audListCol.implicitHeight + 20)
                        radius: 14
                        color: Qt.rgba(0.06, 0.07, 0.10, 0.94)
                        border.width: 1
                        border.color: Theme.borderGold

                        Flickable {
                            anchors.fill: parent
                            anchors.margins: 10
                            contentHeight: audListCol.implicitHeight
                            clip: true

                            Column {
                                id: audListCol
                                width: parent.width
                                spacing: 4
                                Repeater {
                                    model: mpv.audioTracks
                                    delegate: Rectangle {
                                        width: audListCol.width
                                        height: 34
                                        radius: 8
                                        color: modelData.selected ? Qt.rgba(0.83, 0.69, 0.22, 0.25) : "transparent"
                                        Text {
                                            anchors.fill: parent
                                            anchors.margins: 8
                                            text: (modelData.selected ? "\u2713  " : "    ") + (modelData.label || "Track")
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            color: modelData.selected ? Theme.ctaStart : "#F8FAFC"
                                            elide: Text.ElideRight
                                            verticalAlignment: Text.AlignVCenter
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: {
                                                mpv.setAudioTrack(modelData.id);
                                                theater.audioMenuOpen = false;
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Subtitle Popover
                    Rectangle {
                        visible: theater.subMenuOpen
                        anchors.right: parent.right
                        anchors.bottom: bottomHud.top
                        anchors.rightMargin: 48
                        anchors.bottomMargin: 8
                        width: 280
                        height: Math.min(260, subListCol.implicitHeight + 20)
                        radius: 14
                        color: Qt.rgba(0.06, 0.07, 0.10, 0.94)
                        border.width: 1
                        border.color: Theme.borderGold

                        Flickable {
                            anchors.fill: parent
                            anchors.margins: 10
                            contentHeight: subListCol.implicitHeight
                            clip: true

                            Column {
                                id: subListCol
                                width: parent.width
                                spacing: 4

                                Rectangle {
                                    width: subListCol.width
                                    height: 34
                                    radius: 8
                                    color: mpv.currentSubtitleId <= 0 ? Qt.rgba(0.83, 0.69, 0.22, 0.25) : "transparent"
                                    Text {
                                        anchors.fill: parent
                                        anchors.margins: 8
                                        text: (mpv.currentSubtitleId <= 0 ? "\u2713  " : "    ") + "Off (Disabled)"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        color: mpv.currentSubtitleId <= 0 ? Theme.ctaStart : "#F8FAFC"
                                        verticalAlignment: Text.AlignVCenter
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            mpv.setSubtitleTrack(0);
                                            theater.subMenuOpen = false;
                                        }
                                    }
                                }

                                Repeater {
                                    model: mpv.subtitleTracks
                                    delegate: Rectangle {
                                        width: subListCol.width
                                        height: 34
                                        radius: 8
                                        color: modelData.selected ? Qt.rgba(0.83, 0.69, 0.22, 0.25) : "transparent"
                                        Text {
                                            anchors.fill: parent
                                            anchors.margins: 8
                                            text: (modelData.selected ? "\u2713  " : "    ") + (modelData.label || "Subtitles")
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            color: modelData.selected ? Theme.ctaStart : "#F8FAFC"
                                            elide: Text.ElideRight
                                            verticalAlignment: Text.AlignVCenter
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: {
                                                mpv.setSubtitleTrack(modelData.id);
                                                theater.subMenuOpen = false;
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }

            // Bottom Action Bar below theater viewport
            GlassPanel {
                visible: !theater.fullscreenActive
                Layout.fillWidth: true
                Layout.preferredHeight: 64
                panelRadius: 16
                strong: true

                RowLayout {
                    anchors.fill: parent
                    anchors.margins: 12
                    spacing: 10

                    Column {
                        Layout.fillWidth: true
                        spacing: 2
                        Text {
                            width: parent.width
                            text: App.currentPlayback.title || ""
                            font.family: Theme.fontSans
                            font.pixelSize: 14
                            font.weight: Font.Bold
                            color: Theme.text
                            elide: Text.ElideRight
                        }
                        Text {
                            width: parent.width
                            text: (App.currentPlayback.subtitle || "") +
                                  (App.currentPlayback.is_offline ? " \u2022 Local Offline Disk" : "")
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: Theme.muted
                            elide: Text.ElideRight
                        }
                    }

                    GoldButton {
                        visible: !App.currentPlayback.is_live && !App.currentPlayback.is_offline && (App.currentPlayback.download_url || "") !== ""
                        text: "Download Offline"
                        iconGlyph: "\u2193"
                        compact: true
                        onClicked: App.enqueueDownload(
                            App.currentPlayback.title_id || 0,
                            App.currentPlayback.msg_id || 0,
                            App.currentPlayback.title || "AuroraPlay",
                            App.currentPlayback.file_name || "video.mkv",
                            App.currentPlayback.quality_label || "",
                            App.currentPlayback.poster_url || "",
                            App.currentPlayback.download_url || ""
                        )
                    }

                    GoldButton {
                        visible: !App.currentPlayback.is_live && !App.currentPlayback.is_offline
                        text: "Switch Mirror Node"
                        variant: "glass"
                        compact: true
                        onClicked: App.switchMirrorAndReload(mpv.position)
                    }
                }
            }
        }

        // Right Frosted Liquid Glass Drawer (Tracks & Downloads)
        GlassPanel {
            visible: !theater.fullscreenActive && theater.drawerOpen
            Layout.preferredWidth: 296
            Layout.fillHeight: true
            panelRadius: 20
            strong: true

            ColumnLayout {
                anchors.fill: parent
                anchors.margins: 14
                spacing: 12

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 8

                    GoldButton {
                        Layout.fillWidth: true
                        text: "Tracks & Info"
                        variant: theater.drawerTab === 0 ? "gold" : "glass"
                        compact: true
                        onClicked: theater.drawerTab = 0
                    }

                    GoldButton {
                        Layout.fillWidth: true
                        text: "Saved" + (App.downloads.activeCount > 0 ? " (" + App.downloads.activeCount + ")" : "")
                        variant: theater.drawerTab === 1 ? "gold" : "glass"
                        compact: true
                        onClicked: theater.drawerTab = 1
                    }
                }

                Flickable {
                    visible: theater.drawerTab === 0
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    contentHeight: trCol.implicitHeight
                    clip: true

                    Column {
                        id: trCol
                        width: parent.width
                        spacing: 12

                        Column {
                            visible: !!App.currentPlayback.is_live && (App.currentPlayback.live_streams || []).length > 0
                            width: parent.width
                            spacing: 6

                            Text {
                                text: "STREAM SOURCES"
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                font.weight: Font.Bold
                                color: Theme.muted
                            }

                            Repeater {
                                model: App.currentPlayback.live_streams || []
                                delegate: GlassPanel {
                                    width: trCol.width
                                    height: 44
                                    panelRadius: 11
                                    highlighted: (App.currentPlayback.active_stream_index || 0) === index
                                    RowLayout {
                                        anchors.fill: parent
                                        anchors.margins: 10
                                        Text {
                                            Layout.fillWidth: true
                                            text: (modelData.title || modelData.quality || ("Stream " + (index + 1)))
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            font.weight: ((App.currentPlayback.active_stream_index || 0) === index) ? Font.Bold : Font.Normal
                                            color: Theme.text
                                            elide: Text.ElideRight
                                        }
                                        GoldButton {
                                            text: ((App.currentPlayback.active_stream_index || 0) === index) ? "Active" : "Tune"
                                            variant: ((App.currentPlayback.active_stream_index || 0) === index) ? "gold" : "glass"
                                            compact: true
                                            onClicked: {
                                                var ch = App.currentPlayback.live_channel;
                                                var idx = index;
                                                Qt.callLater(function() { App.playLiveChannel(ch, idx); });
                                            }
                                        }
                                    }
                                }
                            }
                        }

                        Text {
                            visible: mpv.audioTracks.length > 0
                            text: "AUDIO STREAMS"
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.muted
                        }

                        Repeater {
                            model: mpv.audioTracks
                            delegate: GlassPanel {
                                width: trCol.width
                                height: 42
                                panelRadius: 11
                                highlighted: !!modelData.selected
                                RowLayout {
                                    anchors.fill: parent
                                    anchors.margins: 10
                                    Text {
                                        Layout.fillWidth: true
                                        text: modelData.label || "Audio"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: modelData.selected ? Font.Bold : Font.Normal
                                        color: Theme.text
                                        elide: Text.ElideRight
                                    }
                                    Text {
                                        visible: !!modelData.selected
                                        text: "Active"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.goldBright
                                    }
                                }
                                MouseArea {
                                    anchors.fill: parent
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: mpv.setAudioTrack(modelData.id)
                                }
                            }
                        }

                        Text {
                            visible: mpv.subtitleTracks.length > 0
                            text: "SUBTITLE STREAMS"
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.muted
                        }

                        Repeater {
                            model: mpv.subtitleTracks
                            delegate: GlassPanel {
                                width: trCol.width
                                height: 42
                                panelRadius: 11
                                highlighted: !!modelData.selected
                                RowLayout {
                                    anchors.fill: parent
                                    anchors.margins: 10
                                    Text {
                                        Layout.fillWidth: true
                                        text: modelData.label || "Subtitle"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: modelData.selected ? Font.Bold : Font.Normal
                                        color: Theme.text
                                        elide: Text.ElideRight
                                    }
                                    Text {
                                        visible: !!modelData.selected
                                        text: "On"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.goldBright
                                    }
                                }
                                MouseArea {
                                    anchors.fill: parent
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: mpv.setSubtitleTrack(modelData.selected ? 0 : modelData.id)
                                }
                            }
                        }
                    }
                }

                ListView {
                    visible: theater.drawerTab === 1
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    clip: true
                    spacing: 10
                    model: App.downloads.items

                    delegate: GlassPanel {
                        width: ListView.view.width
                        height: 98
                        panelRadius: 13

                        ColumnLayout {
                            anchors.fill: parent
                            anchors.margins: 10
                            spacing: 6

                            Text {
                                Layout.fillWidth: true
                                text: modelData.file_name || modelData.title
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.Bold
                                color: Theme.text
                                elide: Text.ElideRight
                            }

                            Text {
                                Layout.fillWidth: true
                                text: modelData.status === "completed"
                                      ? "Ready Offline \u2022 " + App.formatBytes(modelData.total_bytes || 0)
                                      : (Math.round((modelData.progress || 0) * 100) + "% \u2022 " + App.formatBytes(modelData.speed_bps || 0) + "/s")
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                color: modelData.status === "completed" ? Theme.okGreen : Theme.goldBright
                            }

                            Rectangle {
                                Layout.fillWidth: true
                                height: 5
                                radius: 2.5
                                color: Theme.border
                                Rectangle {
                                    height: parent.height
                                    radius: 2.5
                                    width: parent.width * (modelData.progress || 0)
                                    gradient: Gradient {
                                        orientation: Gradient.Horizontal
                                        GradientStop { position: 0.0; color: Theme.ctaStart }
                                        GradientStop { position: 1.0; color: Theme.ctaEnd }
                                    }
                                }
                            }

                            Row {
                                spacing: 6
                                GoldButton {
                                    visible: modelData.status === "downloading"
                                    text: "Pause"
                                    variant: "glass"
                                    compact: true
                                    onClicked: App.downloads.pause(modelData.id)
                                }
                                GoldButton {
                                    visible: modelData.status === "paused" || modelData.status === "failed"
                                    text: "Resume"
                                    variant: "glass"
                                    compact: true
                                    onClicked: App.downloads.resume(modelData.id)
                                }
                                GoldButton {
                                    visible: modelData.status === "completed"
                                    text: "\u25B6 Play"
                                    compact: true
                                    onClicked: App.playOfflineFile(modelData.id)
                                }
                                GoldButton {
                                    text: "Folder"
                                    variant: "glass"
                                    compact: true
                                    onClicked: App.downloads.revealInExplorer(modelData.id)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
