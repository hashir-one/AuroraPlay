import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Item {
    id: studioPage
    signal openMp3FolderRequested()
    signal openImportFileRequested()

    readonly property var studio: (App && App.music) ? App.music.studio : null
    readonly property var exporter: (App && App.music) ? App.music.mp3Exporter : null

    property bool issuesOnly: false
    property int partSize: 100
    property int activePart: 0 // 0=All, 1=1..100, 2=101..200, ...
    property string searchQuery: ""
    property bool renamingTitle: false

    property string swapRowId: ""
    property var swapCandidates: []
    property string swapQuery: ""

    readonly property int totalTracks: studio ? studio.totalCount : 0
    readonly property int totalParts: (totalTracks > partSize && partSize > 0) ? Math.ceil(totalTracks / partSize) : 0
    readonly property int partStartIdx: activePart > 0 ? ((activePart - 1) * partSize) : 0
    readonly property int partEndIdx: activePart > 0 ? Math.min(totalTracks, activePart * partSize) : totalTracks
    readonly property int issueCount: studio ? (studio.reviewCount + studio.duplicateCount + studio.notFoundCount) : 0
    readonly property bool isEmpty: totalTracks === 0
    readonly property string qLower: searchQuery.trim().toLowerCase()

    onTotalPartsChanged: {
        if (activePart > totalParts) activePart = 0;
    }

    function openSourceTab(tabName) {
        if (tabName === "spotify") addSongsDlg.openOnTab(0);
        else if (tabName === "text") addSongsDlg.openOnTab(1);
        else if (tabName === "file") addSongsDlg.openOnTab(2);
        else addSongsDlg.openOnTab(0);
    }

    function submitSpotlight(raw) {
        var s = String(raw || "").trim();
        if (!studio || s === "") return;
        if (s.indexOf("open.spotify.com") >= 0 || s.indexOf("spotify:playlist:") >= 0) {
            studio.importSpotifyUrl(s);
        } else {
            studio.importBulkText(s, "");
        }
        heroInput.text = "";
    }

    function formatDuration(sec) {
        var s = Math.max(0, Math.round(Number(sec || 0)));
        if (s <= 0) return "";
        var m = Math.floor(s / 60);
        var r = s % 60;
        return m + ":" + (r < 10 ? "0" : "") + r;
    }

    function totalMinLabel(sec) {
        var s = Math.max(0, Math.round(Number(sec || 0)));
        if (s <= 0) return "";
        var m = Math.round(s / 60);
        if (m < 60) return m + " min";
        var h = Math.floor(m / 60);
        var rem = m % 60;
        return h + "h " + rem + "m";
    }

    function rowVisible(state, rowIdx, title, artist, raw) {
        if (activePart > 0 && (rowIdx < partStartIdx || rowIdx >= partEndIdx)) return false;
        if (issuesOnly && String(state || "") === "Matched") return false;
        if (qLower !== "") {
            var hay = (String(title || "") + " " + String(artist || "") + " " + String(raw || "")).toLowerCase();
            if (hay.indexOf(qLower) < 0) return false;
        }
        return true;
    }

    function tileGradient(idx) {
        var palettes = [
            ["#D4AF37", "#593E07"],
            ["#C83E3B", "#3B0B10"],
            ["#2563EB", "#0F1E3F"],
            ["#0D9488", "#082B2B"],
            ["#D97706", "#431407"],
            ["#4F46E5", "#1E1B4B"]
        ];
        return palettes[Math.abs(idx) % palettes.length];
    }

    function songCoverUrl(ms) {
        if (!ms) return "";
        if (typeof ms.cover === "string" && ms.cover.indexOf("http") === 0) return ms.cover;
        if (typeof ms.image_url === "string" && ms.image_url.indexOf("http") === 0) return ms.image_url;
        if (typeof ms.image === "string" && ms.image.indexOf("http") === 0) return ms.image;
        if (Array.isArray(ms.image) && ms.image.length > 0) {
            for (var i = ms.image.length - 1; i >= 0; --i) {
                var it = ms.image[i];
                if (it && typeof it.url === "string" && it.url.indexOf("http") === 0) return it.url;
            }
        }
        return "";
    }

    Connections {
        target: studioPage.studio
        function onSpotifyChanged() {
            if (studioPage.visible && studioPage.studio && studioPage.studio.spotifyCredentialsNeeded) {
                if (!spotifyDlg.opened) spotifyDlg.openSheet(true);
            }
        }
    }

    // Whole-page Drag & Drop CSV/M3U/TXT support
    DropArea {
        anchors.fill: parent
        onDropped: function(drop) {
            if (drop.hasUrls && drop.urls.length > 0 && studio) {
                studio.importLocalFile(String(drop.urls[0]));
            }
        }
    }

    // Subtle Editorial Ambient Wash (top only)
    Rectangle {
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        height: 300
        opacity: Theme.dark ? 0.52 : 0.42
        gradient: Gradient {
            GradientStop { position: 0.0; color: Theme.auraGold }
            GradientStop { position: 0.55; color: Qt.rgba(Theme.auraCyan.r, Theme.auraCyan.g, Theme.auraCyan.b, 0.04) }
            GradientStop { position: 1.0; color: "transparent" }
        }
    }

    // ══════════════════════════════════════════════
    // 1. SPOTLIGHT EMPTY START
    // ══════════════════════════════════════════════
    Item {
        visible: studioPage.isEmpty
        anchors.fill: parent

        ColumnLayout {
            anchors.centerIn: parent
            anchors.verticalCenterOffset: -20
            width: Math.min(540, parent.width - 48)
            spacing: 16

            // Minimal Sculpted Emblem
            Rectangle {
                Layout.alignment: Qt.AlignHCenter
                Layout.preferredWidth: 50
                Layout.preferredHeight: 50
                radius: 16
                color: Theme.surfaceTonalActive
                border.width: 1
                border.color: Theme.borderGold

                AuroraIcon {
                    anchors.centerIn: parent
                    name: "music_note"
                    iconSize: 22
                    color: Theme.goldBright
                }
            }

            ColumnLayout {
                Layout.fillWidth: true
                spacing: 8

                Text {
                    Layout.alignment: Qt.AlignHCenter
                    text: "MP3 Studio"
                    font.family: Theme.fontSans
                    font.pixelSize: 34
                    font.weight: Font.Bold
                    color: Theme.text
                }
                Text {
                    Layout.alignment: Qt.AlignHCenter
                    Layout.maximumWidth: 390
                    horizontalAlignment: Text.AlignHCenter
                    wrapMode: Text.WordWrap
                    text: "Turn any Spotify playlist, song list, or CSV into tagged MP3 files — ready for desktop or car stereo."
                    font.family: Theme.fontSans
                    font.pixelSize: 14
                    lineHeight: 1.35
                    color: Theme.muted
                }
            }

            // Floating Frosted Spotlight Bar
            GlassPanel {
                Layout.fillWidth: true
                Layout.preferredHeight: 56
                Layout.topMargin: 8
                strong: true
                elevation: "floating"
                panelRadius: 18

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 16
                    anchors.rightMargin: 7
                    spacing: 10

                    AuroraIcon {
                        name: "link"
                        iconSize: 15
                        color: Theme.muted
                    }

                    TextInput {
                        id: heroInput
                        Layout.fillWidth: true
                        font.family: Theme.fontSans
                        font.pixelSize: 14
                        color: Theme.text
                        selectionColor: Theme.gold
                        selectedTextColor: Theme.ctaInk
                        clip: true
                        onAccepted: studioPage.submitSpotlight(text)

                        Text {
                            anchors.verticalCenter: parent.verticalCenter
                            visible: heroInput.text === ""
                            text: "Paste Spotify link or type song names…"
                            font.family: Theme.fontSans
                            font.pixelSize: 14
                            color: Theme.muted
                        }
                    }

                    GoldButton {
                        text: (studio && studio.spotifyLoading) ? "Fetching…" : "Import"
                        variant: "gold"
                        compact: true
                        implicitHeight: 42
                        implicitWidth: 96
                        enabledBtn: !!(studio && !studio.spotifyLoading && heroInput.text.trim() !== "")
                        onClicked: studioPage.submitSpotlight(heroInput.text)
                    }
                }
            }

            // Quiet 1-line Alternatives
            Row {
                Layout.alignment: Qt.AlignHCenter
                Layout.topMargin: 4
                spacing: 24

                Item {
                    implicitWidth: alt1Row.implicitWidth
                    implicitHeight: 24
                    opacity: alt1.containsMouse ? 1.0 : 0.82
                    Row {
                        id: alt1Row
                        anchors.centerIn: parent
                        spacing: 6
                        AuroraIcon { name: "file"; iconSize: 13; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
                        Text { text: "Paste bulk list"; font.family: Theme.fontSans; font.pixelSize: 12; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
                    }
                    MouseArea { id: alt1; anchors.fill: parent; anchors.margins: -4; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: addSongsDlg.openOnTab(1) }
                }

                Item {
                    implicitWidth: alt2Row.implicitWidth
                    implicitHeight: 24
                    opacity: alt2.containsMouse ? 1.0 : 0.82
                    Row {
                        id: alt2Row
                        anchors.centerIn: parent
                        spacing: 6
                        AuroraIcon { name: "upload"; iconSize: 13; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
                        Text { text: "CSV / M3U file"; font.family: Theme.fontSans; font.pixelSize: 12; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
                    }
                    MouseArea { id: alt2; anchors.fill: parent; anchors.margins: -4; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: addSongsDlg.openOnTab(2) }
                }

                Item {
                    implicitWidth: alt3Row.implicitWidth
                    implicitHeight: 24
                    opacity: alt3.containsMouse ? 1.0 : 0.82
                    Row {
                        id: alt3Row
                        anchors.centerIn: parent
                        spacing: 6
                        Rectangle {
                            width: 6; height: 6; radius: 3
                            color: (studio && studio.spotifyConnected) ? Theme.okGreen : Theme.muted
                            anchors.verticalCenter: parent.verticalCenter
                        }
                        Text {
                            text: (studio && studio.spotifyConnected) ? "Spotify library" : "Connect Spotify"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: Theme.muted
                            anchors.verticalCenter: parent.verticalCenter
                        }
                    }
                    MouseArea { id: alt3; anchors.fill: parent; anchors.margins: -4; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: spotifyDlg.openSheet(false) }
                }
            }

            // Quiet error/status line if fetch failed
            Text {
                visible: !!(studio && studio.statusMessage !== "")
                Layout.alignment: Qt.AlignHCenter
                Layout.maximumWidth: 480
                horizontalAlignment: Text.AlignHCenter
                wrapMode: Text.WordWrap
                text: studio ? studio.statusMessage : ""
                font.family: Theme.fontSans
                font.pixelSize: 12
                color: (studio && studio.statusIsError) ? Theme.warnAmber : Theme.muted
            }
        }
    }

    // ══════════════════════════════════════════════
    // 2. LOADED EDITORIAL WORKSPACE
    // ══════════════════════════════════════════════
    Item {
        visible: !studioPage.isEmpty
        anchors.fill: parent

        ListView {
            id: studioList
            anchors.top: parent.top
            anchors.bottom: parent.bottom
            anchors.horizontalCenter: parent.horizontalCenter
            width: Math.min(840, parent.width - 44)
            clip: true
            boundsBehavior: Flickable.StopAtBounds
            bottomMargin: 120
            cacheBuffer: 600
            model: studioPage.studio

            ScrollBar.vertical: ScrollBar {
                policy: ScrollBar.AsNeeded
                width: 6
            }

            SmoothScrollBehavior {
                target: studioList
            }

            header: ColumnLayout {
                width: studioList.width
                spacing: 0

                // Editorial Playlist Hero Header
                RowLayout {
                    Layout.fillWidth: true
                    Layout.topMargin: 28
                    Layout.bottomMargin: 24
                    spacing: 20

                    // 2x2 Mosaic Cover Collage
                    Rectangle {
                        Layout.preferredWidth: 104
                        Layout.preferredHeight: 104
                        Layout.alignment: Qt.AlignBottom
                        radius: 18
                        clip: true
                        color: Theme.dark ? "#0D0F15" : "#E5E0D5"
                        border.width: 1
                        border.color: Theme.border

                        Grid {
                            anchors.fill: parent
                            columns: 2
                            rows: 2
                            spacing: 1.5

                            Repeater {
                                model: 4
                                delegate: Rectangle {
                                    readonly property var covers: studio ? studio.previewCovers : []
                                    readonly property string covUrl: (covers && index < covers.length) ? String(covers[index]) : ""
                                    readonly property var pal: studioPage.tileGradient(index)
                                    width: 51.25
                                    height: 51.25
                                    gradient: Gradient {
                                        GradientStop { position: 0.0; color: pal[0] }
                                        GradientStop { position: 1.0; color: pal[1] }
                                    }
                                    Image {
                                        visible: covUrl !== ""
                                        anchors.fill: parent
                                        source: covUrl !== "" ? App.thumbSource(covUrl) : ""
                                        fillMode: Image.PreserveAspectCrop
                                        asynchronous: true
                                        sourceSize.width: 120
                                        sourceSize.height: 120
                                    }
                                }
                            }
                        }
                    }

                    // Typography Stack
                    ColumnLayout {
                        Layout.fillWidth: true
                        Layout.alignment: Qt.AlignBottom
                        spacing: 5

                        RowLayout {
                            spacing: 10
                            Text {
                                readonly property string durTxt: studio ? studioPage.totalMinLabel(studio.totalDurationSec) : ""
                                text: ("PLAYLIST · " + studioPage.totalTracks + (studioPage.totalTracks === 1 ? " SONG" : " SONGS") + (durTxt !== "" ? (" · " + durTxt.toUpperCase()) : ""))
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                font.weight: Font.DemiBold
                                font.letterSpacing: 1.2
                                color: Theme.muted
                            }
                            Item {
                                implicitWidth: spLinkRow.implicitWidth
                                implicitHeight: 18
                                opacity: spLinkMa.containsMouse ? 1.0 : 0.85
                                Row {
                                    id: spLinkRow
                                    anchors.verticalCenter: parent.verticalCenter
                                    spacing: 5
                                    Rectangle {
                                        width: 6; height: 6; radius: 3
                                        anchors.verticalCenter: parent.verticalCenter
                                        color: (studio && studio.spotifyConnected) ? Theme.okGreen : Theme.muted
                                    }
                                    Text {
                                        text: (studio && studio.spotifyConnected) ? "Spotify connected" : "Spotify"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        color: Theme.textSub
                                        anchors.verticalCenter: parent.verticalCenter
                                    }
                                }
                                MouseArea {
                                    id: spLinkMa
                                    anchors.fill: parent
                                    anchors.margins: -3
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: spotifyDlg.openSheet(false)
                                }
                            }
                        }

                        // Title (double-click to rename cleanly)
                        Text {
                            visible: !studioPage.renamingTitle
                            Layout.fillWidth: true
                            text: (studio && studio.playlistName !== "") ? studio.playlistName : "Untitled Mix"
                            font.family: Theme.fontSans
                            font.pixelSize: 31
                            font.weight: Font.Bold
                            color: Theme.text
                            elide: Text.ElideRight
                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.IBeamCursor
                                onDoubleClicked: {
                                    titleEditField.text = studio ? studio.playlistName : "";
                                    studioPage.renamingTitle = true;
                                    titleEditField.forceActiveFocus();
                                    titleEditField.selectAll();
                                }
                            }
                        }

                        TextField {
                            id: titleEditField
                            visible: studioPage.renamingTitle
                            Layout.fillWidth: true
                            Layout.maximumWidth: 380
                            font.family: Theme.fontSans
                            font.pixelSize: 22
                            font.weight: Font.Bold
                            color: Theme.text
                            onAccepted: {
                                if (studio) studio.setPlaylistName(text);
                                studioPage.renamingTitle = false;
                            }
                            onActiveFocusChanged: {
                                if (!activeFocus && studioPage.renamingTitle) {
                                    if (studio) studio.setPlaylistName(text);
                                    studioPage.renamingTitle = false;
                                }
                            }
                            background: Rectangle {
                                radius: 8
                                color: Theme.surfaceTonal
                                border.width: 1
                                border.color: Theme.borderGold
                            }
                        }

                        Text {
                            Layout.fillWidth: true
                            text: {
                                if (!studio) return "";
                                if (studio.savingPlaylist) return studio.saveProgressText;
                                var parts = [studio.checkedCount + " selected to download"];
                                if (studioPage.issueCount > 0) parts.push(studioPage.issueCount + " skipped or to review");
                                if (studio.searching) parts.push("matching " + studio.pendingSearchCount + "…");
                                return parts.join(" · ");
                            }
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            color: (studio && (studio.searching || studio.savingPlaylist)) ? Theme.goldBright : Theme.muted
                            elide: Text.ElideRight
                        }
                    }

                    // Minimal Top-Right Actions (+ Add & Overflow ...)
                    RowLayout {
                        Layout.alignment: Qt.AlignBottom
                        spacing: 8

                        GoldButton {
                            text: "Add"
                            iconName: "plus"
                            variant: "glass"
                            compact: true
                            onClicked: addSongsDlg.openOnTab(0)
                        }

                        GoldButton {
                            id: moreBtn
                            iconName: "more"
                            iconOnly: true
                            variant: "glass"
                            compact: true
                            onClicked: {
                                if (moreMenu.opened) moreMenu.close();
                                else moreMenu.open();
                            }

                            Popup {
                                id: moreMenu
                                x: moreBtn.width - width
                                y: moreBtn.height + 6
                                width: 214
                                padding: 6
                                closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutsideParent

                                background: GlassPanel {
                                    strong: true
                                    elevation: "floating"
                                    panelRadius: 14
                                }

                                contentItem: ColumnLayout {
                                    spacing: 2

                                    Rectangle {
                                        Layout.fillWidth: true
                                        height: 34
                                        radius: 9
                                        color: pm1.containsMouse ? Theme.surfaceTonalHover : "transparent"
                                        RowLayout {
                                            anchors.fill: parent; anchors.leftMargin: 10; anchors.rightMargin: 10; spacing: 9
                                            AuroraIcon { name: "play"; iconSize: 12; color: Theme.textSub }
                                            Text { text: "Play all in Music"; font.family: Theme.fontSans; font.pixelSize: 12; color: Theme.text; Layout.fillWidth: true }
                                        }
                                        MouseArea { id: pm1; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: { moreMenu.close(); if (studio) studio.playCheckedAll(); } }
                                    }

                                    Rectangle {
                                        Layout.fillWidth: true
                                        height: 34
                                        radius: 9
                                        color: pm2.containsMouse ? Theme.surfaceTonalHover : "transparent"
                                        RowLayout {
                                            anchors.fill: parent; anchors.leftMargin: 10; anchors.rightMargin: 10; spacing: 9
                                            AuroraIcon { name: "bookmark"; iconSize: 12; color: Theme.textSub }
                                            Text { text: "Save to Library"; font.family: Theme.fontSans; font.pixelSize: 12; color: Theme.text; Layout.fillWidth: true }
                                        }
                                        MouseArea { id: pm2; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: { moreMenu.close(); if (studio) studio.saveCheckedAsAuroraPlaylist(studio.playlistName, ""); } }
                                    }

                                    Rectangle {
                                        Layout.fillWidth: true
                                        height: 34
                                        radius: 9
                                        color: pm3.containsMouse ? Theme.surfaceTonalHover : "transparent"
                                        RowLayout {
                                            anchors.fill: parent; anchors.leftMargin: 10; anchors.rightMargin: 10; spacing: 9
                                            AuroraIcon { name: "bolt"; iconSize: 12; color: (studio && studio.autoDownloadHighConfidence) ? Theme.goldBright : Theme.textSub }
                                            Text { text: "Auto-queue ≥85%"; font.family: Theme.fontSans; font.pixelSize: 12; color: Theme.text; Layout.fillWidth: true }
                                            Text {
                                                text: (studio && studio.autoDownloadHighConfidence) ? "ON" : "OFF"
                                                font.family: Theme.fontMono; font.pixelSize: 10; font.weight: Font.Bold
                                                color: (studio && studio.autoDownloadHighConfidence) ? Theme.goldBright : Theme.muted
                                            }
                                        }
                                        MouseArea {
                                            id: pm3; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor
                                            onClicked: { if (studio) studio.setAutoDownloadHighConfidence(!studio.autoDownloadHighConfidence); }
                                        }
                                    }

                                    Rectangle {
                                        visible: !!(studio && studio.notFoundCount > 0)
                                        Layout.fillWidth: true
                                        height: 34
                                        radius: 9
                                        color: pm4.containsMouse ? Theme.surfaceTonalHover : "transparent"
                                        RowLayout {
                                            anchors.fill: parent; anchors.leftMargin: 10; anchors.rightMargin: 10; spacing: 9
                                            AuroraIcon { name: "refresh"; iconSize: 12; color: Theme.textSub }
                                            Text { text: "Retry missing"; font.family: Theme.fontSans; font.pixelSize: 12; color: Theme.text; Layout.fillWidth: true }
                                        }
                                        MouseArea { id: pm4; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: { moreMenu.close(); if (studio) studio.retryUnmatched(); } }
                                    }

                                    Rectangle { Layout.fillWidth: true; Layout.topMargin: 2; Layout.bottomMargin: 2; height: 1; color: Theme.dividerSubtle }

                                    Rectangle {
                                        Layout.fillWidth: true
                                        height: 34
                                        radius: 9
                                        color: pm5.containsMouse ? Theme.surfaceTonalHover : "transparent"
                                        RowLayout {
                                            anchors.fill: parent; anchors.leftMargin: 10; anchors.rightMargin: 10; spacing: 9
                                            AuroraIcon { name: "trash"; iconSize: 12; color: Theme.dangerRed }
                                            Text { text: "Clear list"; font.family: Theme.fontSans; font.pixelSize: 12; color: Theme.dangerRed; Layout.fillWidth: true }
                                        }
                                        MouseArea {
                                            id: pm5; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor
                                            onClicked: {
                                                moreMenu.close();
                                                studioPage.activePart = 0;
                                                studioPage.issuesOnly = false;
                                                studioPage.searchQuery = "";
                                                if (studio) studio.clearAll();
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                Rectangle { Layout.fillWidth: true; height: 1; color: Theme.dividerSubtle }

                // Subtle Filter + Conditional >100-Track Parts Bar
                RowLayout {
                    Layout.fillWidth: true
                    Layout.topMargin: 14
                    Layout.bottomMargin: 14
                    spacing: 12

                    // Segmented All / Review
                    Rectangle {
                        Layout.preferredHeight: 32
                        implicitWidth: segRow.implicitWidth + 6
                        radius: 16
                        color: Theme.surfaceTonal
                        border.width: 1
                        border.color: Theme.dividerSubtle

                        Row {
                            id: segRow
                            anchors.centerIn: parent
                            spacing: 2

                            Rectangle {
                                height: 26
                                width: fAllTxt.implicitWidth + 24
                                radius: 13
                                color: !studioPage.issuesOnly ? Theme.surfaceTonalHover : "transparent"
                                Text {
                                    id: fAllTxt
                                    anchors.centerIn: parent
                                    text: "All tracks"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: !studioPage.issuesOnly ? Font.DemiBold : Font.Medium
                                    color: !studioPage.issuesOnly ? Theme.text : Theme.muted
                                }
                                MouseArea { anchors.fill: parent; cursorShape: Qt.PointingHandCursor; onClicked: studioPage.issuesOnly = false }
                            }

                            Rectangle {
                                height: 26
                                width: fIssTxt.implicitWidth + 24
                                radius: 13
                                color: studioPage.issuesOnly ? Theme.surfaceTonalHover : "transparent"
                                Text {
                                    id: fIssTxt
                                    anchors.centerIn: parent
                                    text: studioPage.issueCount > 0 ? ("Review · " + studioPage.issueCount) : "Review"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: studioPage.issuesOnly ? Font.DemiBold : Font.Medium
                                    color: studioPage.issuesOnly ? Theme.text : Theme.muted
                                }
                                MouseArea { anchors.fill: parent; cursorShape: Qt.PointingHandCursor; onClicked: studioPage.issuesOnly = true }
                            }
                        }
                    }

                    // Conditional Parts Switcher (only shown when > 100 tracks)
                    Rectangle {
                        visible: studioPage.totalParts > 1
                        Layout.preferredHeight: 32
                        implicitWidth: partsRow.implicitWidth + 6
                        radius: 16
                        color: Theme.surfaceTonal
                        border.width: 1
                        border.color: Theme.borderGold

                        Row {
                            id: partsRow
                            anchors.centerIn: parent
                            spacing: 2

                            Repeater {
                                model: studioPage.totalParts
                                delegate: Rectangle {
                                    readonly property int pIdx: index + 1
                                    readonly property int sNum: index * studioPage.partSize + 1
                                    readonly property int eNum: Math.min(studioPage.totalTracks, (index + 1) * studioPage.partSize)
                                    height: 26
                                    width: ptLbl.implicitWidth + 18
                                    radius: 13
                                    color: studioPage.activePart === pIdx ? Theme.surfaceTonalActive : "transparent"
                                    Text {
                                        id: ptLbl
                                        anchors.centerIn: parent
                                        text: sNum + "–" + eNum
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        font.weight: studioPage.activePart === pIdx ? Font.Bold : Font.Normal
                                        color: studioPage.activePart === pIdx ? Theme.goldBright : Theme.muted
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            studioPage.activePart = pIdx;
                                            if (studio) studio.setPartChecked(sNum - 1, eNum, true);
                                        }
                                    }
                                }
                            }

                            Rectangle {
                                height: 26
                                width: allPtLbl.implicitWidth + 18
                                radius: 13
                                color: studioPage.activePart === 0 ? Theme.surfaceTonalActive : "transparent"
                                Text {
                                    id: allPtLbl
                                    anchors.centerIn: parent
                                    text: "All"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    font.weight: studioPage.activePart === 0 ? Font.Bold : Font.Normal
                                    color: studioPage.activePart === 0 ? Theme.goldBright : Theme.muted
                                }
                                MouseArea {
                                    anchors.fill: parent
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: studioPage.activePart = 0
                                }
                            }
                        }
                    }

                    Item { Layout.fillWidth: true }

                    // Whisper-quiet Filter Search
                    TextField {
                        id: filterSearch
                        Layout.preferredWidth: 196
                        Layout.preferredHeight: 32
                        text: studioPage.searchQuery
                        onTextChanged: studioPage.searchQuery = text
                        placeholderText: "Filter tracks…"
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.text
                        placeholderTextColor: Theme.muted
                        leftPadding: 30
                        rightPadding: 12

                        AuroraIcon {
                            anchors.left: parent.left
                            anchors.leftMargin: 10
                            anchors.verticalCenter: parent.verticalCenter
                            name: "search"
                            iconSize: 12
                            color: Theme.muted
                        }

                        background: Rectangle {
                            radius: 16
                            color: filterSearch.activeFocus ? Theme.surfaceTonalHover : Theme.surfaceTonal
                            border.width: 1
                            border.color: filterSearch.activeFocus ? Theme.borderGold : Theme.dividerSubtle
                        }
                    }
                }

                // Minimal Column Header
                RowLayout {
                    Layout.fillWidth: true
                    Layout.bottomMargin: 4
                    Layout.leftMargin: 12
                    Layout.rightMargin: 12
                    spacing: 12

                    Item { Layout.preferredWidth: 20 }
                    Text { Layout.fillWidth: true; text: "TRACK"; font.family: Theme.fontSans; font.pixelSize: 10; font.weight: Font.DemiBold; font.letterSpacing: 1.1; color: Theme.muted }
                    Text { Layout.preferredWidth: 88; horizontalAlignment: Text.AlignRight; text: "STATUS"; font.family: Theme.fontSans; font.pixelSize: 10; font.weight: Font.DemiBold; font.letterSpacing: 1.1; color: Theme.muted }
                    Text { Layout.preferredWidth: 46; horizontalAlignment: Text.AlignRight; text: "TIME"; font.family: Theme.fontSans; font.pixelSize: 10; font.weight: Font.DemiBold; font.letterSpacing: 1.1; color: Theme.muted }
                    Item { Layout.preferredWidth: 108 }
                }
                Rectangle { Layout.fillWidth: true; height: 1; color: Theme.dividerSubtle }
            }

            // Borderless Hairline Track Rows
            delegate: Item {
                readonly property var ms: model.matched_song || ({})
                readonly property bool hasMatch: !!(ms && ms.id)
                readonly property string dispTitle: (hasMatch && ms.name) ? String(ms.name) : (model.req_title || model.raw_query || "Untitled")
                readonly property string dispArtist: (hasMatch && ms.artist) ? String(ms.artist) : (model.req_artist || "")
                readonly property string covUrl: studioPage.songCoverUrl(ms)
                readonly property int durSec: (ms && ms.duration_sec) ? Number(ms.duration_sec) : Number(model.req_duration_sec || 0)
                readonly property string mState: String(model.match_state || "")
                readonly property string expStage: String(model.export_stage || "")
                readonly property bool isExportActive: expStage !== "" && expStage !== "Done" && expStage !== "Cancelled" && expStage !== "Failed"
                readonly property bool needsAction: mState !== "Matched"
                readonly property bool matches: studioPage.rowVisible(mState, index, dispTitle, dispArtist, model.raw_query)
                readonly property var pal: studioPage.tileGradient(index)

                visible: matches
                width: studioList.width
                height: matches ? 62 : 0

                Rectangle {
                    anchors.fill: parent
                    radius: 9
                    color: isExportActive
                           ? (Theme.dark ? Qt.rgba(0.83, 0.69, 0.22, 0.06) : Qt.rgba(0.78, 0.59, 0.13, 0.075))
                           : (rowMa.containsMouse ? (Theme.dark ? Qt.rgba(1, 1, 1, 0.036) : Qt.rgba(0.06, 0.09, 0.16, 0.03)) : "transparent")
                    Behavior on color { ColorAnimation { duration: 120 } }

                    MouseArea {
                        id: rowMa
                        anchors.fill: parent
                        hoverEnabled: true
                    }

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 12
                        anchors.rightMargin: 12
                        spacing: 12

                        // Checkbox
                        Item {
                            Layout.preferredWidth: 20
                            Layout.preferredHeight: 20
                            opacity: hasMatch ? ((model.checked || rowMa.containsMouse) ? 1.0 : 0.42) : 0.22
                            Behavior on opacity { NumberAnimation { duration: 120 } }

                            Rectangle {
                                anchors.centerIn: parent
                                width: 16
                                height: 16
                                radius: 5
                                color: model.checked ? Theme.gold : "transparent"
                                border.width: model.checked ? 0 : 1.5
                                border.color: Theme.muted
                                AuroraIcon {
                                    visible: !!model.checked
                                    anchors.centerIn: parent
                                    name: "check"
                                    iconSize: 10
                                    color: Theme.ctaInk
                                    strokeWidth: 2.6
                                }
                            }

                            MouseArea {
                                anchors.fill: parent
                                anchors.margins: -6
                                enabled: hasMatch
                                cursorShape: Qt.PointingHandCursor
                                onClicked: if (studio) studio.setRowChecked(model.row_id, !model.checked)
                            }
                        }

                        // Artwork Thumbnail + Title/Artist
                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 12

                            Rectangle {
                                Layout.preferredWidth: 40
                                Layout.preferredHeight: 40
                                radius: 9
                                clip: true
                                opacity: mState === "Duplicate" ? 0.45 : 1.0
                                gradient: Gradient {
                                    GradientStop { position: 0.0; color: pal[0] }
                                    GradientStop { position: 1.0; color: pal[1] }
                                }
                                border.width: 1
                                border.color: Theme.dividerSubtle

                                Text {
                                    visible: rowCoverImg.status !== Image.Ready
                                    anchors.centerIn: parent
                                    text: dispTitle.charAt(0).toUpperCase()
                                    font.family: Theme.fontSans
                                    font.pixelSize: 13
                                    font.weight: Font.Bold
                                    color: "#F8FAFC"
                                }

                                Image {
                                    id: rowCoverImg
                                    visible: covUrl !== ""
                                    anchors.fill: parent
                                    source: covUrl !== "" ? App.thumbSource(covUrl) : ""
                                    fillMode: Image.PreserveAspectCrop
                                    asynchronous: true
                                    sourceSize.width: 88
                                    sourceSize.height: 88
                                }
                            }

                            ColumnLayout {
                                Layout.fillWidth: true
                                spacing: 2

                                Text {
                                    Layout.fillWidth: true
                                    text: dispTitle
                                    font.family: Theme.fontSans
                                    font.pixelSize: 14
                                    font.weight: Font.Medium
                                    color: Theme.text
                                    opacity: mState === "Duplicate" ? 0.56 : 1.0
                                    elide: Text.ElideRight
                                }
                                Text {
                                    Layout.fillWidth: true
                                    text: {
                                        var parts = [];
                                        if (dispArtist !== "") parts.push(dispArtist);
                                        if (model.duplicate_reason && model.duplicate_reason !== "") parts.push(String(model.duplicate_reason));
                                        else if (mState === "Review" && model.match_score > 0) parts.push("Verify match (" + model.match_score + "%)");
                                        else if (mState === "NotFound") parts.push("No catalog match");
                                        return parts.join(" · ");
                                    }
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    color: Theme.muted
                                    elide: Text.ElideRight
                                }
                            }
                        }

                        // Quiet Dot Status
                        Row {
                            Layout.preferredWidth: 88
                            layoutDirection: Qt.RightToLeft
                            spacing: 6

                            Text {
                                anchors.verticalCenter: parent.verticalCenter
                                text: {
                                    if (expStage === "Done") return "Saved";
                                    if (expStage === "Failed") return "Failed";
                                    if (expStage !== "" && expStage !== "Cancelled") return expStage;
                                    if (mState === "Matched") return "Ready";
                                    if (mState === "Review") return "Check";
                                    if (mState === "Duplicate") return "Skipped";
                                    if (mState === "NotFound") return "Missing";
                                    return mState || "Matching";
                                }
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                font.weight: (mState === "Review" || expStage === "Done" || isExportActive) ? Font.DemiBold : Font.Normal
                                color: {
                                    if (expStage === "Done" || (expStage === "" && mState === "Matched")) return Theme.okGreen;
                                    if (expStage === "Failed" || mState === "NotFound") return Theme.dangerRed;
                                    if (isExportActive) return Theme.goldBright;
                                    if (mState === "Review") return Theme.warnAmber;
                                    return Theme.muted;
                                }
                            }

                            Rectangle {
                                visible: mState !== "Duplicate" || expStage !== ""
                                width: 6
                                height: 6
                                radius: 3
                                anchors.verticalCenter: parent.verticalCenter
                                color: {
                                    if (expStage === "Done" || (expStage === "" && mState === "Matched")) return Theme.okGreen;
                                    if (expStage === "Failed" || mState === "NotFound") return Theme.dangerRed;
                                    if (isExportActive) return Theme.goldBright;
                                    if (mState === "Review") return Theme.warnAmber;
                                    return Theme.muted;
                                }
                            }
                        }

                        // Duration
                        Text {
                            Layout.preferredWidth: 46
                            horizontalAlignment: Text.AlignRight
                            text: studioPage.formatDuration(durSec)
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            color: Theme.muted
                        }

                        // Hover-Revealed Row Actions (always visible if Needs Review/Duplicate/Missing)
                        RowLayout {
                            Layout.preferredWidth: 108
                            spacing: 6
                            opacity: (rowMa.containsMouse || needsAction) ? 1.0 : 0.0
                            Behavior on opacity { NumberAnimation { duration: 130 } }

                            Item { Layout.fillWidth: true }

                            Rectangle {
                                visible: mState === "Duplicate"
                                implicitWidth: keepTxt.implicitWidth + 18
                                implicitHeight: 26
                                radius: 13
                                color: keepMa.containsMouse ? Theme.surfaceTonalHover : Theme.surfaceTonalActive
                                Text {
                                    id: keepTxt
                                    anchors.centerIn: parent
                                    text: "Keep"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    font.weight: Font.DemiBold
                                    color: Theme.goldBright
                                }
                                MouseArea {
                                    id: keepMa
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: if (studio) studio.keepDuplicate(model.row_id)
                                }
                            }

                            Rectangle {
                                implicitWidth: swapTxt.implicitWidth + 18
                                implicitHeight: 26
                                radius: 13
                                color: swapMa.containsMouse ? Theme.surfaceTonalHover : Theme.surfaceTonal
                                border.width: 1
                                border.color: Theme.dividerSubtle
                                Text {
                                    id: swapTxt
                                    anchors.centerIn: parent
                                    text: "Swap"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    font.weight: Font.Medium
                                    color: Theme.textSub
                                }
                                MouseArea {
                                    id: swapMa
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: {
                                        studioPage.swapRowId = String(model.row_id || "");
                                        studioPage.swapCandidates = model.candidates || [];
                                        studioPage.swapQuery = String(model.raw_query || (dispArtist + " - " + dispTitle));
                                        swapPopup.open();
                                    }
                                }
                            }
                        }
                    }

                    // Hairline bottom divider
                    Rectangle {
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        anchors.leftMargin: 12
                        anchors.rightMargin: 12
                        height: 1
                        color: Theme.dividerSubtle
                    }

                    // 1.5px Gold Active Encoding Progress Underline
                    Rectangle {
                        visible: isExportActive
                        anchors.left: parent.left
                        anchors.bottom: parent.bottom
                        anchors.leftMargin: 12
                        height: 2
                        radius: 1
                        width: Math.max(0, (parent.width - 24) * Number(model.export_progress || 0))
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

        // Floating Liquid Glass Export Dock
        StudioFloatingDock {
            id: floatingDock
            anchors.horizontalCenter: parent.horizontalCenter
            anchors.bottom: parent.bottom
            anchors.bottomMargin: 20
            width: Math.min(740, parent.width - 40)
            activePart: studioPage.activePart
            partStartIdx: studioPage.partStartIdx
            partEndIdx: studioPage.partEndIdx
            onOpenMp3FolderRequested: studioPage.openMp3FolderRequested()
            onDownloadClicked: {
                if (!studio) return;
                if (studioPage.activePart > 0 && studioPage.partEndIdx > studioPage.partStartIdx) {
                    studio.downloadPartAsMp3(studioPage.partStartIdx, studioPage.partEndIdx);
                } else {
                    studio.downloadCheckedAsMp3();
                }
            }
        }
    }

    // ══════════════════════════════════════════════
    // FROSTED SHEETS (Overlay.overlay)
    // ══════════════════════════════════════════════
    StudioAddSongsDialog {
        id: addSongsDlg
        onOpenImportFileRequested: studioPage.openImportFileRequested()
        onOpenSpotifyConnectorRequested: spotifyDlg.openSheet(false)
    }

    SpotifyConnectorDialog {
        id: spotifyDlg
        onOpenCsvRequested: addSongsDlg.openOnTab(2)
    }

    // Sleek Swap / Custom Re-Search Sheet
    Popup {
        id: swapPopup
        parent: Overlay.overlay
        anchors.centerIn: parent
        width: Math.min(430, (parent ? parent.width : 800) - 36)
        modal: true
        dim: true
        focus: true
        padding: 20
        closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutside

        Overlay.modal: Rectangle {
            color: Theme.dark ? Qt.rgba(0.01, 0.012, 0.024, 0.68) : Qt.rgba(0.06, 0.09, 0.16, 0.30)
        }

        background: GlassPanel {
            strong: true
            elevation: "floating"
            panelRadius: 22
        }

        contentItem: ColumnLayout {
            spacing: 12

            RowLayout {
                Layout.fillWidth: true
                Text {
                    text: "Swap match"
                    font.family: Theme.fontSans
                    font.pixelSize: 16
                    font.weight: Font.Bold
                    color: Theme.text
                    Layout.fillWidth: true
                }
                GoldButton {
                    iconName: "close"
                    iconOnly: true
                    variant: "ghost"
                    compact: true
                    onClicked: swapPopup.close()
                }
            }

            RowLayout {
                Layout.fillWidth: true
                spacing: 8
                TextField {
                    id: swapSearchField
                    Layout.fillWidth: true
                    Layout.preferredHeight: 38
                    text: studioPage.swapQuery
                    placeholderText: "Search artist - song…"
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    color: Theme.text
                    placeholderTextColor: Theme.muted
                    leftPadding: 12
                    rightPadding: 12
                    onAccepted: {
                        if (studio && text.trim() !== "") {
                            studio.rematchRow(studioPage.swapRowId, text.trim());
                            swapPopup.close();
                        }
                    }
                    background: Rectangle {
                        radius: 11
                        color: swapSearchField.activeFocus ? Theme.surfaceTonalHover : Theme.surfaceTonal
                        border.width: 1
                        border.color: swapSearchField.activeFocus ? Theme.borderGold : Theme.dividerSubtle
                    }
                }
                GoldButton {
                    text: "Search"
                    variant: "gold"
                    compact: true
                    onClicked: {
                        if (studio && swapSearchField.text.trim() !== "") {
                            studio.rematchRow(studioPage.swapRowId, swapSearchField.text.trim());
                            swapPopup.close();
                        }
                    }
                }
            }

            Repeater {
                model: studioPage.swapCandidates
                delegate: Rectangle {
                    Layout.fillWidth: true
                    height: 48
                    radius: 11
                    color: candMa.containsMouse ? Theme.surfaceTonalHover : "transparent"

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 10
                        anchors.rightMargin: 10
                        spacing: 10
                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 1
                            Text {
                                Layout.fillWidth: true
                                text: modelData.name || "Untitled"
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.Medium
                                color: Theme.text
                                elide: Text.ElideRight
                            }
                            Text {
                                Layout.fillWidth: true
                                text: (modelData.artist || "") + (modelData.album_name ? (" · " + modelData.album_name) : "")
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                color: Theme.muted
                                elide: Text.ElideRight
                            }
                        }
                        Text {
                            text: modelData.match_score !== undefined ? (modelData.match_score + "%") : ""
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.goldBright
                        }
                    }

                    Rectangle {
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        anchors.leftMargin: 10
                        anchors.rightMargin: 10
                        height: 1
                        color: Theme.dividerSubtle
                    }

                    MouseArea {
                        id: candMa
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: {
                            if (studio) studio.swapCandidate(studioPage.swapRowId, index);
                            swapPopup.close();
                        }
                    }
                }
            }
        }
    }
}
