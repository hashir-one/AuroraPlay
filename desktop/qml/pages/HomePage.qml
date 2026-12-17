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

        ColumnLayout {
            id: homeCol
            width: Math.max(320, homeScroll.availableWidth - 48)
            x: 24
            spacing: 24

            Item { Layout.preferredHeight: 2 }

            // Featured 2-Zone Cinema Spotlight Showcase
            GlassPanel {
                visible: !!(App.featured && App.featured.title)
                Layout.fillWidth: true
                Layout.preferredHeight: Math.max(308, Math.min(368, Math.round(homePage.height * 0.42)))
                panelRadius: 22
                strong: true
                accentRim: true

                Item {
                    anchors.fill: parent
                    anchors.margins: 8

                    RoundedSurface {
                        anchors.fill: parent
                        cornerRadius: 14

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
                                GradientStop { position: 0.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.96) }
                                GradientStop { position: 0.52; color: Qt.rgba(0.03, 0.04, 0.06, 0.78) }
                                GradientStop { position: 1.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.34) }
                            }
                        }

                        Rectangle {
                            anchors.fill: parent
                            gradient: Gradient {
                                orientation: Gradient.Vertical
                                GradientStop { position: 0.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.22) }
                                GradientStop { position: 0.65; color: Qt.rgba(0.03, 0.04, 0.06, 0.16) }
                                GradientStop { position: 1.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.88) }
                            }
                        }
                    }

                    // Compact top-right Refresh trigger
                    GoldButton {
                        anchors.right: parent.right
                        anchors.top: parent.top
                        anchors.margins: 16
                        z: 3
                        text: App.homeLoading ? "Syncing..." : "Refresh"
                        iconName: "refresh"
                        variant: "heroGlass"
                        compact: true
                        onClicked: App.refreshHome()
                    }

                    RowLayout {
                        anchors.fill: parent
                        anchors.margins: 24
                        spacing: 24

                        // Left Spotlight Metadata & Primary Actions
                        ColumnLayout {
                            Layout.fillWidth: true
                            Layout.fillHeight: true
                            spacing: 9

                            Flow {
                                Layout.fillWidth: true
                                spacing: 8

                                Rectangle {
                                    height: 24
                                    width: spotRow.implicitWidth + 18
                                    radius: 12
                                    color: Qt.rgba(0.83, 0.69, 0.22, 0.22)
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
                                Rectangle {
                                    visible: (App.featured.year || 0) > 0
                                    height: 24
                                    width: yrTxt.implicitWidth + 16
                                    radius: 12
                                    color: Qt.rgba(1, 1, 1, 0.14)
                                    border.width: 1
                                    border.color: Qt.rgba(1, 1, 1, 0.22)
                                    Text { id: yrTxt; anchors.centerIn: parent; text: String(App.featured.year || ""); font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: "#F8FAFC" }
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
                                    width: rtRow.implicitWidth + 16
                                    radius: 12
                                    color: Qt.rgba(1, 1, 1, 0.14)
                                    Row {
                                        id: rtRow
                                        anchors.centerIn: parent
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
                                            font.pixelSize: 11
                                            font.weight: Font.Bold
                                            color: Theme.ctaStart
                                        }
                                    }
                                }
                            }

                            Item { Layout.fillHeight: true }

                            Text {
                                Layout.fillWidth: true
                                Layout.maximumWidth: 580
                                text: App.featured.title || ""
                                font.family: Theme.fontSans
                                font.pixelSize: homeCol.width < 760 ? 26 : 33
                                font.weight: Font.Black
                                color: "#FFFFFF"
                                maximumLineCount: 2
                                wrapMode: Text.WordWrap
                                elide: Text.ElideRight
                            }

                            Text {
                                visible: (App.featured.genres || "") !== ""
                                Layout.fillWidth: true
                                Layout.maximumWidth: 560
                                text: String(App.featured.genres || "")
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                color: Theme.ctaStart
                                elide: Text.ElideRight
                            }

                            Text {
                                Layout.fillWidth: true
                                Layout.maximumWidth: 560
                                text: App.featured.overview || ""
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                color: "#E2E8F0"
                                maximumLineCount: 2
                                wrapMode: Text.WordWrap
                                elide: Text.ElideRight
                            }

                            Flow {
                                Layout.fillWidth: true
                                Layout.topMargin: 4
                                spacing: 10

                                GoldButton {
                                    text: "Play in Theater"
                                    iconName: "play"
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

                                GoldButton {
                                    text: !!App.featured.in_my_list ? "Saved" : "Save"
                                    iconName: "star"
                                    iconFilled: !!App.featured.in_my_list
                                    variant: !!App.featured.in_my_list ? "gold" : "heroGlass"
                                    onClicked: App.toggleWatchlist(App.featured.id, !!App.featured.in_my_list)
                                }
                            }
                        }

                        // Right Framed Poster Key-Art Card on Desktop widths
                        Item {
                            visible: homeCol.width >= 860 && (App.featured.card_image || "") !== ""
                            Layout.preferredWidth: 138
                            Layout.preferredHeight: 204
                            Layout.alignment: Qt.AlignBottom | Qt.AlignRight

                            Rectangle {
                                anchors.fill: parent
                                radius: 13
                                color: "#13141B"
                                border.width: 1
                                border.color: Qt.rgba(1, 1, 1, 0.34)
                            }

                            RoundedSurface {
                                anchors.fill: parent
                                anchors.margins: 1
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

                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onClicked: homePage.openTitle(App.featured)
                            }
                        }
                    }
                }
            }

            // Empty Catalog Sync Card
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

            // Aurora Music Studio Quick Launch Banner Card
            GlassPanel {
                visible: App.musicEnabled
                Layout.fillWidth: true
                Layout.preferredHeight: Math.max(84, musicBannerRow.implicitHeight + 28)
                panelRadius: 18
                strong: true
                accentRim: true
                highlighted: musicCardHover.containsMouse

                Rectangle {
                    anchors.fill: parent
                    anchors.margins: 1
                    radius: 17
                    gradient: Gradient {
                        orientation: Gradient.Horizontal
                        GradientStop { position: 0.0; color: Qt.rgba(0.83, 0.69, 0.22, Theme.dark ? 0.14 : 0.12) }
                        GradientStop { position: 0.55; color: Qt.rgba(0.83, 0.69, 0.22, 0.03) }
                        GradientStop { position: 1.0; color: Qt.rgba(0.18, 0.72, 0.64, Theme.dark ? 0.08 : 0.05) }
                    }
                }

                MouseArea {
                    id: musicCardHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: homePage.openMusic()
                }

                RowLayout {
                    id: musicBannerRow
                    anchors.fill: parent
                    anchors.leftMargin: 18
                    anchors.rightMargin: 18
                    anchors.topMargin: 14
                    anchors.bottomMargin: 14
                    spacing: 16

                    // Obsidian & Gold Liquid Crest
                    Rectangle {
                        Layout.alignment: Qt.AlignVCenter
                        implicitWidth: 52
                        implicitHeight: 52
                        Layout.preferredWidth: 52
                        Layout.preferredHeight: 52
                        radius: 15
                        border.width: 1
                        border.color: Theme.borderGold
                        gradient: Gradient {
                            GradientStop { position: 0.0; color: "#211B0F" }
                            GradientStop { position: 1.0; color: "#0B0C10" }
                        }

                        Canvas {
                            anchors.centerIn: parent
                            width: 26
                            height: 26
                            antialiasing: true
                            onPaint: {
                                var ctx = getContext("2d");
                                ctx.clearRect(0, 0, width, height);
                                ctx.strokeStyle = "#F6DF8A";
                                ctx.fillStyle = "#F6DF8A";
                                ctx.lineWidth = 2.0;
                                ctx.lineCap = "round";
                                ctx.lineJoin = "round";
                                // Soundwave accent bars
                                ctx.beginPath();
                                ctx.moveTo(4, 15);
                                ctx.lineTo(4, 10);
                                ctx.moveTo(22, 16);
                                ctx.lineTo(22, 9);
                                ctx.stroke();
                                // Paired beamed music note
                                ctx.beginPath();
                                ctx.arc(9.5, 19.2, 2.7, 0, Math.PI * 2);
                                ctx.fill();
                                ctx.beginPath();
                                ctx.arc(17.5, 17.2, 2.7, 0, Math.PI * 2);
                                ctx.fill();
                                ctx.beginPath();
                                ctx.moveTo(11.8, 19.0);
                                ctx.lineTo(11.8, 6.2);
                                ctx.lineTo(19.8, 4.4);
                                ctx.lineTo(19.8, 17.0);
                                ctx.moveTo(11.8, 9.6);
                                ctx.lineTo(19.8, 7.8);
                                ctx.stroke();
                            }
                        }
                    }

                    // Title + Live Pill + Subtitle
                    ColumnLayout {
                        Layout.fillWidth: true
                        Layout.alignment: Qt.AlignVCenter
                        spacing: 4

                        Flow {
                            Layout.fillWidth: true
                            spacing: 8

                            Text {
                                text: "Aurora Music"
                                font.family: Theme.fontSans
                                font.pixelSize: 17
                                font.weight: Font.Black
                                color: Theme.text
                            }

                            Rectangle {
                                implicitWidth: musicBadgeRow.implicitWidth + 14
                                implicitHeight: 22
                                Layout.preferredWidth: implicitWidth
                                Layout.preferredHeight: 22
                                radius: 11
                                clip: true
                                color: Qt.rgba(0.10, 0.72, 0.45, 0.16)
                                border.width: 1
                                border.color: Qt.rgba(0.10, 0.72, 0.45, 0.45)

                                Row {
                                    id: musicBadgeRow
                                    anchors.centerIn: parent
                                    spacing: 5
                                    EqBarsIndicator {
                                        visible: App.music.playing
                                        active: App.music.playing
                                        barWidth: 2.2
                                        barHeight: 10
                                        barSpacing: 1.8
                                        barColor: Theme.okGreen
                                        anchors.verticalCenter: parent.verticalCenter
                                    }
                                    Rectangle {
                                        visible: !App.music.playing
                                        width: 6
                                        height: 6
                                        radius: 3
                                        color: Theme.okGreen
                                        anchors.verticalCenter: parent.verticalCenter
                                    }
                                    Text {
                                        text: App.music.playing ? "PLAYING NOW" : "IN-APP \u2022 HI-RES"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 9
                                        font.weight: Font.Bold
                                        font.letterSpacing: 0.6
                                        color: Theme.okGreen
                                        anchors.verticalCenter: parent.verticalCenter
                                    }
                                }
                            }
                        }

                        Text {
                            Layout.fillWidth: true
                            text: App.music.hasTrack
                                  ? ("Ready: " + App.music.currentTrack.name + " \u2014 " + App.music.currentTrack.artist)
                                  : "320kbps AAC, synced lyrics, personal playlists, 10-band EQ & offline mode."
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: Theme.textSub
                            wrapMode: Text.WordWrap
                            maximumLineCount: 2
                            elide: Text.ElideRight
                        }
                    }

                    // Audio Spec Tag + Gold CTA
                    RowLayout {
                        Layout.alignment: Qt.AlignVCenter
                        spacing: 10

                        Rectangle {
                            visible: homeCol.width >= 820
                            implicitWidth: urlHintTxt.implicitWidth + 18
                            implicitHeight: 32
                            Layout.preferredWidth: implicitWidth
                            Layout.preferredHeight: 32
                            radius: 10
                            clip: true
                            color: Theme.glass
                            border.width: 1
                            border.color: Theme.borderSoft

                            Text {
                                id: urlHintTxt
                                anchors.centerIn: parent
                                text: "320kbps \u2022 Lyrics \u2022 EQ"
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                color: Theme.muted
                            }
                        }

                        GoldButton {
                            text: "Open Aurora Music"
                            iconName: "music_note"
                            variant: "gold"
                            onClicked: homePage.openMusic()
                        }
                    }
                }
            }

            // Docked Frosted Genre Explorer Ribbon
            GlassPanel {
                visible: App.genres.length > 0
                Layout.fillWidth: true
                Layout.preferredHeight: 48
                panelRadius: 16
                strong: true
                lightweight: true

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 12
                    anchors.rightMargin: 10
                    spacing: 8

                    Text {
                        text: "EXPLORE"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        font.letterSpacing: 1.0
                        color: Theme.goldBright
                    }

                    Rectangle {
                        implicitWidth: 1
                        implicitHeight: 18
                        Layout.preferredWidth: 1
                        Layout.preferredHeight: 18
                        color: Theme.borderSoft
                    }

                    GoldButton {
                        visible: genreFlick.contentWidth > genreFlick.width + 4
                        iconName: "chevron_left"
                        iconOnly: true
                        variant: "glass"
                        compact: true
                        enabledBtn: genreFlick.contentX > 2
                        onClicked: genreFlick.contentX = Math.max(0, genreFlick.contentX - 240)
                    }

                    Flickable {
                        id: genreFlick
                        Layout.fillWidth: true
                        Layout.preferredHeight: 34
                        contentWidth: gRow.implicitWidth
                        boundsBehavior: Flickable.StopAtBounds
                        clip: true

                        Row {
                            id: gRow
                            spacing: 7
                            Repeater {
                                model: App.genres
                                delegate: Rectangle {
                                    height: 30
                                    width: gTxt.implicitWidth + 22
                                    radius: 15
                                    anchors.verticalCenter: parent.verticalCenter
                                    color: gMouse.containsMouse ? Theme.glassHover : Theme.glass
                                    border.width: 1
                                    border.color: gMouse.containsMouse ? Theme.borderGold : Theme.borderSoft

                                    Text {
                                        id: gTxt
                                        anchors.centerIn: parent
                                        text: modelData
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: Font.DemiBold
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

                    GoldButton {
                        visible: genreFlick.contentWidth > genreFlick.width + 4
                        iconName: "chevron_right"
                        iconOnly: true
                        variant: "glass"
                        compact: true
                        enabledBtn: genreFlick.contentX < (genreFlick.contentWidth - genreFlick.width - 2)
                        onClicked: genreFlick.contentX = Math.min(Math.max(0, genreFlick.contentWidth - genreFlick.width), genreFlick.contentX + 240)
                    }

                    GoldButton {
                        visible: App.musicEnabled
                        text: "Aurora Music"
                        iconName: "music_note"
                        variant: "glass"
                        compact: true
                        onClicked: homePage.openMusic()
                    }

                    GoldButton {
                        visible: !(App.featured && App.featured.title)
                        text: App.homeLoading ? "Sync..." : "Refresh"
                        iconName: "refresh"
                        variant: "glass"
                        compact: true
                        onClicked: App.refreshHome()
                    }
                }
            }

            // Continue Watching rail
            ColumnLayout {
                visible: App.continueWatching.length > 0
                Layout.fillWidth: true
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
                title: "My List"
                items: App.myList
                actionLabel: "Open My List"
                onActionClicked: homePage.browseSection("mylist")
                onOpenTitle: function(t) { homePage.openTitle(t); }
                onQuickPlay: function(t) { homePage.playQuick(t); }
            }

            HorizontalShelf {
                title: "Recently Added"
                items: App.recentlyAdded
                actionLabel: "Browse Library"
                onActionClicked: homePage.browseSection("")
                onOpenTitle: function(t) { homePage.openTitle(t); }
                onQuickPlay: function(t) { homePage.playQuick(t); }
            }

            HorizontalShelf {
                title: "Movies"
                items: App.movies
                actionLabel: "All Movies"
                onActionClicked: homePage.browseSection("movie")
                onOpenTitle: function(t) { homePage.openTitle(t); }
                onQuickPlay: function(t) { homePage.playQuick(t); }
            }

            HorizontalShelf {
                title: "TV Series"
                items: App.series
                actionLabel: "All Series"
                onActionClicked: homePage.browseSection("series")
                onOpenTitle: function(t) { homePage.openTitle(t); }
                onQuickPlay: function(t) { homePage.playQuick(t); }
            }

            Item { Layout.preferredHeight: 24 }
        }
    }

    SmoothScrollBehavior {
        anchors.fill: homeScroll
        target: homeScroll.contentItem
    }
}
