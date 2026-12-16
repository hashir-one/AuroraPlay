import QtQuick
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

    width: 290
    height: 202

    scale: hoverArea.containsMouse ? 1.024 : 1.0
    Behavior on scale { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }

    GlassPanel {
        anchors.fill: parent
        panelRadius: 16
        lightweight: true
        highlighted: hoverArea.containsMouse
        strong: true

        Item {
            id: thumbBox
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 7
            height: 142

            Rectangle {
                anchors.fill: parent
                radius: 11
                color: Theme.dark ? "#13141B" : "#1F2430"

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
                    color: Qt.rgba(0, 0, 0, hoverArea.containsMouse ? 0.28 : 0.14)
                }

                Rectangle {
                    anchors.centerIn: parent
                    width: 46
                    height: 46
                    radius: 23
                    gradient: Gradient {
                        GradientStop { position: 0.0; color: Theme.ctaStart }
                        GradientStop { position: 1.0; color: Theme.ctaEnd }
                    }
                    border.width: 1.5
                    border.color: Qt.rgba(1, 1, 1, 0.88)
                    scale: hoverArea.containsMouse ? 1.08 : 0.94
                    Behavior on scale { NumberAnimation { duration: 150 } }

                    Text {
                        anchors.centerIn: parent
                        anchors.horizontalCenterOffset: 2
                        text: "\u25B6"
                        font.pixelSize: 15
                        color: Theme.ctaInk
                    }
                }

                // Remove X glass button
                Rectangle {
                    visible: hoverArea.containsMouse
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 8
                    width: 26
                    height: 26
                    radius: 13
                    color: Qt.rgba(0.05, 0.06, 0.09, 0.78)
                    border.width: 1
                    border.color: Qt.rgba(1, 1, 1, 0.28)

                    Text {
                        anchors.centerIn: parent
                        text: "\u2715"
                        font.pixelSize: 11
                        color: "#F8FAFC"
                    }

                    MouseArea {
                        anchors.fill: parent
                        cursorShape: Qt.PointingHandCursor
                        onClicked: function(m) {
                            m.accepted = true;
                            card.removeItem(card.itemData.id);
                        }
                    }
                }

                // Watched percentage pill bottom-left
                Rectangle {
                    visible: card.watchedPct > 0
                    anchors.left: parent.left
                    anchors.bottom: parent.bottom
                    anchors.leftMargin: 8
                    anchors.bottomMargin: 14
                    radius: 6
                    height: 19
                    width: pctTxt.implicitWidth + 10
                    color: Qt.rgba(0.04, 0.05, 0.08, 0.80)
                    border.width: 1
                    border.color: Qt.rgba(1, 1, 1, 0.18)
                    Text {
                        id: pctTxt
                        anchors.centerIn: parent
                        text: card.watchedPct + "%"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        color: Theme.ctaStart
                    }
                }

                // Glowing Inset Gold Progress Filament
                Rectangle {
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.bottom: parent.bottom
                    anchors.leftMargin: 7
                    anchors.rightMargin: 7
                    anchors.bottomMargin: 6
                    height: 4
                    radius: 2
                    color: Qt.rgba(1, 1, 1, 0.22)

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
            anchors.margins: 10
            anchors.topMargin: 6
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
                text: card.timeLeft + (card.itemData.best_quality_label ? " \u2022 " + card.itemData.best_quality_label : "")
                font.family: Theme.fontSans
                font.pixelSize: 12
                color: Theme.goldBright
                elide: Text.ElideRight
            }
        }

        MouseArea {
            id: hoverArea
            anchors.fill: parent
            hoverEnabled: true
            cursorShape: Qt.PointingHandCursor
            onClicked: card.playItem(card.itemData)
        }
    }
}
