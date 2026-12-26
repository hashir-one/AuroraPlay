import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

Item {
    id: pairing
    signal closeRequested()

    visible: false
    anchors.fill: parent
    z: 94

    property int activeTab: 0 // 0 = Export, 1 = Import
    property real modalScale: 0.95
    property real modalOpacity: 0.0

    function openModal(initialTab) {
        activeTab = initialTab || 0;
        exportPassField.text = "";
        importCodeArea.text = "";
        importPassField.text = "";
        visible = true;
        modalScale = 0.95;
        modalOpacity = 0.0;
        openAnim.restart();
    }

    function closeModal() {
        visible = false;
        pairing.closeRequested();
    }

    Keys.onEscapePressed: closeModal()

    Connections {
        target: App.personal
        function onPairingImported(ok, message) {
            if (!pairing.visible) return;
            App.showToast(message);
            if (ok) closeModal();
        }
        function onPairingChanged() {
            qrCanvas.requestPaint();
        }
    }

    ParallelAnimation {
        id: openAnim
        NumberAnimation { target: pairing; property: "modalOpacity"; to: 1.0; duration: 150; easing.type: Easing.OutCubic }
        NumberAnimation { target: pairing; property: "modalScale"; to: 1.0; duration: 185; easing.type: Easing.OutBack }
    }

    Rectangle {
        anchors.fill: parent
        opacity: pairing.modalOpacity
        color: Theme.dark ? Qt.rgba(0, 0, 0, 0.76) : Qt.rgba(0.07, 0.09, 0.16, 0.38)
        MouseArea {
            anchors.fill: parent
            onClicked: pairing.closeModal()
        }
    }

    GlassPanel {
        anchors.centerIn: parent
        width: Math.min(540, parent.width - 40)
        height: Math.min(parent.height - 64, pairing.activeTab === 0 && App.personal && App.personal.lastPairingCode !== "" ? 490 : 390)
        panelRadius: 20
        strong: true
        accentRim: true
        clip: true
        scale: pairing.modalScale
        opacity: pairing.modalOpacity

        ColumnLayout {
            id: pLayout
            anchors.fill: parent
            anchors.margins: 22
            spacing: 12

            RowLayout {
                Layout.fillWidth: true
                Column {
                    Layout.fillWidth: true
                    spacing: 2
                    Text {
                        text: "Pair Another Device"
                        font.family: Theme.fontSans
                        font.pixelSize: 18
                        font.weight: Font.Black
                        color: Theme.text
                    }
                    Text {
                        text: "Move your personal channel & encrypted bot bundle between your PCs with zero server storage."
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
                    onClicked: pairing.closeModal()
                }
            }

            RowLayout {
                Layout.fillWidth: true
                spacing: 6
                GoldButton {
                    text: "Export Bundle"
                    variant: pairing.activeTab === 0 ? "gold" : "ghost"
                    compact: true
                    onClicked: pairing.activeTab = 0
                }
                GoldButton {
                    text: "Import Bundle"
                    variant: pairing.activeTab === 1 ? "gold" : "ghost"
                    compact: true
                    onClicked: pairing.activeTab = 1
                }
                Item { Layout.fillWidth: true }
            }

            Rectangle { Layout.fillWidth: true; Layout.preferredHeight: 1; color: Theme.dividerSubtle }

            // === EXPORT TAB ===
            ColumnLayout {
                visible: pairing.activeTab === 0
                Layout.fillWidth: true
                spacing: 10

                Rectangle {
                    Layout.fillWidth: true
                    Layout.preferredHeight: warnTxt.implicitHeight + 16
                    radius: 10
                    color: Theme.surfaceTonal
                    Text {
                        id: warnTxt
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.top: parent.top
                        anchors.margins: 8
                        wrapMode: Text.WordWrap
                        text: "Security note: the generated AP1: code encrypts your bot tokens with your passphrase using AES-256-GCM (PBKDF2 100k rounds). Only share it with your own devices."
                        font.family: Theme.fontSans
                        font.pixelSize: 11
                        color: Theme.warnAmber
                    }
                }

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 8
                    TextField {
                        id: exportPassField
                        Layout.fillWidth: true
                        Layout.preferredHeight: 36
                        echoMode: TextInput.Password
                        placeholderText: "Choose a pairing passphrase (min 6 chars)"
                        placeholderTextColor: Theme.muted
                        color: Theme.text
                        leftPadding: 10
                        onAccepted: if (text.length >= 6 && App.personal) App.personal.generatePairingCode(text)
                        background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: exportPassField.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                    }
                    GoldButton {
                        text: "Generate"
                        iconName: "lock"
                        compact: true
                        enabledBtn: exportPassField.text.length >= 6
                        onClicked: if (App.personal) App.personal.generatePairingCode(exportPassField.text)
                    }
                }

                RowLayout {
                    visible: !!(App.personal && App.personal.lastPairingCode !== "")
                    Layout.fillWidth: true
                    spacing: 14

                    Rectangle {
                        Layout.preferredWidth: 168
                        Layout.preferredHeight: 168
                        radius: 12
                        color: "#FFFFFF"
                        border.width: 1
                        border.color: Theme.borderSoft

                        Canvas {
                            id: qrCanvas
                            anchors.fill: parent
                            anchors.margins: 10
                            onVisibleChanged: if (visible) requestPaint()
                            onPaint: {
                                var ctx = getContext("2d");
                                ctx.clearRect(0, 0, width, height);
                                var rows = App.personal ? App.personal.lastPairingQrRows : [];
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

                        Text {
                            visible: !(App.personal && App.personal.lastPairingQrRows.length > 0)
                            anchors.centerIn: parent
                            text: "Rendering QR..."
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            color: "#4B5563"
                        }
                    }

                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 8
                        Text {
                            text: "Encrypted AP1 Code"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: Font.Bold
                            color: Theme.text
                        }
                        Rectangle {
                            Layout.fillWidth: true
                            Layout.preferredHeight: 88
                            radius: 10
                            color: Theme.surfaceTonal
                            clip: true
                            Text {
                                anchors.fill: parent
                                anchors.margins: 8
                                text: App.personal ? App.personal.lastPairingCode : ""
                                wrapMode: Text.WrapAnywhere
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                color: Theme.textSub
                                elide: Text.ElideRight
                            }
                        }
                        GoldButton {
                            text: "Copy Pairing Code"
                            iconName: "copy"
                            compact: true
                            onClicked: if (App.personal) App.personal.copyPairingCode()
                        }
                    }
                }
            }

            // === IMPORT TAB ===
            ColumnLayout {
                visible: pairing.activeTab === 1
                Layout.fillWidth: true
                spacing: 10

                Text {
                    text: "Paste the AP1: bundle exported from your other device and enter the same passphrase. We will decrypt it locally into Windows DPAPI and recover your pinned channel index."
                    font.family: Theme.fontSans
                    font.pixelSize: 12
                    color: Theme.textSub
                    Layout.fillWidth: true
                    wrapMode: Text.WordWrap
                }

                ScrollView {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 96
                    TextArea {
                        id: importCodeArea
                        placeholderText: "AP1:..."
                        placeholderTextColor: Theme.muted
                        wrapMode: TextArea.WrapAnywhere
                        font.family: Theme.fontMono
                        font.pixelSize: 11
                        color: Theme.text
                        background: Rectangle { radius: 10; color: Theme.surfaceTonal; border.width: importCodeArea.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                    }
                }

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 8
                    TextField {
                        id: importPassField
                        Layout.fillWidth: true
                        Layout.preferredHeight: 36
                        echoMode: TextInput.Password
                        placeholderText: "Passphrase"
                        placeholderTextColor: Theme.muted
                        color: Theme.text
                        leftPadding: 10
                        onAccepted: if (importCodeArea.text.trim() !== "" && text.length >= 6 && App.personal) App.personal.importPairingCode(importCodeArea.text.trim(), text)
                        background: Rectangle { radius: 9; color: Theme.surfaceTonal; border.width: importPassField.activeFocus ? 1 : 0; border.color: Theme.borderGold }
                    }
                    GoldButton {
                        text: "Import & Recover"
                        iconName: "check"
                        compact: true
                        enabledBtn: importCodeArea.text.trim() !== "" && importPassField.text.length >= 6
                        onClicked: if (App.personal) App.personal.importPairingCode(importCodeArea.text.trim(), importPassField.text)
                    }
                }
            }

            Text {
                visible: !!(App.personal && App.personal.pairingError !== "")
                Layout.fillWidth: true
                wrapMode: Text.WordWrap
                text: App.personal ? App.personal.pairingError : ""
                font.family: Theme.fontSans
                font.pixelSize: 12
                color: Theme.dangerRed
            }
        }
    }
}
