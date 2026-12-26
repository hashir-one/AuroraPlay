import QtQuick
import QtQuick.Controls
import "../theme"

Item {
    id: card
    property var itemData: ({})
    signal playItem(var item)
    signal removeItem(var titleId)

    readonly property double posSec: (itemData.resume_position_ms || 0) / 1000.0
    readonly property double durSec: (itemData.resume_duration_ms || 0) / 1000.0
    readonly property double ratio: durSec > 0 ? Math.min(1.0, Math.max(0.03, posSec / durSec)) : 0.15
    readonly property string timeLeft: {
        var rem = Math.max(0, durSec - posSec);
        if (rem <= 0) return "Resume";
        return App.formatDuration(rem) + " left";
    }

    readonly property int watchedPct: durSec > 0 ? Math.max(1, Math.min(100, Math.round((posSec / durSec) * 100))) : 0
    readonly property bool isHovered: hoverArea.containsMouse || removeMouse.containsMouse

    width: 290
    height: 196

    scale: card.isHovered ? 1.02 : 1.0
    Behavior on scale { NumberAnimation { duration: 150; easing.type: Easing.OutCubic } }

    // Borderless floating landscape video card (Apple TV / Infuse aesthetic)
    Item {
        anchors.fill: parent

        MouseArea {
            id: hoverArea
            anchors.fill: parent
            z: 0
            acceptedButtons: Qt.LeftButton | Qt.RightButton
            hoverEnabled: true
            cursorShape: Qt.PointingHandCursor
            onClicked: function(m) {
                if (m.button === Qt.RightButton) {
                    cwCtxMenu.popup();
                    return;
                }
                card.playItem(card.itemData);
            }
        }

        Menu {
            id: cwCtxMenu
            background: GlassPanel {
                elevation: "floating"
                accentRim: true
                panelRadius: 12
            }
            MenuItem {
                text: "Resume Playback"
                onTriggered: card.playItem(card.itemData)
            }
            MenuItem {
                text: "Remove from Continue Watching"
                onTriggered: card.removeItem(card.itemData.id)
            }
        }

        Item {
            id: thumbBox
            z: 5
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            height: 146

            Rectangle {
                anchors.fill: parent
                radius: 12
                color: Theme.dark ? "#13141B" : "#1F2430"
                border.width: card.isHovered ? 1.5 : 0
                border.color: Theme.borderGold

                Image {
                    anchors.fill: parent
                    source: App.thumbSource(card.itemData.hero_image || card.itemData.card_image || "")
                    fillMode: Image.PreserveAspectCrop
                    clip: true
                    asynchronous: true
                    smooth: true
                    sourceSize.width: 520
                    sourceSize.height: 300
                }

                Rectangle {
                    anchors.fill: parent
                    radius: 12
                    color: Qt.rgba(0, 0, 0, card.isHovered ? 0.28 : 0.10)
                }

                Rectangle {
                    anchors.centerIn: parent
                    width: 44
                    height: 44
                    radius: 22
                    opacity: card.isHovered ? 1.0 : 0.85
                    gradient: Gradient {
                        GradientStop { position: 0.0; color: Theme.ctaStart }
                        GradientStop { position: 1.0; color: Theme.ctaEnd }
                    }
                    border.width: 1.5
                    border.color: Qt.rgba(1, 1, 1, 0.88)
                    scale: card.isHovered ? 1.08 : 0.92
                    Behavior on scale { NumberAnimation { duration: 150 } }

                    AuroraIcon {
                        anchors.centerIn: parent
                        anchors.horizontalCenterOffset: 2
                        name: "play"
                        iconSize: 15
                        color: Theme.ctaInk
                    }
                }

                // Remove X glass button (hover only)
                Rectangle {
                    z: 5
                    visible: card.isHovered
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 8
                    width: 26
                    height: 26
                    radius: 13
                    color: removeMouse.containsMouse ? Qt.rgba(0.86, 0.15, 0.15, 0.85) : Qt.rgba(0.05, 0.06, 0.09, 0.78)

                    AuroraIcon {
                        anchors.centerIn: parent
                        name: "close"
                        iconSize: 11
                        color: "#F8FAFC"
                    }

                    MouseArea {
                        id: removeMouse
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: function(m) {
                            m.accepted = true;
                            card.removeItem(card.itemData.id);
                        }
                    }
                }

                // Thin Inset Gold Progress Filament
                Rectangle {
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.bottom: parent.bottom
                    anchors.leftMargin: 8
                    anchors.rightMargin: 8
                    anchors.bottomMargin: 7
                    height: 3.5
                    radius: 2
                    color: Qt.rgba(1, 1, 1, 0.24)

                    Rectangle {
                        height: parent.height
                        radius: 2
                        width: parent.width * card.ratio
                        gradient: Gradient {
                            orientation: Gradient.Horizontal
                            GradientStop { position: 0.0; color: Theme.ctaStart }
                            GradientStop { position: 1.0; color: Theme.ctaEnd }
                        }
                    }
                }
            }
        }

        Column {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: thumbBox.bottom
            anchors.leftMargin: 2
            anchors.rightMargin: 2
            anchors.topMargin: 8
            spacing: 2

            Text {
                width: parent.width
                text: card.itemData.title || ""
                font.family: Theme.fontSans
                font.pixelSize: 13
                font.weight: Font.Bold
                color: Theme.text
                elide: Text.ElideRight
            }

            Text {
                width: parent.width
                text: card.timeLeft + (card.watchedPct > 0 ? " \u2022 " + card.watchedPct + "%" : "")
                font.family: Theme.fontSans
                font.pixelSize: 11
                color: Theme.muted
                elide: Text.ElideRight
            }
        }
    }
}
