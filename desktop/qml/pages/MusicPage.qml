import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Item {
    id: musicPage
    signal batchMp3Requested(var tracks, string collectionName)
    signal openMp3StudioRequested(string tabName)

    property var controller: App.music
    property int activeTab: 0 // 0=Home, 1=Explore, 2=Search, 3=Library, 4=Insights
    property int libraryFilter: 0 // 0=Playlists, 1=Liked, 2=History, 3=Offline, 4=Following, 5=Blocked
    property var contextSong: ({})
    property var playlistTargetSong: ({})
    property bool createPlaylistOpen: false
    property string _lastDetailKey: ""

    property bool selectionMode: false
    property var selectedSongsMap: ({})
    property int selectedSongsCount: 0
    property int _lastSelectedIdx: -1
    property var _selectionContextList: []
    property string _selectionCollectionName: ""

    function _songKey(song, idx) {
        if (song && song.id) return String(song.id);
        return "idx_" + idx;
    }

    function enterSelection(list, collectionName) {
        selectionMode = true;
        _selectionContextList = list ? list : [];
        _selectionCollectionName = collectionName ? String(collectionName) : "";
        selectedSongsMap = ({});
        selectedSongsCount = 0;
        _lastSelectedIdx = -1;
    }

    function exitSelection() {
        selectionMode = false;
        selectedSongsMap = ({});
        selectedSongsCount = 0;
        _lastSelectedIdx = -1;
        _selectionContextList = [];
        _selectionCollectionName = "";
    }

    function toggleSongSelection(song, idx, list, collectionName, shiftHeld) {
        var ctx = list ? list : [];
        if (!selectionMode || _selectionContextList !== ctx) {
            _selectionContextList = ctx;
            _selectionCollectionName = collectionName ? String(collectionName) : "";
            selectionMode = true;
        }
        var next = Object.assign({}, selectedSongsMap);
        if (shiftHeld && _lastSelectedIdx >= 0 && idx >= 0 && ctx.length > 0) {
            var lo = Math.min(_lastSelectedIdx, idx);
            var hi = Math.max(_lastSelectedIdx, idx);
            for (var i = lo; i <= hi && i < ctx.length; ++i) {
                next[_songKey(ctx[i], i)] = ctx[i];
            }
        } else {
            var k = _songKey(song, idx);
            if (next[k]) delete next[k];
            else next[k] = song;
        }
        selectedSongsMap = next;
        selectedSongsCount = Object.keys(next).length;
        _lastSelectedIdx = idx;
    }

    function selectAllInSelection() {
        var ctx = _selectionContextList || [];
        var next = {};
        for (var i = 0; i < ctx.length; ++i) {
            next[_songKey(ctx[i], i)] = ctx[i];
        }
        selectedSongsMap = next;
        selectedSongsCount = Object.keys(next).length;
    }

    function selectedSongList() {
        var out = [];
        var ctx = _selectionContextList || [];
        var seen = {};
        for (var i = 0; i < ctx.length; ++i) {
            var k = _songKey(ctx[i], i);
            if (selectedSongsMap[k] && !seen[k]) {
                out.push(ctx[i]);
                seen[k] = true;
            }
        }
        return out;
    }

    function openBatchFor(tracks, collectionName) {
        if (!tracks || tracks.length === 0) return;
        batchMp3Requested(tracks, collectionName ? String(collectionName) : "");
    }

    function resetPageScroll() {
        if (typeof musicSmooth !== "undefined") musicSmooth.stopScrollAnim();
        if (typeof musicScroll !== "undefined" && musicScroll.contentItem) {
            musicScroll.contentItem.contentY = 0;
        }
    }

    onActiveTabChanged: {
        exitSelection();
        resetPageScroll();
        if (activeTab === 3) {
            if (typeof libLikedList !== "undefined") libLikedList.resetScroll();
            if (typeof libHistoryList !== "undefined") libHistoryList.resetScroll();
            if (typeof libOfflineList !== "undefined") libOfflineList.resetScroll();
        }
    }

    onLibraryFilterChanged: {
        exitSelection();
        resetPageScroll();
        if (libraryFilter === 1 && typeof libLikedList !== "undefined") libLikedList.resetScroll();
        if (libraryFilter === 2 && typeof libHistoryList !== "undefined") libHistoryList.resetScroll();
        if (libraryFilter === 3 && typeof libOfflineList !== "undefined") libOfflineList.resetScroll();
    }

    Component.onCompleted: {
        if (controller && App.authenticated && App.profileSelected) {
            controller.loadHome(false);
            controller.openOnboardingDialog(true);
        }
    }

    onVisibleChanged: {
        if (visible && controller && App.authenticated && App.profileSelected) {
            controller.openOnboardingDialog(true);
        } else if (!visible) {
            if (savePlaylistPopup.opened) savePlaylistPopup.close();
            if (createPlaylistModal.opened) createPlaylistModal.close();
        }
    }

    onCreatePlaylistOpenChanged: {
        if (createPlaylistOpen) {
            if (!createPlaylistModal.opened) {
                createPlaylistModal.open();
                newPlNameField.forceActiveFocus();
            }
        } else {
            if (createPlaylistModal.opened) {
                createPlaylistModal.close();
            }
        }
    }

    Connections {
        target: controller
        function onHomeChanged() {
            if (musicPage.visible && controller && App.authenticated && App.profileSelected) {
                controller.openOnboardingDialog(true);
            }
        }
        function onDetailChanged() {
            var dt = controller ? String(controller.detailType || "") : "";
            var did = (controller && controller.detailData && controller.detailData.id !== undefined)
                      ? String(controller.detailData.id) : "";
            var key = dt + ":" + did;
            if (key !== musicPage._lastDetailKey) {
                musicPage._lastDetailKey = key;
                musicPage.exitSelection();
                musicPage.resetPageScroll();
                if (typeof detailSongsList !== "undefined") detailSongsList.resetScroll();
            }
        }
    }

    function openContextMenuFor(song, sourceItem) {
        if (!song || !song.id) return;
        contextSong = song;
        trackMenu.popup(sourceItem);
    }

    function runMoodQuery(label, q) {
        activeTab = 2;
        controller.clearDetail();
        musicSearchInput.text = q;
        controller.search(q, true);
    }

    // Reusable Track Row Component
    component SongRow: Rectangle {
        id: sRow
        property var song: ({})
        property var listContext: []
        property int rowIndex: 0
        property bool playAsRadio: false
        property string radioLabel: ""
        property bool showRemoveFromPlaylist: false
        property var playlistIdForRemove: 0
        property string collectionLabel: ""

        readonly property string sid: song.id || ""
        readonly property bool isActiveTrack: controller && controller.currentSongId === sid
        readonly property bool isLiked: !!song.is_liked || (isActiveTrack && controller && controller.isCurrentLiked)
        readonly property bool isOffline: controller && sid ? controller.isSongDownloaded(sid) : false
        readonly property bool isSelected: musicPage.selectionMode && !!musicPage.selectedSongsMap[musicPage._songKey(sRow.song, sRow.rowIndex)]

        height: 54
        radius: 11
        color: isSelected
               ? Theme.surfaceTonalActive
               : (isActiveTrack
                  ? Theme.surfaceTonalActive
                  : (rowHover.containsMouse ? Theme.surfaceTonalHover : "transparent"))
        border.width: isSelected ? 1 : 0
        border.color: Theme.borderGold
        Behavior on color { ColorAnimation { duration: 110 } }

        MouseArea {
            id: rowHover
            anchors.fill: parent
            hoverEnabled: true
            acceptedButtons: Qt.LeftButton | Qt.RightButton
            cursorShape: Qt.PointingHandCursor
            onClicked: function(mouse) {
                if (mouse.button === Qt.RightButton) {
                    musicPage.openContextMenuFor(sRow.song, sRow);
                    return;
                }
                if (musicPage.selectionMode || (mouse.modifiers & Qt.ControlModifier)) {
                    musicPage.toggleSongSelection(sRow.song, sRow.rowIndex, sRow.listContext, sRow.collectionLabel, !!(mouse.modifiers & Qt.ShiftModifier));
                    return;
                }
                if (isActiveTrack && controller) {
                    controller.togglePlayPause();
                } else if (controller) {
                    if (sRow.playAsRadio) {
                        controller.playSearchSong(sRow.song, sRow.radioLabel);
                    } else {
                        controller.playSong(sRow.song, sRow.listContext, sRow.rowIndex, 0.0);
                    }
                }
            }
        }

        RowLayout {
            anchors.fill: parent
            anchors.leftMargin: 12
            anchors.rightMargin: 12
            spacing: 12

            Item {
                implicitWidth: 24
                implicitHeight: 24
                Layout.preferredWidth: 24
                Layout.preferredHeight: 24

                Rectangle {
                    anchors.centerIn: parent
                    visible: musicPage.selectionMode
                    width: 18
                    height: 18
                    radius: 5
                    color: sRow.isSelected ? Theme.gold : "transparent"
                    border.width: sRow.isSelected ? 0 : 1.5
                    border.color: Theme.muted
                    AuroraIcon {
                        visible: sRow.isSelected
                        anchors.centerIn: parent
                        name: "check"
                        iconSize: 11
                        color: Theme.ctaInk
                    }
                }
                EqBarsIndicator {
                    anchors.centerIn: parent
                    visible: !musicPage.selectionMode && isActiveTrack && !!(controller && controller.playing)
                    active: !!(controller && controller.playing)
                    barWidth: 2.5
                    barHeight: 13
                    barSpacing: 2
                    barColor: Theme.goldBright
                }
                AuroraIcon {
                    anchors.centerIn: parent
                    visible: !musicPage.selectionMode && isActiveTrack && !(controller && controller.playing)
                    name: "pause"
                    iconSize: 12
                    color: Theme.goldBright
                }
                Text {
                    anchors.centerIn: parent
                    visible: !musicPage.selectionMode && !isActiveTrack
                    text: String(sRow.rowIndex + 1)
                    font.family: Theme.fontMono
                    font.pixelSize: 11
                    font.weight: Font.Bold
                    color: Theme.muted
                }
            }

            Rectangle {
                implicitWidth: 40
                implicitHeight: 40
                Layout.preferredWidth: 40
                Layout.preferredHeight: 40
                radius: 9
                clip: true
                color: Theme.glassStrong
                border.width: 1
                border.color: Theme.borderSoft
                Rectangle {
                    anchors.fill: parent
                    visible: rowCoverImg.status !== Image.Ready
                    gradient: Gradient {
                        GradientStop { position: 0.0; color: "#2A2110" }
                        GradientStop { position: 1.0; color: "#101219" }
                    }
                    AuroraIcon {
                        anchors.centerIn: parent
                        name: "music_note"
                        iconSize: 16
                        color: Theme.goldBright
                    }
                }
                Image {
                    id: rowCoverImg
                    anchors.fill: parent
                    source: sRow.song.cover ? App.thumbSource(sRow.song.cover) : ""
                    fillMode: Image.PreserveAspectCrop
                    asynchronous: true
                }
                Rectangle {
                    anchors.fill: parent
                    visible: isActiveTrack
                    color: Qt.rgba(0.03, 0.04, 0.06, 0.56)
                    EqBarsIndicator {
                        anchors.centerIn: parent
                        visible: !!(controller && controller.playing)
                        active: !!(controller && controller.playing)
                        barWidth: 2.5
                        barHeight: 13
                        barSpacing: 2
                        barColor: Theme.goldBright
                    }
                    AuroraIcon {
                        anchors.centerIn: parent
                        visible: !(controller && controller.playing)
                        name: "pause"
                        iconSize: 13
                        color: Theme.goldBright
                    }
                }
            }

            ColumnLayout {
                Layout.fillWidth: true
                spacing: 2
                RowLayout {
                    Layout.fillWidth: true
                    spacing: 6
                    Text {
                        Layout.fillWidth: true
                        text: sRow.song.name || "Untitled"
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        font.weight: isActiveTrack ? Font.Bold : Font.DemiBold
                        color: isActiveTrack ? Theme.goldBright : Theme.text
                        elide: Text.ElideRight
                    }
                    Rectangle {
                        visible: sRow.isOffline
                        implicitWidth: offBadgeTxt.implicitWidth + 12
                        implicitHeight: 17
                        Layout.preferredWidth: implicitWidth
                        Layout.preferredHeight: 17
                        radius: 6
                        clip: true
                        color: Theme.okBg
                        border.width: 1
                        border.color: Theme.okGreen
                        Text {
                            id: offBadgeTxt
                            anchors.centerIn: parent
                            text: "OFFLINE"
                            font.family: Theme.fontMono
                            font.pixelSize: 8
                            font.weight: Font.Bold
                            color: Theme.okGreen
                        }
                    }
                }
                Text {
                    Layout.fillWidth: true
                    text: (sRow.song.artist || "Unknown") + (sRow.song.album_name ? (" \u2022 " + sRow.song.album_name) : "")
                    font.family: Theme.fontSans
                    font.pixelSize: 11
                    color: Theme.textSub
                    elide: Text.ElideRight
                }
            }

            Text {
                text: controller ? controller.formatDuration(sRow.song.duration_sec || sRow.song.duration || 0) : "0:00"
                font.family: Theme.fontMono
                font.pixelSize: 11
                color: Theme.muted
                Layout.preferredWidth: 42
                horizontalAlignment: Text.AlignRight
            }

            Rectangle {
                implicitWidth: 28
                implicitHeight: 28
                Layout.preferredWidth: 28
                Layout.preferredHeight: 28
                radius: 14
                color: rowLikeHover.containsMouse ? Theme.glassHover : "transparent"
                AuroraIcon {
                    anchors.centerIn: parent
                    name: "heart"
                    filled: sRow.isLiked
                    iconSize: 14
                    color: sRow.isLiked ? Theme.gold : Theme.muted
                }
                MouseArea {
                    id: rowLikeHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: controller.toggleLike(sRow.song)
                }
            }

            Rectangle {
                visible: sRow.showRemoveFromPlaylist
                implicitWidth: 28
                implicitHeight: 28
                Layout.preferredWidth: 28
                Layout.preferredHeight: 28
                radius: 14
                color: remPlHover.containsMouse ? Qt.rgba(0.9, 0.25, 0.25, 0.16) : "transparent"
                AuroraIcon {
                    anchors.centerIn: parent
                    name: "close"
                    iconSize: 11
                    color: remPlHover.containsMouse ? Theme.dangerRed : Theme.muted
                }
                MouseArea {
                    id: remPlHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: controller.removeSongFromPlaylist(sRow.playlistIdForRemove, sRow.sid)
                }
            }

            Rectangle {
                implicitWidth: 28
                implicitHeight: 28
                Layout.preferredWidth: 28
                Layout.preferredHeight: 28
                radius: 14
                color: rowMenuHover.containsMouse ? Theme.glassHover : "transparent"
                AuroraIcon {
                    anchors.centerIn: parent
                    name: "more"
                    iconSize: 13
                    color: Theme.textSub
                }
                MouseArea {
                    id: rowMenuHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: musicPage.openContextMenuFor(sRow.song, rowMenuHover)
                }
            }
        }
    }

    // Virtualized Song List Component for long track collections
    component VirtualSongList: ListView {
        id: vList
        property var songModel: []
        property bool playAsRadio: false
        property string radioLabel: ""
        property bool showRemoveFromPlaylist: false
        property var playlistIdForRemove: 0
        property string collectionLabel: ""
        property real maxListHeight: 520

        Layout.fillWidth: true
        Layout.preferredHeight: count > 0 ? Math.min(maxListHeight, count * 60 - 6) : 0
        visible: count > 0
        clip: true
        spacing: 6
        cacheBuffer: 420
        boundsBehavior: Flickable.StopAtBounds
        model: songModel

        function resetScroll() {
            vSmooth.stopScrollAnim();
            contentY = 0;
        }

        ScrollBar.vertical: ScrollBar {
            policy: ScrollBar.AsNeeded
            width: 6
        }

        SmoothScrollBehavior {
            id: vSmooth
            target: vList
            chainTarget: musicSmooth
            wheelStepPx: 140
        }

        delegate: SongRow {
            width: ListView.view ? (ListView.view.width - (ListView.view.contentHeight > ListView.view.height ? 10 : 0)) : 320
            song: modelData
            listContext: vList.songModel
            rowIndex: index
            playAsRadio: vList.playAsRadio
            radioLabel: vList.radioLabel
            showRemoveFromPlaylist: vList.showRemoveFromPlaylist
            playlistIdForRemove: vList.playlistIdForRemove
            collectionLabel: vList.collectionLabel
        }
    }

    // Reusable Square Album / Playlist / Mix / Artist Card Shelf
    component EntityShelf: ColumnLayout {
        id: eShelf
        property string heading: ""
        property var items: []
        property string kind: "album" // "song" | "mix" | "album" | "playlist" | "artist"
        property bool playAsRadio: false
        visible: items && items.length > 0
        Layout.fillWidth: true
        spacing: 12

        RowLayout {
            Layout.fillWidth: true
            Text {
                text: eShelf.heading
                font.family: Theme.fontSans
                font.pixelSize: 18
                font.weight: Font.Black
                color: Theme.text
            }
            Item { Layout.fillWidth: true }
            Row {
                visible: cardList.contentWidth > cardList.width + 4
                spacing: 4
                GoldButton {
                    iconName: "chevron_left"
                    iconOnly: true
                    variant: "glass"
                    compact: true
                    enabledBtn: cardList.contentX > 2
                    onClicked: cardList.contentX = Math.max(0, cardList.contentX - 420)
                }
                GoldButton {
                    iconName: "chevron_right"
                    iconOnly: true
                    variant: "glass"
                    compact: true
                    enabledBtn: cardList.contentX < (cardList.contentWidth - cardList.width - 2)
                    onClicked: cardList.contentX = Math.min(Math.max(0, cardList.contentWidth - cardList.width), cardList.contentX + 420)
                }
            }
        }

        ListView {
            id: cardList
            Layout.fillWidth: true
            Layout.preferredHeight: 204
            orientation: ListView.Horizontal
            spacing: 14
            clip: true
            boundsBehavior: Flickable.StopAtBounds
            model: eShelf.items

            delegate: GlassPanel {
                width: 152
                height: 196
                panelRadius: 14
                elevation: cardMouse.containsMouse ? "tonal" : "flat"
                highlighted: cardMouse.containsMouse

                MouseArea {
                    id: cardMouse
                    anchors.fill: parent
                    hoverEnabled: true
                    acceptedButtons: Qt.LeftButton | Qt.RightButton
                    cursorShape: Qt.PointingHandCursor
                    onClicked: function(mouse) {
                        if (mouse.button === Qt.RightButton && eShelf.kind === "song") {
                            musicPage.openContextMenuFor(modelData, cardMouse);
                            return;
                        }
                        if (eShelf.kind === "song") {
                            if (eShelf.playAsRadio) {
                                controller.playSearchSong(modelData, "");
                            } else {
                                controller.playSong(modelData, eShelf.items, index, 0.0);
                            }
                        } else if (eShelf.kind === "mix") {
                            controller.openMixDetail(modelData);
                        } else if (eShelf.kind === "album") {
                            controller.openAlbum(modelData.id);
                        } else if (eShelf.kind === "playlist") {
                            controller.openCatalogPlaylist(modelData.id);
                        } else if (eShelf.kind === "artist") {
                            controller.openArtist(modelData.id);
                        }
                    }
                }

                ColumnLayout {
                    anchors.fill: parent
                    anchors.margins: 10
                    spacing: 8

                    Rectangle {
                        Layout.fillWidth: true
                        Layout.preferredHeight: 126
                        radius: eShelf.kind === "artist" ? 63 : 12
                        clip: true
                        color: Theme.glassStrong
                        border.width: 1
                        border.color: cardMouse.containsMouse ? Theme.borderGold : Theme.borderSoft

                        Rectangle {
                            anchors.fill: parent
                            visible: shelfCoverImg.status !== Image.Ready
                            gradient: Gradient {
                                GradientStop { position: 0.0; color: "#2A2110" }
                                GradientStop { position: 1.0; color: "#101219" }
                            }
                            AuroraIcon {
                                anchors.centerIn: parent
                                name: "music_note"
                                iconSize: 32
                                color: Theme.goldBright
                            }
                        }

                        Image {
                            id: shelfCoverImg
                            anchors.fill: parent
                            source: modelData.cover ? App.thumbSource(modelData.cover) : ""
                            fillMode: Image.PreserveAspectCrop
                            asynchronous: true
                        }

                        Rectangle {
                            visible: cardMouse.containsMouse && (eShelf.kind === "song" || eShelf.kind === "mix")
                            width: 34
                            height: 34
                            radius: 17
                            anchors.right: parent.right
                            anchors.bottom: parent.bottom
                            anchors.margins: 8
                            gradient: Gradient {
                                GradientStop { position: 0.0; color: Theme.ctaStart }
                                GradientStop { position: 1.0; color: Theme.ctaEnd }
                            }
                            AuroraIcon {
                                anchors.centerIn: parent
                                anchors.horizontalCenterOffset: 1
                                name: "play"
                                iconSize: 13
                                color: Theme.ctaInk
                            }
                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onClicked: {
                                    if (eShelf.kind === "mix" && modelData.songs && modelData.songs.length > 0) {
                                        controller.playSong(modelData.songs[0], modelData.songs, 0, 0.0);
                                    } else {
                                        controller.playSong(modelData, eShelf.items, index, 0.0);
                                    }
                                }
                            }
                        }
                    }

                    Text {
                        Layout.fillWidth: true
                        text: modelData.name || modelData.title || ""
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        font.weight: Font.Bold
                        color: Theme.text
                        elide: Text.ElideRight
                    }

                    Text {
                        Layout.fillWidth: true
                        text: modelData.artist || modelData.subtitle || modelData.language || ""
                        font.family: Theme.fontSans
                        font.pixelSize: 11
                        color: Theme.muted
                        elide: Text.ElideRight
                    }
                }
            }
        }
    }

    // Track Right-Click & "..." Context Menu
    Menu {
        id: trackMenu
        background: GlassPanel {
            strong: true
            accentRim: true
            panelRadius: 14
        }
        MenuItem {
            text: "Play Now (Taste Radio)"
            onTriggered: controller.playSearchSong(musicPage.contextSong, "")
        }
        MenuItem {
            text: "Play Next"
            onTriggered: controller.addToQueue(musicPage.contextSong, true)
        }
        MenuItem {
            text: "Add to Queue"
            onTriggered: controller.addToQueue(musicPage.contextSong, false)
        }
        MenuItem {
            text: "Start Song Radio"
            onTriggered: controller.startRadioFromSong(musicPage.contextSong)
        }
        MenuItem {
            text: "Save to Playlist..."
            onTriggered: {
                musicPage.playlistTargetSong = musicPage.contextSong;
                savePlaylistPopup.open();
            }
        }
        MenuItem {
            enabled: !!(musicPage.contextSong && musicPage.contextSong.primary_artist_id)
            text: "Go to Artist"
            onTriggered: controller.openArtist(musicPage.contextSong.primary_artist_id)
        }
        MenuItem {
            enabled: !!(musicPage.contextSong && musicPage.contextSong.album_id)
            text: "Go to Album"
            onTriggered: controller.openAlbum(musicPage.contextSong.album_id)
        }
        MenuItem {
            readonly property bool dl: !!(controller && musicPage.contextSong.id && controller.isSongDownloaded(musicPage.contextSong.id))
            text: dl ? "Remove Offline Download" : "Download for Offline"
            onTriggered: {
                if (dl) controller.removeOfflineSong(musicPage.contextSong.id);
                else controller.downloadSongOffline(musicPage.contextSong);
            }
        }
        MenuItem {
            text: "Download as MP3..."
            onTriggered: musicPage.openBatchFor([musicPage.contextSong], musicPage.contextSong.album_name || "")
        }
        MenuItem {
            text: "Mute Song in Radio"
            onTriggered: controller.blockEntity("song", musicPage.contextSong.id, musicPage.contextSong.name || "Track")
        }
        MenuItem {
            enabled: !!(musicPage.contextSong && musicPage.contextSong.primary_artist_id)
            text: "Mute Artist in Radio"
            onTriggered: controller.blockEntity("artist", musicPage.contextSong.primary_artist_id, musicPage.contextSong.artist || "Artist")
        }
    }

    Popup {
        id: savePlaylistPopup
        anchors.centerIn: parent
        width: 320
        height: Math.min(340, Math.max(150, (controller ? controller.playlists.length : 0) * 42 + 100))
        modal: true
        focus: true
        background: GlassPanel {
            strong: true
            accentRim: true
            panelRadius: 18
        }
        contentItem: ColumnLayout {
            spacing: 10
            Text {
                text: "Save \"" + (musicPage.playlistTargetSong.name || "Track") + "\" to Playlist"
                font.family: Theme.fontSans
                font.pixelSize: 13
                font.weight: Font.Bold
                color: Theme.goldBright
                elide: Text.ElideRight
                Layout.fillWidth: true
            }
            ListView {
                Layout.fillWidth: true
                Layout.fillHeight: true
                clip: true
                model: controller ? controller.playlists : []
                delegate: Rectangle {
                    width: ListView.view.width
                    height: 38
                    radius: 10
                    color: plAddHover.containsMouse ? Theme.glassHover : Theme.glass
                    Text {
                        anchors.verticalCenter: parent.verticalCenter
                        anchors.left: parent.left
                        anchors.leftMargin: 12
                        text: modelData.name || "Playlist"
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.text
                    }
                    MouseArea {
                        id: plAddHover
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: {
                            controller.addSongToPlaylist(modelData.id, musicPage.playlistTargetSong);
                            savePlaylistPopup.close();
                        }
                    }
                }
            }
            RowLayout {
                Layout.fillWidth: true
                GoldButton {
                    text: "+ New Playlist"
                    variant: "glass"
                    compact: true
                    onClicked: {
                        savePlaylistPopup.close();
                        musicPage.createPlaylistOpen = true;
                    }
                }
                Item { Layout.fillWidth: true }
                GoldButton {
                    text: "Close"
                    variant: "glass"
                    compact: true
                    onClicked: savePlaylistPopup.close()
                }
            }
        }
    }

    Popup {
        id: createPlaylistModal
        anchors.centerIn: parent
        width: 360
        height: 190
        modal: true
        focus: true
        onOpened: newPlNameField.forceActiveFocus()
        onClosed: musicPage.createPlaylistOpen = false
        background: GlassPanel {
            strong: true
            accentRim: true
            panelRadius: 18
        }
        contentItem: ColumnLayout {
            spacing: 10
            Text {
                text: "Create Personal Playlist"
                font.family: Theme.fontSans
                font.pixelSize: 15
                font.weight: Font.Black
                color: Theme.text
            }
            TextField {
                id: newPlNameField
                Layout.fillWidth: true
                placeholderText: "Playlist name..."
                color: Theme.text
                font.family: Theme.fontSans
                font.pixelSize: 13
                background: Rectangle {
                    radius: 10
                    color: Theme.glass
                    border.width: 1
                    border.color: Theme.borderGold
                }
            }
            TextField {
                id: newPlDescField
                Layout.fillWidth: true
                placeholderText: "Description (optional)..."
                color: Theme.text
                font.family: Theme.fontSans
                font.pixelSize: 12
                background: Rectangle {
                    radius: 10
                    color: Theme.glass
                    border.width: 1
                    border.color: Theme.borderSoft
                }
            }
            RowLayout {
                Layout.fillWidth: true
                Item { Layout.fillWidth: true }
                GoldButton {
                    text: "Cancel"
                    variant: "glass"
                    compact: true
                    onClicked: musicPage.createPlaylistOpen = false
                }
                GoldButton {
                    text: "Create"
                    variant: "gold"
                    compact: true
                    onClicked: {
                        if (newPlNameField.text.trim().length > 0) {
                            controller.createPlaylist(newPlNameField.text.trim(), newPlDescField.text.trim());
                            newPlNameField.text = "";
                            newPlDescField.text = "";
                            musicPage.createPlaylistOpen = false;
                        }
                    }
                }
            }
        }
    }

    ScrollView {
        id: musicScroll
        anchors.fill: parent
        contentWidth: availableWidth
        contentHeight: musicCol.implicitHeight + 28
        clip: true
        ScrollBar.vertical.policy: ScrollBar.AsNeeded

        ColumnLayout {
            id: musicCol
            width: Math.max(340, musicScroll.availableWidth - 48)
            x: 24
            spacing: 20

            Item { Layout.preferredHeight: 6 }

            // Clean borderless Studio Header (Underline Tabs + Search + Tune Taste + Refresh)
            Item {
                Layout.fillWidth: true
                Layout.preferredHeight: 46

                RowLayout {
                    id: studioHdrFlow
                    anchors.fill: parent
                    spacing: 14

                    GoldButton {
                        visible: !!(controller && controller.detailType)
                        text: "Back"
                        iconName: "arrow_left"
                        variant: "ghost"
                        compact: true
                        onClicked: controller.clearDetail()
                    }

                    Text {
                        visible: musicCol.width >= 980 || !(controller && controller.detailType)
                        text: "Music"
                        font.family: Theme.fontSans
                        font.pixelSize: 20
                        font.weight: Font.Black
                        color: Theme.text
                    }

                    Row {
                        spacing: 14
                        Layout.alignment: Qt.AlignVCenter
                        Repeater {
                            model: [
                                { idx: 0, label: "Home" },
                                { idx: 1, label: "Explore" },
                                { idx: 2, label: "Search" },
                                { idx: 3, label: "Library" },
                                { idx: 4, label: "Insights" }
                            ]
                            delegate: GoldButton {
                                text: modelData.label
                                variant: "tab"
                                selected: !!(controller && !controller.detailType && musicPage.activeTab === modelData.idx)
                                onClicked: {
                                    controller.clearDetail();
                                    musicPage.activeTab = modelData.idx;
                                    if (modelData.idx === 3) controller.loadLibrary();
                                    else if (modelData.idx === 4) controller.loadAnalytics(30);
                                }
                            }
                        }
                    }

                    Item { Layout.fillWidth: true }

                    Rectangle {
                        Layout.preferredWidth: Math.min(250, Math.max(160, musicCol.width * 0.22))
                        Layout.preferredHeight: 34
                        radius: 17
                        color: Theme.surfaceTonal
                        border.width: musicSearchInput.activeFocus ? 1 : 0
                        border.color: Theme.borderGold

                        RowLayout {
                            anchors.fill: parent
                            anchors.leftMargin: 12
                            anchors.rightMargin: 8
                            spacing: 6

                            AuroraIcon {
                                name: "search"
                                iconSize: 13
                                color: Theme.muted
                                Layout.preferredWidth: 13
                                Layout.preferredHeight: 13
                            }

                            TextField {
                                id: musicSearchInput
                                Layout.fillWidth: true
                                placeholderText: "Search songs, artists..."
                                color: Theme.text
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                background: Item {}
                                onAccepted: {
                                    if (text.trim().length > 0) {
                                        controller.clearDetail();
                                        musicPage.activeTab = 2;
                                        controller.search(text.trim(), true);
                                    }
                                }
                            }

                            Item {
                                visible: musicSearchInput.text.length > 0
                                implicitWidth: 18
                                implicitHeight: 18
                                Layout.preferredWidth: 18
                                Layout.preferredHeight: 18
                                AuroraIcon {
                                    anchors.centerIn: parent
                                    name: "close"
                                    iconSize: 11
                                    color: Theme.muted
                                }
                                MouseArea {
                                    anchors.fill: parent
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: {
                                        musicSearchInput.text = "";
                                        controller.clearSearch();
                                    }
                                }
                            }
                        }
                    }

                    GoldButton {
                        iconName: "sparkles"
                        text: musicCol.width >= 1060 ? "Tune Taste" : ""
                        iconOnly: musicCol.width < 1060
                        variant: "ghost"
                        compact: true
                        onClicked: controller.openOnboardingDialog(false)
                    }

                    GoldButton {
                        iconName: "refresh"
                        iconOnly: true
                        variant: "ghost"
                        compact: true
                        onClicked: {
                            controller.loadHome(true);
                            controller.loadLibrary();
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

            // DETAIL SUB-VIEW (Album / Artist / Playlist / User Playlist / Daily Mix)
            ColumnLayout {
                visible: !!(controller && controller.detailType)
                Layout.fillWidth: true
                spacing: 18

                BusyIndicator {
                    visible: controller && controller.detailLoading
                    running: visible
                    Layout.alignment: Qt.AlignHCenter
                }

                GlassPanel {
                    visible: controller && !controller.detailLoading && !!(controller.detailData && controller.detailData.name)
                    Layout.fillWidth: true
                    Layout.preferredHeight: 176
                    panelRadius: 22
                    strong: true
                    accentRim: true

                    RowLayout {
                        anchors.fill: parent
                        anchors.margins: 20
                        spacing: 20

                        Rectangle {
                            implicitWidth: 136
                            implicitHeight: 136
                            Layout.preferredWidth: 136
                            Layout.preferredHeight: 136
                            radius: (controller && controller.detailType === "artist") ? 68 : 16
                            clip: true
                            color: Theme.glassStrong
                            border.width: 1
                            border.color: Theme.borderGold
                            Image {
                                anchors.fill: parent
                                source: (controller && controller.detailData.cover) ? App.thumbSource(controller.detailData.cover) : ""
                                fillMode: Image.PreserveAspectCrop
                                asynchronous: true
                            }
                        }

                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 6

                            Text {
                                text: (controller ? controller.detailType : "").replace("_", " ").toUpperCase()
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                font.weight: Font.Bold
                                font.letterSpacing: 1.0
                                color: Theme.goldBright
                            }

                            Text {
                                Layout.fillWidth: true
                                text: controller && controller.detailData.name ? controller.detailData.name : ""
                                font.family: Theme.fontSans
                                font.pixelSize: 24
                                font.weight: Font.Black
                                color: Theme.text
                                elide: Text.ElideRight
                            }

                            Text {
                                Layout.fillWidth: true
                                text: {
                                    var d = controller ? controller.detailData : {};
                                    if (d.subtitle) return d.subtitle;
                                    if (d.description) return d.description;
                                    if (d.fan_count) return d.fan_count + " listeners";
                                    if (d.year) return String(d.year) + (d.language ? " \u2022 " + d.language : "");
                                    return d.language || "";
                                }
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                color: Theme.textSub
                                elide: Text.ElideRight
                            }

                            RowLayout {
                                spacing: 10
                                GoldButton {
                                    readonly property var tracks: {
                                        var d = controller ? controller.detailData : {};
                                        return (controller && controller.detailType === "artist") ? (d.top_songs || []) : (d.songs || []);
                                    }
                                    enabledBtn: tracks.length > 0
                                    text: "Play All"
                                    iconName: "play"
                                    variant: "gold"
                                    compact: true
                                    onClicked: {
                                        if (tracks.length > 0) controller.playSong(tracks[0], tracks, 0, 0.0);
                                    }
                                }
                                GoldButton {
                                    readonly property var tracks: {
                                        var d = controller ? controller.detailData : {};
                                        return (controller && controller.detailType === "artist") ? (d.top_songs || []) : (d.songs || []);
                                    }
                                    visible: tracks.length > 0
                                    text: "Download MP3"
                                    iconName: "download"
                                    variant: "glass"
                                    compact: true
                                    onClicked: musicPage.openBatchFor(tracks, (controller && controller.detailData && (controller.detailData.name || controller.detailData.title)) || "")
                                }
                                GoldButton {
                                    readonly property var tracks: {
                                        var d = controller ? controller.detailData : {};
                                        return (controller && controller.detailType === "artist") ? (d.top_songs || []) : (d.songs || []);
                                    }
                                    visible: tracks.length > 1
                                    text: musicPage.selectionMode ? "Done Selecting" : "Select"
                                    variant: musicPage.selectionMode ? "gold" : "ghost"
                                    compact: true
                                    onClicked: {
                                        if (musicPage.selectionMode) musicPage.exitSelection();
                                        else musicPage.enterSelection(tracks, (controller && controller.detailData && (controller.detailData.name || controller.detailData.title)) || "");
                                    }
                                }
                                GoldButton {
                                    visible: controller && controller.detailType === "artist"
                                    text: (controller && controller.detailData.is_following) ? "Following" : "Follow"
                                    iconName: (controller && controller.detailData.is_following) ? "check" : "plus"
                                    variant: (controller && controller.detailData.is_following) ? "gold" : "glass"
                                    compact: true
                                    onClicked: controller.toggleFollowArtist(controller.detailData.id, controller.detailData.name, controller.detailData.cover || "")
                                }
                                GoldButton {
                                    visible: controller && controller.detailType === "user_playlist"
                                    text: "Delete Playlist"
                                    variant: "danger"
                                    compact: true
                                    onClicked: controller.deletePlaylist(controller.detailData.id)
                                }
                            }
                        }
                    }
                }

                VirtualSongList {
                    id: detailSongsList
                    readonly property var detailSongs: {
                        var d = controller ? controller.detailData : {};
                        return (controller && controller.detailType === "artist") ? (d.top_songs || []) : (d.songs || []);
                    }
                    songModel: detailSongs
                    maxListHeight: Math.max(360, musicScroll.height - 260)
                    showRemoveFromPlaylist: controller && controller.detailType === "user_playlist"
                    playlistIdForRemove: controller && controller.detailData ? (controller.detailData.id || 0) : 0
                    collectionLabel: (controller && controller.detailData && (controller.detailData.name || controller.detailData.title)) || ""
                }

                EntityShelf {
                    visible: controller && controller.detailType === "artist"
                    heading: "Top Albums"
                    kind: "album"
                    items: (controller && controller.detailData.top_albums) ? controller.detailData.top_albums : []
                }
            }

            // TAB 0: HOME
            ColumnLayout {
                visible: controller && !controller.detailType && musicPage.activeTab === 0
                Layout.fillWidth: true
                spacing: 22

                // Calm borderless greeting strip (lifts Jump Back In & Daily Mixes above the fold)
                RowLayout {
                    Layout.fillWidth: true
                    spacing: 16

                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 3
                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 8
                            EqBarsIndicator {
                                visible: !!(controller && controller.playing)
                                active: !!(controller && controller.playing)
                                barWidth: 3
                                barHeight: 15
                                barSpacing: 2.5
                                barColor: Theme.goldBright
                            }
                            Text {
                                Layout.fillWidth: true
                                text: (controller && controller.homeData.greeting) ? controller.homeData.greeting : "Aurora Music"
                                font.family: Theme.fontSans
                                font.pixelSize: 22
                                font.weight: Font.Black
                                color: Theme.text
                                elide: Text.ElideRight
                            }
                        }
                        Text {
                            text: controller && controller.hasTrack
                                  ? ((controller.playing ? "Playing now: " : "Ready: ") + controller.currentTrack.name + " \u2014 " + controller.currentTrack.artist)
                                  : "320kbps AAC \u2022 10-band EQ \u2022 synced lyrics"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: Theme.muted
                            elide: Text.ElideRight
                            Layout.fillWidth: true
                        }
                    }

                    GoldButton {
                        visible: controller && controller.hasTrack
                        text: controller && controller.playing ? "Open Stage" : "Resume"
                        iconName: "play"
                        variant: "gold"
                        compact: true
                        onClicked: {
                            if (!controller.playing) controller.togglePlayPause();
                            else controller.expandedStage = true;
                        }
                    }

                    GoldButton {
                        visible: controller && !controller.hasTrack && controller.homeData.trending && controller.homeData.trending.length > 0
                        text: "Play Trending"
                        iconName: "play"
                        variant: "gold"
                        compact: true
                        onClicked: controller.playSong(controller.homeData.trending[0], controller.homeData.trending, 0, 0.0)
                    }
                }

                EntityShelf {
                    heading: "Jump Back In"
                    kind: "song"
                    playAsRadio: true
                    items: (controller && controller.homeData.jump_back_in) ? controller.homeData.jump_back_in : []
                }

                EntityShelf {
                    heading: "Daily Mixes For You"
                    kind: "mix"
                    items: (controller && controller.homeData.daily_mixes) ? controller.homeData.daily_mixes : []
                }

                ColumnLayout {
                    readonly property var trendingList: (controller && controller.homeData.trending) ? controller.homeData.trending : []
                    visible: trendingList.length > 0
                    Layout.fillWidth: true
                    spacing: 8
                    Text {
                        text: "Trending Songs"
                        font.family: Theme.fontSans
                        font.pixelSize: 18
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Repeater {
                        model: parent.trendingList.slice(0, 10)
                        delegate: SongRow {
                            Layout.fillWidth: true
                            song: modelData
                            playAsRadio: true
                            radioLabel: modelData.name || "Trending"
                            rowIndex: index
                        }
                    }
                }

                EntityShelf {
                    heading: "Top Charts"
                    kind: "playlist"
                    items: (controller && controller.homeData.charts) ? controller.homeData.charts : []
                }

                EntityShelf {
                    heading: "Featured Playlists"
                    kind: "playlist"
                    items: (controller && controller.homeData.playlists) ? controller.homeData.playlists : []
                }

                EntityShelf {
                    heading: "New Albums"
                    kind: "album"
                    items: (controller && controller.homeData.albums) ? controller.homeData.albums : []
                }
            }

            // TAB 1: EXPLORE MOODS & EDITORIAL
            ColumnLayout {
                visible: controller && !controller.detailType && musicPage.activeTab === 1
                Layout.fillWidth: true
                spacing: 20

                Text {
                    text: "Explore by Vibe & Language"
                    font.family: Theme.fontSans
                    font.pixelSize: 20
                    font.weight: Font.Black
                    color: Theme.text
                }

                Flow {
                    Layout.fillWidth: true
                    spacing: 12
                    Repeater {
                        model: [
                            { title: "Lo-Fi Chill", sub: "Study & late night", q: "lofi chill acoustic" },
                            { title: "Workout Energy", sub: "High-BPM anthems", q: "workout gym hits" },
                            { title: "Malayalam Hits", sub: "Trending Mollywood", q: "malayalam latest hits" },
                            { title: "Hindi Romantic", sub: "Timeless melodies", q: "hindi romantic best" },
                            { title: "Tamil Mass Beats", sub: "Kollywood chartbusters", q: "tamil super hits" },
                            { title: "90s Gold Nostalgia", sub: "Classic retro gold", q: "90s hindi evergreen" },
                            { title: "Indie India", sub: "Acoustic & fresh voices", q: "indie india acoustic" },
                            { title: "Instrumental", sub: "Pure piano & guitar", q: "instrumental piano relaxing" }
                        ]
                        delegate: GlassPanel {
                            width: Math.max(190, (musicCol.width - 36) / 4)
                            height: 78
                            panelRadius: 16
                            highlighted: moodHover.containsMouse
                            accentRim: moodHover.containsMouse
                            MouseArea {
                                id: moodHover
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: musicPage.runMoodQuery(modelData.title, modelData.q)
                            }
                            ColumnLayout {
                                anchors.fill: parent
                                anchors.margins: 14
                                spacing: 2
                                Text {
                                    text: modelData.title
                                    font.family: Theme.fontSans
                                    font.pixelSize: 14
                                    font.weight: Font.Bold
                                    color: moodHover.containsMouse ? Theme.goldBright : Theme.text
                                }
                                Text {
                                    text: modelData.sub
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    color: Theme.muted
                                }
                            }
                        }
                    }
                }

                EntityShelf {
                    heading: "Curated Charts"
                    kind: "playlist"
                    items: (controller && controller.homeData.charts) ? controller.homeData.charts : []
                }

                EntityShelf {
                    heading: "Editorial Playlists"
                    kind: "playlist"
                    items: (controller && controller.homeData.playlists) ? controller.homeData.playlists : []
                }
            }

            // TAB 2: SEARCH
            ColumnLayout {
                visible: controller && !controller.detailType && musicPage.activeTab === 2
                Layout.fillWidth: true
                spacing: 18

                RowLayout {
                    visible: controller && controller.searchHistory.length > 0
                    Layout.fillWidth: true
                    spacing: 8
                    Text {
                        text: "RECENT SEARCHES"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        color: Theme.goldBright
                    }
                    Flow {
                        Layout.fillWidth: true
                        spacing: 6
                        Repeater {
                            model: controller ? controller.searchHistory : []
                            delegate: Rectangle {
                                height: 28
                                width: Math.min(260, sChipRow.implicitWidth + 18)
                                radius: 14
                                clip: true
                                color: Theme.glass
                                border.width: 1
                                border.color: Theme.borderSoft
                                Row {
                                    id: sChipRow
                                    anchors.centerIn: parent
                                    spacing: 6
                                    Text {
                                        text: modelData
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        color: Theme.textSub
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: {
                                                musicSearchInput.text = modelData;
                                                controller.search(modelData, false);
                                            }
                                        }
                                    }
                                    Item {
                                        width: 14
                                        height: 14
                                        AuroraIcon {
                                            anchors.centerIn: parent
                                            name: "close"
                                            iconSize: 10
                                            color: Theme.muted
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: controller.deleteSearchHistoryQuery(modelData)
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                BusyIndicator {
                    visible: controller && controller.searchLoading
                    running: visible
                    Layout.alignment: Qt.AlignHCenter
                }

                Text {
                    visible: controller && !controller.searchLoading && !controller.searchQuery
                    text: "Type any song, artist, album or film soundtrack in the search bar above."
                    font.family: Theme.fontSans
                    font.pixelSize: 13
                    color: Theme.muted
                }

                ColumnLayout {
                    readonly property var srSongs: (controller && controller.searchResults.songs) ? controller.searchResults.songs : []
                    visible: srSongs.length > 0
                    Layout.fillWidth: true
                    spacing: 8
                    RowLayout {
                        Layout.fillWidth: true
                        Text {
                            text: "Songs \u2022 Taste Radio"
                            font.family: Theme.fontSans
                            font.pixelSize: 17
                            font.weight: Font.Black
                            color: Theme.text
                        }
                        Item { Layout.fillWidth: true }
                        GoldButton {
                            visible: parent.parent.srSongs.length > 0
                            text: "Download MP3"
                            iconName: "download"
                            variant: "glass"
                            compact: true
                            onClicked: musicPage.openBatchFor(parent.parent.srSongs, musicSearchInput.text.trim() ? ("Search - " + musicSearchInput.text.trim()) : "Search Results")
                        }
                        GoldButton {
                            visible: parent.parent.srSongs.length > 1
                            text: musicPage.selectionMode ? "Done" : "Select"
                            variant: musicPage.selectionMode ? "gold" : "ghost"
                            compact: true
                            onClicked: {
                                if (musicPage.selectionMode) musicPage.exitSelection();
                                else musicPage.enterSelection(parent.parent.srSongs, musicSearchInput.text.trim() ? ("Search - " + musicSearchInput.text.trim()) : "Search Results");
                            }
                        }
                        GoldButton {
                            visible: parent.parent.srSongs.length > 1
                            text: "Play All Results"
                            variant: "glass"
                            compact: true
                            onClicked: controller.playSong(parent.parent.srSongs[0], parent.parent.srSongs, 0, 0.0)
                        }
                    }
                    VirtualSongList {
                        songModel: parent.srSongs
                        playAsRadio: true
                        radioLabel: musicSearchInput.text.trim()
                        collectionLabel: musicSearchInput.text.trim() ? ("Search - " + musicSearchInput.text.trim()) : "Search Results"
                        maxListHeight: 440
                    }
                }

                EntityShelf {
                    heading: "Artists"
                    kind: "artist"
                    items: (controller && controller.searchResults.artists) ? controller.searchResults.artists : []
                }

                EntityShelf {
                    heading: "Albums"
                    kind: "album"
                    items: (controller && controller.searchResults.albums) ? controller.searchResults.albums : []
                }

                EntityShelf {
                    heading: "Playlists"
                    kind: "playlist"
                    items: (controller && controller.searchResults.playlists) ? controller.searchResults.playlists : []
                }
            }

            // TAB 3: LIBRARY
            ColumnLayout {
                visible: controller && !controller.detailType && musicPage.activeTab === 3
                Layout.fillWidth: true
                spacing: 16

                Item {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 38

                    RowLayout {
                        anchors.fill: parent
                        spacing: 16

                        Repeater {
                            model: [
                                { idx: 0, label: "Playlists (" + (controller ? controller.playlists.length : 0) + ")" },
                                { idx: 1, label: "Liked (" + (controller ? controller.likes.length : 0) + ")" },
                                { idx: 2, label: "History (" + (controller ? controller.history.length : 0) + ")" },
                                { idx: 3, label: "Offline (" + (controller ? controller.offlineCount : 0) + ")" },
                                { idx: 4, label: "Following (" + (controller ? controller.following.length : 0) + ")" },
                                { idx: 5, label: "Muted (" + (controller ? controller.blocked.length : 0) + ")" }
                            ]
                            delegate: GoldButton {
                                text: modelData.label
                                variant: "tab"
                                selected: musicPage.libraryFilter === modelData.idx
                                onClicked: musicPage.libraryFilter = modelData.idx
                            }
                        }

                        Item { Layout.fillWidth: true }

                        GoldButton {
                            text: "Import Spotify / Bulk"
                            iconName: "download"
                            variant: "glass"
                            compact: true
                            onClicked: musicPage.openMp3StudioRequested("spotify")
                        }
                        GoldButton {
                            text: "New Playlist"
                            iconName: "plus"
                            variant: "gold"
                            compact: true
                            onClicked: musicPage.createPlaylistOpen = true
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

                // 0: User Playlists
                Flow {
                    visible: musicPage.libraryFilter === 0
                    Layout.fillWidth: true
                    spacing: 14
                    Repeater {
                        model: controller ? controller.playlists : []
                        delegate: GlassPanel {
                            width: 196
                            height: 210
                            panelRadius: 16
                            highlighted: uplHover.containsMouse
                            accentRim: uplHover.containsMouse
                            MouseArea {
                                id: uplHover
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: controller.openUserPlaylist(modelData.id)
                            }
                            ColumnLayout {
                                anchors.fill: parent
                                anchors.margins: 12
                                spacing: 8
                                Rectangle {
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 136
                                    radius: 12
                                    clip: true
                                    color: Theme.glassStrong
                                    Image {
                                        anchors.fill: parent
                                        source: modelData.cover ? App.thumbSource(modelData.cover) : ""
                                        fillMode: Image.PreserveAspectCrop
                                        asynchronous: true
                                    }
                                    AuroraIcon {
                                        visible: !modelData.cover
                                        anchors.centerIn: parent
                                        name: "music_note"
                                        iconSize: 34
                                        color: Theme.goldBright
                                    }
                                }
                                Text {
                                    Layout.fillWidth: true
                                    text: modelData.name || "Playlist"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 13
                                    font.weight: Font.Bold
                                    color: Theme.text
                                    elide: Text.ElideRight
                                }
                                Text {
                                    text: (modelData.song_count || 0) + " songs"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    color: Theme.muted
                                }
                            }
                        }
                    }
                }

                // 1: Liked Songs
                ColumnLayout {
                    visible: musicPage.libraryFilter === 1
                    Layout.fillWidth: true
                    spacing: 8
                    RowLayout {
                        visible: controller && controller.likes.length > 0
                        Layout.fillWidth: true
                        spacing: 8
                        Item { Layout.fillWidth: true }
                        GoldButton {
                            text: "Download All MP3"
                            iconName: "download"
                            variant: "glass"
                            compact: true
                            onClicked: musicPage.openBatchFor(controller.likes, "Liked Songs")
                        }
                        GoldButton {
                            visible: controller && controller.likes.length > 1
                            text: musicPage.selectionMode ? "Done" : "Select"
                            variant: musicPage.selectionMode ? "gold" : "ghost"
                            compact: true
                            onClicked: {
                                if (musicPage.selectionMode) musicPage.exitSelection();
                                else musicPage.enterSelection(controller.likes, "Liked Songs");
                            }
                        }
                    }
                    VirtualSongList {
                        id: libLikedList
                        visible: count > 0
                        songModel: controller ? controller.likes : []
                        collectionLabel: "Liked Songs"
                        maxListHeight: Math.max(380, musicScroll.height - 230)
                    }
                }

                // 2: History
                ColumnLayout {
                    visible: musicPage.libraryFilter === 2
                    Layout.fillWidth: true
                    spacing: 8
                    RowLayout {
                        visible: controller && controller.history.length > 0
                        Layout.fillWidth: true
                        spacing: 8
                        Item { Layout.fillWidth: true }
                        GoldButton {
                            text: "Download All MP3"
                            iconName: "download"
                            variant: "glass"
                            compact: true
                            onClicked: musicPage.openBatchFor(controller.history, "Listening History")
                        }
                        GoldButton {
                            visible: controller && controller.history.length > 1
                            text: musicPage.selectionMode ? "Done" : "Select"
                            variant: musicPage.selectionMode ? "gold" : "ghost"
                            compact: true
                            onClicked: {
                                if (musicPage.selectionMode) musicPage.exitSelection();
                                else musicPage.enterSelection(controller.history, "Listening History");
                            }
                        }
                    }
                    VirtualSongList {
                        id: libHistoryList
                        visible: count > 0
                        songModel: controller ? controller.history : []
                        collectionLabel: "Listening History"
                        maxListHeight: Math.max(380, musicScroll.height - 230)
                    }
                }

                // 3: Offline Cached Music
                ColumnLayout {
                    visible: musicPage.libraryFilter === 3
                    Layout.fillWidth: true
                    spacing: 8
                    RowLayout {
                        visible: controller && controller.offlineTracks.length > 0
                        Layout.fillWidth: true
                        spacing: 8
                        Text {
                            text: "Export cached tracks as tagged MP3s (including USB / Car Stereo mode)."
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: Theme.muted
                            Layout.fillWidth: true
                            elide: Text.ElideRight
                        }
                        GoldButton {
                            text: "Export All MP3"
                            iconName: "download"
                            variant: "glass"
                            compact: true
                            onClicked: musicPage.openBatchFor(controller.offlineTracks, "Offline Music")
                        }
                        GoldButton {
                            visible: controller && controller.offlineTracks.length > 1
                            text: musicPage.selectionMode ? "Done" : "Select"
                            variant: musicPage.selectionMode ? "gold" : "ghost"
                            compact: true
                            onClicked: {
                                if (musicPage.selectionMode) musicPage.exitSelection();
                                else musicPage.enterSelection(controller.offlineTracks, "Offline Music");
                            }
                        }
                    }
                    Text {
                        visible: !controller || controller.offlineTracks.length === 0
                        text: "No offline cached tracks yet. Right-click or click ••• on any track to save it offline."
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        color: Theme.muted
                    }
                    VirtualSongList {
                        id: libOfflineList
                        songModel: controller ? controller.offlineTracks : []
                        collectionLabel: "Offline Music"
                        maxListHeight: Math.max(380, musicScroll.height - 230)
                    }
                }

                // 4: Following Artists
                Flow {
                    visible: musicPage.libraryFilter === 4
                    Layout.fillWidth: true
                    spacing: 12
                    Repeater {
                        model: controller ? controller.following : []
                        delegate: GlassPanel {
                            width: 170
                            height: 184
                            panelRadius: 16
                            highlighted: fHover.containsMouse
                            MouseArea {
                                id: fHover
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: controller.openArtist(modelData.artist_id)
                            }
                            ColumnLayout {
                                anchors.fill: parent
                                anchors.margins: 12
                                spacing: 8
                                Rectangle {
                                    Layout.alignment: Qt.AlignHCenter
                                    implicitWidth: 112
                                    implicitHeight: 112
                                    Layout.preferredWidth: 112
                                    Layout.preferredHeight: 112
                                    radius: 56
                                    clip: true
                                    color: Theme.glassStrong
                                    Image {
                                        anchors.fill: parent
                                        source: modelData.image_url ? App.thumbSource(modelData.image_url) : ""
                                        fillMode: Image.PreserveAspectCrop
                                        asynchronous: true
                                    }
                                }
                                Text {
                                    Layout.fillWidth: true
                                    horizontalAlignment: Text.AlignHCenter
                                    text: modelData.artist_name || ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: Theme.text
                                    elide: Text.ElideRight
                                }
                            }
                        }
                    }
                }

                // 5: Blocked Items
                ColumnLayout {
                    visible: musicPage.libraryFilter === 5
                    Layout.fillWidth: true
                    spacing: 8
                    Repeater {
                        model: controller ? controller.blocked : []
                        delegate: GlassPanel {
                            Layout.fillWidth: true
                            Layout.preferredHeight: 50
                            panelRadius: 12
                            lightweight: true
                            RowLayout {
                                anchors.fill: parent
                                anchors.leftMargin: 14
                                anchors.rightMargin: 14
                                Text {
                                    text: (modelData.entity_type || "").toUpperCase()
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                }
                                Text {
                                    Layout.fillWidth: true
                                    text: modelData.label || modelData.entity_id || ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 13
                                    color: Theme.text
                                }
                                GoldButton {
                                    text: "Unmute"
                                    variant: "glass"
                                    compact: true
                                    onClicked: controller.unblockEntity(modelData.entity_type, modelData.entity_id)
                                }
                            }
                        }
                    }
                }
            }

            // TAB 4: INSIGHTS & ANALYTICS
            ColumnLayout {
                visible: controller && !controller.detailType && musicPage.activeTab === 4
                Layout.fillWidth: true
                spacing: 18

                RowLayout {
                    Layout.fillWidth: true
                    Text {
                        text: "Listening Insights"
                        font.family: Theme.fontSans
                        font.pixelSize: 20
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Item { Layout.fillWidth: true }
                    Repeater {
                        model: [7, 30, 90]
                        delegate: GoldButton {
                            text: modelData + "d"
                            variant: "glass"
                            compact: true
                            onClicked: controller.loadAnalytics(modelData)
                        }
                    }
                }

                GridLayout {
                    Layout.fillWidth: true
                    columns: 4
                    columnSpacing: 14
                    rowSpacing: 14

                    Repeater {
                        model: [
                            { label: "Total Plays", val: controller && controller.analytics.total_plays ? controller.analytics.total_plays : 0 },
                            { label: "Completed", val: controller && controller.analytics.total_completed ? controller.analytics.total_completed : 0 },
                            { label: "Liked Songs", val: controller && controller.analytics.total_likes ? controller.analytics.total_likes : 0 },
                            { label: "Minutes Listened", val: controller && controller.analytics.listening_minutes ? controller.analytics.listening_minutes : 0 }
                        ]
                        delegate: GlassPanel {
                            Layout.fillWidth: true
                            Layout.preferredHeight: 88
                            panelRadius: 16
                            strong: true
                            ColumnLayout {
                                anchors.fill: parent
                                anchors.margins: 14
                                spacing: 4
                                Text {
                                    text: modelData.label.toUpperCase()
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.muted
                                }
                                Text {
                                    text: String(modelData.val)
                                    font.family: Theme.fontSans
                                    font.pixelSize: 24
                                    font.weight: Font.Black
                                    color: Theme.goldBright
                                }
                            }
                        }
                    }
                }

                GlassPanel {
                    Layout.fillWidth: true
                    Layout.preferredHeight: Math.max(120, ((controller && controller.analytics.top_artists) ? controller.analytics.top_artists.length : 1) * 34 + 62)
                    panelRadius: 18
                    strong: true
                    ColumnLayout {
                        anchors.fill: parent
                        anchors.margins: 16
                        spacing: 8
                        Text {
                            text: "Top Artists"
                            font.family: Theme.fontSans
                            font.pixelSize: 15
                            font.weight: Font.Bold
                            color: Theme.text
                        }
                        Repeater {
                            model: (controller && controller.analytics.top_artists) ? controller.analytics.top_artists : []
                            delegate: RowLayout {
                                Layout.fillWidth: true
                                Text {
                                    text: modelData.name || ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 13
                                    color: Theme.textSub
                                    Layout.preferredWidth: 180
                                    elide: Text.ElideRight
                                }
                                Rectangle {
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 8
                                    radius: 4
                                    color: Theme.borderSoft
                                    Rectangle {
                                        readonly property int topMax: (controller && controller.analytics.top_artists && controller.analytics.top_artists.length > 0) ? Math.max(1, controller.analytics.top_artists[0].count || 1) : 1
                                        width: parent.width * Math.min(1.0, (modelData.count || 0) / topMax)
                                        height: parent.height
                                        radius: 4
                                        color: Theme.gold
                                    }
                                }
                                Text {
                                    text: String(modelData.count || 0) + " plays"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    color: Theme.muted
                                    Layout.preferredWidth: 70
                                    horizontalAlignment: Text.AlignRight
                                }
                            }
                        }
                    }
                }
            }

            Item { Layout.preferredHeight: 24 }
        }
    }

    SmoothScrollBehavior {
        id: musicSmooth
        target: musicScroll.contentItem
    }

    // Floating Multi-Select Batch MP3 Action Bar
    GlassPanel {
        visible: musicPage.selectionMode
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.bottom: parent.bottom
        anchors.bottomMargin: 18
        width: Math.min(parent.width - 40, selBarRow.implicitWidth + 28)
        height: 52
        panelRadius: 26
        strong: true
        accentRim: true
        elevation: "floating"
        z: 40

        RowLayout {
            id: selBarRow
            anchors.centerIn: parent
            spacing: 10

            Text {
                text: musicPage.selectedSongsCount + " selected"
                font.family: Theme.fontSans
                font.pixelSize: 13
                font.weight: Font.Bold
                color: Theme.text
            }
            GoldButton {
                text: "Select All"
                variant: "ghost"
                compact: true
                onClicked: musicPage.selectAllInSelection()
            }
            GoldButton {
                visible: musicPage.selectedSongsCount > 0
                text: "Clear"
                variant: "ghost"
                compact: true
                onClicked: {
                    musicPage.selectedSongsMap = ({});
                    musicPage.selectedSongsCount = 0;
                }
            }
            GoldButton {
                text: musicPage.selectedSongsCount > 0
                      ? ("Download " + musicPage.selectedSongsCount + " MP3" + (musicPage.selectedSongsCount === 1 ? "" : "s"))
                      : "Download MP3s"
                iconName: "download"
                variant: "gold"
                enabledBtn: musicPage.selectedSongsCount > 0
                compact: true
                onClicked: {
                    var picked = musicPage.selectedSongList();
                    var coll = musicPage._selectionCollectionName;
                    musicPage.exitSelection();
                    musicPage.openBatchFor(picked, coll);
                }
            }
            GoldButton {
                iconName: "close"
                iconOnly: true
                variant: "ghost"
                compact: true
                onClicked: musicPage.exitSelection()
            }
        }
    }

    TasteOnboardingDialog {}
}
