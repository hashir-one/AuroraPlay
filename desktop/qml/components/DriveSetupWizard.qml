import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"
import "../components"

Item {
    id: dwiz
    signal closeRequested()

    visible: false
    anchors.fill: parent
    z: 94

    property int mode: 0 // 0 = Auto (QR/OTP), 1 = Manual
    property int authMethod: 0 // 0 = QR, 1 = Phone
    property int botCount: 2
    property int extraBots: 0 // Default 0 when reusing Personal Streaming bots (zero @BotFather wait!)
    property bool reusePersonalBots: true
    property bool e2eEnabled: false
    property bool rememberPass: false
    property bool choiceInit: false
    property string pickedChannelId: ""
    property bool createNewChannel: true
    property var pickedBots: []
    property real modalScale: 0.96
    property real modalOpacity: 0.0

    function openWizard() {
        if (App.drive) App.drive.ensureDaemonAttached();
        mode = 0;
        authMethod = 0;
        reusePersonalBots = !!(App.drive && App.drive.hasPersonalBotsToReuse);
        extraBots = 0;
        botCount = reusePersonalBots ? 0 : 2;
        e2eEnabled = false;
        rememberPass = false;
        choiceInit = false;
        if (App.personal && App.personal.apiIdOverride > 0 && dApiId.text === "") {
            dApiId.text = String(App.personal.apiIdOverride);
        }
        if (App.drive && !App.drive.setupActive) App.drive.resetSetupFeedback();
        visible = true;
        modalScale = 0.96;
        modalOpacity = 0.0;
        openAnim.restart();
    }

    function closeWizard() {
        if (App.drive && App.drive.setupActive) App.drive.cancelDriveAutoSetup();
        visible = false;
        closeRequested();
    }

    function syncChoices() {
        if (!App.drive) return;
        var chs = App.drive.setupChannels || [];
        pickedChannelId = "";
        createNewChannel = true;
        var movieCh = App.personal ? String(App.personal.channelId || "") : "";
        for (var i = 0; i < chs.length; ++i) {
            if (String(chs[i].id) !== movieCh && !chs[i].bridge_is_admin && String(chs[i].title || "").toLowerCase().indexOf("drive") >= 0) {
                pickedChannelId = String(chs[i].id);
                createNewChannel = false;
                break;
            }
        }
        pickedBots = [];
        choiceInit = true;
    }

    Connections {
        target: App.drive
        function onSetupChanged() {
            dQrCanvas.requestPaint();
            if (App.drive && App.drive.setupStage === "awaiting_choice") {
                if (!dwiz.choiceInit) dwiz.syncChoices();
            } else {
                dwiz.choiceInit = false;
            }
        }
        function onSetupCompleted() {
            if (dwiz.visible) dwiz.closeWizard();
        }
    }

    Keys.onEscapePressed: closeWizard()

    ParallelAnimation {
        id: openAnim
        NumberAnimation { target: dwiz; property: "modalOpacity"; to: 1.0; duration: 150; easing.type: Easing.OutCubic }
        NumberAnimation { target: dwiz; property: "modalScale"; to: 1.0; duration: 180; easing.type: Easing.OutBack }
    }

    Rectangle {
        anchors.fill: parent
        opacity: dwiz.modalOpacity
        color: Theme.dark ? Qt.rgba(0, 0, 0, 0.76) : Qt.rgba(0.07, 0.09, 0.16, 0.38)
        MouseArea {
            anchors.fill: parent
            onClicked: if (!(App.drive && App.drive.setupActive)) dwiz.closeWizard()
        }
    }

    GlassPanel {
        anchors.centerIn: parent
        width: Math.min(680, parent.width - 44)
        height: Math.min(parent.height - 64, 650)
        panelRadius: 20
        strong: true
        accentRim: true
        clip: true
        scale: dwiz.modalScale
        opacity: dwiz.modalOpacity

        ColumnLayout {
            anchors.fill: parent
            anchors.margins: 24
            spacing: 12

            RowLayout {
                Layout.fillWidth: true
                spacing: 10
                Column {
                    Layout.fillWidth: true
                    spacing: 2
                    Text {
                        text: "AuroraDrive Setup"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        width: parent.width
                        wrapMode: Text.WordWrap
                        text: "Dedicated private Telegram Drive channel — strictly NO server bridge bot added."
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.muted
                    }
                }
                GoldButton {
                    iconName: "close"
                    iconOnly: true
                    compact: true
                    variant: "ghost"
                    onClicked: dwiz.closeWizard()
                }
            }

            // Hard isolation banner
            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: isoTxt.implicitHeight + 14
                radius: 10
                color: Theme.okBg
                Text {
                    id: isoTxt
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 7
                    wrapMode: Text.WordWrap
                    text: "Isolated by design: AuroraDrive blocks reusing your Personal Mode movie channel so private files can never sync to the global catalog."
                    font.family: Theme.fontSans
                    font.pixelSize: 11
                    font.weight: Font.Medium
                    color: Theme.okGreen
                }
            }

            RowLayout {
                Layout.fillWidth: true
                spacing: 8
                GoldButton {
                    text: "Auto-Setup (QR / OTP)"
                    iconName: "bolt"
                    variant: dwiz.mode === 0 ? "gold" : "ghost"
                    compact: true
                    enabledBtn: !(App.drive && App.drive.setupActive)
                    onClicked: dwiz.mode = 0
                }
                GoldButton {
                    text: "Manual Channel ID"
                    iconName: "settings"
                    variant: dwiz.mode === 1 ? "gold" : "ghost"
                    compact: true
                    enabledBtn: !(App.drive && App.drive.setupActive)
                    onClicked: dwiz.mode = 1
                }
                Item { Layout.fillWidth: true }
            }

            Rectangle { Layout.fillWidth: true; Layout.preferredHeight: 1; color: Theme.dividerSubtle }

            ScrollView {
                id: dScroll
                Layout.fillWidth: true
                Layout.fillHeight: true
                contentWidth: availableWidth
                contentHeight: dBody.implicitHeight + 12
                ScrollBar.vertical.policy: ScrollBar.AsNeeded
                clip: true

                ColumnLayout {
                    id: dBody
                    width: dScroll.availableWidth
                    spacing: 10

                    RowLayout {
                        Layout.fillWidth: true
                        spacing: 10
                        ColumnLayout {
                            Layout.preferredWidth: 150
                            spacing: 4
                            Text { text: "API ID"; font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.textSub }
                            TextField {
                                id: dApiId
                                Layout.fillWidth: true
                                Layout.preferredHeight: 36
                                placeholderText: "12345678"
                                placeholderTextColor: Theme.muted
                                inputMethodHints: Qt.ImhDigitsOnly
                                color: Theme.text
                                leftPadding: 10
                                background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: dApiId.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                            }
                        }
                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 4
                            Text { text: "API Hash"; font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.textSub }
                            TextField {
                                id: dApiHash
                                Layout.fillWidth: true
                                Layout.preferredHeight: 36
                                echoMode: TextInput.Password
                                placeholderText: (App.personal && App.personal.hasApiHashOverride) ? "Leave blank to reuse DPAPI hash" : "32-char api_hash"
                                placeholderTextColor: Theme.muted
                                color: Theme.text
                                leftPadding: 10
                                background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: dApiHash.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                            }
                        }
                    }

                    // Reuse Personal Mode bots checkbox
                    CheckBox {
                        id: reuseBox
                        visible: !!(App.drive && App.drive.hasPersonalBotsToReuse)
                        checked: dwiz.reusePersonalBots
                        onToggled: dwiz.reusePersonalBots = checked
                        text: "Reuse my " + (App.drive ? App.drive.personalBotCountToReuse : 0) + " Personal Mode bot token(s) on this separate Drive channel (0 new bots needed)"
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        indicator: Rectangle {
                            implicitWidth: 18; implicitHeight: 18
                            y: Math.round((reuseBox.height - height) / 2)
                            radius: 5
                            color: reuseBox.checked ? Theme.gold : Theme.surfaceTonal
                            border.width: 1
                            border.color: reuseBox.checked ? Theme.goldBright : Theme.border
                            Text { visible: reuseBox.checked; anchors.centerIn: parent; text: "\u2713"; font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.ctaInk }
                        }
                        contentItem: Text {
                            text: reuseBox.text; font: reuseBox.font; color: Theme.text
                            verticalAlignment: Text.AlignVCenter
                            leftPadding: reuseBox.indicator.width + reuseBox.spacing
                            wrapMode: Text.WordWrap
                        }
                    }

                    // Optional E2E encryption toggle
                    Rectangle {
                        Layout.fillWidth: true
                        Layout.preferredHeight: e2eCol.implicitHeight + 16
                        radius: 10
                        color: Theme.surfaceTonal
                        ColumnLayout {
                            id: e2eCol
                            anchors.left: parent.left; anchors.right: parent.right; anchors.top: parent.top; anchors.margins: 8
                            spacing: 6
                            CheckBox {
                                id: e2eBox
                                checked: dwiz.e2eEnabled
                                onToggled: dwiz.e2eEnabled = checked
                                text: "Enable optional E2E encryption (1 MiB framed AES-256-GCM)"
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                indicator: Rectangle {
                                    implicitWidth: 18; implicitHeight: 18
                                    y: Math.round((e2eBox.height - height) / 2)
                                    radius: 5
                                    color: e2eBox.checked ? Theme.gold : Theme.surfaceTonal
                                    border.width: 1
                                    border.color: e2eBox.checked ? Theme.goldBright : Theme.border
                                    Text { visible: e2eBox.checked; anchors.centerIn: parent; text: "\u2713"; font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.ctaInk }
                                }
                                contentItem: Text {
                                    text: e2eBox.text; font: e2eBox.font; color: Theme.text
                                    verticalAlignment: Text.AlignVCenter
                                    leftPadding: e2eBox.indicator.width + e2eBox.spacing
                                }
                            }
                            TextField {
                                id: dE2ePass
                                visible: dwiz.e2eEnabled
                                Layout.fillWidth: true
                                Layout.preferredHeight: 34
                                echoMode: TextInput.Password
                                placeholderText: "Passphrase (min 6 chars — never uploaded or recoverable)"
                                placeholderTextColor: Theme.muted
                                color: Theme.text
                                leftPadding: 10
                                background: Rectangle { radius: 8; color: Theme.bg; border.width: dE2ePass.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                            }
                            CheckBox {
                                id: remPassBox
                                visible: dwiz.e2eEnabled
                                checked: dwiz.rememberPass
                                onToggled: dwiz.rememberPass = checked
                                text: "Auto-unlock on this Windows account (DPAPI-encrypted)"
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                indicator: Rectangle {
                                    implicitWidth: 16; implicitHeight: 16
                                    y: Math.round((remPassBox.height - height) / 2)
                                    radius: 4
                                    color: remPassBox.checked ? Theme.gold : Theme.surfaceTonal
                                    border.width: 1
                                    border.color: remPassBox.checked ? Theme.goldBright : Theme.border
                                    Text { visible: remPassBox.checked; anchors.centerIn: parent; text: "\u2713"; font.family: Theme.fontSans; font.pixelSize: 10; font.weight: Font.Bold; color: Theme.ctaInk }
                                }
                                contentItem: Text {
                                    text: remPassBox.text; font: remPassBox.font; color: Theme.textSub
                                    verticalAlignment: Text.AlignVCenter
                                    leftPadding: remPassBox.indicator.width + remPassBox.spacing
                                }
                            }
                        }
                    }

                    // === AUTO-SETUP FIELDS ===
                    ColumnLayout {
                        visible: dwiz.mode === 0 && !(App.drive && App.drive.setupActive)
                        Layout.fillWidth: true
                        spacing: 8
                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 8
                            GoldButton { text: "QR Login"; variant: dwiz.authMethod === 0 ? "gold" : "glass"; compact: true; onClicked: dwiz.authMethod = 0 }
                            GoldButton { text: "Phone + OTP"; variant: dwiz.authMethod === 1 ? "gold" : "ghost"; compact: true; onClicked: dwiz.authMethod = 1 }
                            Item { Layout.fillWidth: true }
                            Text {
                                text: dwiz.reusePersonalBots ? "Extra Bots:" : "New Bots:"
                                font.family: Theme.fontSans; font.pixelSize: 11; color: Theme.muted
                            }
                            Repeater {
                                model: dwiz.reusePersonalBots ? [0, 1, 2, 3] : [1, 2, 4]
                                delegate: GoldButton {
                                    text: dwiz.reusePersonalBots ? (modelData === 0 ? "0 (Instant)" : ("+" + modelData)) : String(modelData)
                                    variant: (dwiz.reusePersonalBots ? dwiz.extraBots : dwiz.botCount) === modelData ? "gold" : "ghost"
                                    compact: true
                                    onClicked: {
                                        if (dwiz.reusePersonalBots) dwiz.extraBots = modelData;
                                        else dwiz.botCount = modelData;
                                    }
                                }
                            }
                        }
                        Text {
                            visible: dwiz.reusePersonalBots && dwiz.extraBots === 0
                            Layout.fillWidth: true
                            wrapMode: Text.WordWrap
                            text: "Zero @BotFather wait: setup only creates your separate Drive channel and adds your existing Personal Streaming bot(s) as Admin."
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            font.weight: Font.Medium
                            color: Theme.okGreen
                        }
                        Text {
                            visible: dwiz.reusePersonalBots && dwiz.extraBots > 0
                            Layout.fillWidth: true
                            wrapMode: Text.WordWrap
                            text: "Reuses your existing Personal Streaming bot(s) first, then creates " + dwiz.extraBots + " extra bot(s) (queues automatically if @BotFather enforces a cooldown)."
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            color: Theme.warnAmber
                        }
                        TextField {
                            id: dChTitle
                            Layout.fillWidth: true
                            Layout.preferredHeight: 36
                            text: "AuroraDrive Vault"
                            placeholderText: "Private Drive Channel Name"
                            placeholderTextColor: Theme.muted
                            color: Theme.text
                            leftPadding: 10
                            background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: dChTitle.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                        }
                        TextField {
                            id: dPhone
                            visible: dwiz.authMethod === 1
                            Layout.fillWidth: true
                            Layout.preferredHeight: 36
                            placeholderText: "+91XXXXXXXXXX"
                            placeholderTextColor: Theme.muted
                            color: Theme.text
                            leftPadding: 10
                            background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: dPhone.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                        }
                    }

                    // Live QR Canvas
                    RowLayout {
                        visible: !!(App.drive && App.drive.setupStage === "awaiting_qr")
                        Layout.fillWidth: true
                        spacing: 14
                        Rectangle {
                            Layout.preferredWidth: 184; Layout.preferredHeight: 184
                            radius: 12; color: "#FFFFFF"
                            Canvas {
                                id: dQrCanvas
                                anchors.fill: parent; anchors.margins: 10
                                onVisibleChanged: if (visible) requestPaint()
                                onPaint: {
                                    var ctx = getContext("2d");
                                    ctx.clearRect(0, 0, width, height);
                                    var rows = App.drive ? App.drive.setupQrRows : [];
                                    if (!rows || rows.length === 0) return;
                                    var cell = width / rows.length;
                                    ctx.fillStyle = "#111827";
                                    for (var y = 0; y < rows.length; ++y) {
                                        var row = String(rows[y]);
                                        for (var x = 0; x < row.length; ++x) {
                                            if (row.charAt(x) === "1") ctx.fillRect(Math.floor(x * cell), Math.floor(y * cell), Math.ceil(cell), Math.ceil(cell));
                                        }
                                    }
                                }
                            }
                        }
                        Text {
                            Layout.fillWidth: true
                            wrapMode: Text.WordWrap
                            text: "Scan in Telegram: Settings \u2192 Devices \u2192 Link Desktop Device. AuroraDrive never adds the server bridge bot to your Drive channel."
                            font.family: Theme.fontSans; font.pixelSize: 12; color: Theme.textSub
                        }
                    }

                    // OTP / 2FA prompts
                    RowLayout {
                        visible: !!(App.drive && App.drive.setupStage === "awaiting_code")
                        Layout.fillWidth: true; spacing: 8
                        TextField {
                            id: dOtp; Layout.fillWidth: true; Layout.preferredHeight: 36
                            placeholderText: "Telegram OTP code"; placeholderTextColor: Theme.muted
                            color: Theme.text; leftPadding: 10
                            onAccepted: { if (App.drive && text.trim() !== "") { App.drive.submitDriveAutoCode(text); text = ""; } }
                            background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: 1; border.color: Theme.borderGold }
                        }
                        GoldButton { text: "Submit"; compact: true; onClicked: { if (App.drive) App.drive.submitDriveAutoCode(dOtp.text); dOtp.text = ""; } }
                    }
                    RowLayout {
                        visible: !!(App.drive && App.drive.setupStage === "awaiting_password")
                        Layout.fillWidth: true; spacing: 8
                        TextField {
                            id: dPw; Layout.fillWidth: true; Layout.preferredHeight: 36
                            echoMode: TextInput.Password
                            placeholderText: "Telegram 2FA cloud password"; placeholderTextColor: Theme.muted
                            color: Theme.text; leftPadding: 10
                            onAccepted: { if (App.drive && text !== "") { App.drive.submitDriveAutoPassword(text); text = ""; } }
                            background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: 1; border.color: Theme.borderGold }
                        }
                        GoldButton { text: "Unlock"; compact: true; onClicked: { if (App.drive) App.drive.submitDriveAutoPassword(dPw.text); dPw.text = ""; } }
                    }

                    // Discovery choice (isolated: blocks movie channel)
                    ColumnLayout {
                        visible: !!(App.drive && App.drive.setupStage === "awaiting_choice")
                        Layout.fillWidth: true; spacing: 6
                        Text { text: "Select a separate Drive channel (or create a new one):"; font.family: Theme.fontSans; font.pixelSize: 12; font.weight: Font.Bold; color: Theme.text }
                        Repeater {
                            model: App.drive ? App.drive.setupChannels : []
                            delegate: Rectangle {
                                readonly property bool isBlocked: modelData.bridge_is_admin || (App.personal && String(modelData.id) === String(App.personal.channelId))
                                readonly property bool sel: !dwiz.createNewChannel && dwiz.pickedChannelId === String(modelData.id)
                                Layout.fillWidth: true; Layout.preferredHeight: 36; radius: 8
                                color: sel ? Theme.surfaceTonalActive : Theme.surfaceTonal
                                border.width: sel ? 1 : 0; border.color: Theme.borderGold
                                opacity: isBlocked ? 0.5 : 1.0
                                RowLayout {
                                    anchors.fill: parent; anchors.leftMargin: 10; anchors.rightMargin: 10
                                    Text {
                                        Layout.fillWidth: true; elide: Text.ElideRight
                                        text: String(modelData.title) + (isBlocked ? "  (Blocked: movie / bridge channel)" : "")
                                        font.family: Theme.fontSans; font.pixelSize: 12; color: Theme.text
                                    }
                                }
                                MouseArea {
                                    enabled: !isBlocked
                                    anchors.fill: parent; cursorShape: Qt.PointingHandCursor
                                    onClicked: { dwiz.createNewChannel = false; dwiz.pickedChannelId = String(modelData.id); }
                                }
                            }
                        }
                        Rectangle {
                            Layout.fillWidth: true; Layout.preferredHeight: 36; radius: 8
                            color: dwiz.createNewChannel ? Theme.surfaceTonalActive : Theme.surfaceTonal
                            border.width: dwiz.createNewChannel ? 1 : 0; border.color: Theme.borderGold
                            Text { anchors.verticalCenter: parent.verticalCenter; anchors.left: parent.left; anchors.leftMargin: 10; text: "+ Create new private Drive channel (" + (dChTitle.text.trim() || "AuroraDrive Vault") + ")"; font.family: Theme.fontSans; font.pixelSize: 12; color: Theme.goldBright }
                            MouseArea { anchors.fill: parent; cursorShape: Qt.PointingHandCursor; onClicked: dwiz.createNewChannel = true }
                        }
                    }

                    // === MANUAL MODE FIELDS ===
                    ColumnLayout {
                        visible: dwiz.mode === 1
                        Layout.fillWidth: true; spacing: 8
                        TextField {
                            id: mDriveChId; Layout.fillWidth: true; Layout.preferredHeight: 36
                            placeholderText: "Dedicated Drive Channel ID (e.g. -1001234567890 or raw digits)"
                            placeholderTextColor: Theme.muted; color: Theme.text; leftPadding: 10
                            background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: mDriveChId.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                        }
                        TextField {
                            id: mDriveTitle; Layout.fillWidth: true; Layout.preferredHeight: 36
                            text: "AuroraDrive Vault"
                            placeholderText: "Drive Channel Name"; placeholderTextColor: Theme.muted
                            color: Theme.text; leftPadding: 10
                            background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: mDriveTitle.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                        }
                        TextField {
                            id: mExtraTok; Layout.fillWidth: true; Layout.preferredHeight: 36
                            echoMode: TextInput.Password
                            placeholderText: dwiz.reusePersonalBots ? "Optional extra Drive-only bot token" : "Bot token from @BotFather (must be Admin in Drive channel)"
                            placeholderTextColor: Theme.muted; color: Theme.text; leftPadding: 10
                            background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: mExtraTok.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                        }
                    }

                    Text {
                        visible: !!(App.drive && App.drive.setupActive && App.drive.setupMessage !== "")
                        Layout.fillWidth: true; wrapMode: Text.WordWrap
                        text: App.drive ? App.drive.setupMessage : ""
                        font.family: Theme.fontSans; font.pixelSize: 12; font.weight: Font.Bold; color: Theme.goldBright
                    }
                    Text {
                        visible: !!(App.drive && App.drive.setupError !== "")
                        Layout.fillWidth: true; wrapMode: Text.WordWrap
                        text: App.drive ? App.drive.setupError : ""
                        font.family: Theme.fontSans; font.pixelSize: 12; color: Theme.dangerRed
                    }
                }
            }

            Rectangle { Layout.fillWidth: true; Layout.preferredHeight: 1; color: Theme.dividerSubtle }

            RowLayout {
                Layout.fillWidth: true; spacing: 8
                Item { Layout.fillWidth: true }
                GoldButton {
                    text: (App.drive && App.drive.setupActive) ? "Abort" : "Cancel"
                    variant: "ghost"; compact: true
                    onClicked: dwiz.closeWizard()
                }
                GoldButton {
                    visible: dwiz.mode === 0 && !(App.drive && App.drive.setupActive) && !!(App.drive && App.drive.hasSavedPersonalSession)
                    text: "1-Click Setup (Saved Session)"
                    iconName: "bolt"; variant: "gold"; compact: true
                    enabledBtn: !dwiz.e2eEnabled || dE2ePass.text.length >= 6
                    onClicked: {
                        if (App.drive) {
                            App.drive.startDriveAutoSetup(
                                "session",
                                parseInt(dApiId.text.trim() || "0", 10),
                                dApiHash.text.trim(),
                                "",
                                dChTitle.text.trim(),
                                dwiz.reusePersonalBots ? dwiz.extraBots : dwiz.botCount,
                                dwiz.reusePersonalBots,
                                App.personal ? App.personal.bridgeBotUsername : "",
                                dwiz.e2eEnabled,
                                dE2ePass.text,
                                dwiz.rememberPass,
                                true
                            );
                        }
                    }
                }
                GoldButton {
                    visible: dwiz.mode === 0 && !(App.drive && App.drive.setupActive)
                    text: dwiz.authMethod === 0 ? "Start QR Setup" : "Send OTP"
                    iconName: "bolt"; variant: (App.drive && App.drive.hasSavedPersonalSession) ? "glass" : "gold"; compact: true
                    enabledBtn: !dwiz.e2eEnabled || dE2ePass.text.length >= 6
                    onClicked: {
                        if (App.drive) {
                            App.drive.startDriveAutoSetup(
                                dwiz.authMethod === 0 ? "qr" : "phone",
                                parseInt(dApiId.text.trim() || "0", 10),
                                dApiHash.text.trim(),
                                dPhone.text.trim(),
                                dChTitle.text.trim(),
                                dwiz.reusePersonalBots ? dwiz.extraBots : dwiz.botCount,
                                dwiz.reusePersonalBots,
                                App.personal ? App.personal.bridgeBotUsername : "",
                                dwiz.e2eEnabled,
                                dE2ePass.text,
                                dwiz.rememberPass,
                                false
                            );
                        }
                    }
                }
                GoldButton {
                    visible: dwiz.mode === 0 && !!(App.drive && App.drive.setupStage === "awaiting_choice")
                    text: dwiz.createNewChannel ? "Create Drive Channel" : "Use Selected Channel"
                    iconName: "check"; compact: true
                    onClicked: {
                        if (App.drive) {
                            App.drive.confirmDriveAutoSelection(
                                dwiz.createNewChannel ? 0 : Number(dwiz.pickedChannelId || "0"),
                                dwiz.createNewChannel,
                                dChTitle.text.trim(),
                                dwiz.pickedBots,
                                dwiz.reusePersonalBots ? dwiz.extraBots : dwiz.botCount
                            );
                        }
                    }
                }
                GoldButton {
                    visible: dwiz.mode === 1
                    text: "Save & Connect"
                    iconName: "check"; compact: true
                    enabledBtn: mDriveChId.text.trim() !== "" && (!dwiz.e2eEnabled || dE2ePass.text.length >= 6)
                    onClicked: {
                        var raw = mDriveChId.text.trim();
                        if (raw.indexOf("-100") === 0) raw = raw.substring(4);
                        var chNum = Number(raw);
                        var toks = mExtraTok.text.trim() !== "" ? [mExtraTok.text.trim()] : [];
                        if (App.drive && chNum > 0) {
                            App.drive.configureManual(
                                parseInt(dApiId.text.trim() || "0", 10),
                                dApiHash.text.trim(),
                                chNum,
                                mDriveTitle.text.trim(),
                                toks,
                                dwiz.reusePersonalBots,
                                dwiz.e2eEnabled,
                                dE2ePass.text,
                                dwiz.rememberPass
                            );
                            dwiz.closeWizard();
                        }
                    }
                }
            }
        }
    }
}
