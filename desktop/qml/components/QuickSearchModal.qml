import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

Item {
    id: modal
    signal closeRequested()
    signal titleSelected(var titleObj)
    signal browseAllRequested(string query)

    visible: false
    anchors.fill: parent
    z: 90

    property real modalScale: 0.94
    property real modalOpacity: 0.0
    property int highlightedIndex: -1

    readonly property int listTargetHeight: {
        var n = App.quickSearchItems.length;
        if (n <= 0) return 0;
        return Math.min(334, n * 64 - 6);
    }

    function openModal() {
        searchTimer.stop();
        highlightedIndex = -1;
        searchList.contentY = 0;
        App.clearQuickSearch();
        visible = true;
        modalScale = 0.94;
        modalOpacity = 0.0;
        openAnim.restart();
        searchField.text = "";
        searchField.forceActiveFocus();
    }

    function closeModal() {
        searchTimer.stop();
        highlightedIndex = -1;
        visible = false;
        App.clearQuickSearch();
        modal.closeRequested();
    }

    function selectTitleItem(item) {
        if (!item || !item.id) return;
        // Snapshot plain JS fields before closeModal() clears App.quickSearchItems synchronously
        var picked = {
            id: Number(item.id),
            title: String(item.title || ""),
            media_type: String(item.media_type || ""),
            card_image: String(item.card_image || "")
        };
        closeModal();
        modal.titleSelected(picked);
    }

    function activateCurrentOrBrowse() {
        var items = App.quickSearchItems;
        if (highlightedIndex >= 0 && highlightedIndex < items.length) {
            selectTitleItem(items[highlightedIndex]);
            return;
        }
        var q = searchField.text.trim();
        if (q.length > 0 && items.length > 0 && App.quickSearchTotal <= items.length) {
            selectTitleItem(items[0]);
            return;
        }
        if (q.length > 0) {
            var query = q;
            closeModal();
            modal.browseAllRequested(query);
        }
    }

    Keys.onEscapePressed: closeModal()
    Keys.onReturnPressed: activateCurrentOrBrowse()
    Keys.onEnterPressed: activateCurrentOrBrowse()
    Keys.onDownPressed: {
        if (App.quickSearchItems.length > 0) {
            modal.highlightedIndex = Math.min(App.quickSearchItems.length - 1, modal.highlightedIndex + 1);
            searchList.positionViewAtIndex(modal.highlightedIndex, ListView.Contain);
        }
    }
    Keys.onUpPressed: {
        if (App.quickSearchItems.length > 0) {
            modal.highlightedIndex = Math.max(-1, modal.highlightedIndex - 1);
            if (modal.highlightedIndex >= 0) {
                searchList.positionViewAtIndex(modal.highlightedIndex, ListView.Contain);
            }
        }
    }

    ParallelAnimation {
        id: openAnim
        NumberAnimation { target: modal; property: "modalOpacity"; to: 1.0; duration: 160; easing.type: Easing.OutCubic }
        NumberAnimation { target: modal; property: "modalScale"; to: 1.0; duration: 190; easing.type: Easing.OutBack }
    }

    Rectangle {
        anchors.fill: parent
        opacity: modal.modalOpacity
        color: Theme.dark ? Qt.rgba(0, 0, 0, 0.74) : Qt.rgba(0.07, 0.09, 0.16, 0.36)

        MouseArea {
            anchors.fill: parent
            onClicked: modal.closeModal()
        }
    }

    GlassPanel {
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.top: parent.top
        anchors.topMargin: 76
        width: Math.min(660, parent.width - 44)
        height: Math.min(parent.height - 120, Math.max(150, col.implicitHeight + 28))
        panelRadius: 20
        strong: true
        accentRim: true
        scale: modal.modalScale
        opacity: modal.modalOpacity

        MouseArea { anchors.fill: parent }

        // High-contrast frosted surface backing so library artwork behind doesn't obscure search results
        Rectangle {
            anchors.fill: parent
            anchors.margins: 1
            radius: 19
            color: Theme.dark ? Qt.rgba(0.06, 0.07, 0.11, 0.93) : Qt.rgba(0.99, 0.98, 0.95, 0.95)
        }

        ColumnLayout {
            id: col
            anchors.fill: parent
            anchors.margins: 16
            spacing: 12

            RowLayout {
                Layout.fillWidth: true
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
                    placeholderText: "Search movies, series, 4K titles..."
                    font.family: Theme.fontSans
                    font.pixelSize: 15
                    color: Theme.text
                    placeholderTextColor: Theme.muted
                    background: Item {}
                    selectByMouse: true
                    Keys.onEscapePressed: modal.closeModal()
                    Keys.onDownPressed: {
                        if (App.quickSearchItems.length > 0) {
                            modal.highlightedIndex = Math.min(App.quickSearchItems.length - 1, modal.highlightedIndex + 1);
                            searchList.positionViewAtIndex(modal.highlightedIndex, ListView.Contain);
                        }
                    }
                    Keys.onUpPressed: {
                        if (App.quickSearchItems.length > 0) {
                            modal.highlightedIndex = Math.max(-1, modal.highlightedIndex - 1);
                            if (modal.highlightedIndex >= 0) {
                                searchList.positionViewAtIndex(modal.highlightedIndex, ListView.Contain);
                            }
                        }
                    }
                    Keys.onReturnPressed: modal.activateCurrentOrBrowse()
                    Keys.onEnterPressed: modal.activateCurrentOrBrowse()
                    onTextChanged: {
                        modal.highlightedIndex = -1;
                        if (text.trim().length === 0) {
                            searchTimer.stop();
                            App.clearQuickSearch();
                        } else {
                            searchTimer.restart();
                        }
                    }
                }

                GoldButton {
                    visible: searchField.text.length > 0
                    text: "Clear"
                    variant: "glass"
                    compact: true
                    onClicked: {
                        searchField.text = "";
                        searchField.forceActiveFocus();
                    }
                }

                GoldButton {
                    text: "Esc"
                    variant: "glass"
                    compact: true
                    onClicked: modal.closeModal()
                }
            }

            Rectangle {
                Layout.fillWidth: true
                implicitHeight: 1
                Layout.preferredHeight: 1
                color: Theme.borderSoft
            }

            // Status banner when idle / loading / empty results
            Item {
                visible: App.quickSearchItems.length === 0
                Layout.fillWidth: true
                Layout.preferredHeight: 54

                Text {
                    anchors.centerIn: parent
                    text: {
                        var q = searchField.text.trim();
                        if (q.length === 0) return "Type a title name to search instantly \u2022 Press Enter to browse catalog";
                        if (App.quickSearchLoading) return "Searching AuroraPlay catalog...";
                        return "No matches found for \"" + q + "\"";
                    }
                    font.family: Theme.fontSans
                    font.pixelSize: 13
                    color: App.quickSearchLoading ? Theme.goldBright : Theme.muted
                    elide: Text.ElideRight
                    width: parent.width - 12
                    horizontalAlignment: Text.AlignHCenter
                }
            }

            ListView {
                id: searchList
                visible: App.quickSearchItems.length > 0
                Layout.fillWidth: true
                Layout.preferredHeight: modal.listTargetHeight
                clip: true
                spacing: 6
                cacheBuffer: 420
                boundsBehavior: Flickable.StopAtBounds
                model: App.quickSearchItems
                Keys.onEscapePressed: modal.closeModal()

                ScrollBar.vertical: ScrollBar {
                    policy: ScrollBar.AsNeeded
                    width: 6
                }

                SmoothScrollBehavior {
                    id: qsSmooth
                    anchors.fill: parent
                    target: searchList
                    wheelStepPx: 145
                }

                delegate: Rectangle {
                    id: rowCard
                    readonly property bool activeRow: modal.highlightedIndex === index || (!qsSmooth.scrolling && !searchList.moving && resMouse.containsMouse)
                    width: ListView.view.width - 8
                    height: 58
                    radius: 12
                    color: activeRow ? Theme.glassHover : Theme.glass
                    border.width: 1
                    border.color: activeRow ? Theme.borderGold : Theme.borderSoft

                    RowLayout {
                        anchors.fill: parent
                        anchors.margins: 8
                        spacing: 10

                        Rectangle {
                            implicitWidth: 34
                            implicitHeight: 44
                            Layout.preferredWidth: 34
                            Layout.preferredHeight: 44
                            radius: 7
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
                            spacing: 2

                            Text {
                                width: parent.width
                                text: modelData.title || ""
                                font.family: Theme.fontSans
                                font.pixelSize: 14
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
                                font.pixelSize: 12
                                color: Theme.muted
                                elide: Text.ElideRight
                            }
                        }

                        Row {
                            spacing: 4
                            Text {
                                anchors.verticalCenter: parent.verticalCenter
                                text: "Open"
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                font.weight: Font.Bold
                                color: Theme.goldBright
                            }
                            AuroraIcon {
                                anchors.verticalCenter: parent.verticalCenter
                                name: "arrow_right"
                                iconSize: 12
                                color: Theme.goldBright
                            }
                        }
                    }

                    MouseArea {
                        id: resMouse
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: modal.selectTitleItem(modelData)
                    }
                }
            }

            // Footer: jump into full Catalog view with this search query
            RowLayout {
                visible: searchField.text.trim().length > 0 && App.quickSearchTotal > 0
                Layout.fillWidth: true

                Text {
                    text: App.quickSearchLoading
                          ? "Updating..."
                          : (App.quickSearchTotal + (App.quickSearchTotal === 1 ? " match found" : " matches found"))
                    font.family: Theme.fontMono
                    font.pixelSize: 11
                    color: Theme.muted
                }

                Item { Layout.fillWidth: true }

                GoldButton {
                    text: "Open Full Grid"
                    iconName: "arrow_right"
                    variant: "glass"
                    compact: true
                    onClicked: {
                        var q = searchField.text.trim();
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
            var q = searchField.text.trim();
            if (q.length > 0) {
                App.quickSearch(q, 24);
            } else {
                App.clearQuickSearch();
            }
        }
    }
}
