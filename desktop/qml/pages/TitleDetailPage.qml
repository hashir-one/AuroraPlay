import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Item {
    id: detailPage
    property int selectedSeasonIdx: 0
    signal goBack()
    signal openTitle(var titleObj)

    readonly property var detail: App.currentDetail || ({})
    readonly property var titleObj: detail.title || ({})
    readonly property var filesList: detail.files || []
    readonly property var seasonsList: detail.seasons || []
    readonly property var subtitlesList: detail.subtitles || []
    readonly property var castList: detail.cast || []
    readonly property var similarList: detail.similar_titles || []
    readonly property bool isSeries: seasonsList.length > 0 || titleObj.media_type === "series"

    readonly property var activeEpisodes: {
        if (seasonsList.length === 0) return [];
        var s = seasonsList[Math.min(selectedSeasonIdx, seasonsList.length - 1)];
        return s.episodes || [];
    }

    onDetailChanged: {
        selectedSeasonIdx = 0;
        detailSmooth.stopScrollAnim();
        epSmooth.stopScrollAnim();
        edSmooth.stopScrollAnim();
        if (detailScroll.contentItem) {
            detailScroll.contentItem.contentY = 0;
        }
        epList.contentY = 0;
        edGrid.contentY = 0;
    }

    function playFile(fileObj, resumeSec, nextEp) {
        if (!fileObj || !fileObj.stream_url) return;
        var subText = fileObj.quality_label || "";
        if (fileObj.season > 0 && fileObj.episode > 0) {
            subText = "S" + String(fileObj.season).padStart(2, '0') + "E" + String(fileObj.episode).padStart(2, '0') +
                      (subText ? " \u2022 " + subText : "");
        }
        App.playMedia(
            titleObj.id || 0,
            fileObj.msg_id || 0,
            titleObj.title || "AuroraPlay",
            subText,
            fileObj.stream_url || "",
            fileObj.download_url || "",
            fileObj.file_name || "video.mkv",
            fileObj.quality_label || "",
            titleObj.card_image || "",
            resumeSec || 0.0,
            subtitlesList,
            nextEp || ({}),
            false,
            1.0,
            fileObj.channel_id || 0
        );
    }

    function playPrimary() {
        if (isSeries && seasonsList.length > 0) {
            var s = seasonsList[Math.min(selectedSeasonIdx, seasonsList.length - 1)];
            var eps = s.episodes || [];
            if (eps.length > 0) {
                var ep = eps[0];
                var bf = ep.best_file || ((ep.editions && ep.editions.length > 0) ? ep.editions[0] : null);
                var nextObj = eps.length > 1 ? ({ season: eps[1].season, episode: eps[1].episode, name: eps[1].name, best_file: eps[1].best_file }) : ({});
                if (bf) playFile(bf, (ep.resume_position_ms || 0) / 1000.0, nextObj);
                return;
            }
        }
        if (filesList.length > 0) {
            playFile(filesList[0], (titleObj.resume_position_ms || 0) / 1000.0, ({}));
        }
    }

    ScrollView {
        id: detailScroll
        anchors.fill: parent
        contentWidth: availableWidth
        contentHeight: detailCol.implicitHeight + 24
        clip: true
        ScrollBar.vertical.policy: ScrollBar.AsNeeded

        ColumnLayout {
            id: detailCol
            width: Math.max(320, detailScroll.availableWidth - 48)
            x: 24
            spacing: 20

            Item { Layout.preferredHeight: 4 }

            RowLayout {
                Layout.fillWidth: true
                GoldButton {
                    text: "Back"
                    iconName: "arrow_left"
                    variant: "glass"
                    compact: true
                    onClicked: detailPage.goBack()
                }
                Item { Layout.fillWidth: true }
                Text {
                    visible: App.detailLoading
                    text: "Loading metadata..."
                    font.family: Theme.fontMono
                    font.pixelSize: 12
                    color: Theme.goldBright
                }
            }

            // Loading state placeholder when navigating cleanly between titles
            GlassPanel {
                visible: App.detailLoading && !(titleObj && titleObj.title)
                Layout.fillWidth: true
                Layout.preferredHeight: 340
                panelRadius: 22
                strong: true
                accentRim: true

                Column {
                    anchors.centerIn: parent
                    spacing: 10
                    Text {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: "Loading Title Details..."
                        font.family: Theme.fontSans
                        font.pixelSize: 18
                        font.weight: Font.Bold
                        color: Theme.text
                    }
                    Text {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: "Fetching editions, stream mirrors, and subtitles"
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        color: Theme.muted
                    }
                }
            }

            // Hero Backdrop & Details Liquid Glass Card (responsive poster & buttons)
            GlassPanel {
                visible: !!(titleObj && titleObj.title)
                Layout.fillWidth: true
                Layout.preferredHeight: Math.max(328, heroGrid.implicitHeight + 52)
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
                            anchors.fill: parent
                            source: App.thumbSource(titleObj.hero_image || titleObj.card_image || "")
                            fillMode: Image.PreserveAspectCrop
                            asynchronous: true
                            sourceSize.width: 1280
                            sourceSize.height: 720
                        }

                        Rectangle {
                            anchors.fill: parent
                            gradient: Gradient {
                                orientation: Gradient.Horizontal
                                GradientStop { position: 0.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.94) }
                                GradientStop { position: 0.65; color: Qt.rgba(0.03, 0.04, 0.06, 0.80) }
                                GradientStop { position: 1.0; color: Qt.rgba(0.03, 0.04, 0.06, 0.50) }
                            }
                        }
                    }

                    GridLayout {
                        id: heroGrid
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.top: parent.top
                        anchors.leftMargin: 22
                        anchors.rightMargin: 22
                        anchors.topMargin: 22
                        columns: detailCol.width < 720 ? 1 : 2
                        columnSpacing: 22
                        rowSpacing: 16

                        Item {
                            readonly property int posterW: detailCol.width < 720 ? 140 : 185
                            Layout.preferredWidth: posterW
                            Layout.preferredHeight: Math.round(posterW * 1.48)
                            Layout.alignment: detailCol.width < 720 ? Qt.AlignHCenter : Qt.AlignTop

                            RoundedSurface {
                                anchors.fill: parent
                                cornerRadius: 14

                                Rectangle {
                                    anchors.fill: parent
                                    color: "#161822"
                                }

                                Image {
                                    anchors.fill: parent
                                    source: App.thumbSource(titleObj.card_image || "")
                                    fillMode: Image.PreserveAspectCrop
                                    asynchronous: true
                                    sourceSize.width: 380
                                    sourceSize.height: 560
                                }
                            }

                            Rectangle {
                                anchors.fill: parent
                                radius: 14
                                color: "transparent"
                                border.width: 1
                                border.color: Qt.rgba(1, 1, 1, 0.28)
                            }
                        }

                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 10

                            Flow {
                                Layout.fillWidth: true
                                spacing: 8

                                Rectangle {
                                    height: 24
                                    width: mtTxt.implicitWidth + 14
                                    radius: 12
                                    color: Qt.rgba(1, 1, 1, 0.16)
                                    Text { id: mtTxt; anchors.centerIn: parent; text: detailPage.isSeries ? "TV SERIES" : "MOVIE"; font.family: Theme.fontMono; font.pixelSize: 11; font.weight: Font.Bold; color: "#F8FAFC" }
                                }
                                Rectangle {
                                    visible: (titleObj.year || 0) > 0
                                    height: 24
                                    width: dyTxt.implicitWidth + 14
                                    radius: 12
                                    color: Qt.rgba(1, 1, 1, 0.16)
                                    Text { id: dyTxt; anchors.centerIn: parent; text: String(titleObj.year || ""); font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: "#F8FAFC" }
                                }
                                Rectangle {
                                    visible: (titleObj.rating || 0) > 0
                                    height: 24
                                    width: drRow.implicitWidth + 14
                                    radius: 12
                                    color: Qt.rgba(1, 1, 1, 0.16)
                                    Row {
                                        id: drRow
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
                                            text: Number(titleObj.rating || 0).toFixed(1)
                                            font.family: Theme.fontSans
                                            font.pixelSize: 11
                                            font.weight: Font.Bold
                                            color: Theme.ctaStart
                                        }
                                    }
                                }
                            }

                            Text {
                                Layout.fillWidth: true
                                text: titleObj.title || ""
                                font.family: Theme.fontSans
                                font.pixelSize: detailCol.width < 720 ? 24 : 30
                                font.weight: Font.Black
                                color: "#FFFFFF"
                                wrapMode: Text.WordWrap
                            }

                            Text {
                                visible: (titleObj.genres || "") !== ""
                                Layout.fillWidth: true
                                text: String(titleObj.genres || "")
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                color: Theme.ctaStart
                                wrapMode: Text.WordWrap
                            }

                            Text {
                                Layout.fillWidth: true
                                text: titleObj.overview || ""
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                color: "#E2E8F0"
                                wrapMode: Text.WordWrap
                                maximumLineCount: 4
                                elide: Text.ElideRight
                            }

                            Flow {
                                Layout.fillWidth: true
                                spacing: 10

                                GoldButton {
                                    text: (titleObj.resume_position_ms || 0) > 5000 ? "Resume" : "Play"
                                    iconName: "play"
                                    compact: true
                                    enabledBtn: filesList.length > 0 || seasonsList.length > 0
                                    onClicked: detailPage.playPrimary()
                                }

                                GoldButton {
                                    text: titleObj.in_my_list ? "In My List" : "My List"
                                    iconName: titleObj.in_my_list ? "check" : "plus"
                                    variant: "heroGlass"
                                    compact: true
                                    onClicked: App.toggleWatchlist(titleObj.id, !!titleObj.in_my_list)
                                }

                                GoldButton {
                                    id: detailMoreBtn
                                    visible: filesList.length > 0 || (detail.trailer_url || "") !== ""
                                    iconName: "more"
                                    iconOnly: true
                                    variant: "heroGlass"
                                    compact: true
                                    onClicked: detailMoreMenu.popup(detailMoreBtn)

                                    Menu {
                                        id: detailMoreMenu
                                        background: GlassPanel {
                                            elevation: "floating"
                                            accentRim: true
                                            panelRadius: 12
                                        }
                                        MenuItem {
                                            enabled: filesList.length > 0
                                            text: "Download Best Quality"
                                            onTriggered: {
                                                var f = filesList[0];
                                                App.enqueueDownload(titleObj.id, f.msg_id, titleObj.title, f.file_name, f.quality_label, titleObj.card_image, f.download_url);
                                            }
                                        }
                                        MenuItem {
                                            enabled: App.vlc.available && filesList.length > 0
                                            text: "Open in VLC"
                                            onTriggered: App.playStreamInVlc(
                                                titleObj.id || 0,
                                                filesList[0].msg_id || 0,
                                                filesList[0].stream_url || "",
                                                titleObj.title || "AuroraPlay",
                                                filesList[0].file_name || ""
                                            )
                                        }
                                        MenuItem {
                                            enabled: (detail.trailer_url || "") !== ""
                                            text: "Watch Trailer"
                                            onTriggered: App.openExternalUrl(detail.trailer_url)
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }

            // Seasons & Virtualized Episodes ListView
            ColumnLayout {
                visible: detailPage.seasonsList.length > 0
                Layout.fillWidth: true
                spacing: 12

                RowLayout {
                    Layout.fillWidth: true
                    Text {
                        text: "Episodes (" + detailPage.activeEpisodes.length + ")"
                        font.family: Theme.fontSans
                        font.pixelSize: 18
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Item { Layout.fillWidth: true }
                }

                Flow {
                    Layout.fillWidth: true
                    spacing: 8
                    Repeater {
                        model: detailPage.seasonsList
                        delegate: GoldButton {
                            text: "Season " + modelData.season
                            variant: detailPage.selectedSeasonIdx === index ? "gold" : "glass"
                            compact: true
                            onClicked: {
                                detailPage.selectedSeasonIdx = index;
                                epSmooth.stopScrollAnim();
                                epList.contentY = 0;
                            }
                        }
                    }
                }

                ListView {
                    id: epList
                    Layout.fillWidth: true
                    Layout.preferredHeight: detailPage.activeEpisodes.length > 0
                                            ? Math.min(470, detailPage.activeEpisodes.length * 90 - 8)
                                            : 0
                    clip: true
                    spacing: 8
                    cacheBuffer: 420
                    boundsBehavior: Flickable.StopAtBounds
                    model: detailPage.activeEpisodes

                    ScrollBar.vertical: ScrollBar {
                        policy: ScrollBar.AsNeeded
                        width: 6
                    }

                    SmoothScrollBehavior {
                        id: epSmooth
                        target: epList
                        chainTarget: detailSmooth
                        wheelStepPx: 140
                    }

                    delegate: GlassPanel {
                        width: ListView.view.width - (detailPage.activeEpisodes.length > 5 ? 10 : 0)
                        height: 82
                        panelRadius: 13
                        elevation: "tonal"

                        readonly property var epFile: modelData.best_file || ((modelData.editions && modelData.editions.length > 0) ? modelData.editions[0] : ({}))
                        readonly property double epPosMs: Number(modelData.resume_position_ms || 0)
                        readonly property double epDurMs: Number(modelData.resume_duration_ms || 0)
                        readonly property double epProg: epPosMs > 5000 ? (epDurMs > 0 ? Math.min(1.0, Math.max(0.05, epPosMs / epDurMs)) : 0.15) : 0.0

                        RowLayout {
                            anchors.fill: parent
                            anchors.margins: 12
                            spacing: 14

                            Rectangle {
                                implicitWidth: 46
                                implicitHeight: 46
                                Layout.preferredWidth: 46
                                Layout.preferredHeight: 46
                                radius: 11
                                gradient: Gradient {
                                    GradientStop { position: 0.0; color: Theme.ctaStart }
                                    GradientStop { position: 1.0; color: Theme.ctaEnd }
                                }
                                Column {
                                    anchors.centerIn: parent
                                    spacing: 0
                                    Text {
                                        anchors.horizontalCenter: parent.horizontalCenter
                                        text: "S" + String(detailPage.selectedSeasonIdx + 1)
                                        font.family: Theme.fontMono
                                        font.pixelSize: 9
                                        font.weight: Font.Bold
                                        color: Theme.ctaInk
                                        opacity: 0.78
                                    }
                                    Text {
                                        anchors.horizontalCenter: parent.horizontalCenter
                                        text: "E" + modelData.episode
                                        font.family: Theme.fontMono
                                        font.pixelSize: 13
                                        font.weight: Font.Black
                                        color: Theme.ctaInk
                                    }
                                }
                            }

                            Column {
                                Layout.fillWidth: true
                                spacing: 3
                                Text {
                                    width: parent.width
                                    text: modelData.name || ("Episode " + modelData.episode)
                                    font.family: Theme.fontSans
                                    font.pixelSize: 14
                                    font.weight: Font.Bold
                                    color: Theme.text
                                    elide: Text.ElideRight
                                }
                                Text {
                                    width: parent.width
                                    text: (epFile.quality_label || "") + " \u2022 " + App.formatBytes(epFile.size || 0) +
                                          (modelData.overview ? " \u2014 " + modelData.overview : "")
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    color: Theme.muted
                                    elide: Text.ElideRight
                                }
                            }

                            GoldButton {
                                iconName: "download"
                                iconOnly: true
                                variant: "glass"
                                compact: true
                                onClicked: App.enqueueDownload(titleObj.id, epFile.msg_id, titleObj.title + " E" + modelData.episode, epFile.file_name, epFile.quality_label, titleObj.card_image, epFile.download_url)
                            }

                            GoldButton {
                                text: epProg > 0 ? "Resume" : "Play"
                                iconName: "play"
                                compact: true
                                onClicked: detailPage.playFile(epFile, (modelData.resume_position_ms || 0) / 1000.0, ({}))
                            }
                        }

                        // Subtle bottom resume filament for partially watched episodes
                        Rectangle {
                            visible: epProg > 0
                            anchors.left: parent.left
                            anchors.right: parent.right
                            anchors.bottom: parent.bottom
                            anchors.leftMargin: 12
                            anchors.rightMargin: 12
                            anchors.bottomMargin: 4
                            height: 3
                            radius: 1.5
                            color: Theme.borderSoft
                            Rectangle {
                                height: parent.height
                                radius: 1.5
                                width: parent.width * epProg
                                gradient: Gradient {
                                    orientation: Gradient.Horizontal
                                    GradientStop { position: 0.0; color: Theme.ctaStart }
                                    GradientStop { position: 1.0; color: Theme.ctaEnd }
                                }
                            }
                        }
                    }
                }
            }

            // Virtualized Responsive 2-Column Editions Grid
            ColumnLayout {
                visible: detailPage.seasonsList.length === 0 && detailPage.filesList.length > 0
                Layout.fillWidth: true
                spacing: 10

                Text {
                    text: "Available Editions (" + detailPage.filesList.length + ")"
                    font.family: Theme.fontSans
                    font.pixelSize: 18
                    font.weight: Font.Black
                    color: Theme.text
                }

                GridView {
                    id: edGrid
                    Layout.fillWidth: true
                    readonly property int colsCount: detailCol.width >= 820 ? 2 : 1
                    readonly property int rowsCount: Math.max(1, Math.ceil(detailPage.filesList.length / colsCount))
                    Layout.preferredHeight: detailPage.filesList.length > 0
                                            ? Math.min(392, rowsCount * 98)
                                            : 0
                    clip: true
                    cellWidth: Math.max(280, Math.floor((width - 8) / colsCount))
                    cellHeight: 98
                    boundsBehavior: Flickable.StopAtBounds
                    model: detailPage.filesList

                    ScrollBar.vertical: ScrollBar {
                        policy: ScrollBar.AsNeeded
                        width: 6
                    }

                    SmoothScrollBehavior {
                        id: edSmooth
                        target: edGrid
                        chainTarget: detailSmooth
                        wheelStepPx: 140
                    }

                    delegate: Item {
                        width: edGrid.cellWidth
                        height: edGrid.cellHeight

                        GlassPanel {
                            anchors.fill: parent
                            anchors.margins: 4
                            panelRadius: 13
                            elevation: "tonal"
                            accentRim: index === 0

                            ColumnLayout {
                                anchors.fill: parent
                                anchors.margins: 11
                                spacing: 7

                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 8

                                    Rectangle {
                                        implicitWidth: Math.min(115, edQTxt.implicitWidth + 16)
                                        implicitHeight: 24
                                        Layout.preferredWidth: implicitWidth
                                        Layout.maximumWidth: 115
                                        Layout.preferredHeight: 24
                                        radius: 8
                                        clip: true
                                        gradient: Gradient {
                                            GradientStop { position: 0.0; color: Theme.ctaStart }
                                            GradientStop { position: 1.0; color: Theme.ctaEnd }
                                        }
                                        Text {
                                            id: edQTxt
                                            anchors.left: parent.left
                                            anchors.right: parent.right
                                            anchors.leftMargin: 8
                                            anchors.rightMargin: 8
                                            anchors.verticalCenter: parent.verticalCenter
                                            horizontalAlignment: Text.AlignHCenter
                                            elide: Text.ElideRight
                                            text: modelData.quality_label || modelData.resolution || "Stream"
                                            font.family: Theme.fontMono
                                            font.pixelSize: 11
                                            font.weight: Font.Bold
                                            color: Theme.ctaInk
                                        }
                                    }

                                    Text {
                                        Layout.fillWidth: true
                                        text: App.formatBytes(modelData.size || 0) + (modelData.duration_sec > 0 ? " \u2022 " + App.formatDuration(modelData.duration_sec) : "")
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.muted
                                        elide: Text.ElideRight
                                    }

                                    GoldButton {
                                        visible: App.vlc.available
                                        text: "VLC"
                                        variant: "glass"
                                        compact: true
                                        onClicked: App.playStreamInVlc(
                                            titleObj.id || 0,
                                            modelData.msg_id || 0,
                                            modelData.stream_url || "",
                                            titleObj.title || "AuroraPlay",
                                            modelData.file_name || ""
                                        )
                                    }

                                    GoldButton {
                                        iconName: "download"
                                        iconOnly: true
                                        variant: "glass"
                                        compact: true
                                        onClicked: App.enqueueDownload(titleObj.id, modelData.msg_id, titleObj.title, modelData.file_name, modelData.quality_label, titleObj.card_image, modelData.download_url)
                                    }

                                    GoldButton {
                                        text: "Play"
                                        iconName: "play"
                                        compact: true
                                        onClicked: detailPage.playFile(modelData, 0.0, ({}))
                                    }
                                }

                                Text {
                                    Layout.fillWidth: true
                                    text: modelData.file_name || ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.Medium
                                    color: Theme.textSub
                                    elide: Text.ElideMiddle
                                }
                            }
                        }
                    }
                }
            }

            // More Like This with functional Quick Play & horizontal steppers
            HorizontalShelf {
                title: "More Like This"
                items: detailPage.similarList
                onOpenTitle: function(t) { detailPage.openTitle(t); }
                onQuickPlay: function(t) {
                    if (!App.playTitleQuick(t)) detailPage.openTitle(t);
                }
            }

            Item { Layout.preferredHeight: 24 }
        }
    }

    SmoothScrollBehavior {
        id: detailSmooth
        target: detailScroll.contentItem
    }
}
