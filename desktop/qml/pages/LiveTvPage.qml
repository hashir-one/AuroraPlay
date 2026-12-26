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
    property bool filtersOpen: false

    function reload() {
        liveDebounce.stop();
        chGrid.contentY = 0;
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
        anchors.leftMargin: 26
        anchors.rightMargin: 26
        anchors.topMargin: 12
        anchors.bottomMargin: 10
        spacing: 14

        // Slim 48px Borderless Live TV Header Bar
        Item {
            Layout.fillWidth: true
            Layout.preferredHeight: 46

            RowLayout {
                anchors.fill: parent
                spacing: 12

                Rectangle { width: 8; height: 8; radius: 4; color: Theme.okGreen }

                Text {
                    text: "Live TV"
                    font.family: Theme.fontSans
                    font.pixelSize: 20
                    font.weight: Font.Black
                    color: Theme.text
                }

                Text {
                    text: App.liveLoading ? "\u2026" : String(App.liveTotal)
                    font.family: Theme.fontMono
                    font.pixelSize: 11
                    color: App.liveLoading ? Theme.goldBright : Theme.muted
                }

                Item { Layout.fillWidth: true }

                Item {
                    Layout.preferredWidth: Math.min(230, Math.max(150, livePage.width * 0.22))
                    Layout.preferredHeight: 34

                    TextField {
                        id: liveSearchInput
                        anchors.fill: parent
                        placeholderText: "Search channel..."
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.text
                        placeholderTextColor: Theme.muted
                        selectByMouse: true
                        leftPadding: 12
                        rightPadding: liveClearBtn.visible ? 30 : 12
                        background: Rectangle {
                            radius: 17
                            color: Theme.surfaceTonal
                            border.width: liveSearchInput.activeFocus ? 1 : 0
                            border.color: Theme.borderGold
                        }
                        onTextChanged: {
                            livePage.searchQ = text;
                            liveDebounce.restart();
                        }
                    }

                    GoldButton {
                        id: liveClearBtn
                        visible: liveSearchInput.text.length > 0
                        anchors.right: parent.right
                        anchors.rightMargin: 2
                        anchors.verticalCenter: parent.verticalCenter
                        iconName: "close"
                        iconOnly: true
                        variant: "ghost"
                        compact: true
                        onClicked: {
                            liveSearchInput.text = "";
                            livePage.reload();
                        }
                    }
                }

                GoldButton {
                    text: "Favorites"
                    iconName: "star"
                    iconFilled: livePage.favOnly
                    variant: livePage.favOnly ? "gold" : "ghost"
                    compact: true
                    onClicked: {
                        livePage.favOnly = !livePage.favOnly;
                        livePage.reload();
                    }
                }

                GoldButton {
                    text: (livePage.selectedCat !== "" || livePage.selectedCountry !== "") ? "Filters \u2022" : "Filters"
                    iconName: "filter"
                    variant: "ghost"
                    selected: livePage.filtersOpen || livePage.selectedCat !== "" || livePage.selectedCountry !== ""
                    compact: true
                    onClicked: livePage.filtersOpen = !livePage.filtersOpen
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

        GridView {
            id: chGrid
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            cacheBuffer: 680
            boundsBehavior: Flickable.StopAtBounds
            readonly property int columnsCount: Math.max(1, Math.floor((width - 10) / 285))
            cellWidth: Math.max(248, Math.floor((width - 10) / columnsCount))
            cellHeight: 96
            model: App.liveChannels

            ScrollBar.vertical: ScrollBar {
                policy: ScrollBar.AsNeeded
                width: 8
            }

            SmoothScrollBehavior {
                target: chGrid
            }

            delegate: Item {
                width: chGrid.cellWidth
                height: chGrid.cellHeight

                GlassPanel {
                    anchors.fill: parent
                    anchors.margins: 5
                    panelRadius: 14
                    elevation: "tonal"
                    highlighted: chCardHover.containsMouse
                    interactiveLift: true

                    MouseArea {
                        id: chCardHover
                        anchors.fill: parent
                        z: 0
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: App.playLiveChannel(modelData, 0)
                    }

                    RowLayout {
                        anchors.fill: parent
                        anchors.margins: 10
                        spacing: 11
                        z: 1

                        Item {
                            Layout.preferredWidth: 54
                            Layout.preferredHeight: 54

                            Rectangle {
                                anchors.fill: parent
                                radius: 13
                                color: (modelData.logo_url || "") !== "" ? "#F1F4F8" : (Theme.dark ? "#13141B" : "#E5E0D5")
                                border.width: 1
                                border.color: chCardHover.containsMouse ? Theme.borderGold : Theme.borderSoft
                                clip: true

                                Text {
                                    anchors.centerIn: parent
                                    visible: chLogo.status !== Image.Ready
                                    text: modelData.country_flag || (modelData.name || "TV").slice(0, 2).toUpperCase()
                                    font.pixelSize: 17
                                    font.weight: Font.Black
                                    color: Theme.goldBright
                                }

                                Image {
                                    id: chLogo
                                    anchors.fill: parent
                                    anchors.margins: 4
                                    source: App.thumbSource(modelData.logo_url || "")
                                    fillMode: Image.PreserveAspectFit
                                    asynchronous: true
                                    sourceSize.width: 96
                                    sourceSize.height: 96
                                }
                            }

                            Rectangle {
                                width: 9
                                height: 9
                                radius: 5
                                color: (modelData.stream_count > 0 && modelData.alive_stream_count === 0) ? Theme.dangerRed : Theme.okGreen
                                border.width: 1.5
                                border.color: Theme.dark ? "#0A0C12" : "#FFFFFF"
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: -2
                            }
                        }

                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 3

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
                                text: (modelData.country_name || modelData.country_code || "Global") +
                                      ((modelData.primary_quality || "") !== "" ? " \u2022 " + modelData.primary_quality : "") +
                                      (modelData.stream_count > 1
                                       ? (" \u2022 " + ((modelData.alive_stream_count !== undefined && modelData.alive_stream_count !== null)
                                                        ? (modelData.alive_stream_count + "/" + modelData.stream_count + " live")
                                                        : (modelData.stream_count + " feeds")))
                                       : "")
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                color: chCardHover.containsMouse ? Theme.goldBright : Theme.muted
                                elide: Text.ElideRight
                            }

                            Text {
                                visible: !!(modelData.now_showing && modelData.now_showing.title)
                                Layout.fillWidth: true
                                text: "Now: " + ((modelData.now_showing && modelData.now_showing.title) || "")
                                font.family: Theme.fontSans
                                font.pixelSize: 10
                                font.weight: Font.Medium
                                color: Theme.goldBright
                                elide: Text.ElideRight
                            }
                        }

                        Row {
                            spacing: 6
                            z: 2

                            Rectangle {
                                width: 30
                                height: 30
                                radius: 15
                                color: modelData.is_favorite ? Theme.gold : (favBtnHover.containsMouse ? Theme.glassHover : Theme.glass)
                                border.width: 1
                                border.color: modelData.is_favorite ? Theme.ctaStart : Theme.borderSoft

                                AuroraIcon {
                                    anchors.centerIn: parent
                                    name: "star"
                                    filled: !!modelData.is_favorite
                                    iconSize: 13
                                    color: modelData.is_favorite ? Theme.ctaInk : Theme.textSub
                                }

                                MouseArea {
                                    id: favBtnHover
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: function(m) {
                                        m.accepted = true;
                                        App.toggleLiveFavorite(modelData.channel_id, !!modelData.is_favorite);
                                    }
                                }
                            }

                            Rectangle {
                                width: 32
                                height: 32
                                radius: 16
                                gradient: Gradient {
                                    GradientStop { position: 0.0; color: chCardHover.containsMouse ? Theme.ctaStart : Theme.glassHover }
                                    GradientStop { position: 1.0; color: chCardHover.containsMouse ? Theme.ctaEnd : Theme.glass }
                                }
                                border.width: 1
                                border.color: chCardHover.containsMouse ? Theme.ctaStart : Theme.borderSoft

                                AuroraIcon {
                                    anchors.centerIn: parent
                                    anchors.horizontalCenterOffset: 1
                                    name: "play"
                                    iconSize: 12
                                    color: chCardHover.containsMouse ? Theme.ctaInk : Theme.textSub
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

    // Floating Live TV Category & Country Filters Popover
    Item {
        visible: livePage.filtersOpen
        anchors.fill: parent
        z: Theme.layerPopover

        MouseArea {
            anchors.fill: parent
            onClicked: livePage.filtersOpen = false
        }

        GlassPanel {
            anchors.top: parent.top
            anchors.right: parent.right
            anchors.topMargin: 64
            anchors.rightMargin: 28
            width: Math.min(390, parent.width - 56)
            height: Math.min(parent.height - 96, 460)
            panelRadius: 16
            elevation: "floating"
            accentRim: true

            MouseArea { anchors.fill: parent }

            ScrollView {
                anchors.fill: parent
                anchors.margins: 14
                clip: true
                contentWidth: availableWidth

                ColumnLayout {
                    width: parent.width
                    spacing: 12

                    Text {
                        text: "CATEGORIES"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        color: Theme.muted
                    }
                    Flow {
                        Layout.fillWidth: true
                        spacing: 6
                        GoldButton {
                            text: "All"
                            variant: livePage.selectedCat === "" ? "gold" : "ghost"
                            compact: true
                            onClicked: { livePage.selectedCat = ""; livePage.reload(); }
                        }
                        Repeater {
                            model: App.liveCategories
                            delegate: GoldButton {
                                text: (modelData.name || modelData.id) + " (" + (modelData.count || 0) + ")"
                                variant: livePage.selectedCat === modelData.id ? "gold" : "ghost"
                                compact: true
                                onClicked: {
                                    livePage.selectedCat = (livePage.selectedCat === modelData.id) ? "" : modelData.id;
                                    livePage.reload();
                                }
                            }
                        }
                    }

                    Rectangle {
                        visible: App.liveCountries.length > 0
                        Layout.fillWidth: true
                        Layout.preferredHeight: 1
                        color: Theme.dividerSubtle
                    }

                    Text {
                        visible: App.liveCountries.length > 0
                        text: "COUNTRIES"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        font.weight: Font.Bold
                        color: Theme.muted
                    }
                    Flow {
                        visible: App.liveCountries.length > 0
                        Layout.fillWidth: true
                        spacing: 6
                        GoldButton {
                            text: "All Countries"
                            variant: livePage.selectedCountry === "" ? "gold" : "ghost"
                            compact: true
                            onClicked: { livePage.selectedCountry = ""; livePage.reload(); }
                        }
                        Repeater {
                            model: App.liveCountries
                            delegate: GoldButton {
                                text: ((modelData.flag ? modelData.flag + " " : "") + (modelData.name || modelData.code || modelData.id || ""))
                                variant: livePage.selectedCountry === (modelData.code || modelData.id || "") ? "gold" : "ghost"
                                compact: true
                                onClicked: {
                                    var code = modelData.code || modelData.id || "";
                                    livePage.selectedCountry = (livePage.selectedCountry === code) ? "" : code;
                                    livePage.reload();
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    Timer {
        id: liveDebounce
        interval: 260
        onTriggered: livePage.reload()
    }
}
