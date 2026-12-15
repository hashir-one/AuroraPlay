import QtQuick
import QtQuick.Controls
import QtQuick.Dialogs
import QtQuick.Layouts
import "../theme"
import "../components"

Item {
    id: dlPage

    FolderDialog {
        id: folderDialog
        title: "Choose Downloads Folder"
        onAccepted: {
            var p = App.urlToLocalPath(selectedFolder);
            if (p !== "") App.setDownloadDir(p);
        }
    }

    ColumnLayout {
        anchors.fill: parent
        anchors.margins: 24
        spacing: 16

        GlassPanel {
            Layout.fillWidth: true
            Layout.preferredHeight: 78
            panelRadius: 18
            strong: true
            accentRim: true

            RowLayout {
                anchors.fill: parent
                anchors.margins: 16
                spacing: 12

                Column {
                    Layout.fillWidth: true
                    spacing: 3
                    Text {
                        text: "Offline Downloads & Queue (" + App.downloads.items.length + ")"
                        font.family: Theme.fontSans
                        font.pixelSize: 20
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        text: "Save Folder: " + App.downloadDir
                        font.family: Theme.fontMono
                        font.pixelSize: 12
                        color: Theme.muted
                        elide: Text.ElideMiddle
                        width: parent.width
                    }
                }

                GoldButton {
                    text: "Change Folder"
                    variant: "glass"
                    compact: true
                    onClicked: folderDialog.open()
                }
            }
        }

        ListView {
            id: dlList
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            cacheBuffer: 800
            spacing: 10
            model: App.downloads.items

            SmoothScrollBehavior {
                anchors.fill: parent
                target: dlList
            }

            delegate: GlassPanel {
                width: ListView.view.width
                height: 94
                panelRadius: 16
                lightweight: true
                strong: true

                RowLayout {
                    anchors.fill: parent
                    anchors.margins: 12
                    spacing: 14

                    Rectangle {
                        width: 48
                        height: 68
                        radius: 9
                        color: Theme.dark ? "#13141B" : "#E5E0D5"
                        clip: true
                        Image {
                            anchors.fill: parent
                            source: App.thumbSource(modelData.poster_url || "")
                            fillMode: Image.PreserveAspectCrop
                            asynchronous: true
                            sourceSize.width: 112
                            sourceSize.height: 160
                        }
                    }

                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 5

                        Text {
                            Layout.fillWidth: true
                            text: (modelData.title || modelData.file_name) + (modelData.quality_label ? " \u2022 " + modelData.quality_label : "")
                            font.family: Theme.fontSans
                            font.pixelSize: 14
                            font.weight: Font.Bold
                            color: Theme.text
                            elide: Text.ElideRight
                        }

                        Text {
                            Layout.fillWidth: true
                            text: modelData.status === "completed"
                                  ? "Ready Offline \u2022 " + App.formatBytes(modelData.total_bytes || 0) + " \u2022 " + (modelData.file_name || "")
                                  : (modelData.status === "failed"
                                     ? "Failed: " + (modelData.error || "Interrupted")
                                     : (Math.round((modelData.progress || 0) * 100) + "% \u2022 " +
                                        App.formatBytes(modelData.downloaded_bytes || 0) + " / " +
                                        App.formatBytes(modelData.total_bytes || 0) +
                                        (modelData.status === "downloading" ? " \u2022 " + App.formatBytes(modelData.speed_bps || 0) + "/s" : " \u2022 Paused")))
                            font.family: Theme.fontMono
                            font.pixelSize: 12
                            color: modelData.status === "completed" ? Theme.okGreen
                                   : (modelData.status === "failed" ? Theme.dangerRed : Theme.goldBright)
                            elide: Text.ElideRight
                        }

                        Rectangle {
                            Layout.fillWidth: true
                            height: 6
                            radius: 3
                            color: Theme.border
                            Rectangle {
                                height: parent.height
                                radius: 3
                                width: parent.width * (modelData.progress || 0)
                                gradient: Gradient {
                                    orientation: Gradient.Horizontal
                                    GradientStop { position: 0.0; color: Theme.ctaStart }
                                    GradientStop { position: 1.0; color: Theme.ctaEnd }
                                }
                            }
                        }
                    }

                    Row {
                        spacing: 8
                        GoldButton {
                            visible: modelData.status === "downloading"
                            text: "Pause"
                            variant: "glass"
                            compact: true
                            onClicked: App.downloads.pause(modelData.id)
                        }
                        GoldButton {
                            visible: modelData.status === "paused" || modelData.status === "failed"
                            text: "Resume"
                            variant: "glass"
                            compact: true
                            onClicked: App.downloads.resume(modelData.id)
                        }
                        GoldButton {
                            visible: modelData.status === "completed"
                            text: "\u25B6 Play Offline"
                            compact: true
                            onClicked: App.playOfflineFile(modelData.id)
                        }
                        GoldButton {
                            text: "Reveal Folder"
                            variant: "glass"
                            compact: true
                            onClicked: App.downloads.revealInExplorer(modelData.id)
                        }
                        GoldButton {
                            text: "Delete"
                            variant: "danger"
                            compact: true
                            onClicked: App.downloads.cancelAndDelete(modelData.id)
                        }
                    }
                }
            }
        }

        GlassPanel {
            visible: App.downloads.items.length === 0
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
    }
}
