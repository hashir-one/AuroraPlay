import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

Item {
    id: stage
    property var controller: App.music
    property int activeTab: 0 // 0=Lyrics, 1=Queue, 2=EQ & Audio
    signal openArtistRequested(string artistId)
    signal openAlbumRequested(string albumId)

    readonly property var track: controller ? controller.currentTrack : ({})
    readonly property string songId: controller ? controller.currentSongId : ""
    readonly property bool isOffline: controller && songId ? controller.isSongDownloaded(songId) : false
    readonly property bool isDownloading: controller && songId ? controller.isSongDownloading(songId) : false
    property bool saveQueueFormOpen: false
    property bool showRemainingTime: false

    // Absorb background clicks & wheel events while Stage is visible
    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.AllButtons
        onWheel: function(w) { w.accepted = true; }
    }

    // Translucent Backdrop matching Light Frosted Pearl / Dark Smoked Obsidian
    Rectangle {
        anchors.fill: parent
        color: Theme.dark ? Qt.rgba(0.03, 0.035, 0.055, 0.96) : Qt.rgba(0.957, 0.945, 0.918, 0.97)
    }

    // Ambient Blurred Cover Color Bloom
    Image {
        anchors.fill: parent
        source: track.cover ? App.thumbSource(track.cover) : ""
        fillMode: Image.PreserveAspectCrop
        asynchronous: true
        opacity: status === Image.Ready ? (Theme.dark ? 0.14 : 0.09) : 0.0
        Behavior on opacity { NumberAnimation { duration: 400 } }
    }

    Rectangle {
        anchors.fill: parent
        gradient: Gradient {
            GradientStop { position: 0.0; color: Theme.dark ? Qt.rgba(0.05, 0.06, 0.09, 0.72) : Qt.rgba(0.98, 0.97, 0.94, 0.76) }
            GradientStop { position: 1.0; color: Theme.dark ? Qt.rgba(0.02, 0.025, 0.04, 0.94) : Qt.rgba(0.95, 0.935, 0.90, 0.92) }
        }
    }

    ColumnLayout {
        anchors.fill: parent
        anchors.margins: 24
        spacing: 16

        // Top Stage Header
        RowLayout {
            Layout.fillWidth: true
            spacing: 12

            Rectangle {
                height: 26
                width: stagePillTxt.implicitWidth + 22
                radius: 13
                color: Qt.rgba(0.83, 0.69, 0.22, Theme.dark ? 0.18 : 0.14)
                border.width: 1
                border.color: Theme.borderGold
                Text {
                    id: stagePillTxt
                    anchors.centerIn: parent
                    text: ((controller && controller.playContextLabel) ? controller.playContextLabel.toUpperCase() : "AURORA MUSIC STAGE") + " \u2022 " + (stage.isOffline ? "OFFLINE FLAC/AAC" : (controller && controller.preferProxy ? "GO PROXY TUNNEL" : (controller ? controller.bitrate.toUpperCase() : "320KBPS")))
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    font.letterSpacing: 0.7
                    color: Theme.goldBright
                }
            }

            Rectangle {
                visible: controller && controller.eqEnabled
                height: 24
                width: eqActiveTxt.implicitWidth + 18
                radius: 12
                color: (controller && controller.deepBassActive)
                       ? Qt.rgba(0.83, 0.69, 0.22, Theme.dark ? 0.25 : 0.22)
                       : Theme.okBg
                border.width: 1
                border.color: (controller && controller.deepBassActive) ? Theme.goldBright : Theme.okGreen
                Text {
                    id: eqActiveTxt
                    anchors.centerIn: parent
                    text: (controller && controller.deepBassActive) ? "AURORA DEEP BASS" : ("EQ: " + (controller ? controller.eqPreset : ""))
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    color: (controller && controller.deepBassActive) ? Theme.goldBright : Theme.okGreen
                }
                MouseArea {
                    anchors.fill: parent
                    cursorShape: Qt.PointingHandCursor
                    onClicked: controller.toggleDeepBass()
                }
            }

            Item { Layout.fillWidth: true }

            GoldButton {
                text: "\u25BE Minimize"
                variant: "glass"
                compact: true
                onClicked: controller.expandedStage = false
            }
        }

        // Main Split Content
        RowLayout {
            Layout.fillWidth: true
            Layout.fillHeight: true
            spacing: 24

            // Left Column: Artwork + Track Metadata + Full Transport
            GlassPanel {
                Layout.preferredWidth: Math.min(430, Math.max(320, stage.width * 0.37))
                Layout.fillHeight: true
                panelRadius: 24
                strong: true
                accentRim: true

                ColumnLayout {
                    anchors.fill: parent
                    anchors.margins: 22
                    spacing: 14

                    // Square Artwork Showcase
                    Item {
                        Layout.alignment: Qt.AlignHCenter
                        readonly property real artSize: Math.min(290, parent.width - 12, Math.max(170, stage.height * 0.36))
                        Layout.preferredWidth: artSize
                        Layout.preferredHeight: artSize

                        Rectangle {
                            anchors.fill: parent
                            radius: 22
                            clip: true
                            color: Theme.glassStrong
                            border.width: 1
                            border.color: Theme.borderGold

                            Rectangle {
                                anchors.fill: parent
                                visible: stageCover.status !== Image.Ready
                                gradient: Gradient {
                                    GradientStop { position: 0.0; color: "#2A2110" }
                                    GradientStop { position: 1.0; color: "#0D0F16" }
                                }
                                Text {
                                    anchors.centerIn: parent
                                    text: "\u266B"
                                    font.pixelSize: 64
                                    color: Theme.goldBright
                                }
                            }

                            Image {
                                id: stageCover
                                anchors.fill: parent
                                source: track.cover ? App.thumbSource(track.cover) : ""
                                fillMode: Image.PreserveAspectCrop
                                asynchronous: true
                                smooth: true
                            }

                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onDoubleClicked: {
                                    if (controller && stage.songId) {
                                        controller.toggleLike(track);
                                    }
                                }
                            }
                        }
                    }

                    // Track Name & Metadata
                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 4

                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 8

                            Text {
                                Layout.fillWidth: true
                                text: track.name || "Nothing Playing"
                                font.family: Theme.fontSans
                                font.pixelSize: 20
                                font.weight: Font.Black
                                color: Theme.text
                                elide: Text.ElideRight
                            }

                            Rectangle {
                                width: 34
                                height: 34
                                radius: 17
                                color: stLikeMouse.containsMouse ? Theme.glassHover : Theme.glass
                                border.width: 1
                                border.color: (controller && controller.isCurrentLiked) ? Theme.borderGold : Theme.borderSoft
                                Text {
                                    anchors.centerIn: parent
                                    text: (controller && controller.isCurrentLiked) ? "\u2665" : "\u2661"
                                    font.pixelSize: 16
                                    color: (controller && controller.isCurrentLiked) ? Theme.gold : Theme.textSub
                                }
                                MouseArea {
                                    id: stLikeMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: controller.toggleLike(track)
                                }
                            }
                        }

                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 6

                            Text {
                                text: track.artist || ""
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.DemiBold
                                color: stArtistHover.containsMouse && !!track.primary_artist_id ? Theme.goldBright : Theme.textSub
                                elide: Text.ElideRight
                                Layout.maximumWidth: parent.width * 0.55

                                MouseArea {
                                    id: stArtistHover
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: !!track.primary_artist_id ? Qt.PointingHandCursor : Qt.ArrowCursor
                                    onClicked: {
                                        if (track.primary_artist_id) {
                                            controller.expandedStage = false;
                                            stage.openArtistRequested(track.primary_artist_id);
                                        }
                                    }
                                }
                            }

                            Text {
                                visible: !!track.album_name
                                text: "\u2022"
                                color: Theme.muted
                                font.pixelSize: 12
                            }

                            Text {
                                visible: !!track.album_name
                                Layout.fillWidth: true
                                text: track.album_name || ""
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                color: stAlbumHover.containsMouse && !!track.album_id ? Theme.goldBright : Theme.muted
                                elide: Text.ElideRight

                                MouseArea {
                                    id: stAlbumHover
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: !!track.album_id ? Qt.PointingHandCursor : Qt.ArrowCursor
                                    onClicked: {
                                        if (track.album_id) {
                                            controller.expandedStage = false;
                                            stage.openAlbumRequested(track.album_id);
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Full Interactive Scrubber
                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 4

                        Item {
                            id: stageScrub
                            Layout.fillWidth: true
                            Layout.preferredHeight: 18

                            readonly property real ratio: {
                                if (stageScrubMouse.pressed && width > 0) {
                                    return Math.max(0.0, Math.min(1.0, stageScrubMouse.mouseX / width));
                                }
                                return controller ? controller.progressRatio : 0.0;
                            }

                            Rectangle {
                                anchors.verticalCenter: parent.verticalCenter
                                anchors.left: parent.left
                                anchors.right: parent.right
                                height: 6
                                radius: 3
                                color: Theme.borderSoft

                                Rectangle {
                                    width: Math.max(0, Math.min(parent.width, parent.width * stageScrub.ratio))
                                    height: parent.height
                                    radius: 3
                                    gradient: Gradient {
                                        orientation: Gradient.Horizontal
                                        GradientStop { position: 0.0; color: Theme.ctaStart }
                                        GradientStop { position: 1.0; color: Theme.ctaEnd }
                                    }
                                }
                            }

                            Rectangle {
                                width: 14
                                height: 14
                                radius: 7
                                anchors.verticalCenter: parent.verticalCenter
                                x: Math.max(0, Math.min(parent.width - width, parent.width * stageScrub.ratio - width / 2))
                                color: Theme.ctaStart
                                border.width: 2
                                border.color: Theme.ctaInk
                            }

                            MouseArea {
                                id: stageScrubMouse
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onReleased: function(mouse) {
                                    if (controller && controller.duration > 0.5 && stageScrub.width > 0) {
                                        controller.seekAbsolute(controller.duration * Math.max(0.0, Math.min(1.0, mouse.x / stageScrub.width)));
                                    }
                                }
                            }
                        }

                        RowLayout {
                            Layout.fillWidth: true
                            Text {
                                text: controller ? controller.formatDuration(controller.position) : "0:00"
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                color: Theme.muted
                            }
                            Item { Layout.fillWidth: true }
                            Text {
                                text: {
                                    if (!controller) return "0:00";
                                    if (stage.showRemainingTime && controller.duration > 0) {
                                        return "-" + controller.formatDuration(Math.max(0, controller.duration - controller.position));
                                    }
                                    return controller.formatDuration(controller.duration);
                                }
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                color: durToggleHover.containsMouse ? Theme.goldBright : Theme.muted
                                MouseArea {
                                    id: durToggleHover
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: stage.showRemainingTime = !stage.showRemainingTime
                                }
                            }
                        }
                    }

                    // Big Transport Row
                    RowLayout {
                        Layout.alignment: Qt.AlignHCenter
                        spacing: 14

                        GoldButton {
                            text: "Shuffle"
                            variant: (controller && controller.shuffle) ? "gold" : "glass"
                            compact: true
                            onClicked: controller.shuffle = !controller.shuffle
                        }

                        Rectangle {
                            width: 40
                            height: 40
                            radius: 20
                            color: stPrevMouse.containsMouse ? Theme.glassHover : Theme.glass
                            border.width: 1
                            border.color: Theme.borderSoft
                            Canvas {
                                id: stPrevCv
                                anchors.centerIn: parent
                                width: 16
                                height: 16
                                Connections {
                                    target: Theme
                                    function onDarkChanged() { stPrevCv.requestPaint(); }
                                }
                                onPaint: {
                                    var ctx = getContext("2d");
                                    ctx.clearRect(0, 0, width, height);
                                    ctx.fillStyle = Theme.text;
                                    ctx.fillRect(2, 3, 2.2, 10);
                                    ctx.beginPath();
                                    ctx.moveTo(13.5, 3);
                                    ctx.lineTo(5.8, 8);
                                    ctx.lineTo(13.5, 13);
                                    ctx.closePath();
                                    ctx.fill();
                                }
                            }
                            MouseArea {
                                id: stPrevMouse
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: controller.previousTrack()
                            }
                        }

                        Rectangle {
                            width: 56
                            height: 56
                            radius: 28
                            scale: stPlayMouse.pressed ? 0.94 : (stPlayMouse.containsMouse ? 1.05 : 1.0)
                            Behavior on scale { NumberAnimation { duration: 110; easing.type: Easing.OutCubic } }
                            gradient: Gradient {
                                GradientStop { position: 0.0; color: Theme.ctaStart }
                                GradientStop { position: 0.5; color: Theme.ctaMid }
                                GradientStop { position: 1.0; color: Theme.ctaEnd }
                            }
                            border.width: 1
                            border.color: Theme.specular

                            BusyIndicator {
                                anchors.centerIn: parent
                                width: 24
                                height: 24
                                running: controller && controller.buffering
                                visible: running
                            }

                            PlayPauseIcon {
                                anchors.centerIn: parent
                                visible: !controller || !controller.buffering
                                iconSize: 22
                                paused: !controller || !controller.playing
                                color: Theme.ctaInk
                            }

                            MouseArea {
                                id: stPlayMouse
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: controller.togglePlayPause()
                            }
                        }

                        Rectangle {
                            width: 40
                            height: 40
                            radius: 20
                            color: stNextMouse.containsMouse ? Theme.glassHover : Theme.glass
                            border.width: 1
                            border.color: Theme.borderSoft
                            Canvas {
                                id: stNextCv
                                anchors.centerIn: parent
                                width: 16
                                height: 16
                                Connections {
                                    target: Theme
                                    function onDarkChanged() { stNextCv.requestPaint(); }
                                }
                                onPaint: {
                                    var ctx = getContext("2d");
                                    ctx.clearRect(0, 0, width, height);
                                    ctx.fillStyle = Theme.text;
                                    ctx.fillRect(11.8, 3, 2.2, 10);
                                    ctx.beginPath();
                                    ctx.moveTo(2.5, 3);
                                    ctx.lineTo(10.2, 8);
                                    ctx.lineTo(2.5, 13);
                                    ctx.closePath();
                                    ctx.fill();
                                }
                            }
                            MouseArea {
                                id: stNextMouse
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: controller.nextTrack(false)
                            }
                        }

                        GoldButton {
                            text: controller && controller.repeatMode === "one" ? "Rep 1" : (controller && controller.repeatMode === "all" ? "Rep All" : "Repeat")
                            variant: (controller && controller.repeatMode !== "off") ? "gold" : "glass"
                            compact: true
                            onClicked: controller.cycleRepeatMode()
                        }
                    }

                    // Bottom Action Strip: Offline Download, Radio, Volume
                    RowLayout {
                        Layout.fillWidth: true
                        spacing: 8

                        GoldButton {
                            text: stage.isOffline ? "\u2713 Offline" : (stage.isDownloading ? "Saving..." : "\u2193 Offline")
                            variant: stage.isOffline ? "glass" : "glass"
                            compact: true
                            onClicked: {
                                if (stage.isOffline) controller.removeOfflineSong(stage.songId);
                                else controller.downloadSongOffline(track);
                            }
                        }

                        GoldButton {
                            text: "\u2609 Radio"
                            variant: "glass"
                            compact: true
                            onClicked: controller.startRadioFromSong(track)
                        }

                        GoldButton {
                            text: "Deep Bass"
                            variant: (controller && controller.deepBassActive) ? "gold" : "glass"
                            compact: true
                            onClicked: controller.toggleDeepBass()
                        }

                        Item { Layout.fillWidth: true }

                        Text {
                            text: Math.round(controller ? controller.volume : 100) + "%"
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            color: Theme.muted
                        }

                        Item {
                            id: stageVolTrack
                            Layout.preferredWidth: 84
                            Layout.preferredHeight: 18
                            readonly property real vr: controller ? Math.max(0.0, Math.min(1.0, controller.volume / 150.0)) : 0.6
                            Rectangle {
                                anchors.verticalCenter: parent.verticalCenter
                                anchors.left: parent.left
                                anchors.right: parent.right
                                height: 5
                                radius: 2.5
                                color: Theme.borderSoft
                                Rectangle {
                                    width: parent.width * stageVolTrack.vr
                                    height: parent.height
                                    radius: 2.5
                                    color: Theme.gold
                                }
                            }
                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onPositionChanged: function(m) {
                                    if (pressed && controller && stageVolTrack.width > 0) {
                                        controller.volume = Math.max(0.0, Math.min(150.0, (m.x / stageVolTrack.width) * 150.0));
                                    }
                                }
                                onPressed: function(m) {
                                    if (controller && stageVolTrack.width > 0) {
                                        controller.volume = Math.max(0.0, Math.min(150.0, (m.x / stageVolTrack.width) * 150.0));
                                    }
                                }
                            }
                        }
                    }

                    Item { Layout.fillHeight: true }
                }
            }

            // Right Column: Tabbed Lyrics / Queue / 10-Band EQ & Audio
            GlassPanel {
                Layout.fillWidth: true
                Layout.fillHeight: true
                panelRadius: 24
                strong: true

                ColumnLayout {
                    anchors.fill: parent
                    anchors.margins: 20
                    spacing: 14

                    // Segmented Tab Row
                    RowLayout {
                        Layout.fillWidth: true
                        spacing: 8

                        Repeater {
                            model: [
                                { idx: 0, label: "Synced Lyrics" },
                                { idx: 1, label: "Up Next Queue (" + (controller ? controller.queue.length : 0) + ")" },
                                { idx: 2, label: "10-Band EQ & Audio" }
                            ]
                            delegate: GoldButton {
                                text: modelData.label
                                variant: stage.activeTab === modelData.idx ? "gold" : "glass"
                                compact: true
                                onClicked: stage.activeTab = modelData.idx
                            }
                        }

                        Item { Layout.fillWidth: true }
                    }

                    // TAB 0: SYNCED LYRICS
                    Item {
                        visible: stage.activeTab === 0
                        Layout.fillWidth: true
                        Layout.fillHeight: true

                        ColumnLayout {
                            anchors.fill: parent
                            spacing: 10

                            BusyIndicator {
                                visible: controller && controller.lyricsLoading
                                running: visible
                                Layout.alignment: Qt.AlignHCenter
                            }

                            ListView {
                                id: lyricsList
                                visible: !controller.lyricsLoading && controller.lyricsSynced && controller.lyricsLines.length > 0
                                Layout.fillWidth: true
                                Layout.fillHeight: true
                                clip: true
                                spacing: 8
                                model: controller ? controller.lyricsLines : []

                                readonly property int currentIdx: controller ? controller.activeLyricIndex : -1
                                onCurrentIdxChanged: {
                                    if (currentIdx >= 0 && currentIdx < count && !moving) {
                                        positionViewAtIndex(currentIdx, ListView.Center);
                                    }
                                }

                                delegate: Rectangle {
                                    width: ListView.view.width - 8
                                    height: lyricTxt.implicitHeight + 16
                                    radius: 12
                                    readonly property bool isCue: index === lyricsList.currentIdx
                                    color: isCue
                                           ? Qt.rgba(0.83, 0.69, 0.22, Theme.dark ? 0.18 : 0.15)
                                           : (cueHover.containsMouse ? Theme.glassHover : "transparent")
                                    border.width: isCue ? 1 : 0
                                    border.color: Theme.borderGold

                                    Text {
                                        id: lyricTxt
                                        anchors.left: parent.left
                                        anchors.right: parent.right
                                        anchors.verticalCenter: parent.verticalCenter
                                        anchors.leftMargin: 16
                                        anchors.rightMargin: 16
                                        text: modelData.text || ""
                                        font.family: Theme.fontSans
                                        font.pixelSize: isCue ? 20 : 16
                                        font.weight: isCue ? Font.Black : Font.DemiBold
                                        color: isCue ? Theme.goldBright : Theme.textSub
                                        opacity: isCue ? 1.0 : 0.72
                                        wrapMode: Text.WordWrap
                                        Behavior on font.pixelSize { NumberAnimation { duration: 150 } }
                                    }

                                    MouseArea {
                                        id: cueHover
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            if (modelData.time_ms !== undefined) {
                                                controller.seekAbsolute(modelData.time_ms / 1000.0);
                                            }
                                        }
                                    }
                                }
                            }

                            ScrollView {
                                visible: !controller.lyricsLoading && !controller.lyricsSynced && !!controller.lyricsPlain
                                Layout.fillWidth: true
                                Layout.fillHeight: true
                                clip: true

                                Text {
                                    width: parent.width - 16
                                    text: controller ? controller.lyricsPlain : ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 16
                                    lineHeight: 1.45
                                    color: Theme.textSub
                                    wrapMode: Text.WordWrap
                                }
                            }

                            ColumnLayout {
                                visible: !controller.lyricsLoading && !controller.lyricsSynced && !controller.lyricsPlain
                                Layout.alignment: Qt.AlignCenter
                                spacing: 10
                                Text {
                                    Layout.alignment: Qt.AlignHCenter
                                    text: "No synced lyrics found for this track yet."
                                    font.family: Theme.fontSans
                                    font.pixelSize: 14
                                    color: Theme.muted
                                }
                                GoldButton {
                                    Layout.alignment: Qt.AlignHCenter
                                    text: "\u21BB Refresh Lyrics"
                                    variant: "glass"
                                    compact: true
                                    onClicked: controller.fetchLyricsForCurrent(true)
                                }
                            }

                            Text {
                                visible: !!(controller && controller.lyricsSource)
                                text: "Lyrics source: " + (controller ? controller.lyricsSource.toUpperCase() : "") + " \u2022 Click any line to jump"
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                color: Theme.muted
                            }
                        }
                    }

                    // TAB 1: UP NEXT QUEUE
                    Item {
                        visible: stage.activeTab === 1
                        Layout.fillWidth: true
                        Layout.fillHeight: true

                        ColumnLayout {
                            anchors.fill: parent
                            spacing: 10

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 8
                                GoldButton {
                                    text: "+ Save Queue Playlist"
                                    variant: "glass"
                                    compact: true
                                    onClicked: {
                                        stage.saveQueueFormOpen = !stage.saveQueueFormOpen;
                                        if (stage.saveQueueFormOpen) queuePlNameInput.forceActiveFocus();
                                    }
                                }
                                GoldButton {
                                    text: "Start Radio"
                                    variant: "glass"
                                    compact: true
                                    enabledBtn: controller && controller.hasTrack
                                    onClicked: controller.startRadioFromSong(track)
                                }
                                GoldButton {
                                    text: (controller && controller.autoplayRadio) ? "Auto Radio ON" : "Auto Radio OFF"
                                    variant: (controller && controller.autoplayRadio) ? "gold" : "glass"
                                    compact: true
                                    onClicked: controller.setAutoplayRadio(!controller.autoplayRadio)
                                }
                                Item { Layout.fillWidth: true }
                                GoldButton {
                                    text: "Clear Queue"
                                    variant: "danger"
                                    compact: true
                                    onClicked: controller.clearQueue()
                                }
                            }

                            RowLayout {
                                visible: stage.saveQueueFormOpen
                                Layout.fillWidth: true
                                spacing: 8

                                TextField {
                                    id: queuePlNameInput
                                    Layout.fillWidth: true
                                    placeholderText: "Playlist name..."
                                    color: Theme.text
                                    font.family: Theme.fontSans
                                    font.pixelSize: 13
                                    background: Rectangle {
                                        radius: 10
                                        color: Theme.glass
                                        border.width: 1
                                        border.color: Theme.borderGold
                                    }
                                    onAccepted: {
                                        if (text.trim().length > 0) {
                                            controller.saveQueueAsPlaylist(text.trim());
                                            text = "";
                                            stage.saveQueueFormOpen = false;
                                        }
                                    }
                                }

                                GoldButton {
                                    text: "Save"
                                    variant: "gold"
                                    compact: true
                                    onClicked: {
                                        if (queuePlNameInput.text.trim().length > 0) {
                                            controller.saveQueueAsPlaylist(queuePlNameInput.text.trim());
                                            queuePlNameInput.text = "";
                                            stage.saveQueueFormOpen = false;
                                        }
                                    }
                                }
                            }

                            ListView {
                                Layout.fillWidth: true
                                Layout.fillHeight: true
                                clip: true
                                spacing: 6
                                model: controller ? controller.queue : []

                                delegate: Rectangle {
                                    width: ListView.view.width
                                    height: 54
                                    radius: 12
                                    readonly property bool isCurrent: index === (controller ? controller.queueIndex : -1)
                                    color: isCurrent
                                           ? Qt.rgba(0.83, 0.69, 0.22, Theme.dark ? 0.18 : 0.14)
                                           : (qItemHover.containsMouse ? Theme.glassHover : Theme.glass)
                                    border.width: 1
                                    border.color: isCurrent ? Theme.borderGold : Theme.borderSoft

                                    MouseArea {
                                        id: qItemHover
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: controller.playQueueIndex(index)
                                    }

                                    RowLayout {
                                        anchors.fill: parent
                                        anchors.leftMargin: 10
                                        anchors.rightMargin: 10
                                        spacing: 10

                                        Text {
                                            text: isCurrent ? "\u25B6" : String(index + 1)
                                            font.family: Theme.fontMono
                                            font.pixelSize: 11
                                            font.weight: Font.Bold
                                            color: isCurrent ? Theme.goldBright : Theme.muted
                                            Layout.preferredWidth: 22
                                            horizontalAlignment: Text.AlignHCenter
                                        }

                                        Rectangle {
                                            width: 36
                                            height: 36
                                            radius: 8
                                            clip: true
                                            color: Theme.glassStrong
                                            Image {
                                                anchors.fill: parent
                                                source: modelData.cover ? App.thumbSource(modelData.cover) : ""
                                                fillMode: Image.PreserveAspectCrop
                                                asynchronous: true
                                            }
                                        }

                                        ColumnLayout {
                                            Layout.fillWidth: true
                                            spacing: 1
                                            Text {
                                                Layout.fillWidth: true
                                                text: modelData.name || ""
                                                font.family: Theme.fontSans
                                                font.pixelSize: 13
                                                font.weight: isCurrent ? Font.Bold : Font.Medium
                                                color: isCurrent ? Theme.goldBright : Theme.text
                                                elide: Text.ElideRight
                                            }
                                            Text {
                                                Layout.fillWidth: true
                                                text: (modelData.artist || "") + ((modelData.reason && index > (controller ? controller.queueIndex : -1)) ? (" \u2022 " + modelData.reason) : "")
                                                font.family: Theme.fontSans
                                                font.pixelSize: 11
                                                color: (modelData.reason && index > (controller ? controller.queueIndex : -1)) ? Theme.gold : Theme.textSub
                                                elide: Text.ElideRight
                                            }
                                        }

                                        GoldButton {
                                            visible: index > 0
                                            text: "\u25B2"
                                            variant: "glass"
                                            compact: true
                                            onClicked: controller.moveQueueItem(index, index - 1)
                                        }
                                        GoldButton {
                                            visible: index + 1 < (controller ? controller.queue.length : 0)
                                            text: "\u25BC"
                                            variant: "glass"
                                            compact: true
                                            onClicked: controller.moveQueueItem(index, index + 1)
                                        }
                                        GoldButton {
                                            text: "\u2715"
                                            variant: "glass"
                                            compact: true
                                            onClicked: controller.removeFromQueue(index)
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // TAB 2: 10-BAND EQUALIZER & AUDIO SETTINGS
                    Item {
                        visible: stage.activeTab === 2
                        Layout.fillWidth: true
                        Layout.fillHeight: true

                        ScrollView {
                            id: eqScroll
                            anchors.fill: parent
                            clip: true
                            contentWidth: availableWidth

                            ColumnLayout {
                                width: Math.max(320, eqScroll.availableWidth - 8)
                                spacing: 18

                                // Aurora Deep Bass Mode Highlight Card
                                GlassPanel {
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 74
                                    panelRadius: 16
                                    accentRim: !!(controller && controller.deepBassActive)
                                    highlighted: !!(controller && controller.deepBassActive)
                                    lightweight: true

                                    RowLayout {
                                        anchors.fill: parent
                                        anchors.margins: 14
                                        spacing: 12
                                        ColumnLayout {
                                            Layout.fillWidth: true
                                            spacing: 2
                                            Text {
                                                text: "Aurora Deep Bass Mode"
                                                font.family: Theme.fontSans
                                                font.pixelSize: 14
                                                font.weight: Font.Black
                                                color: (controller && controller.deepBassActive) ? Theme.goldBright : Theme.text
                                            }
                                            Text {
                                                text: "+6 dB sub-bass shelf \u2022 vocal presence curve \u2022 auto peak limiter (B)"
                                                font.family: Theme.fontSans
                                                font.pixelSize: 11
                                                color: Theme.textSub
                                                elide: Text.ElideRight
                                                Layout.fillWidth: true
                                            }
                                        }
                                        GoldButton {
                                            text: (controller && controller.deepBassActive) ? "Deep Bass ON" : "Enable Deep Bass"
                                            variant: (controller && controller.deepBassActive) ? "gold" : "glass"
                                            compact: true
                                            onClicked: controller.toggleDeepBass()
                                        }
                                    }
                                }

                                // Master EQ Switch & Presets
                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 12
                                    Text {
                                        text: "10-Band Native libmpv Equalizer"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 15
                                        font.weight: Font.Bold
                                        color: Theme.text
                                    }
                                    Item { Layout.fillWidth: true }
                                    GoldButton {
                                        text: controller && controller.eqEnabled ? "EQ Active" : "Enable EQ"
                                        variant: controller && controller.eqEnabled ? "gold" : "glass"
                                        compact: true
                                        onClicked: controller.eqEnabled = !controller.eqEnabled
                                    }
                                }

                                Flow {
                                    Layout.fillWidth: true
                                    spacing: 8
                                    Repeater {
                                        model: controller ? controller.eqPresetNames : []
                                        delegate: GoldButton {
                                            text: modelData
                                            variant: (controller && controller.eqPreset === modelData) ? "gold" : "glass"
                                            compact: true
                                            onClicked: controller.applyEqPreset(modelData)
                                        }
                                    }
                                }

                                // 10-Band Vertical Gain Rack
                                GlassPanel {
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 210
                                    panelRadius: 16
                                    lightweight: true

                                    RowLayout {
                                        anchors.fill: parent
                                        anchors.margins: 14
                                        spacing: 6

                                        Repeater {
                                            model: ["32", "64", "125", "250", "500", "1k", "2k", "4k", "8k", "16k"]
                                            delegate: ColumnLayout {
                                                Layout.fillWidth: true
                                                Layout.fillHeight: true
                                                spacing: 4

                                                readonly property real gainVal: (controller && controller.eqBands && index < controller.eqBands.length) ? controller.eqBands[index] : 0.0

                                                Text {
                                                    Layout.alignment: Qt.AlignHCenter
                                                    text: (parent.gainVal > 0 ? "+" : "") + parent.gainVal.toFixed(0)
                                                    font.family: Theme.fontMono
                                                    font.pixelSize: 10
                                                    color: (controller && controller.eqEnabled && Math.abs(parent.gainVal) > 0.1) ? Theme.goldBright : Theme.muted
                                                }

                                                Slider {
                                                    id: bandSlider
                                                    Layout.fillHeight: true
                                                    Layout.alignment: Qt.AlignHCenter
                                                    orientation: Qt.Vertical
                                                    from: -12.0
                                                    to: 12.0
                                                    stepSize: 0.5
                                                    value: parent.gainVal
                                                    onMoved: controller.setEqBandGain(index, value)

                                                    background: Rectangle {
                                                        x: bandSlider.leftPadding + bandSlider.availableWidth / 2 - width / 2
                                                        y: bandSlider.topPadding
                                                        width: 5
                                                        height: bandSlider.availableHeight
                                                        radius: 2.5
                                                        color: Theme.borderSoft
                                                        Rectangle {
                                                            y: bandSlider.visualPosition * parent.height
                                                            width: parent.width
                                                            height: parent.height - y
                                                            radius: 2.5
                                                            color: (controller && controller.eqEnabled) ? Theme.gold : Theme.muted
                                                        }
                                                    }
                                                    handle: Rectangle {
                                                        x: bandSlider.leftPadding + bandSlider.availableWidth / 2 - width / 2
                                                        y: bandSlider.topPadding + bandSlider.visualPosition * (bandSlider.availableHeight - height)
                                                        width: 16
                                                        height: 16
                                                        radius: 8
                                                        color: Theme.ctaStart
                                                        border.width: 2
                                                        border.color: Theme.ctaInk
                                                    }
                                                }

                                                Text {
                                                    Layout.alignment: Qt.AlignHCenter
                                                    text: modelData
                                                    font.family: Theme.fontMono
                                                    font.pixelSize: 10
                                                    color: Theme.textSub
                                                }
                                            }
                                        }
                                    }
                                }

                                // Stream Quality, Speed, Failover Proxy & Sleep Timer
                                GridLayout {
                                    Layout.fillWidth: true
                                    columns: 2
                                    columnSpacing: 14
                                    rowSpacing: 14

                                    GlassPanel {
                                        Layout.fillWidth: true
                                        Layout.preferredHeight: 92
                                        panelRadius: 14
                                        lightweight: true
                                        ColumnLayout {
                                            anchors.fill: parent
                                            anchors.margins: 12
                                            spacing: 8
                                            Text {
                                                text: "Streaming Bitrate"
                                                font.family: Theme.fontSans
                                                font.pixelSize: 12
                                                font.weight: Font.Bold
                                                color: Theme.textSub
                                            }
                                            RowLayout {
                                                spacing: 6
                                                Repeater {
                                                    model: ["320kbps", "160kbps", "96kbps"]
                                                    delegate: GoldButton {
                                                        text: modelData
                                                        variant: (controller && controller.bitrate === modelData) ? "gold" : "glass"
                                                        compact: true
                                                        onClicked: controller.setBitrate(modelData)
                                                    }
                                                }
                                            }
                                        }
                                    }

                                    GlassPanel {
                                        Layout.fillWidth: true
                                        Layout.preferredHeight: 92
                                        panelRadius: 14
                                        lightweight: true
                                        ColumnLayout {
                                            anchors.fill: parent
                                            anchors.margins: 12
                                            spacing: 8
                                            Text {
                                                text: "Playback Speed"
                                                font.family: Theme.fontSans
                                                font.pixelSize: 12
                                                font.weight: Font.Bold
                                                color: Theme.textSub
                                            }
                                            RowLayout {
                                                spacing: 6
                                                Repeater {
                                                    model: [0.75, 1.0, 1.25, 1.5]
                                                    delegate: GoldButton {
                                                        text: modelData + "x"
                                                        variant: (controller && Math.abs(controller.speed - modelData) < 0.05) ? "gold" : "glass"
                                                        compact: true
                                                        onClicked: controller.setSpeed(modelData)
                                                    }
                                                }
                                            }
                                        }
                                    }

                                    GlassPanel {
                                        Layout.fillWidth: true
                                        Layout.preferredHeight: 112
                                        panelRadius: 14
                                        lightweight: true
                                        ColumnLayout {
                                            anchors.fill: parent
                                            anchors.margins: 12
                                            spacing: 8
                                            Text {
                                                text: "Sleep Timer" + (controller && controller.sleepRemainingSec > 0 ? " (" + controller.formatDuration(controller.sleepRemainingSec) + ")" : "")
                                                font.family: Theme.fontSans
                                                font.pixelSize: 12
                                                font.weight: Font.Bold
                                                color: Theme.textSub
                                            }
                                            Flow {
                                                Layout.fillWidth: true
                                                spacing: 6
                                                Repeater {
                                                    model: [
                                                        { key: "off", label: "Off" },
                                                        { key: "5m", label: "5m" },
                                                        { key: "15m", label: "15m" },
                                                        { key: "30m", label: "30m" },
                                                        { key: "45m", label: "45m" },
                                                        { key: "60m", label: "60m" },
                                                        { key: "track", label: "End of Track" }
                                                    ]
                                                    delegate: GoldButton {
                                                        text: modelData.label
                                                        variant: (controller && controller.sleepTimerMode === modelData.key) ? "gold" : "glass"
                                                        compact: true
                                                        onClicked: controller.setSleepTimer(modelData.key)
                                                    }
                                                }
                                            }
                                        }
                                    }

                                    GlassPanel {
                                        Layout.fillWidth: true
                                        Layout.preferredHeight: 112
                                        panelRadius: 14
                                        lightweight: true
                                        ColumnLayout {
                                            anchors.fill: parent
                                            anchors.margins: 12
                                            spacing: 8
                                            Text {
                                                text: "Stream Routing & Failover"
                                                font.family: Theme.fontSans
                                                font.pixelSize: 12
                                                font.weight: Font.Bold
                                                color: Theme.textSub
                                            }
                                            GoldButton {
                                                text: (controller && controller.preferProxy) ? "Go Range Proxy Primary" : "Direct CDN + Auto-Proxy Failover"
                                                variant: (controller && controller.preferProxy) ? "gold" : "glass"
                                                compact: true
                                                onClicked: controller.setPreferProxy(!controller.preferProxy)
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
