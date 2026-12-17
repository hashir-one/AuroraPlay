import QtQuick
import "../theme"

Item {
    id: card
    property var itemData: ({})
    property real cardWidth: 180
    property bool hoverEnabled: true
    signal openDetail(var titleObj)
    signal quickPlay(var titleObj)

    readonly property bool isHovered: hoverEnabled && hoverArea.containsMouse
    readonly property int posterHeight: Math.round(cardWidth * 1.355)
    readonly property string rawTitle: itemData.title || "Untitled"
    readonly property string qBadge: {
        var q = String(itemData.best_quality_label || "").toUpperCase();
        if (q.indexOf("2160") >= 0 || q.indexOf("4K") >= 0) return "4K HEVC";
        if (q.indexOf("1080") >= 0) return "1080p";
        if (q.indexOf("720") >= 0) return "720p";
        return "";
    }
    readonly property string monogram: {
        var words = rawTitle.trim().split(/\s+/);
        if (words.length >= 2) return (words[0][0] + words[1][0]).toUpperCase();
        return rawTitle.slice(0, 2).toUpperCase();
    }

    width: cardWidth
    height: posterHeight + 74

    scale: isHovered ? 1.028 : 1.0
    Behavior on scale { NumberAnimation { duration: 150; easing.type: Easing.OutCubic } }

    GlassPanel {
        id: frame
        anchors.fill: parent
        panelRadius: 16
        lightweight: true
        highlighted: card.isHovered
        strong: true

        Item {
            id: posterWrap
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 7
            height: card.posterHeight

            Rectangle {
                anchors.fill: parent
                radius: 11
                color: Theme.dark ? "#13141B" : "#E5E0D5"

                Text {
                    anchors.centerIn: parent
                    visible: posterImg.status !== Image.Ready
                    text: card.monogram
                    font.family: Theme.fontSans
                    font.pixelSize: 28
                    font.weight: Font.Black
                    color: Theme.goldBright
                }

                Image {
                    id: posterImg
                    anchors.fill: parent
                    source: App.thumbSource(card.itemData.card_image || "")
                    fillMode: Image.PreserveAspectCrop
                    clip: true
                    asynchronous: true
                    smooth: true
                    sourceSize.width: 320
                    sourceSize.height: 480
                    opacity: status === Image.Ready ? 1.0 : 0.0
                    Behavior on opacity { NumberAnimation { duration: 140 } }
                }

                // Bottom scrim for clean readability
                Rectangle {
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.bottom: parent.bottom
                    height: 70
                    gradient: Gradient {
                        GradientStop { position: 0.0; color: "transparent" }
                        GradientStop { position: 1.0; color: Qt.rgba(0, 0, 0, 0.62) }
                    }
                }

                // Top-left Quality pill
                Rectangle {
                    visible: card.qBadge !== ""
                    anchors.left: parent.left
                    anchors.top: parent.top
                    anchors.margins: 8
                    radius: 7
                    height: 22
                    width: qTxt.implicitWidth + 14
                    gradient: Gradient {
                        GradientStop { position: 0.0; color: Theme.ctaStart }
                        GradientStop { position: 1.0; color: Theme.ctaMid }
                    }
                    border.width: 1
                    border.color: Qt.rgba(1, 1, 1, 0.72)

                    Text {
                        id: qTxt
                        anchors.centerIn: parent
                        text: card.qBadge
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        color: Theme.ctaInk
                    }
                }

                // Top-right Watchlist Bookmark Pill (matching Android PosterCard!)
                Rectangle {
                    visible: (card.itemData.id || 0) > 0 && (card.isHovered || !!card.itemData.in_my_list)
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 8
                    width: 28
                    height: 28
                    radius: 14
                    color: !!card.itemData.in_my_list ? Theme.gold : Qt.rgba(0.05, 0.06, 0.09, 0.78)
                    border.width: 1
                    border.color: !!card.itemData.in_my_list ? Theme.ctaStart : Theme.borderGold
                    scale: bmMouse.containsMouse ? 1.10 : 1.0
                    Behavior on scale { NumberAnimation { duration: 120 } }

                    AuroraIcon {
                        anchors.centerIn: parent
                        name: "star"
                        filled: !!card.itemData.in_my_list
                        iconSize: 13
                        color: !!card.itemData.in_my_list ? Theme.ctaInk : "#F8FAFC"
                    }

                    MouseArea {
                        id: bmMouse
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: function(m) {
                            m.accepted = true;
                            App.toggleWatchlist(card.itemData.id, !!card.itemData.in_my_list);
                        }
                    }
                }

                // Bottom-left Type badge
                Rectangle {
                    anchors.left: parent.left
                    anchors.bottom: parent.bottom
                    anchors.margins: 8
                    radius: 6
                    height: 20
                    width: typeTxt.implicitWidth + 12
                    color: Qt.rgba(0.04, 0.05, 0.08, 0.74)
                    border.width: 1
                    border.color: Qt.rgba(1, 1, 1, 0.22)

                    Text {
                        id: typeTxt
                        anchors.centerIn: parent
                        text: card.itemData.media_type === "series" ? "Series" : "Movie"
                        font.family: Theme.fontSans
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        color: "#F8FAFC"
                    }
                }

                // Quick Play button on hover
                Rectangle {
                    opacity: card.isHovered && (card.itemData.best_stream_url || "") !== "" ? 1.0 : 0.0
                    visible: opacity > 0.01
                    Behavior on opacity { NumberAnimation { duration: 150 } }
                    anchors.centerIn: parent
                    width: 48
                    height: 48
                    radius: 24
                    gradient: Gradient {
                        GradientStop { position: 0.0; color: Theme.ctaStart }
                        GradientStop { position: 1.0; color: Theme.ctaEnd }
                    }
                    border.width: 1.5
                    border.color: Qt.rgba(1, 1, 1, 0.90)

                    AuroraIcon {
                        anchors.centerIn: parent
                        anchors.horizontalCenterOffset: 2
                        name: "play"
                        iconSize: 16
                        color: Theme.ctaInk
                    }

                    MouseArea {
                        anchors.fill: parent
                        cursorShape: Qt.PointingHandCursor
                        onClicked: function(mouse) {
                            mouse.accepted = true;
                            card.quickPlay(card.itemData);
                        }
                    }
                }
            }
        }

        Column {
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.bottom: parent.bottom
            anchors.margins: 10
            anchors.top: posterWrap.bottom
            anchors.topMargin: 6
            spacing: 3

            Text {
                width: parent.width
                text: card.rawTitle
                font.family: Theme.fontSans
                font.pixelSize: 13
                font.weight: Font.Bold
                color: Theme.text
                elide: Text.ElideRight
            }

            Row {
                width: parent.width
                spacing: 6

                Text {
                    text: card.itemData.year > 0 ? String(card.itemData.year) : ""
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    color: Theme.muted
                    visible: text !== ""
                }

                Row {
                    visible: (card.itemData.rating || 0) > 0
                    spacing: 4
                    AuroraIcon {
                        anchors.verticalCenter: parent.verticalCenter
                        name: "star"
                        filled: true
                        iconSize: 11
                        color: Theme.goldBright
                    }
                    Text {
                        anchors.verticalCenter: parent.verticalCenter
                        text: Number(card.itemData.rating || 0).toFixed(1)
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        font.weight: Font.DemiBold
                        color: Theme.goldBright
                    }
                }
            }
        }

        MouseArea {
            id: hoverArea
            anchors.fill: parent
            hoverEnabled: true
            cursorShape: Qt.PointingHandCursor
            onClicked: card.openDetail(card.itemData)
        }
    }
}
