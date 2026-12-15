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
    signal openTitle(var titleObj)

    function reload() {
        if (activeType === "mylist") return;
        App.searchCatalog(searchQuery, activeType, activeGenre, 60, 0, false);
    }

    function playQuick(item) {
        if (!item || !item.best_stream_url) {
            catalogPage.openTitle(item);
            return;
        }
        App.playMedia(
            item.id || 0,
            item.best_msg_id || 0,
            item.title || "AuroraPlay",
            item.best_quality_label || "",
            item.best_stream_url || "",
            item.best_download_url || "",
            item.best_file_name || "video.mkv",
            item.best_quality_label || "",
            item.card_image || "",
            (item.resume_position_ms || 0) / 1000.0
        );
    }

    readonly property var displayList: activeType === "mylist" ? App.myList : App.catalogItems

    ColumnLayout {
        anchors.fill: parent
        anchors.margins: 24
        spacing: 16

        GlassPanel {
            Layout.fillWidth: true
            Layout.preferredHeight: filterCol.implicitHeight + 28
            panelRadius: 18
            strong: true
            accentRim: true

            ColumnLayout {
                id: filterCol
                anchors.fill: parent
                anchors.margins: 14
                spacing: 12

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 12

                    Text {
                        text: catalogPage.activeType === "movie" ? "Movies Library"
                              : (catalogPage.activeType === "series" ? "TV Series"
                                 : (catalogPage.activeType === "mylist" ? "My List"
                                    : (catalogPage.activeGenre !== "" ? catalogPage.activeGenre : "Explore Catalog")))
                        font.family: Theme.fontSans
                        font.pixelSize: 22
                        font.weight: Font.Black
                        color: Theme.text
                    }

                    Text {
                        text: catalogPage.activeType === "mylist"
                              ? "(" + App.myList.length + ")"
                              : "(" + App.catalogTotal + " titles)"
                        font.family: Theme.fontMono
                        font.pixelSize: 12
                        color: Theme.muted
                    }

                    Item { Layout.fillWidth: true }

                    TextField {
                        id: catSearchField
                        visible: catalogPage.activeType !== "mylist"
                        Layout.preferredWidth: 280
                        height: 38
                        text: catalogPage.searchQuery
                        placeholderText: "Filter by title..."
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        color: Theme.text
                        placeholderTextColor: Theme.muted
                        selectByMouse: true
                        leftPadding: 12
                        background: Rectangle {
                            radius: 12
                            color: Theme.glass
                            border.width: 1
                            border.color: catSearchField.activeFocus ? Theme.borderGold : Theme.border
                        }
                        onTextChanged: {
                            catalogPage.searchQuery = text;
                            debouncedSearch.restart();
                        }
                    }
                }

                Row {
                    spacing: 8
                    Repeater {
                        model: [
                            { id: "", lbl: "All" },
                            { id: "movie", lbl: "Movies" },
                            { id: "series", lbl: "TV Series" },
                            { id: "mylist", lbl: "My List" }
                        ]
                        delegate: GoldButton {
                            text: modelData.lbl
                            variant: catalogPage.activeType === modelData.id ? "gold" : "glass"
                            compact: true
                            onClicked: {
                                catalogPage.activeType = modelData.id;
                                catalogPage.reload();
                            }
                        }
                    }

                    GoldButton {
                        visible: catalogPage.activeGenre !== ""
                        text: "\u2715 " + catalogPage.activeGenre
                        variant: "gold"
                        compact: true
                        onClicked: {
                            catalogPage.activeGenre = "";
                            catalogPage.reload();
                        }
                    }
                }
            }
        }

        GridView {
            id: grid
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            cacheBuffer: 680
            cellWidth: Math.max(190, Math.floor(width / Math.max(1, Math.floor(width / 196))))
            cellHeight: 332
            model: catalogPage.displayList

            SmoothScrollBehavior {
                anchors.fill: parent
                target: grid
            }

            delegate: Item {
                width: grid.cellWidth
                height: grid.cellHeight

                PosterCard {
                    anchors.horizontalCenter: parent.horizontalCenter
                    itemData: modelData
                    onOpenDetail: function(t) { catalogPage.openTitle(t); }
                    onQuickPlay: function(t) { catalogPage.playQuick(t); }
                }
            }

            footer: Item {
                width: grid.width
                height: (catalogPage.activeType !== "mylist" && App.catalogItems.length < App.catalogTotal) ? 64 : 8
                GoldButton {
                    visible: catalogPage.activeType !== "mylist" && App.catalogItems.length < App.catalogTotal
                    anchors.centerIn: parent
                    text: App.catalogLoading ? "Loading..." : "Load More Titles"
                    variant: "glass"
                    onClicked: App.searchCatalog(catalogPage.searchQuery, catalogPage.activeType, catalogPage.activeGenre, 60, App.catalogItems.length, true)
                }
            }
        }
    }

    Timer {
        id: debouncedSearch
        interval: 260
        onTriggered: catalogPage.reload()
    }
}
