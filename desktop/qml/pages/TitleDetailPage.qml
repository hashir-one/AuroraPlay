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
            nextEp || ({})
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

        ColumnLayout {
            id: detailCol
            width: Math.max(320, detailScroll.availableWidth - 48)
            x: 24
            spacing: 20

            Item { Layout.preferredHeight: 4 }

            RowLayout {
                Layout.fillWidth: true
                GoldButton {
                    text: "\u2190 Back"
                    variant: "glass"
                    compact: true
                    onClicked: detailPage.goBack()
                }
                Item { Layout.fillWidth: true }
            }

            // Hero Backdrop & Details Liquid Glass Card
            GlassPanel {
                Layout.fillWidth: true
                Layout.preferredHeight: Math.max(340, heroRow.implicitHeight + 52)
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

                    RowLayout {
                        id: heroRow
                        anchors.fill: parent
                        anchors.margins: 24
                        spacing: 22

                        Rectangle {
                            width: 185
                            height: 274
                            radius: 14
                            color: "#161822"
                            clip: true
                            border.width: 1
                            border.color: Qt.rgba(1, 1, 1, 0.28)

                            Image {
                                anchors.fill: parent
                                source: App.thumbSource(titleObj.card_image || "")
                                fillMode: Image.PreserveAspectCrop
                                asynchronous: true
                                sourceSize.width: 380
                                sourceSize.height: 560
                            }
                        }

                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 10

                            Row {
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
                                    width: drTxt.implicitWidth + 14
                                    radius: 12
                                    color: Qt.rgba(1, 1, 1, 0.16)
                                    Text { id: drTxt; anchors.centerIn: parent; text: "\u2605 " + Number(titleObj.rating || 0).toFixed(1); font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.ctaStart }
                                }
                            }

                            Text {
                                Layout.fillWidth: true
                                text: titleObj.title || ""
                                font.family: Theme.fontSans
                                font.pixelSize: 30
                                font.weight: Font.Black
                                color: "#FFFFFF"
                                wrapMode: Text.WordWrap
                            }

                            Text {
                                visible: (titleObj.genres || "") !== ""
                                text: String(titleObj.genres || "")
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                color: Theme.ctaStart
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
                                    text: (titleObj.resume_position_ms || 0) > 5000 ? "Resume Playback" : "Play Best Quality"
                                    iconGlyph: "\u25B6"
                                    enabledBtn: filesList.length > 0 || seasonsList.length > 0
                                    onClicked: detailPage.playPrimary()
                                }

                                GoldButton {
                                    text: titleObj.in_my_list ? "\u2713 In My List" : "+ My List"
                                    variant: "heroGlass"
                                    onClicked: App.toggleWatchlist(titleObj.id, !!titleObj.in_my_list)
                                }

                                GoldButton {
                                    visible: filesList.length > 0
                                    text: "Download Best"
                                    iconGlyph: "\u2193"
                                    variant: "heroGlass"
                                    onClicked: {
                                        var f = filesList[0];
                                        App.enqueueDownload(titleObj.id, f.msg_id, titleObj.title, f.file_name, f.quality_label, titleObj.card_image, f.download_url);
                                    }
                                }

                                GoldButton {
                                    visible: App.vlc.available && filesList.length > 0
                                    text: "Open in VLC"
                                    variant: "heroGlass"
                                    onClicked: App.openUrlInVlc(filesList[0].stream_url, titleObj.title)
                                }

                                GoldButton {
                                    visible: (detail.trailer_url || "") !== ""
                                    text: "Trailer"
                                    variant: "heroGlass"
                                    onClicked: App.openExternalUrl(detail.trailer_url)
                                }
                            }
                        }
                    }
                }
            }

            // Seasons & Episodes
            ColumnLayout {
                visible: detailPage.seasonsList.length > 0
                Layout.fillWidth: true
                spacing: 12

                Row {
                    spacing: 8
                    Repeater {
                        model: detailPage.seasonsList
                        delegate: GoldButton {
                            text: "Season " + modelData.season
                            variant: detailPage.selectedSeasonIdx === index ? "gold" : "glass"
                            compact: true
                            onClicked: detailPage.selectedSeasonIdx = index
                        }
                    }
                }

                Repeater {
                    model: {
                        if (detailPage.seasonsList.length === 0) return [];
                        var s = detailPage.seasonsList[Math.min(detailPage.selectedSeasonIdx, detailPage.seasonsList.length - 1)];
                        return s.episodes || [];
                    }
                    delegate: GlassPanel {
                        Layout.fillWidth: true
                        Layout.preferredHeight: 86
                        panelRadius: 15
                        lightweight: true
                        strong: true

                        readonly property var epFile: modelData.best_file || ((modelData.editions && modelData.editions.length > 0) ? modelData.editions[0] : ({}))

                        RowLayout {
                            anchors.fill: parent
                            anchors.margins: 12
                            spacing: 14

                            Rectangle {
                                width: 44
                                height: 44
                                radius: 11
                                gradient: Gradient {
                                    GradientStop { position: 0.0; color: Theme.ctaStart }
                                    GradientStop { position: 1.0; color: Theme.ctaEnd }
                                }
                                Text {
                                    anchors.centerIn: parent
                                    text: "E" + modelData.episode
                                    font.family: Theme.fontMono
                                    font.pixelSize: 13
                                    font.weight: Font.Bold
                                    color: Theme.ctaInk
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
                                text: "\u2193"
                                variant: "glass"
                                compact: true
                                onClicked: App.enqueueDownload(titleObj.id, epFile.msg_id, titleObj.title + " E" + modelData.episode, epFile.file_name, epFile.quality_label, titleObj.card_image, epFile.download_url)
                            }

                            GoldButton {
                                text: "Play"
                                iconGlyph: "\u25B6"
                                compact: true
                                onClicked: detailPage.playFile(epFile, (modelData.resume_position_ms || 0) / 1000.0, ({}))
                            }
                        }
                    }
                }
            }

            // Available Movie Editions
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

                Repeater {
                    model: detailPage.filesList
                    delegate: GlassPanel {
                        Layout.fillWidth: true
                        Layout.preferredHeight: 68
                        panelRadius: 15
                        lightweight: true
                        strong: true
                        accentRim: index === 0

                        RowLayout {
                            anchors.fill: parent
                            anchors.margins: 12
                            spacing: 12

                            Rectangle {
                                height: 28
                                width: edQTxt.implicitWidth + 18
                                radius: 9
                                gradient: Gradient {
                                    GradientStop { position: 0.0; color: Theme.ctaStart }
                                    GradientStop { position: 1.0; color: Theme.ctaEnd }
                                }
                                Text {
                                    id: edQTxt
                                    anchors.centerIn: parent
                                    text: modelData.quality_label || modelData.resolution || "Stream"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    font.weight: Font.Bold
                                    color: Theme.ctaInk
                                }
                            }

                            Column {
                                Layout.fillWidth: true
                                spacing: 2
                                Text {
                                    width: parent.width
                                    text: modelData.file_name || ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 13
                                    font.weight: Font.DemiBold
                                    color: Theme.text
                                    elide: Text.ElideRight
                                }
                                Text {
                                    text: App.formatBytes(modelData.size || 0) + (modelData.duration_sec > 0 ? " \u2022 " + App.formatDuration(modelData.duration_sec) : "")
                                    font.family: Theme.fontMono
                                    font.pixelSize: 12
                                    color: Theme.muted
                                }
                            }

                            GoldButton {
                                visible: App.vlc.available
                                text: "VLC"
                                variant: "glass"
                                compact: true
                                onClicked: App.openUrlInVlc(modelData.stream_url, titleObj.title)
                            }

                            GoldButton {
                                text: "Download"
                                iconGlyph: "\u2193"
                                variant: "glass"
                                compact: true
                                onClicked: App.enqueueDownload(titleObj.id, modelData.msg_id, titleObj.title, modelData.file_name, modelData.quality_label, titleObj.card_image, modelData.download_url)
                            }

                            GoldButton {
                                text: "Play"
                                iconGlyph: "\u25B6"
                                compact: true
                                onClicked: detailPage.playFile(modelData, 0.0, ({}))
                            }
                        }
                    }
                }
            }

            // More Like This
            ColumnLayout {
                visible: detailPage.similarList.length > 0
                Layout.fillWidth: true
                spacing: 12

                Text {
                    text: "More Like This"
                    font.family: Theme.fontSans
                    font.pixelSize: 18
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
                    model: detailPage.similarList
                    delegate: PosterCard {
                        itemData: modelData
                        onOpenDetail: function(t) { detailPage.openTitle(t); }
                        onQuickPlay: function(t) { detailPage.openTitle(t); }
                    }
                }
            }

            Item { Layout.preferredHeight: 24 }
        }
    }

    SmoothScrollBehavior {
        anchors.fill: detailScroll
        target: detailScroll.contentItem
    }
}
