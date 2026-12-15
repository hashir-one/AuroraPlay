import QtQuick
import QtQuick.Controls
import QtQuick.Dialogs
import QtQuick.Layouts
import "../theme"
import "../components"

// Android MyProfileScreen Cinema Passport + Desktop Engine Studio
Item {
    id: settingsPage
    property string pwStatusMessage: ""
    property bool pwStatusOk: false

    Component.onCompleted: {
        if (App.authenticated && App.profiles.length === 0) {
            App.loadProfiles();
        }
    }

    Connections {
        target: App
        function onPasswordChangeResult(ok, err) {
            settingsPage.pwStatusOk = ok;
            settingsPage.pwStatusMessage = ok ? "Password updated cleanly." : (err || "Password update failed");
            if (ok) {
                curPw.text = "";
                nextPw.text = "";
            }
        }
    }

    FolderDialog {
        id: dlFolderDialog
        title: "Choose Downloads Folder"
        onAccepted: {
            var p = App.urlToLocalPath(selectedFolder);
            if (p !== "") App.setDownloadDir(p);
        }
    }

    ScrollView {
        id: settingsScroll
        anchors.fill: parent
        contentWidth: availableWidth
        contentHeight: settingsCol.implicitHeight + 36
        clip: true

        ColumnLayout {
            id: settingsCol
            width: Math.min(860, Math.max(320, settingsScroll.availableWidth - 48))
            x: Math.max(24, Math.round((settingsScroll.availableWidth - width) / 2))
            spacing: 18

            Item { Layout.preferredHeight: 6 }

            // Cinema Passport Header Strip matching MyProfileScreen.kt
            RowLayout {
                Layout.fillWidth: true
                spacing: 12

                Column {
                    Layout.fillWidth: true
                    spacing: 2
                    Text {
                        text: "CINEMA PASSPORT"
                        font.family: Theme.fontMono
                        font.pixelSize: 11
                        font.weight: Font.Bold
                        font.letterSpacing: 1.4
                        color: Theme.goldBright
                    }
                    AuroraWordmark {
                        fontSize: 24
                    }
                }

                // Read-only locked connection pill (no URL editing like Android)
                GlassPanel {
                    Layout.preferredHeight: 34
                    Layout.preferredWidth: srvPillRow.implicitWidth + 24
                    panelRadius: 17
                    strong: true
                    accentRim: true

                    Row {
                        id: srvPillRow
                        anchors.centerIn: parent
                        spacing: 7
                        AuroraCrest {
                            emblemSize: 16
                            anchors.verticalCenter: parent.verticalCenter
                        }
                        Text {
                            text: "Connected \u2022 oracle.hxdev.in"
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.textSub
                            anchors.verticalCenter: parent.verticalCenter
                        }
                    }
                }
            }

            // Cinema Passport Identity + Telemetry Grid
            GlassPanel {
                Layout.fillWidth: true
                Layout.preferredHeight: passportCol.implicitHeight + 36
                panelRadius: 22
                strong: true
                accentRim: true

                ColumnLayout {
                    id: passportCol
                    anchors.fill: parent
                    anchors.margins: 18
                    spacing: 16

                    RowLayout {
                        Layout.fillWidth: true
                        spacing: 14

                        ProfileAvatarBadge {
                            badgeSize: 58
                            avatarId: App.activeProfile.avatar_id || "gold_crown"
                            isKids: !!App.activeProfile.is_kids
                            profileName: App.activeProfile.name || App.displayName || "A"
                            highlighted: true
                        }

                        Column {
                            Layout.fillWidth: true
                            spacing: 3
                            Text {
                                text: (App.activeProfile.name || App.displayName || App.username || "Owner")
                                font.family: Theme.fontSans
                                font.pixelSize: 18
                                font.weight: Font.Black
                                color: Theme.text
                            }
                            Text {
                                text: (App.username
                                       ? ((App.username.indexOf(":") >= 0 || App.username.indexOf("@") === 0) ? App.username : ("@" + App.username))
                                       : "Owner Access Key") +
                                      (App.activeProfile.is_kids ? " \u2022 Kids Safe" : " \u2022 Private Viewer")
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                color: Theme.muted
                            }
                        }

                        GoldButton {
                            text: "Switch Profile"
                            variant: "glass"
                            compact: true
                            onClicked: App.switchProfileRequest()
                        }

                        GoldButton {
                            text: App.syncingCatalog ? "Syncing..." : "Sync Catalog"
                            compact: true
                            enabledBtn: !App.syncingCatalog
                            onClicked: App.syncCatalogFromServer()
                        }
                    }

                    // Quick Profile Switcher Strip (in addition to full Profiles manager)
                    Flow {
                        visible: App.profiles.length > 0
                        Layout.fillWidth: true
                        spacing: 8

                        Repeater {
                            model: App.profiles
                            delegate: GlassPanel {
                                readonly property bool isCurrent: !!(App.activeProfile && App.activeProfile.id === modelData.id)
                                height: 34
                                width: profChipRow.implicitWidth + 22
                                panelRadius: 17
                                lightweight: !isCurrent
                                highlighted: isCurrent || chipMouse.containsMouse

                                Row {
                                    id: profChipRow
                                    anchors.centerIn: parent
                                    spacing: 6

                                    ProfileAvatarBadge {
                                        anchors.verticalCenter: parent.verticalCenter
                                        badgeSize: 20
                                        avatarId: modelData.avatar_id || "gold_crown"
                                        isKids: !!modelData.is_kids
                                        profileName: modelData.name || "P"
                                    }
                                    Text {
                                        anchors.verticalCenter: parent.verticalCenter
                                        text: (modelData.name || "Profile") + (modelData.has_pin ? " \u2022 PIN" : "")
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: isCurrent ? Font.Bold : Font.Medium
                                        color: isCurrent ? Theme.goldBright : Theme.textSub
                                    }
                                }

                                MouseArea {
                                    id: chipMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: {
                                        if (isCurrent) return;
                                        if (modelData.has_pin) {
                                            App.switchProfileRequest();
                                        } else {
                                            App.selectProfile(modelData.id, false);
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // 4 Liquid Glass Passport Stat Pills
                    RowLayout {
                        Layout.fillWidth: true
                        spacing: 10

                        Repeater {
                            model: [
                                { lbl: "OFFLINE READY", val: String(App.downloads.completedCount), sub: App.formatBytes(App.downloads.offlineBytes) },
                                { lbl: "ACTIVE QUEUE", val: String(App.downloads.activeCount), sub: "4-conn Range" },
                                { lbl: "MY LIST", val: String(App.myList.length), sub: "Saved titles" },
                                { lbl: "STREAM ENGINE", val: String(App.clusterWorkers || 0), sub: "Bots Ready" }
                            ]
                            delegate: GlassPanel {
                                Layout.fillWidth: true
                                Layout.preferredHeight: 74
                                panelRadius: 14

                                Column {
                                    anchors.centerIn: parent
                                    spacing: 2
                                    Text {
                                        anchors.horizontalCenter: parent.horizontalCenter
                                        text: modelData.lbl
                                        font.family: Theme.fontMono
                                        font.pixelSize: 9
                                        font.weight: Font.Bold
                                        color: Theme.muted
                                    }
                                    Text {
                                        anchors.horizontalCenter: parent.horizontalCenter
                                        text: modelData.val
                                        font.family: Theme.fontSans
                                        font.pixelSize: 20
                                        font.weight: Font.Black
                                        color: Theme.goldBright
                                    }
                                    Text {
                                        anchors.horizontalCenter: parent.horizontalCenter
                                        text: modelData.sub
                                        font.family: Theme.fontMono
                                        font.pixelSize: 10
                                        color: Theme.textSub
                                    }
                                }
                            }
                        }
                    }
                }
            }

            // Glass Theme Switcher
            GlassPanel {
                Layout.fillWidth: true
                Layout.preferredHeight: 104
                panelRadius: 18
                strong: true

                RowLayout {
                    anchors.fill: parent
                    anchors.margins: 18
                    spacing: 16

                    Column {
                        Layout.fillWidth: true
                        spacing: 4
                        Text {
                            text: "Liquid Glass Appearance"
                            font.family: Theme.fontSans
                            font.pixelSize: 15
                            font.weight: Font.Bold
                            color: Theme.text
                        }
                        Text {
                            text: "Switch cleanly between Frosted Pearl Ivory and Smoked Obsidian."
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: Theme.muted
                        }
                    }

                    GoldButton {
                        text: "Frosted Pearl Ivory"
                        variant: !App.isDark ? "gold" : "glass"
                        compact: true
                        onClicked: App.setThemeMode("light")
                    }

                    GoldButton {
                        text: "Smoked Obsidian"
                        variant: App.isDark ? "gold" : "glass"
                        compact: true
                        onClicked: App.setThemeMode("dark")
                    }
                }
            }

            // Playback Engine & Proxy
            GlassPanel {
                Layout.fillWidth: true
                Layout.preferredHeight: 142
                panelRadius: 18
                strong: true

                ColumnLayout {
                    anchors.fill: parent
                    anchors.margins: 18
                    spacing: 10

                    RowLayout {
                        Layout.fillWidth: true
                        Column {
                            Layout.fillWidth: true
                            spacing: 3
                            Text {
                                text: "Playback Engine (Option A)"
                                font.family: Theme.fontSans
                                font.pixelSize: 15
                                font.weight: Font.Bold
                                color: Theme.text
                            }
                            Text {
                                text: App.vlc.available
                                      ? ("External VLC detected: " + App.vlc.vlcPath)
                                      : "External VLC not detected; embedded libmpv handles all formats."
                                font.family: Theme.fontMono
                                font.pixelSize: 11
                                color: Theme.muted
                                elide: Text.ElideMiddle
                                width: parent.width
                            }
                        }

                        GoldButton {
                            text: "Embedded libmpv"
                            variant: App.playerEngine === "mpv" ? "gold" : "glass"
                            compact: true
                            onClicked: App.setPlayerEngine("mpv")
                        }

                        GoldButton {
                            text: "Always VLC"
                            variant: App.playerEngine === "vlc" ? "gold" : "glass"
                            compact: true
                            enabledBtn: App.vlc.available
                            onClicked: App.setPlayerEngine("vlc")
                        }
                    }

                    Text {
                        text: "Local Failover Proxy: http://127.0.0.1:" + App.proxy.port +
                              " \u2022 Active Mirrors: " + App.clusterNodes.length + " node(s)"
                        font.family: Theme.fontMono
                        font.pixelSize: 12
                        color: Theme.goldBright
                    }
                }
            }

            // Offline Downloads Path
            GlassPanel {
                Layout.fillWidth: true
                Layout.preferredHeight: 92
                panelRadius: 18
                strong: true

                RowLayout {
                    anchors.fill: parent
                    anchors.margins: 18
                    spacing: 12

                    Column {
                        Layout.fillWidth: true
                        spacing: 3
                        Text {
                            text: "Offline Download Folder"
                            font.family: Theme.fontSans
                            font.pixelSize: 15
                            font.weight: Font.Bold
                            color: Theme.text
                        }
                        Text {
                            text: App.downloadDir
                            font.family: Theme.fontMono
                            font.pixelSize: 12
                            color: Theme.muted
                            elide: Text.ElideMiddle
                            width: parent.width
                        }
                    }

                    GoldButton {
                        text: "Browse"
                        variant: "glass"
                        compact: true
                        onClicked: dlFolderDialog.open()
                    }
                }
            }

            // Desktop OTA Updates (oracle.hxdev.in /api/app/info)
            GlassPanel {
                Layout.fillWidth: true
                Layout.preferredHeight: updCol.implicitHeight + 36
                panelRadius: 18
                strong: true

                ColumnLayout {
                    id: updCol
                    anchors.fill: parent
                    anchors.margins: 18
                    spacing: 10

                    RowLayout {
                        Layout.fillWidth: true
                        Column {
                            Layout.fillWidth: true
                            spacing: 3
                            Text {
                                text: "AuroraPlay Desktop Updates (v" + App.updater.currentVersion + ")"
                                font.family: Theme.fontSans
                                font.pixelSize: 15
                                font.weight: Font.Bold
                                color: Theme.text
                            }
                            Text {
                                text: App.updater.statusMessage || "Auto-checked with SHA-256 verification"
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                color: App.updater.updateAvailable ? Theme.goldBright : Theme.muted
                                wrapMode: Text.WordWrap
                                width: parent.width
                            }
                        }

                        GoldButton {
                            text: App.updater.checking ? "Checking..." : "Check Updates"
                            variant: "glass"
                            compact: true
                            enabledBtn: !App.updater.checking && !App.updater.downloading
                            onClicked: App.updater.checkForUpdates()
                        }

                        GoldButton {
                            visible: App.updater.updateAvailable
                            text: App.updater.downloading ? "Downloading..." : ("Install v" + App.updater.latestVersion)
                            compact: true
                            enabledBtn: !App.updater.downloading
                            onClicked: App.updater.downloadAndInstall()
                        }
                    }

                    Rectangle {
                        visible: App.updater.downloading
                        Layout.fillWidth: true
                        height: 6
                        radius: 3
                        color: Theme.border
                        Rectangle {
                            height: parent.height
                            radius: 3
                            width: parent.width * App.updater.downloadProgress
                            gradient: Gradient {
                                orientation: Gradient.Horizontal
                                GradientStop { position: 0.0; color: Theme.ctaStart }
                                GradientStop { position: 1.0; color: Theme.ctaEnd }
                            }
                        }
                    }
                }
            }

            // Account Security & Sign Out
            GlassPanel {
                Layout.fillWidth: true
                Layout.preferredHeight: accCol.implicitHeight + 36
                panelRadius: 18
                strong: true

                ColumnLayout {
                    id: accCol
                    anchors.fill: parent
                    anchors.margins: 18
                    spacing: 12

                    RowLayout {
                        Layout.fillWidth: true
                        Column {
                            Layout.fillWidth: true
                            spacing: 2
                            Text {
                                text: "Account Security"
                                font.family: Theme.fontSans
                                font.pixelSize: 15
                                font.weight: Font.Bold
                                color: Theme.text
                            }
                            Text {
                                text: "Manage your viewer credentials or sign out of this PC."
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                color: Theme.muted
                            }
                        }

                        GoldButton {
                            text: "Sign Out"
                            variant: "danger"
                            compact: true
                            onClicked: App.logout()
                        }
                    }

                    RowLayout {
                        visible: App.canChangePassword
                        Layout.fillWidth: true
                        spacing: 8

                        TextField {
                            id: curPw
                            Layout.fillWidth: true
                            Layout.preferredHeight: 38
                            echoMode: TextInput.Password
                            placeholderText: "Current password"
                            placeholderTextColor: Theme.muted
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            color: Theme.text
                            leftPadding: 12
                            background: Rectangle { radius: 10; color: Theme.glass; border.width: 1; border.color: Theme.border }
                        }

                        TextField {
                            id: nextPw
                            Layout.fillWidth: true
                            Layout.preferredHeight: 38
                            echoMode: TextInput.Password
                            placeholderText: "New password (4+ chars)"
                            placeholderTextColor: Theme.muted
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            color: Theme.text
                            leftPadding: 12
                            background: Rectangle { radius: 10; color: Theme.glass; border.width: 1; border.color: Theme.border }
                        }

                        GoldButton {
                            text: "Update Password"
                            compact: true
                            onClicked: {
                                settingsPage.pwStatusMessage = "";
                                App.changePassword(curPw.text, nextPw.text);
                            }
                        }
                    }

                    Text {
                        visible: settingsPage.pwStatusMessage !== ""
                        Layout.fillWidth: true
                        text: settingsPage.pwStatusMessage
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: settingsPage.pwStatusOk ? Theme.okGreen : Theme.dangerRed
                    }
                }
            }

            Item { Layout.preferredHeight: 24 }
        }
    }

    SmoothScrollBehavior {
        anchors.fill: settingsScroll
        target: settingsScroll.contentItem
    }
}
