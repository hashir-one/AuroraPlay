import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Popup {
    id: dlg
    parent: Overlay.overlay
    anchors.centerIn: parent
    width: Math.min(476, (parent ? parent.width : 800) - 36)
    modal: true
    dim: true
    focus: true
    padding: 20
    closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutside

    property var studio: (App && App.music) ? App.music.studio : null
    property int sourceTab: 0 // 0=Spotify link, 1=Paste list, 2=CSV / M3U

    signal openImportFileRequested()
    signal openSpotifyConnectorRequested()

    function openOnTab(tabIndex) {
        dlg.sourceTab = Math.max(0, Math.min(2, tabIndex));
        dlg.open();
        if (dlg.sourceTab === 0) spotifyUrlField.forceActiveFocus();
        else if (dlg.sourceTab === 1) bulkTextArea.forceActiveFocus();
    }

    Overlay.modal: Rectangle {
        color: Theme.dark ? Qt.rgba(0.01, 0.012, 0.024, 0.68) : Qt.rgba(0.06, 0.09, 0.16, 0.30)
    }

    background: GlassPanel {
        strong: true
        elevation: "floating"
        panelRadius: 22
    }

    contentItem: ColumnLayout {
        spacing: 14

        RowLayout {
            Layout.fillWidth: true
            Text {
                text: "Add songs"
                font.family: Theme.fontSans
                font.pixelSize: 16
                font.weight: Font.Bold
                color: Theme.text
                Layout.fillWidth: true
            }
            GoldButton {
                iconName: "close"
                iconOnly: true
                compact: true
                variant: "ghost"
                onClicked: dlg.close()
            }
        }

        // 3-Way Segmented Control
        Rectangle {
            Layout.fillWidth: true
            Layout.preferredHeight: 36
            radius: 11
            color: Theme.surfaceTonal
            border.width: 1
            border.color: Theme.dividerSubtle

            RowLayout {
                anchors.fill: parent
                anchors.margins: 3
                spacing: 3

                Repeater {
                    model: ["Spotify link", "Paste list", "CSV / M3U"]
                    delegate: Rectangle {
                        Layout.fillWidth: true
                        Layout.fillHeight: true
                        radius: 8
                        color: dlg.sourceTab === index ? Theme.surfaceTonalHover : "transparent"

                        Text {
                            anchors.centerIn: parent
                            text: modelData
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: dlg.sourceTab === index ? Font.DemiBold : Font.Medium
                            color: dlg.sourceTab === index ? Theme.text : Theme.muted
                        }

                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: dlg.sourceTab = index
                        }
                    }
                }
            }
        }

        // Tab 0: Spotify URL
        ColumnLayout {
            visible: dlg.sourceTab === 0
            Layout.fillWidth: true
            spacing: 11

            TextField {
                id: spotifyUrlField
                Layout.fillWidth: true
                Layout.preferredHeight: 40
                placeholderText: "https://open.spotify.com/playlist/..."
                font.family: Theme.fontSans
                font.pixelSize: 13
                color: Theme.text
                placeholderTextColor: Theme.muted
                leftPadding: 12
                rightPadding: 12
                onAccepted: {
                    if (studio && text.trim() !== "") {
                        studio.importSpotifyUrl(text.trim());
                        text = "";
                        dlg.close();
                    }
                }
                background: Rectangle {
                    radius: 11
                    color: spotifyUrlField.activeFocus ? Theme.surfaceTonalHover : Theme.surfaceTonal
                    border.width: 1
                    border.color: spotifyUrlField.activeFocus ? Theme.borderGold : Theme.dividerSubtle
                }
            }

            Text {
                Layout.fillWidth: true
                wrapMode: Text.WordWrap
                text: "Public playlists import without login. Credentials are only requested if Spotify blocks access or caps at 100 tracks."
                font.family: Theme.fontSans
                font.pixelSize: 12
                color: Theme.muted
            }

            RowLayout {
                Layout.fillWidth: true
                spacing: 8

                GoldButton {
                    Layout.fillWidth: true
                    text: (studio && studio.spotifyLoading) ? "Fetching..." : "Import playlist"
                    variant: "gold"
                    compact: true
                    enabledBtn: !!(studio && !studio.spotifyLoading && spotifyUrlField.text.trim() !== "")
                    onClicked: {
                        if (studio && spotifyUrlField.text.trim() !== "") {
                            studio.importSpotifyUrl(spotifyUrlField.text.trim());
                            spotifyUrlField.text = "";
                            dlg.close();
                        }
                    }
                }

                GoldButton {
                    text: (studio && studio.spotifyConnected) ? "Library" : "Credentials"
                    variant: "glass"
                    compact: true
                    onClicked: {
                        dlg.close();
                        dlg.openSpotifyConnectorRequested();
                    }
                }
            }
        }

        // Tab 1: Paste List
        ColumnLayout {
            visible: dlg.sourceTab === 1
            Layout.fillWidth: true
            spacing: 10

            TextField {
                id: bulkNameField
                Layout.fillWidth: true
                Layout.preferredHeight: 36
                placeholderText: "Playlist / folder name (optional)"
                font.family: Theme.fontSans
                font.pixelSize: 12
                color: Theme.text
                placeholderTextColor: Theme.muted
                leftPadding: 12
                rightPadding: 12
                background: Rectangle {
                    radius: 10
                    color: bulkNameField.activeFocus ? Theme.surfaceTonalHover : Theme.surfaceTonal
                    border.width: 1
                    border.color: bulkNameField.activeFocus ? Theme.borderGold : Theme.dividerSubtle
                }
            }

            ScrollView {
                Layout.fillWidth: true
                Layout.preferredHeight: 138
                clip: true

                TextArea {
                    id: bulkTextArea
                    placeholderText: "1. Inna - Sun Is Up\n2. The Weeknd - Blinding Lights\n3. A.R. Rahman - Kun Faya Kun"
                    font.family: Theme.fontMono
                    font.pixelSize: 12
                    color: Theme.text
                    placeholderTextColor: Theme.muted
                    wrapMode: TextEdit.Wrap
                    padding: 12
                    background: Rectangle {
                        radius: 12
                        color: bulkTextArea.activeFocus ? Theme.surfaceTonalHover : Theme.surfaceTonal
                        border.width: 1
                        border.color: bulkTextArea.activeFocus ? Theme.borderGold : Theme.dividerSubtle
                    }
                }
            }

            GoldButton {
                Layout.fillWidth: true
                text: "Find & add songs"
                variant: "gold"
                compact: true
                enabledBtn: !!(studio && bulkTextArea.text.trim() !== "")
                onClicked: {
                    if (studio && bulkTextArea.text.trim() !== "") {
                        studio.importBulkText(bulkTextArea.text, bulkNameField.text.trim());
                        bulkTextArea.text = "";
                        bulkNameField.text = "";
                        dlg.close();
                    }
                }
            }
        }

        // Tab 2: CSV / M3U
        ColumnLayout {
            visible: dlg.sourceTab === 2
            Layout.fillWidth: true
            spacing: 12

            Rectangle {
                id: dropZone
                Layout.fillWidth: true
                Layout.preferredHeight: 136
                radius: 16
                color: dropArea.containsDrag ? Theme.surfaceTonalActive : Theme.surfaceTonal
                border.width: 1
                border.color: dropArea.containsDrag ? Theme.borderGold : Theme.borderSoft

                DropArea {
                    id: dropArea
                    anchors.fill: parent
                    onDropped: function(drop) {
                        if (drop.hasUrls && drop.urls.length > 0 && studio) {
                            studio.importLocalFile(String(drop.urls[0]));
                            dlg.close();
                        }
                    }
                }

                ColumnLayout {
                    anchors.centerIn: parent
                    spacing: 6

                    AuroraIcon {
                        Layout.alignment: Qt.AlignHCenter
                        name: "upload"
                        iconSize: 22
                        color: dropArea.containsDrag ? Theme.goldBright : Theme.muted
                    }
                    Text {
                        Layout.alignment: Qt.AlignHCenter
                        text: "Drop Exportify CSV, M3U, or TXT"
                        font.family: Theme.fontSans
                        font.pixelSize: 13
                        font.weight: Font.DemiBold
                        color: Theme.text
                    }
                    Text {
                        Layout.alignment: Qt.AlignHCenter
                        text: "Unlimited songs · works offline"
                        font.family: Theme.fontSans
                        font.pixelSize: 11
                        color: Theme.muted
                    }
                }

                MouseArea {
                    anchors.fill: parent
                    cursorShape: Qt.PointingHandCursor
                    onClicked: {
                        dlg.close();
                        dlg.openImportFileRequested();
                    }
                }
            }

            GoldButton {
                Layout.fillWidth: true
                text: "Choose file…"
                variant: "gold"
                compact: true
                onClicked: {
                    dlg.close();
                    dlg.openImportFileRequested();
                }
            }
        }
    }
}
