import QtQuick
import QtQuick.Controls
import QtQuick.Dialogs
import QtQuick.Layouts
import "../theme"
import "../components"

// Editorial AuroraDrive Browser — matches Movies & TV Series (CatalogPage.qml) design standard.
// All connection, mount letter, WebClient, cache, sync, GC, and daemon controls live in Settings > AuroraDrive.
Item {
    id: drivePage
    signal openSetupRequested()
    signal openBranchSheetRequested(var fileObj)
    signal openDriveSettingsRequested()

    property string activeCategory: "all" // "all" | "media" | "docs" | "archives" | "trash"
    property string searchQuery: ""
    property string viewMode: "grid" // "grid" | "list"
    property bool showNewFolderRow: false
    property bool queueExpanded: false

    readonly property bool hasActiveXfer: !!(App.drive && App.drive.hasActiveTransfers)
    readonly property int totalXferCount: App.drive ? App.drive.transfers.length : 0

    onHasActiveXferChanged: {
        if (hasActiveXfer) queueExpanded = true;
    }

    function fmtSize(b) {
        var n = Number(b || 0);
        if (n < 1024) return Math.round(n) + " B";
        if (n < 1048576) return (n / 1024).toFixed(1) + " KB";
        if (n < 1073741824) return (n / 1048576).toFixed(1) + " MB";
        return (n / 1073741824).toFixed(2) + " GB";
    }

    function fmtEta(sec) {
        var s = Math.max(0, Math.round(Number(sec || 0)));
        if (s <= 0) return "";
        if (s < 60) return s + "s left";
        var m = Math.floor(s / 60);
        var r = s % 60;
        if (m < 60) return m + "m " + (r < 10 ? "0" : "") + r + "s left";
        return Math.floor(m / 60) + "h " + (m % 60) + "m left";
    }

    function fileExt(name) {
        var s = String(name || "");
        var idx = s.lastIndexOf(".");
        if (idx <= 0 || idx === s.length - 1) return "FILE";
        return s.substring(idx + 1).toUpperCase().substring(0, 6);
    }

    function fileKind(name) {
        var ext = fileExt(name).toLowerCase();
        if (["mp3", "flac", "wav", "m4a", "aac", "ogg", "opus"].indexOf(ext) >= 0) return "audio";
        if (["mp4", "mkv", "avi", "mov", "webm", "wmv", "m4v"].indexOf(ext) >= 0) return "video";
        if (["jpg", "jpeg", "png", "webp", "gif", "bmp", "svg", "heic"].indexOf(ext) >= 0) return "image";
        if (["pdf", "doc", "docx", "txt", "md", "rtf", "xls", "xlsx", "csv", "ppt", "pptx"].indexOf(ext) >= 0) return "doc";
        if (["zip", "rar", "7z", "tar", "gz", "xz", "iso"].indexOf(ext) >= 0) return "archive";
        if (["js", "ts", "py", "go", "cpp", "hpp", "c", "h", "qml", "json", "xml", "yml", "yaml", "sql", "sh", "ps1"].indexOf(ext) >= 0) return "code";
        return "other";
    }

    function matchesCategory(name) {
        if (activeCategory === "all" || activeCategory === "trash") return true;
        var k = fileKind(name);
        if (activeCategory === "media") return k === "audio" || k === "video" || k === "image";
        if (activeCategory === "docs") return k === "doc" || k === "code";
        if (activeCategory === "archives") return k === "archive";
        return true;
    }

    function kindAccent(kind) {
        if (kind === "audio") return "#D4AF37";
        if (kind === "video") return "#E11D48";
        if (kind === "image") return "#06B6D4";
        if (kind === "doc") return "#3B82F6";
        if (kind === "archive") return "#8B5CF6";
        if (kind === "code") return "#10B981";
        return "#64748B";
    }

    function kindBgStart(kind) {
        if (Theme.dark) {
            if (kind === "audio") return "#2B220B";
            if (kind === "video") return "#2B1018";
            if (kind === "image") return "#0B242B";
            if (kind === "doc") return "#101E33";
            if (kind === "archive") return "#1E1433";
            if (kind === "code") return "#0E261E";
            return "#171922";
        }
        if (kind === "audio") return "#F6EBD0";
        if (kind === "video") return "#F9DCE3";
        if (kind === "image") return "#D5EFF4";
        if (kind === "doc") return "#DBEAFE";
        if (kind === "archive") return "#EAE2FA";
        if (kind === "code") return "#D6F2E7";
        return "#E7E4DC";
    }

    function kindBgEnd(kind) {
        if (Theme.dark) return "#121319";
        return "#F6F3EC";
    }

    function kindIcon(kind) {
        if (kind === "audio") return "music_note";
        if (kind === "video") return "play";
        return "file";
    }

    function baseName(p) {
        var s = String(p || "");
        var i = s.lastIndexOf("/");
        return i >= 0 ? s.substring(i + 1) : s;
    }

    function pathSegments() {
        var cur = App.drive ? String(App.drive.currentPath || "/") : "/";
        if (cur === "/" || cur === "") return [];
        var parts = cur.split("/").filter(function(x) { return x.length > 0; });
        var out = [];
        var acc = "";
        for (var i = 0; i < parts.length; ++i) {
            acc += "/" + parts[i];
            out.push({ label: parts[i], path: acc });
        }
        return out;
    }

    readonly property var displayItems: {
        var rows = [];
        if (!App.drive) return rows;
        var q = searchQuery.trim().toLowerCase();
        var showTrash = (activeCategory === "trash");

        if (!showTrash && activeCategory === "all") {
            var dirs = App.drive.folders || [];
            for (var i = 0; i < dirs.length; ++i) {
                var fp = String(dirs[i]);
                var nm = baseName(fp);
                if (q === "" || nm.toLowerCase().indexOf(q) >= 0) {
                    rows.push({ kind: "dir", path: fp, name: nm });
                }
            }
        }

        var list = App.drive.files || [];
        for (var j = 0; j < list.length; ++j) {
            var fo = list[j];
            var fn = String(fo.name || "");
            if (q !== "" && fn.toLowerCase().indexOf(q) < 0) continue;
            if (!matchesCategory(fn)) continue;
            rows.push({
                kind: "file",
                raw: fo,
                path: fo.path,
                name: fn,
                file_kind: fileKind(fn),
                ext: fileExt(fn),
                plain_size: Number(fo.plain_size || 0),
                draft_count: Number(fo.draft_count || 0),
                encrypted: !!fo.encrypted,
                trashed: !!fo.trashed
            });
        }
        return rows;
    }

    readonly property var visibleTransfers: {
        if (!App.drive) return [];
        var list = App.drive.transfers || [];
        return list.slice(0, 8);
    }

    readonly property bool hasFinishedTransfers: {
        var list = visibleTransfers;
        for (var i = 0; i < list.length; ++i) {
            var st = String(list[i].state || "");
            if (st === "completed" || st === "deduped" || st === "failed") return true;
        }
        return false;
    }

    function selectCategory(catId) {
        activeCategory = catId;
        if (!App.drive) return;
        if (catId === "drafts") {
            App.drive.refreshDrafts();
            if (App.drive.showingTrash) App.drive.refreshTree("/", false);
        } else if (catId === "trash") {
            if (!App.drive.showingTrash) App.drive.refreshTree("__trash__", true);
        } else if (App.drive.showingTrash) {
            App.drive.refreshTree("/", false);
        }
    }

    readonly property var filteredDrafts: {
        var list = (App.drive && App.drive.drafts) ? App.drive.drafts : [];
        var q = searchQuery.trim().toLowerCase();
        if (q === "") return list;
        var out = [];
        for (var i = 0; i < list.length; ++i) {
            var d = list[i];
            if (String(d.name || "").toLowerCase().indexOf(q) >= 0 ||
                String(d.path || "").toLowerCase().indexOf(q) >= 0 ||
                String(d.branch || "").toLowerCase().indexOf(q) >= 0) {
                out.push(d);
            }
        }
        return out;
    }

    Component.onCompleted: {
        if (App.drive && App.drive.configured) {
            if (App.drive.showingTrash) activeCategory = "trash";
            App.drive.refreshAll();
        }
    }

    FileDialog {
        id: uploadPicker
        title: "Upload Files to AuroraDrive"
        fileMode: FileDialog.OpenFiles
        onAccepted: {
            var paths = [];
            for (var i = 0; i < selectedFiles.length; ++i) {
                paths.push(App.urlToLocalPath(selectedFiles[i]));
            }
            if (App.drive && paths.length > 0) {
                drivePage.queueExpanded = true;
                App.drive.uploadLocalPaths(paths);
            }
        }
    }

    ColumnLayout {
        anchors.fill: parent
        anchors.leftMargin: 26
        anchors.rightMargin: 26
        anchors.topMargin: 12
        anchors.bottomMargin: 10
        spacing: 14

        // Slim 46px Borderless Header Bar (matches CatalogPage.qml)
        Item {
            Layout.fillWidth: true
            Layout.preferredHeight: 46

            RowLayout {
                anchors.fill: parent
                spacing: 14

                Row {
                    spacing: 8
                    Layout.alignment: Qt.AlignVCenter
                    Text {
                        id: hdrTitle
                        text: "AuroraDrive"
                        font.family: Theme.fontSans
                        font.pixelSize: 20
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        visible: !!(App.drive && App.drive.configured)
                        anchors.baseline: hdrTitle.baseline
                        text: App.drive
                              ? (drivePage.hasActiveXfer
                                 ? (App.drive.activeTransferCount + " syncing")
                                 : (App.drive.fileCount + " \u2022 " + drivePage.fmtSize(App.drive.totalStoredBytes)))
                              : ""
                        font.family: Theme.fontMono
                        font.pixelSize: 11
                        color: drivePage.hasActiveXfer ? Theme.goldBright : Theme.muted
                    }
                }

                // Underline Tab Strip (matches Movies / TV Series / My List)
                Row {
                    visible: !!(App.drive && App.drive.configured)
                    spacing: 14
                    Layout.alignment: Qt.AlignVCenter
                    Repeater {
                        model: [
                            { id: "all", lbl: "All" },
                            { id: "media", lbl: "Media" },
                            { id: "docs", lbl: "Docs" },
                            { id: "archives", lbl: "Archives" },
                            { id: "drafts", lbl: (App.drive && App.drive.pendingDrafts > 0) ? ("Drafts (" + App.drive.pendingDrafts + ")") : "Drafts" },
                            { id: "trash", lbl: "Trash" }
                        ]
                        delegate: GoldButton {
                            text: modelData.lbl
                            variant: "tab"
                            selected: drivePage.activeCategory === modelData.id
                            onClicked: drivePage.selectCategory(modelData.id)
                        }
                    }
                }

                Item { Layout.fillWidth: true }

                // Subtle 1-click mounted drive pill (opens Explorer)
                Rectangle {
                    visible: !!(App.drive && App.drive.mounted)
                    Layout.preferredHeight: 28
                    Layout.preferredWidth: mpRow.implicitWidth + 18
                    radius: 14
                    color: mpMa.containsMouse ? Theme.surfaceTonalActive : Theme.okBg
                    Row {
                        id: mpRow
                        anchors.centerIn: parent
                        spacing: 6
                        Rectangle {
                            anchors.verticalCenter: parent.verticalCenter
                            width: 6; height: 6; radius: 3
                            color: Theme.okGreen
                        }
                        Text {
                            text: App.drive ? App.drive.mountPath : ""
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.okGreen
                        }
                    }
                    MouseArea {
                        id: mpMa
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: if (App.drive) App.drive.openMountInExplorer()
                    }
                }

                // Compact Borderless Search Field (matches CatalogPage.qml)
                Item {
                    visible: !!(App.drive && App.drive.configured)
                    Layout.preferredWidth: Math.min(220, Math.max(140, drivePage.width * 0.2))
                    Layout.preferredHeight: 34

                    TextField {
                        id: drvSearchField
                        anchors.fill: parent
                        placeholderText: "Filter files..."
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.text
                        placeholderTextColor: Theme.muted
                        selectByMouse: true
                        leftPadding: 12
                        rightPadding: drvClearBtn.visible ? 30 : 12
                        background: Rectangle {
                            radius: 17
                            color: Theme.surfaceTonal
                            border.width: drvSearchField.activeFocus ? 1 : 0
                            border.color: Theme.borderGold
                        }
                        onTextChanged: drivePage.searchQuery = text
                    }

                    GoldButton {
                        id: drvClearBtn
                        visible: drvSearchField.text.length > 0
                        anchors.right: parent.right
                        anchors.rightMargin: 2
                        anchors.verticalCenter: parent.verticalCenter
                        iconName: "close"
                        iconOnly: true
                        variant: "ghost"
                        compact: true
                        onClicked: drvSearchField.text = ""
                    }
                }

                GoldButton {
                    visible: !!(App.drive && App.drive.configured && drivePage.activeCategory !== "trash")
                    iconName: "plus"
                    iconOnly: true
                    variant: drivePage.showNewFolderRow ? "gold" : "ghost"
                    compact: true
                    onClicked: drivePage.showNewFolderRow = !drivePage.showNewFolderRow
                }

                GoldButton {
                    visible: !!(App.drive && App.drive.configured)
                    iconName: drivePage.viewMode === "grid" ? "list" : "grid"
                    iconOnly: true
                    variant: "ghost"
                    compact: true
                    onClicked: drivePage.viewMode = (drivePage.viewMode === "grid" ? "list" : "grid")
                }

                GoldButton {
                    visible: !!(App.drive && App.drive.configured)
                    text: "Upload"
                    iconName: "upload"
                    variant: "gold"
                    compact: true
                    onClicked: uploadPicker.open()
                }

                GoldButton {
                    iconName: "settings"
                    iconOnly: true
                    variant: "ghost"
                    compact: true
                    onClicked: drivePage.openDriveSettingsRequested()
                }

                GoldButton {
                    visible: !(App.drive && App.drive.configured)
                    text: "Set Up Drive"
                    iconName: "bolt"
                    variant: "gold"
                    compact: true
                    onClicked: drivePage.openSetupRequested()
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

        // E2E Locked Banner (only visible when vault requires passphrase)
        GlassPanel {
            visible: !!(App.drive && App.drive.configured && App.drive.e2eEnabled && !App.drive.unlocked)
            Layout.fillWidth: true
            Layout.preferredHeight: 54
            panelRadius: 14
            accentRim: true
            RowLayout {
                anchors.fill: parent
                anchors.leftMargin: 14
                anchors.rightMargin: 14
                spacing: 10
                AuroraIcon { name: "lock"; iconSize: 14; color: Theme.goldBright }
                Text { text: "Drive encryption is locked"; font.family: Theme.fontSans; font.pixelSize: 13; font.weight: Font.Bold; color: Theme.goldBright }
                TextField {
                    id: unlockField
                    Layout.fillWidth: true
                    Layout.preferredHeight: 34
                    echoMode: TextInput.Password
                    placeholderText: "Enter E2E passphrase to unlock..."
                    placeholderTextColor: Theme.muted
                    color: Theme.text
                    leftPadding: 10
                    onAccepted: { if (App.drive && text !== "") { App.drive.unlockVault(text); text = ""; } }
                    background: Rectangle { radius: 8; color: Theme.surfaceTonal; border.width: 1; border.color: Theme.borderGold }
                }
                GoldButton {
                    text: "Unlock"
                    compact: true
                    onClicked: { if (App.drive && unlockField.text !== "") { App.drive.unlockVault(unlockField.text); unlockField.text = ""; } }
                }
            }
        }

        // Subtle Breadcrumb & Draft Notice Strip (hidden at root with 0 drafts)
        RowLayout {
            visible: !!(App.drive && App.drive.configured && (App.drive.currentPath !== "/" || App.drive.pendingDrafts > 0 || drivePage.searchQuery.trim() !== "") && drivePage.activeCategory !== "trash")
            Layout.fillWidth: true
            spacing: 8

            GoldButton {
                visible: !!(App.drive && App.drive.currentPath !== "/")
                text: "Root"
                iconName: "arrow_left"
                variant: "ghost"
                compact: true
                onClicked: if (App.drive) App.drive.refreshTree("/", false)
            }

            Repeater {
                model: drivePage.pathSegments()
                delegate: Row {
                    spacing: 6
                    Text {
                        text: "/"
                        font.family: Theme.fontMono
                        font.pixelSize: 11
                        color: Theme.muted
                        anchors.verticalCenter: parent.verticalCenter
                    }
                    Rectangle {
                        height: 24
                        width: segTxt.implicitWidth + 16
                        radius: 12
                        color: index === drivePage.pathSegments().length - 1 ? Theme.surfaceTonalActive : Theme.surfaceTonal
                        Text {
                            id: segTxt
                            anchors.centerIn: parent
                            text: modelData.label
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            font.weight: Font.DemiBold
                            color: index === drivePage.pathSegments().length - 1 ? Theme.goldBright : Theme.textSub
                        }
                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: if (App.drive) App.drive.refreshTree(modelData.path, false)
                        }
                    }
                }
            }

            Rectangle {
                visible: drivePage.searchQuery.trim() !== ""
                height: 24
                width: sqTxt.implicitWidth + 24
                radius: 12
                color: Theme.surfaceTonalActive
                Text {
                    id: sqTxt
                    anchors.left: parent.left
                    anchors.leftMargin: 10
                    anchors.verticalCenter: parent.verticalCenter
                    text: "\"" + drivePage.searchQuery.trim() + "\"  \u00D7"
                    font.family: Theme.fontSans
                    font.pixelSize: 11
                    font.weight: Font.DemiBold
                    color: Theme.goldBright
                }
                MouseArea {
                    anchors.fill: parent
                    cursorShape: Qt.PointingHandCursor
                    onClicked: drvSearchField.text = ""
                }
            }

            Item { Layout.fillWidth: true }

            Rectangle {
                visible: !!(App.drive && App.drive.pendingDrafts > 0 && drivePage.activeCategory !== "drafts")
                height: 24
                width: pdTxt.implicitWidth + 18
                radius: 12
                color: pdMa.containsMouse ? Qt.rgba(0.96, 0.62, 0.04, 0.28) : Qt.rgba(0.96, 0.62, 0.04, 0.16)
                Text {
                    id: pdTxt
                    anchors.centerIn: parent
                    text: App.drive ? (App.drive.pendingDrafts + " draft(s) \u2022 Review") : ""
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    color: Theme.warnAmber
                }
                MouseArea {
                    id: pdMa
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: drivePage.selectCategory("drafts")
                }
            }
        }

        // Inline New Folder Creator (only shown when + button clicked)
        RowLayout {
            visible: drivePage.showNewFolderRow && !!(App.drive && App.drive.configured)
            Layout.fillWidth: true
            spacing: 8
            TextField {
                id: newFolderField
                Layout.fillWidth: true
                Layout.preferredHeight: 36
                placeholderText: "New folder name (e.g. Projects)"
                placeholderTextColor: Theme.muted
                color: Theme.text
                leftPadding: 14
                onAccepted: {
                    if (text.trim() !== "" && App.drive) {
                        var base = App.drive.currentPath === "/" ? "/" : (App.drive.currentPath + "/");
                        App.drive.mkdir(base + text.trim());
                        text = "";
                        drivePage.showNewFolderRow = false;
                    }
                }
                background: Rectangle { radius: 18; color: Theme.surfaceTonal; border.width: 1; border.color: Theme.borderGold }
            }
            GoldButton {
                text: "Create"
                variant: "gold"
                compact: true
                onClicked: {
                    if (newFolderField.text.trim() !== "" && App.drive) {
                        var base = App.drive.currentPath === "/" ? "/" : (App.drive.currentPath + "/");
                        App.drive.mkdir(base + newFolderField.text.trim());
                        newFolderField.text = "";
                        drivePage.showNewFolderRow = false;
                    }
                }
            }
            GoldButton {
                iconName: "close"
                iconOnly: true
                variant: "ghost"
                compact: true
                onClicked: drivePage.showNewFolderRow = false
            }
        }

        // Live Real-Time Upload & Transfer Progress Bar Strip
        GlassPanel {
            visible: !!(App.drive && App.drive.configured && drivePage.totalXferCount > 0)
            Layout.fillWidth: true
            Layout.preferredHeight: xferCol.implicitHeight + 22
            panelRadius: 16
            elevation: "tonal"
            accentRim: drivePage.hasActiveXfer

            ColumnLayout {
                id: xferCol
                anchors.left: parent.left
                anchors.right: parent.right
                anchors.top: parent.top
                anchors.margins: 11
                spacing: 8

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 10

                    Rectangle {
                        width: 24; height: 24; radius: 12
                        color: drivePage.hasActiveXfer ? Qt.rgba(0.83, 0.69, 0.22, 0.2) : Theme.okBg
                        AuroraIcon {
                            anchors.centerIn: parent
                            name: drivePage.hasActiveXfer ? "upload" : "check"
                            iconSize: 12
                            color: drivePage.hasActiveXfer ? Theme.goldBright : Theme.okGreen
                        }
                    }

                    Column {
                        Layout.fillWidth: true
                        spacing: 4
                        RowLayout {
                            width: parent.width
                            spacing: 8
                            Text {
                                Layout.fillWidth: true
                                elide: Text.ElideRight
                                maximumLineCount: 1
                                text: drivePage.hasActiveXfer
                                      ? ("Uploading " + App.drive.activeTransferCount + (App.drive.activeTransferCount === 1 ? " file" : " files") +
                                         (App.drive.totalTransferSpeedBps > 0 ? (" \u2022 " + drivePage.fmtSize(App.drive.totalTransferSpeedBps) + "/s") : ""))
                                      : (drivePage.totalXferCount + " recent transfer(s)")
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                font.weight: Font.Bold
                                color: Theme.text
                            }
                            Text {
                                visible: drivePage.hasActiveXfer
                                text: Math.round((App.drive ? App.drive.overallUploadProgress : 0) * 100) + "%"
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                font.weight: Font.Bold
                                color: Theme.goldBright
                            }
                        }

                        // Overall Smooth Progress Track + Fill
                        Rectangle {
                            visible: drivePage.hasActiveXfer
                            width: parent.width
                            height: 6
                            radius: 3
                            color: Theme.dark ? Qt.rgba(1, 1, 1, 0.11) : Qt.rgba(0, 0, 0, 0.1)
                            clip: true
                            Rectangle {
                                height: parent.height
                                radius: 3
                                width: Math.min(parent.width, Math.max(parent.width * (App.drive ? App.drive.overallUploadProgress : 0), App.drive && App.drive.activeTransferCount > 0 ? 12 : 0))
                                Behavior on width { NumberAnimation { duration: 220; easing.type: Easing.OutCubic } }
                                gradient: Gradient {
                                    orientation: Gradient.Horizontal
                                    GradientStop { position: 0.0; color: Theme.gold }
                                    GradientStop { position: 1.0; color: Theme.goldBright }
                                }
                            }
                        }
                    }

                    GoldButton {
                        visible: drivePage.hasFinishedTransfers
                        text: "Clear"
                        variant: "ghost"
                        compact: true
                        onClicked: if (App.drive) App.drive.clearFinishedTransfers()
                    }
                    GoldButton {
                        iconName: drivePage.queueExpanded ? "chevron_up" : "chevron_down"
                        iconOnly: true
                        variant: "ghost"
                        compact: true
                        onClicked: drivePage.queueExpanded = !drivePage.queueExpanded
                    }
                }

                // Expanded Per-File Transfer Queue
                ColumnLayout {
                    visible: drivePage.queueExpanded
                    Layout.fillWidth: true
                    spacing: 6

                    Repeater {
                        model: drivePage.visibleTransfers
                        delegate: Rectangle {
                            readonly property string xState: String(modelData.state || "")
                            readonly property real xPct: xState === "completed" || xState === "deduped" ? 1.0 : Math.max(0, Math.min(1, Number(modelData.progress || 0)))
                            readonly property string xBase: drivePage.baseName(modelData.path)
                            readonly property color xAccent: xState === "failed" ? Theme.dangerRed
                                : ((xState === "completed" || xState === "deduped") ? Theme.okGreen
                                : ((xState === "cooldown" || xState === "queued") ? Theme.warnAmber : Theme.goldBright))

                            Layout.fillWidth: true
                            Layout.preferredHeight: 42
                            radius: 10
                            color: Theme.surfaceTonal

                            ColumnLayout {
                                anchors.fill: parent
                                anchors.leftMargin: 10
                                anchors.rightMargin: 10
                                anchors.topMargin: 6
                                anchors.bottomMargin: 6
                                spacing: 4

                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 8

                                    Text {
                                        Layout.fillWidth: true
                                        elide: Text.ElideMiddle
                                        maximumLineCount: 1
                                        text: xBase
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: Font.DemiBold
                                        color: Theme.text
                                    }
                                    Text {
                                        text: {
                                            if (xState === "queued") {
                                                var wait = Number(modelData.retry_after_sec || 0);
                                                return "Queued" + (wait > 0 ? (" \u2022 " + wait + "s") : "") + " \u2022 " + drivePage.fmtSize(modelData.total_bytes);
                                            }
                                            if (xState === "cooldown") {
                                                return "Wait " + Number(modelData.retry_after_sec || 0) + "s";
                                            }
                                            if (xState === "running") {
                                                var spd = Number(modelData.speed_bps || 0);
                                                var eta = drivePage.fmtEta(modelData.eta_sec);
                                                var parts = Number(modelData.parts_total || 0) > 1
                                                    ? (" \u2022 P" + (Number(modelData.parts_done || 0) + 1) + "/" + modelData.parts_total)
                                                    : "";
                                                return drivePage.fmtSize(modelData.done_bytes) + " / " + drivePage.fmtSize(modelData.total_bytes) +
                                                       parts +
                                                       (spd > 0 ? (" \u2022 " + drivePage.fmtSize(spd) + "/s") : "") +
                                                       (eta !== "" ? (" \u2022 " + eta) : "") +
                                                       " \u2022 " + Math.round(xPct * 100) + "%";
                                            }
                                            if (xState === "deduped") return "Deduped (0 B uploaded)";
                                            if (xState === "completed") return "Done \u2022 " + drivePage.fmtSize(modelData.total_bytes);
                                            if (xState === "failed") return String(modelData.error || "Failed");
                                            return xState;
                                        }
                                        font.family: Theme.fontMono
                                        font.pixelSize: 10
                                        color: xAccent
                                        elide: Text.ElideRight
                                        maximumLineCount: 1
                                        Layout.maximumWidth: Math.min(360, drivePage.width * 0.45)
                                    }
                                }

                                Rectangle {
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 4
                                    radius: 2
                                    color: Theme.dark ? Qt.rgba(1, 1, 1, 0.08) : Qt.rgba(0, 0, 0, 0.08)
                                    clip: true
                                    Rectangle {
                                        height: parent.height
                                        radius: 2
                                        width: parent.width * xPct
                                        color: xAccent
                                        Behavior on width { NumberAnimation { duration: 220; easing.type: Easing.OutCubic } }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }

        // Main Content Canvas (matches CatalogPage GridView + DropArea + Empty State)
        Item {
            Layout.fillWidth: true
            Layout.fillHeight: true

            // Unconfigured Empty State (editorial card matching CatalogPage.qml)
            GlassPanel {
                visible: !(App.drive && App.drive.configured)
                anchors.centerIn: parent
                width: Math.min(480, parent.width - 32)
                height: onbCol.implicitHeight + 48
                panelRadius: 20
                strong: true
                accentRim: true

                ColumnLayout {
                    id: onbCol
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 24
                    spacing: 14

                    Rectangle {
                        Layout.alignment: Qt.AlignHCenter
                        width: 56; height: 56; radius: 16
                        color: Theme.surfaceTonalActive
                        AuroraIcon {
                            anchors.centerIn: parent
                            name: "folder"
                            iconSize: 26
                            color: Theme.goldBright
                        }
                    }
                    Text {
                        Layout.fillWidth: true
                        horizontalAlignment: Text.AlignHCenter
                        text: "Your Private Cloud Vault"
                        font.family: Theme.fontSans
                        font.pixelSize: 20
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        Layout.fillWidth: true
                        horizontalAlignment: Text.AlignHCenter
                        wrapMode: Text.WordWrap
                        text: "Store files on your own dedicated private Telegram channel with instant draft branches, optional E2E encryption, and a mounted Windows drive. Reuse your Personal Mode bots with 1-click setup."
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        color: Theme.muted
                    }
                    RowLayout {
                        Layout.alignment: Qt.AlignHCenter
                        spacing: 10
                        GoldButton {
                            text: "Set Up AuroraDrive"
                            iconName: "bolt"
                            variant: "gold"
                            onClicked: drivePage.openSetupRequested()
                        }
                        GoldButton {
                            text: "Drive Settings"
                            iconName: "settings"
                            variant: "ghost"
                            onClicked: drivePage.openDriveSettingsRequested()
                        }
                    }
                }
            }

            // Dedicated Drafts Review View (all non-main branches across every folder)
            ColumnLayout {
                visible: !!(App.drive && App.drive.configured && drivePage.activeCategory === "drafts")
                anchors.fill: parent
                spacing: 10

                GlassPanel {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 54
                    panelRadius: 14
                    elevation: "tonal"
                    accentRim: drivePage.filteredDrafts.length > 0

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 14
                        anchors.rightMargin: 14
                        spacing: 10

                        Column {
                            Layout.fillWidth: true
                            spacing: 1
                            Text {
                                text: drivePage.filteredDrafts.length > 0
                                      ? (drivePage.filteredDrafts.length + " pending draft(s) awaiting merge to main")
                                      : "All changes merged"
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.Bold
                                color: Theme.text
                            }
                            Text {
                                text: "Brand-new uploads go straight to main automatically. Drafts are only created when overwriting an existing file."
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                color: Theme.muted
                                elide: Text.ElideRight
                                width: parent.width
                            }
                        }

                        GoldButton {
                            text: "Refresh"
                            iconName: "refresh"
                            variant: "ghost"
                            compact: true
                            onClicked: if (App.drive) App.drive.refreshDrafts()
                        }
                        GoldButton {
                            visible: !!(App.drive && App.drive.pendingDrafts > 0)
                            text: "Merge All to main"
                            iconName: "check"
                            variant: "gold"
                            compact: true
                            onClicked: if (App.drive) App.drive.mergeAllDrafts()
                        }
                    }
                }

                ListView {
                    id: draftsList
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    clip: true
                    spacing: 6
                    boundsBehavior: Flickable.StopAtBounds
                    model: drivePage.filteredDrafts

                    ScrollBar.vertical: ScrollBar {
                        policy: ScrollBar.AsNeeded
                        width: 8
                    }
                    SmoothScrollBehavior { target: draftsList }

                    delegate: GlassPanel {
                        readonly property string dKind: drivePage.fileKind(String(modelData.name || ""))
                        readonly property color dAccent: drivePage.kindAccent(dKind)
                        readonly property bool isNewFile: !modelData.has_main

                        width: ListView.view ? (ListView.view.width - 8) : 320
                        height: 64
                        panelRadius: 12
                        elevation: "tonal"

                        RowLayout {
                            anchors.fill: parent
                            anchors.leftMargin: 12
                            anchors.rightMargin: 12
                            spacing: 12

                            Rectangle {
                                Layout.preferredWidth: 36
                                Layout.preferredHeight: 36
                                radius: 10
                                color: Qt.rgba(dAccent.r, dAccent.g, dAccent.b, Theme.dark ? 0.18 : 0.15)
                                AuroraIcon {
                                    anchors.centerIn: parent
                                    name: drivePage.kindIcon(dKind)
                                    iconSize: 16
                                    color: dAccent
                                }
                            }

                            Column {
                                Layout.fillWidth: true
                                spacing: 2
                                Row {
                                    spacing: 6
                                    width: parent.width
                                    Text {
                                        text: String(modelData.name || "")
                                        font.family: Theme.fontSans
                                        font.pixelSize: 13
                                        font.weight: Font.Bold
                                        color: Theme.text
                                        elide: Text.ElideRight
                                        maximumLineCount: 1
                                        width: Math.min(implicitWidth, parent.width - 78)
                                    }
                                    Rectangle {
                                        height: 18
                                        width: isNewFile ? 60 : 40
                                        radius: 9
                                        anchors.verticalCenter: parent.verticalCenter
                                        color: isNewFile ? Theme.okBg : Qt.rgba(0.96, 0.62, 0.04, 0.18)
                                        Text {
                                            anchors.centerIn: parent
                                            text: isNewFile ? "NEW FILE" : "EDIT"
                                            font.family: Theme.fontMono
                                            font.pixelSize: 9
                                            font.weight: Font.Bold
                                            color: isNewFile ? Theme.okGreen : Theme.warnAmber
                                        }
                                    }
                                }
                                Text {
                                    width: parent.width
                                    elide: Text.ElideMiddle
                                    maximumLineCount: 1
                                    text: String(modelData.path || "") + " \u2022 " + String(modelData.branch || "") + " \u2022 " + drivePage.fmtSize(modelData.plain_size)
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    color: Theme.muted
                                }
                            }

                            GoldButton {
                                text: "Merge"
                                iconName: "check"
                                variant: "gold"
                                compact: true
                                onClicked: if (App.drive) App.drive.mergeBranch(String(modelData.path), String(modelData.branch))
                            }
                            GoldButton {
                                text: "Discard"
                                variant: "danger"
                                compact: true
                                onClicked: if (App.drive) App.drive.dropBranch(String(modelData.path), String(modelData.branch))
                            }
                            GoldButton {
                                iconName: "folder"
                                iconOnly: true
                                variant: "ghost"
                                compact: true
                                onClicked: {
                                    if (!App.drive) return;
                                    var p = String(modelData.path || "/");
                                    var idx = p.lastIndexOf("/");
                                    drivePage.selectCategory("all");
                                    App.drive.refreshTree(idx <= 0 ? "/" : p.substring(0, idx), false);
                                }
                            }
                        }
                    }
                }
            }

            // Responsive Card Grid View (Default — Movies/Series Standard)
            GridView {
                id: drvGrid
                visible: !!(App.drive && App.drive.configured && drivePage.activeCategory !== "drafts" && drivePage.viewMode === "grid")
                anchors.fill: parent
                clip: true
                cacheBuffer: 640
                boundsBehavior: Flickable.StopAtBounds
                readonly property real densityBase: Theme.cardDensity === "compact" ? 168 : (Theme.cardDensity === "cozy" ? 232 : 196)
                readonly property int columnsCount: Math.max(1, Math.floor((width - 10) / densityBase))
                cellWidth: Math.max(156, Math.floor((width - 10) / columnsCount))
                readonly property real cardW: Math.max(146, Math.min(242, cellWidth - 16))
                cellHeight: Math.round(cardW * 0.92) + 76
                model: drivePage.displayItems

                ScrollBar.vertical: ScrollBar {
                    policy: ScrollBar.AsNeeded
                    width: 8
                }

                SmoothScrollBehavior {
                    id: drvSmooth
                    target: drvGrid
                }

                delegate: Item {
                    width: drvGrid.cellWidth
                    height: drvGrid.cellHeight

                    readonly property bool isDir: modelData.kind === "dir"
                    readonly property string fKind: isDir ? "dir" : String(modelData.file_kind || "other")
                    readonly property color accentCol: isDir ? Theme.goldBright : drivePage.kindAccent(fKind)
                    readonly property bool hovered: cardMa.containsMouse || actBarHover.hovered

                    Column {
                        anchors.horizontalCenter: parent.horizontalCenter
                        anchors.top: parent.top
                        anchors.topMargin: 4
                        width: drvGrid.cardW
                        spacing: 8

                        // Card Visual Tile (matches PosterCard radius, rim, hover lift)
                        Rectangle {
                            width: parent.width
                            height: Math.round(drvGrid.cardW * 0.88)
                            radius: 16
                            scale: cardMa.containsMouse ? 1.018 : 1.0
                            Behavior on scale { NumberAnimation { duration: 150; easing.type: Easing.OutCubic } }
                            border.width: hovered ? 1.5 : 1
                            border.color: hovered ? accentCol : Theme.dividerSubtle
                            clip: true

                            gradient: Gradient {
                                GradientStop {
                                    position: 0.0
                                    color: isDir ? (Theme.dark ? "#262011" : "#F5EBD1") : drivePage.kindBgStart(fKind)
                                }
                                GradientStop {
                                    position: 1.0
                                    color: isDir ? (Theme.dark ? "#13141A" : "#F4F1E9") : drivePage.kindBgEnd(fKind)
                                }
                            }

                            // Subtle ambient corner glow
                            Rectangle {
                                width: parent.width * 0.72
                                height: parent.width * 0.72
                                radius: width / 2
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.rightMargin: -width * 0.28
                                anchors.topMargin: -height * 0.34
                                color: accentCol
                                opacity: Theme.dark ? (hovered ? 0.16 : 0.09) : (hovered ? 0.14 : 0.07)
                                Behavior on opacity { NumberAnimation { duration: 150 } }
                            }

                            // Center Visual Glyph + Extension Monogram
                            Column {
                                anchors.centerIn: parent
                                spacing: 8
                                Rectangle {
                                    anchors.horizontalCenter: parent.horizontalCenter
                                    width: 52; height: 52; radius: 15
                                    color: Qt.rgba(accentCol.r, accentCol.g, accentCol.b, Theme.dark ? 0.2 : 0.16)
                                    AuroraIcon {
                                        anchors.centerIn: parent
                                        name: isDir ? "folder" : drivePage.kindIcon(fKind)
                                        iconSize: 24
                                        color: accentCol
                                    }
                                }
                                Text {
                                    anchors.horizontalCenter: parent.horizontalCenter
                                    text: isDir ? "FOLDER" : String(modelData.ext || "FILE")
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    font.weight: Font.Black
                                    color: accentCol
                                }
                            }

                            // Top-left E2E lock pill
                            Rectangle {
                                visible: !isDir && !!modelData.encrypted
                                anchors.left: parent.left
                                anchors.top: parent.top
                                anchors.margins: 10
                                height: 20; width: 40; radius: 10
                                color: Theme.dark ? Qt.rgba(0, 0, 0, 0.56) : Qt.rgba(1, 1, 1, 0.8)
                                Text {
                                    anchors.centerIn: parent
                                    text: "E2E"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 9
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                }
                            }

                            // Top-right Draft badge
                            Rectangle {
                                visible: !isDir && Number(modelData.draft_count || 0) > 0
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 10
                                height: 20
                                width: drBadge.implicitWidth + 12
                                radius: 10
                                color: Qt.rgba(0.96, 0.62, 0.04, 0.24)
                                Text {
                                    id: drBadge
                                    anchors.centerIn: parent
                                    text: modelData.draft_count + " draft"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 9
                                    font.weight: Font.Bold
                                    color: Theme.warnAmber
                                }
                            }

                            MouseArea {
                                id: cardMa
                                anchors.fill: parent
                                hoverEnabled: !drvGrid.moving && !drvSmooth.scrolling
                                cursorShape: Qt.PointingHandCursor
                                onClicked: {
                                    if (isDir && App.drive) App.drive.refreshTree(String(modelData.path), false);
                                    else drivePage.openBranchSheetRequested(modelData.raw);
                                }
                            }

                            // Hover Quick Action Pill Overlay (zero permanent button clutter!)
                            Row {
                                id: actBar
                                visible: !isDir && hovered
                                anchors.horizontalCenter: parent.horizontalCenter
                                anchors.bottom: parent.bottom
                                anchors.bottomMargin: 10
                                spacing: 6
                                z: 2

                                HoverHandler { id: actBarHover }

                                GoldButton {
                                    visible: !modelData.trashed
                                    text: "Branches"
                                    variant: "glass"
                                    compact: true
                                    onClicked: drivePage.openBranchSheetRequested(modelData.raw)
                                }
                                GoldButton {
                                    visible: !modelData.trashed
                                    iconName: "trash"
                                    iconOnly: true
                                    variant: "glass"
                                    compact: true
                                    onClicked: if (App.drive) App.drive.trashFile(String(modelData.path))
                                }
                                GoldButton {
                                    visible: !!modelData.trashed
                                    text: "Restore"
                                    variant: "gold"
                                    compact: true
                                    onClicked: if (App.drive) App.drive.restoreFile(String(modelData.path))
                                }
                            }
                        }

                        // Card Metadata Below Tile (matches PosterCard title + caption)
                        Column {
                            width: parent.width
                            spacing: 2
                            Text {
                                width: parent.width
                                text: String(modelData.name || "")
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.Bold
                                color: Theme.text
                                elide: Text.ElideRight
                                maximumLineCount: 2
                                wrapMode: Text.Wrap
                            }
                            Text {
                                width: parent.width
                                text: isDir ? "Open folder" : (drivePage.fmtSize(modelData.plain_size) + (modelData.trashed ? " \u2022 Trashed" : ""))
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                color: Theme.muted
                                elide: Text.ElideRight
                                maximumLineCount: 1
                            }
                        }
                    }
                }
            }

            // Sleek List View (toggled via header icon)
            ListView {
                id: drvList
                visible: !!(App.drive && App.drive.configured && drivePage.activeCategory !== "drafts" && drivePage.viewMode === "list")
                anchors.fill: parent
                clip: true
                spacing: 6
                boundsBehavior: Flickable.StopAtBounds
                model: drivePage.displayItems

                ScrollBar.vertical: ScrollBar {
                    policy: ScrollBar.AsNeeded
                    width: 8
                }

                SmoothScrollBehavior {
                    target: drvList
                }

                delegate: GlassPanel {
                    readonly property bool isDir: modelData.kind === "dir"
                    readonly property string fKind: isDir ? "dir" : String(modelData.file_kind || "other")
                    readonly property color accentCol: isDir ? Theme.goldBright : drivePage.kindAccent(fKind)

                    width: ListView.view ? (ListView.view.width - 8) : 320
                    height: 58
                    panelRadius: 12
                    elevation: "tonal"

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 12
                        anchors.rightMargin: 12
                        spacing: 12

                        Rectangle {
                            Layout.preferredWidth: 36
                            Layout.preferredHeight: 36
                            radius: 10
                            color: Qt.rgba(accentCol.r, accentCol.g, accentCol.b, Theme.dark ? 0.18 : 0.15)
                            AuroraIcon {
                                anchors.centerIn: parent
                                name: isDir ? "folder" : drivePage.kindIcon(fKind)
                                iconSize: 16
                                color: accentCol
                            }
                        }

                        Column {
                            Layout.fillWidth: true
                            spacing: 1
                            Text {
                                width: parent.width
                                elide: Text.ElideMiddle
                                maximumLineCount: 1
                                text: String(modelData.name || "")
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.Bold
                                color: Theme.text
                            }
                            Text {
                                text: isDir ? "Folder" : (String(modelData.ext || "FILE") + " \u2022 " + drivePage.fmtSize(modelData.plain_size))
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                color: Theme.muted
                            }
                        }

                        Rectangle {
                            visible: !isDir && !!modelData.encrypted
                            height: 20; width: 38; radius: 10
                            color: Theme.surfaceTonalActive
                            Text { anchors.centerIn: parent; text: "E2E"; font.family: Theme.fontMono; font.pixelSize: 10; font.weight: Font.Bold; color: Theme.goldBright }
                        }
                        Rectangle {
                            visible: !isDir && Number(modelData.draft_count || 0) > 0
                            height: 22; width: ldTxt.implicitWidth + 14; radius: 11
                            color: Qt.rgba(0.96, 0.62, 0.04, 0.16)
                            Text {
                                id: ldTxt; anchors.centerIn: parent
                                text: modelData.draft_count + " draft"
                                font.family: Theme.fontMono; font.pixelSize: 10; font.weight: Font.Bold; color: Theme.warnAmber
                            }
                        }
                        GoldButton {
                            visible: !isDir && !modelData.trashed
                            text: "Branches"
                            variant: "ghost"
                            compact: true
                            onClicked: drivePage.openBranchSheetRequested(modelData.raw)
                        }
                        GoldButton {
                            visible: !isDir && !modelData.trashed
                            iconName: "trash"
                            iconOnly: true
                            variant: "ghost"
                            compact: true
                            onClicked: if (App.drive) App.drive.trashFile(String(modelData.path))
                        }
                        GoldButton {
                            visible: !isDir && !!modelData.trashed
                            text: "Restore"
                            variant: "gold"
                            compact: true
                            onClicked: if (App.drive) App.drive.restoreFile(String(modelData.path))
                        }
                    }

                    MouseArea {
                        anchors.fill: parent
                        anchors.rightMargin: isDir ? 0 : 140
                        cursorShape: Qt.PointingHandCursor
                        onDoubleClicked: {
                            if (isDir && App.drive) App.drive.refreshTree(String(modelData.path), false);
                            else drivePage.openBranchSheetRequested(modelData.raw);
                        }
                    }
                }
            }

            // Empty / No-Match Feedback Card (exact match to CatalogPage.qml)
            GlassPanel {
                visible: !!(App.drive && App.drive.configured && drivePage.activeCategory !== "drafts" && drivePage.displayItems.length === 0)
                anchors.centerIn: parent
                width: Math.min(440, parent.width - 32)
                height: emptyCol.implicitHeight + 38
                panelRadius: 20
                strong: true
                accentRim: true

                Column {
                    id: emptyCol
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.leftMargin: 19
                    anchors.rightMargin: 19
                    anchors.topMargin: 19
                    spacing: 10

                    Text {
                        width: parent.width
                        horizontalAlignment: Text.AlignHCenter
                        text: drivePage.activeCategory === "trash"
                              ? "Trash Is Empty"
                              : (drivePage.searchQuery.trim() !== "" || drivePage.activeCategory !== "all" ? "No Matching Files" : "Drop Files Here")
                        font.family: Theme.fontSans
                        font.pixelSize: 17
                        font.weight: Font.Bold
                        color: Theme.text
                    }
                    Text {
                        width: parent.width
                        horizontalAlignment: Text.AlignHCenter
                        wrapMode: Text.WordWrap
                        text: drivePage.activeCategory === "trash"
                              ? "Deleted files remain safely recoverable here until you run Empty Trash in Settings."
                              : (drivePage.searchQuery.trim() !== "" || drivePage.activeCategory !== "all"
                                 ? "No items matched the active filter."
                                 : "Drag files onto this window or click Upload to store them in your private Telegram vault.")
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        color: Theme.muted
                    }
                    GoldButton {
                        anchors.horizontalCenter: parent.horizontalCenter
                        visible: drivePage.activeCategory !== "trash"
                        text: (drivePage.searchQuery.trim() !== "" || drivePage.activeCategory !== "all") ? "Show All Files" : "Upload Files"
                        iconName: (drivePage.searchQuery.trim() !== "" || drivePage.activeCategory !== "all") ? "" : "upload"
                        onClicked: {
                            if (drivePage.searchQuery.trim() !== "" || drivePage.activeCategory !== "all") {
                                drvSearchField.text = "";
                                drivePage.selectCategory("all");
                            } else {
                                uploadPicker.open();
                            }
                        }
                    }
                }
            }

            // Full-canvas drag-and-drop overlay
            DropArea {
                id: dropArea
                anchors.fill: parent
                enabled: !!(App.drive && App.drive.configured && drivePage.activeCategory !== "trash")
                onDropped: function(drop) {
                    if (drop.hasUrls && App.drive) {
                        var paths = [];
                        for (var i = 0; i < drop.urls.length; ++i) {
                            paths.push(App.urlToLocalPath(drop.urls[i]));
                        }
                        if (paths.length > 0) {
                            drivePage.queueExpanded = true;
                            App.drive.uploadLocalPaths(paths);
                        }
                    }
                }
            }

            Rectangle {
                visible: dropArea.containsDrag
                anchors.fill: parent
                radius: 18
                color: Theme.dark ? Qt.rgba(0.83, 0.69, 0.22, 0.14) : Qt.rgba(0.83, 0.69, 0.22, 0.18)
                border.width: 2
                border.color: Theme.goldBright
                z: 10
                Column {
                    anchors.centerIn: parent
                    spacing: 8
                    AuroraIcon { anchors.horizontalCenter: parent.horizontalCenter; name: "upload"; iconSize: 32; color: Theme.goldBright }
                    Text {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: "Drop files to upload to " + (App.drive ? App.drive.currentPath : "/")
                        font.family: Theme.fontSans
                        font.pixelSize: 16
                        font.weight: Font.Black
                        color: Theme.goldBright
                    }
                }
            }

            // Floating Back-to-Top button when scrolled deep (matches CatalogPage.qml)
            GoldButton {
                visible: drivePage.viewMode === "grid" && drvGrid.contentY > 420
                anchors.right: parent.right
                anchors.bottom: parent.bottom
                anchors.rightMargin: 18
                anchors.bottomMargin: 14
                text: "Top"
                iconName: "arrow_up"
                compact: true
                variant: "gold"
                onClicked: drvGrid.contentY = 0
            }
        }
    }
}
