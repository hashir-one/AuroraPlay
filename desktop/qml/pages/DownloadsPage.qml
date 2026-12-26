import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Item {
    id: dlPage
    property int activeTab: 0 // 0=Movies & Series, 1=Music MP3s
    signal openDownloadFolderRequested()
    signal openMp3FolderRequested()
    signal openMp3StudioRequested()

    readonly property var mp3Exporter: (App && App.music) ? App.music.mp3Exporter : null

    ColumnLayout {
        anchors.fill: parent
        anchors.leftMargin: 26
        anchors.rightMargin: 26
        anchors.topMargin: 12
        anchors.bottomMargin: 10
        spacing: 14

        // Slim 48px Borderless Downloads Header
        Item {
            Layout.fillWidth: true
            Layout.preferredHeight: 46

            RowLayout {
                anchors.fill: parent
                spacing: 12

                Text {
                    text: "Saved Downloads"
                    font.family: Theme.fontSans
                    font.pixelSize: 20
                    font.weight: Font.Black
                    color: Theme.text
                }

                GoldButton {
                    text: "Movies & Series"
                    variant: "tab"
                    selected: dlPage.activeTab === 0
                    onClicked: dlPage.activeTab = 0
                }
                GoldButton {
                    text: "Music MP3s" + (dlPage.mp3Exporter && dlPage.mp3Exporter.totalCount > 0 ? (" (" + dlPage.mp3Exporter.totalCount + ")") : "")
                    variant: "tab"
                    selected: dlPage.activeTab === 1
                    onClicked: dlPage.activeTab = 1
                }

                Text {
                    text: dlPage.activeTab === 0
                          ? (App.downloads.completedCount + " ready \u2022 " + App.formatBytes(App.downloads.offlineBytes) +
                             (App.downloads.activeCount > 0 ? (" \u2022 " + App.downloads.activeCount + " active") : ""))
                          : (dlPage.mp3Exporter
                             ? (dlPage.mp3Exporter.completedCount + " saved \u2022 " + dlPage.mp3Exporter.bitrate + " kbps" +
                                (dlPage.mp3Exporter.destinationIsRemovable ? " \u2022 USB" : "") +
                                (dlPage.mp3Exporter.activeCount > 0 ? (" \u2022 " + dlPage.mp3Exporter.activeCount + " active") : ""))
                             : "")
                    font.family: Theme.fontMono
                    font.pixelSize: 11
                    color: (dlPage.activeTab === 0 ? App.downloads.activeCount > 0 : !!(dlPage.mp3Exporter && dlPage.mp3Exporter.activeCount > 0)) ? Theme.goldBright : Theme.muted
                    Layout.fillWidth: true
                    horizontalAlignment: Text.AlignRight
                    elide: Text.ElideRight
                }

                GoldButton {
                    visible: dlPage.activeTab === 1 && !!(dlPage.mp3Exporter && dlPage.mp3Exporter.failedCount > 0 && !dlPage.mp3Exporter.active)
                    text: "Retry Failed"
                    variant: "glass"
                    compact: true
                    onClicked: if (dlPage.mp3Exporter) dlPage.mp3Exporter.retryFailed()
                }
                GoldButton {
                    visible: dlPage.activeTab === 1 && !!(dlPage.mp3Exporter && dlPage.mp3Exporter.totalCount > 0 && !dlPage.mp3Exporter.active)
                    text: "Clear Done"
                    variant: "ghost"
                    compact: true
                    onClicked: if (dlPage.mp3Exporter) dlPage.mp3Exporter.clearCompleted()
                }
                GoldButton {
                    visible: dlPage.activeTab === 1
                    text: "+ Bulk / Spotify"
                    iconName: "plus"
                    variant: "gold"
                    compact: true
                    onClicked: dlPage.openMp3StudioRequested()
                }
                GoldButton {
                    visible: dlPage.activeTab === 1
                    text: "Open Folder"
                    variant: "glass"
                    compact: true
                    onClicked: if (dlPage.mp3Exporter) dlPage.mp3Exporter.openExportFolder()
                }
                GoldButton {
                    text: "Change Folder"
                    variant: "ghost"
                    compact: true
                    onClicked: {
                        if (dlPage.activeTab === 1) dlPage.openMp3FolderRequested();
                        else dlPage.openDownloadFolderRequested();
                    }
                }
            }

            Rectangle {
                anchors.left: parent.left
                anchors.right: parent.right
                anchors.bottom: parent.bottom
                height: 1
                color: Theme.dividerSubtle
            }
        }

        ListView {
            id: dlList
            visible: dlPage.activeTab === 0
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            cacheBuffer: 800
            spacing: 10
            boundsBehavior: Flickable.StopAtBounds
            model: App.downloads.tasksModel

            ScrollBar.vertical: ScrollBar {
                policy: ScrollBar.AsNeeded
                width: 8
            }

            SmoothScrollBehavior {
                target: dlList
            }

            delegate: GlassPanel {
                readonly property string dlId: (typeof model !== "undefined" && model && model.id) ? String(model.id) : ""
                readonly property string dlTitle: (typeof model !== "undefined" && model && model.title) ? String(model.title) : ""
                readonly property string dlFileName: (typeof model !== "undefined" && model && model.file_name) ? String(model.file_name) : ""
                readonly property string dlQuality: (typeof model !== "undefined" && model && model.quality_label) ? String(model.quality_label) : ""
                readonly property string dlPosterUrl: (typeof model !== "undefined" && model && model.poster_url) ? String(model.poster_url) : ""
                readonly property string dlStatus: (typeof model !== "undefined" && model && model.status) ? String(model.status) : ""
                readonly property string dlError: (typeof model !== "undefined" && model && model.error) ? String(model.error) : ""
                readonly property double dlTotalBytes: (typeof model !== "undefined" && model && model.total_bytes) ? Number(model.total_bytes) : 0
                readonly property double dlDownloadedBytes: (typeof model !== "undefined" && model && model.downloaded_bytes) ? Number(model.downloaded_bytes) : 0
                readonly property double dlSpeedBps: (typeof model !== "undefined" && model && model.speed_bps) ? Number(model.speed_bps) : 0
                readonly property real dlProgress: (typeof model !== "undefined" && model && model.progress) ? Number(model.progress) : 0

                width: ListView.view ? (ListView.view.width - 8) : 320
                height: rowBody.implicitHeight + 24
                panelRadius: 14
                elevation: "tonal"

                RowLayout {
                    id: rowBody
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 12
                    spacing: 14

                    Rectangle {
                        Layout.preferredWidth: 52
                        Layout.preferredHeight: 74
                        Layout.alignment: Qt.AlignTop
                        radius: 9
                        color: Theme.dark ? "#13141B" : "#E5E0D5"
                        clip: true
                        Image {
                            anchors.fill: parent
                            source: App.thumbSource(dlPosterUrl)
                            fillMode: Image.PreserveAspectCrop
                            asynchronous: true
                            sourceSize.width: 112
                            sourceSize.height: 160
                        }
                    }

                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 6

                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 8

                            Text {
                                Layout.fillWidth: true
                                text: dlTitle || dlFileName || "Download"
                                font.family: Theme.fontSans
                                font.pixelSize: 14
                                font.weight: Font.Bold
                                color: Theme.text
                                elide: Text.ElideRight
                            }

                            Rectangle {
                                visible: dlQuality !== ""
                                implicitWidth: Math.min(130, dlQTxt.implicitWidth + 16)
                                implicitHeight: 22
                                Layout.preferredWidth: implicitWidth
                                Layout.maximumWidth: 130
                                Layout.preferredHeight: 22
                                radius: 7
                                clip: true
                                color: Theme.glassStrong
                                border.width: 1
                                border.color: Theme.borderGold
                                Text {
                                    id: dlQTxt
                                    anchors.left: parent.left
                                    anchors.right: parent.right
                                    anchors.leftMargin: 8
                                    anchors.rightMargin: 8
                                    anchors.verticalCenter: parent.verticalCenter
                                    horizontalAlignment: Text.AlignHCenter
                                    elide: Text.ElideRight
                                    text: dlQuality
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                }
                            }
                        }

                        Text {
                            Layout.fillWidth: true
                            text: dlStatus === "completed"
                                  ? "Ready Offline \u2022 " + App.formatBytes(dlTotalBytes) + " \u2022 " + dlFileName
                                  : (dlStatus === "failed"
                                     ? "Failed: " + (dlError || "Interrupted")
                                     : (Math.round(dlProgress * 100) + "% \u2022 " +
                                        App.formatBytes(dlDownloadedBytes) + " / " +
                                        App.formatBytes(dlTotalBytes) +
                                        (dlStatus === "downloading" ? " \u2022 " + App.formatBytes(dlSpeedBps) + "/s" : " \u2022 Paused")))
                            font.family: Theme.fontMono
                            font.pixelSize: 12
                            color: dlStatus === "completed" ? Theme.okGreen
                                   : (dlStatus === "failed" ? Theme.dangerRed : Theme.goldBright)
                            elide: Text.ElideRight
                        }

                        Rectangle {
                            Layout.fillWidth: true
                            implicitHeight: 6
                            Layout.preferredHeight: 6
                            radius: 3
                            color: Theme.border
                            Rectangle {
                                height: parent.height
                                radius: 3
                                width: parent.width * Math.max(0.0, Math.min(1.0, dlProgress))
                                gradient: Gradient {
                                    orientation: Gradient.Horizontal
                                    GradientStop { position: 0.0; color: Theme.ctaStart }
                                    GradientStop { position: 1.0; color: Theme.ctaEnd }
                                }
                            }
                        }

                        Flow {
                            Layout.fillWidth: true
                            spacing: 8

                            GoldButton {
                                visible: dlStatus === "downloading"
                                text: "Pause"
                                variant: "glass"
                                compact: true
                                onClicked: if (dlId !== "") App.downloads.pause(dlId)
                            }
                            GoldButton {
                                visible: dlStatus === "paused" || dlStatus === "failed"
                                text: "Resume"
                                variant: "glass"
                                compact: true
                                onClicked: if (dlId !== "") App.downloads.resume(dlId)
                            }
                            GoldButton {
                                visible: dlStatus === "completed"
                                text: "Play Offline"
                                iconName: "play"
                                compact: true
                                onClicked: if (dlId !== "") App.playOfflineFile(dlId)
                            }
                            GoldButton {
                                text: "Reveal Folder"
                                variant: "glass"
                                compact: true
                                onClicked: if (dlId !== "") App.downloads.revealInExplorer(dlId)
                            }
                            GoldButton {
                                text: "Delete"
                                variant: "danger"
                                compact: true
                                onClicked: if (dlId !== "") App.downloads.cancelAndDelete(dlId)
                            }
                        }
                    }
                }
            }
        }

        GlassPanel {
            visible: dlPage.activeTab === 0 && dlList.count === 0
            Layout.fillWidth: true
            Layout.preferredHeight: 150
            panelRadius: 18
            strong: true
            Text {
                anchors.centerIn: parent
                text: "No offline downloads yet.\nOpen any movie or episode and click Download to watch offline anytime."
                horizontalAlignment: Text.AlignHCenter
                font.family: Theme.fontSans
                font.pixelSize: 14
                color: Theme.muted
            }
        }

        // TAB 1: Music MP3 Exports
        ListView {
            id: mp3List
            visible: dlPage.activeTab === 1 && count > 0
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            spacing: 10
            boundsBehavior: Flickable.StopAtBounds
            model: dlPage.mp3Exporter

            ScrollBar.vertical: ScrollBar {
                policy: ScrollBar.AsNeeded
                width: 8
            }

            SmoothScrollBehavior {
                target: mp3List
            }

            delegate: GlassPanel {
                width: ListView.view ? (ListView.view.width - 8) : 320
                height: mp3RowBody.implicitHeight + 22
                panelRadius: 14
                elevation: "tonal"

                RowLayout {
                    id: mp3RowBody
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 11
                    spacing: 12

                    Rectangle {
                        Layout.preferredWidth: 46
                        Layout.preferredHeight: 46
                        radius: 9
                        clip: true
                        color: Theme.glassStrong
                        AuroraIcon {
                            visible: !model.cover_url
                            anchors.centerIn: parent
                            name: "music_note"
                            iconSize: 18
                            color: Theme.goldBright
                        }
                        Image {
                            anchors.fill: parent
                            source: model.cover_url ? App.thumbSource(model.cover_url) : ""
                            fillMode: Image.PreserveAspectCrop
                            asynchronous: true
                        }
                    }

                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 4

                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 8
                            Text {
                                Layout.fillWidth: true
                                text: model.title || "Track"
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.Bold
                                color: Theme.text
                                elide: Text.ElideRight
                            }
                            Text {
                                text: model.stage || ""
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                font.weight: Font.Bold
                                color: (model.stage === "Done" || model.stage === "Skipped") ? Theme.okGreen
                                       : (model.stage === "Failed" ? Theme.dangerRed : Theme.goldBright)
                            }
                        }

                        Text {
                            Layout.fillWidth: true
                            text: (model.artist || "Unknown") + (model.dest_dir ? (" \u2022 " + model.dest_dir) : "") +
                                  (model.stage === "Failed" && model.error ? (" \u2022 " + model.error) : "")
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            color: Theme.muted
                            elide: Text.ElideRight
                        }

                        Rectangle {
                            visible: model.stage !== "Done" && model.stage !== "Skipped" && model.stage !== "Failed" && model.stage !== "Cancelled"
                            Layout.fillWidth: true
                            Layout.preferredHeight: 4
                            radius: 2
                            color: Theme.border
                            Rectangle {
                                height: parent.height
                                radius: 2
                                width: parent.width * Math.max(0.0, Math.min(1.0, model.progress || 0))
                                gradient: Gradient {
                                    orientation: Gradient.Horizontal
                                    GradientStop { position: 0.0; color: Theme.ctaStart }
                                    GradientStop { position: 1.0; color: Theme.ctaEnd }
                                }
                            }
                        }
                    }

                    GoldButton {
                        visible: model.stage === "Done" || model.stage === "Skipped"
                        text: "Play"
                        iconName: "play"
                        compact: true
                        onClicked: if (dlPage.mp3Exporter) dlPage.mp3Exporter.openFile(model.output_path)
                    }
                    GoldButton {
                        visible: model.stage === "Done" || model.stage === "Skipped"
                        text: "Reveal"
                        variant: "glass"
                        compact: true
                        onClicked: if (dlPage.mp3Exporter) dlPage.mp3Exporter.revealFile(model.output_path)
                    }
                    GoldButton {
                        visible: model.stage === "Queued" || model.stage === "Downloading" || model.stage === "Preparing" || model.stage === "Converting" || model.stage === "Tagging" || model.stage === "Copying"
                        text: "Cancel"
                        variant: "danger"
                        compact: true
                        onClicked: if (dlPage.mp3Exporter) dlPage.mp3Exporter.cancelItem(model.job_id)
                    }
                }
            }
        }

        GlassPanel {
            visible: dlPage.activeTab === 1 && mp3List.count === 0
            Layout.fillWidth: true
            Layout.preferredHeight: 150
            panelRadius: 18
            strong: true
            Text {
                anchors.centerIn: parent
                text: "No MP3 exports queued yet.\nOpen Aurora Music, click Download MP3 on any album or playlist, or toggle Select for multiple tracks."
                horizontalAlignment: Text.AlignHCenter
                font.family: Theme.fontSans
                font.pixelSize: 14
                color: Theme.muted
            }
        }
    }
}
