import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Item {
    id: catalogPage
    property string activeType: "" // "" | "movie" | "series" | "mylist"
    property string activeGenre: ""
    property string searchQuery: ""
    property bool _suppressSearchSignal: false
    signal openTitle(var titleObj)

    function applyFilters(mediaType, genre, query) {
        debouncedSearch.stop();
        activeType = mediaType || "";
        activeGenre = genre || "";
        _suppressSearchSignal = true;
        searchQuery = query || "";
        if (catSearchField.text !== searchQuery) {
            catSearchField.text = searchQuery;
        }
        _suppressSearchSignal = false;
        grid.contentY = 0;
        reload();
    }

    function reload() {
        debouncedSearch.stop();
        if (activeType === "mylist") return;
        App.searchCatalog(searchQuery, activeType, activeGenre, 60, 0, false);
    }

    function playQuick(item) {
        if (!item) return;
        if (!App.playTitleQuick(item)) {
            catalogPage.openTitle(item);
        }
    }

    readonly property var displayList: {
        if (activeType !== "mylist") {
            return App.catalogItems;
        }
        var q = searchQuery.trim().toLowerCase();
        var list = App.myList || [];
        if (q === "") return list;
        var out = [];
        for (var i = 0; i < list.length; ++i) {
            var t = String(list[i].title || "").toLowerCase();
            if (t.indexOf(q) >= 0) out.push(list[i]);
        }
        return out;
    }

    ColumnLayout {
        anchors.fill: parent
        anchors.margins: 22
        spacing: 14

        GlassPanel {
            Layout.fillWidth: true
            Layout.preferredHeight: filterCol.implicitHeight + 22
            panelRadius: 18
            strong: true
            accentRim: true

            ColumnLayout {
                id: filterCol
                anchors.fill: parent
                anchors.margins: 12
                spacing: 8

                // Unified compact desktop header (Title + Segmented Type Pills + Inline Search)
                Flow {
                    Layout.fillWidth: true
                    spacing: 10

                    Row {
                        height: 36
                        spacing: 8

                        Text {
                            anchors.verticalCenter: parent.verticalCenter
                            text: catalogPage.activeType === "movie" ? "Movies Library"
                                  : (catalogPage.activeType === "series" ? "TV Series"
                                     : (catalogPage.activeType === "mylist" ? "My List"
                                        : (catalogPage.activeGenre !== "" ? catalogPage.activeGenre : "Explore Catalog")))
                            font.family: Theme.fontSans
                            font.pixelSize: 20
                            font.weight: Font.Black
                            color: Theme.text
                        }

                        Rectangle {
                            anchors.verticalCenter: parent.verticalCenter
                            height: 22
                            width: cntLbl.implicitWidth + 14
                            radius: 11
                            color: Theme.glass
                            border.width: 1
                            border.color: Theme.borderSoft
                            Text {
                                id: cntLbl
                                anchors.centerIn: parent
                                text: catalogPage.activeType === "mylist"
                                      ? (catalogPage.displayList.length + " saved")
                                      : (App.catalogLoading ? "syncing..." : (App.catalogTotal + ""))
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                font.weight: Font.Bold
                                color: App.catalogLoading ? Theme.goldBright : Theme.muted
                            }
                        }
                    }

                    // Inline Segmented Type Pills
                    Row {
                        height: 36
                        spacing: 6
                        Repeater {
                            model: [
                                { id: "", lbl: "All" },
                                { id: "movie", lbl: "Movies" },
                                { id: "series", lbl: "TV Series" },
                                { id: "mylist", lbl: "My List" }
                            ]
                            delegate: GoldButton {
                                anchors.verticalCenter: parent.verticalCenter
                                text: modelData.lbl
                                variant: catalogPage.activeType === modelData.id ? "gold" : "glass"
                                compact: true
                                onClicked: {
                                    catalogPage.activeType = modelData.id;
                                    grid.contentY = 0;
                                    catalogPage.reload();
                                }
                            }
                        }
                    }

                    // Search field with built-in Clear button
                    Item {
                        width: filterCol.width < 880 ? Math.min(340, filterCol.width) : Math.max(210, Math.min(300, filterCol.width - 540))
                        height: 36

                        TextField {
                            id: catSearchField
                            anchors.fill: parent
                            placeholderText: catalogPage.activeType === "mylist" ? "Filter saved titles..." : "Search titles in catalog..."
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            color: Theme.text
                            placeholderTextColor: Theme.muted
                            selectByMouse: true
                            leftPadding: 12
                            rightPadding: catClearBtn.visible ? 36 : 12
                            background: Rectangle {
                                radius: 12
                                color: Theme.glass
                                border.width: 1
                                border.color: catSearchField.activeFocus ? Theme.borderGold : Theme.border
                            }
                            onTextChanged: {
                                if (catalogPage._suppressSearchSignal) return;
                                catalogPage.searchQuery = text;
                                if (catalogPage.activeType !== "mylist") {
                                    debouncedSearch.restart();
                                }
                            }
                            onAccepted: {
                                if (catalogPage.activeType !== "mylist") {
                                    grid.contentY = 0;
                                    catalogPage.reload();
                                }
                            }
                        }

                        GoldButton {
                            id: catClearBtn
                            visible: catSearchField.text.length > 0
                            anchors.right: parent.right
                            anchors.rightMargin: 6
                            anchors.verticalCenter: parent.verticalCenter
                            iconName: "close"
                            iconOnly: true
                            variant: "glass"
                            compact: true
                            onClicked: {
                                catSearchField.text = "";
                                if (catalogPage.activeType !== "mylist") {
                                    grid.contentY = 0;
                                    catalogPage.reload();
                                }
                            }
                        }
                    }

                    GoldButton {
                        visible: catalogPage.activeGenre !== "" || catalogPage.searchQuery.trim() !== ""
                        text: "Reset Filters"
                        variant: "glass"
                        compact: true
                        onClicked: catalogPage.applyFilters("", "", "")
                    }
                }

                Rectangle {
                    visible: catalogPage.activeType !== "mylist" && App.genres.length > 0
                    Layout.fillWidth: true
                    implicitHeight: 1
                    Layout.preferredHeight: 1
                    color: Theme.borderSoft
                }

                // Inline scrollable Genre strip
                RowLayout {
                    visible: catalogPage.activeType !== "mylist" && App.genres.length > 0
                    Layout.fillWidth: true
                    spacing: 6

                    GoldButton {
                        iconName: "chevron_left"
                        iconOnly: true
                        variant: "glass"
                        compact: true
                        visible: genreBar.contentWidth > genreBar.width
                        onClicked: genreBar.contentX = Math.max(0, genreBar.contentX - 180)
                    }

                    Flickable {
                        id: genreBar
                        Layout.fillWidth: true
                        Layout.preferredHeight: 32
                        contentWidth: genreRow.implicitWidth
                        clip: true
                        boundsBehavior: Flickable.StopAtBounds

                        Row {
                            id: genreRow
                            spacing: 6

                            GoldButton {
                                text: "All Genres"
                                variant: catalogPage.activeGenre === "" ? "gold" : "glass"
                                compact: true
                                onClicked: {
                                    catalogPage.activeGenre = "";
                                    grid.contentY = 0;
                                    catalogPage.reload();
                                }
                            }

                            Repeater {
                                model: App.genres
                                delegate: GoldButton {
                                    text: modelData
                                    variant: catalogPage.activeGenre === modelData ? "gold" : "glass"
                                    compact: true
                                    onClicked: {
                                        catalogPage.activeGenre = (catalogPage.activeGenre === modelData) ? "" : modelData;
                                        grid.contentY = 0;
                                        catalogPage.reload();
                                    }
                                }
                            }
                        }
                    }

                    GoldButton {
                        iconName: "chevron_right"
                        iconOnly: true
                        variant: "glass"
                        compact: true
                        visible: genreBar.contentWidth > genreBar.width
                        onClicked: genreBar.contentX = Math.min(Math.max(0, genreBar.contentWidth - genreBar.width), genreBar.contentX + 180)
                    }
                }
            }
        }

        // Responsive Grid + Empty state wrapper
        Item {
            Layout.fillWidth: true
            Layout.fillHeight: true

            GridView {
                id: grid
                anchors.fill: parent
                clip: true
                cacheBuffer: 720
                boundsBehavior: Flickable.StopAtBounds
                readonly property int columnsCount: Math.max(1, Math.floor((width - 10) / 196))
                cellWidth: Math.max(176, Math.floor((width - 10) / columnsCount))
                readonly property real cardTargetWidth: Math.max(168, Math.min(226, cellWidth - 14))
                cellHeight: Math.round(cardTargetWidth * 1.355) + 88
                model: catalogPage.displayList

                ScrollBar.vertical: ScrollBar {
                    policy: ScrollBar.AsNeeded
                    width: 8
                }

                SmoothScrollBehavior {
                    id: catSmooth
                    anchors.fill: parent
                    target: grid
                }

                delegate: Item {
                    width: grid.cellWidth
                    height: grid.cellHeight

                    PosterCard {
                        anchors.horizontalCenter: parent.horizontalCenter
                        cardWidth: grid.cardTargetWidth
                        hoverEnabled: !grid.moving && !catSmooth.scrolling
                        itemData: modelData
                        onOpenDetail: function(t) { catalogPage.openTitle(t); }
                        onQuickPlay: function(t) { catalogPage.playQuick(t); }
                    }
                }

                footer: Item {
                    width: grid.width
                    height: (catalogPage.activeType !== "mylist" && App.catalogItems.length < App.catalogTotal) ? 68 : 12
                    GoldButton {
                        visible: catalogPage.activeType !== "mylist" && App.catalogItems.length < App.catalogTotal
                        anchors.centerIn: parent
                        text: App.catalogLoading ? "Loading more..." : "Load More Titles (" + App.catalogItems.length + " / " + App.catalogTotal + ")"
                        variant: "glass"
                        onClicked: App.searchCatalog(catalogPage.searchQuery, catalogPage.activeType, catalogPage.activeGenre, 60, App.catalogItems.length, true)
                    }
                }
            }

            // Empty / No-Match Feedback Card
            GlassPanel {
                visible: !App.catalogLoading && catalogPage.displayList.length === 0
                anchors.centerIn: parent
                width: Math.min(440, parent.width - 32)
                height: emptyCol.implicitHeight + 38
                panelRadius: 20
                strong: true
                accentRim: true

                Column {
                    id: emptyCol
                    anchors.fill: parent
                    anchors.margins: 19
                    spacing: 10

                    Text {
                        width: parent.width
                        horizontalAlignment: Text.AlignHCenter
                        text: catalogPage.activeType === "mylist" ? "No Saved Titles Match" : "No Catalog Matches"
                        font.family: Theme.fontSans
                        font.pixelSize: 17
                        font.weight: Font.Bold
                        color: Theme.text
                    }

                    Text {
                        width: parent.width
                        horizontalAlignment: Text.AlignHCenter
                        wrapMode: Text.WordWrap
                        text: catalogPage.searchQuery.trim() !== ""
                              ? "No titles matched \"" + catalogPage.searchQuery.trim() + "\" under the active filters."
                              : "Try clearing filters or syncing new items from your Telegram channel."
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        color: Theme.muted
                    }

                    GoldButton {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: "Show All Titles"
                        onClicked: catalogPage.applyFilters("", "", "")
                    }
                }
            }

            // Floating Back-to-Top button when scrolled deep
            GoldButton {
                visible: grid.contentY > 420
                anchors.right: parent.right
                anchors.bottom: parent.bottom
                anchors.rightMargin: 18
                anchors.bottomMargin: 14
                text: "Top"
                iconName: "arrow_up"
                compact: true
                variant: "gold"
                onClicked: grid.contentY = 0
            }
        }
    }

    Timer {
        id: debouncedSearch
        interval: 240
        onTriggered: {
            grid.contentY = 0;
            catalogPage.reload();
        }
    }
}
