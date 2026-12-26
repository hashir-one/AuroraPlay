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
    signal openMusic()

    function playQuick(item) {
        if (!item) return;
        if (!App.playTitleQuick(item)) {
            homePage.openTitle(item);
        }
    }

    readonly property bool emptyCatalog: App.recentlyAdded.length === 0 && App.movies.length === 0 && App.series.length === 0

    ScrollView {
        id: homeScroll
        anchors.fill: parent
        contentWidth: availableWidth
        contentHeight: homeCol.implicitHeight + 24
        clip: true
        ScrollBar.vertical.policy: ScrollBar.AsNeeded

        Column {
            id: homeCol
            width: Math.max(320, homeScroll.availableWidth - 56)
            x: 28
            spacing: 28

            Item { width: 1; height: 2 }

            // Full-bleed Featured Cinema Spotlight Showcase (no nested outer box border)
            Item {
                visible: !!(App.featured && App.featured.title)
                width: parent.width
                height: Math.max(290, Math.min(352, Math.round(homePage.height * 0.41)))

                RoundedSurface {
                    anchors.fill: parent
                    cornerRadius: 20

                    Rectangle {
                        anchors.fill: parent
                        color: "#0C0D12"
                    }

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
                            GradientStop { position: 0.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.94) }
                            GradientStop { position: 0.52; color: Qt.rgba(0.03, 0.04, 0.06, 0.72) }
                            GradientStop { position: 1.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.24) }
                        }
                    }

                    Rectangle {
                        anchors.fill: parent
                        gradient: Gradient {
                            orientation: Gradient.Vertical
                            GradientStop { position: 0.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.14) }
                            GradientStop { position: 0.65; color: Qt.rgba(0.03, 0.04, 0.06, 0.16) }
                            GradientStop { position: 1.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.86) }
                        }
                    }
                }

                // Subtle hairline outer rim
                Rectangle {
                    anchors.fill: parent
                    radius: 20
                    color: "transparent"
                    border.width: 1
                    border.color: Theme.dark ? Qt.rgba(1, 1, 1, 0.14) : Qt.rgba(0, 0, 0, 0.10)
                }

                RowLayout {
                    anchors.fill: parent
                    anchors.margins: 28
                    spacing: 24

                    // Left Spotlight Metadata & Minimal Primary Actions
                    Item {
                        Layout.fillWidth: true
                        Layout.fillHeight: true

                        Column {
                            anchors.left: parent.left
                            anchors.right: parent.right
                            anchors.bottom: parent.bottom
                            spacing: 9

                            Flow {
                                width: parent.width
                                spacing: 8

                                Rectangle {
                                    height: 22
                                    width: spotRow.implicitWidth + 16
                                    radius: 11
                                    color: Qt.rgba(0.83, 0.69, 0.22, 0.24)
                                    border.width: 1
                                    border.color: Theme.borderGold
                                    Row {
                                        id: spotRow
                                        anchors.centerIn: parent
                                        spacing: 5
                                        AuroraIcon {
                                            anchors.verticalCenter: parent.verticalCenter
                                            name: "sparkles"
                                            iconSize: 10
                                            color: Theme.ctaStart
                                        }
                                        Text {
                                            anchors.verticalCenter: parent.verticalCenter
                                            text: "SPOTLIGHT"
                                            font.family: Theme.fontMono
                                            font.pixelSize: 10
                                            font.weight: Font.Bold
                                            font.letterSpacing: 0.8
                                            color: Theme.ctaStart
                                        }
                                    }
                                }
                                Text {
                                    visible: (App.featured.year || 0) > 0
                                    anchors.verticalCenter: undefined
                                    height: 22
                                    verticalAlignment: Text.AlignVCenter
                                    text: String(App.featured.year || "")
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: "#E2E8F0"
                                }
                                Rectangle {
                                    visible: (App.featured.best_quality_label || "") !== ""
                                    height: 22
                                    width: fqTxt.implicitWidth + 14
                                    radius: 11
                                    gradient: Gradient {
                                        GradientStop { position: 0.0; color: Theme.ctaStart }
                                        GradientStop { position: 1.0; color: Theme.ctaMid }
                                    }
                                    Text { id: fqTxt; anchors.centerIn: parent; text: String(App.featured.best_quality_label || ""); font.family: Theme.fontMono; font.pixelSize: 10; font.weight: Font.Bold; color: Theme.ctaInk }
                                }
                                Row {
                                    visible: (App.featured.rating || 0) > 0
                                    height: 22
                                    spacing: 4
                                    AuroraIcon {
                                        anchors.verticalCenter: parent.verticalCenter
                                        name: "star"
                                        filled: true
                                        iconSize: 11
                                        color: Theme.ctaStart
                                    }
                                    Text {
                                        anchors.verticalCenter: parent.verticalCenter
                                        text: Number(App.featured.rating || 0).toFixed(1)
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: Font.Bold
                                        color: Theme.ctaStart
                                    }
                                }
                            }

                            Text {
                                width: Math.min(580, parent.width)
                                text: App.featured.title || ""
                                font.family: Theme.fontSans
                                font.pixelSize: homeCol.width < 760 ? 28 : 34
                                font.weight: Font.Black
                                color: "#FFFFFF"
                                maximumLineCount: 2
                                wrapMode: Text.WordWrap
                                elide: Text.ElideRight
                            }

                            Text {
                                width: Math.min(560, parent.width)
                                text: App.featured.overview || ""
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                color: "#E2E8F0"
                                maximumLineCount: 2
                                wrapMode: Text.WordWrap
                                elide: Text.ElideRight
                            }

                            Flow {
                                width: parent.width
                                topPadding: 6
                                spacing: 10

                                GoldButton {
                                    text: "Play"
                                    iconName: "play"
                                    compact: true
                                    onClicked: homePage.playQuick(App.featured)
                                }

                                GoldButton {
                                    text: "Details"
                                    variant: "heroGlass"
                                    compact: true
                                    onClicked: homePage.openTitle(App.featured)
                                }

                                GoldButton {
                                    iconName: "star"
                                    iconOnly: true
                                    iconFilled: !!App.featured.in_my_list
                                    variant: !!App.featured.in_my_list ? "gold" : "heroGlass"
                                    compact: true
                                    onClicked: App.toggleWatchlist(App.featured.id, !!App.featured.in_my_list)
                                    ToolTip.visible: false
                                }

                                GoldButton {
                                    id: heroMoreBtn
                                    iconName: "more"
                                    iconOnly: true
                                    variant: "heroGlass"
                                    compact: true
                                    onClicked: heroMoreMenu.popup(heroMoreBtn)
                                }

                                Menu {
                                    id: heroMoreMenu
                                    background: GlassPanel {
                                        elevation: "floating"
                                        accentRim: true
                                        panelRadius: 12
                                    }
                                    MenuItem {
                                        enabled: App.vlc.available && (App.featured.best_stream_url || "") !== ""
                                        text: "Open in VLC"
                                        onTriggered: App.playStreamInVlc(
                                            App.featured.id || 0,
                                            App.featured.best_msg_id || 0,
                                            App.featured.best_stream_url || "",
                                            App.featured.title || "AuroraPlay",
                                            App.featured.best_file_name || ""
                                        )
                                    }
                                    MenuItem {
                                        text: App.homeLoading ? "Syncing Home..." : "Refresh Library"
                                        onTriggered: App.refreshHome()
                                    }
                                }
                            }
                        }
                    }

                    // Right Framed Poster Key-Art Card on Desktop widths
                    Item {
                        visible: homeCol.width >= 860 && (App.featured.card_image || "") !== ""
                        Layout.preferredWidth: 132
                        Layout.preferredHeight: 192
                        Layout.alignment: Qt.AlignBottom | Qt.AlignRight

                        RoundedSurface {
                            anchors.fill: parent
                            cornerRadius: 12

                            Image {
                                anchors.fill: parent
                                source: App.thumbSource(App.featured.card_image || "")
                                fillMode: Image.PreserveAspectCrop
                                asynchronous: true
                                smooth: true
                                sourceSize.width: 320
                                sourceSize.height: 480
                            }
                        }

                        Rectangle {
                            anchors.fill: parent
                            radius: 12
                            color: "transparent"
                            border.width: 1
                            border.color: Qt.rgba(1, 1, 1, 0.30)
                        }

                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: homePage.openTitle(App.featured)
                        }
                    }
                }
            }

            // Empty Catalog Sync Card
            GlassPanel {
                visible: homePage.emptyCatalog && !App.homeLoading
                width: parent.width
                height: 170
                panelRadius: 20
                strong: true
                accentRim: true

                Column {
                    anchors.centerIn: parent
                    width: Math.min(540, parent.width - 48)
                    spacing: 10

                    Text {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: "No movies indexed yet"
                        font.family: Theme.fontSans
                        font.pixelSize: 20
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        width: parent.width
                        horizontalAlignment: Text.AlignHCenter
                        text: "Sync LOG_CHANNEL now to backfill existing Telegram channel media into your desktop library."
                        wrapMode: Text.WordWrap
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        color: Theme.muted
                    }
                    GoldButton {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: App.syncingCatalog ? "Syncing..." : "Sync LOG_CHANNEL"
                        enabledBtn: !App.syncingCatalog
                        onClicked: App.syncCatalogFromServer()
                    }
                }
            }

            // Aurora Music Studio banner & Explore genre ribbon removed to eliminate duplicate entry points
            // and lift Continue Watching + Recently Added cleanly above the fold.
            // Genres live in Catalog -> Filters ▾; Aurora Music lives in SidebarRail & MusicMiniDock.

            // Continue Watching rail
            ColumnLayout {
                visible: App.continueWatching.length > 0
                width: parent.width
                spacing: 12

                RowLayout {
                    Layout.fillWidth: true
                    Text {
                        text: "Continue Watching"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Item { Layout.fillWidth: true }
                    Row {
                        visible: cwList.contentWidth > cwList.width + 4
                        spacing: 4
                        GoldButton {
                            iconName: "chevron_left"
                            iconOnly: true
                            variant: "glass"
                            compact: true
                            enabledBtn: cwList.contentX > 2
                            onClicked: cwList.contentX = Math.max(0, cwList.contentX - 480)
                        }
                        GoldButton {
                            iconName: "chevron_right"
                            iconOnly: true
                            variant: "glass"
                            compact: true
                            enabledBtn: cwList.contentX < (cwList.contentWidth - cwList.width - 2)
                            onClicked: cwList.contentX = Math.min(Math.max(0, cwList.contentWidth - cwList.width), cwList.contentX + 480)
                        }
                    }
                }

                ListView {
                    id: cwList
                    Layout.fillWidth: true
                    Layout.preferredHeight: 206
                    orientation: ListView.Horizontal
                    spacing: 14
                    clip: true
                    cacheBuffer: 960
                    boundsBehavior: Flickable.StopAtBounds
                    model: App.continueWatching

                    delegate: ContinueCard {
                        itemData: modelData
                        onPlayItem: function(item) { homePage.playQuick(item); }
                        onRemoveItem: function(titleId) { App.removeContinueWatching(titleId); }
                    }
                }
            }

            HorizontalShelf {
                width: parent.width
                title: "My List"
                items: App.myList
                actionLabel: "Open My List"
                onActionClicked: homePage.browseSection("mylist")
                onOpenTitle: function(t) { homePage.openTitle(t); }
                onQuickPlay: function(t) { homePage.playQuick(t); }
            }

            HorizontalShelf {
                width: parent.width
                title: "Recently Added"
                items: App.recentlyAdded
                actionLabel: "Browse Library"
                onActionClicked: homePage.browseSection("")
                onOpenTitle: function(t) { homePage.openTitle(t); }
                onQuickPlay: function(t) { homePage.playQuick(t); }
            }

            HorizontalShelf {
                width: parent.width
                title: "Movies"
                items: App.movies
                actionLabel: "All Movies"
                onActionClicked: homePage.browseSection("movie")
                onOpenTitle: function(t) { homePage.openTitle(t); }
                onQuickPlay: function(t) { homePage.playQuick(t); }
            }

            HorizontalShelf {
                width: parent.width
                title: "TV Series"
                items: App.series
                actionLabel: "All Series"
                onActionClicked: homePage.browseSection("series")
                onOpenTitle: function(t) { homePage.openTitle(t); }
                onQuickPlay: function(t) { homePage.playQuick(t); }
            }

            Item { width: 1; height: 24 }
        }
    }

    SmoothScrollBehavior {
        target: homeScroll.contentItem
    }
}
