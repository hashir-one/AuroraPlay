import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

GlassPanel {
    id: dock
    property var controller: App.music
    signal navigateToMusicRequested(int tabIdx)
    signal openArtistRequested(string artistId)

    readonly property var track: controller ? controller.currentTrack : ({})
    readonly property string songId: controller ? controller.currentSongId : ""
    readonly property bool isDownloaded: controller && songId ? controller.isSongDownloaded(songId) : false

    implicitHeight: 60
    panelRadius: 16
    strong: true
    accentRim: false
    highlighted: false

    onVisibleChanged: {
        if (!visible && playlistPickerPopup.opened) {
            playlistPickerPopup.close();
        }
        if (!visible && dockMoreMenu.opened) {
            dockMoreMenu.close();
        }
    }

    // Thin interactive progress filament along very top edge of the slim 60px dock
    Item {
        id: topEdgeScrub
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        anchors.leftMargin: 12
        anchors.rightMargin: 12
        height: 10
        z: 10

        readonly property real ratio: {
            if (topScrubMa.pressed && width > 0) {
                return Math.max(0.0, Math.min(1.0, topScrubMa.mouseX / width));
            }
            return controller ? controller.progressRatio : 0.0;
        }

        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            height: topScrubMa.containsMouse || topScrubMa.pressed ? 4 : 2.5
            radius: 2
            color: Theme.borderSoft
            Behavior on height { NumberAnimation { duration: 100 } }

            Rectangle {
                width: Math.max(0, Math.min(parent.width, parent.width * topEdgeScrub.ratio))
                height: parent.height
                radius: parent.radius
                gradient: Gradient {
                    orientation: Gradient.Horizontal
                    GradientStop { position: 0.0; color: Theme.ctaStart }
                    GradientStop { position: 1.0; color: Theme.ctaEnd }
                }
            }
        }

        MouseArea {
            id: topScrubMa
            anchors.fill: parent
            hoverEnabled: true
            cursorShape: Qt.PointingHandCursor
            onReleased: function(mouse) {
                if (controller && controller.duration > 0.5 && topEdgeScrub.width > 0) {
                    controller.seekAbsolute(controller.duration * Math.max(0.0, Math.min(1.0, mouse.x / topEdgeScrub.width)));
                }
            }
        }
        ToolTip.visible: topScrubMa.containsMouse
        ToolTip.text: {
            var dur = controller ? controller.duration : 0;
            var r = topEdgeScrub.width > 0 ? Math.max(0, Math.min(1, topScrubMa.mouseX / topEdgeScrub.width)) : 0;
            return controller ? controller.formatDuration(dur * r) : "0:00";
        }
    }

    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: 12
        anchors.rightMargin: 12
        anchors.topMargin: 6
        anchors.bottomMargin: 6
        spacing: 12

        // Left: Cover + Track Info + Like + Add-to-Playlist
        RowLayout {
            Layout.preferredWidth: 280
            Layout.minimumWidth: 210
            Layout.maximumWidth: 360
            spacing: 11

            // Cover Thumbnail (click to expand Stage)
            Rectangle {
                implicitWidth: 44
                implicitHeight: 44
                Layout.preferredWidth: 44
                Layout.preferredHeight: 44
                radius: 10
                clip: true
                color: Theme.glassStrong
                border.width: 1
                border.color: coverMouse.containsMouse ? Theme.borderGold : Theme.borderSoft

                Rectangle {
                    anchors.fill: parent
                    visible: coverImg.status !== Image.Ready
                    gradient: Gradient {
                        GradientStop { position: 0.0; color: "#2A2110" }
                        GradientStop { position: 1.0; color: "#101219" }
                    }
                    AuroraIcon {
                        anchors.centerIn: parent
                        name: "music_note"
                        iconSize: 20
                        color: Theme.goldBright
                    }
                }

                Image {
                    id: coverImg
                    anchors.fill: parent
                    source: track.cover ? App.thumbSource(track.cover) : ""
                    fillMode: Image.PreserveAspectCrop
                    asynchronous: true
                    smooth: true
                }

                Rectangle {
                    anchors.fill: parent
                    color: Qt.rgba(0, 0, 0, coverMouse.containsMouse ? 0.36 : ((controller && controller.playing) ? 0.22 : 0.0))
                    Behavior on color { ColorAnimation { duration: 130 } }
                    EqBarsIndicator {
                        anchors.centerIn: parent
                        visible: !coverMouse.containsMouse && !!(controller && controller.playing)
                        active: !!(controller && controller.playing)
                        barWidth: 3
                        barHeight: 15
                        barSpacing: 2.5
                        barColor: "#FAE39C"
                    }
                    AuroraIcon {
                        anchors.centerIn: parent
                        visible: coverMouse.containsMouse
                        name: "chevron_up"
                        iconSize: 16
                        color: "#FFFFFF"
                    }
                }

                MouseArea {
                    id: coverMouse
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: dock.navigateToMusicRequested(-1)
                }
            }

            ColumnLayout {
                Layout.fillWidth: true
                spacing: 2

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 6

                    Text {
                        Layout.fillWidth: true
                        text: track.name || "Select a track"
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        font.weight: Font.Bold
                        color: titleHover.containsMouse ? Theme.goldBright : Theme.text
                        elide: Text.ElideRight

                        MouseArea {
                            id: titleHover
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: dock.navigateToMusicRequested(-1)
                        }
                    }

                    Rectangle {
                        visible: controller && (controller.hasSavedResume || dock.isDownloaded)
                        radius: 6
                        Layout.preferredHeight: 17
                        Layout.preferredWidth: statusBadgeTxt.implicitWidth + 10
                        color: dock.isDownloaded ? Theme.okBg : Qt.rgba(0.83, 0.69, 0.22, 0.16)
                        border.width: 1
                        border.color: dock.isDownloaded ? Theme.okGreen : Theme.borderGold

                        Text {
                            id: statusBadgeTxt
                            anchors.centerIn: parent
                            text: dock.isDownloaded ? "OFFLINE" : "SAVED"
                            font.family: Theme.fontMono
                            font.pixelSize: 9
                            font.weight: Font.Bold
                            color: dock.isDownloaded ? Theme.okGreen : Theme.goldBright
                        }
                    }
                }

                Text {
                    Layout.fillWidth: true
                    text: track.artist || "Aurora Music"
                    font.family: Theme.fontSans
                    font.pixelSize: 11
                    color: artistHover.containsMouse && !!track.primary_artist_id ? Theme.goldBright : Theme.textSub
                    elide: Text.ElideRight

                    MouseArea {
                        id: artistHover
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: !!track.primary_artist_id ? Qt.PointingHandCursor : Qt.ArrowCursor
                        onClicked: {
                            if (track.primary_artist_id) {
                                dock.openArtistRequested(track.primary_artist_id);
                            }
                        }
                    }
                }
            }

            // Like toggle
            Rectangle {
                implicitWidth: 30
                implicitHeight: 30
                Layout.preferredWidth: 30
                Layout.preferredHeight: 30
                radius: 15
                color: likeHover.containsMouse ? Theme.glassHover : "transparent"
                border.width: controller && controller.isCurrentLiked ? 1 : 0
                border.color: Theme.borderGold

                AuroraIcon {
                    anchors.centerIn: parent
                    name: "heart"
                    filled: !!(controller && controller.isCurrentLiked)
                    iconSize: 15
                    color: (controller && controller.isCurrentLiked) ? Theme.gold : Theme.textSub
                }

                MouseArea {
                    id: likeHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: controller.toggleLike(track)
                }
                ToolTip.visible: likeHover.containsMouse
                ToolTip.delay: 400
                ToolTip.text: controller && controller.isCurrentLiked ? "Remove from Liked Songs" : "Save to Liked Songs"
            }

            // Add to playlist button
            Rectangle {
                implicitWidth: 30
                implicitHeight: 30
                Layout.preferredWidth: 30
                Layout.preferredHeight: 30
                radius: 15
                color: addPlHover.containsMouse ? Theme.glassHover : "transparent"

                AuroraIcon {
                    anchors.centerIn: parent
                    name: "plus"
                    iconSize: 15
                    color: Theme.textSub
                }

                MouseArea {
                    id: addPlHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: playlistPickerPopup.open()
                }

                Popup {
                    id: playlistPickerPopup
                    y: -height - 8
                    x: -60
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
                                color: plRowHover.containsMouse ? Theme.glassHover : "transparent"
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
                                    id: plRowHover
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: {
                                        controller.addSongToPlaylist(modelData.id, track);
                                        playlistPickerPopup.close();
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

        // Center: Transport + Scrubber
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 4

            RowLayout {
                Layout.alignment: Qt.AlignHCenter
                spacing: 10

                // Shuffle
                Rectangle {
                    implicitWidth: 28
                    implicitHeight: 28
                    Layout.preferredWidth: 28
                    Layout.preferredHeight: 28
                    radius: 14
                    color: shufHover.containsMouse ? Theme.glassHover : (controller && controller.shuffle ? Qt.rgba(0.83, 0.69, 0.22, 0.16) : "transparent")
                    border.width: controller && controller.shuffle ? 1 : 0
                    border.color: Theme.borderGold

                    AuroraIcon {
                        anchors.centerIn: parent
                        name: "shuffle"
                        iconSize: 15
                        color: (controller && controller.shuffle) ? Theme.goldBright : Theme.textSub
                    }

                    MouseArea {
                        id: shufHover
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: controller.shuffle = !controller.shuffle
                    }
                }

                // Previous
                Rectangle {
                    implicitWidth: 30
                    implicitHeight: 30
                    Layout.preferredWidth: 30
                    Layout.preferredHeight: 30
                    radius: 15
                    color: prevHover.containsMouse ? Theme.glassHover : "transparent"

                    AuroraIcon {
                        anchors.centerIn: parent
                        name: "prev"
                        iconSize: 14
                        color: prevHover.containsMouse ? Theme.text : Theme.textSub
                    }

                    MouseArea {
                        id: prevHover
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: controller.previousTrack()
                    }
                }

                // Gold Play/Pause Pill
                Rectangle {
                    implicitWidth: 38
                    implicitHeight: 38
                    Layout.preferredWidth: 38
                    Layout.preferredHeight: 38
                    radius: 19
                    scale: playBtnHover.pressed ? 0.94 : (playBtnHover.containsMouse ? 1.05 : 1.0)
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
                        width: 20
                        height: 20
                        running: controller && controller.buffering
                        visible: running
                    }

                    PlayPauseIcon {
                        anchors.centerIn: parent
                        visible: !controller || !controller.buffering
                        iconSize: 16
                        paused: !controller || !controller.playing
                        color: Theme.ctaInk
                    }

                    MouseArea {
                        id: playBtnHover
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: controller.togglePlayPause()
                    }
                }

                // Next
                Rectangle {
                    implicitWidth: 30
                    implicitHeight: 30
                    Layout.preferredWidth: 30
                    Layout.preferredHeight: 30
                    radius: 15
                    color: nextHover.containsMouse ? Theme.glassHover : "transparent"

                    AuroraIcon {
                        anchors.centerIn: parent
                        name: "next"
                        iconSize: 14
                        color: nextHover.containsMouse ? Theme.text : Theme.textSub
                    }

                    MouseArea {
                        id: nextHover
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: controller.nextTrack(false)
                    }
                }

                // Repeat
                Rectangle {
                    implicitWidth: 28
                    implicitHeight: 28
                    Layout.preferredWidth: 28
                    Layout.preferredHeight: 28
                    radius: 14
                    color: repHover.containsMouse ? Theme.glassHover : (controller && controller.repeatMode !== "off" ? Qt.rgba(0.83, 0.69, 0.22, 0.16) : "transparent")
                    border.width: controller && controller.repeatMode !== "off" ? 1 : 0
                    border.color: Theme.borderGold

                    AuroraIcon {
                        anchors.centerIn: parent
                        name: (controller && controller.repeatMode === "one") ? "repeat_one" : "repeat"
                        iconSize: 14
                        color: (controller && controller.repeatMode !== "off") ? Theme.goldBright : Theme.textSub
                    }

                    MouseArea {
                        id: repHover
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: controller.cycleRepeatMode()
                    }
                }
            }

            // Interactive Scrubber Bar removed (now thin top-edge progress filament for slim 60px dock)
            Item { visible: false; Layout.preferredHeight: 0 }
        }

        // Progressive Right Cluster: compact icons on >= 1150px, tucked into More (•••) on narrower widths
        RowLayout {
            Layout.alignment: Qt.AlignVCenter
            spacing: 4

            GoldButton {
                visible: dock.width >= 1020
                iconName: "lyrics"
                iconOnly: true
                variant: "ghost"
                compact: true
                onClicked: dock.navigateToMusicRequested(0)
            }

            GoldButton {
                visible: dock.width >= 1020
                iconName: "queue"
                iconOnly: true
                variant: "ghost"
                compact: true
                onClicked: dock.navigateToMusicRequested(1)
            }

            GoldButton {
                visible: dock.width >= 1020
                iconName: "sliders"
                iconOnly: true
                variant: "ghost"
                selected: !!(controller && controller.eqEnabled)
                compact: true
                onClicked: dock.navigateToMusicRequested(2)
            }

            // Compact Volume Slider (>= 1150px only)
            Item {
                visible: dock.width >= 1150
                Layout.preferredWidth: 84
                Layout.preferredHeight: 28

                RowLayout {
                    anchors.fill: parent
                    spacing: 4

                    Item {
                        implicitWidth: 16
                        implicitHeight: 16
                        Layout.preferredWidth: 16
                        Layout.preferredHeight: 16
                        AuroraIcon {
                            anchors.centerIn: parent
                            name: (controller && (controller.muted || controller.volume <= 0.1)) ? "volume_mute" : "volume"
                            iconSize: 14
                            color: dockVolMuteMouse.containsMouse ? Theme.goldBright : Theme.textSub
                        }
                        MouseArea {
                            id: dockVolMuteMouse
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: if (controller) controller.toggleMute()
                        }
                    }

                    Item {
                        id: volTrack
                        Layout.fillWidth: true
                        Layout.preferredHeight: 16
                        readonly property real vr: controller ? Math.max(0.0, Math.min(1.0, controller.volume / 150.0)) : 0.6

                        Rectangle {
                            anchors.verticalCenter: parent.verticalCenter
                            anchors.left: parent.left
                            anchors.right: parent.right
                            height: 4
                            radius: 2
                            color: Theme.borderSoft
                            Rectangle {
                                width: parent.width * volTrack.vr
                                height: parent.height
                                radius: 2
                                color: Theme.gold
                            }
                        }

                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onPositionChanged: function(mouse) {
                                if (pressed && controller && volTrack.width > 0) {
                                    controller.volume = Math.max(0.0, Math.min(150.0, (mouse.x / volTrack.width) * 150.0));
                                }
                            }
                            onPressed: function(mouse) {
                                if (controller && volTrack.width > 0) {
                                    controller.volume = Math.max(0.0, Math.min(150.0, (mouse.x / volTrack.width) * 150.0));
                                }
                            }
                        }
                    }
                }
            }

            // Expand Stage button
            GoldButton {
                iconName: "chevron_up"
                iconOnly: true
                variant: "ghost"
                compact: true
                onClicked: dock.navigateToMusicRequested(-1)
            }

            // Overflow More (•••) Menu (Deep Bass, Lyrics/Queue/EQ on narrow widths, Dismiss)
            GoldButton {
                id: dockMoreBtn
                iconName: "more"
                iconOnly: true
                variant: "ghost"
                compact: true
                onClicked: dockMoreMenu.popup(dockMoreBtn)

                Menu {
                    id: dockMoreMenu
                    background: GlassPanel {
                        elevation: "floating"
                        accentRim: true
                        panelRadius: 12
                    }
                    MenuItem {
                        text: (controller && controller.deepBassActive) ? "Disable Deep Bass (B)" : "Enable Deep Bass (B)"
                        onTriggered: if (controller) controller.toggleDeepBass()
                    }
                    MenuItem {
                        visible: dock.width < 1020
                        text: "Synced Lyrics"
                        onTriggered: dock.navigateToMusicRequested(0)
                    }
                    MenuItem {
                        visible: dock.width < 1020
                        text: "Up Next Queue (" + (controller ? controller.queue.length : 0) + ")"
                        onTriggered: dock.navigateToMusicRequested(1)
                    }
                    MenuItem {
                        visible: dock.width < 1020
                        text: "10-Band EQ & Audio"
                        onTriggered: dock.navigateToMusicRequested(2)
                    }
                    MenuItem {
                        text: "Stop & Dismiss Player"
                        onTriggered: if (controller) controller.stopAndDismiss()
                    }
                }
            }
        }
    }
}
