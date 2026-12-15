import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Item {
    id: livePage
    property string selectedCat: ""
    property string selectedCountry: ""
    property string searchQ: ""
    property bool favOnly: false

    function reload() {
        App.loadLiveChannels(selectedCat, selectedCountry, searchQ, favOnly, 0, false);
    }

    onVisibleChanged: {
        if (visible && App.authenticated && App.profileSelected && App.liveChannels.length === 0) {
            App.loadLiveFilters();
            reload();
        }
    }

    ColumnLayout {
        anchors.fill: parent
        anchors.margins: 24
        spacing: 16

        GlassPanel {
            Layout.fillWidth: true
            Layout.preferredHeight: topCol.implicitHeight + 28
            panelRadius: 18
            strong: true
            accentRim: true

            ColumnLayout {
                id: topCol
                anchors.fill: parent
                anchors.margins: 14
                spacing: 12

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 12

                    Rectangle { width: 9; height: 9; radius: 5; color: Theme.okGreen }

                    Text {
                        text: "Live TV Channels"
                        font.family: Theme.fontSans
                        font.pixelSize: 22
                        font.weight: Font.Black
                        color: Theme.text
                    }

                    Text {
                        text: "(" + App.liveTotal + ")"
                        font.family: Theme.fontMono
                        font.pixelSize: 12
                        color: Theme.muted
                    }

                    Item { Layout.fillWidth: true }

                    TextField {
                        id: liveSearchInput
                        Layout.preferredWidth: 250
                        Layout.preferredHeight: 38
                        placeholderText: "Search channel or network..."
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
                            border.color: liveSearchInput.activeFocus ? Theme.borderGold : Theme.border
                        }
                        onTextChanged: {
                            livePage.searchQ = text;
                            liveDebounce.restart();
                        }
                    }

                    GoldButton {
                        text: livePage.favOnly ? "\u2605 Favorites On" : "\u2606 Favorites"
                        variant: livePage.favOnly ? "gold" : "glass"
                        compact: true
                        onClicked: {
                            livePage.favOnly = !livePage.favOnly;
                            livePage.reload();
                        }
                    }
                }

                Flickable {
                    visible: App.liveCategories.length > 0
                    Layout.fillWidth: true
                    Layout.preferredHeight: 36
                    contentWidth: catRow.implicitWidth
                    clip: true

                    Row {
                        id: catRow
                        spacing: 8

                        GoldButton {
                            text: "All Categories"
                            variant: livePage.selectedCat === "" ? "gold" : "glass"
                            compact: true
                            onClicked: {
                                livePage.selectedCat = "";
                                livePage.reload();
                            }
                        }

                        Repeater {
                            model: App.liveCategories
                            delegate: GoldButton {
                                text: (modelData.name || modelData.id) + " (" + (modelData.count || 0) + ")"
                                variant: livePage.selectedCat === modelData.id ? "gold" : "glass"
                                compact: true
                                onClicked: {
                                    livePage.selectedCat = modelData.id;
                                    livePage.reload();
                                }
                            }
                        }
                    }
                }
            }
        }

        GridView {
            id: chGrid
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            cacheBuffer: 680
            cellWidth: Math.max(270, Math.floor(width / Math.max(1, Math.floor(width / 300))))
            cellHeight: 136
            model: App.liveChannels

            SmoothScrollBehavior {
                anchors.fill: parent
                target: chGrid
            }

            delegate: Item {
                width: chGrid.cellWidth
                height: chGrid.cellHeight

                GlassPanel {
                    anchors.fill: parent
                    anchors.margins: 6
                    panelRadius: 16
                    lightweight: true
                    strong: true

                    RowLayout {
                        anchors.fill: parent
                        anchors.margins: 12
                        spacing: 12

                        // Light frosted backing matching Android LiveChannelLogoBox for dark PNG logos
                        Rectangle {
                            Layout.preferredWidth: 58
                            Layout.preferredHeight: 58
                            radius: 13
                            color: (modelData.logo_url || "") !== "" ? "#F1F4F8" : (Theme.dark ? "#13141B" : "#E5E0D5")
                            border.width: 1
                            border.color: Theme.borderGold
                            clip: true

                            Text {
                                anchors.centerIn: parent
                                visible: chLogo.status !== Image.Ready
                                text: modelData.country_flag || (modelData.name || "TV").slice(0, 2).toUpperCase()
                                font.pixelSize: 18
                                font.weight: Font.Black
                                color: Theme.goldBright
                            }

                            Image {
                                id: chLogo
                                anchors.fill: parent
                                anchors.margins: 5
                                source: App.thumbSource(modelData.logo_url || "")
                                fillMode: Image.PreserveAspectFit
                                asynchronous: true
                                sourceSize.width: 96
                                sourceSize.height: 96
                            }
                        }

                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 4

                            Text {
                                Layout.fillWidth: true
                                text: modelData.name || "Channel"
                                font.family: Theme.fontSans
                                font.pixelSize: 14
                                font.weight: Font.Bold
                                color: Theme.text
                                elide: Text.ElideRight
                            }

                            Text {
                                Layout.fillWidth: true
                                text: (modelData.country_name || modelData.country_code || "") +
                                      ((modelData.primary_quality || "") !== "" ? " \u2022 " + modelData.primary_quality : "") +
                                      (modelData.stream_count > 1 ? " \u2022 " + modelData.stream_count + " feeds" : "")
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                color: Theme.muted
                                elide: Text.ElideRight
                            }

                            Row {
                                spacing: 6
                                GoldButton {
                                    text: "Watch Live"
                                    iconGlyph: "\u25B6"
                                    compact: true
                                    onClicked: App.playLiveChannel(modelData, 0)
                                }
                                GoldButton {
                                    text: modelData.is_favorite ? "\u2605" : "\u2606"
                                    variant: "glass"
                                    compact: true
                                    onClicked: App.toggleLiveFavorite(modelData.channel_id, !!modelData.is_favorite)
                                }
                            }
                        }
                    }
                }
            }

            footer: Item {
                width: chGrid.width
                height: App.liveHasMore ? 64 : 8
                GoldButton {
                    visible: App.liveHasMore
                    anchors.centerIn: parent
                    text: App.liveLoading ? "Loading..." : "Load More Channels"
                    variant: "glass"
                    onClicked: App.loadLiveChannels(livePage.selectedCat, livePage.selectedCountry, livePage.searchQ, livePage.favOnly, App.liveChannels.length, true)
                }
            }

            Text {
                visible: App.liveChannels.length === 0
                anchors.centerIn: parent
                text: App.liveLoading ? "Loading Live TV channels..." : (App.liveTvEnabled ? "No matching channels found" : "Live TV is disabled on the server")
                font.family: Theme.fontSans
                font.pixelSize: 15
                font.weight: Font.Medium
                color: Theme.muted
            }
        }
    }

    Timer {
        id: liveDebounce
        interval: 260
        onTriggered: livePage.reload()
    }
}
