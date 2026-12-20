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
    property bool countriesExpanded: false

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
        anchors.margins: 22
        spacing: 14

        GlassPanel {
            Layout.fillWidth: true
            Layout.preferredHeight: topCol.implicitHeight + 22
            panelRadius: 18
            strong: true
            accentRim: true

            ColumnLayout {
                id: topCol
                anchors.fill: parent
                anchors.margins: 12
                spacing: 8

                // Balanced single-line header on desktop (stacks cleanly only if < 760px)
                GridLayout {
                    Layout.fillWidth: true
                    columns: topCol.width < 760 ? 1 : 2
                    columnSpacing: 12
                    rowSpacing: 10

                    Row {
                        Layout.fillWidth: true
                        height: 38
                        spacing: 10

                        Rectangle { width: 9; height: 9; radius: 5; color: Theme.okGreen; anchors.verticalCenter: parent.verticalCenter }

                        Text {
                            anchors.verticalCenter: parent.verticalCenter
                            text: "Live TV Channels"
                            font.family: Theme.fontSans
                            font.pixelSize: 21
                            font.weight: Font.Black
                            color: Theme.text
                        }

                        Text {
                            anchors.verticalCenter: parent.verticalCenter
                            text: App.liveLoading ? "(loading...)" : "(" + App.liveTotal + ")"
                            font.family: Theme.fontMono
                            font.pixelSize: 12
                            color: App.liveLoading ? Theme.goldBright : Theme.muted
                        }
                    }

                    Row {
                        Layout.alignment: topCol.width < 760 ? Qt.AlignLeft : Qt.AlignRight
                        spacing: 8

                        Item {
                            width: Math.min(240, Math.max(168, Math.round(topCol.width * 0.25)))
                            height: 38

                            TextField {
                                id: liveSearchInput
                                anchors.fill: parent
                                placeholderText: "Search channel..."
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                color: Theme.text
                                placeholderTextColor: Theme.muted
                                selectByMouse: true
                                leftPadding: 12
                                rightPadding: liveClearBtn.visible ? 36 : 12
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
                                id: liveClearBtn
                                visible: liveSearchInput.text.length > 0
                                anchors.right: parent.right
                                anchors.rightMargin: 6
                                anchors.verticalCenter: parent.verticalCenter
                                iconName: "close"
                                iconOnly: true
                                variant: "glass"
                                compact: true
                                onClicked: {
                                    liveSearchInput.text = "";
                                    livePage.reload();
                                }
                            }
                        }

                        GoldButton {
                            visible: App.liveCountries.length > 0
                            anchors.verticalCenter: parent.verticalCenter
                            text: livePage.selectedCountry === "" ? "Country: All" : "Country: " + livePage.selectedCountry
                            variant: (livePage.countriesExpanded || livePage.selectedCountry !== "") ? "gold" : "glass"
                            compact: true
                            onClicked: livePage.countriesExpanded = !livePage.countriesExpanded
                        }

                        GoldButton {
                            anchors.verticalCenter: parent.verticalCenter
                            text: livePage.favOnly ? "Favorites On" : "Favorites"
                            iconName: "star"
                            iconFilled: livePage.favOnly
                            variant: livePage.favOnly ? "gold" : "glass"
                            compact: true
                            onClicked: {
                                livePage.favOnly = !livePage.favOnly;
                                livePage.reload();
                            }
                        }
                    }
                }

                // Category strip with left/right arrows
                RowLayout {
                    visible: App.liveCategories.length > 0
                    Layout.fillWidth: true
                    spacing: 6

                    GoldButton {
                        visible: catFlick.contentWidth > catFlick.width + 4
                        iconName: "chevron_left"
                        iconOnly: true
                        variant: "glass"
                        compact: true
                        enabledBtn: catFlick.contentX > 2
                        onClicked: catFlick.contentX = Math.max(0, catFlick.contentX - 220)
                    }

                    Flickable {
                        id: catFlick
                        Layout.fillWidth: true
                        Layout.preferredHeight: 34
                        contentWidth: catRow.implicitWidth
                        boundsBehavior: Flickable.StopAtBounds
                        clip: true

                        Row {
                            id: catRow
                            spacing: 6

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
                                        livePage.selectedCat = (livePage.selectedCat === modelData.id) ? "" : modelData.id;
                                        livePage.reload();
                                    }
                                }
                            }
                        }
                    }

                    GoldButton {
                        visible: catFlick.contentWidth > catFlick.width + 4
                        iconName: "chevron_right"
                        iconOnly: true
                        variant: "glass"
                        compact: true
                        enabledBtn: catFlick.contentX < (catFlick.contentWidth - catFlick.width - 2)
                        onClicked: catFlick.contentX = Math.min(Math.max(0, catFlick.contentWidth - catFlick.width), catFlick.contentX + 220)
                    }
                }

                // Expandable Country filter bar (powered by App.liveCountries)
                RowLayout {
                    visible: livePage.countriesExpanded && App.liveCountries.length > 0
                    Layout.fillWidth: true
                    spacing: 6

                    GoldButton {
                        visible: countryFlick.contentWidth > countryFlick.width + 4
                        iconName: "chevron_left"
                        iconOnly: true
                        variant: "glass"
                        compact: true
                        enabledBtn: countryFlick.contentX > 2
                        onClicked: countryFlick.contentX = Math.max(0, countryFlick.contentX - 220)
                    }

                    Flickable {
                        id: countryFlick
                        Layout.fillWidth: true
                        Layout.preferredHeight: 34
                        contentWidth: countryRow.implicitWidth
                        boundsBehavior: Flickable.StopAtBounds
                        clip: true

                        Row {
                            id: countryRow
                            spacing: 6

                            GoldButton {
                                text: "All Countries"
                                variant: livePage.selectedCountry === "" ? "gold" : "glass"
                                compact: true
                                onClicked: {
                                    livePage.selectedCountry = "";
                                    livePage.reload();
                                }
                            }

                            Repeater {
                                model: App.liveCountries
                                delegate: GoldButton {
                                    text: ((modelData.flag ? modelData.flag + " " : "") + (modelData.name || modelData.code || modelData.id || "")) +
                                          (modelData.count ? " (" + modelData.count + ")" : "")
                                    variant: livePage.selectedCountry === (modelData.code || modelData.id || "") ? "gold" : "glass"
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

                    GoldButton {
                        visible: countryFlick.contentWidth > countryFlick.width + 4
                        iconName: "chevron_right"
                        iconOnly: true
                        variant: "glass"
                        compact: true
                        enabledBtn: countryFlick.contentX < (countryFlick.contentWidth - countryFlick.width - 2)
                        onClicked: countryFlick.contentX = Math.min(Math.max(0, countryFlick.contentWidth - countryFlick.width), countryFlick.contentX + 220)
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
                anchors.fill: parent
                target: chGrid
            }

            delegate: Item {
                width: chGrid.cellWidth
                height: chGrid.cellHeight

                GlassPanel {
                    anchors.fill: parent
                    anchors.margins: 5
                    panelRadius: 15
                    lightweight: true
                    strong: true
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

    Timer {
        id: liveDebounce
        interval: 260
        onTriggered: livePage.reload()
    }
}
