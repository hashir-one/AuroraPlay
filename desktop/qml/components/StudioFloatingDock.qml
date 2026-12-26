import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Item {
    id: dock
    property var studio: (App && App.music) ? App.music.studio : null
    property var exporter: (App && App.music) ? App.music.mp3Exporter : null
    property int activePart: 0
    property int partStartIdx: 0
    property int partEndIdx: 0
    property bool hasActiveExport: !!(exporter && exporter.totalCount > 0)

    signal openMp3FolderRequested()
    signal downloadClicked()

    implicitHeight: 62
    implicitWidth: Math.min(740, parent ? parent.width - 32 : 700)

    function shortFolder(path) {
        var p = String(path || "").replace(/\\/g, "/");
        if (p === "") return "Music / AuroraPlay";
        var parts = p.split("/").filter(function(s) { return s.length > 0; });
        if (parts.length >= 2) return parts[parts.length - 2] + " / " + parts[parts.length - 1];
        return parts.length === 1 ? parts[0] : p;
    }

    readonly property string destDisplay: {
        if (!exporter) return "Music / AuroraPlay";
        if (exporter.destinationIsRemovable) {
            return exporter.destinationLabel !== "" ? exporter.destinationLabel : shortFolder(exporter.exportDir);
        }
        return shortFolder(exporter.exportDir);
    }

    readonly property string destSubLabel: {
        if (!exporter) return "320 kbps";
        var parts = [exporter.bitrate + " kbps"];
        if (exporter.carStereoMode) parts.push("Car USB");
        else if (exporter.continueNumbering) parts.push("#" + String(exporter.nextTrackNumberPreview).padStart(2, "0") + "+");
        return parts.join(" · ");
    }

    readonly property string ctaText: {
        if (activePart > 0 && partEndIdx > partStartIdx) {
            return "Download Part " + activePart + " (" + (partEndIdx - partStartIdx) + ")";
        }
        var n = studio ? studio.checkedCount : 0;
        return n === 1 ? "Download 1 MP3" : ("Download " + n + " MP3s");
    }

    readonly property bool ctaEnabled: {
        if (activePart > 0 && partEndIdx > partStartIdx) return true;
        return !!(studio && studio.checkedCount > 0);
    }

    GlassPanel {
        anchors.fill: parent
        strong: true
        elevation: "floating"
        panelRadius: 20
        accentRim: !!(exporter && exporter.active)

        RowLayout {
            anchors.fill: parent
            anchors.leftMargin: 10
            anchors.rightMargin: 9
            spacing: 12

            // Destination Selector Trigger
            Rectangle {
                id: destTrigger
                Layout.preferredHeight: 44
                Layout.maximumWidth: 235
                implicitWidth: destTriggerRow.implicitWidth + 18
                radius: 13
                color: destMa.containsMouse || destPopup.opened ? Theme.surfaceTonalHover : "transparent"

                RowLayout {
                    id: destTriggerRow
                    anchors.verticalCenter: parent.verticalCenter
                    anchors.left: parent.left
                    anchors.leftMargin: 8
                    spacing: 9

                    Rectangle {
                        Layout.preferredWidth: 32
                        Layout.preferredHeight: 32
                        radius: 9
                        color: (exporter && exporter.destinationIsRemovable) ? Theme.okBg : Theme.surfaceTonal
                        AuroraIcon {
                            anchors.centerIn: parent
                            name: (exporter && exporter.destinationIsRemovable) ? "usb" : "folder"
                            iconSize: 15
                            color: (exporter && exporter.destinationIsRemovable) ? Theme.okGreen : Theme.textSub
                        }
                    }

                    ColumnLayout {
                        spacing: 1
                        RowLayout {
                            spacing: 5
                            Text {
                                text: dock.destDisplay
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                font.weight: Font.DemiBold
                                color: Theme.text
                                elide: Text.ElideRight
                                Layout.maximumWidth: 146
                            }
                            AuroraIcon {
                                name: destPopup.opened ? "chevron_down" : "chevron_up"
                                iconSize: 11
                                color: Theme.muted
                            }
                        }
                        Text {
                            text: dock.destSubLabel
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            color: Theme.muted
                        }
                    }
                }

                MouseArea {
                    id: destMa
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: {
                        if (destPopup.opened) {
                            destPopup.close();
                        } else {
                            if (exporter) exporter.refreshDrives();
                            destPopup.open();
                        }
                    }
                }
            }

            // Center: Quiet Estimate (Idle) OR Live Progress Bar (Exporting/Done)
            Item {
                Layout.fillWidth: true
                Layout.fillHeight: true

                RowLayout {
                    visible: !dock.hasActiveExport
                    anchors.centerIn: parent
                    spacing: 8
                    Text {
                        text: {
                            var est = (studio && studio.estimatedCheckedBytes > 0)
                                      ? ("~" + App.formatBytes(studio.estimatedCheckedBytes))
                                      : "Ready";
                            return est + " · ID3v2.3 tagged";
                        }
                        font.family: Theme.fontMono
                        font.pixelSize: 11
                        color: Theme.muted
                    }
                }

                ColumnLayout {
                    visible: dock.hasActiveExport
                    anchors.fill: parent
                    anchors.topMargin: 10
                    anchors.bottomMargin: 10
                    spacing: 5

                    RowLayout {
                        Layout.fillWidth: true
                        spacing: 8

                        Text {
                            Layout.fillWidth: true
                            text: {
                                if (!exporter) return "";
                                if (exporter.active) {
                                    return "Exporting " + exporter.completedCount + " of " + exporter.totalCount;
                                }
                                var s = exporter.completedCount + " ready";
                                if (exporter.destinationIsRemovable) s += " · Safe to eject";
                                if (exporter.failedCount > 0) s += " · " + exporter.failedCount + " failed";
                                return s;
                            }
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: Font.Medium
                            color: Theme.text
                            elide: Text.ElideRight
                        }

                        Text {
                            visible: !!(exporter && exporter.active)
                            text: "Cancel"
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            font.weight: Font.DemiBold
                            color: Theme.dangerRed
                            MouseArea {
                                anchors.fill: parent
                                anchors.margins: -4
                                cursorShape: Qt.PointingHandCursor
                                onClicked: if (exporter) exporter.cancelAll()
                            }
                        }

                        Text {
                            visible: !!(exporter && !exporter.active && exporter.failedCount > 0)
                            text: "Retry"
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            font.weight: Font.DemiBold
                            color: Theme.warnAmber
                            MouseArea {
                                anchors.fill: parent
                                anchors.margins: -4
                                cursorShape: Qt.PointingHandCursor
                                onClicked: if (exporter) exporter.retryFailed()
                            }
                        }

                        Text {
                            visible: !!(exporter && !exporter.active)
                            text: "Open"
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            font.weight: Font.DemiBold
                            color: Theme.goldBright
                            MouseArea {
                                anchors.fill: parent
                                anchors.margins: -4
                                cursorShape: Qt.PointingHandCursor
                                onClicked: if (exporter) exporter.openExportFolder()
                            }
                        }

                        Text {
                            visible: !!(exporter && !exporter.active)
                            text: "Clear"
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            color: Theme.muted
                            MouseArea {
                                anchors.fill: parent
                                anchors.margins: -4
                                cursorShape: Qt.PointingHandCursor
                                onClicked: if (exporter) exporter.clearCompleted()
                            }
                        }
                    }

                    Rectangle {
                        Layout.fillWidth: true
                        Layout.preferredHeight: 4
                        radius: 2
                        color: Theme.surfaceTonalHover
                        clip: true

                        Rectangle {
                            height: parent.height
                            radius: 2
                            width: Math.max(0, parent.width * (exporter ? exporter.overallProgress : 0))
                            gradient: Gradient {
                                orientation: Gradient.Horizontal
                                GradientStop { position: 0.0; color: Theme.ctaMid }
                                GradientStop { position: 1.0; color: Theme.ctaStart }
                            }
                            Behavior on width { NumberAnimation { duration: 150; easing.type: Easing.OutCubic } }
                        }
                    }
                }
            }

            // Single Sculpted Champagne-Gold CTA
            GoldButton {
                text: dock.ctaText
                iconName: "download"
                variant: "gold"
                compact: false
                implicitHeight: 42
                enabledBtn: dock.ctaEnabled
                onClicked: dock.downloadClicked()
            }
        }
    }

    // Export Destination & Options Popover (Floats cleanly above dock)
    Popup {
        id: destPopup
        parent: dock
        x: 0
        y: -implicitHeight - 10
        width: 318
        padding: 16
        closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutsideParent

        background: GlassPanel {
            strong: true
            elevation: "floating"
            panelRadius: 18
        }

        contentItem: ColumnLayout {
            spacing: 12

            RowLayout {
                Layout.fillWidth: true
                Text {
                    text: "Export destination"
                    font.family: Theme.fontSans
                    font.pixelSize: 13
                    font.weight: Font.Bold
                    color: Theme.text
                    Layout.fillWidth: true
                }
                GoldButton {
                    iconName: "refresh"
                    iconOnly: true
                    compact: true
                    variant: "ghost"
                    onClicked: if (exporter) exporter.refreshDrives()
                }
                GoldButton {
                    iconName: "close"
                    iconOnly: true
                    compact: true
                    variant: "ghost"
                    onClicked: destPopup.close()
                }
            }

            // Default Music Folder
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 6

                Rectangle {
                    readonly property bool isSel: !!(exporter && exporter.exportDir === exporter.defaultExportDir)
                    Layout.fillWidth: true
                    Layout.preferredHeight: 40
                    radius: 11
                    color: isSel ? Theme.surfaceTonalActive : (defMa.containsMouse ? Theme.surfaceTonalHover : Theme.surfaceTonal)
                    border.width: isSel ? 1 : 0
                    border.color: Theme.borderGold

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 12
                        anchors.rightMargin: 12
                        spacing: 8
                        AuroraIcon { name: "folder"; iconSize: 13; color: parent.parent.isSel ? Theme.goldBright : Theme.textSub }
                        Text {
                            Layout.fillWidth: true
                            text: "Default Music folder"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: Font.Medium
                            color: parent.parent.isSel ? Theme.goldBright : Theme.text
                        }
                    }

                    MouseArea {
                        id: defMa
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: {
                            if (exporter) exporter.setExportDir(exporter.defaultExportDir);
                        }
                    }
                }

                // Detected Removable USB Drives
                Repeater {
                    model: exporter ? exporter.removableDrives : []
                    delegate: Rectangle {
                        readonly property string drvPath: String(modelData.root_path || "")
                        readonly property bool isSel: !!(exporter && drvPath !== "" && exporter.exportDir.toLowerCase().indexOf(drvPath.toLowerCase()) === 0)
                        Layout.fillWidth: true
                        Layout.preferredHeight: 40
                        radius: 11
                        color: isSel ? Theme.surfaceTonalActive : (usbMa.containsMouse ? Theme.surfaceTonalHover : Theme.surfaceTonal)
                        border.width: isSel ? 1 : 0
                        border.color: Theme.borderGold

                        RowLayout {
                            anchors.fill: parent
                            anchors.leftMargin: 12
                            anchors.rightMargin: 12
                            spacing: 8
                            Rectangle { width: 7; height: 7; radius: 3.5; color: Theme.okGreen }
                            Text {
                                Layout.fillWidth: true
                                text: (modelData.label ? (modelData.label + " (" + drvPath + ")") : drvPath)
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                font.weight: Font.Medium
                                color: parent.parent.isSel ? Theme.goldBright : Theme.text
                                elide: Text.ElideRight
                            }
                            Text {
                                text: App.formatBytes(Number(modelData.free_bytes || 0))
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                color: Theme.muted
                            }
                        }

                        MouseArea {
                            id: usbMa
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: {
                                if (exporter && drvPath !== "") {
                                    exporter.setExportDir(drvPath + (drvPath.endsWith("\\") || drvPath.endsWith("/") ? "" : "/") + "AuroraPlay");
                                }
                            }
                        }
                    }
                }

                Text {
                    text: "Choose custom folder…"
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    font.weight: Font.Medium
                    color: Theme.textSub
                    leftPadding: 6
                    topPadding: 2
                    MouseArea {
                        anchors.fill: parent
                        cursorShape: Qt.PointingHandCursor
                        onClicked: {
                            destPopup.close();
                            dock.openMp3FolderRequested();
                        }
                    }
                }
            }

            Rectangle { Layout.fillWidth: true; height: 1; color: Theme.dividerSubtle }

            // Preset Segmented Toggle
            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: 34
                radius: 10
                color: Theme.surfaceTonal

                RowLayout {
                    anchors.fill: parent
                    anchors.margins: 3
                    spacing: 3

                    Rectangle {
                        Layout.fillWidth: true
                        Layout.fillHeight: true
                        radius: 7
                        color: !(exporter && exporter.carStereoMode) ? Theme.surfaceTonalHover : "transparent"
                        Text {
                            anchors.centerIn: parent
                            text: "Standard"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: Font.DemiBold
                            color: !(exporter && exporter.carStereoMode) ? Theme.text : Theme.muted
                        }
                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: if (exporter) exporter.applyPreset("standard")
                        }
                    }
                    Rectangle {
                        Layout.fillWidth: true
                        Layout.fillHeight: true
                        radius: 7
                        color: !!(exporter && exporter.carStereoMode) ? Theme.surfaceTonalHover : "transparent"
                        Text {
                            anchors.centerIn: parent
                            text: "Car Stereo USB"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: Font.DemiBold
                            color: !!(exporter && exporter.carStereoMode) ? Theme.text : Theme.muted
                        }
                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: if (exporter) exporter.applyPreset("car_stereo")
                        }
                    }
                }
            }

            // Bitrate Row
            RowLayout {
                Layout.fillWidth: true
                spacing: 6
                Text {
                    text: "Bitrate"
                    font.family: Theme.fontSans
                    font.pixelSize: 11
                    color: Theme.muted
                    Layout.fillWidth: true
                }
                Repeater {
                    model: [320, 192, 128]
                    delegate: Rectangle {
                        readonly property bool active: !!(exporter && exporter.bitrate === modelData)
                        implicitWidth: 50
                        implicitHeight: 24
                        radius: 7
                        color: active ? Theme.surfaceTonalActive : Theme.surfaceTonal
                        border.width: active ? 1 : 0
                        border.color: Theme.borderGold
                        Text {
                            anchors.centerIn: parent
                            text: modelData + "k"
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            font.weight: Font.DemiBold
                            color: active ? Theme.goldBright : Theme.muted
                        }
                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: if (exporter) exporter.setBitrate(modelData)
                        }
                    }
                }
            }

            // 2x2 Options
            GridLayout {
                Layout.fillWidth: true
                columns: 2
                rowSpacing: 8
                columnSpacing: 10

                CheckBox {
                    text: "Skip duplicates"
                    checked: !!(exporter && exporter.skipDuplicates)
                    onToggled: if (exporter) exporter.setSkipDuplicates(checked)
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    contentItem: Text {
                        text: parent.text
                        font: parent.font
                        color: Theme.textSub
                        leftPadding: parent.indicator.width + 6
                        verticalAlignment: Text.AlignVCenter
                    }
                    indicator: Rectangle {
                        implicitWidth: 15; implicitHeight: 15; radius: 4
                        anchors.verticalCenter: parent.verticalCenter
                        color: parent.checked ? Theme.gold : "transparent"
                        border.width: parent.checked ? 0 : 1.5
                        border.color: Theme.muted
                        AuroraIcon { visible: parent.parent.checked; anchors.centerIn: parent; name: "check"; iconSize: 10; color: Theme.ctaInk; strokeWidth: 2.5 }
                    }
                }
                CheckBox {
                    text: "Continue #"
                    checked: !!(exporter && exporter.continueNumbering)
                    onToggled: if (exporter) exporter.setContinueNumbering(checked)
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    contentItem: Text {
                        text: parent.text
                        font: parent.font
                        color: Theme.textSub
                        leftPadding: parent.indicator.width + 6
                        verticalAlignment: Text.AlignVCenter
                    }
                    indicator: Rectangle {
                        implicitWidth: 15; implicitHeight: 15; radius: 4
                        anchors.verticalCenter: parent.verticalCenter
                        color: parent.checked ? Theme.gold : "transparent"
                        border.width: parent.checked ? 0 : 1.5
                        border.color: Theme.muted
                        AuroraIcon { visible: parent.parent.checked; anchors.centerIn: parent; name: "check"; iconSize: 10; color: Theme.ctaInk; strokeWidth: 2.5 }
                    }
                }
                CheckBox {
                    text: "Flat folder"
                    checked: !!(exporter && exporter.folderLayout === "flat")
                    onToggled: if (exporter) exporter.setFolderLayout(checked ? "flat" : "playlist")
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    contentItem: Text {
                        text: parent.text
                        font: parent.font
                        color: Theme.textSub
                        leftPadding: parent.indicator.width + 6
                        verticalAlignment: Text.AlignVCenter
                    }
                    indicator: Rectangle {
                        implicitWidth: 15; implicitHeight: 15; radius: 4
                        anchors.verticalCenter: parent.verticalCenter
                        color: parent.checked ? Theme.gold : "transparent"
                        border.width: parent.checked ? 0 : 1.5
                        border.color: Theme.muted
                        AuroraIcon { visible: parent.parent.checked; anchors.centerIn: parent; name: "check"; iconSize: 10; color: Theme.ctaInk; strokeWidth: 2.5 }
                    }
                }
                CheckBox {
                    text: "Save .m3u"
                    checked: !!(exporter && exporter.writeM3uPlaylist)
                    onToggled: if (exporter) exporter.setWriteM3uPlaylist(checked)
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    contentItem: Text {
                        text: parent.text
                        font: parent.font
                        color: Theme.textSub
                        leftPadding: parent.indicator.width + 6
                        verticalAlignment: Text.AlignVCenter
                    }
                    indicator: Rectangle {
                        implicitWidth: 15; implicitHeight: 15; radius: 4
                        anchors.verticalCenter: parent.verticalCenter
                        color: parent.checked ? Theme.gold : "transparent"
                        border.width: parent.checked ? 0 : 1.5
                        border.color: Theme.muted
                        AuroraIcon { visible: parent.parent.checked; anchors.centerIn: parent; name: "check"; iconSize: 10; color: Theme.ctaInk; strokeWidth: 2.5 }
                    }
                }
            }
        }
    }
}
