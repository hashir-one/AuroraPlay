import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

// Calm Categorized Preferences Studio (Left nav rail + focused single-topic panels)
Item {
    id: settingsPage
    property string activeCategory: "appearance" // "account" | "appearance" | "playback" | "downloads" | "updates"
    property string pwStatusMessage: ""
    property bool pwStatusOk: false
    property bool showApiOverride: false
    property bool showAddBotToken: false
    property bool manageBots: false
    property bool confirmUnlink: false
    property bool confirmDriveReset: false
    Timer {
        id: confirmUnlinkResetTimer
        interval: 4500
        onTriggered: settingsPage.confirmUnlink = false
    }
    Timer {
        id: confirmDriveResetTimer
        interval: 4500
        onTriggered: settingsPage.confirmDriveReset = false
    }

    function formatPersonalBotLabel(rawId, idx) {
        var s = String(rawId || "").trim();
        if (s === "" ) return "Bot " + (idx + 1);
        if (s.toLowerCase() === "bot-primary") return "Primary Bot";
        var cleaned = s.replace(/^bot-/i, "");
        return "Bot " + cleaned;
    }

    signal openDownloadFolderRequested()
    signal openMp3FolderRequested()
    signal openPersonalWizardRequested()
    signal openPersonalPairingRequested(int tab)
    signal openDriveSetupRequested()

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

    component SettingRow: ColumnLayout {
        id: sRow
        property string title: ""
        property string subtitle: ""
        default property alias control: slot.data
        Layout.fillWidth: true
        spacing: 0

        RowLayout {
            Layout.fillWidth: true
            Layout.topMargin: 12
            Layout.bottomMargin: 12
            spacing: 16

            Column {
                Layout.fillWidth: true
                spacing: 2
                Text {
                    width: parent.width
                    text: sRow.title
                    font.family: Theme.fontSans
                    font.pixelSize: 13
                    font.weight: Font.Bold
                    color: Theme.text
                    elide: Text.ElideRight
                }
                Text {
                    width: parent.width
                    wrapMode: Text.WordWrap
                    text: sRow.subtitle
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    color: Theme.muted
                }
            }

            RowLayout {
                id: slot
                Layout.alignment: Qt.AlignVCenter
                spacing: 6
            }
        }

        Rectangle {
            Layout.fillWidth: true
            Layout.preferredHeight: 1
            color: Theme.dividerSubtle
        }
    }

    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: 28
        anchors.rightMargin: 28
        anchors.topMargin: 20
        anchors.bottomMargin: 16
        spacing: 26

        // Left Category Navigation Rail
        ColumnLayout {
            Layout.preferredWidth: 200
            Layout.fillHeight: true
            spacing: 4

            Text {
                text: "Settings"
                font.family: Theme.fontSans
                font.pixelSize: 21
                font.weight: Font.Black
                color: Theme.text
                Layout.leftMargin: 10
                Layout.bottomMargin: 10
            }

            Repeater {
                model: [
                    { id: "account", label: "Account & Profiles", icon: "users" },
                    { id: "appearance", label: "Appearance", icon: "sun" },
                    { id: "playback", label: "Playback & Cluster", icon: "play" },
                    { id: "drive", label: "AuroraDrive", icon: "folder" },
                    { id: "downloads", label: "Downloads", icon: "download" },
                    { id: "updates", label: "Updates & About", icon: "activity" }
                ]
                delegate: Rectangle {
                    readonly property bool isSel: settingsPage.activeCategory === modelData.id
                    Layout.fillWidth: true
                    Layout.preferredHeight: 36
                    radius: 10
                    color: isSel ? Theme.surfaceTonalActive : (catHover.containsMouse ? Theme.surfaceTonalHover : "transparent")

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 10
                        anchors.rightMargin: 10
                        spacing: 9

                        AuroraIcon {
                            name: modelData.icon
                            iconSize: 14
                            color: isSel ? Theme.goldBright : Theme.muted
                            Layout.preferredWidth: 14
                            Layout.preferredHeight: 14
                        }
                        Text {
                            text: modelData.label
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            font.weight: isSel ? Font.Bold : Font.Medium
                            color: isSel ? Theme.text : Theme.textSub
                            Layout.fillWidth: true
                            elide: Text.ElideRight
                        }
                        Rectangle {
                            visible: modelData.id === "updates" && App.updater.updateAvailable
                            width: 7
                            height: 7
                            radius: 4
                            color: Theme.gold
                        }
                        Rectangle {
                            visible: modelData.id === "drive" && App.drive && App.drive.configured && (!App.drive.webClientRunning || App.drive.webClientNeedsRaise)
                            width: 7
                            height: 7
                            radius: 4
                            color: Theme.warnAmber
                        }
                    }

                    MouseArea {
                        id: catHover
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: {
                            settingsPage.activeCategory = modelData.id;
                            if (modelData.id === "drive" && App.drive) {
                                App.drive.ensureDaemonAttached();
                                App.drive.refreshAll();
                            }
                        }
                    }
                }
            }

            Item { Layout.fillHeight: true }
        }

        Rectangle {
            Layout.fillHeight: true
            Layout.preferredWidth: 1
            color: Theme.dividerSubtle
        }

        // Right Focused Category Canvas
        ScrollView {
            id: rightScroll
            Layout.fillWidth: true
            Layout.fillHeight: true
            contentWidth: availableWidth
            clip: true

            ColumnLayout {
                width: Math.min(680, Math.max(320, rightScroll.availableWidth - 16))
                spacing: 8

                // === CATEGORY: APPEARANCE ===
                ColumnLayout {
                    visible: settingsPage.activeCategory === "appearance"
                    Layout.fillWidth: true
                    spacing: 4

                    Text {
                        text: "Appearance"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        text: "Tune surface theme, background calm, and poster density."
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.muted
                        Layout.bottomMargin: 8
                    }

                    SettingRow {
                        title: "Surface Theme"
                        subtitle: "Choose Warm Frosted Pearl Ivory or Smoked Obsidian."
                        GoldButton {
                            text: "Pearl Ivory"
                            variant: !App.isDark ? "gold" : "ghost"
                            compact: true
                            onClicked: App.setThemeMode("light")
                        }
                        GoldButton {
                            text: "Obsidian"
                            variant: App.isDark ? "gold" : "ghost"
                            compact: true
                            onClicked: App.setThemeMode("dark")
                        }
                    }

                    SettingRow {
                        title: "Ambient Mesh Grid"
                        subtitle: "Off by default for a calm, uncrowded cinema canvas."
                        Switch {
                            checked: Theme.showAmbientMesh
                            onToggled: Theme.showAmbientMesh = checked
                        }
                    }

                    SettingRow {
                        title: "Catalog Card Density"
                        subtitle: "Default poster sizing across Movies, TV Series, and My List."
                        GoldButton {
                            text: "Compact"
                            variant: Theme.cardDensity === "compact" ? "gold" : "ghost"
                            compact: true
                            onClicked: Theme.cardDensity = "compact"
                        }
                        GoldButton {
                            text: "Standard"
                            variant: Theme.cardDensity === "standard" ? "gold" : "ghost"
                            compact: true
                            onClicked: Theme.cardDensity = "standard"
                        }
                        GoldButton {
                            text: "Cozy"
                            variant: Theme.cardDensity === "cozy" ? "gold" : "ghost"
                            compact: true
                            onClicked: Theme.cardDensity = "cozy"
                        }
                    }
                }

                // === CATEGORY: ACCOUNT & PROFILES ===
                ColumnLayout {
                    visible: settingsPage.activeCategory === "account"
                    Layout.fillWidth: true
                    spacing: 12

                    Text {
                        text: "Account & Profiles"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                    }

                    GlassPanel {
                        Layout.fillWidth: true
                        Layout.preferredHeight: passRow.implicitHeight + 28
                        panelRadius: 14
                        elevation: "tonal"

                        RowLayout {
                            id: passRow
                            anchors.left: parent.left
                            anchors.right: parent.right
                            anchors.top: parent.top
                            anchors.margins: 14
                            spacing: 14

                            ProfileAvatarBadge {
                                badgeSize: 48
                                avatarId: App.activeProfile.avatar_id || "gold_crown"
                                isKids: !!App.activeProfile.is_kids
                                profileName: App.activeProfile.name || "A"
                                highlighted: true
                            }

                            Column {
                                Layout.fillWidth: true
                                spacing: 2
                                Text {
                                    text: App.activeProfile.name || App.displayName || App.username || "Owner"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 16
                                    font.weight: Font.Black
                                    color: Theme.text
                                }
                                Text {
                                    text: "Connected \u2022 oracle.hxdev.in \u2022 " + (App.activeProfile.is_kids ? "Kids Safe" : "Private Viewer")
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    color: Theme.muted
                                }
                            }

                            GoldButton {
                                text: "Switch Profile"
                                variant: "ghost"
                                compact: true
                                onClicked: App.switchProfileRequest()
                            }
                            GoldButton {
                                text: "Sign Out"
                                variant: "danger"
                                compact: true
                                onClicked: App.logout()
                            }
                        }
                    }

                    // Quick Switcher Pills
                    Flow {
                        visible: App.profiles.length > 0
                        Layout.fillWidth: true
                        spacing: 8
                        Repeater {
                            model: App.profiles
                            delegate: GoldButton {
                                readonly property bool isCurrent: !!(App.activeProfile && App.activeProfile.id === modelData.id)
                                text: (modelData.name || "Profile") + (modelData.has_pin ? " \u2022 PIN" : "")
                                variant: isCurrent ? "gold" : "ghost"
                                compact: true
                                onClicked: {
                                    if (isCurrent) return;
                                    if (modelData.has_pin) App.switchProfileRequest();
                                    else App.selectProfile(modelData.id, false);
                                }
                            }
                        }
                    }

                    // Password Update Form
                    ColumnLayout {
                        visible: App.canChangePassword
                        Layout.fillWidth: true
                        Layout.topMargin: 8
                        spacing: 10

                        Text {
                            text: "Change Password"
                            font.family: Theme.fontSans
                            font.pixelSize: 14
                            font.weight: Font.Bold
                            color: Theme.text
                        }

                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 8
                            TextField {
                                id: curPw
                                Layout.fillWidth: true
                                Layout.preferredHeight: 36
                                echoMode: TextInput.Password
                                placeholderText: "Current password"
                                color: Theme.text
                                leftPadding: 12
                                background: Rectangle { radius: 10; color: Theme.surfaceTonal; border.width: curPw.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                            }
                            TextField {
                                id: nextPw
                                Layout.fillWidth: true
                                Layout.preferredHeight: 36
                                echoMode: TextInput.Password
                                placeholderText: "New password (4+ chars)"
                                color: Theme.text
                                leftPadding: 12
                                background: Rectangle { radius: 10; color: Theme.surfaceTonal; border.width: nextPw.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                            }
                            GoldButton {
                                text: "Update"
                                compact: true
                                onClicked: {
                                    settingsPage.pwStatusMessage = "";
                                    App.changePassword(curPw.text, nextPw.text);
                                }
                            }
                        }

                        Text {
                            visible: settingsPage.pwStatusMessage !== ""
                            text: settingsPage.pwStatusMessage
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: settingsPage.pwStatusOk ? Theme.okGreen : Theme.dangerRed
                        }
                    }
                }

                // === CATEGORY: PLAYBACK & CLUSTER ===
                ColumnLayout {
                    visible: settingsPage.activeCategory === "playback"
                    Layout.fillWidth: true
                    spacing: 4

                    Text {
                        text: "Playback & Cluster"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                        Layout.bottomMargin: 6
                    }

                    SettingRow {
                        title: "Video Player Engine"
                        subtitle: "Embedded libmpv (Failover Proxy 127.0.0.1:" + App.proxy.port + ") or external VLC."
                        GoldButton {
                            text: "libmpv"
                            variant: App.playerEngine === "mpv" ? "gold" : "ghost"
                            compact: true
                            onClicked: App.setPlayerEngine("mpv")
                        }
                        GoldButton {
                            text: "VLC"
                            variant: App.playerEngine === "vlc" ? "gold" : "ghost"
                            compact: true
                            enabledBtn: App.vlc.available
                            onClicked: App.setPlayerEngine("vlc")
                        }
                    }

                    SettingRow {
                        title: "Cluster Streaming Mode"
                        subtitle: App.clusterWorkers + " worker bots \u2022 " + App.clusterNodes.length + " mirror node(s) online."
                        GoldButton {
                            text: "Balanced"
                            variant: (App.multiServerMode || "balanced") === "balanced" ? "gold" : "ghost"
                            compact: true
                            onClicked: App.setMultiServerMode("balanced")
                        }
                        GoldButton {
                            text: "Turbo"
                            variant: App.multiServerMode === "turbo" ? "gold" : "ghost"
                            compact: true
                            onClicked: App.setMultiServerMode("turbo")
                        }
                        GoldButton {
                            text: "Single"
                            variant: App.multiServerMode === "single" ? "gold" : "ghost"
                            compact: true
                            onClicked: App.setMultiServerMode("single")
                        }
                    }

                    SettingRow {
                        title: "Library Sync"
                        subtitle: "Pull latest indexed Telegram titles from the server."
                        GoldButton {
                            text: App.syncingCatalog ? "Syncing..." : "Sync Catalog"
                            variant: "ghost"
                            compact: true
                            enabledBtn: !App.syncingCatalog
                            onClicked: App.syncCatalogFromServer()
                        }
                    }

                    // === PERSONAL CHANNEL BRIDGE ===
                    GlassPanel {
                        Layout.fillWidth: true
                        Layout.topMargin: 12
                        Layout.preferredHeight: pcCol.implicitHeight + 32
                        panelRadius: 16
                        elevation: "tonal"
                        accentRim: !!(App.personal && App.personal.linked && App.personal.sidecarReady)

                        ColumnLayout {
                            id: pcCol
                            anchors.left: parent.left
                            anchors.right: parent.right
                            anchors.top: parent.top
                            anchors.margins: 16
                            spacing: 12

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 10
                                Rectangle {
                                    width: 10
                                    height: 10
                                    radius: 5
                                    color: (App.personal && App.personal.linked && App.personal.sidecarReady)
                                           ? Theme.okGreen
                                           : ((App.personal && App.personal.linked) ? Theme.warnAmber : Theme.muted)
                                }
                                Column {
                                    Layout.fillWidth: true
                                    spacing: 2
                                    Text {
                                        text: "Personal Channel Bridge"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 15
                                        font.weight: Font.Black
                                        color: Theme.text
                                    }
                                    Text {
                                        width: parent.width
                                        wrapMode: Text.WordWrap
                                        text: (App.personal && App.personal.linked)
                                              ? ((App.personal.channelTitle || ("Channel #" + App.personal.channelId)) +
                                                 " \u2022 " + App.personal.botCount + " bot(s) \u2022 " +
                                                 App.personal.cachedLibraryCount + " mapped item(s)")
                                              : "Offload streaming bandwidth to your own private Telegram channel & bot(s)."
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        color: Theme.muted
                                    }
                                }
                                GoldButton {
                                    text: "Setup / Reconnect"
                                    iconName: "link"
                                    compact: true
                                    onClicked: settingsPage.openPersonalWizardRequested()
                                }
                            }

                            // Admin quarantine banner
                            Rectangle {
                                visible: !!(App.personal && App.personal.adminQuarantined)
                                Layout.fillWidth: true
                                Layout.preferredHeight: qTxt.implicitHeight + 14
                                radius: 10
                                color: Qt.rgba(0.86, 0.15, 0.15, 0.14)
                                Text {
                                    id: qTxt
                                    anchors.left: parent.left
                                    anchors.right: parent.right
                                    anchors.top: parent.top
                                    anchors.margins: 7
                                    wrapMode: Text.WordWrap
                                    text: "Catalog auto-sync paused by administrator" +
                                          ((App.personal && App.personal.quarantineReason) ? (": " + App.personal.quarantineReason) : ".")
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    font.weight: Font.Bold
                                    color: Theme.dangerRed
                                }
                            }

                            // Live sidecar bot health dots + optional remove mode
                            Flow {
                                visible: !!(App.personal && App.personal.botStatuses.length > 0)
                                Layout.fillWidth: true
                                spacing: 8
                                Repeater {
                                    model: App.personal ? App.personal.botStatuses : []
                                    delegate: Rectangle {
                                        height: 26
                                        width: bRow.implicitWidth + 16
                                        radius: 13
                                        color: modelData.healthy ? Theme.okBg : Theme.surfaceTonal
                                        Row {
                                            id: bRow
                                            anchors.centerIn: parent
                                            spacing: 6
                                            Rectangle {
                                                anchors.verticalCenter: parent.verticalCenter
                                                width: 6; height: 6; radius: 3
                                                color: modelData.healthy ? Theme.okGreen : Theme.warnAmber
                                            }
                                            Text {
                                                anchors.verticalCenter: parent.verticalCenter
                                                text: settingsPage.formatPersonalBotLabel(modelData.id, index) +
                                                      (modelData.healthy ? " \u2022 Ready" : " \u2022 Offline") +
                                                      (modelData.active_streams > 0 ? (" \u2022 " + modelData.active_streams + " active") : "")
                                                font.family: Theme.fontMono
                                                font.pixelSize: 10
                                                color: Theme.textSub
                                            }
                                            Item {
                                                visible: settingsPage.manageBots && !!(App.personal && App.personal.botCount > 1)
                                                width: 14
                                                height: 14
                                                anchors.verticalCenter: parent.verticalCenter
                                                Text {
                                                    anchors.centerIn: parent
                                                    text: "\u00D7"
                                                    font.family: Theme.fontMono
                                                    font.pixelSize: 13
                                                    font.weight: Font.Bold
                                                    color: Theme.dangerRed
                                                }
                                                MouseArea {
                                                    anchors.fill: parent
                                                    cursorShape: Qt.PointingHandCursor
                                                    onClicked: if (App.personal) App.personal.removeBotAt(index)
                                                }
                                            }
                                        }
                                    }
                                }
                            }

                            // Deferred @BotFather bot-creation cooldown queue banner
                            Rectangle {
                                visible: !!(App.personal && App.personal.pendingBotsActive)
                                Layout.fillWidth: true
                                Layout.preferredHeight: queueCol.implicitHeight + 16
                                radius: 10
                                color: Qt.rgba(0.96, 0.62, 0.04, 0.14)
                                border.width: 1
                                border.color: Theme.borderGold
                                ColumnLayout {
                                    id: queueCol
                                    anchors.left: parent.left
                                    anchors.right: parent.right
                                    anchors.top: parent.top
                                    anchors.margins: 8
                                    spacing: 6
                                    Text {
                                        Layout.fillWidth: true
                                        wrapMode: Text.WordWrap
                                        text: {
                                            if (!App.personal) return "";
                                            var rem = App.personal.pendingBotsRemaining;
                                            var sec = App.personal.pendingBotsCountdownSec;
                                            var tgt = App.personal.pendingBotsTarget;
                                            var mm = Math.floor(sec / 60);
                                            var ss = sec % 60;
                                            var hh = Math.floor(mm / 60);
                                            mm = mm % 60;
                                            var pad = function(n) { return n < 10 ? ("0" + n) : String(n); };
                                            var ts = hh > 0 ? (hh + "h " + pad(mm) + "m " + pad(ss) + "s") : (pad(mm) + ":" + pad(ss));
                                            if (App.personal.pendingBotsNeedsAuth) {
                                                return "Bot queue paused (" + rem + " remaining, target " + tgt + ") \u2014 reconnect to auto-create remaining bot(s).";
                                            }
                                            if (sec > 0) {
                                                return "@BotFather cooldown: auto-creating " + rem + " remaining bot(s) (target " + tgt + ") in " + ts;
                                            }
                                            return "Cooldown finished \u2014 preparing to create " + rem + " remaining bot(s)...";
                                        }
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: Font.Bold
                                        color: Theme.warnAmber
                                    }
                                    Text {
                                        visible: !!(App.personal && App.personal.pendingBotsReason !== "")
                                        Layout.fillWidth: true
                                        wrapMode: Text.WordWrap
                                        text: App.personal ? App.personal.pendingBotsReason : ""
                                        font.family: Theme.fontMono
                                        font.pixelSize: 10
                                        color: Theme.textSub
                                    }
                                    Flow {
                                        Layout.fillWidth: true
                                        spacing: 8
                                        GoldButton {
                                            visible: !!(App.personal && App.personal.hasSavedUserSession && !App.personal.autoActive)
                                            text: "Retry Now"
                                            iconName: "refresh"
                                            variant: "gold"
                                            compact: true
                                            onClicked: if (App.personal) App.personal.retryPendingBotsNow()
                                        }
                                        GoldButton {
                                            visible: !!(App.personal && (!App.personal.hasSavedUserSession || App.personal.pendingBotsNeedsAuth))
                                            text: "Reconnect & Resume"
                                            iconName: "bolt"
                                            variant: "gold"
                                            compact: true
                                            onClicked: settingsPage.openPersonalWizardRequested()
                                        }
                                        GoldButton {
                                            text: "Cancel Queue"
                                            variant: "ghost"
                                            compact: true
                                            onClicked: if (App.personal) App.personal.cancelPendingBotsQueue()
                                        }
                                    }
                                }
                            }

                            // Saved Telegram session + live add-bot progress banner
                            RowLayout {
                                visible: !!(App.personal && App.personal.linked && (App.personal.hasSavedUserSession || App.personal.autoActive))
                                Layout.fillWidth: true
                                spacing: 8
                                Rectangle {
                                    height: 22
                                    width: sessLbl.implicitWidth + 14
                                    radius: 11
                                    color: Theme.okBg
                                    visible: !!(App.personal && App.personal.hasSavedUserSession)
                                    Text {
                                        id: sessLbl
                                        anchors.centerIn: parent
                                        text: "Saved session (DPAPI)"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 10
                                        color: Theme.okGreen
                                    }
                                }
                                Text {
                                    visible: !!(App.personal && App.personal.autoActive)
                                    Layout.fillWidth: true
                                    elide: Text.ElideRight
                                    text: App.personal ? App.personal.autoMessage : ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    color: Theme.goldBright
                                }
                                Item { Layout.fillWidth: true; visible: !(App.personal && App.personal.autoActive) }
                                GoldButton {
                                    visible: !!(App.personal && App.personal.autoActive)
                                    text: "Cancel"
                                    variant: "ghost"
                                    compact: true
                                    onClicked: if (App.personal) App.personal.cancelAutoSetup()
                                }
                                GoldButton {
                                    visible: !!(App.personal && App.personal.hasSavedUserSession && !App.personal.autoActive)
                                    text: "Log Out Session"
                                    variant: "ghost"
                                    compact: true
                                    onClicked: if (App.personal) App.personal.logoutSavedUserSession()
                                }
                            }

                            Text {
                                visible: !!(App.personal && App.personal.linked && App.personal.autoError !== "")
                                Layout.fillWidth: true
                                wrapMode: Text.WordWrap
                                text: App.personal ? App.personal.autoError : ""
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                color: Theme.dangerRed
                            }

                            // Quick inline + Add Bot Token input (keeps existing bots untouched!)
                            RowLayout {
                                visible: settingsPage.showAddBotToken
                                Layout.fillWidth: true
                                spacing: 8
                                TextField {
                                    id: addBotTokField
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 34
                                    echoMode: TextInput.Password
                                    placeholderText: "Paste extra bot token from @BotFather (must be Admin in channel)"
                                    placeholderTextColor: Theme.muted
                                    color: Theme.text
                                    leftPadding: 10
                                    onAccepted: {
                                        if (text.trim() !== "" && App.personal) {
                                            App.personal.addManualBotToken(text);
                                            text = "";
                                            settingsPage.showAddBotToken = false;
                                        }
                                    }
                                    background: Rectangle { radius: 8; color: Theme.surfaceTonal; border.width: addBotTokField.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                                }
                                GoldButton {
                                    text: "Add"
                                    compact: true
                                    enabledBtn: addBotTokField.text.trim() !== ""
                                    onClicked: {
                                        if (App.personal) App.personal.addManualBotToken(addBotTokField.text);
                                        addBotTokField.text = "";
                                        settingsPage.showAddBotToken = false;
                                    }
                                }
                            }

                            // Routing mode segmented control
                            RowLayout {
                                visible: !!(App.personal && App.personal.linked)
                                Layout.fillWidth: true
                                spacing: 6
                                Column {
                                    Layout.fillWidth: true
                                    spacing: 2
                                    Text { text: "Routing Mode"; font.family: Theme.fontSans; font.pixelSize: 12; font.weight: Font.Bold; color: Theme.text }
                                    Text {
                                        text: "Forwards used: " + App.personal.quotaHourUsed + "/" + App.personal.quotaHourLimit +
                                              " hr \u2022 " + App.personal.quotaDayUsed + "/" + App.personal.quotaDayLimit + " day"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 10
                                        color: Theme.muted
                                    }
                                }
                                Rectangle {
                                    height: 36
                                    width: segRow.implicitWidth + 6
                                    radius: 11
                                    color: Theme.surfaceTonal
                                    RowLayout {
                                        id: segRow
                                        anchors.centerIn: parent
                                        spacing: 2
                                        GoldButton {
                                            text: "Auto"
                                            variant: (App.personal && App.personal.routingMode === "auto") ? "gold" : "ghost"
                                            compact: true
                                            onClicked: if (App.personal) App.personal.setRoutingMode("auto")
                                        }
                                        GoldButton {
                                            text: "Strict Personal"
                                            variant: (App.personal && App.personal.routingMode === "strict") ? "gold" : "ghost"
                                            compact: true
                                            onClicked: if (App.personal) App.personal.setRoutingMode("strict")
                                        }
                                        GoldButton {
                                            text: "Server Only"
                                            variant: (App.personal && App.personal.routingMode === "server") ? "gold" : "ghost"
                                            compact: true
                                            onClicked: if (App.personal) App.personal.setRoutingMode("server")
                                        }
                                    }
                                }
                            }

                            Rectangle {
                                visible: !!(App.personal && App.personal.linked)
                                Layout.fillWidth: true
                                Layout.preferredHeight: 1
                                color: Theme.dividerSubtle
                            }

                            // Bot Pool actions row
                            Flow {
                                visible: !!(App.personal && App.personal.linked)
                                Layout.fillWidth: true
                                spacing: 8
                                GoldButton {
                                    text: (App.personal && App.personal.autoActive) ? "Adding Bot..." : "+ Add Bot (Auto)"
                                    iconName: "bolt"
                                    variant: "gold"
                                    compact: true
                                    visible: !!(App.personal && App.personal.linked && App.personal.hasSavedUserSession)
                                    enabledBtn: !(App.personal && App.personal.autoActive)
                                    onClicked: if (App.personal) App.personal.addBotsAuto(1)
                                }
                                GoldButton {
                                    text: "+2 Bots (Auto)"
                                    iconName: "bolt"
                                    variant: "glass"
                                    compact: true
                                    visible: !!(App.personal && App.personal.linked && App.personal.hasSavedUserSession)
                                    enabledBtn: !(App.personal && App.personal.autoActive)
                                    onClicked: if (App.personal) App.personal.addBotsAuto(2)
                                }
                                GoldButton {
                                    text: settingsPage.showAddBotToken ? "Hide Token Input" : "+ Add Bot Token"
                                    iconName: "plus"
                                    variant: "glass"
                                    compact: true
                                    visible: !!(App.personal && App.personal.linked)
                                    onClicked: settingsPage.showAddBotToken = !settingsPage.showAddBotToken
                                }
                                GoldButton {
                                    text: settingsPage.manageBots ? "Done Editing" : "Manage Bots"
                                    variant: "ghost"
                                    compact: true
                                    visible: !!(App.personal && App.personal.linked && App.personal.botCount > 1)
                                    onClicked: settingsPage.manageBots = !settingsPage.manageBots
                                }
                            }

                            // Device Pairing & Maintenance actions row
                            Flow {
                                Layout.fillWidth: true
                                spacing: 8
                                GoldButton {
                                    text: "Export / Pair Device"
                                    iconName: "device"
                                    variant: "glass"
                                    compact: true
                                    visible: !!(App.personal && App.personal.linked)
                                    onClicked: settingsPage.openPersonalPairingRequested(0)
                                }
                                GoldButton {
                                    text: "Import Bundle"
                                    iconName: "download"
                                    variant: "ghost"
                                    compact: true
                                    onClicked: settingsPage.openPersonalPairingRequested(1)
                                }
                                GoldButton {
                                    text: "Recover Index"
                                    iconName: "refresh"
                                    variant: "ghost"
                                    compact: true
                                    visible: !!(App.personal && App.personal.linked)
                                    onClicked: if (App.personal) App.personal.recoverLibraryFromPinnedIndex()
                                }
                                GoldButton {
                                    text: settingsPage.confirmUnlink ? "Confirm Unlink" : "Unlink"
                                    variant: "danger"
                                    compact: true
                                    visible: !!(App.personal && App.personal.linked)
                                    onClicked: {
                                        if (!settingsPage.confirmUnlink) {
                                            settingsPage.confirmUnlink = true;
                                            confirmUnlinkResetTimer.restart();
                                            return;
                                        }
                                        confirmUnlinkResetTimer.stop();
                                        settingsPage.confirmUnlink = false;
                                        if (App.personal) App.personal.unlinkChannel();
                                    }
                                }
                            }

                            // Collapsible API ID / Hash override
                            GoldButton {
                                text: settingsPage.showApiOverride ? "Hide API ID / Hash Override" : "Telegram API ID / Hash Override"
                                variant: "ghost"
                                compact: true
                                onClicked: {
                                    settingsPage.showApiOverride = !settingsPage.showApiOverride;
                                    if (settingsPage.showApiOverride && App.personal && App.personal.apiIdOverride > 0) {
                                        sApiId.text = String(App.personal.apiIdOverride);
                                    }
                                }
                            }

                            RowLayout {
                                visible: settingsPage.showApiOverride
                                Layout.fillWidth: true
                                spacing: 8
                                TextField {
                                    id: sApiId
                                    Layout.preferredWidth: 130
                                    Layout.preferredHeight: 34
                                    placeholderText: "API ID"
                                    placeholderTextColor: Theme.muted
                                    inputMethodHints: Qt.ImhDigitsOnly
                                    color: Theme.text
                                    leftPadding: 10
                                    background: Rectangle { radius: 8; color: Theme.surfaceTonal; border.width: sApiId.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                                }
                                TextField {
                                    id: sApiHash
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 34
                                    echoMode: TextInput.Password
                                    placeholderText: (App.personal && App.personal.hasApiHashOverride) ? "Saved in DPAPI — enter new to replace" : "API Hash"
                                    placeholderTextColor: Theme.muted
                                    color: Theme.text
                                    leftPadding: 10
                                    background: Rectangle { radius: 8; color: Theme.surfaceTonal; border.width: sApiHash.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                                }
                                GoldButton {
                                    text: "Save"
                                    compact: true
                                    onClicked: {
                                        if (App.personal) {
                                            App.personal.saveApiKeys(parseInt(sApiId.text.trim() || "0", 10), sApiHash.text.trim());
                                            sApiHash.text = "";
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                // === CATEGORY: AURORADRIVE ===
                ColumnLayout {
                    visible: settingsPage.activeCategory === "drive"
                    Layout.fillWidth: true
                    spacing: 10

                    Text {
                        text: "AuroraDrive"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        text: "Manage private vault connection, Windows drive mount, cache, and maintenance."
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.muted
                        Layout.bottomMargin: 4
                    }

                    // Vault Connection Card
                    GlassPanel {
                        Layout.fillWidth: true
                        Layout.preferredHeight: drvCardCol.implicitHeight + 32
                        panelRadius: 16
                        elevation: "tonal"
                        accentRim: !!(App.drive && App.drive.configured)

                        ColumnLayout {
                            id: drvCardCol
                            anchors.left: parent.left; anchors.right: parent.right; anchors.top: parent.top
                            anchors.margins: 16
                            spacing: 10

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 10

                                Rectangle {
                                    width: 10; height: 10; radius: 5
                                    color: (App.drive && App.drive.configured && App.drive.ready)
                                           ? Theme.okGreen
                                           : ((App.drive && App.drive.configured) ? Theme.warnAmber : Theme.muted)
                                }
                                Column {
                                    Layout.fillWidth: true
                                    spacing: 2
                                    Text {
                                        width: parent.width
                                        elide: Text.ElideRight
                                        text: (App.drive && App.drive.configured)
                                              ? (App.drive.channelTitle || "AuroraDrive Vault")
                                              : "Not Connected"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 14
                                        font.weight: Font.Bold
                                        color: Theme.text
                                    }
                                    Text {
                                        width: parent.width
                                        elide: Text.ElideRight
                                        text: (App.drive && App.drive.configured)
                                              ? ("Channel " + App.drive.channelId + " \u2022 " + App.drive.botCount + " bot(s) \u2022 " + App.drive.fileCount + " files \u2022 " + App.formatBytes(App.drive.totalStoredBytes))
                                              : "Dedicated private Telegram channel isolated from your movie catalog."
                                        font.family: Theme.fontMono
                                        font.pixelSize: 11
                                        color: Theme.muted
                                    }
                                }
                                GoldButton {
                                    text: (App.drive && App.drive.configured) ? "Reconnect / Edit" : "Set Up AuroraDrive"
                                    iconName: "bolt"
                                    variant: "gold"
                                    compact: true
                                    onClicked: settingsPage.openDriveSetupRequested()
                                }
                            }

                            Flow {
                                visible: !!(App.drive && App.drive.configured && App.drive.botStatuses.length > 0)
                                Layout.fillWidth: true
                                spacing: 6
                                Repeater {
                                    model: App.drive ? App.drive.botStatuses : []
                                    delegate: Rectangle {
                                        height: 24
                                        width: dBotTxt.implicitWidth + 24
                                        radius: 12
                                        color: Theme.surfaceTonal
                                        Row {
                                            anchors.centerIn: parent
                                            spacing: 6
                                            Rectangle {
                                                anchors.verticalCenter: parent.verticalCenter
                                                width: 6; height: 6; radius: 3
                                                color: modelData.healthy ? Theme.okGreen : Theme.warnAmber
                                            }
                                            Text {
                                                id: dBotTxt
                                                text: String(modelData.id || "bot") + (Number(modelData.cooldown_sec || 0) > 0 ? (" (" + modelData.cooldown_sec + "s)") : "")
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

                    // WebClient stopped / 50 MB default limit banner
                    Rectangle {
                        visible: !!(App.drive && (!App.drive.webClientRunning || App.drive.webClientNeedsRaise))
                        Layout.fillWidth: true
                        Layout.preferredHeight: wcSetRow.implicitHeight + 16
                        radius: 12
                        color: Qt.rgba(0.96, 0.62, 0.04, 0.14)
                        RowLayout {
                            id: wcSetRow
                            anchors.left: parent.left; anchors.right: parent.right; anchors.top: parent.top; anchors.margins: 10; spacing: 10
                            Text {
                                Layout.fillWidth: true; wrapMode: Text.WordWrap
                                text: (App.drive && !App.drive.webClientRunning)
                                    ? ("Windows WebClient service is stopped (required to mount " + App.drive.driveLetter + ":\\). Start it and raise the 50 MB file cap to ~4 GB (UAC prompt).")
                                    : "Windows WebDAV caps single files at 50 MB by default. Raise to ~4 GB for large Explorer transfers (optional UAC prompt)."
                                font.family: Theme.fontSans; font.pixelSize: 11; color: Theme.warnAmber
                            }
                            GoldButton {
                                text: (App.drive && !App.drive.webClientRunning) ? "Start & Raise Limit" : "Raise Limit"
                                variant: "gold"; compact: true
                                onClicked: if (App.drive) App.drive.raiseWebClientLimit()
                            }
                        }
                    }

                    // Inline single-line last error strip
                    Rectangle {
                        visible: !!(App.drive && App.drive.lastError !== "")
                        Layout.fillWidth: true
                        Layout.preferredHeight: 34
                        radius: 10
                        color: Qt.rgba(0.97, 0.44, 0.44, 0.14)
                        Text {
                            anchors.fill: parent
                            anchors.leftMargin: 12
                            anchors.rightMargin: 12
                            verticalAlignment: Text.AlignVCenter
                            elide: Text.ElideRight
                            maximumLineCount: 1
                            text: App.drive ? String(App.drive.lastError).replace(/\s*[\r\n]+\s*/g, " \u2022 ").trim() : ""
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            color: Theme.dangerRed
                        }
                    }

                    // Windows Mount & Integration
                    SettingRow {
                        title: "Windows Mount Letter"
                        subtitle: (App.drive && App.drive.mounted)
                                  ? ("Currently mounted at " + App.drive.mountPath + " via WebClient.")
                                  : "Choose a drive letter for Windows Explorer access."
                        Repeater {
                            model: ["Z", "Y", "X", "W"]
                            delegate: GoldButton {
                                text: modelData + ":"
                                variant: (App.drive && App.drive.driveLetter === modelData) ? "gold" : "ghost"
                                compact: true
                                onClicked: if (App.drive) App.drive.setDriveLetter(modelData)
                            }
                        }
                    }

                    SettingRow {
                        title: "Drive Connection"
                        subtitle: (App.drive && App.drive.daemonConnected)
                                  ? "Background tray daemon is running (0% GPU)."
                                  : "Daemon is stopped — mounting starts it automatically."
                        GoldButton {
                            visible: !!(App.drive && App.drive.mounted)
                            text: "Open Explorer"
                            iconName: "link"
                            variant: "glass"
                            compact: true
                            onClicked: if (App.drive) App.drive.openMountInExplorer()
                        }
                        GoldButton {
                            text: (App.drive && App.drive.mounted) ? "Unmount" : "Mount Drive"
                            variant: (App.drive && App.drive.mounted) ? "danger" : "gold"
                            compact: true
                            onClicked: if (App.drive) { if (App.drive.mounted) App.drive.unmountDrive(); else App.drive.mountDrive(); }
                        }
                    }

                    SettingRow {
                        title: "Launch Daemon on Windows Login"
                        subtitle: "Keep your mounted drive online even when AuroraPlay is closed."
                        Switch {
                            checked: !!(App.drive && App.drive.autostart)
                            onToggled: if (App.drive) App.drive.setAutostart(checked)
                        }
                    }

                    SettingRow {
                        title: "Mount on Daemon Startup"
                        subtitle: "Automatically map the selected drive letter when the daemon boots."
                        Switch {
                            checked: !!(App.drive && App.drive.autoMount)
                            onToggled: if (App.drive) App.drive.setAutoMount(checked)
                        }
                    }

                    SettingRow {
                        title: "Expose /.branches/ (Read-Only)"
                        subtitle: "Browse historical draft branches directly inside Explorer."
                        Switch {
                            checked: !!(App.drive && App.drive.exposeBranchesRo)
                            onToggled: if (App.drive) App.drive.setExposeBranchesRo(checked)
                        }
                    }

                    SettingRow {
                        title: "Split Large Files for Speed (> 64 MB)"
                        subtitle: "Off by default: files up to 1.9 GB upload as 1 clean Telegram file. Turn on to split across bots for parallel speed."
                        Switch {
                            checked: !!(App.drive && App.drive.splitForSpeed)
                            onToggled: if (App.drive) App.drive.setSplitForSpeed(checked)
                        }
                    }

                    SettingRow {
                        title: "Local SSD Cache Limit"
                        subtitle: App.drive ? ("Using " + App.formatBytes(App.drive.cacheUsedBytes) + " of " + App.drive.cacheCapGb + " GB LRU cache.") : ""
                        Repeater {
                            model: [2, 5, 10, 20]
                            delegate: GoldButton {
                                text: modelData + "G"
                                variant: (App.drive && App.drive.cacheCapGb === modelData) ? "gold" : "ghost"
                                compact: true
                                onClicked: if (App.drive) App.drive.setCacheCapGb(modelData)
                            }
                        }
                        GoldButton {
                            text: "Clear"
                            variant: "ghost"
                            compact: true
                            onClicked: if (App.drive) App.drive.clearCache()
                        }
                    }

                    SettingRow {
                        title: "Index Sync & Maintenance"
                        subtitle: App.drive
                                  ? ((App.drive.syncPaused ? "Cloud sync paused" : "Cloud sync active") + " \u2022 " + App.drive.pendingDrafts + " draft(s) pending merge")
                                  : ""
                        GoldButton {
                            text: (App.drive && App.drive.syncPaused) ? "Resume Sync" : "Pause Sync"
                            variant: "ghost"
                            compact: true
                            onClicked: if (App.drive) App.drive.setSyncPaused(!App.drive.syncPaused)
                        }
                        GoldButton {
                            text: "Sync Index"
                            iconName: "refresh"
                            variant: "glass"
                            compact: true
                            onClicked: if (App.drive) App.drive.syncIndex()
                        }
                        GoldButton {
                            text: "GC"
                            iconName: "trash"
                            variant: "ghost"
                            compact: true
                            onClicked: if (App.drive) App.drive.runGarbageCollect(false, false)
                        }
                    }

                    SettingRow {
                        title: "Security & Destructive Actions"
                        subtitle: "Empty trashed blobs on Telegram, stop daemon, or reset local Drive config."
                        GoldButton {
                            visible: !!(App.drive && App.drive.e2eEnabled && App.drive.unlocked)
                            text: "Lock E2E"
                            iconName: "lock"
                            variant: "ghost"
                            compact: true
                            onClicked: if (App.drive) App.drive.lockVault()
                        }
                        GoldButton {
                            text: "Empty Trash"
                            variant: "danger"
                            compact: true
                            onClicked: if (App.drive) App.drive.runGarbageCollect(true, false)
                        }
                        GoldButton {
                            visible: !!(App.drive && App.drive.daemonConnected)
                            text: "Stop Daemon"
                            variant: "danger"
                            compact: true
                            onClicked: if (App.drive) App.drive.quitDaemon()
                        }
                        GoldButton {
                            visible: !!(App.drive && App.drive.configured)
                            text: settingsPage.confirmDriveReset ? "Confirm Reset" : "Reset"
                            variant: "danger"
                            compact: true
                            onClicked: {
                                if (!settingsPage.confirmDriveReset) {
                                    settingsPage.confirmDriveReset = true;
                                    confirmDriveResetTimer.restart();
                                    return;
                                }
                                confirmDriveResetTimer.stop();
                                settingsPage.confirmDriveReset = false;
                                if (App.drive) App.drive.clearDriveConfig();
                            }
                        }
                    }
                }

                // === CATEGORY: DOWNLOADS ===
                ColumnLayout {
                    visible: settingsPage.activeCategory === "downloads"
                    Layout.fillWidth: true
                    spacing: 4

                    Text {
                        text: "Downloads"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                        Layout.bottomMargin: 6
                    }

                    SettingRow {
                        title: "Offline Folder"
                        subtitle: App.downloadDir
                        GoldButton {
                            text: "Browse..."
                            variant: "ghost"
                            compact: true
                            onClicked: settingsPage.openDownloadFolderRequested()
                        }
                    }

                    SettingRow {
                        title: "Storage Usage"
                        subtitle: App.downloads.completedCount + " completed \u2022 " + App.downloads.activeCount + " active"
                        Text {
                            text: App.formatBytes(App.downloads.offlineBytes)
                            font.family: Theme.fontMono
                            font.pixelSize: 13
                            font.weight: Font.Bold
                            color: Theme.goldBright
                        }
                    }

                    SettingRow {
                        title: "MP3 Export Folder"
                        subtitle: (App.music && App.music.mp3Exporter) ? App.music.mp3Exporter.exportDir : ""
                        GoldButton {
                            text: "Open"
                            variant: "glass"
                            compact: true
                            onClicked: if (App.music && App.music.mp3Exporter) App.music.mp3Exporter.openExportFolder()
                        }
                        GoldButton {
                            text: "Browse..."
                            variant: "ghost"
                            compact: true
                            onClicked: settingsPage.openMp3FolderRequested()
                        }
                    }

                    SettingRow {
                        title: "Default MP3 Bitrate"
                        subtitle: "CBR encoding for Music exports and USB pendrives"
                        Repeater {
                            model: [320, 192, 128]
                            delegate: GoldButton {
                                text: modelData + "k"
                                variant: (App.music && App.music.mp3Exporter && App.music.mp3Exporter.bitrate === modelData) ? "gold" : "ghost"
                                compact: true
                                onClicked: if (App.music && App.music.mp3Exporter) App.music.mp3Exporter.setBitrate(modelData)
                            }
                        }
                    }

                    SettingRow {
                        title: "Car Stereo / USB Mode"
                        subtitle: "FAT32 ASCII filenames, 44.1 kHz CBR, Latin-1 ID3v2.3 & 300px art"
                        GoldButton {
                            text: (App.music && App.music.mp3Exporter && App.music.mp3Exporter.carStereoMode) ? "Enabled" : "Off"
                            variant: (App.music && App.music.mp3Exporter && App.music.mp3Exporter.carStereoMode) ? "gold" : "ghost"
                            compact: true
                            onClicked: {
                                if (App.music && App.music.mp3Exporter) {
                                    App.music.mp3Exporter.applyPreset(App.music.mp3Exporter.carStereoMode ? "standard" : "car_stereo");
                                }
                            }
                        }
                    }
                }

                // === CATEGORY: UPDATES & ABOUT ===
                ColumnLayout {
                    visible: settingsPage.activeCategory === "updates"
                    Layout.fillWidth: true
                    spacing: 4

                    Text {
                        text: "Updates & About"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                        Layout.bottomMargin: 6
                    }

                    SettingRow {
                        title: "AuroraPlay Desktop v" + App.updater.currentVersion
                        subtitle: App.updater.statusMessage || "SHA-256 verified Windows releases"
                        GoldButton {
                            text: App.updater.checking ? "Checking..." : "Check"
                            variant: "ghost"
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
                        Layout.preferredHeight: 5
                        radius: 2.5
                        color: Theme.borderSoft
                        Rectangle {
                            height: parent.height
                            radius: 2.5
                            width: parent.width * App.updater.downloadProgress
                            color: Theme.gold
                        }
                    }

                    SettingRow {
                        title: "Graphics & Power"
                        subtitle: (WindowHelper.gpuRenderer !== "" ? WindowHelper.gpuRenderer : "OpenGL") +
                                  " \u2022 " + (WindowHelper.powerGpuMode || "System Default") +
                                  " (applies on launch)"
                    }
                }

                Item { Layout.preferredHeight: 24 }
            }
        }
    }
}
