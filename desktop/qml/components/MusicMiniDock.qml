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

    implicitHeight: 74
    panelRadius: 18
    strong: true
    accentRim: true
    highlighted: false

    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: 14
        anchors.rightMargin: 14
        anchors.topMargin: 8
        anchors.bottomMargin: 8
        spacing: 14

        // Left: Cover + Track Info + Like + Add-to-Playlist
        RowLayout {
            Layout.preferredWidth: 280
            Layout.minimumWidth: 210
            Layout.maximumWidth: 360
            spacing: 11

            // Cover Thumbnail (click to expand Stage)
            Rectangle {
                width: 52
                height: 52
                radius: 11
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
                    Text {
                        anchors.centerIn: parent
                        text: "\u266B"
                        font.pixelSize: 20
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
                    color: Qt.rgba(0, 0, 0, coverMouse.containsMouse ? 0.34 : 0.0)
                    Behavior on color { ColorAnimation { duration: 130 } }
                    Text {
                        anchors.centerIn: parent
                        visible: coverMouse.containsMouse
                        text: "\u25B2"
                        font.pixelSize: 12
                        color: "#FFFFFF"
                    }
                }

                MouseArea {
                    id: coverMouse
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: controller.expandedStage = true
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
                            onClicked: controller.expandedStage = true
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
                width: 30
                height: 30
                radius: 15
                color: likeHover.containsMouse ? Theme.glassHover : "transparent"
                border.width: controller && controller.isCurrentLiked ? 1 : 0
                border.color: Theme.borderGold

                Text {
                    anchors.centerIn: parent
                    text: controller && controller.isCurrentLiked ? "\u2665" : "\u2661"
                    font.pixelSize: 15
                    color: controller && controller.isCurrentLiked ? Theme.gold : Theme.textSub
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
                width: 30
                height: 30
                radius: 15
                color: addPlHover.containsMouse ? Theme.glassHover : "transparent"

                Text {
                    anchors.centerIn: parent
                    text: "+"
                    font.family: Theme.fontSans
                    font.pixelSize: 17
                    font.weight: Font.Bold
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
                    width: 28
                    height: 28
                    radius: 14
                    color: shufHover.containsMouse ? Theme.glassHover : (controller && controller.shuffle ? Qt.rgba(0.83, 0.69, 0.22, 0.16) : "transparent")
                    border.width: controller && controller.shuffle ? 1 : 0
                    border.color: Theme.borderGold

                    Canvas {
                        anchors.centerIn: parent
                        width: 15
                        height: 15
                        antialiasing: true
                        property color col: (controller && controller.shuffle) ? Theme.goldBright : Theme.textSub
                        onColChanged: requestPaint()
                        onPaint: {
                            var ctx = getContext("2d");
                            ctx.clearRect(0, 0, width, height);
                            ctx.strokeStyle = col;
                            ctx.lineWidth = 1.6;
                            ctx.lineCap = "round";
                            ctx.lineJoin = "round";
                            ctx.beginPath();
                            ctx.moveTo(2, 4); ctx.lineTo(5.5, 4); ctx.lineTo(9.5, 11); ctx.lineTo(13, 11);
                            ctx.moveTo(2, 11); ctx.lineTo(5.5, 11); ctx.lineTo(9.5, 4); ctx.lineTo(13, 4);
                            ctx.moveTo(11, 2.5); ctx.lineTo(13.2, 4); ctx.lineTo(11, 5.5);
                            ctx.moveTo(11, 9.5); ctx.lineTo(13.2, 11); ctx.lineTo(11, 12.5);
                            ctx.stroke();
                        }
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
                    width: 30
                    height: 30
                    radius: 15
                    color: prevHover.containsMouse ? Theme.glassHover : "transparent"

                    Canvas {
                        anchors.centerIn: parent
                        width: 14
                        height: 14
                        antialiasing: true
                        property bool hov: prevHover.containsMouse
                        onHovChanged: requestPaint()
                        onPaint: {
                            var ctx = getContext("2d");
                            ctx.clearRect(0, 0, width, height);
                            ctx.fillStyle = hov ? Theme.text : Theme.textSub;
                            ctx.fillRect(2, 3, 2, 8);
                            ctx.beginPath();
                            ctx.moveTo(12, 3);
                            ctx.lineTo(5.2, 7);
                            ctx.lineTo(12, 11);
                            ctx.closePath();
                            ctx.fill();
                        }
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
                    width: 38
                    height: 38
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
                    width: 30
                    height: 30
                    radius: 15
                    color: nextHover.containsMouse ? Theme.glassHover : "transparent"

                    Canvas {
                        anchors.centerIn: parent
                        width: 14
                        height: 14
                        antialiasing: true
                        property bool hov: nextHover.containsMouse
                        onHovChanged: requestPaint()
                        onPaint: {
                            var ctx = getContext("2d");
                            ctx.clearRect(0, 0, width, height);
                            ctx.fillStyle = hov ? Theme.text : Theme.textSub;
                            ctx.fillRect(10, 3, 2, 8);
                            ctx.beginPath();
                            ctx.moveTo(2, 3);
                            ctx.lineTo(8.8, 7);
                            ctx.lineTo(2, 11);
                            ctx.closePath();
                            ctx.fill();
                        }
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
                    width: 28
                    height: 28
                    radius: 14
                    color: repHover.containsMouse ? Theme.glassHover : (controller && controller.repeatMode !== "off" ? Qt.rgba(0.83, 0.69, 0.22, 0.16) : "transparent")
                    border.width: controller && controller.repeatMode !== "off" ? 1 : 0
                    border.color: Theme.borderGold

                    Text {
                        anchors.centerIn: parent
                        text: (controller && controller.repeatMode === "one") ? "1\u21BB" : "\u21BB"
                        font.family: Theme.fontSans
                        font.pixelSize: (controller && controller.repeatMode === "one") ? 11 : 14
                        font.weight: Font.Bold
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

            // Interactive Scrubber Bar
            RowLayout {
                Layout.fillWidth: true
                spacing: 8

                Text {
                    text: controller ? controller.formatDuration(controller.position) : "0:00"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    color: Theme.muted
                    Layout.minimumWidth: 34
                    horizontalAlignment: Text.AlignRight
                }

                Item {
                    id: scrubWrap
                    Layout.fillWidth: true
                    Layout.preferredHeight: 16

                    readonly property real ratio: {
                        if (scrubMouse.pressed && scrubWrap.width > 0) {
                            return Math.max(0.0, Math.min(1.0, scrubMouse.mouseX / scrubWrap.width));
                        }
                        return controller ? controller.progressRatio : 0.0;
                    }

                    Rectangle {
                        anchors.verticalCenter: parent.verticalCenter
                        anchors.left: parent.left
                        anchors.right: parent.right
                        height: scrubMouse.containsMouse || scrubMouse.pressed ? 6 : 4
                        radius: height / 2
                        color: Theme.borderSoft
                        Behavior on height { NumberAnimation { duration: 100 } }

                        Rectangle {
                            width: Math.max(0, Math.min(parent.width, parent.width * scrubWrap.ratio))
                            height: parent.height
                            radius: parent.radius
                            gradient: Gradient {
                                orientation: Gradient.Horizontal
                                GradientStop { position: 0.0; color: Theme.ctaStart }
                                GradientStop { position: 1.0; color: Theme.ctaEnd }
                            }
                        }
                    }

                    Rectangle {
                        visible: scrubMouse.containsMouse || scrubMouse.pressed
                        width: 11
                        height: 11
                        radius: 6
                        anchors.verticalCenter: parent.verticalCenter
                        x: Math.max(0, Math.min(parent.width - width, parent.width * scrubWrap.ratio - width / 2))
                        color: Theme.ctaStart
                        border.width: 1
                        border.color: Theme.ctaInk
                    }

                    ToolTip.visible: scrubMouse.containsMouse
                    ToolTip.text: {
                        var dur = controller ? controller.duration : 0;
                        var hoverRatio = scrubWrap.width > 0 ? Math.max(0, Math.min(1, scrubMouse.mouseX / scrubWrap.width)) : 0;
                        return controller ? controller.formatDuration(dur * hoverRatio) : "0:00";
                    }

                    MouseArea {
                        id: scrubMouse
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onReleased: function(mouse) {
                            if (controller && controller.duration > 0.5 && scrubWrap.width > 0) {
                                var r = Math.max(0.0, Math.min(1.0, mouse.x / scrubWrap.width));
                                controller.seekAbsolute(controller.duration * r);
                            }
                        }
                    }
                }

                Text {
                    text: controller ? controller.formatDuration(controller.duration) : "0:00"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    color: Theme.muted
                    Layout.minimumWidth: 34
                }
            }
        }

        // Right: Lyrics / Queue / EQ / Volume / Offline / Expand / Close
        RowLayout {
            Layout.alignment: Qt.AlignVCenter
            spacing: 6

            Rectangle {
                height: 28
                width: lyrTxt.implicitWidth + 16
                radius: 14
                color: lyrHover.containsMouse ? Theme.glassHover : Theme.glass
                border.width: 1
                border.color: Theme.borderSoft
                Text {
                    id: lyrTxt
                    anchors.centerIn: parent
                    text: "Lyrics"
                    font.family: Theme.fontSans
                    font.pixelSize: 11
                    font.weight: Font.DemiBold
                    color: Theme.textSub
                }
                MouseArea {
                    id: lyrHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: dock.navigateToMusicRequested(0)
                }
            }

            Rectangle {
                height: 28
                width: qTxt.implicitWidth + 16
                radius: 14
                color: qHover.containsMouse ? Theme.glassHover : Theme.glass
                border.width: 1
                border.color: Theme.borderSoft
                Text {
                    id: qTxt
                    anchors.centerIn: parent
                    text: "Queue (" + (controller ? controller.queue.length : 0) + ")"
                    font.family: Theme.fontSans
                    font.pixelSize: 11
                    font.weight: Font.DemiBold
                    color: Theme.textSub
                }
                MouseArea {
                    id: qHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: dock.navigateToMusicRequested(1)
                }
            }

            Rectangle {
                height: 28
                width: eqTxt.implicitWidth + 16
                radius: 14
                color: (controller && controller.eqEnabled)
                       ? Qt.rgba(0.83, 0.69, 0.22, 0.18)
                       : (eqHover.containsMouse ? Theme.glassHover : Theme.glass)
                border.width: 1
                border.color: (controller && controller.eqEnabled) ? Theme.borderGold : Theme.borderSoft
                Text {
                    id: eqTxt
                    anchors.centerIn: parent
                    text: "EQ"
                    font.family: Theme.fontMono
                    font.pixelSize: 11
                    font.weight: Font.Bold
                    color: (controller && controller.eqEnabled) ? Theme.goldBright : Theme.textSub
                }
                MouseArea {
                    id: eqHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: dock.navigateToMusicRequested(2)
                }
            }

            Rectangle {
                height: 28
                width: bassTxt.implicitWidth + 16
                radius: 14
                color: (controller && controller.deepBassActive)
                       ? Theme.gold
                       : (bassHover.containsMouse ? Theme.glassHover : Theme.glass)
                border.width: 1
                border.color: (controller && controller.deepBassActive) ? Theme.goldBright : Theme.borderSoft
                Text {
                    id: bassTxt
                    anchors.centerIn: parent
                    text: "Deep Bass"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    color: (controller && controller.deepBassActive) ? Theme.ctaInk : Theme.textSub
                }
                MouseArea {
                    id: bassHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: controller.toggleDeepBass()
                }
                ToolTip.visible: bassHover.containsMouse
                ToolTip.text: "Toggle Aurora Deep Bass Mode (B)"
            }

            // Compact Volume Slider
            Item {
                visible: dock.width >= 960
                Layout.preferredWidth: 88
                Layout.preferredHeight: 28

                RowLayout {
                    anchors.fill: parent
                    spacing: 4

                    Canvas {
                        width: 14
                        height: 14
                        antialiasing: true
                        onPaint: {
                            var ctx = getContext("2d");
                            ctx.clearRect(0, 0, width, height);
                            ctx.fillStyle = Theme.textSub;
                            ctx.strokeStyle = Theme.textSub;
                            ctx.lineWidth = 1.4;
                            ctx.beginPath();
                            ctx.moveTo(2, 5); ctx.lineTo(5, 5); ctx.lineTo(8.5, 2.5);
                            ctx.lineTo(8.5, 11.5); ctx.lineTo(5, 9); ctx.lineTo(2, 9);
                            ctx.closePath();
                            ctx.fill();
                            ctx.beginPath();
                            ctx.arc(9.5, 7, 2.8, -0.7, 0.7);
                            ctx.stroke();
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

            // Expand button
            Rectangle {
                width: 28
                height: 28
                radius: 14
                color: expHover.containsMouse ? Theme.glassHover : Theme.glass
                border.width: 1
                border.color: Theme.borderSoft
                Text {
                    anchors.centerIn: parent
                    text: "\u25B2"
                    font.pixelSize: 10
                    color: Theme.textSub
                }
                MouseArea {
                    id: expHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: controller.expandedStage = true
                }
                ToolTip.visible: expHover.containsMouse
                ToolTip.delay: 350
                ToolTip.text: "Expand Aurora Music Stage"
            }

            // Dismiss dock button
            Rectangle {
                width: 26
                height: 26
                radius: 13
                color: clsHover.containsMouse ? Qt.rgba(0.92, 0.25, 0.25, 0.16) : "transparent"
                Text {
                    anchors.centerIn: parent
                    text: "\u2715"
                    font.pixelSize: 11
                    color: clsHover.containsMouse ? Theme.dangerRed : Theme.muted
                }
                MouseArea {
                    id: clsHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: controller.stopAndDismiss()
                }
                ToolTip.visible: clsHover.containsMouse
                ToolTip.delay: 350
                ToolTip.text: "Stop & Dismiss Mini-Player"
            }
        }
    }
}
