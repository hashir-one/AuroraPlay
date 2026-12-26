import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Popup {
    id: dlg
    parent: Overlay.overlay
    anchors.centerIn: parent
    width: Math.min(452, (parent ? parent.width : 800) - 36)
    modal: true
    dim: true
    focus: true
    padding: 20
    closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutside

    property var studio: (App && App.music) ? App.music.studio : null
    property int authTab: 0 // 0=PKCE Sign in, 1=Client ID + Secret
    property bool forceShowForm: false

    signal openCsvRequested()

    readonly property bool isConnected: !!(studio && studio.spotifyConnected)
    readonly property bool showForm: !isConnected || forceShowForm

    function openSheet(preferForm) {
        dlg.forceShowForm = !!preferForm;
        if (studio && clientIdField.text.trim() === "" && studio.spotifyClientId !== "") {
            clientIdField.text = studio.spotifyClientId;
        }
        if (studio && studio.spotifyHasUserAuth && studio.spotifyUserPlaylists.length === 0) {
            studio.loadSpotifyPlaylists();
        }
        dlg.open();
    }

    onClosed: {
        dlg.forceShowForm = false;
        if (studio && studio.spotifyCredentialsNeeded) {
            studio.dismissSpotifyCredentialsPrompt();
        }
    }

    Overlay.modal: Rectangle {
        color: Theme.dark ? Qt.rgba(0.01, 0.012, 0.024, 0.68) : Qt.rgba(0.06, 0.09, 0.16, 0.30)
    }

    background: GlassPanel {
        strong: true
        elevation: "floating"
        panelRadius: 22
        accentRim: !!(studio && studio.spotifyCredentialsNeeded)
    }

    contentItem: ColumnLayout {
        spacing: 14

        // Header
        RowLayout {
            Layout.fillWidth: true
            spacing: 10

            ColumnLayout {
                Layout.fillWidth: true
                spacing: 4

                RowLayout {
                    spacing: 8
                    Rectangle {
                        width: 8
                        height: 8
                        radius: 4
                        color: dlg.isConnected ? Theme.okGreen : ((studio && studio.spotifyCredentialsNeeded) ? Theme.warnAmber : Theme.muted)
                    }
                    Text {
                        text: "Connect Spotify"
                        font.family: Theme.fontSans
                        font.pixelSize: 16
                        font.weight: Font.Bold
                        color: Theme.text
                    }
                }

                Text {
                    Layout.fillWidth: true
                    wrapMode: Text.WordWrap
                    text: (studio && studio.spotifyCredentialsNeeded && studio.spotifyCredentialsReason !== "")
                          ? studio.spotifyCredentialsReason
                          : "Only needed for private playlists or playlists over 100 tracks."
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    color: (studio && studio.spotifyCredentialsNeeded) ? Theme.warnAmber : Theme.muted
                }
            }

            GoldButton {
                Layout.alignment: Qt.AlignTop
                iconName: "close"
                iconOnly: true
                compact: true
                variant: "ghost"
                onClicked: dlg.close()
            }
        }

        // Credentials form
        ColumnLayout {
            visible: dlg.showForm
            Layout.fillWidth: true
            spacing: 11

            // Segmented Auth Mode Toggle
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

                    Rectangle {
                        Layout.fillWidth: true
                        Layout.fillHeight: true
                        radius: 8
                        color: dlg.authTab === 0 ? Theme.surfaceTonalHover : "transparent"
                        Text {
                            anchors.centerIn: parent
                            text: "Sign in (PKCE)"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: dlg.authTab === 0 ? Font.DemiBold : Font.Medium
                            color: dlg.authTab === 0 ? Theme.text : Theme.muted
                        }
                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: dlg.authTab = 0
                        }
                    }

                    Rectangle {
                        Layout.fillWidth: true
                        Layout.fillHeight: true
                        radius: 8
                        color: dlg.authTab === 1 ? Theme.surfaceTonalHover : "transparent"
                        Text {
                            anchors.centerIn: parent
                            text: "Client ID + Secret"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: dlg.authTab === 1 ? Font.DemiBold : Font.Medium
                            color: dlg.authTab === 1 ? Theme.text : Theme.muted
                        }
                        MouseArea {
                            anchors.fill: parent
                            cursorShape: Qt.PointingHandCursor
                            onClicked: dlg.authTab = 1
                        }
                    }
                }
            }

            // Client ID
            TextField {
                id: clientIdField
                Layout.fillWidth: true
                Layout.preferredHeight: 38
                text: studio ? studio.spotifyClientId : ""
                placeholderText: "Spotify Client ID"
                font.family: Theme.fontMono
                font.pixelSize: 12
                color: Theme.text
                placeholderTextColor: Theme.muted
                leftPadding: 12
                rightPadding: 12
                background: Rectangle {
                    radius: 11
                    color: clientIdField.activeFocus ? Theme.surfaceTonalHover : Theme.surfaceTonal
                    border.width: 1
                    border.color: clientIdField.activeFocus ? Theme.borderGold : Theme.dividerSubtle
                }
            }

            // Client Secret (only for Client Credentials mode)
            TextField {
                id: clientSecretField
                visible: dlg.authTab === 1
                Layout.fillWidth: true
                Layout.preferredHeight: 38
                echoMode: TextInput.Password
                placeholderText: "Spotify Client Secret (public playlists)"
                font.family: Theme.fontMono
                font.pixelSize: 12
                color: Theme.text
                placeholderTextColor: Theme.muted
                leftPadding: 12
                rightPadding: 12
                background: Rectangle {
                    radius: 11
                    color: clientSecretField.activeFocus ? Theme.surfaceTonalHover : Theme.surfaceTonal
                    border.width: 1
                    border.color: clientSecretField.activeFocus ? Theme.borderGold : Theme.dividerSubtle
                }
            }

            // Copyable Redirect URI (only for PKCE mode)
            Rectangle {
                visible: dlg.authTab === 0
                Layout.fillWidth: true
                Layout.preferredHeight: 34
                radius: 10
                color: Theme.surfaceTonal
                border.width: 1
                border.color: Theme.dividerSubtle

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 12
                    anchors.rightMargin: 8
                    spacing: 8

                    Text {
                        Layout.fillWidth: true
                        text: studio ? studio.spotifyRedirectUri : "http://127.0.0.1:43821/callback"
                        font.family: Theme.fontMono
                        font.pixelSize: 11
                        color: Theme.muted
                        elide: Text.ElideMiddle
                    }

                    Rectangle {
                        implicitWidth: copyRow.implicitWidth + 14
                        implicitHeight: 22
                        radius: 6
                        color: copyMa.containsMouse ? Theme.surfaceTonalHover : "transparent"

                        Row {
                            id: copyRow
                            anchors.centerIn: parent
                            spacing: 4
                            AuroraIcon {
                                name: "copy"
                                iconSize: 11
                                color: Theme.goldBright
                                anchors.verticalCenter: parent.verticalCenter
                            }
                            Text {
                                text: "Copy"
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                font.weight: Font.DemiBold
                                color: Theme.goldBright
                                anchors.verticalCenter: parent.verticalCenter
                            }
                        }

                        MouseArea {
                            id: copyMa
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: {
                                if (studio) studio.copyTextToClipboard(studio.spotifyRedirectUri);
                            }
                        }
                    }
                }
            }

            Text {
                visible: dlg.authTab === 0
                Layout.fillWidth: true
                wrapMode: Text.WordWrap
                text: "Add the redirect URI above inside your Spotify Developer app settings, then sign in."
                font.family: Theme.fontSans
                font.pixelSize: 11
                color: Theme.muted
            }

            // Action Buttons
            RowLayout {
                Layout.fillWidth: true
                Layout.topMargin: 2
                spacing: 8

                GoldButton {
                    Layout.fillWidth: true
                    text: (studio && studio.spotifyLoading)
                          ? "Connecting..."
                          : (dlg.authTab === 0 ? "Connect & retry" : "Save & retry")
                    variant: "gold"
                    compact: true
                    enabledBtn: !!(studio && !studio.spotifyLoading && clientIdField.text.trim() !== "" && (dlg.authTab === 0 || clientSecretField.text.trim() !== ""))
                    onClicked: {
                        if (!studio) return;
                        if (dlg.authTab === 0) {
                            studio.connectSpotify(clientIdField.text.trim());
                        } else {
                            studio.saveSpotifyClientCredentials(clientIdField.text.trim(), clientSecretField.text.trim());
                            dlg.forceShowForm = false;
                        }
                    }
                }

                GoldButton {
                    text: "Use CSV"
                    variant: "glass"
                    compact: true
                    onClicked: {
                        dlg.close();
                        dlg.openCsvRequested();
                    }
                }
            }
        }

        // Connected Library State
        ColumnLayout {
            visible: !dlg.showForm
            Layout.fillWidth: true
            spacing: 8

            RowLayout {
                Layout.fillWidth: true
                spacing: 8

                Text {
                    Layout.fillWidth: true
                    text: (studio && studio.spotifyAuthMode === "pkce")
                          ? "Connected via PKCE · Pick a playlist"
                          : "Connected via App Keys"
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    font.weight: Font.DemiBold
                    color: Theme.okGreen
                }

                GoldButton {
                    visible: !!(studio && studio.spotifyHasUserAuth)
                    iconName: "refresh"
                    iconOnly: true
                    variant: "ghost"
                    compact: true
                    onClicked: if (studio) studio.loadSpotifyPlaylists()
                }
                GoldButton {
                    text: "Keys"
                    variant: "ghost"
                    compact: true
                    onClicked: dlg.forceShowForm = true
                }
                GoldButton {
                    text: "Disconnect"
                    variant: "ghost"
                    compact: true
                    onClicked: {
                        if (studio) studio.disconnectSpotify();
                        dlg.forceShowForm = true;
                    }
                }
            }

            // Liked Songs shortcut
            Rectangle {
                visible: !!(studio && studio.spotifyHasUserAuth)
                Layout.fillWidth: true
                Layout.preferredHeight: 50
                radius: 12
                color: likedMa.containsMouse ? Theme.surfaceTonalHover : Theme.surfaceTonal

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 10
                    anchors.rightMargin: 12
                    spacing: 12

                    Rectangle {
                        Layout.preferredWidth: 34
                        Layout.preferredHeight: 34
                        radius: 8
                        gradient: Gradient {
                            orientation: Gradient.Horizontal
                            GradientStop { position: 0.0; color: "#4F46E5" }
                            GradientStop { position: 1.0; color: "#14B8A6" }
                        }
                        AuroraIcon {
                            anchors.centerIn: parent
                            name: "heart"
                            filled: true
                            iconSize: 14
                            color: "#FFFFFF"
                        }
                    }

                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 1
                        Text {
                            text: "Liked Songs"
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            font.weight: Font.DemiBold
                            color: Theme.text
                        }
                        Text {
                            text: "Auto-split into 100-track parts"
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            color: Theme.muted
                        }
                    }

                    AuroraIcon {
                        name: "chevron_right"
                        iconSize: 14
                        color: Theme.muted
                    }
                }

                MouseArea {
                    id: likedMa
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: {
                        if (studio) studio.importSpotifyLikedSongs();
                        dlg.close();
                    }
                }
            }

            // User Playlists List
            ListView {
                visible: !!(studio && studio.spotifyHasUserAuth)
                Layout.fillWidth: true
                Layout.preferredHeight: Math.min(220, Math.max(54, contentHeight))
                clip: true
                spacing: 4
                boundsBehavior: Flickable.StopAtBounds
                model: studio ? studio.spotifyUserPlaylists : []

                ScrollBar.vertical: ScrollBar { policy: ScrollBar.AsNeeded; width: 5 }

                delegate: Rectangle {
                    readonly property int tc: Number(modelData.track_count || 0)
                    readonly property int parts: tc > 100 ? Math.ceil(tc / 100) : 1
                    width: ListView.view ? ListView.view.width : 300
                    height: 48
                    radius: 11
                    color: plMa.containsMouse ? Theme.surfaceTonalHover : "transparent"

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 10
                        anchors.rightMargin: 12
                        spacing: 12

                        Rectangle {
                            Layout.preferredWidth: 32
                            Layout.preferredHeight: 32
                            radius: 7
                            color: Theme.surfaceTonalActive
                            Text {
                                anchors.centerIn: parent
                                text: String(modelData.name || "P").charAt(0).toUpperCase()
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                font.weight: Font.Bold
                                color: Theme.goldBright
                            }
                        }

                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 1
                            Text {
                                Layout.fillWidth: true
                                text: modelData.name || "Playlist"
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.Medium
                                color: Theme.text
                                elide: Text.ElideRight
                            }
                            Text {
                                text: tc + " tracks" + (parts > 1 ? (" · " + parts + " parts") : "")
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                color: Theme.muted
                            }
                        }
                    }

                    MouseArea {
                        id: plMa
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: {
                            if (studio) studio.importSpotifyPlaylist(String(modelData.id || ""), String(modelData.name || ""));
                            dlg.close();
                        }
                    }
                }
            }

            // Hint for app-keys-only mode
            Text {
                visible: !(studio && studio.spotifyHasUserAuth)
                Layout.fillWidth: true
                wrapMode: Text.WordWrap
                text: "App Keys unlock public playlists over 100 tracks. Switch to Sign in (PKCE) to browse your private library and Liked Songs."
                font.family: Theme.fontSans
                font.pixelSize: 12
                color: Theme.muted
            }
        }
    }
}
