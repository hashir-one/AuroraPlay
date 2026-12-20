import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

Item {
    id: stage
    property var controller: App.music
    // -1 = Centered Cinema Hero Stage + Visualizer (default); 0 = Lyrics, 1 = Queue, 2 = 10-Band EQ & Audio
    property int activeTab: -1
    signal openArtistRequested(string artistId)
    signal openAlbumRequested(string albumId)

    readonly property bool drawerOpen: activeTab >= 0
    readonly property var track: controller ? controller.currentTrack : ({})
    readonly property string songId: controller ? controller.currentSongId : ""
    readonly property bool isOffline: controller && songId ? controller.isSongDownloaded(songId) : false
    readonly property bool isDownloading: controller && songId ? controller.isSongDownloading(songId) : false
    property bool saveQueueFormOpen: false
    property bool showRemainingTime: false

    function toggleDrawer(tabIdx) {
        if (activeTab === tabIdx) {
            activeTab = -1;
        } else {
            activeTab = tabIdx;
        }
    }

    function minimizeStage() {
        activeTab = -1;
        if (controller) controller.expandedStage = false;
    }

    // Absorb background clicks & wheel events while Stage is visible
    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.AllButtons
        onWheel: function(w) { w.accepted = true; }
    }

    // Translucent Backdrop matching Light Frosted Pearl / Dark Smoked Obsidian
    Rectangle {
        anchors.fill: parent
        color: Theme.dark ? Qt.rgba(0.025, 0.03, 0.05, 0.96) : Qt.rgba(0.957, 0.945, 0.918, 0.97)
    }

    // Ambient Cover Wash
    Image {
        anchors.fill: parent
        source: track.cover ? App.thumbSource(track.cover) : ""
        fillMode: Image.PreserveAspectCrop
        asynchronous: true
        opacity: status === Image.Ready ? (Theme.dark ? 0.16 : 0.10) : 0.0
        Behavior on opacity { NumberAnimation { duration: 400 } }
    }

    Rectangle {
        anchors.fill: parent
        gradient: Gradient {
            GradientStop { position: 0.0; color: Theme.dark ? Qt.rgba(0.04, 0.05, 0.08, 0.68) : Qt.rgba(0.98, 0.97, 0.94, 0.72) }
            GradientStop { position: 0.55; color: Theme.dark ? Qt.rgba(0.03, 0.035, 0.06, 0.84) : Qt.rgba(0.96, 0.95, 0.92, 0.85) }
            GradientStop { position: 1.0; color: Theme.dark ? Qt.rgba(0.015, 0.02, 0.035, 0.95) : Qt.rgba(0.94, 0.925, 0.89, 0.94) }
        }
    }

    ColumnLayout {
        anchors.fill: parent
        anchors.margins: 22
        spacing: 14

        // Top 3-Zone Balanced Stage Header
        RowLayout {
            Layout.fillWidth: true
            spacing: 12

            GoldButton {
                text: "Minimize"
                iconName: "chevron_down"
                variant: "glass"
                compact: true
                onClicked: stage.minimizeStage()
            }

            // Centered Interactive Now Playing Context Header
            Item {
                Layout.fillWidth: true
                Layout.preferredHeight: 34

                Column {
                    anchors.centerIn: parent
                    width: Math.min(parent.width, 420)
                    spacing: 1

                    Row {
                        anchors.horizontalCenter: parent.horizontalCenter
                        spacing: 6

                        EqBarsIndicator {
                            anchors.verticalCenter: parent.verticalCenter
                            visible: !!(controller && controller.playing)
                            active: !!(controller && controller.playing)
                            barWidth: 2.4
                            barHeight: 10
                            barSpacing: 1.8
                            barColor: Theme.goldBright
                        }

                        Text {
                            anchors.verticalCenter: parent.verticalCenter
                            text: "NOW PLAYING"
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            font.weight: Font.Bold
                            font.letterSpacing: 1.1
                            color: Theme.goldBright
                        }
                    }

                    Text {
                        width: parent.width
                        horizontalAlignment: Text.AlignHCenter
                        text: (controller && controller.playContextLabel) ? controller.playContextLabel : "Aurora Music Studio"
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        font.weight: Font.DemiBold
                        color: ctxHover.containsMouse ? Theme.goldBright : Theme.textSub
                        elide: Text.ElideRight
                    }
                }

                MouseArea {
                    id: ctxHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: {
                        if (track.album_id) {
                            stage.activeTab = -1;
                            controller.expandedStage = false;
                            stage.openAlbumRequested(track.album_id);
                        } else {
                            stage.toggleDrawer(1);
                        }
                    }
                }
            }

            // Right Status Pills (Explicit RowLayout bounds — zero overflow/collision)
            RowLayout {
                Layout.alignment: Qt.AlignVCenter
                spacing: 8

                Rectangle {
                    id: stageCtxPill
                    readonly property real maxPillW: Math.max(120, stage.width * 0.22)
                    implicitWidth: Math.min(maxPillW, stagePillTxt.implicitWidth + 22)
                    implicitHeight: 26
                    Layout.preferredWidth: implicitWidth
                    Layout.maximumWidth: maxPillW
                    Layout.preferredHeight: 26
                    radius: 13
                    clip: true
                    color: Qt.rgba(0.83, 0.69, 0.22, Theme.dark ? 0.16 : 0.13)
                    border.width: 1
                    border.color: Theme.borderGold
                    Text {
                        id: stagePillTxt
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.leftMargin: 11
                        anchors.rightMargin: 11
                        anchors.verticalCenter: parent.verticalCenter
                        horizontalAlignment: Text.AlignHCenter
                        elide: Text.ElideRight
                        text: stage.isOffline ? "OFFLINE FLAC/AAC" : (controller && controller.preferProxy ? "GO PROXY TUNNEL" : (controller ? controller.bitrate.toUpperCase() : "320KBPS"))
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        font.letterSpacing: 0.6
                        color: Theme.goldBright
                    }
                }

                Rectangle {
                    id: stageEqPill
                    visible: !!(controller && controller.eqEnabled)
                    readonly property real maxEqW: Math.max(130, stage.width * 0.24)
                    implicitWidth: Math.min(maxEqW, eqActiveTxt.implicitWidth + 22)
                    implicitHeight: 26
                    Layout.preferredWidth: implicitWidth
                    Layout.maximumWidth: maxEqW
                    Layout.preferredHeight: 26
                    radius: 13
                    clip: true
                    color: (controller && controller.deepBassActive)
                           ? Qt.rgba(0.83, 0.69, 0.22, Theme.dark ? 0.25 : 0.22)
                           : Theme.okBg
                    border.width: 1
                    border.color: (controller && controller.deepBassActive) ? Theme.goldBright : Theme.okGreen
                    Text {
                        id: eqActiveTxt
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.leftMargin: 11
                        anchors.rightMargin: 11
                        anchors.verticalCenter: parent.verticalCenter
                        horizontalAlignment: Text.AlignHCenter
                        elide: Text.ElideRight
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
                    ToolTip.visible: eqActivePillHover.containsMouse
                    ToolTip.text: "Toggle Aurora Deep Bass Mode (B)"
                    MouseArea {
                        id: eqActivePillHover
                        anchors.fill: parent
                        hoverEnabled: true
                        acceptedButtons: Qt.NoButton
                    }
                }
            }
        }

        // Main Adaptive Workspace: Centered Cinema Hero (activeTab === -1) OR Split Hero + Drawer (activeTab >= 0)
        RowLayout {
            Layout.fillWidth: true
            Layout.fillHeight: true
            spacing: stage.drawerOpen ? 22 : 0

            // Left / Centered Cinema Hero Showcase
            Item {
                id: heroContainer
                Layout.fillWidth: !stage.drawerOpen
                Layout.preferredWidth: stage.drawerOpen ? Math.min(440, Math.max(330, stage.width * 0.39)) : stage.width - 44
                Layout.fillHeight: true

                ColumnLayout {
                    id: heroCol
                    anchors.centerIn: parent
                    width: stage.drawerOpen ? Math.max(300, parent.width - 8) : Math.min(820, parent.width - 32)
                    spacing: stage.drawerOpen ? 11 : 13

                    // Hero Album Art Showcase with Warm Ambient Aura
                    Item {
                        Layout.alignment: Qt.AlignHCenter
                        readonly property real artSize: Math.min(
                            stage.drawerOpen ? 238 : 300,
                            heroCol.width - 16,
                            Math.max(144, stage.height * (stage.drawerOpen ? 0.28 : 0.33))
                        )
                        Layout.preferredWidth: artSize
                        Layout.preferredHeight: artSize
                        implicitWidth: artSize
                        implicitHeight: artSize

                        // Warm Ambient Gold Halo behind Artwork
                        Rectangle {
                            anchors.centerIn: parent
                            width: parent.width + 26
                            height: parent.height + 26
                            radius: 30
                            color: Qt.rgba(0.83, 0.69, 0.22, (controller && controller.playing) ? (Theme.dark ? 0.22 : 0.16) : 0.08)
                            Behavior on color { ColorAnimation { duration: 320 } }
                        }

                        Rectangle {
                            anchors.fill: parent
                            radius: 24
                            clip: true
                            color: Theme.glassStrong
                            border.width: 1.5
                            border.color: (controller && controller.deepBassActive) ? Theme.goldBright : Theme.borderGold

                            Rectangle {
                                anchors.fill: parent
                                visible: stageCover.status !== Image.Ready
                                gradient: Gradient {
                                    GradientStop { position: 0.0; color: "#2A2110" }
                                    GradientStop { position: 1.0; color: "#0D0F16" }
                                }
                                AuroraIcon {
                                    anchors.centerIn: parent
                                    name: "music_note"
                                    iconSize: Math.round(parent.width * 0.28)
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

                            // Floating Live EQ Badge Bottom-Left on Artwork
                            Rectangle {
                                visible: !!(controller && controller.playing)
                                anchors.left: parent.left
                                anchors.bottom: parent.bottom
                                anchors.margins: 10
                                radius: 11
                                height: 22
                                width: covBadgeRow.implicitWidth + 16
                                color: Qt.rgba(0.04, 0.05, 0.08, 0.78)
                                border.width: 1
                                border.color: Theme.borderGold
                                Row {
                                    id: covBadgeRow
                                    anchors.centerIn: parent
                                    spacing: 5
                                    EqBarsIndicator {
                                        anchors.verticalCenter: parent.verticalCenter
                                        active: !!(controller && controller.playing)
                                        barWidth: 2.5
                                        barHeight: 11
                                        barSpacing: 2
                                        barColor: "#FAE39C"
                                    }
                                    Text {
                                        anchors.verticalCenter: parent.verticalCenter
                                        text: (controller && controller.deepBassActive) ? "DEEP BASS" : "LIVE"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 9
                                        font.weight: Font.Bold
                                        color: "#FAE39C"
                                    }
                                }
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

                    // Live 36-Bar Web-Matched Real FFT Spectrum Visualizer
                    GlassPanel {
                        Layout.alignment: Qt.AlignHCenter
                        Layout.preferredWidth: Math.min(stage.drawerOpen ? 340 : 440, heroCol.width - 8)
                        Layout.preferredHeight: stage.drawerOpen ? 64 : 84
                        panelRadius: 16
                        lightweight: true
                        accentRim: !!(controller && (controller.eqEnabled || controller.deepBassActive))

                        EqSpectrumVisualizer {
                            anchors.fill: parent
                            anchors.margins: 10
                            barCount: 36
                            levels: controller ? controller.spectrumBars36 : []
                            eqEnabled: !!(controller && controller.eqEnabled)
                            deepBassActive: !!(controller && controller.deepBassActive)
                            playing: !!(controller && controller.playing)
                        }
                    }

                    // Track Metadata & Quick Like / Add to Playlist Actions
                    ColumnLayout {
                        Layout.alignment: Qt.AlignHCenter
                        Layout.fillWidth: true
                        Layout.maximumWidth: stage.drawerOpen ? 440 : 500
                        spacing: 4

                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 8

                            Text {
                                Layout.fillWidth: true
                                text: track.name || "Nothing Playing"
                                font.family: Theme.fontSans
                                font.pixelSize: stage.drawerOpen ? 19 : 22
                                font.weight: Font.Black
                                color: Theme.text
                                elide: Text.ElideRight
                            }

                            // Like Icon Pill
                            Rectangle {
                                implicitWidth: 36
                                implicitHeight: 36
                                Layout.preferredWidth: 36
                                Layout.preferredHeight: 36
                                radius: 18
                                color: stLikeMouse.containsMouse ? Theme.glassHover : Theme.glass
                                border.width: 1
                                border.color: (controller && controller.isCurrentLiked) ? Theme.borderGold : Theme.borderSoft
                                AuroraIcon {
                                    anchors.centerIn: parent
                                    name: "heart"
                                    filled: !!(controller && controller.isCurrentLiked)
                                    iconSize: 16
                                    color: (controller && controller.isCurrentLiked) ? Theme.gold : Theme.textSub
                                }
                                MouseArea {
                                    id: stLikeMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: controller.toggleLike(track)
                                }
                                ToolTip.visible: stLikeMouse.containsMouse
                                ToolTip.text: (controller && controller.isCurrentLiked) ? "Remove from Liked Songs" : "Save to Liked Songs"
                            }

                            // Inline Add-to-Playlist Trigger & Popover
                            Rectangle {
                                implicitWidth: 36
                                implicitHeight: 36
                                Layout.preferredWidth: 36
                                Layout.preferredHeight: 36
                                radius: 18
                                color: stPlMouse.containsMouse ? Theme.glassHover : Theme.glass
                                border.width: 1
                                border.color: Theme.borderSoft
                                AuroraIcon {
                                    anchors.centerIn: parent
                                    name: "plus"
                                    iconSize: 16
                                    color: stPlMouse.containsMouse ? Theme.goldBright : Theme.textSub
                                }
                                MouseArea {
                                    id: stPlMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: stagePlaylistPopup.open()
                                }
                                ToolTip.visible: stPlMouse.containsMouse
                                ToolTip.text: "Add to Playlist"

                                Popup {
                                    id: stagePlaylistPopup
                                    y: -height - 8
                                    x: -204
                                    width: 240
                                    height: Math.min(260, Math.max(96, (controller ? controller.playlists.length : 0) * 38 + 64))
                                    modal: false
                                    focus: true
                                    padding: 8
                                    background: GlassPanel {
                                        strong: true
                                        accentRim: true
                                        panelRadius: 14
                                    }
                                    contentItem: ColumnLayout {
                                        spacing: 6
                                        Text {
                                            text: "Add to Playlist"
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            font.weight: Font.Bold
                                            color: Theme.goldBright
                                            Layout.leftMargin: 6
                                        }
                                        ListView {
                                            Layout.fillWidth: true
                                            Layout.fillHeight: true
                                            clip: true
                                            model: controller ? controller.playlists : []
                                            delegate: Rectangle {
                                                width: ListView.view.width
                                                height: 34
                                                radius: 9
                                                color: stPlRowHover.containsMouse ? Theme.glassHover : "transparent"
                                                Text {
                                                    anchors.verticalCenter: parent.verticalCenter
                                                    anchors.left: parent.left
                                                    anchors.right: parent.right
                                                    anchors.leftMargin: 10
                                                    anchors.rightMargin: 10
                                                    text: modelData.name || "Playlist"
                                                    font.family: Theme.fontSans
                                                    font.pixelSize: 12
                                                    color: Theme.text
                                                    elide: Text.ElideRight
                                                }
                                                MouseArea {
                                                    id: stPlRowHover
                                                    anchors.fill: parent
                                                    hoverEnabled: true
                                                    cursorShape: Qt.PointingHandCursor
                                                    onClicked: {
                                                        controller.addSongToPlaylist(modelData.id, track);
                                                        stagePlaylistPopup.close();
                                                    }
                                                }
                                            }
                                        }
                                        Text {
                                            visible: !controller || controller.playlists.length === 0
                                            text: "Create a playlist in Library tab"
                                            font.family: Theme.fontSans
                                            font.pixelSize: 11
                                            color: Theme.muted
                                            Layout.alignment: Qt.AlignHCenter
                                        }
                                    }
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
                                Layout.maximumWidth: parent.width * 0.56

                                MouseArea {
                                    id: stArtistHover
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: !!track.primary_artist_id ? Qt.PointingHandCursor : Qt.ArrowCursor
                                    onClicked: {
                                        if (track.primary_artist_id) {
                                            stage.minimizeStage();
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
                                            stage.minimizeStage();
                                            stage.openAlbumRequested(track.album_id);
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Full Interactive Scrubber
                    ColumnLayout {
                        Layout.alignment: Qt.AlignHCenter
                        Layout.fillWidth: true
                        Layout.maximumWidth: stage.drawerOpen ? 440 : 500
                        spacing: 4

                        Item {
                            id: stageScrub
                            Layout.fillWidth: true
                            Layout.preferredHeight: 20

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
                                width: stageScrubMouse.containsMouse || stageScrubMouse.pressed ? 16 : 13
                                height: width
                                radius: width * 0.5
                                Behavior on width { NumberAnimation { duration: 100 } }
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

                    // Symmetrical Circular Transport Row
                    RowLayout {
                        Layout.alignment: Qt.AlignHCenter
                        spacing: 16

                        // Shuffle Circular Pill
                        Rectangle {
                            implicitWidth: 36
                            implicitHeight: 36
                            Layout.preferredWidth: 36
                            Layout.preferredHeight: 36
                            radius: 18
                            color: stShufHover.containsMouse ? Theme.glassHover : (controller && controller.shuffle ? Qt.rgba(0.83, 0.69, 0.22, 0.18) : "transparent")
                            border.width: (controller && controller.shuffle) ? 1 : 0
                            border.color: Theme.borderGold
                            AuroraIcon {
                                anchors.centerIn: parent
                                name: "shuffle"
                                iconSize: 16
                                color: (controller && controller.shuffle) ? Theme.goldBright : Theme.textSub
                            }
                            MouseArea {
                                id: stShufHover
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: controller.shuffle = !controller.shuffle
                            }
                            ToolTip.visible: stShufHover.containsMouse
                            ToolTip.text: (controller && controller.shuffle) ? "Shuffle ON" : "Shuffle OFF"
                        }

                        // Previous Track
                        Rectangle {
                            implicitWidth: 42
                            implicitHeight: 42
                            Layout.preferredWidth: 42
                            Layout.preferredHeight: 42
                            radius: 21
                            color: stPrevMouse.containsMouse ? Theme.glassHover : Theme.glass
                            border.width: 1
                            border.color: Theme.borderSoft
                            AuroraIcon {
                                anchors.centerIn: parent
                                name: "prev"
                                iconSize: 16
                                color: stPrevMouse.containsMouse ? Theme.text : Theme.textSub
                            }
                            MouseArea {
                                id: stPrevMouse
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: controller.previousTrack()
                            }
                        }

                        // Luminous Gold Play/Pause Hero Pill
                        Rectangle {
                            implicitWidth: 58
                            implicitHeight: 58
                            Layout.preferredWidth: 58
                            Layout.preferredHeight: 58
                            radius: 29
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

                        // Next Track
                        Rectangle {
                            implicitWidth: 42
                            implicitHeight: 42
                            Layout.preferredWidth: 42
                            Layout.preferredHeight: 42
                            radius: 21
                            color: stNextMouse.containsMouse ? Theme.glassHover : Theme.glass
                            border.width: 1
                            border.color: Theme.borderSoft
                            AuroraIcon {
                                anchors.centerIn: parent
                                name: "next"
                                iconSize: 16
                                color: stNextMouse.containsMouse ? Theme.text : Theme.textSub
                            }
                            MouseArea {
                                id: stNextMouse
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: controller.nextTrack(false)
                            }
                        }

                        // Repeat Circular Pill
                        Rectangle {
                            implicitWidth: 36
                            implicitHeight: 36
                            Layout.preferredWidth: 36
                            Layout.preferredHeight: 36
                            radius: 18
                            color: stRepHover.containsMouse ? Theme.glassHover : (controller && controller.repeatMode !== "off" ? Qt.rgba(0.83, 0.69, 0.22, 0.18) : "transparent")
                            border.width: (controller && controller.repeatMode !== "off") ? 1 : 0
                            border.color: Theme.borderGold
                            AuroraIcon {
                                anchors.centerIn: parent
                                name: (controller && controller.repeatMode === "one") ? "repeat_one" : "repeat"
                                iconSize: 16
                                color: (controller && controller.repeatMode !== "off") ? Theme.goldBright : Theme.textSub
                            }
                            MouseArea {
                                id: stRepHover
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: controller.cycleRepeatMode()
                            }
                            ToolTip.visible: stRepHover.containsMouse
                            ToolTip.text: (controller && controller.repeatMode === "one") ? "Repeat One" : ((controller && controller.repeatMode === "all") ? "Repeat All" : "Repeat Off")
                        }
                    }

                    // Frosted Utility & On-Demand Panel Dock
                    GlassPanel {
                        Layout.alignment: Qt.AlignHCenter
                        Layout.fillWidth: true
                        Layout.maximumWidth: stage.drawerOpen ? heroCol.width : 800
                        Layout.preferredHeight: utilFlow.implicitHeight + 16
                        panelRadius: 18
                        lightweight: true
                        strong: true

                        Flow {
                            id: utilFlow
                            x: 10
                            y: 8
                            width: Math.max(0, parent.width - 20)
                            spacing: 6

                            GoldButton {
                                text: stage.isOffline ? "Offline" : (stage.isDownloading ? "Saving..." : "Offline")
                                iconName: stage.isOffline ? "check" : "download"
                                variant: stage.isOffline ? "gold" : "glass"
                                compact: true
                                onClicked: {
                                    if (stage.isOffline) controller.removeOfflineSong(stage.songId);
                                    else controller.downloadSongOffline(track);
                                }
                            }

                            GoldButton {
                                text: "Radio"
                                iconName: "radio"
                                variant: "glass"
                                compact: true
                                onClicked: controller.startRadioFromSong(track)
                            }

                            GoldButton {
                                text: "Deep Bass"
                                iconName: "waveform"
                                variant: (controller && controller.deepBassActive) ? "gold" : "glass"
                                compact: true
                                onClicked: controller.toggleDeepBass()
                            }

                            GoldButton {
                                text: "Handoff"
                                iconName: "device"
                                variant: "glass"
                                compact: true
                                onClicked: App.sendMusicHandoff()
                            }

                            // Inline Volume Group
                            Rectangle {
                                height: 34
                                width: volCluster.implicitWidth + 16
                                radius: 11
                                color: Theme.glass
                                border.width: 1
                                border.color: Theme.borderSoft

                                Row {
                                    id: volCluster
                                    anchors.centerIn: parent
                                    spacing: 6

                                    Item {
                                        width: 18
                                        height: 18
                                        anchors.verticalCenter: parent.verticalCenter
                                        AuroraIcon {
                                            anchors.centerIn: parent
                                            name: (controller && (controller.muted || controller.volume <= 0.1)) ? "volume_mute" : "volume"
                                            iconSize: 14
                                            color: volMuteHover.containsMouse ? Theme.goldBright : Theme.textSub
                                        }
                                        MouseArea {
                                            id: volMuteHover
                                            anchors.fill: parent
                                            hoverEnabled: true
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: if (controller) controller.toggleMute()
                                        }
                                    }

                                    Item {
                                        id: stageVolTrack
                                        width: stage.drawerOpen ? 52 : 64
                                        height: 18
                                        anchors.verticalCenter: parent.verticalCenter
                                        readonly property real vr: controller ? Math.max(0.0, Math.min(1.0, controller.volume / 150.0)) : 0.6
                                        Rectangle {
                                            anchors.verticalCenter: parent.verticalCenter
                                            anchors.left: parent.left
                                            anchors.right: parent.right
                                            height: 4
                                            radius: 2
                                            color: Theme.borderSoft
                                            Rectangle {
                                                width: parent.width * stageVolTrack.vr
                                                height: parent.height
                                                radius: 2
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

                                    Text {
                                        anchors.verticalCenter: parent.verticalCenter
                                        text: Math.round(controller ? controller.volume : 100) + "%"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 10
                                        color: Theme.muted
                                    }
                                }
                            }

                            // Hairline Divider when Drawer Toggles Sit Inline (anchor-free wrapper for Flow compatibility)
                            Item {
                                visible: !stage.drawerOpen
                                width: 9
                                height: 34

                                Rectangle {
                                    anchors.centerIn: parent
                                    width: 1
                                    height: 20
                                    color: Theme.borderSoft
                                }
                            }

                            // On-Demand Right Drawer Triggers (hidden when Drawer Header Tabs are already visible on the right)
                            GoldButton {
                                visible: !stage.drawerOpen
                                text: "Lyrics"
                                iconName: "lyrics"
                                variant: "glass"
                                compact: true
                                onClicked: stage.toggleDrawer(0)
                            }

                            GoldButton {
                                visible: !stage.drawerOpen
                                text: "Queue (" + (controller ? controller.queue.length : 0) + ")"
                                iconName: "queue"
                                variant: "glass"
                                compact: true
                                onClicked: stage.toggleDrawer(1)
                            }

                            GoldButton {
                                visible: !stage.drawerOpen
                                text: "EQ & FX"
                                iconName: "sliders"
                                variant: "glass"
                                compact: true
                                onClicked: stage.toggleDrawer(2)
                            }
                        }
                    }
                }
            }

            // Right On-Demand Slide-Out Drawer (Hidden unless Lyrics, Queue, or EQ & FX clicked)
            GlassPanel {
                visible: stage.drawerOpen
                Layout.fillWidth: true
                Layout.fillHeight: true
                panelRadius: 24
                strong: true
                accentRim: true

                ColumnLayout {
                    anchors.fill: parent
                    anchors.margins: 20
                    spacing: 14

                    // Segmented Tab Row + Close Drawer Button
                    RowLayout {
                        Layout.fillWidth: true
                        spacing: 8

                        Repeater {
                            model: [
                                { idx: 0, label: "Synced Lyrics", icon: "lyrics" },
                                { idx: 1, label: "Up Next Queue (" + (controller ? controller.queue.length : 0) + ")", icon: "queue" },
                                { idx: 2, label: "10-Band EQ & Audio", icon: "sliders" }
                            ]
                            delegate: GoldButton {
                                text: modelData.label
                                iconName: modelData.icon
                                variant: stage.activeTab === modelData.idx ? "gold" : "glass"
                                compact: true
                                onClicked: stage.activeTab = modelData.idx
                            }
                        }

                        Item { Layout.fillWidth: true }

                        Rectangle {
                            implicitWidth: 32
                            implicitHeight: 32
                            Layout.preferredWidth: 32
                            Layout.preferredHeight: 32
                            radius: 16
                            color: closeDrawerHover.containsMouse ? Theme.glassHover : Theme.glass
                            border.width: 1
                            border.color: closeDrawerHover.containsMouse ? Theme.borderGold : Theme.borderSoft

                            AuroraIcon {
                                anchors.centerIn: parent
                                name: "close"
                                iconSize: 13
                                color: closeDrawerHover.containsMouse ? Theme.goldBright : Theme.textSub
                            }

                            MouseArea {
                                id: closeDrawerHover
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: stage.activeTab = -1
                            }
                            ToolTip.visible: closeDrawerHover.containsMouse
                            ToolTip.text: "Hide panel (Esc)"
                        }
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
                                        font.pixelSize: isCue ? 21 : 16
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
                                    text: "Refresh Lyrics"
                                    iconName: "refresh"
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

                            Flow {
                                Layout.fillWidth: true
                                spacing: 8
                                GoldButton {
                                    text: "Save Queue Playlist"
                                    iconName: "plus"
                                    variant: "glass"
                                    compact: true
                                    onClicked: {
                                        stage.saveQueueFormOpen = !stage.saveQueueFormOpen;
                                        if (stage.saveQueueFormOpen) queuePlNameInput.forceActiveFocus();
                                    }
                                }
                                GoldButton {
                                    text: "Start Radio"
                                    iconName: "radio"
                                    variant: "glass"
                                    compact: true
                                    enabledBtn: controller && controller.hasTrack
                                    onClicked: controller.startRadioFromSong(track)
                                }
                                GoldButton {
                                    text: (controller && controller.autoplayRadio) ? "Auto Radio ON" : "Auto Radio OFF"
                                    iconName: "sparkles"
                                    variant: (controller && controller.autoplayRadio) ? "gold" : "glass"
                                    compact: true
                                    onClicked: controller.setAutoplayRadio(!controller.autoplayRadio)
                                }
                                GoldButton {
                                    text: "Clear Queue"
                                    iconName: "close"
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
                                    iconName: "check"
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

                                        Item {
                                            implicitWidth: 22
                                            implicitHeight: 22
                                            Layout.preferredWidth: 22
                                            Layout.preferredHeight: 22

                                            EqBarsIndicator {
                                                anchors.centerIn: parent
                                                visible: isCurrent && !!(controller && controller.playing)
                                                active: !!(controller && controller.playing)
                                                barWidth: 2.5
                                                barHeight: 13
                                                barSpacing: 2
                                                barColor: Theme.goldBright
                                            }
                                            AuroraIcon {
                                                anchors.centerIn: parent
                                                visible: isCurrent && !(controller && controller.playing)
                                                name: "pause"
                                                iconSize: 12
                                                color: Theme.goldBright
                                            }
                                            Text {
                                                anchors.centerIn: parent
                                                visible: !isCurrent
                                                text: String(index + 1)
                                                font.family: Theme.fontMono
                                                font.pixelSize: 11
                                                font.weight: Font.Bold
                                                color: Theme.muted
                                            }
                                        }

                                        Rectangle {
                                            implicitWidth: 36
                                            implicitHeight: 36
                                            Layout.preferredWidth: 36
                                            Layout.preferredHeight: 36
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
                                            iconName: "chevron_up"
                                            iconOnly: true
                                            variant: "glass"
                                            compact: true
                                            onClicked: controller.moveQueueItem(index, index - 1)
                                        }
                                        GoldButton {
                                            visible: index + 1 < (controller ? controller.queue.length : 0)
                                            iconName: "chevron_down"
                                            iconOnly: true
                                            variant: "glass"
                                            compact: true
                                            onClicked: controller.moveQueueItem(index, index + 1)
                                        }
                                        GoldButton {
                                            iconName: "close"
                                            iconOnly: true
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
                                spacing: 16

                                // Web-Matched 36-Bar Live FFT Spectrum Strip
                                GlassPanel {
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 92
                                    panelRadius: 16
                                    lightweight: true
                                    accentRim: !!(controller && controller.eqEnabled)

                                    EqSpectrumVisualizer {
                                        anchors.fill: parent
                                        anchors.margins: 10
                                        barCount: 36
                                        levels: controller ? controller.spectrumBars36 : []
                                        eqEnabled: !!(controller && controller.eqEnabled)
                                        deepBassActive: !!(controller && controller.deepBassActive)
                                        playing: !!(controller && controller.playing)
                                    }
                                }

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
                                        AuroraIcon {
                                            name: "waveform"
                                            iconSize: 20
                                            color: (controller && controller.deepBassActive) ? Theme.goldBright : Theme.textSub
                                            Layout.preferredWidth: 20
                                            Layout.preferredHeight: 20
                                        }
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
                                            iconName: "sparkles"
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
                                        Layout.fillWidth: true
                                        text: "10-Band Native libmpv Equalizer"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 15
                                        font.weight: Font.Bold
                                        color: Theme.text
                                        elide: Text.ElideRight
                                    }
                                    GoldButton {
                                        text: controller && controller.eqEnabled ? "EQ Active" : "Enable EQ"
                                        iconName: "sliders"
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
                                            Flow {
                                                Layout.fillWidth: true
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
                                            Flow {
                                                Layout.fillWidth: true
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
                                                Layout.fillWidth: true
                                                text: (controller && controller.preferProxy) ? "Go Range Proxy Primary" : "Direct CDN + Auto-Proxy"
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
