import QtQuick
import QtQuick.Layouts
import "../theme"

// Single floating Overflow Popover absorbing low-frequency Theater HUD controls
// so the main Bottom HUD fits comfortably even at 1000px width.
Item {
    id: menu
    property bool isOpen: false
    property real brightness: 100.0
    property string aspectMode: "fit"
    property real speed: 1.0
    property bool isLive: false
    property bool isOffline: false
    property bool canDownload: false
    property bool canControlPlayback: true
    property string activeNodeText: ""
    property real throughputMbps: 0.0

    signal closeRequested()
    signal brightnessAdjusted(real value)
    signal aspectSelected(string mode)
    signal speedSelected(real spd)
    signal switchMirrorRequested()
    signal downloadRequested()
    signal handoffRequested()
    signal openVlcRequested()
    signal openShortcutsRequested()

    anchors.fill: parent
    visible: isOpen
    z: 24

    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.AllButtons
        onClicked: menu.closeRequested()
    }

    GlassPanel {
        id: card
        anchors.right: parent.right
        anchors.bottom: parent.bottom
        anchors.rightMargin: 18
        anchors.bottomMargin: 98
        width: 288
        height: bodyCol.implicitHeight + 26
        panelRadius: 16
        elevation: "floating"
        accentRim: true

        MouseArea { anchors.fill: parent }

        ColumnLayout {
            id: bodyCol
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 13
            spacing: 11

            // Brightness Row
            RowLayout {
                Layout.fillWidth: true
                spacing: 8

                AuroraIcon {
                    name: "sun"
                    iconSize: 14
                    color: Theme.goldBright
                    Layout.preferredWidth: 14
                    Layout.preferredHeight: 14
                }

                Item {
                    id: brTrack
                    Layout.fillWidth: true
                    Layout.preferredHeight: 18
                    readonly property real ratio: Math.max(0.0, Math.min(1.0, (menu.brightness - 10.0) / 140.0))

                    Rectangle {
                        anchors.verticalCenter: parent.verticalCenter
                        anchors.left: parent.left
                        anchors.right: parent.right
                        height: 4
                        radius: 2
                        color: Theme.borderSoft
                        Rectangle {
                            width: parent.width * brTrack.ratio
                            height: parent.height
                            radius: 2
                            gradient: Gradient {
                                orientation: Gradient.Horizontal
                                GradientStop { position: 0.0; color: Theme.ctaStart }
                                GradientStop { position: 1.0; color: Theme.ctaEnd }
                            }
                        }
                    }

                    Rectangle {
                        width: 12
                        height: 12
                        radius: 6
                        anchors.verticalCenter: parent.verticalCenter
                        x: Math.max(0, Math.min(parent.width - width, parent.width * brTrack.ratio - width / 2))
                        color: Theme.ctaStart
                        border.width: 1.5
                        border.color: Theme.ctaInk
                    }

                    MouseArea {
                        anchors.fill: parent
                        cursorShape: Qt.PointingHandCursor
                        onPressed: function(m) {
                            var v = 10.0 + Math.max(0.0, Math.min(1.0, m.x / brTrack.width)) * 140.0;
                            menu.brightnessAdjusted(Math.round(v));
                        }
                        onPositionChanged: function(m) {
                            if (pressed) {
                                var v = 10.0 + Math.max(0.0, Math.min(1.0, m.x / brTrack.width)) * 140.0;
                                menu.brightnessAdjusted(Math.round(v));
                            }
                        }
                    }
                }

                Text {
                    text: Math.round(menu.brightness) + "%"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    color: Theme.textSub
                    Layout.preferredWidth: 34
                    horizontalAlignment: Text.AlignRight
                }

                Text {
                    visible: Math.abs(menu.brightness - 100) >= 1
                    text: "Reset"
                    font.family: Theme.fontSans
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    color: Theme.goldBright
                    MouseArea {
                        anchors.fill: parent
                        cursorShape: Qt.PointingHandCursor
                        onClicked: menu.brightnessAdjusted(100)
                    }
                }
            }

            // Aspect Mode Segmented Selector
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 5
                Text {
                    text: "ASPECT & SPEED"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    color: Theme.muted
                }

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 5
                    Repeater {
                        model: ["fit", "fill", "16:9"]
                        delegate: Rectangle {
                            readonly property bool active: menu.aspectMode.toLowerCase() === modelData
                            Layout.fillWidth: true
                            Layout.preferredHeight: 26
                            radius: 7
                            color: active ? Theme.gold : Theme.surfaceTonal
                            Text {
                                anchors.centerIn: parent
                                text: modelData.toUpperCase()
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                font.weight: Font.Bold
                                color: active ? Theme.ctaInk : Theme.textSub
                            }
                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onClicked: menu.aspectSelected(modelData)
                            }
                        }
                    }
                }

                RowLayout {
                    visible: !menu.isLive
                    Layout.fillWidth: true
                    spacing: 4
                    Repeater {
                        model: [0.75, 1.0, 1.25, 1.5, 2.0]
                        delegate: Rectangle {
                            readonly property bool active: Math.abs(menu.speed - modelData) < 0.05
                            Layout.fillWidth: true
                            Layout.preferredHeight: 26
                            radius: 7
                            color: active ? Theme.gold : Theme.surfaceTonal
                            Text {
                                anchors.centerIn: parent
                                text: modelData === 0.75 ? ".75x" : (modelData + "x")
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                font.weight: Font.Bold
                                color: active ? Theme.ctaInk : Theme.textSub
                            }
                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onClicked: {
                                    if (!menu.canControlPlayback) {
                                        App.showToast("Only the Watch Party host can control playback");
                                        return;
                                    }
                                    menu.speedSelected(modelData);
                                }
                            }
                        }
                    }
                }
            }

            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: 1
                color: Theme.dividerSubtle
            }

            // Stream Mirror Node Switcher Row
            Rectangle {
                visible: !menu.isLive && !menu.isOffline
                Layout.fillWidth: true
                Layout.preferredHeight: 34
                radius: 9
                color: Theme.surfaceTonal

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 9
                    anchors.rightMargin: 9
                    spacing: 7

                    Rectangle {
                        width: 6
                        height: 6
                        radius: 3
                        color: Theme.okGreen
                    }

                    Text {
                        Layout.fillWidth: true
                        text: (menu.activeNodeText || "Auto Cluster") +
                              (menu.throughputMbps > 0.05 ? (" (" + menu.throughputMbps.toFixed(1) + " Mbps)") : "")
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        color: Theme.text
                        elide: Text.ElideRight
                    }

                    Text {
                        text: "Switch"
                        font.family: Theme.fontSans
                        font.pixelSize: 11
                        font.weight: Font.Bold
                        color: Theme.goldBright
                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: {
                                menu.closeRequested();
                                menu.switchMirrorRequested();
                            }
                        }
                    }
                }
            }

            component ActionRow: Rectangle {
                id: aRow
                property string iconName: ""
                property string label: ""
                property string hint: ""
                signal triggered()
                Layout.fillWidth: true
                Layout.preferredHeight: 32
                radius: 8
                color: arHover.containsMouse ? Theme.surfaceTonalHover : "transparent"

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 8
                    anchors.rightMargin: 8
                    spacing: 9
                    AuroraIcon {
                        name: aRow.iconName
                        iconSize: 13
                        color: arHover.containsMouse ? Theme.goldBright : Theme.textSub
                        Layout.preferredWidth: 13
                        Layout.preferredHeight: 13
                    }
                    Text {
                        text: aRow.label
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        font.weight: Font.Medium
                        color: Theme.text
                        Layout.fillWidth: true
                    }
                    Text {
                        visible: aRow.hint !== ""
                        text: aRow.hint
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        color: Theme.muted
                    }
                }
                MouseArea {
                    id: arHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: {
                        menu.closeRequested();
                        aRow.triggered();
                    }
                }
            }

            ActionRow {
                visible: menu.canDownload
                iconName: "download"
                label: "Download Offline"
                onTriggered: menu.downloadRequested()
            }

            ActionRow {
                iconName: "device"
                label: "Continue on Phone / Web"
                onTriggered: menu.handoffRequested()
            }

            ActionRow {
                visible: App.vlc.available
                iconName: "play"
                label: "Open in VLC"
                onTriggered: menu.openVlcRequested()
            }

            ActionRow {
                iconName: "keyboard"
                label: "Keyboard Shortcuts"
                hint: "?"
                onTriggered: menu.openShortcutsRequested()
            }
        }
    }
}
