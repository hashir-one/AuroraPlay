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
        anchors.margins: 22
        spacing: 14

        GlassPanel {
            Layout.fillWidth: true
            Layout.preferredHeight: hdrFlow.implicitHeight + 28
            panelRadius: 18
            strong: true
            accentRim: true

            Flow {
                id: hdrFlow
                anchors.fill: parent
                anchors.margins: 14
                spacing: 12

                Column {
                    width: Math.max(240, hdrFlow.width - 360)
                    spacing: 4
                    Text {
                        width: parent.width
                        text: "Offline Downloads & Vault (" + App.downloads.items.length + ")"
                        font.family: Theme.fontSans
                        font.pixelSize: 20
                        font.weight: Font.Black
                        color: Theme.text
                        elide: Text.ElideRight
                    }
                    Text {
                        width: parent.width
                        text: "Save Folder: " + App.downloadDir
                        font.family: Theme.fontMono
                        font.pixelSize: 11
                        color: Theme.muted
                        elide: Text.ElideMiddle
                    }
                }

                Row {
                    spacing: 8
                    Rectangle {
                        height: 30
                        width: stDoneTxt.implicitWidth + 18
                        radius: 15
                        color: Theme.glass
                        border.width: 1
                        border.color: Theme.borderSoft
                        Text {
                            id: stDoneTxt
                            anchors.centerIn: parent
                            text: App.downloads.completedCount + " Ready \u2022 " + App.formatBytes(App.downloads.offlineBytes)
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.okGreen
                        }
                    }
                    Rectangle {
                        visible: App.downloads.activeCount > 0
                        height: 30
                        width: stActTxt.implicitWidth + 18
                        radius: 15
                        color: Theme.glass
                        border.width: 1
                        border.color: Theme.borderGold
                        Text {
                            id: stActTxt
                            anchors.centerIn: parent
                            text: App.downloads.activeCount + " Active"
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.goldBright
                        }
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
            boundsBehavior: Flickable.StopAtBounds
            model: App.downloads.items

            ScrollBar.vertical: ScrollBar {
                policy: ScrollBar.AsNeeded
                width: 8
            }

            SmoothScrollBehavior {
                anchors.fill: parent
                target: dlList
            }

            delegate: GlassPanel {
                width: ListView.view.width - 8
                height: rowBody.implicitHeight + 24
                panelRadius: 16
                lightweight: true
                strong: true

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
                            source: App.thumbSource(modelData.poster_url || "")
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
                                text: modelData.title || modelData.file_name || "Download"
                                font.family: Theme.fontSans
                                font.pixelSize: 14
                                font.weight: Font.Bold
                                color: Theme.text
                                elide: Text.ElideRight
                            }

                            Rectangle {
                                visible: (modelData.quality_label || "") !== ""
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
                                    text: modelData.quality_label || ""
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                }
                            }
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
                            implicitHeight: 6
                            Layout.preferredHeight: 6
                            radius: 3
                            color: Theme.border
                            Rectangle {
                                height: parent.height
                                radius: 3
                                width: parent.width * Math.max(0.0, Math.min(1.0, modelData.progress || 0))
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
                                text: "Play Offline"
                                iconName: "play"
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
