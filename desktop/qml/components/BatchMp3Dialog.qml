import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

Item {
    id: dialog
    signal browseFolderRequested()

    readonly property var exporter: (App && App.music) ? App.music.mp3Exporter : null

    property var candidateTracks: []
    property string collectionName: ""
    property var selectedMap: ({})
    property int selectedCount: 0

    // Working overrides initialized from persisted exporter settings on open
    property string destDir: ""
    property int bitrate: 320
    property bool carStereoMode: false
    property string folderLayout: "collection"
    property bool prefixTrackNumber: false
    property bool embedArt: true
    property bool writeM3uPlaylist: false
    property bool skipExisting: true
    property bool skipDuplicates: true
    property bool continueNumbering: true

    visible: false
    anchors.fill: parent
    z: Theme.layerModal + 2

    readonly property var analysis: exporter ? exporter.analyzeBatchForFolder(getSelectedTracks(), collectionName, destDir, folderLayout, continueNumbering) : ({ unique_count: selectedCount, batch_duplicates: 0, already_in_folder: 0, next_start_number: 1 })
    readonly property int batchDupCount: analysis.batch_duplicates || 0
    readonly property int existingInFolderCount: analysis.already_in_folder || 0
    readonly property int nextStartNum: analysis.next_start_number || 1
    readonly property double estBytes: exporter ? exporter.estimateBatchBytes(getSelectedTracks(), bitrate) : 0
    readonly property double freeBytes: exporter ? exporter.destinationFreeBytes : -1
    readonly property bool spaceTooLow: freeBytes >= 0 && estBytes > 0 && (estBytes * 1.08 > freeBytes)
    readonly property bool canStart: selectedCount > 0 && destDir.trim() !== "" && !spaceTooLow

    function openForTracks(tracks, collection) {
        var list = tracks ? tracks : [];
        candidateTracks = list;
        collectionName = collection ? String(collection) : "";
        var map = {};
        for (var i = 0; i < list.length; ++i) {
            map[i] = true;
        }
        selectedMap = map;
        selectedCount = list.length;

        if (exporter) {
            exporter.refreshDrives();
            destDir = exporter.exportDir || exporter.defaultExportDir;
            bitrate = exporter.bitrate || 320;
            carStereoMode = !!exporter.carStereoMode;
            folderLayout = exporter.folderLayout || "collection";
            prefixTrackNumber = !!exporter.prefixTrackNumber;
            embedArt = !!exporter.embedArt;
            writeM3uPlaylist = !!exporter.writeM3uPlaylist;
            skipExisting = !!exporter.skipExisting;
            skipDuplicates = !!exporter.skipDuplicates;
            continueNumbering = !!exporter.continueNumbering;
        }
        visible = true;
        card.scale = 0.96;
        card.opacity = 0.0;
        openAnim.restart();
        dialog.forceActiveFocus();
    }

    function applyPickedFolder(folderPath) {
        var clean = String(folderPath || "").trim();
        if (clean === "") return;
        destDir = clean;
        if (exporter) {
            exporter.setExportDir(clean);
            exporter.refreshDrives();
        }
    }

    function closeDialog() {
        visible = false;
    }

    function toggleTrack(idx) {
        var next = Object.assign({}, selectedMap);
        next[idx] = !next[idx];
        selectedMap = next;
        recount();
    }

    function setAllTracks(checked) {
        var next = {};
        for (var i = 0; i < candidateTracks.length; ++i) {
            next[i] = checked;
        }
        selectedMap = next;
        selectedCount = checked ? candidateTracks.length : 0;
    }

    function recount() {
        var c = 0;
        for (var i = 0; i < candidateTracks.length; ++i) {
            if (selectedMap[i]) ++c;
        }
        selectedCount = c;
    }

    function getSelectedTracks() {
        var out = [];
        for (var i = 0; i < candidateTracks.length; ++i) {
            if (selectedMap[i]) out.push(candidateTracks[i]);
        }
        return out;
    }

    function applyPresetLocal(name) {
        if (name === "car_stereo") {
            carStereoMode = true;
            folderLayout = "flat";
            prefixTrackNumber = true;
            writeM3uPlaylist = true;
            bitrate = 192;
        } else {
            carStereoMode = false;
            folderLayout = "collection";
            prefixTrackNumber = false;
            writeM3uPlaylist = false;
            bitrate = 320;
        }
    }

    function startExport() {
        if (!exporter || !canStart) return;
        var chosen = getSelectedTracks();
        if (chosen.length === 0) return;
        exporter.enqueueBatch(chosen, collectionName, {
            destDir: destDir,
            bitrate: bitrate,
            embedArt: embedArt,
            carStereoMode: carStereoMode,
            folderLayout: folderLayout,
            prefixTrackNumber: prefixTrackNumber,
            writeM3uPlaylist: writeM3uPlaylist,
            skipExisting: skipExisting,
            skipDuplicates: skipDuplicates,
            continueNumbering: continueNumbering
        });
        closeDialog();
    }

    function isPinned(path) {
        if (!exporter || !exporter.savedFolders) return false;
        var low = String(path || "").toLowerCase();
        for (var i = 0; i < exporter.savedFolders.length; ++i) {
            if (String(exporter.savedFolders[i]).toLowerCase() === low) return true;
        }
        return false;
    }

    function shortFolderLabel(path) {
        var p = String(path || "").replace(/\\/g, "/");
        if (p.length <= 28) return p;
        var parts = p.split("/");
        if (parts.length >= 2) {
            return parts[0] + "/.../" + parts[parts.length - 1];
        }
        return p.slice(0, 12) + "..." + p.slice(-13);
    }

    Keys.onEscapePressed: closeDialog()

    Rectangle {
        anchors.fill: parent
        color: Theme.dark ? Qt.rgba(0.01, 0.01, 0.02, 0.66) : Qt.rgba(0.08, 0.10, 0.16, 0.34)
        MouseArea {
            anchors.fill: parent
            onClicked: dialog.closeDialog()
        }
    }

    ParallelAnimation {
        id: openAnim
        NumberAnimation { target: card; property: "scale"; from: 0.96; to: 1.0; duration: 170; easing.type: Easing.OutCubic }
        NumberAnimation { target: card; property: "opacity"; from: 0.0; to: 1.0; duration: 160; easing.type: Easing.OutCubic }
    }

    GlassPanel {
        id: card
        anchors.centerIn: parent
        width: Math.min(640, parent.width - 40)
        height: Math.min(680, parent.height - 48, mainCol.implicitHeight + 36)
        panelRadius: 22
        strong: true
        accentRim: true
        elevation: "floating"

        MouseArea { anchors.fill: parent }

        ColumnLayout {
            id: mainCol
            anchors.fill: parent
            anchors.margins: 20
            spacing: 13

            // Header
            RowLayout {
                Layout.fillWidth: true
                spacing: 10

                Rectangle {
                    Layout.preferredWidth: 36
                    Layout.preferredHeight: 36
                    radius: 11
                    color: Theme.surfaceTonalActive
                    AuroraIcon {
                        anchors.centerIn: parent
                        name: "download"
                        iconSize: 18
                        color: Theme.goldBright
                    }
                }

                ColumnLayout {
                    Layout.fillWidth: true
                    spacing: 1
                    Text {
                        text: dialog.collectionName !== "" ? ("Export \"" + dialog.collectionName + "\" as MP3") : "Batch MP3 Export"
                        font.family: Theme.fontSans
                        font.pixelSize: 17
                        font.weight: Font.Black
                        color: Theme.text
                        elide: Text.ElideRight
                        Layout.fillWidth: true
                    }
                    Text {
                        text: dialog.selectedCount + " of " + dialog.candidateTracks.length + " selected \u2022 ~" + App.formatBytes(dialog.estBytes) +
                              (dialog.skipDuplicates && (dialog.batchDupCount > 0 || dialog.existingInFolderCount > 0)
                               ? (" \u2022 " + (dialog.batchDupCount + dialog.existingInFolderCount) + " dup/saved skipped")
                               : "")
                        font.family: Theme.fontMono
                        font.pixelSize: 11
                        color: (dialog.skipDuplicates && (dialog.batchDupCount > 0 || dialog.existingInFolderCount > 0)) ? Theme.goldBright : Theme.muted
                    }
                }

                GoldButton {
                    iconName: "close"
                    iconOnly: true
                    variant: "ghost"
                    compact: true
                    onClicked: dialog.closeDialog()
                }
            }

            // Preset Mode Selector
            RowLayout {
                Layout.fillWidth: true
                spacing: 8

                Text {
                    text: "Mode"
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    font.weight: Font.Bold
                    color: Theme.textSub
                }
                GoldButton {
                    text: "Standard"
                    variant: !dialog.carStereoMode ? "gold" : "glass"
                    compact: true
                    onClicked: dialog.applyPresetLocal("standard")
                }
                GoldButton {
                    text: "Car Stereo / USB"
                    iconName: "device"
                    variant: dialog.carStereoMode ? "gold" : "glass"
                    compact: true
                    onClicked: dialog.applyPresetLocal("car_stereo")
                }
                Item { Layout.fillWidth: true }
                Text {
                    visible: dialog.carStereoMode
                    text: "FAT32 \u2022 44.1 kHz CBR \u2022 ASCII ID3v2.3"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    color: Theme.goldBright
                }
            }

            // Destination Card (USB Auto-Detect + Pinned Folders + Free Space)
            GlassPanel {
                Layout.fillWidth: true
                implicitHeight: destCol.implicitHeight + 20
                Layout.preferredHeight: implicitHeight
                panelRadius: 14
                elevation: "tonal"

                ColumnLayout {
                    id: destCol
                    anchors.fill: parent
                    anchors.margins: 11
                    spacing: 8

                    RowLayout {
                        Layout.fillWidth: true
                        spacing: 8
                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 2
                            RowLayout {
                                spacing: 6
                                Text {
                                    text: "Save To"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    font.weight: Font.Bold
                                    color: Theme.muted
                                }
                                Rectangle {
                                    visible: !!(dialog.exporter && dialog.exporter.destinationIsRemovable)
                                    implicitWidth: usbTagTxt.implicitWidth + 10
                                    implicitHeight: 16
                                    radius: 5
                                    color: Theme.okBg
                                    Text {
                                        id: usbTagTxt
                                        anchors.centerIn: parent
                                        text: "USB" + (dialog.exporter && dialog.exporter.destinationFsType ? (" \u2022 " + dialog.exporter.destinationFsType) : "")
                                        font.family: Theme.fontMono
                                        font.pixelSize: 9
                                        font.weight: Font.Bold
                                        color: Theme.okGreen
                                    }
                                }
                                Text {
                                    visible: dialog.freeBytes >= 0
                                    text: App.formatBytes(dialog.freeBytes) + " free"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    color: dialog.spaceTooLow ? Theme.dangerRed : Theme.muted
                                }
                            }
                            Text {
                                Layout.fillWidth: true
                                text: dialog.destDir || "Not selected"
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                color: Theme.text
                                elide: Text.ElideMiddle
                            }
                        }

                        GoldButton {
                            iconName: "refresh"
                            iconOnly: true
                            variant: "ghost"
                            compact: true
                            onClicked: if (dialog.exporter) dialog.exporter.refreshDrives()
                        }
                        GoldButton {
                            visible: dialog.destDir !== ""
                            text: dialog.isPinned(dialog.destDir) ? "Pinned" : "Pin"
                            variant: dialog.isPinned(dialog.destDir) ? "gold" : "ghost"
                            compact: true
                            onClicked: {
                                if (!dialog.exporter) return;
                                if (dialog.isPinned(dialog.destDir)) dialog.exporter.removeSavedFolder(dialog.destDir);
                                else dialog.exporter.addSavedFolder(dialog.destDir);
                            }
                        }
                        GoldButton {
                            text: "Browse..."
                            variant: "glass"
                            compact: true
                            onClicked: dialog.browseFolderRequested()
                        }
                    }

                    // Quick Drive & Pinned Folder Chips
                    Flow {
                        Layout.fillWidth: true
                        spacing: 6

                        GoldButton {
                            visible: !!(dialog.exporter && dialog.exporter.defaultExportDir)
                            text: "Default Music"
                            variant: (dialog.exporter && dialog.destDir.toLowerCase() === dialog.exporter.defaultExportDir.toLowerCase()) ? "gold" : "ghost"
                            compact: true
                            onClicked: dialog.applyPickedFolder(dialog.exporter.defaultExportDir)
                        }

                        Repeater {
                            model: dialog.exporter ? dialog.exporter.removableDrives : []
                            delegate: GoldButton {
                                readonly property string rootP: modelData.root_path || ""
                                text: rootP + " " + (modelData.label || "USB") + " (" + App.formatBytes(modelData.free_bytes || 0) + ")"
                                iconName: "device"
                                variant: dialog.destDir.toLowerCase().indexOf(rootP.toLowerCase()) === 0 ? "gold" : "glass"
                                compact: true
                                onClicked: {
                                    var target = rootP + (rootP.endsWith("/") || rootP.endsWith("\\") ? "" : "/") + "AuroraPlay_MP3";
                                    dialog.applyPickedFolder(target);
                                }
                            }
                        }

                        Repeater {
                            model: dialog.exporter ? dialog.exporter.savedFolders : []
                            delegate: GoldButton {
                                visible: !(dialog.exporter && modelData.toLowerCase() === dialog.exporter.defaultExportDir.toLowerCase())
                                text: dialog.shortFolderLabel(modelData)
                                variant: dialog.destDir.toLowerCase() === String(modelData).toLowerCase() ? "gold" : "ghost"
                                compact: true
                                onClicked: dialog.applyPickedFolder(modelData)
                            }
                        }
                    }

                    Text {
                        visible: dialog.spaceTooLow
                        text: "Not enough free space on this drive for ~" + App.formatBytes(dialog.estBytes) + "."
                        font.family: Theme.fontSans
                        font.pixelSize: 11
                        font.weight: Font.DemiBold
                        color: Theme.dangerRed
                    }
                }
            }

            // Bitrate & Options
            Flow {
                Layout.fillWidth: true
                spacing: 6

                Repeater {
                    model: [
                        { kbps: 320, label: "320 kbps" },
                        { kbps: 192, label: "192 kbps" },
                        { kbps: 128, label: "128 kbps" }
                    ]
                    delegate: GoldButton {
                        text: modelData.label
                        variant: dialog.bitrate === modelData.kbps ? "gold" : "glass"
                        compact: true
                        onClicked: dialog.bitrate = modelData.kbps
                    }
                }

                Item { width: 6; height: 1 }

                GoldButton {
                    text: dialog.folderLayout === "flat" ? "Flat Folder" : "Album Subfolder"
                    variant: "glass"
                    compact: true
                    onClicked: dialog.folderLayout = (dialog.folderLayout === "flat" ? "collection" : "flat")
                }
                GoldButton {
                    text: "01 - Numbered"
                    variant: dialog.prefixTrackNumber ? "gold" : "ghost"
                    compact: true
                    onClicked: dialog.prefixTrackNumber = !dialog.prefixTrackNumber
                }
                GoldButton {
                    visible: dialog.prefixTrackNumber
                    text: dialog.continueNumbering ? ("Continue (#" + dialog.nextStartNum + ")") : "Restart (#01)"
                    variant: dialog.continueNumbering ? "gold" : "glass"
                    compact: true
                    onClicked: dialog.continueNumbering = !dialog.continueNumbering
                }
                GoldButton {
                    text: "Skip Duplicates"
                    variant: dialog.skipDuplicates ? "gold" : "ghost"
                    compact: true
                    onClicked: dialog.skipDuplicates = !dialog.skipDuplicates
                }
                GoldButton {
                    text: dialog.carStereoMode ? "300px Art" : "Cover Art"
                    variant: dialog.embedArt ? "gold" : "ghost"
                    compact: true
                    onClicked: dialog.embedArt = !dialog.embedArt
                }
                GoldButton {
                    visible: dialog.candidateTracks.length > 1
                    text: ".m3u Playlist"
                    variant: dialog.writeM3uPlaylist ? "gold" : "ghost"
                    compact: true
                    onClicked: dialog.writeM3uPlaylist = !dialog.writeM3uPlaylist
                }
                GoldButton {
                    text: "Skip Existing"
                    variant: dialog.skipExisting ? "gold" : "ghost"
                    compact: true
                    onClicked: dialog.skipExisting = !dialog.skipExisting
                }
            }

            // Track Checklist Header
            RowLayout {
                Layout.fillWidth: true
                Text {
                    text: "Tracks"
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    font.weight: Font.Bold
                    color: Theme.textSub
                }
                Item { Layout.fillWidth: true }
                GoldButton {
                    text: "All"
                    variant: "ghost"
                    compact: true
                    onClicked: dialog.setAllTracks(true)
                }
                GoldButton {
                    text: "None"
                    variant: "ghost"
                    compact: true
                    onClicked: dialog.setAllTracks(false)
                }
            }

            // Scrollable Track Checklist
            GlassPanel {
                Layout.fillWidth: true
                Layout.fillHeight: true
                Layout.minimumHeight: 120
                Layout.maximumHeight: 240
                panelRadius: 12
                elevation: "tonal"

                ListView {
                    id: trackChecklist
                    anchors.fill: parent
                    anchors.margins: 6
                    clip: true
                    spacing: 2
                    model: dialog.candidateTracks
                    boundsBehavior: Flickable.StopAtBounds

                    ScrollBar.vertical: ScrollBar {
                        policy: ScrollBar.AsNeeded
                        width: 6
                    }

                    delegate: Rectangle {
                        readonly property bool checked: !!dialog.selectedMap[index]
                        width: ListView.view ? (ListView.view.width - 8) : 300
                        height: 40
                        radius: 8
                        color: rowMa.containsMouse ? Theme.surfaceTonalHover : "transparent"

                        MouseArea {
                            id: rowMa
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: dialog.toggleTrack(index)
                        }

                        RowLayout {
                            anchors.fill: parent
                            anchors.leftMargin: 8
                            anchors.rightMargin: 8
                            spacing: 10

                            Rectangle {
                                Layout.preferredWidth: 18
                                Layout.preferredHeight: 18
                                radius: 5
                                color: checked ? Theme.gold : "transparent"
                                border.width: checked ? 0 : 1.5
                                border.color: Theme.muted
                                AuroraIcon {
                                    visible: checked
                                    anchors.centerIn: parent
                                    name: "check"
                                    iconSize: 11
                                    color: Theme.ctaInk
                                }
                            }

                            Text {
                                text: (index + 1 < 10 ? "0" : "") + (index + 1)
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                color: Theme.muted
                                Layout.preferredWidth: 20
                            }

                            ColumnLayout {
                                Layout.fillWidth: true
                                spacing: 0
                                Text {
                                    Layout.fillWidth: true
                                    text: modelData.name || modelData.title || "Untitled"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.DemiBold
                                    color: checked ? Theme.text : Theme.muted
                                    elide: Text.ElideRight
                                }
                                Text {
                                    Layout.fillWidth: true
                                    text: modelData.artist || ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 10
                                    color: Theme.muted
                                    elide: Text.ElideRight
                                }
                            }

                            Text {
                                text: (App && App.music) ? App.music.formatDuration(modelData.duration_sec || modelData.duration || 0) : ""
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                color: Theme.muted
                            }
                        }
                    }
                }
            }

            // Action Footer
            RowLayout {
                Layout.fillWidth: true
                spacing: 10

                Text {
                    Layout.fillWidth: true
                    text: dialog.bitrate + " kbps CBR \u2022 ID3v2.3" + (dialog.embedArt ? (dialog.carStereoMode ? " + 300px Art" : " + Art") : "")
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    color: Theme.muted
                    elide: Text.ElideRight
                }

                GoldButton {
                    text: "Cancel"
                    variant: "ghost"
                    compact: true
                    onClicked: dialog.closeDialog()
                }
                GoldButton {
                    text: dialog.selectedCount > 0 ? ("Download " + dialog.selectedCount + " MP3" + (dialog.selectedCount === 1 ? "" : "s")) : "Select Tracks"
                    iconName: "download"
                    variant: "gold"
                    enabledBtn: dialog.canStart
                    compact: true
                    onClicked: dialog.startExport()
                }
            }
        }
    }
}
