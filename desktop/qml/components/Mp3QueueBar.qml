import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

GlassPanel {
    id: bar
    signal openDownloadsPageRequested()

    readonly property var exporter: (App && App.music) ? App.music.mp3Exporter : null
    readonly property int totalCount: exporter ? exporter.totalCount : 0
    readonly property int doneCount: exporter ? exporter.completedCount : 0
    readonly property int failCount: exporter ? exporter.failedCount : 0
    readonly property bool isActive: exporter ? exporter.active : false
    readonly property real progress: exporter ? exporter.overallProgress : 0

    property bool expanded: false
    property bool dismissed: false

    onIsActiveChanged: {
        if (isActive) dismissed = false;
    }
    onTotalCountChanged: {
        if (totalCount === 0) {
            expanded = false;
            dismissed = false;
        }
    }

    visible: totalCount > 0 && !dismissed
    width: expanded ? 390 : 316
    height: expanded ? Math.min(300, 108 + Math.min(totalCount, 5) * 44) : 56
    panelRadius: 16
    strong: true
    accentRim: isActive
    elevation: "floating"

    Behavior on width { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }
    Behavior on height { NumberAnimation { duration: 180; easing.type: Easing.OutCubic } }

    ColumnLayout {
        anchors.fill: parent
        anchors.margins: 10
        spacing: 8

        // Header Pill
        RowLayout {
            Layout.fillWidth: true
            spacing: 8

            Rectangle {
                Layout.preferredWidth: 28
                Layout.preferredHeight: 28
                radius: 9
                color: bar.failCount > 0 && !bar.isActive ? Qt.rgba(0.9, 0.25, 0.25, 0.16) : (bar.isActive ? Theme.surfaceTonalActive : Theme.okBg)
                AuroraIcon {
                    anchors.centerIn: parent
                    name: bar.isActive ? "download" : (bar.failCount > 0 ? "bolt" : "check")
                    iconSize: 13
                    color: bar.failCount > 0 && !bar.isActive ? Theme.dangerRed : (bar.isActive ? Theme.goldBright : Theme.okGreen)
                }
            }

            ColumnLayout {
                Layout.fillWidth: true
                spacing: 2
                RowLayout {
                    Layout.fillWidth: true
                    spacing: 6
                    Text {
                        text: bar.isActive
                              ? ("MP3 Export " + bar.doneCount + "/" + bar.totalCount)
                              : (bar.failCount > 0
                                 ? (bar.doneCount + " saved \u2022 " + bar.failCount + " failed")
                                 : (bar.doneCount + " MP3" + (bar.doneCount === 1 ? "" : "s") + " ready"))
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        font.weight: Font.Bold
                        color: Theme.text
                    }
                    Text {
                        Layout.fillWidth: true
                        text: (bar.exporter && bar.exporter.destinationIsRemovable) ? "USB" : ""
                        font.family: Theme.fontMono
                        font.pixelSize: 9
                        font.weight: Font.Bold
                        color: Theme.okGreen
                    }
                }
                Text {
                    Layout.fillWidth: true
                    text: bar.exporter ? (bar.exporter.currentStageText || "") : ""
                    font.family: Theme.fontMono
                    font.pixelSize: 9
                    color: Theme.muted
                    elide: Text.ElideRight
                }
            }

            GoldButton {
                iconName: bar.expanded ? "chevron_down" : "chevron_up"
                iconOnly: true
                variant: "ghost"
                compact: true
                onClicked: bar.expanded = !bar.expanded
            }
            GoldButton {
                iconName: bar.isActive ? "close" : "close"
                iconOnly: true
                variant: "ghost"
                compact: true
                onClicked: {
                    if (bar.isActive && bar.exporter) {
                        bar.dismissed = true;
                    } else if (bar.exporter) {
                        bar.exporter.clearCompleted();
                    }
                }
            }
        }

        // Progress Bar
        Rectangle {
            Layout.fillWidth: true
            Layout.preferredHeight: 4
            radius: 2
            color: Theme.borderSoft
            Rectangle {
                height: parent.height
                radius: 2
                width: parent.width * Math.max(0.0, Math.min(1.0, bar.progress))
                gradient: Gradient {
                    orientation: Gradient.Horizontal
                    GradientStop { position: 0.0; color: Theme.ctaStart }
                    GradientStop { position: 1.0; color: Theme.ctaEnd }
                }
            }
        }

        // Expanded Queue List
        ListView {
            visible: bar.expanded
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            spacing: 4
            model: bar.exporter
            boundsBehavior: Flickable.StopAtBounds

            ScrollBar.vertical: ScrollBar {
                policy: ScrollBar.AsNeeded
                width: 5
            }

            delegate: Rectangle {
                width: ListView.view ? (ListView.view.width - 6) : 340
                height: 40
                radius: 8
                color: Theme.surfaceTonal

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 8
                    anchors.rightMargin: 6
                    spacing: 8

                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 1
                        Text {
                            Layout.fillWidth: true
                            text: model.title || "Track"
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            font.weight: Font.DemiBold
                            color: Theme.text
                            elide: Text.ElideRight
                        }
                        Text {
                            Layout.fillWidth: true
                            text: model.stage === "Failed"
                                  ? ("Failed: " + (model.error || "Error"))
                                  : (model.stage + (model.stage === "Downloading" || model.stage === "Converting" ? (" \u2022 " + Math.round((model.progress || 0) * 100) + "%") : ""))
                            font.family: Theme.fontMono
                            font.pixelSize: 9
                            color: model.stage === "Done" || model.stage === "Skipped" ? Theme.okGreen
                                   : (model.stage === "Failed" ? Theme.dangerRed : Theme.muted)
                            elide: Text.ElideRight
                        }
                    }

                    GoldButton {
                        visible: model.stage === "Queued" || model.stage === "Downloading" || model.stage === "Converting" || model.stage === "Tagging" || model.stage === "Copying" || model.stage === "Preparing"
                        iconName: "close"
                        iconOnly: true
                        variant: "ghost"
                        compact: true
                        onClicked: if (bar.exporter) bar.exporter.cancelItem(model.job_id)
                    }
                    GoldButton {
                        visible: model.stage === "Done" || model.stage === "Skipped"
                        text: "Show"
                        variant: "ghost"
                        compact: true
                        onClicked: if (bar.exporter) bar.exporter.revealFile(model.output_path)
                    }
                }
            }
        }

        // Expanded Footer Actions
        RowLayout {
            visible: bar.expanded
            Layout.fillWidth: true
            spacing: 6

            GoldButton {
                text: "Open Folder"
                variant: "glass"
                compact: true
                onClicked: if (bar.exporter) bar.exporter.openExportFolder()
            }
            GoldButton {
                text: "View All"
                variant: "ghost"
                compact: true
                onClicked: bar.openDownloadsPageRequested()
            }
            Item { Layout.fillWidth: true }
            GoldButton {
                visible: bar.failCount > 0 && !bar.isActive
                text: "Retry"
                variant: "glass"
                compact: true
                onClicked: if (bar.exporter) bar.exporter.retryFailed()
            }
            GoldButton {
                visible: bar.isActive
                text: "Cancel All"
                variant: "danger"
                compact: true
                onClicked: if (bar.exporter) bar.exporter.cancelAll()
            }
            GoldButton {
                visible: !bar.isActive
                text: "Clear"
                variant: "ghost"
                compact: true
                onClicked: if (bar.exporter) bar.exporter.clearCompleted()
            }
        }
    }
}
