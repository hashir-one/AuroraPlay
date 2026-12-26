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
    property string sortMode: "recent" // "recent" | "rating" | "year" | "alpha"
    property bool filtersOpen: false
    property bool _suppressSearchSignal: false
    signal openTitle(var titleObj)

    function cycleDensity() {
        if (Theme.cardDensity === "compact") Theme.cardDensity = "standard";
        else if (Theme.cardDensity === "standard") Theme.cardDensity = "cozy";
        else Theme.cardDensity = "compact";
    }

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
        var baseList = [];
        if (activeType !== "mylist") {
            baseList = (App.catalogItems || []).slice();
        } else {
            var q = searchQuery.trim().toLowerCase();
            var list = App.myList || [];
            if (q === "") baseList = list.slice();
            else {
                for (var i = 0; i < list.length; ++i) {
                    var t = String(list[i].title || "").toLowerCase();
                    if (t.indexOf(q) >= 0) baseList.push(list[i]);
                }
            }
        }
        if (sortMode === "rating") {
            baseList.sort(function(a, b) { return Number(b.rating || 0) - Number(a.rating || 0); });
        } else if (sortMode === "year") {
            baseList.sort(function(a, b) { return Number(b.year || 0) - Number(a.year || 0); });
        } else if (sortMode === "alpha") {
            baseList.sort(function(a, b) { return String(a.title || "").localeCompare(String(b.title || "")); });
        }
        return baseList;
    }

    ColumnLayout {
        anchors.fill: parent
        anchors.leftMargin: 26
        anchors.rightMargin: 26
        anchors.topMargin: 12
        anchors.bottomMargin: 10
        spacing: 14

        // Slim 48px Borderless Header Bar (Underline Tabs + Search + Filters Popover + Density)
        Item {
            Layout.fillWidth: true
            Layout.preferredHeight: 46

            RowLayout {
                anchors.fill: parent
                spacing: 16

                Row {
                    spacing: 8
                    Layout.alignment: Qt.AlignVCenter
                    Text {
                        text: catalogPage.activeType === "movie" ? "Movies"
                              : (catalogPage.activeType === "series" ? "TV Series"
                                 : (catalogPage.activeType === "mylist" ? "My List" : "Catalog"))
                        font.family: Theme.fontSans
                        font.pixelSize: 20
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        anchors.baseline: parent.children[0].baseline
                        text: catalogPage.activeType === "mylist"
                              ? String(catalogPage.displayList.length)
                              : (App.catalogLoading ? "\u2026" : String(App.catalogTotal))
                        font.family: Theme.fontMono
                        font.pixelSize: 11
                        color: App.catalogLoading ? Theme.goldBright : Theme.muted
                    }
                }

                // Underline Tab Strip
                Row {
                    spacing: 14
                    Layout.alignment: Qt.AlignVCenter
                    Repeater {
                        model: [
                            { id: "", lbl: "All" },
                            { id: "movie", lbl: "Movies" },
                            { id: "series", lbl: "TV Series" },
                            { id: "mylist", lbl: "My List" }
                        ]
                        delegate: GoldButton {
                            text: modelData.lbl
                            variant: "tab"
                            selected: catalogPage.activeType === modelData.id
                            onClicked: {
                                catalogPage.activeType = modelData.id;
                                grid.contentY = 0;
                                catalogPage.reload();
                            }
                        }
                    }
                }

                Item { Layout.fillWidth: true }

                // Compact Borderless Search Field
                Item {
                    Layout.preferredWidth: Math.min(230, Math.max(150, catalogPage.width * 0.21))
                    Layout.preferredHeight: 34

                    TextField {
                        id: catSearchField
                        anchors.fill: parent
                        placeholderText: "Filter titles..."
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.text
                        placeholderTextColor: Theme.muted
                        selectByMouse: true
                        leftPadding: 12
                        rightPadding: catClearBtn.visible ? 30 : 12
                        background: Rectangle {
                            radius: 17
                            color: Theme.surfaceTonal
                            border.width: catSearchField.activeFocus ? 1 : 0
                            border.color: Theme.borderGold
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
                        anchors.rightMargin: 2
                        anchors.verticalCenter: parent.verticalCenter
                        iconName: "close"
                        iconOnly: true
                        variant: "ghost"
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
                    text: catalogPage.activeGenre !== "" ? ("Filters \u2022 " + catalogPage.activeGenre) : "Filters"
                    iconName: "filter"
                    variant: "ghost"
                    selected: catalogPage.filtersOpen || catalogPage.activeGenre !== "" || catalogPage.sortMode !== "recent"
                    compact: true
                    onClicked: catalogPage.filtersOpen = !catalogPage.filtersOpen
                }

                GoldButton {
                    iconName: Theme.cardDensity === "compact" ? "grid" : (Theme.cardDensity === "cozy" ? "list" : "grid")
                    iconOnly: true
                    variant: "ghost"
                    compact: true
                    onClicked: catalogPage.cycleDensity()
                    ToolTip.visible: false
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

        // Tiny removable active-filter pills (hidden completely at rest)
        Row {
            visible: catalogPage.activeGenre !== "" || catalogPage.sortMode !== "recent"
            Layout.fillWidth: true
            spacing: 8

            Rectangle {
                visible: catalogPage.activeGenre !== ""
                height: 24
                width: gChipTxt.implicitWidth + 24
                radius: 12
                color: Theme.surfaceTonalActive
                Text {
                    id: gChipTxt
                    anchors.left: parent.left
                    anchors.leftMargin: 10
                    anchors.verticalCenter: parent.verticalCenter
                    text: catalogPage.activeGenre + "  \u00D7"
                    font.family: Theme.fontSans
                    font.pixelSize: 11
                    font.weight: Font.SemiBold
                    color: Theme.goldBright
                }
                MouseArea {
                    anchors.fill: parent
                    cursorShape: Qt.PointingHandCursor
                    onClicked: { catalogPage.activeGenre = ""; catalogPage.reload(); }
                }
            }

            Rectangle {
                visible: catalogPage.sortMode !== "recent"
                height: 24
                width: sChipTxt.implicitWidth + 24
                radius: 12
                color: Theme.surfaceTonal
                Text {
                    id: sChipTxt
                    anchors.left: parent.left
                    anchors.leftMargin: 10
                    anchors.verticalCenter: parent.verticalCenter
                    text: "Sort: " + catalogPage.sortMode.toUpperCase() + "  \u00D7"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    color: Theme.textSub
                }
                MouseArea {
                    anchors.fill: parent
                    cursorShape: Qt.PointingHandCursor
                    onClicked: catalogPage.sortMode = "recent"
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
                readonly property real densityBase: Theme.cardDensity === "compact" ? 168 : (Theme.cardDensity === "cozy" ? 236 : 196)
                readonly property int columnsCount: Math.max(1, Math.floor((width - 10) / densityBase))
                cellWidth: Math.max(156, Math.floor((width - 10) / columnsCount))
                readonly property real cardTargetWidth: Math.max(146, Math.min(248, cellWidth - 16))
                cellHeight: Math.round(cardTargetWidth * 1.355) + 84
                model: catalogPage.displayList

                ScrollBar.vertical: ScrollBar {
                    policy: ScrollBar.AsNeeded
                    width: 8
                }

                SmoothScrollBehavior {
                    id: catSmooth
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

    // Floating Filters & Sort Popover
    Item {
        visible: catalogPage.filtersOpen
        anchors.fill: parent
        z: Theme.layerPopover

        MouseArea {
            anchors.fill: parent
            onClicked: catalogPage.filtersOpen = false
        }

        GlassPanel {
            anchors.top: parent.top
            anchors.right: parent.right
            anchors.topMargin: 64
            anchors.rightMargin: 28
            width: Math.min(340, parent.width - 56)
            height: Math.min(parent.height - 96, popCol.implicitHeight + 28)
            panelRadius: 16
            elevation: "floating"
            accentRim: true

            MouseArea { anchors.fill: parent }

            ColumnLayout {
                id: popCol
                anchors.left: parent.left
                anchors.right: parent.right
                anchors.top: parent.top
                anchors.margins: 14
                spacing: 12

                Text {
                    text: "SORT BY"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    color: Theme.muted
                }
                Flow {
                    Layout.fillWidth: true
                    spacing: 6
                    Repeater {
                        model: [
                            { id: "recent", lbl: "Recently Added" },
                            { id: "rating", lbl: "Rating" },
                            { id: "year", lbl: "Year" },
                            { id: "alpha", lbl: "A\u2013Z" }
                        ]
                        delegate: GoldButton {
                            text: modelData.lbl
                            variant: catalogPage.sortMode === modelData.id ? "gold" : "ghost"
                            selected: catalogPage.sortMode === modelData.id
                            compact: true
                            onClicked: catalogPage.sortMode = modelData.id
                        }
                    }
                }

                Rectangle {
                    visible: App.genres.length > 0 && catalogPage.activeType !== "mylist"
                    Layout.fillWidth: true
                    Layout.preferredHeight: 1
                    color: Theme.dividerSubtle
                }

                Text {
                    visible: App.genres.length > 0 && catalogPage.activeType !== "mylist"
                    text: "GENRE"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    color: Theme.muted
                }

                Flow {
                    visible: App.genres.length > 0 && catalogPage.activeType !== "mylist"
                    Layout.fillWidth: true
                    spacing: 6
                    GoldButton {
                        text: "All"
                        variant: catalogPage.activeGenre === "" ? "gold" : "ghost"
                        compact: true
                        onClicked: {
                            catalogPage.activeGenre = "";
                            grid.contentY = 0;
                            catalogPage.reload();
                            catalogPage.filtersOpen = false;
                        }
                    }
                    Repeater {
                        model: App.genres
                        delegate: GoldButton {
                            text: modelData
                            variant: catalogPage.activeGenre === modelData ? "gold" : "ghost"
                            compact: true
                            onClicked: {
                                catalogPage.activeGenre = (catalogPage.activeGenre === modelData) ? "" : modelData;
                                grid.contentY = 0;
                                catalogPage.reload();
                                catalogPage.filtersOpen = false;
                            }
                        }
                    }
                }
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
