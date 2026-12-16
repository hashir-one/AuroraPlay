import QtQuick
import QtQuick.Layouts
import "../theme"

// Uncrowded Pure Liquid Glass Title Bar matching Android Home top bar & website header
Item {
    id: bar
    property bool isTheaterMode: false
    property string theaterTitle: ""
    property bool isMaximized: false
    signal openSearch()
    signal goBack()
    signal openProfilePicker()
    signal minimizeRequested()
    signal maximizeRequested()
    signal closeRequested()

    height: 54

    // Frosted glass backdrop bar floating along top edge
    Rectangle {
        anchors.fill: parent
        gradient: Gradient {
            GradientStop { position: 0.0; color: Theme.glassStrongTop }
            GradientStop { position: 1.0; color: Theme.railBg }
        }

        // Upper dome reflection
        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            height: 24
            gradient: Gradient {
                GradientStop { position: 0.0; color: Theme.glossDomeTop }
                GradientStop { position: 1.0; color: "transparent" }
            }
        }

        // Bottom hairline border
        Rectangle {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.bottom: parent.bottom
            height: 1
            color: Theme.borderSoft
        }
    }

    // Native Aero window drag surface across non-interactive regions
    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.LeftButton
        onPressed: WindowHelper.startSystemDrag()
        onDoubleClicked: WindowHelper.toggleMaximizeRestore()
    }

    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: 16
        anchors.rightMargin: 10
        spacing: 12

        // Left: Aurora Ribbon Crest + Aurora · Play Wordmark (or Back button in Theater)
        Row {
            Layout.alignment: Qt.AlignVCenter
            spacing: 10

            AuroraCrest {
                emblemSize: 32
                framed: true
                animatedSheen: false
                anchors.verticalCenter: parent.verticalCenter
            }

            AuroraWordmark {
                fontSize: 17
                anchors.verticalCenter: parent.verticalCenter
            }

            GoldButton {
                visible: bar.isTheaterMode
                text: bar.width < 1100 ? "\u2190 Back" : "\u2190 Back to Library"
                variant: "glass"
                compact: true
                anchors.verticalCenter: parent.verticalCenter
                onClicked: bar.goBack()
            }
        }

        // Center: Global Search Glass Pill or Theater Now-Playing Pill
        Item {
            Layout.fillWidth: true
            Layout.fillHeight: true

            GlassPanel {
                visible: !bar.isTheaterMode && App.profileSelected
                anchors.centerIn: parent
                width: Math.max(180, Math.min(440, parent.width - 16))
                height: 36
                panelRadius: 18
                strong: true
                highlighted: searchHover.containsMouse
                interactiveLift: true

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 14
                    anchors.rightMargin: 10
                    spacing: 8

                    // Crisp vector magnifying glass icon (never thin system unicode fallback)
                    Canvas {
                        width: 15
                        height: 15
                        antialiasing: true
                        property color col: Theme.goldBright
                        onColChanged: requestPaint()
                        onPaint: {
                            var ctx = getContext("2d");
                            ctx.clearRect(0, 0, width, height);
                            ctx.strokeStyle = col;
                            ctx.lineWidth = 1.8;
                            ctx.lineCap = "round";
                            ctx.beginPath();
                            ctx.arc(6.5, 6.5, 4.3, 0, Math.PI * 2);
                            ctx.stroke();
                            ctx.beginPath();
                            ctx.moveTo(9.8, 9.8);
                            ctx.lineTo(13.5, 13.5);
                            ctx.stroke();
                        }
                    }

                    Text {
                        Layout.fillWidth: true
                        text: bar.width < 1120 ? "Search..." : "Search movies, series, Live TV..."
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        color: Theme.muted
                        elide: Text.ElideRight
                    }

                    Rectangle {
                        visible: bar.width >= 1060
                        radius: 7
                        height: 22
                        width: kbdTxt.implicitWidth + 14
                        color: Theme.glass
                        border.width: 1
                        border.color: Theme.borderSoft

                        Text {
                            id: kbdTxt
                            anchors.centerIn: parent
                            text: "Ctrl+K"
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            font.weight: Font.Bold
                            color: Theme.textSub
                        }
                    }
                }

                MouseArea {
                    id: searchHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: bar.openSearch()
                }
            }

            GlassPanel {
                visible: bar.isTheaterMode && bar.theaterTitle !== ""
                anchors.centerIn: parent
                height: 32
                width: Math.min(460, nowPlayingTxt.implicitWidth + 36)
                panelRadius: 16
                strong: true
                accentRim: true

                Row {
                    anchors.centerIn: parent
                    spacing: 8

                    Rectangle {
                        width: 7
                        height: 7
                        radius: 4
                        color: Theme.okGreen
                        anchors.verticalCenter: parent.verticalCenter
                    }

                    Text {
                        id: nowPlayingTxt
                        text: bar.theaterTitle
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        font.weight: Font.DemiBold
                        color: Theme.text
                        elide: Text.ElideRight
                        width: Math.min(390, implicitWidth)
                    }
                }
            }
        }

        // Right: Live Worker Pulse Pill + Liquid Glass Theme Toggle + Profile Avatar Pill + Window Controls
        Row {
            Layout.alignment: Qt.AlignVCenter
            spacing: 8

            GlassPanel {
                visible: App.authenticated && App.clusterWorkers > 0
                height: 30
                width: poolRow.implicitWidth + 20
                panelRadius: 15
                anchors.verticalCenter: parent.verticalCenter

                Row {
                    id: poolRow
                    anchors.centerIn: parent
                    spacing: 6

                    Rectangle {
                        id: pulseDot
                        width: 7
                        height: 7
                        radius: 4
                        color: Theme.okGreen
                        anchors.verticalCenter: parent.verticalCenter
                    }

                    Text {
                        text: bar.width < 1120 ? String(App.clusterWorkers) : (App.clusterWorkers + " Bots Live")
                        font.family: Theme.fontMono
                        font.pixelSize: 11
                        font.weight: Font.Bold
                        color: Theme.okGreen
                        anchors.verticalCenter: parent.verticalCenter
                    }
                }
            }

            // Glass Theme switcher button
            GlassPanel {
                width: 34
                height: 34
                panelRadius: 11
                strong: true
                highlighted: themeMouse.containsMouse
                interactiveLift: true
                anchors.verticalCenter: parent.verticalCenter

                Text {
                    anchors.centerIn: parent
                    text: Theme.dark ? "\u2600" : "\u263E"
                    font.pixelSize: 14
                    color: Theme.goldBright
                }

                MouseArea {
                    id: themeMouse
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: App.toggleTheme()
                }
            }

            // Active Profile glass pill with Android Avatar badge
            GlassPanel {
                visible: App.profileSelected
                height: 34
                width: profRow.implicitWidth + 16
                panelRadius: 17
                strong: true
                highlighted: profMouse.containsMouse
                accentRim: true
                interactiveLift: true
                anchors.verticalCenter: parent.verticalCenter

                Row {
                    id: profRow
                    anchors.centerIn: parent
                    spacing: 7

                    ProfileAvatarBadge {
                        badgeSize: 22
                        avatarId: App.activeProfile.avatar_id || "gold_crown"
                        isKids: !!App.activeProfile.is_kids
                        profileName: App.activeProfile.name || "M"
                        highlighted: true
                        anchors.verticalCenter: parent.verticalCenter
                    }

                    Text {
                        visible: bar.width >= 1080
                        text: App.activeProfile.name || "Main"
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        font.weight: Font.Bold
                        color: Theme.text
                        anchors.verticalCenter: parent.verticalCenter
                    }
                }

                MouseArea {
                    id: profMouse
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: bar.openProfilePicker()
                }
            }

            // Native Window Caption Buttons
            Row {
                spacing: 2
                anchors.verticalCenter: parent.verticalCenter

                Repeater {
                    model: [
                        { id: "min", glyph: "\u2500" },
                        { id: "max", glyph: bar.isMaximized ? "\u2752" : "\u25A1" },
                        { id: "cls", glyph: "\u2715" }
                    ]
                    delegate: Rectangle {
                        width: 34
                        height: 32
                        radius: 9
                        color: capMouse.containsMouse
                               ? (modelData.id === "cls" ? "#DC2626" : Theme.glassHover)
                               : "transparent"
                        Behavior on color { ColorAnimation { duration: 120 } }

                        Text {
                            anchors.centerIn: parent
                            text: modelData.glyph
                            font.pixelSize: 12
                            color: (capMouse.containsMouse && modelData.id === "cls") ? "#FFFFFF" : Theme.textSub
                        }

                        MouseArea {
                            id: capMouse
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: {
                                if (modelData.id === "min") bar.minimizeRequested();
                                else if (modelData.id === "max") bar.maximizeRequested();
                                else bar.closeRequested();
                            }
                        }
                    }
                }
            }
        }
    }
}
