import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Item {
    id: homePage
    signal openTitle(var titleObj)
    signal openGenre(string genreName)
    signal browseSection(string mediaType)

    function playQuick(item) {
        if (!item || !item.best_stream_url) {
            homePage.openTitle(item);
            return;
        }
        App.playMedia(
            item.id || 0,
            item.best_msg_id || item.resume_msg_id || 0,
            item.title || "AuroraPlay",
            (item.best_quality_label || ""),
            item.best_stream_url || "",
            item.best_download_url || "",
            item.best_file_name || "video.mkv",
            item.best_quality_label || "",
            item.card_image || "",
            (item.resume_position_ms || 0) / 1000.0
        );
    }

    readonly property bool emptyCatalog: App.recentlyAdded.length === 0 && App.movies.length === 0 && App.series.length === 0

    ScrollView {
        id: homeScroll
        anchors.fill: parent
        contentWidth: availableWidth
        contentHeight: homeCol.implicitHeight + 24
        clip: true

        ColumnLayout {
            id: homeCol
            width: Math.max(320, homeScroll.availableWidth - 48)
            x: 24
            spacing: 26

            Item { Layout.preferredHeight: 6 }

            // Featured Hero Billboard with Watchlist Bookmark
            GlassPanel {
                visible: !!(App.featured && App.featured.title)
                Layout.fillWidth: true
                Layout.preferredHeight: 360
                panelRadius: 22
                strong: true
                accentRim: true

                Rectangle {
                    anchors.fill: parent
                    anchors.margins: 8
                    radius: 16
                    color: "#0C0D12"
                    clip: true

                    Image {
                        id: heroBgImg
                        anchors.fill: parent
                        source: App.thumbSource(App.featured.hero_image || App.featured.card_image || "")
                        fillMode: Image.PreserveAspectCrop
                        asynchronous: true
                        smooth: true
                        sourceSize.width: 1280
                        sourceSize.height: 720
                    }

                    Rectangle {
                        anchors.fill: parent
                        gradient: Gradient {
                            orientation: Gradient.Horizontal
                            GradientStop { position: 0.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.92) }
                            GradientStop { position: 0.48; color: Qt.rgba(0.03, 0.04, 0.06, 0.72) }
                            GradientStop { position: 1.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.16) }
                        }
                    }

                    // Top-right Hero Watchlist Heart/Bookmark pill
                    Rectangle {
                        anchors.right: parent.right
                        anchors.top: parent.top
                        anchors.margins: 18
                        width: 40
                        height: 40
                        radius: 20
                        color: !!App.featured.in_my_list ? Theme.gold : Qt.rgba(0.05, 0.06, 0.09, 0.72)
                        border.width: 1
                        border.color: !!App.featured.in_my_list ? Theme.ctaStart : Theme.borderGold
                        scale: heroBmMouse.containsMouse ? 1.08 : 1.0
                        Behavior on scale { NumberAnimation { duration: 120 } }

                        Text {
                            anchors.centerIn: parent
                            text: !!App.featured.in_my_list ? "\u2605" : "\u2606"
                            font.pixelSize: 16
                            color: !!App.featured.in_my_list ? Theme.ctaInk : "#FFFFFF"
                        }

                        MouseArea {
                            id: heroBmMouse
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: App.toggleWatchlist(App.featured.id, !!App.featured.in_my_list)
                        }
                    }

                    ColumnLayout {
                        anchors.left: parent.left
                        anchors.bottom: parent.bottom
                        anchors.top: parent.top
                        anchors.margins: 30
                        width: Math.min(640, parent.width - 80)
                        spacing: 12

                        Item { Layout.fillHeight: true }

                        Row {
                            spacing: 8
                            Rectangle {
                                visible: (App.featured.year || 0) > 0
                                height: 24
                                width: yrTxt.implicitWidth + 16
                                radius: 12
                                color: Qt.rgba(1, 1, 1, 0.14)
                                border.width: 1
                                border.color: Qt.rgba(1, 1, 1, 0.24)
                                Text { id: yrTxt; anchors.centerIn: parent; text: String(App.featured.year || ""); font.family: Theme.fontSans; font.pixelSize: 12; font.weight: Font.Bold; color: "#F8FAFC" }
                            }
                            Rectangle {
                                visible: (App.featured.best_quality_label || "") !== ""
                                height: 24
                                width: fqTxt.implicitWidth + 18
                                radius: 12
                                gradient: Gradient {
                                    GradientStop { position: 0.0; color: Theme.ctaStart }
                                    GradientStop { position: 1.0; color: Theme.ctaMid }
                                }
                                Text { id: fqTxt; anchors.centerIn: parent; text: String(App.featured.best_quality_label || ""); font.family: Theme.fontMono; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.ctaInk }
                            }
                            Rectangle {
                                visible: (App.featured.rating || 0) > 0
                                height: 24
                                width: rtTxt.implicitWidth + 16
                                radius: 12
                                color: Qt.rgba(1, 1, 1, 0.14)
                                Text { id: rtTxt; anchors.centerIn: parent; text: "\u2605 " + Number(App.featured.rating || 0).toFixed(1); font.family: Theme.fontSans; font.pixelSize: 12; font.weight: Font.Bold; color: Theme.ctaStart }
                            }
                        }

                        Text {
                            Layout.fillWidth: true
                            text: App.featured.title || ""
                            font.family: Theme.fontSans
                            font.pixelSize: 32
                            font.weight: Font.Black
                            color: "#FFFFFF"
                            maximumLineCount: 2
                            wrapMode: Text.WordWrap
                            elide: Text.ElideRight
                        }

                        Text {
                            Layout.fillWidth: true
                            text: App.featured.overview || ""
                            font.family: Theme.fontSans
                            font.pixelSize: 14
                            color: "#E2E8F0"
                            maximumLineCount: 2
                            wrapMode: Text.WordWrap
                            elide: Text.ElideRight
                        }

                        Flow {
                            Layout.fillWidth: true
                            spacing: 10

                            GoldButton {
                                text: "Play in Theater"
                                iconGlyph: "\u25B6"
                                onClicked: homePage.playQuick(App.featured)
                            }

                            GoldButton {
                                text: "Editions & Info"
                                variant: "heroGlass"
                                onClicked: homePage.openTitle(App.featured)
                            }

                            GoldButton {
                                visible: App.vlc.available && (App.featured.best_stream_url || "") !== ""
                                text: "Open VLC"
                                variant: "heroGlass"
                                onClicked: App.openUrlInVlc(App.featured.best_stream_url, App.featured.title)
                            }
                        }
                    }
                }
            }

            // Empty Catalog Sync Card (matching Android HomeScreen.kt)
            GlassPanel {
                visible: homePage.emptyCatalog && !App.homeLoading
                Layout.fillWidth: true
                Layout.preferredHeight: 170
                panelRadius: 20
                strong: true
                accentRim: true

                ColumnLayout {
                    anchors.centerIn: parent
                    width: Math.min(540, parent.width - 48)
                    spacing: 10

                    Text {
                        Layout.alignment: Qt.AlignHCenter
                        text: "No movies indexed yet"
                        font.family: Theme.fontSans
                        font.pixelSize: 20
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        Layout.alignment: Qt.AlignHCenter
                        Layout.fillWidth: true
                        horizontalAlignment: Text.AlignHCenter
                        text: "Sync LOG_CHANNEL now to backfill existing Telegram channel media into your desktop library."
                        wrapMode: Text.WordWrap
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        color: Theme.muted
                    }
                    GoldButton {
                        Layout.alignment: Qt.AlignHCenter
                        text: App.syncingCatalog ? "Syncing..." : "Sync LOG_CHANNEL"
                        enabledBtn: !App.syncingCatalog
                        onClicked: App.syncCatalogFromServer()
                    }
                }
            }

            // Liquid Glass Genre Pills Row
            Flickable {
                visible: App.genres.length > 0
                Layout.fillWidth: true
                Layout.preferredHeight: 38
                contentWidth: gRow.implicitWidth
                clip: true

                Row {
                    id: gRow
                    spacing: 8
                    Repeater {
                        model: App.genres
                        delegate: GlassPanel {
                            height: 34
                            width: gTxt.implicitWidth + 26
                            panelRadius: 17
                            lightweight: true
                            strong: true
                            highlighted: gMouse.containsMouse
                            interactiveLift: true

                            Text {
                                id: gTxt
                                anchors.centerIn: parent
                                text: modelData
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                font.weight: Font.Bold
                                color: gMouse.containsMouse ? Theme.goldBright : Theme.textSub
                            }

                            MouseArea {
                                id: gMouse
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: homePage.openGenre(modelData)
                            }
                        }
                    }
                }
            }

            // Continue Watching rail
            ColumnLayout {
                visible: App.continueWatching.length > 0
                Layout.fillWidth: true
                spacing: 12

                Text {
                    text: "Continue Watching"
                    font.family: Theme.fontSans
                    font.pixelSize: 19
                    font.weight: Font.Black
                    color: Theme.text
                }

                ListView {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 218
                    orientation: ListView.Horizontal
                    spacing: 14
                    clip: true
                    cacheBuffer: 960
                    model: App.continueWatching

                    delegate: ContinueCard {
                        itemData: modelData
                        onPlayItem: function(item) { homePage.playQuick(item); }
                        onRemoveItem: function(titleId) { App.removeContinueWatching(titleId); }
                    }
                }
            }

            // My List Shelf
            ColumnLayout {
                visible: App.myList.length > 0
                Layout.fillWidth: true
                spacing: 12

                Text {
                    text: "My List"
                    font.family: Theme.fontSans
                    font.pixelSize: 19
                    font.weight: Font.Black
                    color: Theme.text
                }

                ListView {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 322
                    orientation: ListView.Horizontal
                    spacing: 14
                    clip: true
                    cacheBuffer: 960
                    model: App.myList
                    delegate: PosterCard {
                        itemData: modelData
                        onOpenDetail: function(t) { homePage.openTitle(t); }
                        onQuickPlay: function(t) { homePage.playQuick(t); }
                    }
                }
            }

            // Recently Added Shelf
            ColumnLayout {
                visible: App.recentlyAdded.length > 0
                Layout.fillWidth: true
                spacing: 12

                RowLayout {
                    Layout.fillWidth: true
                    Text {
                        text: "Recently Added"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Item { Layout.fillWidth: true }
                    GoldButton {
                        text: "Browse Library"
                        variant: "glass"
                        compact: true
                        onClicked: homePage.browseSection("")
                    }
                }

                ListView {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 322
                    orientation: ListView.Horizontal
                    spacing: 14
                    clip: true
                    cacheBuffer: 960
                    model: App.recentlyAdded
                    delegate: PosterCard {
                        itemData: modelData
                        onOpenDetail: function(t) { homePage.openTitle(t); }
                        onQuickPlay: function(t) { homePage.playQuick(t); }
                    }
                }
            }

            // Movies Shelf
            ColumnLayout {
                visible: App.movies.length > 0
                Layout.fillWidth: true
                spacing: 12

                RowLayout {
                    Layout.fillWidth: true
                    Text {
                        text: "Movies"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Item { Layout.fillWidth: true }
                    GoldButton {
                        text: "All Movies"
                        variant: "glass"
                        compact: true
                        onClicked: homePage.browseSection("movie")
                    }
                }

                ListView {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 322
                    orientation: ListView.Horizontal
                    spacing: 14
                    clip: true
                    cacheBuffer: 960
                    model: App.movies
                    delegate: PosterCard {
                        itemData: modelData
                        onOpenDetail: function(t) { homePage.openTitle(t); }
                        onQuickPlay: function(t) { homePage.playQuick(t); }
                    }
                }
            }

            // TV Series Shelf
            ColumnLayout {
                visible: App.series.length > 0
                Layout.fillWidth: true
                spacing: 12

                RowLayout {
                    Layout.fillWidth: true
                    Text {
                        text: "TV Series"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Item { Layout.fillWidth: true }
                    GoldButton {
                        text: "All Series"
                        variant: "glass"
                        compact: true
                        onClicked: homePage.browseSection("series")
                    }
                }

                ListView {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 322
                    orientation: ListView.Horizontal
                    spacing: 14
                    clip: true
                    cacheBuffer: 960
                    model: App.series
                    delegate: PosterCard {
                        itemData: modelData
                        onOpenDetail: function(t) { homePage.openTitle(t); }
                        onQuickPlay: function(t) { homePage.playQuick(t); }
                    }
                }
            }

            Item { Layout.preferredHeight: 24 }
        }
    }

    SmoothScrollBehavior {
        anchors.fill: homeScroll
        target: homeScroll.contentItem
    }
}
