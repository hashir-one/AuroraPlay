import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

Item {
    id: modal
    signal closeRequested()
    signal titleSelected(var titleObj)
    signal browseAllRequested(string query)
    signal commandTriggered(string cmdId)

    visible: false
    anchors.fill: parent
    z: Theme.layerModal

    property real modalScale: 0.95
    property real modalOpacity: 0.0
    property int highlightedIndex: 0

    readonly property string rawInput: searchField.text.trim()
    readonly property bool commandOnly: rawInput.startsWith(">")
    readonly property string cleanQuery: commandOnly ? rawInput.slice(1).trim() : rawInput

    readonly property var allCommands: {
        var list = [
            { id: "party", title: "Join Watch Party by Code or Link...", icon: "users", hint: "Party" },
            { id: "nav_home", title: "Go to Home", icon: "panel_open", hint: "Nav" },
            { id: "nav_movies", title: "Browse Movies", icon: "grid", hint: "Nav" },
            { id: "nav_series", title: "Browse TV Series", icon: "list", hint: "Nav" },
            { id: "nav_livetv", title: "Open Live TV", icon: "radio", hint: "Nav" },
            { id: "nav_music", title: "Open Aurora Music Studio", icon: "music_note", hint: "Nav" },
            { id: "nav_mp3studio", title: "Open MP3 Studio / Import Spotify", icon: "download", hint: "Studio" },
            { id: "nav_mylist", title: "Open My List", icon: "star", hint: "Nav" },
            { id: "nav_downloads", title: "Open Saved Downloads", icon: "download", hint: "Nav" },
            { id: "nav_settings", title: "Open Settings & Preferences", icon: "settings", hint: "Nav" },
            { id: "toggle_theme", title: Theme.dark ? "Switch Theme to Pearl Ivory (Light)" : "Switch Theme to Smoked Obsidian (Dark)", icon: Theme.dark ? "sun" : "moon", hint: "Theme" },
            { id: "toggle_zen", title: "Toggle Zen Mode (Hide Sidebar)", icon: "fullscreen", hint: "Shift+F" },
            { id: "sync_catalog", title: "Sync Catalog from Server", icon: "refresh", hint: "Action" },
            { id: "shortcuts", title: "Show Keyboard Shortcuts", icon: "keyboard", hint: "?" }
        ];
        if (App.music && App.music.hasTrack) {
            list.push({ id: "toggle_bass", title: App.music.deepBassActive ? "Turn Off Aurora Deep Bass" : "Enable Aurora Deep Bass", icon: "waveform", hint: "B" });
        }
        return list;
    }

    readonly property var filteredCommands: {
        var q = cleanQuery.toLowerCase();
        var src = allCommands;
        if (q === "") return commandOnly ? src : src.slice(0, 6);
        var out = [];
        for (var i = 0; i < src.length; ++i) {
            var t = src[i].title.toLowerCase();
            var h = src[i].hint.toLowerCase();
            if (t.indexOf(q) >= 0 || h.indexOf(q) >= 0) {
                out.push(src[i]);
            }
        }
        return commandOnly ? out : out.slice(0, 3);
    }

    readonly property var visibleTitles: commandOnly ? [] : (App.quickSearchItems || [])
    readonly property int combinedCount: visibleTitles.length + filteredCommands.length

    function openModal() {
        searchTimer.stop();
        highlightedIndex = 0;
        App.clearQuickSearch();
        visible = true;
        modalScale = 0.95;
        modalOpacity = 0.0;
        openAnim.restart();
        searchField.text = "";
        searchField.forceActiveFocus();
    }

    function closeModal() {
        searchTimer.stop();
        highlightedIndex = 0;
        visible = false;
        App.clearQuickSearch();
        modal.closeRequested();
    }

    function selectTitleItem(item) {
        if (!item || !item.id) return;
        var picked = {
            id: Number(item.id),
            title: String(item.title || ""),
            media_type: String(item.media_type || ""),
            card_image: String(item.card_image || "")
        };
        closeModal();
        modal.titleSelected(picked);
    }

    function runCommand(cmdId) {
        closeModal();
        modal.commandTriggered(cmdId);
    }

    function activateCurrentOrBrowse() {
        var tLen = visibleTitles.length;
        var cLen = filteredCommands.length;
        if (highlightedIndex >= 0 && highlightedIndex < tLen) {
            selectTitleItem(visibleTitles[highlightedIndex]);
            return;
        }
        if (highlightedIndex >= tLen && highlightedIndex < tLen + cLen) {
            runCommand(filteredCommands[highlightedIndex - tLen].id);
            return;
        }
        if (!commandOnly && rawInput.length > 0) {
            var q = rawInput;
            closeModal();
            modal.browseAllRequested(q);
        }
    }

    function moveHighlight(delta) {
        if (combinedCount <= 0) {
            highlightedIndex = -1;
            return;
        }
        highlightedIndex = Math.max(0, Math.min(combinedCount - 1, highlightedIndex + delta));
    }

    Keys.onEscapePressed: closeModal()
    Keys.onReturnPressed: activateCurrentOrBrowse()
    Keys.onEnterPressed: activateCurrentOrBrowse()
    Keys.onDownPressed: moveHighlight(1)
    Keys.onUpPressed: moveHighlight(-1)

    ParallelAnimation {
        id: openAnim
        NumberAnimation { target: modal; property: "modalOpacity"; to: 1.0; duration: 150; easing.type: Easing.OutCubic }
        NumberAnimation { target: modal; property: "modalScale"; to: 1.0; duration: 185; easing.type: Easing.OutBack }
    }

    Rectangle {
        anchors.fill: parent
        opacity: modal.modalOpacity
        color: Theme.dark ? Qt.rgba(0, 0, 0, 0.72) : Qt.rgba(0.07, 0.09, 0.16, 0.30)

        MouseArea {
            anchors.fill: parent
            onClicked: modal.closeModal()
        }
    }

    GlassPanel {
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.top: parent.top
        anchors.topMargin: 76
        width: Math.min(620, parent.width - 44)
        height: Math.min(parent.height - 116, Math.max(160, col.implicitHeight + 16))
        panelRadius: 20
        elevation: "floating"
        accentRim: true
        scale: modal.modalScale
        opacity: modal.modalOpacity

        MouseArea { anchors.fill: parent }

        ColumnLayout {
            id: col
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 8
            spacing: 0

            // Input Strip
            RowLayout {
                Layout.fillWidth: true
                Layout.preferredHeight: 50
                Layout.leftMargin: 10
                Layout.rightMargin: 10
                spacing: 10

                AuroraIcon {
                    name: "search"
                    iconSize: 17
                    color: Theme.goldBright
                    Layout.preferredWidth: 17
                    Layout.preferredHeight: 17
                }

                TextField {
                    id: searchField
                    Layout.fillWidth: true
                    placeholderText: "Search titles or type > for commands..."
                    font.family: Theme.fontSans
                    font.pixelSize: 15
                    color: Theme.text
                    placeholderTextColor: Theme.muted
                    background: Item {}
                    selectByMouse: true
                    Keys.onEscapePressed: modal.closeModal()
                    Keys.onDownPressed: modal.moveHighlight(1)
                    Keys.onUpPressed: modal.moveHighlight(-1)
                    Keys.onReturnPressed: modal.activateCurrentOrBrowse()
                    Keys.onEnterPressed: modal.activateCurrentOrBrowse()
                    onTextChanged: {
                        modal.highlightedIndex = 0;
                        if (modal.commandOnly || text.trim().length === 0) {
                            searchTimer.stop();
                            App.clearQuickSearch();
                        } else {
                            searchTimer.restart();
                        }
                    }
                }

                GoldButton {
                    visible: searchField.text.length > 0
                    iconName: "close"
                    iconOnly: true
                    variant: "ghost"
                    compact: true
                    onClicked: {
                        searchField.text = "";
                        searchField.forceActiveFocus();
                    }
                }

                Rectangle {
                    implicitWidth: escLbl.implicitWidth + 14
                    implicitHeight: 22
                    Layout.preferredWidth: implicitWidth
                    Layout.preferredHeight: 22
                    radius: 6
                    color: Theme.surfaceTonal
                    Text {
                        id: escLbl
                        anchors.centerIn: parent
                        text: "Esc"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        color: Theme.muted
                    }
                    MouseArea {
                        anchors.fill: parent
                        cursorShape: Qt.PointingHandCursor
                        onClicked: modal.closeModal()
                    }
                }
            }

            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: 1
                color: Theme.dividerSubtle
            }

            // Scrollable Results + Commands Body
            ScrollView {
                Layout.fillWidth: true
                Layout.preferredHeight: Math.min(410, innerCol.implicitHeight + 16)
                clip: true
                contentWidth: availableWidth
                ScrollBar.vertical.policy: ScrollBar.AsNeeded

                ColumnLayout {
                    id: innerCol
                    width: parent.width
                    spacing: 4

                    // TITLES SECTION
                    Text {
                        visible: modal.visibleTitles.length > 0
                        Layout.leftMargin: 12
                        Layout.topMargin: 8
                        text: "TITLES"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        font.letterSpacing: 1.0
                        color: Theme.muted
                    }

                    Repeater {
                        model: modal.visibleTitles.slice(0, 6)
                        delegate: Rectangle {
                            readonly property bool activeRow: modal.highlightedIndex === index || tMouse.containsMouse
                            Layout.fillWidth: true
                            Layout.leftMargin: 4
                            Layout.rightMargin: 4
                            Layout.preferredHeight: 54
                            radius: 11
                            color: activeRow ? Theme.surfaceTonalActive : "transparent"

                            RowLayout {
                                anchors.fill: parent
                                anchors.leftMargin: 8
                                anchors.rightMargin: 10
                                spacing: 10

                                Rectangle {
                                    Layout.preferredWidth: 30
                                    Layout.preferredHeight: 40
                                    radius: 6
                                    color: Theme.dark ? "#171821" : "#E6E1D6"
                                    clip: true
                                    Image {
                                        anchors.fill: parent
                                        source: App.thumbSource(modelData.card_image || "")
                                        fillMode: Image.PreserveAspectCrop
                                        asynchronous: true
                                        sourceSize.width: 96
                                        sourceSize.height: 144
                                    }
                                }

                                Column {
                                    Layout.fillWidth: true
                                    spacing: 1
                                    Text {
                                        width: parent.width
                                        text: modelData.title || ""
                                        font.family: Theme.fontSans
                                        font.pixelSize: 13
                                        font.weight: Font.Bold
                                        color: Theme.text
                                        elide: Text.ElideRight
                                    }
                                    Text {
                                        width: parent.width
                                        text: (modelData.media_type === "series" ? "TV Series" : "Movie") +
                                              (modelData.year > 0 ? " \u2022 " + modelData.year : "") +
                                              (modelData.best_quality_label ? " \u2022 " + modelData.best_quality_label : "")
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        color: Theme.muted
                                        elide: Text.ElideRight
                                    }
                                }

                                Text {
                                    visible: activeRow
                                    text: "Open"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                }
                            }

                            MouseArea {
                                id: tMouse
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: modal.selectTitleItem(modelData)
                            }
                        }
                    }

                    // Loading / Empty feedback for typed title queries
                    Text {
                        visible: !modal.commandOnly && modal.cleanQuery.length > 0 && modal.visibleTitles.length === 0
                        Layout.leftMargin: 12
                        Layout.topMargin: 8
                        Layout.bottomMargin: 4
                        text: App.quickSearchLoading ? "Searching AuroraPlay catalog..." : ("No title matches for \"" + modal.cleanQuery + "\"")
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: App.quickSearchLoading ? Theme.goldBright : Theme.muted
                    }

                    Rectangle {
                        visible: modal.visibleTitles.length > 0 && modal.filteredCommands.length > 0
                        Layout.fillWidth: true
                        Layout.leftMargin: 12
                        Layout.rightMargin: 12
                        Layout.topMargin: 6
                        Layout.bottomMargin: 2
                        Layout.preferredHeight: 1
                        color: Theme.dividerSubtle
                    }

                    // COMMANDS & QUICK ACTIONS SECTION
                    Text {
                        visible: modal.filteredCommands.length > 0
                        Layout.leftMargin: 12
                        Layout.topMargin: 8
                        text: "COMMANDS & QUICK ACTIONS"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        font.letterSpacing: 1.0
                        color: Theme.goldBright
                    }

                    Repeater {
                        model: modal.filteredCommands
                        delegate: Rectangle {
                            readonly property int globalIdx: Math.min(6, modal.visibleTitles.length) + index
                            readonly property bool activeRow: modal.highlightedIndex === globalIdx || cMouse.containsMouse
                            Layout.fillWidth: true
                            Layout.leftMargin: 4
                            Layout.rightMargin: 4
                            Layout.preferredHeight: 40
                            radius: 10
                            color: activeRow ? Theme.surfaceTonalActive : "transparent"

                            Rectangle {
                                visible: activeRow
                                width: 3
                                height: 18
                                radius: 2
                                anchors.left: parent.left
                                anchors.leftMargin: 2
                                anchors.verticalCenter: parent.verticalCenter
                                color: Theme.gold
                            }

                            RowLayout {
                                anchors.fill: parent
                                anchors.leftMargin: 12
                                anchors.rightMargin: 10
                                spacing: 10

                                AuroraIcon {
                                    name: modelData.icon
                                    iconSize: 15
                                    color: activeRow ? Theme.goldBright : Theme.textSub
                                    Layout.preferredWidth: 15
                                    Layout.preferredHeight: 15
                                }

                                Text {
                                    Layout.fillWidth: true
                                    text: modelData.title
                                    font.family: Theme.fontSans
                                    font.pixelSize: 13
                                    font.weight: activeRow ? Font.Bold : Font.Medium
                                    color: Theme.text
                                    elide: Text.ElideRight
                                }

                                Text {
                                    text: activeRow ? "Enter" : modelData.hint
                                    font.family: Theme.fontMono
                                    font.pixelSize: 10
                                    font.weight: Font.Bold
                                    color: activeRow ? Theme.goldBright : Theme.muted
                                }
                            }

                            MouseArea {
                                id: cMouse
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: modal.runCommand(modelData.id)
                            }
                        }
                    }

                    Item { Layout.preferredHeight: 6 }
                }
            }

            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: 1
                color: Theme.dividerSubtle
            }

            // Footer Hint Bar
            RowLayout {
                Layout.fillWidth: true
                Layout.preferredHeight: 34
                Layout.leftMargin: 12
                Layout.rightMargin: 10
                spacing: 14

                Text {
                    text: "\u2191\u2193 Navigate    Enter Run    > Commands    Esc Close"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    color: Theme.muted
                    Layout.fillWidth: true
                    elide: Text.ElideRight
                }

                GoldButton {
                    visible: !modal.commandOnly && modal.cleanQuery.length > 0 && App.quickSearchTotal > 0
                    text: "Open Grid (" + App.quickSearchTotal + ")"
                    variant: "ghost"
                    compact: true
                    onClicked: {
                        var q = modal.cleanQuery;
                        modal.closeModal();
                        modal.browseAllRequested(q);
                    }
                }
            }
        }
    }

    Timer {
        id: searchTimer
        interval: 210
        onTriggered: {
            var q = modal.cleanQuery;
            if (!modal.commandOnly && q.length > 0) {
                App.quickSearch(q, 12);
            } else {
                App.clearQuickSearch();
            }
        }
    }
}
