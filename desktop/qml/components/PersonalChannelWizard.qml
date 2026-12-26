import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

Item {
    id: wizard
    signal closeRequested()

    visible: false
    anchors.fill: parent
    z: 93

    property int setupMode: 0 // 0 = Auto-Setup (QR/OTP), 1 = Manual Wizard
    property int autoAuthMethod: 0 // 0 = QR, 1 = Phone + OTP
    property int autoBotCount: 1
    property int step: 0 // 0..3
    property bool consentAccepted: false
    property bool keepSession: false
    property bool mergeExistingTokens: true
    property bool showManualChannel: false
    property bool showApiHash: false
    property bool choiceInitialized: false
    property string selectedChannelIdStr: ""
    property bool choiceCreateNewChannel: false
    property var selectedBotUsernames: []
    property int choiceTargetBotCount: 1
    property real modalScale: 0.95
    property real modalOpacity: 0.0

    function formatSec(total) {
        var s = Math.max(0, Math.floor(total || 0));
        var h = Math.floor(s / 3600);
        var m = Math.floor((s % 3600) / 60);
        var sec = s % 60;
        var pad = function(n) { return n < 10 ? ("0" + n) : String(n); };
        if (h > 0) return h + "h " + pad(m) + "m " + pad(sec) + "s";
        return pad(m) + ":" + pad(sec);
    }

    function isBotSelected(uname) {
        return selectedBotUsernames.indexOf(String(uname)) >= 0;
    }

    function toggleBotSelected(uname) {
        var u = String(uname);
        var next = selectedBotUsernames.slice();
        var idx = next.indexOf(u);
        if (idx >= 0) next.splice(idx, 1);
        else next.push(u);
        selectedBotUsernames = next;
        if (choiceTargetBotCount < next.length) {
            choiceTargetBotCount = Math.min(20, next.length);
        }
    }

    function syncChoiceDefaults() {
        if (!App.personal) return;
        var chs = App.personal.discoveredChannels || [];
        var bots = App.personal.discoveredBots || [];
        if (chs.length > 0) {
            selectedChannelIdStr = String(chs[0].id);
            choiceCreateNewChannel = false;
        } else {
            selectedChannelIdStr = "";
            choiceCreateNewChannel = true;
        }
        var preBots = [];
        for (var i = 0; i < bots.length; ++i) {
            if (bots[i].admin_in_channel || bots[i].is_aurora_bot) {
                preBots.push(String(bots[i].username));
            }
        }
        selectedBotUsernames = preBots;
        choiceTargetBotCount = Math.max(1, Math.min(20, Math.max(autoBotCount, preBots.length)));
        choiceInitialized = true;
    }

    function openWizard() {
        setupMode = 0;
        autoAuthMethod = 0;
        autoBotCount = 1;
        step = 0;
        consentAccepted = false;
        keepSession = !!(App.personal && App.personal.hasSavedUserSession);
        mergeExistingTokens = true;
        showManualChannel = false;
        choiceInitialized = false;
        selectedChannelIdStr = "";
        choiceCreateNewChannel = false;
        selectedBotUsernames = [];
        choiceTargetBotCount = 1;
        if (App.personal && App.personal.apiIdOverride > 0 && apiIdField.text === "") {
            apiIdField.text = String(App.personal.apiIdOverride);
        }
        if (App.personal && !App.personal.autoActive) {
            App.personal.clearAutoFeedback();
        }
        visible = true;
        modalScale = 0.95;
        modalOpacity = 0.0;
        openAnim.restart();
        if (App.personal) App.personal.refreshStatus();
    }

    function closeWizard() {
        if (App.personal && App.personal.autoActive) {
            App.personal.cancelAutoSetup();
        }
        visible = false;
        wizard.closeRequested();
    }

    function collectTokens() {
        var list = [];
        var fields = [tok1Field.text, tok2Field.text, tok3Field.text];
        for (var i = 0; i < fields.length; ++i) {
            var t = String(fields[i] || "").trim();
            if (t !== "" && list.indexOf(t) < 0) list.push(t);
        }
        return list;
    }

    function copyText(txt, toastMsg) {
        if (!txt) return;
        clipHelper.text = String(txt);
        clipHelper.selectAll();
        clipHelper.copy();
        App.showToast(toastMsg || "Copied to clipboard");
    }

    TextInput {
        id: clipHelper
        visible: false
    }

    Keys.onEscapePressed: closeWizard()

    Connections {
        target: App.personal
        function onLinkVerified(chId, title) {
            if (!wizard.visible) return;
            if (wizard.setupMode === 0) {
                wizard.closeWizard();
                return;
            }
            wizard.step = 3;
            var toks = wizard.collectTokens();
            if (toks.length > 0 && App.personal) {
                App.personal.testBotTokens(toks, chId);
            }
        }
        function onAutoSetupChanged() {
            autoQrCanvas.requestPaint();
            if (App.personal) {
                if (App.personal.autoStage === "awaiting_code") autoOtpField.forceActiveFocus();
                else if (App.personal.autoStage === "awaiting_password") autoPwField.forceActiveFocus();
                else if (App.personal.autoStage === "awaiting_choice") {
                    if (!wizard.choiceInitialized) wizard.syncChoiceDefaults();
                } else {
                    wizard.choiceInitialized = false;
                }
            }
        }
    }

    ParallelAnimation {
        id: openAnim
        NumberAnimation { target: wizard; property: "modalOpacity"; to: 1.0; duration: 160; easing.type: Easing.OutCubic }
        NumberAnimation { target: wizard; property: "modalScale"; to: 1.0; duration: 190; easing.type: Easing.OutBack }
    }

    Rectangle {
        anchors.fill: parent
        opacity: wizard.modalOpacity
        color: Theme.dark ? Qt.rgba(0, 0, 0, 0.76) : Qt.rgba(0.07, 0.09, 0.16, 0.38)
        MouseArea {
            anchors.fill: parent
            onClicked: {
                if (!(App.personal && App.personal.autoActive)) {
                    wizard.closeWizard();
                }
            }
        }
    }

    GlassPanel {
        id: card
        anchors.centerIn: parent
        width: Math.min(680, parent.width - 44)
        height: Math.min(parent.height - 64, 660)
        panelRadius: 20
        strong: true
        accentRim: true
        clip: true
        scale: wizard.modalScale
        opacity: wizard.modalOpacity

        ColumnLayout {
            id: bodyLayout
            anchors.fill: parent
            anchors.margins: 24
            spacing: 14

            // Header
            RowLayout {
                Layout.fillWidth: true
                spacing: 10
                Column {
                    Layout.fillWidth: true
                    spacing: 2
                    Text {
                        text: "Personal Channel Bridge"
                        font.family: Theme.fontSans
                        font.pixelSize: 19
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        text: "Stream directly from your private Telegram channel using your own bot(s). Bot tokens stay strictly on this PC."
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.muted
                        width: parent.width
                        wrapMode: Text.WordWrap
                    }
                }
                GoldButton {
                    iconName: "close"
                    iconOnly: true
                    compact: true
                    variant: "ghost"
                    onClicked: wizard.closeWizard()
                }
            }

            // Mode Switcher (Auto-Setup QR/OTP vs Manual Wizard)
            RowLayout {
                Layout.fillWidth: true
                spacing: 8
                GoldButton {
                    text: "Auto-Setup (QR / OTP)"
                    iconName: "bolt"
                    variant: wizard.setupMode === 0 ? "gold" : "ghost"
                    compact: true
                    enabledBtn: !(App.personal && App.personal.autoActive)
                    onClicked: wizard.setupMode = 0
                }
                GoldButton {
                    text: "Manual Wizard"
                    iconName: "settings"
                    variant: wizard.setupMode === 1 ? "gold" : "ghost"
                    compact: true
                    enabledBtn: !(App.personal && App.personal.autoActive)
                    onClicked: wizard.setupMode = 1
                }
                Item { Layout.fillWidth: true }
            }

            // 4-Step indicator strip (Manual mode only)
            RowLayout {
                visible: wizard.setupMode === 1
                Layout.fillWidth: true
                spacing: 8
                Repeater {
                    model: ["1. Keys & Bots", "2. Channel", "3. Verify", "4. Activate"]
                    delegate: Rectangle {
                        readonly property bool isActive: wizard.step === index
                        readonly property bool isDone: wizard.step > index
                        Layout.fillWidth: true
                        Layout.preferredHeight: 30
                        radius: 8
                        color: isActive ? Theme.surfaceTonalActive : (isDone ? Theme.okBg : Theme.surfaceTonal)
                        border.width: isActive ? 1 : 0
                        border.color: Theme.borderGold
                        Text {
                            anchors.centerIn: parent
                            text: modelData
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            font.weight: isActive ? Font.Bold : Font.Medium
                            color: isActive ? Theme.goldBright : (isDone ? Theme.okGreen : Theme.muted)
                            elide: Text.ElideRight
                        }
                    }
                }
            }

            Rectangle { Layout.fillWidth: true; Layout.preferredHeight: 1; color: Theme.dividerSubtle }

            // Scrollable step body
            ScrollView {
                id: wizardScroll
                Layout.fillWidth: true
                Layout.fillHeight: true
                contentWidth: availableWidth
                contentHeight: wizardBodyCol.implicitHeight + 12
                ScrollBar.vertical.policy: ScrollBar.AsNeeded
                clip: true

                ColumnLayout {
                    id: wizardBodyCol
                    width: wizardScroll.availableWidth
                    spacing: 12

                    // === PHASE 2: AUTO-SETUP (LOCAL QR / OTP -> IMMEDIATE auth.logOut) ===
                    ColumnLayout {
                        id: autoCol
                        visible: wizard.setupMode === 0
                        Layout.fillWidth: true
                        spacing: 10

                        readonly property string aStage: App.personal ? App.personal.autoStage : "idle"
                        readonly property bool isIdleOrDone: aStage === "idle" || aStage === "cancelled" || aStage === "failed"
                        readonly property var stageList: [
                            { id: "discovering", label: "Scan existing channel & bots (no duplicates)" },
                            { id: "creating_channel", label: "Create private channel (if not reusing)" },
                            { id: "recovering_bots", label: "Recover existing bot token(s)" },
                            { id: "creating_bots", label: "Create missing bot(s) via @BotFather" },
                            { id: "promoting_admins", label: "Promote missing bot(s) & bridge bot" },
                            { id: "posting_verify", label: "Verify channel link (if needed)" },
                            { id: "logging_out", label: "Log out temporary user session (auth.logOut)" }
                        ]

                        Rectangle {
                            Layout.fillWidth: true
                            Layout.preferredHeight: trustTxt.implicitHeight + 16
                            radius: 10
                            color: Theme.okBg
                            Text {
                                id: trustTxt
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 8
                                wrapMode: Text.WordWrap
                                text: "Private & temporary: login runs strictly in RAM on this PC (never sent to our server). Leave 'Save session' unchecked to auto-logout immediately via auth.logOut, or check it to encrypt locally via Windows DPAPI for 1-click bot edits."
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                font.weight: Font.Medium
                                color: Theme.okGreen
                            }
                        }

                        // Setup configuration form (before login starts)
                        ColumnLayout {
                            visible: parent.isIdleOrDone
                            Layout.fillWidth: true
                            spacing: 10

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 8
                                GoldButton {
                                    text: "QR Code Login"
                                    variant: wizard.autoAuthMethod === 0 ? "gold" : "glass"
                                    compact: true
                                    onClicked: wizard.autoAuthMethod = 0
                                }
                                GoldButton {
                                    text: "Phone + OTP"
                                    variant: wizard.autoAuthMethod === 1 ? "gold" : "glass"
                                    compact: true
                                    onClicked: wizard.autoAuthMethod = 1
                                }
                                Item { Layout.fillWidth: true }
                                Text {
                                    text: "Bots:"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    color: Theme.muted
                                }
                                GoldButton {
                                    text: "1"
                                    variant: wizard.autoBotCount === 1 ? "gold" : "ghost"
                                    compact: true
                                    onClicked: wizard.autoBotCount = 1
                                }
                                GoldButton {
                                    text: "2"
                                    variant: wizard.autoBotCount === 2 ? "gold" : "ghost"
                                    compact: true
                                    onClicked: wizard.autoBotCount = 2
                                }
                                GoldButton {
                                    text: "4"
                                    variant: wizard.autoBotCount === 4 ? "gold" : "ghost"
                                    compact: true
                                    onClicked: wizard.autoBotCount = 4
                                }
                                GoldButton {
                                    text: "-"
                                    variant: "ghost"
                                    compact: true
                                    enabledBtn: wizard.autoBotCount > 1
                                    onClicked: wizard.autoBotCount = Math.max(1, wizard.autoBotCount - 1)
                                }
                                Text {
                                    text: String(wizard.autoBotCount)
                                    font.family: Theme.fontMono
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                    Layout.preferredWidth: 18
                                    horizontalAlignment: Text.AlignHCenter
                                }
                                GoldButton {
                                    text: "+"
                                    variant: "ghost"
                                    compact: true
                                    enabledBtn: wizard.autoBotCount < 20
                                    onClicked: wizard.autoBotCount = Math.min(20, wizard.autoBotCount + 1)
                                }
                            }

                            Text {
                                visible: wizard.autoBotCount > 2
                                Layout.fillWidth: true
                                wrapMode: Text.WordWrap
                                text: "Smart cooldown: Telegram pauses rapid /newbot calls (e.g. ~5 min after 2 bots). Setup finishes immediately with ready bots and auto-creates the remaining " + Math.max(0, wizard.autoBotCount - 2) + " after the wait."
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                color: Theme.warnAmber
                            }

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 10
                                ColumnLayout {
                                    Layout.preferredWidth: 140
                                    spacing: 4
                                    Text { text: "API ID"; font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.textSub }
                                    TextField {
                                        id: autoApiIdField
                                        Layout.fillWidth: true
                                        Layout.preferredHeight: 36
                                        text: apiIdField.text
                                        onTextEdited: apiIdField.text = text
                                        placeholderText: "12345678"
                                        placeholderTextColor: Theme.muted
                                        inputMethodHints: Qt.ImhDigitsOnly
                                        color: Theme.text
                                        leftPadding: 10
                                        background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: autoApiIdField.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                                    }
                                }
                                ColumnLayout {
                                    Layout.fillWidth: true
                                    spacing: 4
                                    Text { text: "API Hash"; font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.textSub }
                                    TextField {
                                        id: autoApiHashField
                                        Layout.fillWidth: true
                                        Layout.preferredHeight: 36
                                        echoMode: TextInput.Password
                                        placeholderText: (App.personal && App.personal.hasApiHashOverride) ? "Saved in DPAPI — blank to keep" : "32-char Telegram api_hash"
                                        placeholderTextColor: Theme.muted
                                        color: Theme.text
                                        leftPadding: 10
                                        background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: autoApiHashField.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                                    }
                                }
                            }

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 10
                                ColumnLayout {
                                    Layout.fillWidth: true
                                    spacing: 4
                                    Text { text: "Channel Name"; font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.textSub }
                                    TextField {
                                        id: autoChannelNameField
                                        Layout.fillWidth: true
                                        Layout.preferredHeight: 36
                                        text: "AuroraPlay Vault"
                                        placeholderText: "AuroraPlay Vault"
                                        placeholderTextColor: Theme.muted
                                        color: Theme.text
                                        leftPadding: 10
                                        background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: autoChannelNameField.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                                    }
                                }
                                ColumnLayout {
                                    visible: wizard.autoAuthMethod === 1
                                    Layout.preferredWidth: 190
                                    spacing: 4
                                    Text { text: "Telegram Phone"; font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.textSub }
                                    TextField {
                                        id: autoPhoneField
                                        Layout.fillWidth: true
                                        Layout.preferredHeight: 36
                                        placeholderText: "+91XXXXXXXXXX"
                                        placeholderTextColor: Theme.muted
                                        color: Theme.text
                                        leftPadding: 10
                                        background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: autoPhoneField.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                                    }
                                }
                            }

                            Rectangle {
                                Layout.fillWidth: true
                                Layout.preferredHeight: autoConsentCol.implicitHeight + 16
                                radius: 10
                                color: Theme.surfaceTonal
                                ColumnLayout {
                                    id: autoConsentCol
                                    anchors.left: parent.left
                                    anchors.right: parent.right
                                    anchors.top: parent.top
                                    anchors.margins: 8
                                    spacing: 6
                                    Text {
                                        Layout.fillWidth: true
                                        wrapMode: Text.WordWrap
                                        text: (App.personal && App.personal.consentNotice) ? App.personal.consentNotice : ""
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        color: Theme.textSub
                                    }
                                    CheckBox {
                                        id: autoConsentBox
                                        checked: wizard.consentAccepted
                                        onToggled: wizard.consentAccepted = checked
                                        text: "I understand and accept global catalog sync"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        indicator: Rectangle {
                                            implicitWidth: 18
                                            implicitHeight: 18
                                            y: Math.round((autoConsentBox.height - height) / 2)
                                            radius: 5
                                            color: autoConsentBox.checked ? Theme.gold : Theme.surfaceTonal
                                            border.width: 1
                                            border.color: autoConsentBox.checked ? Theme.goldBright : Theme.border
                                            Text {
                                                visible: autoConsentBox.checked
                                                anchors.centerIn: parent
                                                text: "\u2713"
                                                font.family: Theme.fontSans
                                                font.pixelSize: 11
                                                font.weight: Font.Bold
                                                color: Theme.ctaInk
                                            }
                                        }
                                        contentItem: Text {
                                            text: autoConsentBox.text
                                            font: autoConsentBox.font
                                            color: Theme.text
                                            verticalAlignment: Text.AlignVCenter
                                            leftPadding: autoConsentBox.indicator.width + autoConsentBox.spacing
                                        }
                                    }
                                    CheckBox {
                                        id: keepSessionBox
                                        checked: wizard.keepSession
                                        onToggled: wizard.keepSession = checked
                                        text: "Save encrypted Telegram session locally (for 1-click Add/Edit Bots later)"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        indicator: Rectangle {
                                            implicitWidth: 18
                                            implicitHeight: 18
                                            y: Math.round((keepSessionBox.height - height) / 2)
                                            radius: 5
                                            color: keepSessionBox.checked ? Theme.gold : Theme.surfaceTonal
                                            border.width: 1
                                            border.color: keepSessionBox.checked ? Theme.goldBright : Theme.border
                                            Text {
                                                visible: keepSessionBox.checked
                                                anchors.centerIn: parent
                                                text: "\u2713"
                                                font.family: Theme.fontSans
                                                font.pixelSize: 11
                                                font.weight: Font.Bold
                                                color: Theme.ctaInk
                                            }
                                        }
                                        contentItem: Text {
                                            text: keepSessionBox.text
                                            font: keepSessionBox.font
                                            color: Theme.textSub
                                            verticalAlignment: Text.AlignVCenter
                                            leftPadding: keepSessionBox.indicator.width + keepSessionBox.spacing
                                        }
                                    }
                                    Text {
                                        visible: wizard.autoBotCount > 2 && !wizard.keepSession
                                        Layout.fillWidth: true
                                        wrapMode: Text.WordWrap
                                        text: "Tip: Enable 'Save encrypted Telegram session' above so AuroraPlay can auto-create remaining bots after @BotFather's cooldown without asking you to scan QR again."
                                        font.family: Theme.fontSans
                                        font.pixelSize: 10
                                        color: Theme.warnAmber
                                    }
                                }
                            }
                        }

                        // Live QR Login view
                        RowLayout {
                            visible: autoCol.aStage === "awaiting_qr"
                            Layout.fillWidth: true
                            spacing: 16
                            Rectangle {
                                Layout.preferredWidth: 196
                                Layout.preferredHeight: 196
                                radius: 14
                                color: "#FFFFFF"
                                border.width: 1
                                border.color: Theme.borderSoft
                                Canvas {
                                    id: autoQrCanvas
                                    anchors.fill: parent
                                    anchors.margins: 10
                                    onVisibleChanged: if (visible) requestPaint()
                                    onPaint: {
                                        var ctx = getContext("2d");
                                        ctx.clearRect(0, 0, width, height);
                                        var rows = App.personal ? App.personal.autoQrRows : [];
                                        if (!rows || rows.length === 0) return;
                                        var n = rows.length;
                                        var cell = width / n;
                                        ctx.fillStyle = "#111827";
                                        for (var y = 0; y < n; ++y) {
                                            var row = String(rows[y]);
                                            for (var x = 0; x < row.length; ++x) {
                                                if (row.charAt(x) === "1") {
                                                    ctx.fillRect(Math.floor(x * cell), Math.floor(y * cell), Math.ceil(cell), Math.ceil(cell));
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                            Column {
                                Layout.fillWidth: true
                                spacing: 8
                                Text {
                                    text: "Scan QR Code with Telegram"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 15
                                    font.weight: Font.Bold
                                    color: Theme.text
                                }
                                Text {
                                    width: parent.width
                                    wrapMode: Text.WordWrap
                                    text: "Open Telegram on your phone -> Settings -> Devices -> Link Desktop Device, then scan this code. Refreshes automatically if expired."
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    color: Theme.textSub
                                }
                            }
                        }

                        // OTP Input
                        RowLayout {
                            visible: autoCol.aStage === "awaiting_code"
                            Layout.fillWidth: true
                            spacing: 8
                            TextField {
                                id: autoOtpField
                                Layout.fillWidth: true
                                Layout.preferredHeight: 38
                                placeholderText: "Enter Telegram OTP code (e.g. 12345)"
                                placeholderTextColor: Theme.muted
                                inputMethodHints: Qt.ImhDigitsOnly
                                color: Theme.text
                                leftPadding: 12
                                onAccepted: {
                                    if (text.trim() !== "" && App.personal) {
                                        App.personal.submitAutoCode(text);
                                        text = "";
                                    }
                                }
                                background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: 1; border.color: Theme.borderGold }
                            }
                            GoldButton {
                                text: "Submit Code"
                                compact: true
                                enabledBtn: autoOtpField.text.trim() !== ""
                                onClicked: {
                                    if (App.personal) App.personal.submitAutoCode(autoOtpField.text);
                                    autoOtpField.text = "";
                                }
                            }
                        }

                        // 2FA Password Input
                        RowLayout {
                            visible: autoCol.aStage === "awaiting_password"
                            Layout.fillWidth: true
                            spacing: 8
                            TextField {
                                id: autoPwField
                                Layout.fillWidth: true
                                Layout.preferredHeight: 38
                                echoMode: TextInput.Password
                                placeholderText: "Enter Telegram 2FA cloud password"
                                placeholderTextColor: Theme.muted
                                color: Theme.text
                                leftPadding: 12
                                onAccepted: {
                                    if (text !== "" && App.personal) {
                                        App.personal.submitAutoPassword(text);
                                        text = "";
                                    }
                                }
                                background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: 1; border.color: Theme.borderGold }
                            }
                            GoldButton {
                                text: "Unlock"
                                compact: true
                                enabledBtn: autoPwField.text !== ""
                                onClicked: {
                                    if (App.personal) App.personal.submitAutoPassword(autoPwField.text);
                                    autoPwField.text = "";
                                }
                            }
                        }

                        // Reconnect / Reuse Existing Channel & Bots Picker (stage: awaiting_choice)
                        ColumnLayout {
                            visible: autoCol.aStage === "awaiting_choice"
                            Layout.fillWidth: true
                            spacing: 10

                            Rectangle {
                                Layout.fillWidth: true
                                Layout.preferredHeight: choiceHdrCol.implicitHeight + 16
                                radius: 10
                                color: Theme.surfaceTonalActive
                                border.width: 1
                                border.color: Theme.borderGold
                                Column {
                                    id: choiceHdrCol
                                    anchors.left: parent.left
                                    anchors.right: parent.right
                                    anchors.top: parent.top
                                    anchors.margins: 8
                                    spacing: 2
                                    Text {
                                        width: parent.width
                                        wrapMode: Text.WordWrap
                                        text: "Existing Telegram Resources Found"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 13
                                        font.weight: Font.Bold
                                        color: Theme.goldBright
                                    }
                                    Text {
                                        width: parent.width
                                        wrapMode: Text.WordWrap
                                        text: "Reuse your existing private channel and bot(s) below to skip duplicate creation and avoid @BotFather flood waits."
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        color: Theme.textSub
                                    }
                                }
                            }

                            Text {
                                text: "Private Channel"
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                font.weight: Font.Bold
                                color: Theme.textSub
                            }

                            Repeater {
                                model: App.personal ? App.personal.discoveredChannels : []
                                delegate: Rectangle {
                                    readonly property bool selected: !wizard.choiceCreateNewChannel && wizard.selectedChannelIdStr === String(modelData.id)
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 40
                                    radius: 9
                                    color: selected ? Theme.surfaceTonalActive : Theme.surfaceTonal
                                    border.width: selected ? 1 : 0
                                    border.color: Theme.borderGold
                                    RowLayout {
                                        anchors.fill: parent
                                        anchors.leftMargin: 10
                                        anchors.rightMargin: 10
                                        spacing: 8
                                        Text {
                                            text: selected ? "\u25CF" : "\u25CB"
                                            font.family: Theme.fontMono
                                            font.pixelSize: 12
                                            color: selected ? Theme.goldBright : Theme.muted
                                        }
                                        Text {
                                            Layout.fillWidth: true
                                            elide: Text.ElideRight
                                            text: String(modelData.title || ("Channel " + modelData.id)) +
                                                  (modelData.is_linked_match ? "  \u2022  Linked" : (modelData.is_title_match ? "  \u2022  Match" : ""))
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            font.weight: selected ? Font.Bold : Font.Normal
                                            color: Theme.text
                                        }
                                        Text {
                                            text: "#" + String(modelData.id)
                                            font.family: Theme.fontMono
                                            font.pixelSize: 10
                                            color: Theme.muted
                                        }
                                    }
                                    MouseArea {
                                        anchors.fill: parent
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            wizard.choiceCreateNewChannel = false;
                                            wizard.selectedChannelIdStr = String(modelData.id);
                                        }
                                    }
                                }
                            }

                            Rectangle {
                                Layout.fillWidth: true
                                Layout.preferredHeight: 36
                                radius: 9
                                color: wizard.choiceCreateNewChannel ? Theme.surfaceTonalActive : Theme.surfaceTonal
                                border.width: wizard.choiceCreateNewChannel ? 1 : 0
                                border.color: Theme.borderGold
                                RowLayout {
                                    anchors.fill: parent
                                    anchors.leftMargin: 10
                                    anchors.rightMargin: 10
                                    spacing: 8
                                    Text {
                                        text: wizard.choiceCreateNewChannel ? "\u25CF" : "\u25CB"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 12
                                        color: wizard.choiceCreateNewChannel ? Theme.goldBright : Theme.muted
                                    }
                                    Text {
                                        text: "+ Create a brand-new private channel (" + (autoChannelNameField.text.trim() || "AuroraPlay Vault") + ")"
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        color: Theme.textSub
                                        Layout.fillWidth: true
                                        elide: Text.ElideRight
                                    }
                                }
                                MouseArea {
                                    anchors.fill: parent
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: wizard.choiceCreateNewChannel = true
                                }
                            }

                            Text {
                                visible: !!(App.personal && App.personal.discoveredBots.length > 0)
                                text: "Existing Bots (checked bots recover their token from @BotFather — no flood wait)"
                                font.family: Theme.fontSans
                                font.pixelSize: 11
                                font.weight: Font.Bold
                                color: Theme.textSub
                                Layout.topMargin: 4
                            }

                            Flow {
                                visible: !!(App.personal && App.personal.discoveredBots.length > 0)
                                Layout.fillWidth: true
                                spacing: 8
                                Repeater {
                                    model: App.personal ? App.personal.discoveredBots : []
                                    delegate: Rectangle {
                                        readonly property bool picked: wizard.isBotSelected(modelData.username)
                                        height: 30
                                        width: botPickRow.implicitWidth + 16
                                        radius: 15
                                        color: picked ? Theme.okBg : Theme.surfaceTonal
                                        border.width: picked ? 1 : 0
                                        border.color: picked ? Theme.okGreen : "transparent"
                                        Row {
                                            id: botPickRow
                                            anchors.centerIn: parent
                                            spacing: 6
                                            Text {
                                                text: picked ? "\u2713" : "+"
                                                font.family: Theme.fontMono
                                                font.pixelSize: 11
                                                font.weight: Font.Bold
                                                color: picked ? Theme.okGreen : Theme.muted
                                            }
                                            Text {
                                                text: "@" + modelData.username + (modelData.admin_in_channel ? " (Admin)" : "")
                                                font.family: Theme.fontMono
                                                font.pixelSize: 11
                                                color: picked ? Theme.okGreen : Theme.textSub
                                            }
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: wizard.toggleBotSelected(modelData.username)
                                        }
                                    }
                                }
                            }

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 8
                                Layout.topMargin: 4
                                Text {
                                    text: "Total Desired Bots:"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    font.weight: Font.Bold
                                    color: Theme.textSub
                                }
                                GoldButton {
                                    text: "-"
                                    variant: "ghost"
                                    compact: true
                                    enabledBtn: wizard.choiceTargetBotCount > 1
                                    onClicked: wizard.choiceTargetBotCount = Math.max(1, wizard.choiceTargetBotCount - 1)
                                }
                                Text {
                                    text: String(wizard.choiceTargetBotCount)
                                    font.family: Theme.fontMono
                                    font.pixelSize: 12
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                    Layout.preferredWidth: 20
                                    horizontalAlignment: Text.AlignHCenter
                                }
                                GoldButton {
                                    text: "+"
                                    variant: "ghost"
                                    compact: true
                                    enabledBtn: wizard.choiceTargetBotCount < 20
                                    onClicked: wizard.choiceTargetBotCount = Math.min(20, wizard.choiceTargetBotCount + 1)
                                }
                                Item { Layout.fillWidth: true }
                                Text {
                                    readonly property int reusedCnt: wizard.selectedBotUsernames.length
                                    readonly property int createCnt: Math.max(0, wizard.choiceTargetBotCount - reusedCnt)
                                    text: reusedCnt + " reused \u2022 " + createCnt + " new"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    color: createCnt === 0 ? Theme.okGreen : Theme.goldBright
                                }
                            }
                        }

                        // Live Multi-Step Automation Checklist
                        ColumnLayout {
                            id: autoChecklist
                            visible: autoCol.aStage === "discovering" || autoCol.aStage === "creating_channel" ||
                                     autoCol.aStage === "recovering_bots" || autoCol.aStage === "creating_bots" ||
                                     autoCol.aStage === "promoting_admins" || autoCol.aStage === "posting_verify" ||
                                     autoCol.aStage === "logging_out" || autoCol.aStage === "completed" || autoCol.aStage === "starting"
                            Layout.fillWidth: true
                            spacing: 6
                            readonly property var order: ["discovering", "creating_channel", "recovering_bots", "creating_bots", "promoting_admins", "posting_verify", "logging_out"]
                            readonly property int curIdx: autoCol.aStage === "completed" ? 99 : order.indexOf(autoCol.aStage)
                            Text {
                                text: App.personal ? (App.personal.autoMessage || "Running automated setup...") : ""
                                font.family: Theme.fontSans
                                font.pixelSize: 13
                                font.weight: Font.Bold
                                color: autoCol.aStage === "completed" ? Theme.okGreen : Theme.goldBright
                                Layout.fillWidth: true
                                wrapMode: Text.WordWrap
                            }
                            Rectangle {
                                visible: !!(App.personal && App.personal.autoWaitRemainingSec > 0)
                                Layout.fillWidth: true
                                Layout.preferredHeight: 30
                                radius: 8
                                color: Qt.rgba(0.96, 0.62, 0.04, 0.16)
                                Text {
                                    anchors.centerIn: parent
                                    text: "Waiting " + wizard.formatSec(App.personal ? App.personal.autoWaitRemainingSec : 0) + " for @BotFather cooldown..."
                                    font.family: Theme.fontMono
                                    font.pixelSize: 11
                                    font.weight: Font.Bold
                                    color: Theme.warnAmber
                                }
                            }
                            Repeater {
                                model: autoCol.stageList
                                delegate: Rectangle {
                                    readonly property int rowIdx: index
                                    readonly property bool done: autoChecklist.curIdx > rowIdx
                                    readonly property bool active: autoChecklist.curIdx === rowIdx
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 32
                                    radius: 8
                                    color: done ? Theme.okBg : (active ? Theme.surfaceTonalActive : Theme.surfaceTonal)
                                    RowLayout {
                                        anchors.fill: parent
                                        anchors.leftMargin: 10
                                        anchors.rightMargin: 10
                                        spacing: 8
                                        Text {
                                            text: done ? "\u2713" : (active ? "\u2022" : "\u25CB")
                                            font.family: Theme.fontMono
                                            font.pixelSize: 12
                                            font.weight: Font.Bold
                                            color: done ? Theme.okGreen : (active ? Theme.goldBright : Theme.muted)
                                        }
                                        Text {
                                            text: modelData.label
                                            font.family: Theme.fontSans
                                            font.pixelSize: 12
                                            color: done ? Theme.okGreen : (active ? Theme.text : Theme.muted)
                                            Layout.fillWidth: true
                                            elide: Text.ElideRight
                                        }
                                    }
                                }
                            }
                        }

                        // Non-fatal warnings (e.g., cooldown queued remaining bots or skipped bot)
                        Rectangle {
                            visible: !!(App.personal && App.personal.autoWarnings.length > 0)
                            Layout.fillWidth: true
                            Layout.preferredHeight: warnCol.implicitHeight + 14
                            radius: 10
                            color: Qt.rgba(0.96, 0.62, 0.04, 0.14)
                            ColumnLayout {
                                id: warnCol
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 7
                                spacing: 4
                                Repeater {
                                    model: App.personal ? App.personal.autoWarnings : []
                                    delegate: Text {
                                        Layout.fillWidth: true
                                        wrapMode: Text.WordWrap
                                        text: "\u26A0 " + modelData
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        color: Theme.warnAmber
                                    }
                                }
                            }
                        }

                        // Error + Fallback to Manual Wizard
                        Rectangle {
                            visible: !!(App.personal && App.personal.autoError !== "")
                            Layout.fillWidth: true
                            Layout.preferredHeight: errCol.implicitHeight + 16
                            radius: 10
                            color: Qt.rgba(0.86, 0.15, 0.15, 0.14)
                            ColumnLayout {
                                id: errCol
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 8
                                spacing: 6
                                Text {
                                    Layout.fillWidth: true
                                    wrapMode: Text.WordWrap
                                    text: App.personal ? App.personal.autoError : ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    color: Theme.dangerRed
                                }
                                GoldButton {
                                    visible: !!(App.personal && App.personal.autoFallbackManual)
                                    text: "Switch to Manual Wizard"
                                    iconName: "arrow_right"
                                    variant: "glass"
                                    compact: true
                                    onClicked: {
                                        wizard.setupMode = 1;
                                        wizard.step = (App.personal && App.personal.autoCreatedChannelId > 0) ? 1 : 0;
                                    }
                                }
                            }
                        }
                    }

                    // === STEP 0: API Keys & Bot Tokens ===
                    ColumnLayout {
                        visible: wizard.setupMode === 1 && wizard.step === 0
                        Layout.fillWidth: true
                        spacing: 10

                        Rectangle {
                            Layout.fillWidth: true
                            Layout.preferredHeight: tipCol.implicitHeight + 20
                            radius: 12
                            color: Theme.surfaceTonal
                            Column {
                                id: tipCol
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 10
                                spacing: 6
                                Text {
                                    width: parent.width
                                    wrapMode: Text.WordWrap
                                    text: "Create 1\u20133 personal bots in @BotFather and grab your free API ID / Hash at my.telegram.org/apps. Adding 2\u20133 bots speeds up 4K chunk streaming."
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    color: Theme.textSub
                                }
                                RowLayout {
                                    spacing: 8
                                    GoldButton {
                                        text: "Copy /newbot"
                                        iconName: "copy"
                                        variant: "glass"
                                        compact: true
                                        onClicked: wizard.copyText("/newbot", "Copied /newbot — paste in @BotFather")
                                    }
                                    GoldButton {
                                        text: "Open @BotFather"
                                        iconName: "link"
                                        variant: "ghost"
                                        compact: true
                                        onClicked: App.openExternalUrl("https://t.me/BotFather")
                                    }
                                    GoldButton {
                                        text: "my.telegram.org"
                                        iconName: "link"
                                        variant: "ghost"
                                        compact: true
                                        onClicked: App.openExternalUrl("https://my.telegram.org/apps")
                                    }
                                }
                            }
                        }

                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 10
                            ColumnLayout {
                                Layout.preferredWidth: 160
                                spacing: 4
                                Text { text: "API ID"; font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.textSub }
                                TextField {
                                    id: apiIdField
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 36
                                    placeholderText: "e.g. 12345678"
                                    placeholderTextColor: Theme.muted
                                    inputMethodHints: Qt.ImhDigitsOnly
                                    color: Theme.text
                                    leftPadding: 10
                                    background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: apiIdField.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                                }
                            }
                            ColumnLayout {
                                Layout.fillWidth: true
                                spacing: 4
                                RowLayout {
                                    Layout.fillWidth: true
                                    Text { text: "API Hash"; font.family: Theme.fontSans; font.pixelSize: 11; font.weight: Font.Bold; color: Theme.textSub }
                                    Item { Layout.fillWidth: true }
                                    Text {
                                        visible: App.personal && App.personal.hasApiHashOverride
                                        text: "Saved in DPAPI"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 10
                                        color: Theme.okGreen
                                    }
                                }
                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 6
                                    TextField {
                                        id: apiHashField
                                        Layout.fillWidth: true
                                        Layout.preferredHeight: 36
                                        echoMode: wizard.showApiHash ? TextInput.Normal : TextInput.Password
                                        placeholderText: (App.personal && App.personal.hasApiHashOverride) ? "Leave blank to keep saved hash" : "32-char Telegram api_hash"
                                        placeholderTextColor: Theme.muted
                                        color: Theme.text
                                        leftPadding: 10
                                        background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: apiHashField.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                                    }
                                    GoldButton {
                                        text: wizard.showApiHash ? "Hide" : "Show"
                                        variant: "ghost"
                                        compact: true
                                        onClicked: wizard.showApiHash = !wizard.showApiHash
                                    }
                                }
                            }
                        }

                        Text {
                            text: "Your Bot Token(s) — DPAPI-encrypted locally, never sent to server"
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.textSub
                            Layout.topMargin: 4
                        }
                        Rectangle {
                            visible: !!(App.personal && App.personal.botCount > 0)
                            Layout.fillWidth: true
                            Layout.preferredHeight: keepTokCol.implicitHeight + 12
                            radius: 9
                            color: Theme.okBg
                            ColumnLayout {
                                id: keepTokCol
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 6
                                spacing: 2
                                Text {
                                    Layout.fillWidth: true
                                    wrapMode: Text.WordWrap
                                    text: "Vault already holds " + (App.personal ? App.personal.botCount : 0) + " saved bot token(s). Leave fields blank to keep them, or paste extra tokens below."
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    color: Theme.okGreen
                                }
                                CheckBox {
                                    id: mergeTokBox
                                    checked: wizard.mergeExistingTokens
                                    onToggled: wizard.mergeExistingTokens = checked
                                    text: "Keep existing saved bots (merge any tokens entered below)"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    indicator: Rectangle {
                                        implicitWidth: 16
                                        implicitHeight: 16
                                        y: Math.round((mergeTokBox.height - height) / 2)
                                        radius: 4
                                        color: mergeTokBox.checked ? Theme.gold : Theme.surfaceTonal
                                        border.width: 1
                                        border.color: mergeTokBox.checked ? Theme.goldBright : Theme.border
                                        Text {
                                            visible: mergeTokBox.checked
                                            anchors.centerIn: parent
                                            text: "\u2713"
                                            font.family: Theme.fontSans
                                            font.pixelSize: 10
                                            font.weight: Font.Bold
                                            color: Theme.ctaInk
                                        }
                                    }
                                    contentItem: Text {
                                        text: mergeTokBox.text
                                        font: mergeTokBox.font
                                        color: Theme.text
                                        verticalAlignment: Text.AlignVCenter
                                        leftPadding: mergeTokBox.indicator.width + mergeTokBox.spacing
                                    }
                                }
                            }
                        }
                        TextField {
                            id: tok1Field
                            Layout.fillWidth: true
                            Layout.preferredHeight: 36
                            echoMode: TextInput.Password
                            placeholderText: "Bot 1 token (required) — e.g. 123456:ABC-DEF..."
                            placeholderTextColor: Theme.muted
                            color: Theme.text
                            leftPadding: 10
                            background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: tok1Field.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                        }
                        TextField {
                            id: tok2Field
                            Layout.fillWidth: true
                            Layout.preferredHeight: 36
                            echoMode: TextInput.Password
                            placeholderText: "Bot 2 token (optional — doubles throughput)"
                            placeholderTextColor: Theme.muted
                            color: Theme.text
                            leftPadding: 10
                            background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: tok2Field.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                        }
                        TextField {
                            id: tok3Field
                            Layout.fillWidth: true
                            Layout.preferredHeight: 36
                            echoMode: TextInput.Password
                            placeholderText: "Bot 3 token (optional)"
                            placeholderTextColor: Theme.muted
                            color: Theme.text
                            leftPadding: 10
                            background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: tok3Field.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                        }
                    }

                    // === STEP 1: Create Private Channel & Add Admins ===
                    ColumnLayout {
                        visible: wizard.setupMode === 1 && wizard.step === 1
                        Layout.fillWidth: true
                        spacing: 12

                        Text {
                            text: "Prepare your private Telegram channel"
                            font.family: Theme.fontSans
                            font.pixelSize: 15
                            font.weight: Font.Bold
                            color: Theme.text
                        }

                        // Reconnect existing linked channel shortcut (skips AP-XXXX re-verification!)
                        Rectangle {
                            visible: !!(App.personal && App.personal.linked && App.personal.channelId > 0)
                            Layout.fillWidth: true
                            Layout.preferredHeight: reconRow.implicitHeight + 16
                            radius: 11
                            color: Theme.okBg
                            border.width: 1
                            border.color: Theme.okGreen
                            RowLayout {
                                id: reconRow
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 8
                                spacing: 10
                                Column {
                                    Layout.fillWidth: true
                                    spacing: 2
                                    Text {
                                        width: parent.width
                                        wrapMode: Text.WordWrap
                                        text: "Already linked to " + (App.personal ? (App.personal.channelTitle || ("#" + App.personal.channelId)) : "")
                                        font.family: Theme.fontSans
                                        font.pixelSize: 12
                                        font.weight: Font.Bold
                                        color: Theme.okGreen
                                    }
                                    Text {
                                        width: parent.width
                                        wrapMode: Text.WordWrap
                                        text: "Reconnecting the same channel & bots? Skip posting a new verification code."
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        color: Theme.textSub
                                    }
                                }
                                GoldButton {
                                    text: "Skip to Bots"
                                    iconName: "arrow_right"
                                    variant: "gold"
                                    compact: true
                                    onClicked: {
                                        wizard.step = 3;
                                        var toks = wizard.collectTokens();
                                        if (toks.length > 0 && App.personal) {
                                            App.personal.testBotTokens(toks, App.personal.channelId);
                                        }
                                    }
                                }
                            }
                        }

                        Repeater {
                            model: [
                                "1. In Telegram, create a new Private Channel (e.g. \"My AuroraPlay Vault\").",
                                "2. Add the AuroraPlay Bridge Bot below as an Administrator with \"Post Messages\" enabled so it can forward titles you play and detect new uploads.",
                                "3. Add each of your personal bot(s) from Step 1 as Administrators with \"Post Messages\" enabled."
                            ]
                            delegate: Rectangle {
                                Layout.fillWidth: true
                                Layout.preferredHeight: stepTxt.implicitHeight + 18
                                radius: 10
                                color: Theme.surfaceTonal
                                Text {
                                    id: stepTxt
                                    anchors.left: parent.left
                                    anchors.right: parent.right
                                    anchors.top: parent.top
                                    anchors.margins: 9
                                    text: modelData
                                    wrapMode: Text.WordWrap
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    color: Theme.textSub
                                }
                            }
                        }

                        Rectangle {
                            Layout.fillWidth: true
                            Layout.preferredHeight: 50
                            radius: 12
                            color: Theme.surfaceTonalActive
                            border.width: 1
                            border.color: Theme.borderGold
                            RowLayout {
                                anchors.fill: parent
                                anchors.leftMargin: 14
                                anchors.rightMargin: 10
                                Text {
                                    text: "Bridge Bot:  @" + ((App.personal && App.personal.bridgeBotUsername) ? App.personal.bridgeBotUsername : "(loading...)")
                                    font.family: Theme.fontMono
                                    font.pixelSize: 13
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                    Layout.fillWidth: true
                                    elide: Text.ElideRight
                                }
                                GoldButton {
                                    text: "Copy @"
                                    iconName: "copy"
                                    compact: true
                                    variant: "glass"
                                    enabledBtn: !!(App.personal && App.personal.bridgeBotUsername)
                                    onClicked: wizard.copyText("@" + App.personal.bridgeBotUsername, "Copied Bridge Bot handle")
                                }
                            }
                        }

                        GoldButton {
                            text: wizard.showManualChannel ? "Hide Manual Channel ID" : "Optional: Enter -100... Channel ID Manually"
                            variant: "ghost"
                            compact: true
                            onClicked: wizard.showManualChannel = !wizard.showManualChannel
                        }
                        TextField {
                            visible: wizard.showManualChannel
                            id: manualChannelField
                            Layout.fillWidth: true
                            Layout.preferredHeight: 36
                            placeholderText: "Optional fallback: -1001234567890"
                            placeholderTextColor: Theme.muted
                            color: Theme.text
                            leftPadding: 10
                            background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: manualChannelField.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                        }
                    }

                    // === STEP 2: Verification Code & Consent ===
                    ColumnLayout {
                        visible: wizard.setupMode === 1 && wizard.step === 2
                        Layout.fillWidth: true
                        spacing: 12

                        Text {
                            text: "Post your one-time verification code inside your private channel"
                            font.family: Theme.fontSans
                            font.pixelSize: 14
                            font.weight: Font.Bold
                            color: Theme.text
                            wrapMode: Text.WordWrap
                            Layout.fillWidth: true
                        }

                        Rectangle {
                            Layout.fillWidth: true
                            Layout.preferredHeight: 68
                            radius: 14
                            color: Theme.surfaceTonalActive
                            border.width: 1
                            border.color: Theme.borderGold
                            RowLayout {
                                anchors.fill: parent
                                anchors.leftMargin: 16
                                anchors.rightMargin: 14
                                spacing: 10
                                Column {
                                    Layout.fillWidth: true
                                    spacing: 2
                                    Text {
                                        text: "ONE-TIME CODE"
                                        font.family: Theme.fontMono
                                        font.pixelSize: 10
                                        color: Theme.muted
                                    }
                                    Text {
                                        text: (App.personal && App.personal.pendingVerifyCode) ? App.personal.pendingVerifyCode : "Generating..."
                                        font.family: Theme.fontMono
                                        font.pixelSize: 22
                                        font.weight: Font.Black
                                        color: Theme.goldBright
                                    }
                                }
                                GoldButton {
                                    text: "Copy"
                                    iconName: "copy"
                                    compact: true
                                    enabledBtn: !!(App.personal && App.personal.pendingVerifyCode)
                                    onClicked: wizard.copyText(App.personal.pendingVerifyCode, "Copied verification code")
                                }
                                GoldButton {
                                    text: "New"
                                    iconName: "refresh"
                                    variant: "ghost"
                                    compact: true
                                    enabledBtn: !(App.personal && App.personal.busy)
                                    onClicked: if (App.personal) App.personal.startLink(manualChannelField.text)
                                }
                            }
                        }

                        Text {
                            text: "We automatically detect your channel ID and title when you post this message — no need to look up -100... IDs."
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: Theme.muted
                            Layout.fillWidth: true
                            wrapMode: Text.WordWrap
                        }

                        Rectangle {
                            Layout.fillWidth: true
                            Layout.preferredHeight: consentCol.implicitHeight + 20
                            radius: 12
                            color: Theme.surfaceTonal
                            ColumnLayout {
                                id: consentCol
                                anchors.left: parent.left
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: 10
                                spacing: 8
                                Text {
                                    Layout.fillWidth: true
                                    wrapMode: Text.WordWrap
                                    text: (App.personal && App.personal.consentNotice) ? App.personal.consentNotice : ""
                                    font.family: Theme.fontSans
                                    font.pixelSize: 11
                                    color: Theme.textSub
                                }
                                CheckBox {
                                    id: consentBox
                                    checked: wizard.consentAccepted
                                    onToggled: wizard.consentAccepted = checked
                                    text: "I understand and accept global catalog sync"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    indicator: Rectangle {
                                        implicitWidth: 18
                                        implicitHeight: 18
                                        y: Math.round((consentBox.height - height) / 2)
                                        radius: 5
                                        color: consentBox.checked ? Theme.gold : Theme.surfaceTonal
                                        border.width: 1
                                        border.color: consentBox.checked ? Theme.goldBright : Theme.border
                                        Text {
                                            visible: consentBox.checked
                                            anchors.centerIn: parent
                                            text: "\u2713"
                                            font.family: Theme.fontSans
                                            font.pixelSize: 11
                                            font.weight: Font.Bold
                                            color: Theme.ctaInk
                                        }
                                    }
                                    contentItem: Text {
                                        text: consentBox.text
                                        font: consentBox.font
                                        color: Theme.text
                                        verticalAlignment: Text.AlignVCenter
                                        leftPadding: consentBox.indicator.width + consentBox.spacing
                                    }
                                }
                            }
                        }
                    }

                    // === STEP 3: Test Bots & Ready ===
                    ColumnLayout {
                        visible: wizard.setupMode === 1 && wizard.step === 3
                        Layout.fillWidth: true
                        spacing: 12

                        RowLayout {
                            Layout.fillWidth: true
                            Column {
                                Layout.fillWidth: true
                                spacing: 2
                                Text {
                                    text: (App.personal && App.personal.linked)
                                          ? ("Linked: " + (App.personal.channelTitle || ("#" + App.personal.channelId)))
                                          : "Verify your personal bot(s)"
                                    font.family: Theme.fontSans
                                    font.pixelSize: 15
                                    font.weight: Font.Bold
                                    color: Theme.okGreen
                                }
                                Text {
                                    text: "Testing each bot token directly from this PC against your channel."
                                    font.family: Theme.fontSans
                                    font.pixelSize: 12
                                    color: Theme.muted
                                }
                            }
                            GoldButton {
                                text: "Re-Test Bots"
                                iconName: "refresh"
                                variant: "ghost"
                                compact: true
                                enabledBtn: !(App.personal && App.personal.busy) && wizard.collectTokens().length > 0
                                onClicked: if (App.personal) App.personal.testBotTokens(wizard.collectTokens(), App.personal.channelId)
                            }
                        }

                        Repeater {
                            model: App.personal ? App.personal.verifyResults : []
                            delegate: Rectangle {
                                Layout.fillWidth: true
                                Layout.preferredHeight: resCol.implicitHeight + 16
                                radius: 10
                                color: modelData.ok ? Theme.okBg : Theme.surfaceTonal
                                Column {
                                    id: resCol
                                    anchors.left: parent.left
                                    anchors.right: parent.right
                                    anchors.top: parent.top
                                    anchors.margins: 8
                                    spacing: 2
                                    Text {
                                        text: "Bot " + (modelData.index + 1) +
                                              (modelData.username ? ("  @" + modelData.username) : "") +
                                              "  \u2022  " + (modelData.ok ? (modelData.can_post ? "Ready (Can Post)" : "Connected (Grant Post Messages)") : "Failed")
                                        font.family: Theme.fontMono
                                        font.pixelSize: 12
                                        font.weight: Font.Bold
                                        color: modelData.ok ? Theme.okGreen : Theme.dangerRed
                                    }
                                    Text {
                                        visible: !!(modelData.error && String(modelData.error) !== "")
                                        width: parent.width
                                        wrapMode: Text.WordWrap
                                        text: String(modelData.error || "")
                                        font.family: Theme.fontSans
                                        font.pixelSize: 11
                                        color: Theme.dangerRed
                                    }
                                }
                            }
                        }

                        Text {
                            visible: !!(App.personal && App.personal.verifyResults.length === 0)
                            text: (App.personal && App.personal.busy)
                                  ? "Connecting to Telegram..."
                                  : "Add at least one bot token in Step 1 (or click Re-Test Bots)."
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            color: Theme.muted
                        }
                    }

                    // Error strip
                    Text {
                        visible: !!(App.personal && App.personal.lastError !== "")
                        Layout.fillWidth: true
                        wrapMode: Text.WordWrap
                        text: App.personal ? App.personal.lastError : ""
                        font.family: Theme.fontSans
                        font.pixelSize: 12
                        color: Theme.dangerRed
                    }
                }
            }

            Rectangle { Layout.fillWidth: true; Layout.preferredHeight: 1; color: Theme.dividerSubtle }

            // Footer Navigation
            RowLayout {
                Layout.fillWidth: true
                spacing: 8
                GoldButton {
                    text: "Back"
                    iconName: "arrow_left"
                    variant: "ghost"
                    compact: true
                    visible: wizard.setupMode === 1 && wizard.step > 0
                    onClicked: wizard.step = Math.max(0, wizard.step - 1)
                }
                Item { Layout.fillWidth: true }
                GoldButton {
                    text: (App.personal && App.personal.autoActive) ? "Abort Setup" : "Cancel"
                    variant: "ghost"
                    compact: true
                    onClicked: wizard.closeWizard()
                }
                GoldButton {
                    visible: wizard.setupMode === 0 && !(App.personal && App.personal.autoActive) && !!(App.personal && App.personal.hasSavedUserSession) && (App.personal ? App.personal.autoStage !== "completed" : true)
                    text: "Scan & Reconnect (Saved)"
                    iconName: "refresh"
                    variant: "glass"
                    compact: true
                    enabledBtn: wizard.consentAccepted
                    onClicked: {
                        if (App.personal) {
                            App.personal.startAutoReconnectWithSavedSession(wizard.autoBotCount, wizard.consentAccepted);
                        }
                    }
                }
                GoldButton {
                    visible: wizard.setupMode === 0 && !(App.personal && App.personal.autoActive) && (App.personal ? App.personal.autoStage !== "completed" : true)
                    text: wizard.autoAuthMethod === 0 ? "Start QR Setup" : "Send OTP Code"
                    iconName: "bolt"
                    compact: true
                    enabledBtn: wizard.consentAccepted && (wizard.autoAuthMethod === 0 || autoPhoneField.text.trim() !== "")
                    onClicked: {
                        if (App.personal) {
                            var idVal = parseInt(autoApiIdField.text.trim() || "0", 10);
                            App.personal.startAutoSetup(
                                wizard.autoAuthMethod === 0 ? "qr" : "phone",
                                idVal,
                                autoApiHashField.text.trim(),
                                autoPhoneField.text.trim(),
                                autoChannelNameField.text.trim(),
                                wizard.autoBotCount,
                                wizard.consentAccepted,
                                wizard.keepSession
                            );
                        }
                    }
                }
                GoldButton {
                    visible: wizard.setupMode === 0 && !!(App.personal && App.personal.autoStage === "awaiting_choice")
                    text: wizard.choiceCreateNewChannel ? "Create New & Continue" : "Reconnect & Sync"
                    iconName: "check"
                    compact: true
                    onClicked: {
                        if (App.personal) {
                            var chNum = wizard.choiceCreateNewChannel ? 0 : Number(wizard.selectedChannelIdStr || "0");
                            App.personal.confirmAutoSelection(
                                chNum,
                                wizard.choiceCreateNewChannel,
                                autoChannelNameField.text.trim(),
                                wizard.selectedBotUsernames,
                                wizard.choiceTargetBotCount
                            );
                        }
                    }
                }
                GoldButton {
                    visible: wizard.setupMode === 0 && !!(App.personal && App.personal.autoStage === "completed")
                    text: "Finish & Activate"
                    iconName: "check"
                    compact: true
                    onClicked: {
                        if (App.personal) App.personal.finishAutoSetup(true);
                    }
                }
                GoldButton {
                    visible: wizard.setupMode === 1 && wizard.step === 0
                    text: "Next: Channel"
                    iconName: "arrow_right"
                    compact: true
                    onClicked: {
                        var idVal = parseInt(apiIdField.text.trim() || "0", 10);
                        var hashVal = apiHashField.text.trim();
                        if (App.personal && (idVal > 0 || hashVal !== "")) {
                            App.personal.saveApiKeys(idVal, hashVal);
                        }
                        if (App.personal) App.personal.ensureSidecarStarted();
                        wizard.step = 1;
                    }
                }
                GoldButton {
                    visible: wizard.setupMode === 1 && wizard.step === 1
                    text: "Next: Verify Code"
                    iconName: "arrow_right"
                    compact: true
                    onClicked: {
                        wizard.step = 2;
                        if (App.personal && App.personal.pendingVerifyCode === "") {
                            App.personal.startLink(manualChannelField.text);
                        }
                    }
                }
                GoldButton {
                    visible: wizard.setupMode === 1 && wizard.step === 2
                    text: (App.personal && App.personal.busy) ? "Checking..." : "Verify Channel"
                    iconName: "check"
                    compact: true
                    enabledBtn: wizard.consentAccepted && !(App.personal && App.personal.busy) && !!(App.personal && App.personal.pendingVerifyCode)
                    onClicked: {
                        if (App.personal) {
                            App.personal.verifyLink(App.personal.pendingVerifyCode, manualChannelField.text, wizard.consentAccepted);
                        }
                    }
                }
                GoldButton {
                    visible: wizard.setupMode === 1 && wizard.step === 3
                    text: "Save & Activate"
                    iconName: "check"
                    compact: true
                    enabledBtn: wizard.collectTokens().length > 0 || (App.personal && App.personal.botCount > 0)
                    onClicked: {
                        var toks = wizard.collectTokens();
                        if (App.personal && toks.length > 0) {
                            if (wizard.mergeExistingTokens && App.personal.botCount > 0) {
                                App.personal.mergeTokensAndStart(toks);
                            } else {
                                App.personal.saveTokensAndStart(toks);
                            }
                        } else if (App.personal) {
                            App.personal.ensureSidecarStarted();
                        }
                        wizard.closeWizard();
                    }
                }
            }
        }
    }
}
