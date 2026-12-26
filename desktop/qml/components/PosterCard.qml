import QtQuick
import QtQuick.Controls
import "../theme"

Item {
    id: card
    property var itemData: ({})
    property real cardWidth: 180
    property bool hoverEnabled: true
    signal openDetail(var titleObj)
    signal quickPlay(var titleObj)

    readonly property bool isHovered: hoverEnabled && (hoverArea.containsMouse || bmMouse.containsMouse || qpMouse.containsMouse)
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
        panelRadius: 14
        elevation: "flat"
        highlighted: false

        MouseArea {
            id: hoverArea
            anchors.fill: parent
            z: 0
            acceptedButtons: Qt.LeftButton | Qt.RightButton
            hoverEnabled: true
            cursorShape: Qt.PointingHandCursor
            onClicked: function(m) {
                if (m.button === Qt.RightButton) {
                    cardCtxMenu.popup();
                    return;
                }
                card.openDetail(card.itemData);
            }
        }

        Menu {
            id: cardCtxMenu
            background: GlassPanel {
                elevation: "floating"
                accentRim: true
                panelRadius: 12
            }
            MenuItem {
                enabled: (card.itemData.best_stream_url || "") !== ""
                text: "Play Now"
                onTriggered: card.quickPlay(card.itemData)
            }
            MenuItem {
                text: "Open Details & Editions"
                onTriggered: card.openDetail(card.itemData)
            }
            MenuItem {
                text: !!card.itemData.in_my_list ? "Remove from My List" : "Add to My List"
                onTriggered: App.toggleWatchlist(card.itemData.id, !!card.itemData.in_my_list)
            }
            MenuItem {
                enabled: App.vlc.available && (card.itemData.best_stream_url || "") !== ""
                text: "Open in VLC"
                onTriggered: App.playStreamInVlc(
                    card.itemData.id || 0,
                    card.itemData.best_msg_id || 0,
                    card.itemData.best_stream_url || "",
                    card.rawTitle,
                    card.itemData.best_file_name || ""
                )
            }
        }

        Item {
            id: posterWrap
            z: 5
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 0
            height: card.posterHeight

            Rectangle {
                anchors.fill: parent
                radius: 12
                color: Theme.dark ? "#13141B" : "#E5E0D5"
                border.width: card.isHovered ? 1.5 : 0
                border.color: Theme.borderGold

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

                // Minimal corner 4K tag only at rest; 1080p/720p appear on hover
                Rectangle {
                    visible: card.qBadge === "4K HEVC" || (card.isHovered && card.qBadge !== "")
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 8
                    radius: 6
                    height: 20
                    width: qTxt.implicitWidth + 12
                    color: Qt.rgba(0.03, 0.04, 0.07, 0.72)
                    border.width: card.qBadge === "4K HEVC" ? 1 : 0
                    border.color: Theme.borderGold

                    Text {
                        id: qTxt
                        anchors.centerIn: parent
                        text: card.qBadge === "4K HEVC" ? "4K" : card.qBadge
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        color: Theme.ctaStart
                    }
                }

                // Top-left Watchlist Bookmark Pill (only when saved or hovered)
                Rectangle {
                    z: 5
                    visible: (card.itemData.id || 0) > 0 && (card.isHovered || !!card.itemData.in_my_list)
                    anchors.left: parent.left
                    anchors.top: parent.top
                    anchors.margins: 8
                    width: 26
                    height: 26
                    radius: 13
                    color: !!card.itemData.in_my_list ? Theme.gold : Qt.rgba(0.05, 0.06, 0.09, 0.76)
                    scale: bmMouse.containsMouse ? 1.10 : 1.0
                    Behavior on scale { NumberAnimation { duration: 120 } }

                    AuroraIcon {
                        anchors.centerIn: parent
                        name: "star"
                        filled: !!card.itemData.in_my_list
                        iconSize: 12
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

                // Bottom-left Type badge (hover-only to avoid badge soup at rest)
                Rectangle {
                    visible: card.isHovered
                    anchors.left: parent.left
                    anchors.bottom: parent.bottom
                    anchors.margins: 8
                    radius: 6
                    height: 20
                    width: typeTxt.implicitWidth + 12
                    color: Qt.rgba(0.04, 0.05, 0.08, 0.74)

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
                    z: 5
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
                        id: qpMouse
                        anchors.fill: parent
                        hoverEnabled: true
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
            anchors.leftMargin: 2
            anchors.rightMargin: 2
            anchors.top: posterWrap.bottom
            anchors.topMargin: 8
            spacing: 2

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
    }
}
