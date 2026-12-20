import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import AuroraPlayDesktop 1.0
import "../theme"
import "../components"

Item {
    id: theater
    property bool fullscreenActive: false
    property bool pipActive: false
    property bool theaterActive: true
    property bool drawerOpen: true
    property int drawerTab: 0 // 0 = Tracks & Info, 1 = Episodes, 2 = Watch Party, 3 = Saved
    property bool _applyingRemoteSync: false
    property bool controlsVisible: true
    property bool controlsLocked: false
    property bool audioMenuOpen: false
    property bool subMenuOpen: false
    property bool brightnessMenuOpen: false
    property string seekPulseText: ""
    property bool seekPulseRight: false
    property real seekPulseAlpha: 0.0
    property int _seekAccumSec: 0
    property string edgeMeterType: "" // "" | "brightness" | "volume"
    property string streamError: ""
    property bool skipIntroDismissed: false
    signal exitTheater()
    signal toggleFullscreen()
    signal togglePip()

    readonly property bool hasNextEpisode: !!(App.currentPlayback && App.currentPlayback.next_episode && App.currentPlayback.next_episode.best_file)
    readonly property bool hasEpisodes: !!(App.currentPlayback && App.currentPlayback.episodes && App.currentPlayback.episodes.length > 0)
    readonly property int remainingSec: mpv.duration > 1.0 ? Math.max(0, Math.round(mpv.duration - mpv.position)) : 9999
    readonly property bool showUpNextOverlay: hasNextEpisode && !App.currentPlayback.is_live && mpv.duration > 60 && remainingSec <= 20 && remainingSec >= 0
    readonly property bool showSkipIntro: !skipIntroDismissed && !App.currentPlayback.is_live && !controlsLocked && mpv.duration > 300 && mpv.position >= 12 && mpv.position <= 240

    onRemainingSecChanged: {
        if (!App.currentPlayback.is_live && hasNextEpisode && mpv.duration > 60 && remainingSec <= 25 && remainingSec > 0) {
            App.prebufferNextEpisode();
        }
    }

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

    Timer {
        id: seekAccumResetTimer
        interval: 850
        onTriggered: theater._seekAccumSec = 0
    }

    Timer {
        id: edgeMeterHideTimer
        interval: 1150
        onTriggered: theater.edgeMeterType = ""
    }

    function performSeekStep(deltaSec) {
        if (App.currentPlayback.is_live) return;
        controlsVisible = true;
        hudHideTimer.restart();
        if ((_seekAccumSec > 0 && deltaSec > 0) || (_seekAccumSec < 0 && deltaSec < 0)) {
            _seekAccumSec += Math.round(deltaSec);
        } else {
            _seekAccumSec = Math.round(deltaSec);
        }
        seekAccumResetTimer.restart();
        mpv.seekRelative(deltaSec);
        if (App.sync && App.sync.partyActive && !theater._applyingRemoteSync) {
            App.sync.sendPartyControl("seek", Math.round(Math.max(0, mpv.position) * 1000), !mpv.paused, mpv.speed);
        }
        seekPulseRight = deltaSec > 0;
        seekPulseText = (_seekAccumSec > 0 ? "+" : "") + _seekAccumSec + "s";
        seekPulseAlpha = 1.0;
        pulseFadeAnim.restart();
    }

    function adjustBrightness(deltaPct) {
        mpv.setBrightness(mpv.brightness + deltaPct);
        edgeMeterType = "brightness";
        edgeMeterHideTimer.restart();
    }

    function adjustVolume(deltaVol) {
        var nextVol = Math.max(0, Math.min(150, mpv.volume + deltaVol));
        mpv.setVolume(nextVol);
        App.volume = nextVol;
        edgeMeterType = "volume";
        edgeMeterHideTimer.restart();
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
        _seekAccumSec = 0;
        edgeMeterType = "";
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
        _seekAccumSec = 0;
        edgeMeterType = "";
        controlsLocked = false;
        audioMenuOpen = false;
        subMenuOpen = false;
        brightnessMenuOpen = false;
        hudHideTimer.stop();
        mpv.stopMedia();
    }

    function pauseForMusic() {
        if (!mpv.paused) {
            mpv.setPaused(true);
        }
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

    // Focus-resilient Theater keyboard shortcuts (keep working after slider drags, drawer clicks, etc.)
    Shortcut {
        sequences: ["Space", "K"]
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: {
            mpv.togglePlayPause();
            theater.controlsVisible = true;
            hudHideTimer.restart();
        }
    }
    Shortcut {
        sequences: ["Left", "J"]
        enabled: theater.theaterActive && !theater.controlsLocked && !App.currentPlayback.is_live
        onActivated: theater.performSeekStep(-10)
    }
    Shortcut {
        sequences: ["Right", "L"]
        enabled: theater.theaterActive && !theater.controlsLocked && !App.currentPlayback.is_live
        onActivated: theater.performSeekStep(10)
    }
    Shortcut {
        sequence: "Up"
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: theater.adjustVolume(5)
    }
    Shortcut {
        sequence: "Down"
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: theater.adjustVolume(-5)
    }
    Shortcut {
        sequences: ["Shift+Up", "Alt+Up"]
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: theater.adjustBrightness(5)
    }
    Shortcut {
        sequences: ["Shift+Down", "Alt+Down"]
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: theater.adjustBrightness(-5)
    }
    Shortcut {
        sequence: "F"
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: theater.toggleFullscreen()
    }
    Shortcut {
        sequence: "M"
        enabled: theater.theaterActive && !theater.controlsLocked
        onActivated: {
            var nextV = mpv.volume > 0 ? 0 : (App.volume > 0 ? App.volume : 100);
            mpv.setVolume(nextV);
            theater.edgeMeterType = "volume";
            edgeMeterHideTimer.restart();
        }
    }
    Shortcut {
        sequence: "Escape"
        enabled: theater.theaterActive && (theater.fullscreenActive || theater.audioMenuOpen || theater.subMenuOpen || theater.brightnessMenuOpen)
        onActivated: {
            if (theater.audioMenuOpen || theater.subMenuOpen || theater.brightnessMenuOpen) {
                theater.audioMenuOpen = false;
                theater.subMenuOpen = false;
                theater.brightnessMenuOpen = false;
            } else if (theater.fullscreenActive) {
                theater.toggleFullscreen();
            }
        }
    }

    Timer {
        id: hudHideTimer
        interval: 3200
        onTriggered: {
            if (!mpv.paused && !audioMenuOpen && !subMenuOpen && !brightnessMenuOpen) {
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

                Item {
                    id: viewportHost
                    anchors.fill: parent
                    anchors.margins: theater.fullscreenActive ? 0 : 6
                    clip: true

                    Rectangle {
                        anchors.fill: parent
                        radius: theater.fullscreenActive ? 0 : 14
                        color: "#040508"
                    }

                    MpvVideoItem {
                        id: mpv
                        anchors.fill: parent
                        cornerRadius: (theater.fullscreenActive || theater.pipActive) ? 0 : 14
                        preferredAudioLang: App.prefAudioLang
                        preferredSubtitleLang: App.prefSubtitleLang
                        onProgressReportDue: function(posMs, durMs) { App.reportProgress(posMs, durMs); }
                        onPausedChanged: {
                            if (App.sync && App.sync.partyActive && !theater._applyingRemoteSync && theater.theaterActive) {
                                App.sync.sendPartyControl(paused ? "pause" : "play", Math.round(position * 1000), !paused, speed);
                            }
                        }
                        onSpeedChanged: {
                            if (App.sync && App.sync.partyActive && !theater._applyingRemoteSync && theater.theaterActive) {
                                App.sync.sendPartyControl("speed", Math.round(position * 1000), !paused, speed);
                            }
                        }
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

                    Timer {
                        id: remoteSyncGuardTimer
                        interval: 450
                        onTriggered: theater._applyingRemoteSync = false
                    }

                    Connections {
                        target: App
                        function onTheaterRemoteSyncRequested(positionMs, playing, speed) {
                            theater._applyingRemoteSync = true;
                            remoteSyncGuardTimer.restart();
                            var targetSec = positionMs / 1000.0;
                            if (Math.abs(mpv.position - targetSec) > 2.2) {
                                mpv.seekAbsolute(targetSec);
                            }
                            if (mpv.paused === playing) {
                                mpv.setPaused(!playing);
                            }
                            if (speed > 0.2 && Math.abs(mpv.speed - speed) > 0.02) {
                                mpv.setSpeed(speed);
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

                    // Android-style Gesture Zone: click play/pause, double-click left/right -10s/+10s, vertical drag Up/Down Left=Brightness / Right=Volume
                    MouseArea {
                        id: gestureArea
                        anchors.fill: parent
                        hoverEnabled: true
                        acceptedButtons: Qt.LeftButton
                        property real lastClickX: 0
                        property real pressX: 0
                        property real pressY: 0
                        property real lastDragY: 0
                        property string dragMode: ""
                        property bool dragConsumed: false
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

                        onPressed: function(m) {
                            pressX = m.x;
                            pressY = m.y;
                            lastDragY = m.y;
                            dragMode = "";
                            dragConsumed = false;
                        }
                        onPositionChanged: function(m) {
                            theater.controlsVisible = true;
                            hudHideTimer.restart();
                            if (pressed && !theater.controlsLocked) {
                                if (dragMode === "" && Math.abs(m.y - pressY) >= 10) {
                                    dragMode = (pressX < width * 0.5) ? "brightness" : "volume";
                                    dragConsumed = true;
                                    waitingDoubleClick = false;
                                    singleClickTimer.stop();
                                }
                                if (dragMode !== "") {
                                    var dy = lastDragY - m.y;
                                    lastDragY = m.y;
                                    var step = (dy / Math.max(180, height * 0.62)) * 110.0;
                                    if (dragMode === "brightness") theater.adjustBrightness(step);
                                    else theater.adjustVolume(step);
                                }
                            }
                        }
                        onClicked: function(m) {
                            theater.forceActiveFocus();
                            theater.audioMenuOpen = false;
                            theater.subMenuOpen = false;
                            theater.brightnessMenuOpen = false;
                            if (dragConsumed) {
                                dragConsumed = false;
                                dragMode = "";
                                return;
                            }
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
                                theater.performSeekStep(-10);
                            } else if (!App.currentPlayback.is_live && m.x > width * 0.66) {
                                theater.performSeekStep(10);
                            } else {
                                theater.toggleFullscreen();
                            }
                        }
                    }

                    // Desktop Mouse Wheel Up/Down over video: Left half = Brightness, Right half = Volume
                    WheelHandler {
                        enabled: theater.theaterActive && !theater.controlsLocked &&
                                 !theater.audioMenuOpen && !theater.subMenuOpen && !theater.brightnessMenuOpen
                        acceptedDevices: PointerDevice.Mouse | PointerDevice.TouchPad
                        orientation: Qt.Vertical
                        onWheel: function(event) {
                            if (bottomHud.visible && point.position.y >= bottomHud.y - 6) {
                                event.accepted = false;
                                return;
                            }
                            var dy = event.pixelDelta && Math.abs(event.pixelDelta.y) > 0 ? event.pixelDelta.y : event.angleDelta.y;
                            if (dy === 0) {
                                event.accepted = false;
                                return;
                            }
                            var dir = dy > 0 ? 5 : -5;
                            if (point.position.x < viewportHost.width * 0.48) {
                                theater.adjustBrightness(dir);
                            } else {
                                theater.adjustVolume(dir);
                            }
                            event.accepted = true;
                        }
                    }

                    // Left Edge Meter: Video Brightness (10..150%)
                    Rectangle {
                        opacity: theater.edgeMeterType === "brightness" ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 150 } }
                        anchors.left: parent.left
                        anchors.verticalCenter: parent.verticalCenter
                        anchors.leftMargin: 22
                        width: 56
                        height: 186
                        radius: 28
                        z: 18
                        color: Qt.rgba(0.05, 0.06, 0.10, 0.88)
                        border.width: 1
                        border.color: Theme.borderGold

                        ColumnLayout {
                            anchors.fill: parent
                            anchors.topMargin: 14
                            anchors.bottomMargin: 12
                            spacing: 8

                            AuroraIcon {
                                Layout.alignment: Qt.AlignHCenter
                                name: "sun"
                                iconSize: 15
                                color: Theme.ctaStart
                            }

                            Item {
                                Layout.fillHeight: true
                                Layout.alignment: Qt.AlignHCenter
                                implicitWidth: 8
                                Layout.preferredWidth: 8
                                Rectangle {
                                    anchors.fill: parent
                                    radius: 4
                                    color: Qt.rgba(1, 1, 1, 0.18)
                                    Rectangle {
                                        anchors.left: parent.left
                                        anchors.right: parent.right
                                        anchors.bottom: parent.bottom
                                        radius: 4
                                        height: parent.height * Math.max(0.0, Math.min(1.0, (mpv.brightness - 10.0) / 140.0))
                                        gradient: Gradient {
                                            GradientStop { position: 0.0; color: Theme.ctaStart }
                                            GradientStop { position: 1.0; color: Theme.ctaEnd }
                                        }
                                    }
                                }
                            }

                            Text {
                                Layout.alignment: Qt.AlignHCenter
                                text: Math.round(mpv.brightness) + "%"
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                font.weight: Font.Bold
                                color: "#F8FAFC"
                            }
                        }
                    }

                    // Right Edge Meter: Volume (0..150%)
                    Rectangle {
                        opacity: theater.edgeMeterType === "volume" ? 1.0 : 0.0
                        visible: opacity > 0.01
                        Behavior on opacity { NumberAnimation { duration: 150 } }
                        anchors.right: parent.right
                        anchors.verticalCenter: parent.verticalCenter
                        anchors.rightMargin: 22
                        width: 56
                        height: 186
                        radius: 28
                        z: 18
                        color: Qt.rgba(0.05, 0.06, 0.10, 0.88)
                        border.width: 1
                        border.color: Theme.borderGold

                        ColumnLayout {
                            anchors.fill: parent
                            anchors.topMargin: 14
                            anchors.bottomMargin: 12
                            spacing: 8

                            AuroraIcon {
                                Layout.alignment: Qt.AlignHCenter
                                name: mpv.volume <= 0 ? "volume_mute" : "volume"
                                iconSize: 15
                                color: Theme.ctaStart
                            }

                            Item {
                                Layout.fillHeight: true
                                Layout.alignment: Qt.AlignHCenter
                                implicitWidth: 8
                                Layout.preferredWidth: 8
                                Rectangle {
                                    anchors.fill: parent
                                    radius: 4
                                    color: Qt.rgba(1, 1, 1, 0.18)
                                    Rectangle {
                                        anchors.left: parent.left
                                        anchors.right: parent.right
                                        anchors.bottom: parent.bottom
                                        radius: 4
                                        height: parent.height * Math.max(0.0, Math.min(1.0, mpv.volume / 150.0))
                                        gradient: Gradient {
                                            GradientStop { position: 0.0; color: Theme.ctaStart }
                                            GradientStop { position: 1.0; color: Theme.ctaEnd }
                                        }
                                    }
                                }
                            }

                            Text {
                                Layout.alignment: Qt.AlignHCenter
                                text: Math.round(mpv.volume) + "%"
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                font.weight: Font.Bold
                                color: "#F8FAFC"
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
                                width: skipRowInner.implicitWidth + 22

                                Row {
                                    id: skipRowInner
                                    anchors.centerIn: parent
                                    spacing: 5
                                    Text {
                                        anchors.verticalCenter: parent.verticalCenter
                                        text: "Skip Intro +85s"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: Font.Bold
                                        color: skipBtnMouse.containsMouse ? "#FFE58F" : Theme.ctaStart
                                    }
                                    AuroraIcon {
                                        anchors.verticalCenter: parent.verticalCenter
                                        name: "arrow_right"
                                        iconSize: 12
                                        color: skipBtnMouse.containsMouse ? "#FFE58F" : Theme.ctaStart
                                    }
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

                                AuroraIcon {
                                    anchors.centerIn: parent
                                    name: "close"
                                    iconSize: 11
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
                                Layout.preferredWidth: Math.min(230, nodeTxt.implicitWidth + 34)
                                Layout.maximumWidth: 230
                                radius: 14
                                clip: true
                                color: Qt.rgba(0.09, 0.64, 0.29, 0.22)
                                border.width: 1
                                border.color: Qt.rgba(0.13, 0.77, 0.37, 0.45)

                                RowLayout {
                                    anchors.fill: parent
                                    anchors.leftMargin: 10
                                    anchors.rightMargin: 10
                                    spacing: 6

                                    AuroraIcon {
                                        name: "dot"
                                        iconSize: 8
                                        color: "#86EFAC"
                                        Layout.preferredWidth: 8
                                        Layout.preferredHeight: 8
                                    }

                                    Text {
                                        id: nodeTxt
                                        Layout.fillWidth: true
                                        elide: Text.ElideRight
                                        text: App.proxy.activeNode +
                                              (App.proxy.throughputMbps > 0 ? " \u2022 " + App.proxy.throughputMbps.toFixed(1) + " Mbps" : "")
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: "#86EFAC"
                                    }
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

                            Timer {
                                id: seekScrubTimer
                                property double pendingSec: -1
                                interval: 45
                                onTriggered: {
                                    if (pendingSec >= 0) {
                                        mpv.seekAbsolute(pendingSec);
                                    }
                                }
                            }

                            Slider {
                                id: seekSlider
                                visible: !App.currentPlayback.is_live && mpv.duration > 0
                                focusPolicy: Qt.NoFocus
                                Layout.fillWidth: true
                                height: 20
                                leftPadding: 0
                                rightPadding: 0
                                topPadding: 0
                                bottomPadding: 0
                                from: 0
                                to: Math.max(1.0, mpv.duration)
                                value: bottomHud.visible ? (pressed ? value : mpv.position) : 0
                                onMoved: {
                                    seekScrubTimer.pendingSec = value;
                                    if (!seekScrubTimer.running) seekScrubTimer.restart();
                                }
                                onPressedChanged: {
                                    if (!pressed && seekScrubTimer.pendingSec >= 0) {
                                        seekScrubTimer.stop();
                                        mpv.seekAbsolute(seekScrubTimer.pendingSec);
                                        if (App.sync && App.sync.partyActive && !theater._applyingRemoteSync) {
                                            App.sync.sendPartyControl("seek", Math.round(seekScrubTimer.pendingSec * 1000), !mpv.paused, mpv.speed);
                                        }
                                        seekScrubTimer.pendingSec = -1;
                                    }
                                }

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
                                            onClicked: theater.performSeekStep(modelData.d)
                                        }
                                    }
                                }

                                Text {
                                    text: App.currentPlayback.is_live
                                          ? "\u25CF LIVE"
                                          : (bottomHud.visible ? (App.formatDuration(seekSlider.pressed ? seekSlider.value : mpv.position) + " / " + App.formatDuration(mpv.duration)) : "")
                                    font.family: Theme.fontMono
                                    font.pixelSize: 12
                                    color: App.currentPlayback.is_live ? "#86EFAC" : "#F8FAFC"
                                }

                                Item { Layout.fillWidth: true }

                                // Brightness Up/Down Popover Trigger
                                Rectangle {
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: brBtnTxt.implicitWidth + 18
                                    radius: 9
                                    color: theater.brightnessMenuOpen ? Qt.rgba(0.83, 0.69, 0.22, 0.34) : Qt.rgba(1, 1, 1, 0.12)
                                    border.width: 1
                                    border.color: Math.abs(mpv.brightness - 100) >= 1 ? Theme.borderGold : Qt.rgba(1, 1, 1, 0.20)
                                Row {
                                    id: brBtnRow
                                    anchors.centerIn: parent
                                    spacing: 5
                                    AuroraIcon {
                                        anchors.verticalCenter: parent.verticalCenter
                                        name: "sun"
                                        iconSize: 12
                                        color: "#F8FAFC"
                                    }
                                    Text {
                                        id: brBtnTxt
                                        anchors.verticalCenter: parent.verticalCenter
                                        text: Math.round(mpv.brightness) + "%"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        font.weight: Font.Bold
                                        color: "#F8FAFC"
                                    }
                                }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            theater.audioMenuOpen = false;
                                            theater.subMenuOpen = false;
                                            theater.brightnessMenuOpen = !theater.brightnessMenuOpen;
                                        }
                                    }
                                }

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
                                            theater.brightnessMenuOpen = false;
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
                                            theater.brightnessMenuOpen = false;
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
                                    visible: !theater.fullscreenActive && !theater.pipActive
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: 34
                                    radius: 9
                                    color: theater.drawerOpen ? Qt.rgba(0.83, 0.69, 0.22, 0.28) : Qt.rgba(1, 1, 1, 0.12)
                                    AuroraIcon {
                                        anchors.centerIn: parent
                                        name: theater.drawerOpen ? "panel_close" : "panel_open"
                                        iconSize: 14
                                        color: "#F8FAFC"
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: theater.drawerOpen = !theater.drawerOpen
                                    }
                                }

                                // Mini Always-on-Top PiP Toggle (F4)
                                Rectangle {
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: 34
                                    radius: 9
                                    color: theater.pipActive ? Qt.rgba(0.83, 0.69, 0.22, 0.34) : Qt.rgba(1, 1, 1, 0.12)
                                    AuroraIcon {
                                        anchors.centerIn: parent
                                        name: "pip"
                                        iconSize: 14
                                        color: theater.pipActive ? Theme.ctaStart : "#F8FAFC"
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: theater.togglePip()
                                    }
                                }

                                Rectangle {
                                    Layout.preferredHeight: 30
                                    Layout.preferredWidth: 36
                                    radius: 9
                                    color: Qt.rgba(1, 1, 1, 0.12)
                                    AuroraIcon {
                                        anchors.centerIn: parent
                                        name: theater.fullscreenActive ? "fullscreen_exit" : "fullscreen"
                                        iconSize: 14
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

                    // Brightness Up/Down Slider Popover
                    Rectangle {
                        visible: theater.brightnessMenuOpen
                        anchors.right: parent.right
                        anchors.bottom: bottomHud.top
                        anchors.rightMargin: 196
                        anchors.bottomMargin: 8
                        width: 268
                        height: brPopCol.implicitHeight + 24
                        radius: 14
                        color: Qt.rgba(0.06, 0.07, 0.10, 0.94)
                        border.width: 1
                        border.color: Theme.borderGold
                        z: 20

                        MouseArea { anchors.fill: parent }

                        ColumnLayout {
                            id: brPopCol
                            anchors.fill: parent
                            anchors.margins: 12
                            spacing: 10

                            RowLayout {
                                Layout.fillWidth: true
                                Row {
                                    spacing: 6
                                    AuroraIcon {
                                        anchors.verticalCenter: parent.verticalCenter
                                        name: "sun"
                                        iconSize: 14
                                        color: Theme.ctaStart
                                    }
                                    Text {
                                        anchors.verticalCenter: parent.verticalCenter
                                        text: "Brightness"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 13
                                        font.weight: Font.Bold
                                        color: "#F8FAFC"
                                    }
                                }
                                Item { Layout.fillWidth: true }
                                Text {
                                    text: Math.round(mpv.brightness) + "%"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: Theme.ctaStart
                                }
                            }

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 8

                                Rectangle {
                                    Layout.preferredWidth: 32
                                    Layout.preferredHeight: 28
                                    radius: 8
                                    color: brDownMa.containsMouse ? Qt.rgba(1, 1, 1, 0.22) : Qt.rgba(1, 1, 1, 0.12)
                                    border.width: 1
                                    border.color: Qt.rgba(1, 1, 1, 0.22)
                                    AuroraIcon {
                                        anchors.centerIn: parent
                                        name: "chevron_down"
                                        iconSize: 12
                                        color: "#F8FAFC"
                                    }
                                    MouseArea {
                                        id: brDownMa
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: theater.adjustBrightness(-10)
                                    }
                                }

                                Slider {
                                    id: brSlider
                                    focusPolicy: Qt.NoFocus
                                    Layout.fillWidth: true
                                    implicitHeight: 24
                                    topPadding: 0
                                    bottomPadding: 0
                                    from: 10
                                    to: 150
                                    stepSize: 1
                                    value: mpv.brightness
                                    onMoved: theater.adjustBrightness(value - mpv.brightness)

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
                                                width: Math.max(0, Math.min(parent.width, brSlider.visualPosition * parent.width))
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
                                        x: brSlider.visualPosition * Math.max(0, brSlider.availableWidth - width)
                                        y: brSlider.availableHeight / 2 - height / 2
                                        width: 14
                                        height: 14
                                        radius: 7
                                        color: Theme.ctaStart
                                        border.width: 1.5
                                        border.color: "#141005"
                                    }
                                }

                                Rectangle {
                                    Layout.preferredWidth: 32
                                    Layout.preferredHeight: 28
                                    radius: 8
                                    color: brUpMa.containsMouse ? Qt.rgba(1, 1, 1, 0.22) : Qt.rgba(1, 1, 1, 0.12)
                                    border.width: 1
                                    border.color: Qt.rgba(1, 1, 1, 0.22)
                                    AuroraIcon {
                                        anchors.centerIn: parent
                                        name: "chevron_up"
                                        iconSize: 12
                                        color: "#F8FAFC"
                                    }
                                    MouseArea {
                                        id: brUpMa
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: theater.adjustBrightness(10)
                                    }
                                }
                            }

                            RowLayout {
                                Layout.fillWidth: true
                                Text {
                                    text: "Drag / Wheel Left Side"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 10
                                    color: "#94A3B8"
                                }
                                Item { Layout.fillWidth: true }
                                Rectangle {
                                    Layout.preferredWidth: 82
                                    Layout.preferredHeight: 26
                                    radius: 8
                                    color: brResetMa.containsMouse ? Qt.rgba(0.83, 0.69, 0.22, 0.28) : Qt.rgba(1, 1, 1, 0.12)
                                    border.width: 1
                                    border.color: Qt.rgba(0.83, 0.69, 0.22, 0.45)
                                    Text {
                                        anchors.centerIn: parent
                                        text: "Reset 100%"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        font.weight: Font.Medium
                                        color: "#F8FAFC"
                                    }
                                    MouseArea {
                                        id: brResetMa
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            mpv.resetBrightness();
                                            theater.edgeMeterType = "brightness";
                                            edgeMeterHideTimer.restart();
                                        }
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
                                        RowLayout {
                                            anchors.fill: parent
                                            anchors.leftMargin: 10
                                            anchors.rightMargin: 10
                                            spacing: 8
                                            AuroraIcon {
                                                visible: !!modelData.selected
                                                name: "check"
                                                iconSize: 12
                                                color: Theme.ctaStart
                                                Layout.preferredWidth: 12
                                                Layout.preferredHeight: 12
                                            }
                                            Item {
                                                visible: !modelData.selected
                                                Layout.preferredWidth: 12
                                                Layout.preferredHeight: 12
                                            }
                                            Text {
                                                Layout.fillWidth: true
                                                text: modelData.label || "Track"
                                                font.family: Theme.fontSans
                                                font.pixelSize: 12
                                                color: modelData.selected ? Theme.ctaStart : "#F8FAFC"
                                                elide: Text.ElideRight
                                            }
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: {
                                                mpv.setAudioTrack(modelData.id);
                                                App.prefAudioLang = modelData.lang || "";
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
                                    RowLayout {
                                        anchors.fill: parent
                                        anchors.leftMargin: 10
                                        anchors.rightMargin: 10
                                        spacing: 8
                                        AuroraIcon {
                                            visible: mpv.currentSubtitleId <= 0
                                            name: "check"
                                            iconSize: 12
                                            color: Theme.ctaStart
                                            Layout.preferredWidth: 12
                                            Layout.preferredHeight: 12
                                        }
                                        Item {
                                            visible: mpv.currentSubtitleId > 0
                                            Layout.preferredWidth: 12
                                            Layout.preferredHeight: 12
                                        }
                                        Text {
                                            Layout.fillWidth: true
                                            text: "Off (Disabled)"
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            color: mpv.currentSubtitleId <= 0 ? Theme.ctaStart : "#F8FAFC"
                                        }
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            mpv.setSubtitleTrack(0);
                                            App.prefSubtitleLang = "off";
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
                                        RowLayout {
                                            anchors.fill: parent
                                            anchors.leftMargin: 10
                                            anchors.rightMargin: 10
                                            spacing: 8
                                            AuroraIcon {
                                                visible: !!modelData.selected
                                                name: "check"
                                                iconSize: 12
                                                color: Theme.ctaStart
                                                Layout.preferredWidth: 12
                                                Layout.preferredHeight: 12
                                            }
                                            Item {
                                                visible: !modelData.selected
                                                Layout.preferredWidth: 12
                                                Layout.preferredHeight: 12
                                            }
                                            Text {
                                                Layout.fillWidth: true
                                                text: modelData.label || "Subtitles"
                                                font.family: Theme.fontSans
                                                font.pixelSize: 12
                                                color: modelData.selected ? Theme.ctaStart : "#F8FAFC"
                                                elide: Text.ElideRight
                                            }
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: {
                                                mpv.setSubtitleTrack(modelData.id);
                                                App.prefSubtitleLang = modelData.lang || "";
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
                visible: !theater.fullscreenActive && !theater.pipActive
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
                        iconName: "download"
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

                    GoldButton {
                        text: "Handoff"
                        iconName: "device"
                        variant: "glass"
                        compact: true
                        onClicked: App.sendVideoHandoff(Math.round(mpv.position * 1000))
                    }

                    GoldButton {
                        text: theater.drawerOpen ? "Hide Drawer" : "Controls & Party"
                        iconName: theater.drawerOpen ? "chevron_right" : "chevron_left"
                        variant: "glass"
                        compact: true
                        onClicked: theater.drawerOpen = !theater.drawerOpen
                    }
                }
            }
        }

        // Right Frosted Liquid Glass Drawer (Tracks, Episodes, Watch Party & Saved Downloads)
        GlassPanel {
            visible: !theater.fullscreenActive && !theater.pipActive && theater.drawerOpen
            Layout.preferredWidth: theater.width < 1100 ? 276 : 316
            Layout.fillHeight: true
            panelRadius: 20
            strong: true

            ColumnLayout {
                anchors.fill: parent
                anchors.margins: 14
                spacing: 12

                Flow {
                    Layout.fillWidth: true
                    spacing: 6

                    GoldButton {
                        text: "Tracks"
                        variant: theater.drawerTab === 0 ? "gold" : "glass"
                        compact: true
                        onClicked: theater.drawerTab = 0
                    }

                    GoldButton {
                        visible: theater.hasEpisodes
                        text: "Episodes"
                        variant: theater.drawerTab === 1 ? "gold" : "glass"
                        compact: true
                        onClicked: theater.drawerTab = 1
                    }

                    GoldButton {
                        text: (App.sync && App.sync.partyActive) ? ("Party (" + App.sync.partyMembers + ")") : "Party"
                        iconName: "users"
                        variant: theater.drawerTab === 2 ? "gold" : "glass"
                        compact: true
                        onClicked: theater.drawerTab = 2
                    }

                    GoldButton {
                        text: "Saved" + (App.downloads.activeCount > 0 ? " (" + App.downloads.activeCount + ")" : "")
                        variant: theater.drawerTab === 3 ? "gold" : "glass"
                        compact: true
                        onClicked: theater.drawerTab = 3
                    }
                }

                Flickable {
                    id: tracksFlick
                    visible: theater.drawerTab === 0
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    contentHeight: trCol.implicitHeight
                    boundsBehavior: Flickable.StopAtBounds
                    clip: true

                    ScrollBar.vertical: ScrollBar {
                        policy: ScrollBar.AsNeeded
                        width: 6
                    }

                    SmoothScrollBehavior {
                        anchors.fill: parent
                        target: tracksFlick
                        wheelStepPx: 140
                    }

                    Column {
                        id: trCol
                        width: parent.width
                        spacing: 12

                        // Stream Diagnostics Pill
                        GlassPanel {
                            visible: !App.currentPlayback.is_live && (mpv.videoInfo !== "" || App.proxy.activeNode !== "")
                            width: trCol.width
                            height: diagCol.implicitHeight + 18
                            panelRadius: 12
                            lightweight: true

                            Column {
                                id: diagCol
                                anchors.fill: parent
                                anchors.margins: 9
                                spacing: 3
                                Text {
                                    width: parent.width
                                    text: mpv.videoInfo || "Direct Hardware Pipeline"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    font.weight: Font.Bold
                                    color: Theme.text
                                    elide: Text.ElideRight
                                }
                                Text {
                                    width: parent.width
                                    text: (App.proxy.activeNode !== "" ? App.proxy.activeNode : "CDN Direct") +
                                          (App.proxy.throughputMbps > 0.05 ? (" \u2022 " + App.proxy.throughputMbps.toFixed(1) + " Mbps") : "")
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    color: Theme.okGreen
                                    elide: Text.ElideRight
                                }
                            }
                        }

                        // Live TV Now Showing / Up Next EPG Card (F2)
                        GlassPanel {
                            visible: !!App.currentPlayback.is_live && !!(App.liveEpgData && App.liveEpgData.now_showing && App.liveEpgData.now_showing.title)
                            width: trCol.width
                            height: epgCol.implicitHeight + 18
                            panelRadius: 12
                            highlighted: true
                            lightweight: true

                            Column {
                                id: epgCol
                                anchors.fill: parent
                                anchors.margins: 9
                                spacing: 4
                                Text {
                                    text: "ON NOW"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                }
                                Text {
                                    width: parent.width
                                    text: (App.liveEpgData && App.liveEpgData.now_showing && App.liveEpgData.now_showing.title) || ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: Theme.text
                                    elide: Text.ElideRight
                                }
                                Text {
                                    visible: !!(App.liveEpgData && App.liveEpgData.up_next && App.liveEpgData.up_next.title)
                                    width: parent.width
                                    text: "Next: " + ((App.liveEpgData && App.liveEpgData.up_next && App.liveEpgData.up_next.title) || "")
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    color: Theme.muted
                                    elide: Text.ElideRight
                                }
                            }
                        }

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
                                            text: (modelData.title || modelData.quality || ("Stream " + (index + 1))) +
                                                  (modelData.health_status === "dead" ? " (Offline)"
                                                   : (modelData.latency_ms > 0 ? (" \u2022 " + modelData.latency_ms + "ms") : ""))
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            font.weight: ((App.currentPlayback.active_stream_index || 0) === index) ? Font.Bold : Font.Normal
                                            color: modelData.health_status === "dead" ? Theme.dangerRed : Theme.text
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
                                    onClicked: {
                                        mpv.setAudioTrack(modelData.id);
                                        App.prefAudioLang = modelData.lang || "";
                                    }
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
                                    onClicked: {
                                        var disabling = !!modelData.selected;
                                        mpv.setSubtitleTrack(disabling ? 0 : modelData.id);
                                        App.prefSubtitleLang = disabling ? "off" : (modelData.lang || "");
                                    }
                                }
                            }
                        }

                        // Audio & Subtitle Sync Delay Steppers (F4)
                        GlassPanel {
                            visible: !App.currentPlayback.is_live
                            width: trCol.width
                            height: syncCol.implicitHeight + 18
                            panelRadius: 12
                            lightweight: true

                            ColumnLayout {
                                id: syncCol
                                anchors.fill: parent
                                anchors.margins: 9
                                spacing: 8

                                Text {
                                    text: "AV & SUBTITLE TIMING"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.muted
                                }

                                RowLayout {
                                    Layout.fillWidth: true
                                    Text {
                                        Layout.fillWidth: true
                                        text: "Audio " + (mpv.audioDelay >= 0 ? "+" : "") + mpv.audioDelay.toFixed(2) + "s"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.text
                                    }
                                    GoldButton { text: "-0.1"; variant: "glass"; compact: true; onClicked: mpv.setAudioDelay(mpv.audioDelay - 0.1) }
                                    GoldButton { text: "0"; variant: "glass"; compact: true; onClicked: mpv.setAudioDelay(0.0) }
                                    GoldButton { text: "+0.1"; variant: "glass"; compact: true; onClicked: mpv.setAudioDelay(mpv.audioDelay + 0.1) }
                                }

                                RowLayout {
                                    Layout.fillWidth: true
                                    Text {
                                        Layout.fillWidth: true
                                        text: "Sub " + (mpv.subDelay >= 0 ? "+" : "") + mpv.subDelay.toFixed(1) + "s"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.text
                                    }
                                    GoldButton { text: "-0.5"; variant: "glass"; compact: true; onClicked: mpv.setSubDelay(mpv.subDelay - 0.5) }
                                    GoldButton { text: "0"; variant: "glass"; compact: true; onClicked: mpv.setSubDelay(0.0) }
                                    GoldButton { text: "+0.5"; variant: "glass"; compact: true; onClicked: mpv.setSubDelay(mpv.subDelay + 0.5) }
                                }
                            }
                        }
                    }
                }

                // Drawer Tab 1: Series Episodes Switcher (F4)
                ListView {
                    id: drawerEpisodesList
                    visible: theater.drawerTab === 1
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    clip: true
                    spacing: 8
                    boundsBehavior: Flickable.StopAtBounds
                    model: App.currentPlayback.episodes || []

                    ScrollBar.vertical: ScrollBar {
                        policy: ScrollBar.AsNeeded
                        width: 6
                    }

                    delegate: GlassPanel {
                        width: ListView.view.width
                        height: 62
                        panelRadius: 12
                        highlighted: !!(modelData.best_file && modelData.best_file.msg_id === App.currentPlayback.msg_id)
                        RowLayout {
                            anchors.fill: parent
                            anchors.margins: 10
                            spacing: 8
                            Text {
                                text: "S" + (modelData.season || 1) + "E" + (modelData.episode || (index + 1))
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                font.weight: Font.Bold
                                color: Theme.goldBright
                            }
                            Column {
                                Layout.fillWidth: true
                                spacing: 2
                                Text {
                                    width: parent.width
                                    text: modelData.name || ("Episode " + (modelData.episode || (index + 1)))
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: Theme.text
                                    elide: Text.ElideRight
                                }
                                Text {
                                    width: parent.width
                                    text: (modelData.best_file && modelData.best_file.quality_label) || ""
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    color: Theme.muted
                                    elide: Text.ElideRight
                                }
                            }
                            GoldButton {
                                text: (modelData.best_file && modelData.best_file.msg_id === App.currentPlayback.msg_id) ? "Playing" : "Play"
                                variant: (modelData.best_file && modelData.best_file.msg_id === App.currentPlayback.msg_id) ? "gold" : "glass"
                                compact: true
                                onClicked: App.playEpisodeItem(modelData)
                            }
                        }
                    }
                }

                // Drawer Tab 2: Watch Party & Device Handoff (F1)
                ColumnLayout {
                    visible: theater.drawerTab === 2
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    spacing: 10

                    GlassPanel {
                        Layout.fillWidth: true
                        Layout.preferredHeight: partyCtrlCol.implicitHeight + 20
                        panelRadius: 13
                        strong: true
                        highlighted: !!(App.sync && App.sync.partyActive)

                        ColumnLayout {
                            id: partyCtrlCol
                            anchors.fill: parent
                            anchors.margins: 10
                            spacing: 8

                            RowLayout {
                                Layout.fillWidth: true
                                visible: !!(App.sync && App.sync.partyActive)
                                Text {
                                    Layout.fillWidth: true
                                    text: "ROOM " + (App.sync ? App.sync.partyCode : "")
                                    font.family: Theme.fontMono
                                    font.pixelSize: 14
                                    font.weight: Font.Black
                                    color: Theme.goldBright
                                }
                                Text {
                                    text: (App.sync ? App.sync.partyMembers : 1) + " watching"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    color: Theme.okGreen
                                }
                                GoldButton {
                                    text: "Leave"
                                    variant: "glass"
                                    compact: true
                                    onClicked: if (App.sync) App.sync.leaveWatchParty()
                                }
                            }

                            ColumnLayout {
                                Layout.fillWidth: true
                                visible: !(App.sync && App.sync.partyActive)
                                spacing: 8
                                GoldButton {
                                    Layout.fillWidth: true
                                    text: (App.sync && App.sync.partyBusy) ? "Starting Room..." : "Host Watch Party"
                                    iconName: "users"
                                    compact: true
                                    onClicked: {
                                        if (App.sync) {
                                            App.sync.createWatchParty(
                                                App.currentPlayback.title || "Watch Party",
                                                App.currentPlayback.title_id || 0,
                                                App.currentPlayback.raw_stream_url || App.currentPlayback.playback_url || "",
                                                App.currentPlayback.is_live ? "live" : "movie",
                                                Math.round(mpv.position * 1000),
                                                !mpv.paused
                                            );
                                        }
                                    }
                                }
                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 6
                                    TextField {
                                        id: joinPartyCodeInput
                                        Layout.fillWidth: true
                                        Layout.preferredHeight: 34
                                        placeholderText: "6-char room code"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 12
                                        color: Theme.text
                                        placeholderTextColor: Theme.muted
                                        background: Rectangle {
                                            radius: 10
                                            color: Theme.glass
                                            border.width: 1
                                            border.color: Theme.border
                                        }
                                    }
                                    GoldButton {
                                        text: "Join"
                                        variant: "glass"
                                        compact: true
                                        onClicked: if (App.sync) App.sync.joinWatchParty(joinPartyCodeInput.text)
                                    }
                                }
                            }

                            GoldButton {
                                Layout.fillWidth: true
                                text: "Continue on Phone / Web"
                                iconName: "device"
                                variant: "glass"
                                compact: true
                                onClicked: App.sendVideoHandoff(Math.round(mpv.position * 1000))
                            }
                        }
                    }

                    ListView {
                        visible: !!(App.sync && App.sync.partyActive)
                        Layout.fillWidth: true
                        Layout.fillHeight: true
                        clip: true
                        spacing: 6
                        model: App.sync ? App.sync.partyChat : []
                        delegate: Rectangle {
                            width: ListView.view.width
                            height: chatTxt.implicitHeight + 12
                            radius: 10
                            color: Theme.glass
                            Text {
                                id: chatTxt
                                anchors.fill: parent
                                anchors.margins: 6
                                text: "<b>" + (modelData.sender_name || "Guest") + ":</b> " + (modelData.message || "")
                                textFormat: Text.RichText
                                wrapMode: Text.WordWrap
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                color: Theme.text
                            }
                        }
                    }

                    RowLayout {
                        visible: !!(App.sync && App.sync.partyActive)
                        Layout.fillWidth: true
                        spacing: 6
                        TextField {
                            id: partyChatInput
                            Layout.fillWidth: true
                            Layout.preferredHeight: 34
                            placeholderText: "Message room..."
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: Theme.text
                            placeholderTextColor: Theme.muted
                            background: Rectangle {
                                radius: 10
                                color: Theme.glass
                                border.width: 1
                                border.color: Theme.border
                            }
                            onAccepted: {
                                if (App.sync && text.trim().length > 0) {
                                    App.sync.sendPartyChat(text);
                                    text = "";
                                }
                            }
                        }
                        GoldButton {
                            text: "Send"
                            compact: true
                            onClicked: {
                                if (App.sync && partyChatInput.text.trim().length > 0) {
                                    App.sync.sendPartyChat(partyChatInput.text);
                                    partyChatInput.text = "";
                                }
                            }
                        }
                    }
                }

                ListView {
                    id: savedDrawerList
                    visible: theater.drawerTab === 3
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    clip: true
                    spacing: 10
                    boundsBehavior: Flickable.StopAtBounds
                    model: App.downloads.items

                    ScrollBar.vertical: ScrollBar {
                        policy: ScrollBar.AsNeeded
                        width: 6
                    }

                    SmoothScrollBehavior {
                        anchors.fill: parent
                        target: savedDrawerList
                        wheelStepPx: 140
                    }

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
                                implicitHeight: 5
                                Layout.preferredHeight: 5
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
                                    text: "Play"
                                    iconName: "play"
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
